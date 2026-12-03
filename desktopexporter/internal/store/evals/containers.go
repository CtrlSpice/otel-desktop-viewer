//go:build evals

package evals

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/arrowbridge"
	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	pv "github.com/apache/arrow-go/v18/parquet/variant"
	"github.com/duckdb/duckdb-go/v2"
	"github.com/klauspost/compress/zstd"
)

const (
	zipMethodZstd          uint16 = 93
	maxArchiveEntries      int    = 100_000
	maxArchiveEntryBytes   int64  = 128 << 20
	maxHarborVisitedNodes  int    = 50_000
	maxHarborArtifactBytes int64  = 64 << 20
	maxSingleJSONFileBytes int64  = 256 << 20
)

var (
	parquetMagic   = []byte("PAR1")
	zipLocalMagic  = []byte{'P', 'K', 0x03, 0x04}
	zipEmptyMagic  = []byte{'P', 'K', 0x05, 0x06}
	zipSpannedSign = []byte{'P', 'K', 0x07, 0x08}
)

func openRegularFile(rawPath string) (*os.File, os.FileInfo, string, error) {
	normalized, err := normalizeSQLitePath(rawPath)
	if err != nil {
		return nil, nil, "", fmt.Errorf("%w: %w", ErrInvalidContainer, err)
	}
	cleaned := filepath.Clean(normalized)
	linfo, err := os.Lstat(cleaned)
	if err != nil {
		return nil, nil, "", fmt.Errorf("%w: %w", ErrInvalidContainer, err)
	}
	if linfo.Mode()&os.ModeSymlink != 0 || !linfo.Mode().IsRegular() {
		return nil, nil, "", fmt.Errorf("%w: %q is not a regular file", ErrInvalidContainer, cleaned)
	}
	abs, err := filepath.Abs(cleaned)
	if err != nil {
		return nil, nil, "", fmt.Errorf("%w: %w", ErrInvalidContainer, err)
	}
	f, err := openNoFollow(abs)
	if err != nil {
		return nil, nil, "", fmt.Errorf("%w: %w", ErrInvalidContainer, err)
	}
	finfo, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, nil, "", fmt.Errorf("%w: %w", ErrInvalidContainer, err)
	}
	if !finfo.Mode().IsRegular() || !os.SameFile(linfo, finfo) {
		_ = f.Close()
		return nil, nil, "", fmt.Errorf("%w: file changed during open", ErrInvalidContainer)
	}
	return f, finfo, abs, nil
}

func readRegularFileBounded(rawPath string, maxBytes int64) ([]byte, os.FileInfo, error) {
	f, info, _, err := openRegularFile(rawPath)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	if info.Size() > maxBytes {
		return nil, nil, fmt.Errorf("%w: %q exceeds %d bytes", ErrInvalidContainer, rawPath, maxBytes)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %w", ErrInvalidContainer, err)
	}
	if int64(len(data)) > maxBytes {
		return nil, nil, fmt.Errorf("%w: %q exceeds %d bytes", ErrInvalidContainer, rawPath, maxBytes)
	}
	return data, info, nil
}

// sqliteTableNames returns all table names in sqlite_schema with type = 'table'.
func sqliteTableNames(ctx context.Context, db *sql.DB) (map[string]bool, error) {
	rows, err := db.QueryContext(ctx, `select name from sqlite_schema where type = 'table'`)
	if err != nil {
		return nil, fmt.Errorf("%w: query sqlite_schema: %w", ErrInvalidContainer, err)
	}
	defer rows.Close()
	tables := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("%w: scan sqlite_schema: %w", ErrInvalidContainer, err)
		}
		tables[name] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("%w: iterate sqlite_schema: %w", ErrInvalidContainer, err)
	}
	return tables, nil
}

// sqliteTableColumns returns the existing column set for a verified table name.
func sqliteTableColumns(ctx context.Context, db *sql.DB, tableName string) (map[string]bool, error) {
	rows, err := db.QueryContext(ctx, `select name from pragma_table_info(?)`, tableName)
	if err != nil {
		return nil, fmt.Errorf("%w: inspect columns of %s: %w", ErrInvalidContainer, tableName, err)
	}
	defer rows.Close()
	cols := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("%w: scan column of %s: %w", ErrInvalidContainer, tableName, err)
		}
		cols[name] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("%w: iterate columns of %s: %w", ErrInvalidContainer, tableName, err)
	}
	return cols, nil
}

type zstdReadCloser struct {
	dec *zstd.Decoder
}

func (z *zstdReadCloser) Read(p []byte) (int, error) {
	return z.dec.Read(p)
}

func (z *zstdReadCloser) Close() error {
	z.dec.Close()
	return nil
}

type evalZipArchive struct {
	file    *os.File
	info    os.FileInfo
	absPath string
	reader  *zip.Reader
	entries map[string]*zip.File
}

func openEvalZipArchive(rawPath string) (*evalZipArchive, error) {
	f, info, absPath, err := openRegularFile(rawPath)
	if err != nil {
		return nil, err
	}
	zr, err := zip.NewReader(f, info.Size())
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("%w: open zip archive: %w", ErrInvalidContainer, err)
	}
	if len(zr.File) > maxArchiveEntries {
		_ = f.Close()
		return nil, fmt.Errorf("%w: archive exceeds %d entries", ErrInvalidContainer, maxArchiveEntries)
	}
	zr.RegisterDecompressor(zipMethodZstd, func(r io.Reader) io.ReadCloser {
		dec, decErr := zstd.NewReader(
			r,
			zstd.WithDecoderConcurrency(1),
			zstd.WithDecoderMaxMemory(64<<20),
		)
		if decErr != nil {
			return io.NopCloser(errReader{err: decErr})
		}
		return &zstdReadCloser{dec: dec}
	})

	entries := make(map[string]*zip.File, len(zr.File))
	for _, zf := range zr.File {
		if zf.FileInfo().IsDir() {
			continue
		}
		clean := path.Clean(strings.TrimPrefix(strings.ReplaceAll(zf.Name, `\`, "/"), "/"))
		if clean == "." || clean == "" || strings.HasPrefix(clean, "../") {
			_ = f.Close()
			return nil, fmt.Errorf("%w: unsafe archive entry path %q", ErrInvalidContainer, zf.Name)
		}
		entries[clean] = zf
	}
	return &evalZipArchive{
		file:    f,
		info:    info,
		absPath: absPath,
		reader:  zr,
		entries: entries,
	}, nil
}

func (a *evalZipArchive) Close() error {
	if a == nil || a.file == nil {
		return nil
	}
	return a.file.Close()
}

func (a *evalZipArchive) hasEntry(name string) bool {
	_, ok := a.entries[name]
	return ok
}

func (a *evalZipArchive) listPrefix(prefix string) []string {
	var names []string
	for name := range a.entries {
		if strings.HasPrefix(name, prefix) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

func (a *evalZipArchive) readEntry(name string) ([]byte, error) {
	zf, ok := a.entries[name]
	if !ok {
		return nil, fs.ErrNotExist
	}
	if zf.UncompressedSize64 > uint64(maxArchiveEntryBytes) {
		return nil, fmt.Errorf("%w: archive entry %q exceeds size limit", ErrInvalidContainer, name)
	}
	rc, err := zf.Open()
	if err != nil {
		return nil, fmt.Errorf("%w: open entry %q: %w", ErrInvalidContainer, name, err)
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, maxArchiveEntryBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%w: read entry %q: %w", ErrInvalidContainer, name, err)
	}
	if int64(len(data)) > maxArchiveEntryBytes {
		return nil, fmt.Errorf("%w: archive entry %q exceeds size limit", ErrInvalidContainer, name)
	}
	return data, nil
}

type errReader struct{ err error }

func (e errReader) Read([]byte) (int, error) { return 0, e.err }

// HarborTrialFiles holds the raw decoded contents read from one Harbor trial folder.
type HarborTrialFiles struct {
	DirName        string
	RelPath        string
	ObservedNanos  uint64
	Config         Value
	Result         Value
	Trajectory     Value
	RewardJSON     Value
	RewardText     *string
	RowDecodeError error
}

// HarborJobBundle holds the raw decoded contents of a Harbor single-trial or multi-trial folder.
type HarborJobBundle struct {
	RootName      string
	RootPath      string
	ObservedNanos uint64
	JobConfig     Value
	JobResult     Value
	Trials        []HarborTrialFiles
}

func isHarborTrialDir(entries map[string]bool) bool {
	if entries["trajectory.json"] || entries["agent/trajectory.json"] || entries["trajectories/trajectory.json"] {
		return true
	}
	if entries["verifier/reward.txt"] || entries["verifier/reward.json"] || entries["reward.txt"] || entries["reward.json"] {
		return true
	}
	return false
}

// readHarborDirectory walks a local Harbor trial or multi-trial job folder without following symlinks.
func readHarborDirectory(ctx context.Context, rawRoot string) (HarborJobBundle, error) {
	if err := ctx.Err(); err != nil {
		return HarborJobBundle{}, err
	}
	normalized, err := normalizeSQLitePath(rawRoot)
	if err != nil {
		return HarborJobBundle{}, fmt.Errorf("%w: %w", ErrInvalidContainer, err)
	}
	cleaned := filepath.Clean(normalized)
	rootInfo, err := os.Lstat(cleaned)
	if err != nil {
		return HarborJobBundle{}, fmt.Errorf("%w: %w", ErrInvalidContainer, err)
	}
	if rootInfo.Mode()&os.ModeSymlink != 0 || !rootInfo.IsDir() {
		return HarborJobBundle{}, fmt.Errorf("%w: %q is not a directory", ErrInvalidContainer, cleaned)
	}
	absRoot, err := filepath.Abs(cleaned)
	if err != nil {
		return HarborJobBundle{}, fmt.Errorf("%w: %w", ErrInvalidContainer, err)
	}

	dirFiles := map[string]map[string]bool{}
	dirModTimes := map[string]time.Time{}
	visited := 0

	var walk func(relDir string) error
	walk = func(relDir string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		fullDir := absRoot
		if relDir != "." {
			fullDir = filepath.Join(absRoot, filepath.FromSlash(relDir))
		}
		dInfo, err := os.Lstat(fullDir)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidContainer, err)
		}
		if dInfo.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: symlink directory %q is not allowed", ErrInvalidContainer, relDir)
		}
		dirModTimes[relDir] = dInfo.ModTime()
		if dirFiles[relDir] == nil {
			dirFiles[relDir] = map[string]bool{}
		}

		entries, err := os.ReadDir(fullDir)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidContainer, err)
		}
		for _, entry := range entries {
			visited++
			if visited > maxHarborVisitedNodes {
				return fmt.Errorf("%w: directory exceeds %d entries", ErrInvalidContainer, maxHarborVisitedNodes)
			}
			name := entry.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			childRel := name
			if relDir != "." {
				childRel = relDir + "/" + name
			}
			childFull := filepath.Join(fullDir, name)
			info, err := os.Lstat(childFull)
			if err != nil {
				return fmt.Errorf("%w: %w", ErrInvalidContainer, err)
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("%w: symlink %q is not allowed", ErrInvalidContainer, childRel)
			}
			if info.IsDir() {
				if err := walk(childRel); err != nil {
					return err
				}
				continue
			}
			if info.Mode().IsRegular() {
				dirFiles[relDir][name] = true
				if relDir != "." {
					parent := path.Dir(relDir)
					baseDir := path.Base(relDir)
					if dirFiles[parent] == nil {
						dirFiles[parent] = map[string]bool{}
					}
					dirFiles[parent][baseDir+"/"+name] = true
				}
			}
		}
		return nil
	}

	if err := walk("."); err != nil {
		return HarborJobBundle{}, err
	}

	// Identify candidate trial directories.
	var trialDirs []string
	for relDir, files := range dirFiles {
		if relDir == "." {
			continue
		}
		// Skip helper subdirectories ("agent", "verifier", "trajectories") inside a trial dir.
		base := path.Base(relDir)
		if base == "agent" || base == "verifier" || base == "trajectories" || base == "logs" {
			continue
		}
		if files["result.json"] || isHarborTrialDir(files) {
			trialDirs = append(trialDirs, relDir)
		}
	}
	// Filter out ancestor directories that also happen to have a job-level result.json when child trials exist.
	sort.Strings(trialDirs)
	filteredTrials := make([]string, 0, len(trialDirs))
	for _, candidate := range trialDirs {
		hasChildTrial := false
		prefix := candidate + "/"
		for _, other := range trialDirs {
			if strings.HasPrefix(other, prefix) {
				hasChildTrial = true
				break
			}
		}
		if !hasChildTrial {
			filteredTrials = append(filteredTrials, candidate)
		}
	}

	bundle := HarborJobBundle{
		RootName:      filepath.Base(absRoot),
		RootPath:      absRoot,
		ObservedNanos: modTimeNanos(rootInfo.ModTime()),
	}

	if len(filteredTrials) == 0 {
		// Check whether root itself is a single-trial Harbor directory.
		rootEntries := dirFiles["."]
		if !rootEntries["result.json"] && !isHarborTrialDir(rootEntries) {
			return HarborJobBundle{}, fmt.Errorf("%w: directory %q contains no Harbor trial or job files", ErrInvalidContainer, rawRoot)
		}
		trial, err := loadHarborTrialFiles(absRoot, ".", filepath.Base(absRoot), rootEntries, dirModTimes["."])
		if err != nil {
			return HarborJobBundle{}, err
		}
		if trial.RowDecodeError != nil {
			return HarborJobBundle{}, fmt.Errorf("%w: %w", ErrInvalidContainer, trial.RowDecodeError)
		}
		// Confirm single-directory result.json or trajectory.json actually has Harbor/ATIF fields.
		if !looksLikeHarborTrial(trial) {
			return HarborJobBundle{}, fmt.Errorf("%w: directory %q does not match Harbor trial structure", ErrInvalidContainer, rawRoot)
		}
		bundle.Trials = []HarborTrialFiles{trial}
		return bundle, nil
	}

	// Multi-trial job folder: read optional root config.json and result.json.
	rootEntries := dirFiles["."]
	if rootEntries["config.json"] {
		val, _, err := readJSONFileValue(filepath.Join(absRoot, "config.json"))
		if err != nil {
			return HarborJobBundle{}, fmt.Errorf("%w: job config.json: %w", ErrInvalidContainer, err)
		}
		bundle.JobConfig = val
	}
	if rootEntries["result.json"] {
		val, info, err := readJSONFileValue(filepath.Join(absRoot, "result.json"))
		if err != nil {
			return HarborJobBundle{}, fmt.Errorf("%w: job result.json: %w", ErrInvalidContainer, err)
		}
		bundle.JobResult = val
		bundle.ObservedNanos = modTimeNanos(info.ModTime())
	}

	bundle.Trials = make([]HarborTrialFiles, 0, len(filteredTrials))
	for _, relDir := range filteredTrials {
		fullDir := filepath.Join(absRoot, filepath.FromSlash(relDir))
		trial, err := loadHarborTrialFiles(fullDir, relDir, path.Base(relDir), dirFiles[relDir], dirModTimes[relDir])
		if err != nil {
			return HarborJobBundle{}, err
		}
		bundle.Trials = append(bundle.Trials, trial)
	}
	return bundle, nil
}

func loadHarborTrialFiles(fullDir, relDir, dirName string, entries map[string]bool, dirMod time.Time) (HarborTrialFiles, error) {
	trial := HarborTrialFiles{
		DirName:       dirName,
		RelPath:       relDir,
		ObservedNanos: modTimeNanos(dirMod),
	}
	readOptJSON := func(relFile string) (Value, error) {
		if !entries[relFile] {
			return Unrecorded(), nil
		}
		p := filepath.Join(fullDir, filepath.FromSlash(relFile))
		v, info, err := readJSONFileValue(p)
		if err != nil {
			return Unrecorded(), err
		}
		if ts := modTimeNanos(info.ModTime()); ts > trial.ObservedNanos {
			trial.ObservedNanos = ts
		}
		return v, nil
	}

	var err error
	if trial.Config, err = readOptJSON("config.json"); err != nil {
		trial.RowDecodeError = fmt.Errorf("%s/config.json: %w", relDir, err)
		return trial, nil
	}
	if trial.Result, err = readOptJSON("result.json"); err != nil {
		trial.RowDecodeError = fmt.Errorf("%s/result.json: %w", relDir, err)
		return trial, nil
	}
	for _, trajCandidate := range []string{"trajectory.json", "agent/trajectory.json", "trajectories/trajectory.json"} {
		if entries[trajCandidate] {
			if trial.Trajectory, err = readOptJSON(trajCandidate); err != nil {
				trial.RowDecodeError = fmt.Errorf("%s/%s: %w", relDir, trajCandidate, err)
				return trial, nil
			}
			break
		}
	}
	for _, rewJSON := range []string{"verifier/reward.json", "reward.json"} {
		if entries[rewJSON] {
			if trial.RewardJSON, err = readOptJSON(rewJSON); err != nil {
				trial.RowDecodeError = fmt.Errorf("%s/%s: %w", relDir, rewJSON, err)
				return trial, nil
			}
			break
		}
	}
	for _, rewTxt := range []string{"verifier/reward.txt", "reward.txt"} {
		if entries[rewTxt] {
			raw, info, readErr := readRegularFileBounded(filepath.Join(fullDir, filepath.FromSlash(rewTxt)), maxHarborArtifactBytes)
			if readErr != nil {
				return HarborTrialFiles{}, readErr
			}
			if ts := modTimeNanos(info.ModTime()); ts > trial.ObservedNanos {
				trial.ObservedNanos = ts
			}
			txt := strings.TrimSpace(string(raw))
			trial.RewardText = &txt
			break
		}
	}
	return trial, nil
}

func readJSONFileValue(path string) (Value, os.FileInfo, error) {
	raw, info, err := readRegularFileBounded(path, maxHarborArtifactBytes)
	if err != nil {
		return Unrecorded(), nil, err
	}
	val, err := DecodeJSONValue(raw)
	if err != nil {
		return Unrecorded(), nil, err
	}
	return val, info, nil
}

func modTimeNanos(t time.Time) uint64 {
	if t.IsZero() || t.UnixNano() <= 0 {
		return 0
	}
	return uint64(t.UnixNano())
}

// streamParquetFile reads a verified local Parquet file in bounded Arrow record chunks
// through an isolated ephemeral in-memory DuckDB handle and converts rows to map[string]Value.
func streamParquetFile(
	ctx context.Context,
	rawPath string,
	batchSize int,
	onChunk func(rows []map[string]Value, modTimeNanos uint64) error,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f, info, absPath, err := openRegularFile(rawPath)
	if err != nil {
		return err
	}
	if info.Size() < 8 {
		_ = f.Close()
		return fmt.Errorf("%w: file too small to be Parquet", ErrInvalidContainer)
	}
	var head, tail [4]byte
	if _, err := f.ReadAt(head[:], 0); err != nil || !bytes.Equal(head[:], parquetMagic) {
		_ = f.Close()
		return fmt.Errorf("%w: missing leading PAR1 magic", ErrInvalidContainer)
	}
	if _, err := f.ReadAt(tail[:], info.Size()-4); err != nil || !bytes.Equal(tail[:], parquetMagic) {
		_ = f.Close()
		return fmt.Errorf("%w: missing trailing PAR1 magic", ErrInvalidContainer)
	}
	_ = f.Close()

	if batchSize <= 0 {
		batchSize = MaxResultsPerRecord
	}

	connector, err := duckdb.NewConnector("", nil)
	if err != nil {
		return fmt.Errorf("open ephemeral Parquet reader: %w", err)
	}
	defer connector.Close()

	rawConn, err := connector.Connect(ctx)
	if err != nil {
		return fmt.Errorf("connect ephemeral Parquet reader: %w", err)
	}
	defer rawConn.Close()
	if err := arrowbridge.Load(ctx, rawConn); err != nil {
		return fmt.Errorf("load Arrow output bridge for Parquet reader: %w", err)
	}

	ephemeralDB := sql.OpenDB(connector)
	ephemeralDB.SetMaxOpenConns(1)
	ephemeralDB.SetMaxIdleConns(1)
	defer ephemeralDB.Close()

	obs := modTimeNanos(info.ModTime())
	buffer := make([]map[string]Value, 0, batchSize)
	emittedAny := false
	var callbackErr error

	queryErr := arrowbridge.Query(
		ctx,
		ephemeralDB,
		"select * from read_parquet($1)",
		[]any{absPath},
		func(*arrow.Schema) error { return nil },
		func(rec arrow.RecordBatch) error {
			schema := rec.Schema()
			nRows := int(rec.NumRows())
			nCols := int(rec.NumCols())
			for rowIdx := 0; rowIdx < nRows; rowIdx++ {
				if err := ctx.Err(); err != nil {
					return err
				}
				rowMap := make(map[string]Value, nCols)
				for colIdx := 0; colIdx < nCols; colIdx++ {
					field := schema.Field(colIdx)
					val, cellErr := arrowFieldValueAt(field, rec.Column(colIdx), rowIdx)
					if cellErr != nil {
						return fmt.Errorf("%w: column %q row %d: %w", ErrInvalidContainer, field.Name, rowIdx, cellErr)
					}
					rowMap[field.Name] = val
				}
				buffer = append(buffer, rowMap)
				if len(buffer) >= batchSize {
					emittedAny = true
					if cErr := onChunk(buffer, obs); cErr != nil {
						callbackErr = cErr
						return cErr
					}
					buffer = make([]map[string]Value, 0, batchSize)
				}
			}
			return nil
		},
	)
	if callbackErr != nil {
		return callbackErr
	}
	if queryErr != nil {
		if errors.Is(queryErr, context.Canceled) || errors.Is(queryErr, context.DeadlineExceeded) {
			return queryErr
		}
		return fmt.Errorf("%w: read Parquet file: %w", ErrInvalidContainer, queryErr)
	}
	if len(buffer) > 0 || !emittedAny {
		if err := onChunk(buffer, obs); err != nil {
			return err
		}
	}
	return nil
}

func arrowFieldValueAt(field arrow.Field, col arrow.Array, idx int) (Value, error) {
	if col.IsNull(idx) {
		return NullValue(), nil
	}
	if extName, ok := field.Metadata.GetValue("ARROW:extension:name"); ok && extName == "arrow.parquet.variant" {
		return decodeArrowVariantCell(col, idx)
	}
	return arrowValueAt(col, idx)
}

func decodeArrowVariantCell(col arrow.Array, idx int) (Value, error) {
	var st *array.Struct
	switch arr := col.(type) {
	case *array.Struct:
		st = arr
	case array.ExtensionArray:
		inner, ok := arr.Storage().(*array.Struct)
		if !ok {
			return arrowValueAt(arr.Storage(), idx)
		}
		st = inner
	default:
		return arrowValueAt(col, idx)
	}
	if st.NumField() < 2 {
		return arrowValueAt(st, idx)
	}
	metaVal, err := arrowValueAt(st.Field(0), idx)
	if err != nil {
		return Unrecorded(), err
	}
	valBytes, err := arrowValueAt(st.Field(1), idx)
	if err != nil {
		return Unrecorded(), err
	}
	if metaVal.Kind() != KindBytes || valBytes.Kind() != KindBytes {
		return arrowValueAt(st, idx)
	}
	parsed, err := pv.New(metaVal.bytes, valBytes.bytes)
	if err != nil {
		return Unrecorded(), err
	}
	return parquetVariantToValue(parsed)
}

func parquetVariantToValue(v pv.Value) (Value, error) {
	switch x := v.Value().(type) {
	case nil:
		return NullValue(), nil
	case bool:
		return BoolValue(x), nil
	case int8:
		return Int64Value(int64(x)), nil
	case int16:
		return Int64Value(int64(x)), nil
	case int32:
		return Int64Value(int64(x)), nil
	case int64:
		return Int64Value(x), nil
	case float32:
		return Float64Value(float64(x)), nil
	case float64:
		return Float64Value(x), nil
	case string:
		return StringValue(strings.Clone(x)), nil
	case []byte:
		return BytesValue(x), nil
	case pv.ArrayValue:
		items := make([]Value, 0, x.Len())
		for i := uint32(0); i < x.Len(); i++ {
			elem, err := x.Value(i)
			if err != nil {
				return Unrecorded(), err
			}
			cv, err := parquetVariantToValue(elem)
			if err != nil {
				return Unrecorded(), err
			}
			items = append(items, cv)
		}
		return ArrayValue(items...), nil
	case pv.ObjectValue:
		entries := make(map[string]Value, x.NumElements())
		for i := uint32(0); i < x.NumElements(); i++ {
			entry, err := x.FieldAt(i)
			if err != nil {
				return Unrecorded(), err
			}
			cv, err := parquetVariantToValue(entry.Value)
			if err != nil {
				return Unrecorded(), err
			}
			entries[entry.Key] = cv
		}
		return MapValue(entries), nil
	default:
		return StringValue(fmt.Sprint(x)), nil
	}
}

func arrowValueAt(col arrow.Array, idx int) (Value, error) {
	if col.IsNull(idx) {
		return NullValue(), nil
	}
	switch arr := col.(type) {
	case *array.Null:
		return NullValue(), nil
	case *array.Boolean:
		return BoolValue(arr.Value(idx)), nil
	case *array.Int8:
		return Int64Value(int64(arr.Value(idx))), nil
	case *array.Int16:
		return Int64Value(int64(arr.Value(idx))), nil
	case *array.Int32:
		return Int64Value(int64(arr.Value(idx))), nil
	case *array.Int64:
		return Int64Value(arr.Value(idx)), nil
	case *array.Uint8:
		return Int64Value(int64(arr.Value(idx))), nil
	case *array.Uint16:
		return Int64Value(int64(arr.Value(idx))), nil
	case *array.Uint32:
		return Int64Value(int64(arr.Value(idx))), nil
	case *array.Uint64:
		v := arr.Value(idx)
		if v <= math.MaxInt64 {
			return Int64Value(int64(v)), nil
		}
		return Float64Value(float64(v)), nil
	case *array.Float16:
		return Float64Value(float64(arr.Value(idx).Float32())), nil
	case *array.Float32:
		return Float64Value(float64(arr.Value(idx))), nil
	case *array.Float64:
		return Float64Value(arr.Value(idx)), nil
	case *array.String:
		return StringValue(strings.Clone(arr.Value(idx))), nil
	case *array.LargeString:
		return StringValue(strings.Clone(arr.Value(idx))), nil
	case *array.StringView:
		return StringValue(strings.Clone(arr.Value(idx))), nil
	case *array.Binary:
		return BytesValue(arr.Value(idx)), nil
	case *array.LargeBinary:
		return BytesValue(arr.Value(idx)), nil
	case *array.FixedSizeBinary:
		return BytesValue(arr.Value(idx)), nil
	case *array.BinaryView:
		return BytesValue(arr.Value(idx)), nil
	case *array.Date32:
		return StringValue(arr.Value(idx).ToTime().UTC().Format("2006-01-02")), nil
	case *array.Date64:
		return StringValue(arr.Value(idx).ToTime().UTC().Format(time.RFC3339Nano)), nil
	case *array.Timestamp:
		dt := arr.DataType().(*arrow.TimestampType)
		toTime, err := dt.GetToTimeFunc()
		if err != nil {
			return Int64Value(int64(arr.Value(idx))), nil
		}
		return StringValue(toTime(arr.Value(idx)).UTC().Format(time.RFC3339Nano)), nil
	case *array.Duration:
		return Int64Value(int64(arr.Value(idx))), nil
	case *array.List:
		start, end := arr.ValueOffsets(idx)
		return arrowSliceValues(arr.ListValues(), int(start), int(end))
	case *array.LargeList:
		start, end := arr.ValueOffsets(idx)
		return arrowSliceValues(arr.ListValues(), int(start), int(end))
	case *array.FixedSizeList:
		n := int(arr.DataType().(*arrow.FixedSizeListType).Len())
		offset := idx * n
		return arrowSliceValues(arr.ListValues(), offset, offset+n)
	case *array.Struct:
		st := arr.DataType().(*arrow.StructType)
		m := make(map[string]Value, st.NumFields())
		for fIdx := 0; fIdx < st.NumFields(); fIdx++ {
			v, err := arrowValueAt(arr.Field(fIdx), idx)
			if err != nil {
				return Unrecorded(), err
			}
			m[st.Field(fIdx).Name] = v
		}
		return MapValue(m), nil
	case *array.Map:
		start, end := arr.ValueOffsets(idx)
		keys := arr.Keys()
		items := arr.Items()
		m := make(map[string]Value, int(end-start))
		for pos := int(start); pos < int(end); pos++ {
			kv, err := arrowValueAt(keys, pos)
			if err != nil {
				return Unrecorded(), err
			}
			iv, err := arrowValueAt(items, pos)
			if err != nil {
				return Unrecorded(), err
			}
			kStr, ok := kv.AsString()
			if !ok {
				kStr = strings.Clone(arr.Keys().ValueStr(pos))
			}
			m[kStr] = iv
		}
		return MapValue(m), nil
	case *array.Dictionary:
		valIdx := arr.GetValueIndex(idx)
		return arrowValueAt(arr.Dictionary(), valIdx)
	case array.ExtensionArray:
		return arrowValueAt(arr.Storage(), idx)
	default:
		return StringValue(strings.Clone(col.ValueStr(idx))), nil
	}
}

func arrowSliceValues(values arrow.Array, start, end int) (Value, error) {
	items := make([]Value, 0, max(0, end-start))
	for pos := start; pos < end; pos++ {
		v, err := arrowValueAt(values, pos)
		if err != nil {
			return Unrecorded(), err
		}
		items = append(items, v)
	}
	return ArrayValue(items...), nil
}

// streamJSONArrayElements streams top-level JSON array items in bounded chunks.
func streamJSONArrayElements(
	ctx context.Context,
	r io.Reader,
	batchSize int,
	onChunk func(items []Value) error,
) error {
	dec := json.NewDecoder(r)
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidContainer, err)
	}
	delim, ok := tok.(json.Delim)
	if !ok || delim != '[' {
		return fmt.Errorf("%w: expected JSON array", ErrInvalidContainer)
	}
	if batchSize <= 0 {
		batchSize = MaxResultsPerRecord
	}
	buf := make([]Value, 0, batchSize)
	emitted := false
	for dec.More() {
		if err := ctx.Err(); err != nil {
			return err
		}
		var raw any
		if err := dec.Decode(&raw); err != nil {
			return fmt.Errorf("%w: invalid JSON array element: %w", ErrInvalidContainer, err)
		}
		v, err := ValueFromJSONAny(raw)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidContainer, err)
		}
		buf = append(buf, v)
		if len(buf) >= batchSize {
			emitted = true
			if err := onChunk(buf); err != nil {
				return err
			}
			buf = make([]Value, 0, batchSize)
		}
	}
	endTok, err := dec.Token()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidContainer, err)
	}
	if endDelim, ok := endTok.(json.Delim); !ok || endDelim != ']' {
		return fmt.Errorf("%w: unclosed JSON array", ErrInvalidContainer)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return fmt.Errorf("%w: unexpected trailing data after JSON array", ErrInvalidContainer)
	}
	if len(buf) > 0 || !emitted {
		return onChunk(buf)
	}
	return nil
}

type jsonlRow struct {
	Value    Value
	RowFault error
}

// streamJSONLines reads newline-delimited JSON objects in bounded chunks.
// If the very first non-empty line is malformed JSON, it fails the container upfront.
// If a later line is malformed JSON while sibling lines are valid, RowFault marks that
// single line so BisectingWrite isolates it without discarding valid lines.
func streamJSONLines(
	ctx context.Context,
	r io.Reader,
	batchSize int,
	onChunk func(rows []jsonlRow) error,
) error {
	if batchSize <= 0 {
		batchSize = MaxResultsPerRecord
	}
	br := bufio.NewReaderSize(r, 64*1024)
	firstLine := true
	seenValid := false
	var firstFault error
	buf := make([]jsonlRow, 0, batchSize)

	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		line, err := br.ReadBytes('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return fmt.Errorf("%w: %w", ErrInvalidContainer, err)
		}
		if firstLine {
			line = stripUTF8BOM(line)
			firstLine = false
		}
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 {
			val, decErr := DecodeJSONValue(trimmed)
			if decErr != nil || val.Kind() != KindMap {
				rowErr := decErr
				if rowErr == nil {
					rowErr = errors.New("JSONL line must be a JSON object")
				}
				if !seenValid && firstFault == nil {
					firstFault = rowErr
				}
				buf = append(buf, jsonlRow{RowFault: rowErr})
			} else {
				seenValid = true
				buf = append(buf, jsonlRow{Value: val})
			}
			if len(buf) >= batchSize && seenValid {
				if cErr := onChunk(buf); cErr != nil {
					return cErr
				}
				buf = make([]jsonlRow, 0, batchSize)
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
	}
	if !seenValid {
		if firstFault != nil {
			return fmt.Errorf("%w: %w", ErrInvalidContainer, firstFault)
		}
		return fmt.Errorf("%w: empty JSONL input", ErrInvalidContainer)
	}
	if len(buf) > 0 {
		return onChunk(buf)
	}
	return nil
}
