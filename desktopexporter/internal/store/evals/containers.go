//go:build evals

package evals

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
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
	"sync"
	"time"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/memory"
	"github.com/apache/arrow-go/v18/parquet"
	pqfile "github.com/apache/arrow-go/v18/parquet/file"
	"github.com/apache/arrow-go/v18/parquet/pqarrow"
	pv "github.com/apache/arrow-go/v18/parquet/variant"
	"github.com/klauspost/compress/zstd"
)

const (
	zipMethodZstd                  uint16 = 93
	maxArchiveEntries              int    = 100_000
	maxArchiveEntryBytes           int64  = 128 << 20
	maxArchiveTotalBytes           int64  = 512 << 20
	maxHarborVisitedNodes          int    = 50_000
	maxHarborArtifactBytes         int64  = 64 << 20
	maxHarborRewardDetailsBytes    int64  = 1 << 20
	maxHarborTotalArtifactBytes    int64  = 512 << 20
	maxHarborBatchRawBytes         int64  = 16 << 20
	maxHarborBatchDecodedBytes     int64  = 64 << 20
	maxHarborTrialDecodedBytes     int64  = 256 << 20
	maxHarborTrialBatchCount       int    = 64
	maxSingleJSONFileBytes         int64  = 256 << 20
	maxJSONLLineBytes              int    = 64 << 20
	maxParquetUncompressedBytes    int64  = 1 << 30
	maxParquetColumns              int    = 2_048
	maxParquetCompressedPageBytes  int64  = 32 << 20
	maxParquetUncompressedPageSize int64  = 64 << 20
	maxSampleAttachmentExpBytes    int64  = 32 << 20
	maxArchiveAttachmentExpBytes   int64  = 256 << 20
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
	file           *os.File
	info           os.FileInfo
	absPath        string
	reader         *zip.Reader
	entries        map[string]*zip.File
	totalReadBytes int64
}

func sanitizeArchiveEntryPath(rawName string, isDir bool) (string, error) {
	if rawName == "" || strings.HasPrefix(rawName, "/") || strings.HasPrefix(rawName, `\`) || strings.ContainsRune(rawName, 0) {
		return "", fmt.Errorf("%w: unsafe archive entry path %q", ErrInvalidContainer, rawName)
	}
	slashed := strings.ReplaceAll(rawName, `\`, "/")
	if isDir {
		slashed = strings.TrimSuffix(slashed, "/")
		if slashed == "" {
			return "", fmt.Errorf("%w: unsafe archive directory path %q", ErrInvalidContainer, rawName)
		}
	}
	segments := strings.Split(slashed, "/")
	for _, seg := range segments {
		if seg == "" || seg == "." || seg == ".." {
			return "", fmt.Errorf("%w: unsafe archive entry path %q", ErrInvalidContainer, rawName)
		}
	}
	clean := path.Clean(slashed)
	if clean == "" || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
		return "", fmt.Errorf("%w: unsafe archive entry path %q", ErrInvalidContainer, rawName)
	}
	return clean, nil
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
		mode := zf.Mode()
		isDir := zf.FileInfo().IsDir() || strings.HasSuffix(zf.Name, "/")
		if isDir {
			if mode&os.ModeSymlink != 0 {
				_ = f.Close()
				return nil, fmt.Errorf("%w: symlink archive entry %q is not allowed", ErrInvalidContainer, zf.Name)
			}
			if _, pathErr := sanitizeArchiveEntryPath(zf.Name, true); pathErr != nil {
				_ = f.Close()
				return nil, pathErr
			}
			continue
		}
		if !mode.IsRegular() {
			_ = f.Close()
			return nil, fmt.Errorf("%w: non-regular archive entry %q is not allowed", ErrInvalidContainer, zf.Name)
		}
		clean, pathErr := sanitizeArchiveEntryPath(zf.Name, false)
		if pathErr != nil {
			_ = f.Close()
			return nil, pathErr
		}
		if _, exists := entries[clean]; exists {
			_ = f.Close()
			return nil, fmt.Errorf("%w: duplicate archive entry path %q", ErrInvalidContainer, zf.Name)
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
	remaining := maxArchiveTotalBytes - a.totalReadBytes
	if remaining <= 0 {
		return nil, fmt.Errorf("%w: archive exceeds %d cumulative uncompressed bytes", ErrInvalidContainer, maxArchiveTotalBytes)
	}
	entryCap := min(maxArchiveEntryBytes, remaining)
	if zf.UncompressedSize64 > uint64(maxArchiveEntryBytes) {
		return nil, fmt.Errorf("%w: archive entry %q exceeds size limit", ErrInvalidContainer, name)
	}
	if zf.UncompressedSize64 > uint64(remaining) {
		return nil, fmt.Errorf("%w: archive exceeds %d cumulative uncompressed bytes", ErrInvalidContainer, maxArchiveTotalBytes)
	}
	rc, err := zf.Open()
	if err != nil {
		return nil, fmt.Errorf("%w: open entry %q: %w", ErrInvalidContainer, name, err)
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, entryCap+1))
	if err != nil {
		return nil, fmt.Errorf("%w: read entry %q: %w", ErrInvalidContainer, name, err)
	}
	a.totalReadBytes += int64(len(data))
	if int64(len(data)) > maxArchiveEntryBytes {
		return nil, fmt.Errorf("%w: archive entry %q exceeds size limit", ErrInvalidContainer, name)
	}
	if int64(len(data)) > remaining {
		return nil, fmt.Errorf("%w: archive exceeds %d cumulative uncompressed bytes", ErrInvalidContainer, maxArchiveTotalBytes)
	}
	return data, nil
}

type errReader struct{ err error }

func (e errReader) Read([]byte) (int, error) { return 0, e.err }

// HarborTrialFiles holds the raw decoded contents read from one Harbor trial folder.
type HarborTrialFiles struct {
	DirName              string
	RelPath              string
	ObservedNanos        uint64
	Config               Value
	Result               Value
	Trajectory           Value
	SubagentTrajectories map[string]Value
	RewardJSON           Value
	RewardText           *string
	RewardDetails        Value
	RowDecodeError       error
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

type harborLimits struct {
	maxTotalRaw     int64
	maxArtifactRaw  int64
	maxBatchRaw     int64
	maxBatchDecoded int64
	maxTrialDecoded int64
	maxBatchTrials  int
}

func defaultHarborLimits() harborLimits {
	return harborLimits{
		maxTotalRaw:     maxHarborTotalArtifactBytes,
		maxArtifactRaw:  maxHarborArtifactBytes,
		maxBatchRaw:     maxHarborBatchRawBytes,
		maxBatchDecoded: maxHarborBatchDecodedBytes,
		maxTrialDecoded: maxHarborTrialDecodedBytes,
		maxBatchTrials:  maxHarborTrialBatchCount,
	}
}

type harborReadTracker struct {
	limits     harborLimits
	countedRaw map[string]int64
	totalRaw   int64
}

func newHarborReadTracker(limits harborLimits) *harborReadTracker {
	return &harborReadTracker{
		limits:     limits,
		countedRaw: map[string]int64{},
	}
}

var errHarborBudgetExceeded = errors.New("harbor byte budget exceeded")

func (t *harborReadTracker) accountRawFile(filePath string, size int64) error {
	if _, seen := t.countedRaw[filePath]; seen {
		return nil
	}
	if t.limits.maxArtifactRaw > 0 && size > t.limits.maxArtifactRaw {
		return fmt.Errorf("%w: %q exceeds %d bytes", ErrInvalidContainer, filePath, t.limits.maxArtifactRaw)
	}
	if t.limits.maxTotalRaw > 0 && size > t.limits.maxTotalRaw-t.totalRaw {
		return fmt.Errorf("%w: %w: Harbor directory exceeds cumulative %d-byte artifact limit", ErrInvalidContainer, errHarborBudgetExceeded, t.limits.maxTotalRaw)
	}
	t.countedRaw[filePath] = size
	t.totalRaw += size
	return nil
}

func (t *harborReadTracker) readJSON(filePath string) (Value, os.FileInfo, int64, int64, error) {
	f, info, absPath, err := openRegularFile(filePath)
	if err != nil {
		return Unrecorded(), nil, 0, 0, err
	}
	_ = f.Close()
	if err := t.accountRawFile(absPath, info.Size()); err != nil {
		return Unrecorded(), nil, 0, 0, err
	}
	capBytes := t.limits.maxArtifactRaw
	if capBytes <= 0 {
		capBytes = maxHarborArtifactBytes
	}
	raw, info, err := readRegularFileBounded(absPath, capBytes)
	if err != nil {
		return Unrecorded(), nil, 0, 0, err
	}
	val, decErr := DecodeJSONValue(raw)
	rawBytes := int64(len(raw))
	raw = nil
	if decErr != nil {
		return Unrecorded(), nil, 0, 0, decErr
	}
	decodedBytes := approxDecodedValueBytes(val)
	if t.limits.maxTrialDecoded > 0 && decodedBytes > t.limits.maxTrialDecoded {
		return Unrecorded(), nil, 0, 0, fmt.Errorf("%w: %w: decoded Harbor artifact %q exceeds %d bytes", ErrInvalidContainer, errHarborBudgetExceeded, filePath, t.limits.maxTrialDecoded)
	}
	return val, info, rawBytes, decodedBytes, nil
}

func (t *harborReadTracker) readText(filePath string) (string, os.FileInfo, int64, error) {
	f, info, absPath, err := openRegularFile(filePath)
	if err != nil {
		return "", nil, 0, err
	}
	_ = f.Close()
	if err := t.accountRawFile(absPath, info.Size()); err != nil {
		return "", nil, 0, err
	}
	capBytes := t.limits.maxArtifactRaw
	if capBytes <= 0 {
		capBytes = maxHarborArtifactBytes
	}
	raw, info, err := readRegularFileBounded(absPath, capBytes)
	if err != nil {
		return "", nil, 0, err
	}
	return strings.TrimSpace(string(raw)), info, int64(len(raw)), nil
}

type harborJobSpec struct {
	relDir       string
	trialRelDirs []string
}

type harborTreePlan struct {
	rawRoot         string
	absRoot         string
	rootInfo        os.FileInfo
	dirFiles        map[string]map[string]bool
	dirModTimes     map[string]time.Time
	singleRootTrial bool
	jobs            []harborJobSpec
}

func planHarborTree(ctx context.Context, rawRoot string) (*harborTreePlan, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	normalized, err := normalizeSQLitePath(rawRoot)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidContainer, err)
	}
	cleaned := filepath.Clean(normalized)
	rootInfo, err := os.Lstat(cleaned)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidContainer, err)
	}
	if rootInfo.Mode()&os.ModeSymlink != 0 || !rootInfo.IsDir() {
		return nil, fmt.Errorf("%w: %q is not a directory", ErrInvalidContainer, cleaned)
	}
	absRoot, err := filepath.Abs(cleaned)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidContainer, err)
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
		return nil, err
	}

	var trialDirs []string
	for relDir, files := range dirFiles {
		if relDir == "." {
			continue
		}
		base := path.Base(relDir)
		if base == "agent" || base == "verifier" || base == "trajectories" || base == "logs" {
			continue
		}
		if files["result.json"] || isHarborTrialDir(files) {
			trialDirs = append(trialDirs, relDir)
		}
	}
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

	plan := &harborTreePlan{
		rawRoot:     rawRoot,
		absRoot:     absRoot,
		rootInfo:    rootInfo,
		dirFiles:    dirFiles,
		dirModTimes: dirModTimes,
	}

	if len(filteredTrials) == 0 {
		rootEntries := dirFiles["."]
		if !rootEntries["result.json"] && !isHarborTrialDir(rootEntries) {
			return nil, fmt.Errorf("%w: directory %q contains no Harbor trial or job files", ErrInvalidContainer, rawRoot)
		}
		plan.singleRootTrial = true
		return plan, nil
	}

	rootEntries := dirFiles["."]
	if rootEntries["config.json"] || rootEntries["result.json"] {
		plan.jobs = []harborJobSpec{{relDir: ".", trialRelDirs: filteredTrials}}
		return plan, nil
	}

	var jobOrder []string
	trialsByJob := map[string][]string{}
	allHaveNestedJobDir := true
	for _, relDir := range filteredTrials {
		parent := path.Dir(relDir)
		if parent == "." {
			allHaveNestedJobDir = false
			break
		}
		if _, exists := trialsByJob[parent]; !exists {
			jobOrder = append(jobOrder, parent)
		}
		trialsByJob[parent] = append(trialsByJob[parent], relDir)
	}

	anyParentHasJobMeta := false
	if allHaveNestedJobDir {
		for _, jobRel := range jobOrder {
			if dirFiles[jobRel]["config.json"] || dirFiles[jobRel]["result.json"] {
				anyParentHasJobMeta = true
				break
			}
		}
	}

	if allHaveNestedJobDir && anyParentHasJobMeta {
		plan.jobs = make([]harborJobSpec, 0, len(jobOrder))
		for _, jobRel := range jobOrder {
			plan.jobs = append(plan.jobs, harborJobSpec{relDir: jobRel, trialRelDirs: trialsByJob[jobRel]})
		}
		return plan, nil
	}

	plan.jobs = []harborJobSpec{{relDir: ".", trialRelDirs: filteredTrials}}
	return plan, nil
}

func streamHarborDir(
	ctx context.Context,
	rawRoot string,
	stem string,
	explicitDisplay string,
	sourcePath *string,
	emit func(ExperimentBatch) error,
) error {
	return streamHarborDirWithLimits(ctx, rawRoot, stem, explicitDisplay, sourcePath, defaultHarborLimits(), emit)
}

func streamHarborDirWithLimits(
	ctx context.Context,
	rawRoot string,
	stem string,
	explicitDisplay string,
	sourcePath *string,
	limits harborLimits,
	emit func(ExperimentBatch) error,
) error {
	plan, err := planHarborTree(ctx, rawRoot)
	if err != nil {
		return err
	}
	tracker := newHarborReadTracker(limits)

	if plan.singleRootTrial {
		trial, _, _, tErr := loadHarborTrialFilesBounded(ctx, plan.absRoot, ".", filepath.Base(plan.absRoot), plan.dirFiles["."], plan.dirModTimes["."], tracker, true)
		if tErr != nil {
			return tErr
		}
		if trial.RowDecodeError != nil {
			return fmt.Errorf("%w: %w", ErrInvalidContainer, trial.RowDecodeError)
		}
		if !looksLikeHarborTrial(trial) {
			return fmt.Errorf("%w: directory %q does not match Harbor trial structure", ErrInvalidContainer, rawRoot)
		}
		rootName := filepath.Base(plan.absRoot)
		if explicitDisplay != "" || strings.TrimSpace(rootName) == "" {
			rootName = stem
		}
		batches, mapErr := MapHarborBundle(HarborJobBundle{
			RootName:      rootName,
			RootPath:      plan.absRoot,
			ObservedNanos: modTimeNanos(plan.rootInfo.ModTime()),
			Trials:        []HarborTrialFiles{trial},
		}, sourcePath)
		if mapErr != nil {
			return mapErr
		}
		for _, b := range batches {
			if err := emit(b); err != nil {
				return err
			}
		}
		return nil
	}

	multiJob := len(plan.jobs) > 1
	for _, job := range plan.jobs {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := streamHarborJob(ctx, plan, job, multiJob, stem, explicitDisplay, sourcePath, tracker, emit); err != nil {
			return err
		}
	}
	return nil
}

func streamHarborJob(
	ctx context.Context,
	plan *harborTreePlan,
	job harborJobSpec,
	multiJob bool,
	stem string,
	explicitDisplay string,
	sourcePath *string,
	tracker *harborReadTracker,
	emit func(ExperimentBatch) error,
) error {
	jobAbs := plan.absRoot
	rootName := filepath.Base(plan.absRoot)
	if job.relDir != "." {
		jobAbs = filepath.Join(plan.absRoot, filepath.FromSlash(job.relDir))
		rootName = path.Base(job.relDir)
	}
	if !multiJob && (explicitDisplay != "" || strings.TrimSpace(rootName) == "") {
		rootName = stem
	}

	header := HarborJobBundle{
		RootName:      rootName,
		RootPath:      jobAbs,
		ObservedNanos: modTimeNanos(plan.dirModTimes[job.relDir]),
	}
	if header.ObservedNanos == 0 {
		header.ObservedNanos = modTimeNanos(plan.rootInfo.ModTime())
	}
	entries := plan.dirFiles[job.relDir]
	if entries["config.json"] {
		val, _, _, _, cErr := tracker.readJSON(filepath.Join(jobAbs, "config.json"))
		if cErr != nil {
			return fmt.Errorf("%w: job config.json: %w", ErrInvalidContainer, cErr)
		}
		header.JobConfig = val
	}
	if entries["result.json"] {
		val, info, _, _, rErr := tracker.readJSON(filepath.Join(jobAbs, "result.json"))
		if rErr != nil {
			return fmt.Errorf("%w: job result.json: %w", ErrInvalidContainer, rErr)
		}
		header.JobResult = val
		header.ObservedNanos = modTimeNanos(info.ModTime())
	}

	if len(job.trialRelDirs) <= 1 {
		for _, relDir := range job.trialRelDirs {
			fullDir := filepath.Join(plan.absRoot, filepath.FromSlash(relDir))
			relWithinJob := relDir
			if job.relDir != "." && strings.HasPrefix(relDir, job.relDir+"/") {
				relWithinJob = strings.TrimPrefix(relDir, job.relDir+"/")
			}
			trial, _, _, tErr := loadHarborTrialFilesBounded(ctx, fullDir, relWithinJob, path.Base(relDir), plan.dirFiles[relDir], plan.dirModTimes[relDir], tracker, true)
			if tErr != nil {
				return tErr
			}
			header.Trials = append(header.Trials, trial)
		}
		if len(header.Trials) == 1 && header.Trials[0].RowDecodeError != nil && !header.JobConfig.IsRecorded() && !header.JobResult.IsRecorded() {
			return fmt.Errorf("%w: %w", ErrInvalidContainer, header.Trials[0].RowDecodeError)
		}
		batches, mapErr := MapHarborBundle(header, sourcePath)
		if mapErr != nil {
			return mapErr
		}
		for _, b := range batches {
			if err := emit(b); err != nil {
				return err
			}
		}
		return nil
	}

	evaluation := extractHarborEvaluation(header)
	baseName := extractHarborJobName(header, "")
	jobEvalID := extractHarborJobID(header)
	jobConfig := header.JobConfig
	jobMeta := extractHarborJobMetadata(header.JobResult)
	jobStart, jobEnd, jobDur := extractHarborTiming(header.JobResult)
	jobSummaryGrades := extractHarborSummaryGrades(header.JobResult)
	jobDefaultAgent, jobDefaultModel := extractHarborAgentModel(header.JobResult, header.JobConfig, Unrecorded())

	type trialProbe struct {
		relDir       string
		relWithinJob string
		group        harborGroupKey
		obs          uint64
		start        *uint64
		end          *uint64
		origIdx      int
		probeErr     error
		caseRec      *harborCaseRecord
	}

	var groupOrder []harborGroupKey
	grouped := map[harborGroupKey][]trialProbe{}
	var failedProbes []trialProbe
	var caseRecords []*harborCaseRecord

	// Probe trial metadata without retaining decoded Value trees across trials.
	for idx, relDir := range job.trialRelDirs {
		if err := ctx.Err(); err != nil {
			return err
		}
		fullDir := filepath.Join(plan.absRoot, filepath.FromSlash(relDir))
		relWithinJob := relDir
		if job.relDir != "." && strings.HasPrefix(relDir, job.relDir+"/") {
			relWithinJob = strings.TrimPrefix(relDir, job.relDir+"/")
		}
		tEntries := plan.dirFiles[relDir]
		dirName := path.Base(relDir)
		trial, _, _, tErr := loadHarborTrialFilesBounded(ctx, fullDir, relWithinJob, dirName, tEntries, plan.dirModTimes[relDir], tracker, false)
		if tErr != nil {
			return tErr
		}
		obs := trial.ObservedNanos
		if trial.RowDecodeError != nil {
			failedProbes = append(failedProbes, trialProbe{
				relDir:       relDir,
				relWithinJob: relWithinJob,
				obs:          obs,
				origIdx:      idx,
				probeErr:     trial.RowDecodeError,
			})
			continue
		}

		agent, model := extractHarborAgentModel(trial.Result, trial.Config, trial.Trajectory)
		if evaluation == "" {
			for _, src := range []Value{trial.Config, trial.Result, trial.Trajectory.Field("extra", "metadata")} {
				if ds := extractDatasetName(src); ds != "" {
					evaluation = ds
					break
				}
			}
		}

		if agent == "" {
			agent = jobDefaultAgent
		}
		if model == "" {
			model = jobDefaultModel
		}
		caseInput, hasExp := extractHarborCaseInput(trial.Result, trial.Config, trial.Trajectory, dirName)
		caseRec := &harborCaseRecord{
			caseInput:        caseInput,
			taskChecksum:     derefTrim(OptString(trial.Result.Field("task_checksum"))),
			hasExplicitInput: hasExp,
			sortKey:          harborTrialSortKey(relWithinJob, dirName),
			origIdx:          idx,
		}
		caseRecords = append(caseRecords, caseRec)

		start, end, _ := extractHarborTiming(trial.Result)
		key := harborGroupKey{agent: agent, model: model}
		if _, exists := grouped[key]; !exists {
			groupOrder = append(groupOrder, key)
		}
		grouped[key] = append(grouped[key], trialProbe{
			relDir:       relDir,
			relWithinJob: relWithinJob,
			group:        key,
			obs:          obs,
			start:        start,
			end:          end,
			origIdx:      idx,
			caseRec:      caseRec,
		})
	}

	reconcileHarborCaseRecords(caseRecords)
	caseRecords = nil

	if len(failedProbes) > 0 {
		if len(groupOrder) == 0 {
			return fmt.Errorf("%w: %w", ErrInvalidContainer, failedProbes[0].probeErr)
		}
		targetKey := groupOrder[0]
		for _, fp := range failedProbes {
			fp.group = targetKey
			grouped[targetKey] = append(grouped[targetKey], fp)
		}
		sort.Slice(grouped[targetKey], func(i, j int) bool {
			return grouped[targetKey][i].origIdx < grouped[targetKey][j].origIdx
		})
	}

	if evaluation == "" {
		if strings.TrimSpace(rootName) != "" {
			evaluation = strings.TrimSpace(rootName)
		} else {
			evaluation = "harbor"
		}
	}
	if baseName == "" {
		baseName = evaluation
	}

	multiGroup := len(groupOrder) > 1
	batchTrialCap := tracker.limits.maxBatchTrials
	if batchTrialCap <= 0 {
		batchTrialCap = maxHarborTrialBatchCount
	}

	for _, key := range groupOrder {
		probes := grouped[key]
		expName := baseName
		if multiGroup {
			suffix := strings.TrimSpace(strings.Trim(key.agent+"/"+key.model, "/"))
			if suffix != "" {
				expName = baseName + " (" + suffix + ")"
			}
		}

		groupObs := header.ObservedNanos
		var minStart, maxEnd *uint64
		for _, tp := range probes {
			if tp.obs > groupObs {
				groupObs = tp.obs
			}
			if tp.start != nil && (minStart == nil || *tp.start < *minStart) {
				v := *tp.start
				minStart = &v
			}
			if tp.end != nil && (maxEnd == nil || *tp.end > *maxEnd) {
				v := *tp.end
				maxEnd = &v
			}
		}
		start := jobStart
		if start == nil {
			start = minStart
		}
		end := jobEnd
		if end == nil {
			end = maxEnd
		}
		dur := jobDur
		if dur == nil {
			dur = ComputeDuration(start, end)
		}

		firstChunk := true
		chunkResults := make([]ResultInput, 0, min(batchTrialCap, len(probes)))
		var chunkRawBytes, chunkDecodedBytes int64

		flushChunk := func() error {
			if len(chunkResults) == 0 {
				return nil
			}
			exp := ExperimentBatch{
				Evaluation:        evaluation,
				Name:              expName,
				Source:            "harbor",
				SourceEvalID:      jobEvalID,
				SourcePath:        sourcePath,
				Model:             optNonEmpty(key.model),
				Agent:             optNonEmpty(key.agent),
				ObservedTimestamp: groupObs,
				Results:           chunkResults,
			}
			if firstChunk {
				exp.Config = jobConfig
				exp.Metadata = jobMeta
				exp.StartTime = start
				exp.EndTime = end
				exp.Duration = dur
				if !multiGroup {
					exp.SummaryGrades = jobSummaryGrades
					applyHarborHeaderTotals(&exp, header.JobResult)
				}
				firstChunk = false
			}
			chunkResults = make([]ResultInput, 0, min(batchTrialCap, len(probes)))
			chunkRawBytes = 0
			chunkDecodedBytes = 0
			return emit(exp)
		}

		for idx, tp := range probes {
			if tp.probeErr != nil {
				if len(chunkResults) > 0 && len(chunkResults) >= batchTrialCap {
					if err := flushChunk(); err != nil {
						return err
					}
				}
				ord := uint64(idx)
				chunkResults = append(chunkResults, ResultInput{Ordinal: &ord, RowError: tp.probeErr})
				continue
			}
			fullDir := filepath.Join(plan.absRoot, filepath.FromSlash(tp.relDir))
			trial, rawB, decB, tErr := loadHarborTrialFilesBounded(ctx, fullDir, tp.relWithinJob, path.Base(tp.relDir), plan.dirFiles[tp.relDir], plan.dirModTimes[tp.relDir], tracker, true)
			if tErr != nil {
				return tErr
			}
			if len(chunkResults) > 0 && (len(chunkResults) >= batchTrialCap ||
				(tracker.limits.maxBatchRaw > 0 && chunkRawBytes+rawB > tracker.limits.maxBatchRaw) ||
				(tracker.limits.maxBatchDecoded > 0 && chunkDecodedBytes+decB > tracker.limits.maxBatchDecoded)) {
				if err := flushChunk(); err != nil {
					return err
				}
			}
			chunkRawBytes += rawB
			chunkDecodedBytes += decB
			if trial.RowDecodeError != nil {
				ord := uint64(idx)
				chunkResults = append(chunkResults, ResultInput{Ordinal: &ord, RowError: trial.RowDecodeError})
				continue
			}
			var res ResultInput
			if tp.caseRec != nil && tp.caseRec.reconciled {
				res = mapHarborTrialWithCase(trial, tp.caseRec.caseInput, uint64(idx))
			} else {
				res = mapHarborTrial(trial, uint64(idx))
			}
			chunkResults = append(chunkResults, res)
		}
		if err := flushChunk(); err != nil {
			return err
		}
	}
	return nil
}

func readHarborRewardDetailsFile(verifierDir string, curTrialDecoded int64, tracker *harborReadTracker) (Value, int64, int64) {
	vInfo, err := os.Lstat(verifierDir)
	if err != nil || vInfo.Mode()&os.ModeSymlink != 0 || !vInfo.IsDir() {
		return Unrecorded(), 0, 0
	}
	f, info, absPath, err := openRegularFile(filepath.Join(verifierDir, "reward-details.json"))
	if err != nil {
		return Unrecorded(), 0, 0
	}
	defer f.Close()

	capBytes := maxHarborRewardDetailsBytes
	if tracker.limits.maxArtifactRaw > 0 && tracker.limits.maxArtifactRaw < capBytes {
		capBytes = tracker.limits.maxArtifactRaw
	}
	_, alreadyCounted := tracker.countedRaw[absPath]
	if info.Size() > capBytes || (!alreadyCounted && tracker.limits.maxTotalRaw > 0 && info.Size() > tracker.limits.maxTotalRaw-tracker.totalRaw) {
		return Unrecorded(), 0, 0
	}
	raw, err := io.ReadAll(io.LimitReader(f, capBytes+1))
	if err != nil || int64(len(raw)) > capBytes {
		return Unrecorded(), 0, 0
	}
	rawB := int64(len(raw))
	if !alreadyCounted && tracker.limits.maxTotalRaw > 0 && rawB > tracker.limits.maxTotalRaw-tracker.totalRaw {
		return Unrecorded(), 0, 0
	}
	val, err := DecodeJSONValue(raw)
	raw = nil
	if err != nil {
		return Unrecorded(), 0, 0
	}
	decB := approxDecodedValueBytes(val)
	if tracker.limits.maxTrialDecoded > 0 && (decB > tracker.limits.maxTrialDecoded || decB > tracker.limits.maxTrialDecoded-curTrialDecoded) {
		return Unrecorded(), 0, 0
	}
	if !isHarborRewardDetails(val) {
		return Unrecorded(), 0, 0
	}
	if err := tracker.accountRawFile(absPath, rawB); err != nil {
		return Unrecorded(), 0, 0
	}
	if alreadyCounted {
		return val, 0, decB
	}
	return val, rawB, decB
}

func loadHarborTrialFilesBounded(ctx context.Context, fullDir, relDir, dirName string, entries map[string]bool, dirMod time.Time, tracker *harborReadTracker, includeRewardDetails bool) (HarborTrialFiles, int64, int64, error) {
	if err := ctx.Err(); err != nil {
		return HarborTrialFiles{}, 0, 0, err
	}
	trial := HarborTrialFiles{
		DirName:       dirName,
		RelPath:       relDir,
		ObservedNanos: modTimeNanos(dirMod),
	}
	var rawTotal, decTotal int64
	readOptJSON := func(relFile string) (Value, error) {
		if !entries[relFile] {
			return Unrecorded(), nil
		}
		p := filepath.Join(fullDir, filepath.FromSlash(relFile))
		v, info, rawB, decB, err := tracker.readJSON(p)
		if err != nil {
			return Unrecorded(), err
		}
		rawTotal += rawB
		decTotal += decB
		if tracker.limits.maxTrialDecoded > 0 && decTotal > tracker.limits.maxTrialDecoded {
			return Unrecorded(), fmt.Errorf("%w: %w: decoded Harbor trial %q exceeds %d bytes", ErrInvalidContainer, errHarborBudgetExceeded, relDir, tracker.limits.maxTrialDecoded)
		}
		if ts := modTimeNanos(info.ModTime()); ts > trial.ObservedNanos {
			trial.ObservedNanos = ts
		}
		return v, nil
	}

	var err error
	if trial.Config, err = readOptJSON("config.json"); err != nil {
		if errors.Is(err, errHarborBudgetExceeded) {
			return HarborTrialFiles{}, 0, 0, err
		}
		trial.RowDecodeError = fmt.Errorf("%s/config.json: %w", relDir, err)
		return trial, rawTotal, decTotal, nil
	}
	if trial.Result, err = readOptJSON("result.json"); err != nil {
		if errors.Is(err, errHarborBudgetExceeded) {
			return HarborTrialFiles{}, 0, 0, err
		}
		trial.RowDecodeError = fmt.Errorf("%s/result.json: %w", relDir, err)
		return trial, rawTotal, decTotal, nil
	}
	var trajCandidateDir string
	for _, trajCandidate := range []string{"trajectory.json", "agent/trajectory.json", "trajectories/trajectory.json"} {
		if entries[trajCandidate] {
			if trial.Trajectory, err = readOptJSON(trajCandidate); err != nil {
				if errors.Is(err, errHarborBudgetExceeded) {
					return HarborTrialFiles{}, 0, 0, err
				}
				trial.RowDecodeError = fmt.Errorf("%s/%s: %w", relDir, trajCandidate, err)
				return trial, rawTotal, decTotal, nil
			}
			trajCandidateDir = path.Dir(trajCandidate)
			break
		}
	}
	if trial.Trajectory.IsRecorded() {
		subTrajs, subErr := loadHarborSubagentTrajectories(ctx, fullDir, trajCandidateDir, trial.Trajectory, &rawTotal, &decTotal, tracker)
		if subErr != nil {
			if errors.Is(subErr, errHarborBudgetExceeded) {
				return HarborTrialFiles{}, 0, 0, subErr
			}
			trial.RowDecodeError = fmt.Errorf("%s subagent trajectory: %w", relDir, subErr)
			return trial, rawTotal, decTotal, nil
		}
		if len(subTrajs) > 0 {
			trial.SubagentTrajectories = subTrajs
		}
	}
	for _, rewJSON := range []string{"verifier/reward.json", "reward.json"} {
		if entries[rewJSON] {
			if trial.RewardJSON, err = readOptJSON(rewJSON); err != nil {
				if errors.Is(err, errHarborBudgetExceeded) {
					return HarborTrialFiles{}, 0, 0, err
				}
				trial.RowDecodeError = fmt.Errorf("%s/%s: %w", relDir, rewJSON, err)
				return trial, rawTotal, decTotal, nil
			}
			break
		}
	}
	for _, rewTxt := range []string{"verifier/reward.txt", "reward.txt"} {
		if entries[rewTxt] {
			txt, info, rawB, readErr := tracker.readText(filepath.Join(fullDir, filepath.FromSlash(rewTxt)))
			if readErr != nil {
				if errors.Is(readErr, errHarborBudgetExceeded) {
					return HarborTrialFiles{}, 0, 0, readErr
				}
				trial.RowDecodeError = fmt.Errorf("%s/%s: %w", relDir, rewTxt, readErr)
				return trial, rawTotal, decTotal, nil
			}
			rawTotal += rawB
			decTotal += int64(len(txt))
			if ts := modTimeNanos(info.ModTime()); ts > trial.ObservedNanos {
				trial.ObservedNanos = ts
			}
			trial.RewardText = &txt
			break
		}
	}
	if includeRewardDetails && entries["verifier/reward-details.json"] {
		if err := ctx.Err(); err != nil {
			return HarborTrialFiles{}, 0, 0, err
		}
		val, rawB, decB := readHarborRewardDetailsFile(filepath.Join(fullDir, "verifier"), decTotal, tracker)
		if val.IsRecorded() {
			trial.RewardDetails = val
			rawTotal += rawB
			decTotal += decB
		}
	}
	return trial, rawTotal, decTotal, nil
}

const maxHarborSubagentLoadDepth = 8

func collectATIFSubagentTrajectoryPaths(v Value) []string {
	var out []string
	var walk func(cur Value)
	walk = func(cur Value) {
		switch cur.Kind() {
		case KindMap:
			m, _ := cur.AsMap()
			if ref, ok := m["subagent_trajectory_ref"]; ok {
				appendRef := func(item Value) {
					if p := OptString(item.Field("trajectory_path", "path")); p != nil {
						out = append(out, *p)
					}
				}
				switch ref.Kind() {
				case KindMap:
					appendRef(ref)
				case KindArray:
					if items, ok := ref.AsArray(); ok {
						for _, item := range items {
							appendRef(item)
						}
					}
				}
			}
			for _, child := range m {
				walk(child)
			}
		case KindArray:
			items, _ := cur.AsArray()
			for _, item := range items {
				walk(item)
			}
		}
	}
	walk(v)
	return out
}

func sanitizeHarborSubagentRelPath(raw string) (string, bool) {
	slashed := strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	if slashed == "" || strings.HasPrefix(slashed, "/") || filepath.IsAbs(raw) {
		return "", false
	}
	cleaned := path.Clean(slashed)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", false
	}
	for _, seg := range strings.Split(cleaned, "/") {
		if seg == "" || seg == "." || seg == ".." || strings.HasPrefix(seg, ".") {
			return "", false
		}
	}
	return cleaned, true
}

func checkSymlinkFreeSubpath(baseDir, relPath string) (string, os.FileInfo, error) {
	cur := baseDir
	parts := strings.Split(relPath, "/")
	for i, part := range parts {
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		if err != nil {
			return "", nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", nil, fmt.Errorf("%w: symlink %q is not allowed", ErrInvalidContainer, relPath)
		}
		if i < len(parts)-1 && !info.IsDir() {
			return "", nil, fs.ErrNotExist
		}
		if i == len(parts)-1 {
			if !info.Mode().IsRegular() {
				return "", nil, fs.ErrNotExist
			}
			return cur, info, nil
		}
	}
	return "", nil, fs.ErrNotExist
}

func loadHarborSubagentTrajectories(
	ctx context.Context,
	fullDir string,
	trajDir string,
	rootTraj Value,
	rawTotal *int64,
	decTotal *int64,
	tracker *harborReadTracker,
) (map[string]Value, error) {
	out := map[string]Value{}
	visited := map[string]bool{}

	var loadNested func(traj Value, baseSubDir string, depth int) error
	loadNested = func(traj Value, baseSubDir string, depth int) error {
		if depth >= maxHarborSubagentLoadDepth {
			return nil
		}
		for _, rawPath := range collectATIFSubagentTrajectoryPaths(traj) {
			if err := ctx.Err(); err != nil {
				return err
			}
			cleaned, ok := sanitizeHarborSubagentRelPath(rawPath)
			if !ok {
				continue
			}
			candidates := []string{cleaned}
			if baseSubDir != "" && baseSubDir != "." {
				alt := path.Clean(baseSubDir + "/" + cleaned)
				if alt != cleaned {
					candidates = append(candidates, alt)
				}
			}
			for _, cand := range candidates {
				if visited[cand] {
					break
				}
				fullPath, _, err := checkSymlinkFreeSubpath(fullDir, cand)
				if err != nil {
					if errors.Is(err, fs.ErrNotExist) {
						continue
					}
					return err
				}
				visited[cand] = true
				val, _, rawB, decB, readErr := tracker.readJSON(fullPath)
				if readErr != nil {
					return readErr
				}
				*rawTotal += rawB
				*decTotal += decB
				if tracker.limits.maxTrialDecoded > 0 && *decTotal > tracker.limits.maxTrialDecoded {
					return fmt.Errorf("%w: %w: decoded Harbor trial exceeds %d bytes", ErrInvalidContainer, errHarborBudgetExceeded, tracker.limits.maxTrialDecoded)
				}
				out[rawPath] = val
				out[cleaned] = val
				out[cand] = val
				if err := loadNested(val, path.Dir(cand), depth+1); err != nil {
					return err
				}
				break
			}
		}
		return nil
	}

	if err := loadNested(rootTraj, trajDir, 0); err != nil {
		return nil, err
	}
	return out, nil
}

func modTimeNanos(t time.Time) uint64 {
	if t.IsZero() || t.UnixNano() <= 0 {
		return 0
	}
	return uint64(t.UnixNano())
}

const (
	parquetCumulativeAllocFactor int64 = 8
	parquetMinRowDecodedBytes    int64 = 64
	parquetMinCellDecodedBytes   int64 = 8
)

type parquetMemoryCapError struct {
	msg string
}

type parquetTrackingAllocator struct {
	base          memory.Allocator
	maxLive       int64
	maxCumulative int64
	mu            sync.Mutex
	live          int64
	peak          int64
	cumulative    int64
	exceeded      bool
}

func parquetCumulativeAllocCap(maxUncompressedBytes int64) int64 {
	if maxUncompressedBytes <= 0 {
		return 0
	}
	if maxUncompressedBytes > math.MaxInt64/parquetCumulativeAllocFactor {
		return math.MaxInt64
	}
	return maxUncompressedBytes * parquetCumulativeAllocFactor
}

func newParquetTrackingAllocator(base memory.Allocator, maxLive, maxCumulative int64) *parquetTrackingAllocator {
	if base == nil {
		base = memory.DefaultAllocator
	}
	return &parquetTrackingAllocator{
		base:          base,
		maxLive:       maxLive,
		maxCumulative: maxCumulative,
	}
}

func (a *parquetTrackingAllocator) Allocate(size int) []byte {
	a.mu.Lock()
	defer a.mu.Unlock()
	if size < 0 {
		a.exceeded = true
		panic(parquetMemoryCapError{msg: "Parquet buffer allocation cannot be negative"})
	}
	sz := int64(size)
	if a.maxLive > 0 && sz > a.maxLive-a.live {
		a.exceeded = true
		panic(parquetMemoryCapError{msg: fmt.Sprintf("Parquet live allocation exceeds %d bytes", a.maxLive)})
	}
	if a.maxCumulative > 0 && sz > a.maxCumulative-a.cumulative {
		a.exceeded = true
		panic(parquetMemoryCapError{msg: fmt.Sprintf("Parquet cumulative allocation exceeds %d bytes", a.maxCumulative)})
	}
	out := a.base.Allocate(size)
	a.live += sz
	if a.live > a.peak {
		a.peak = a.live
	}
	a.cumulative += sz
	return out
}

func (a *parquetTrackingAllocator) Reallocate(size int, b []byte) []byte {
	a.mu.Lock()
	defer a.mu.Unlock()
	if size < 0 {
		a.exceeded = true
		panic(parquetMemoryCapError{msg: "Parquet buffer reallocation cannot be negative"})
	}
	oldSize := int64(len(b))
	newSize := int64(size)
	if newSize > oldSize {
		delta := newSize - oldSize
		if a.maxLive > 0 && delta > a.maxLive-a.live {
			a.exceeded = true
			panic(parquetMemoryCapError{msg: fmt.Sprintf("Parquet live allocation exceeds %d bytes", a.maxLive)})
		}
		if a.maxCumulative > 0 && delta > a.maxCumulative-a.cumulative {
			a.exceeded = true
			panic(parquetMemoryCapError{msg: fmt.Sprintf("Parquet cumulative allocation exceeds %d bytes", a.maxCumulative)})
		}
		out := a.base.Reallocate(size, b)
		a.live += delta
		if a.live > a.peak {
			a.peak = a.live
		}
		a.cumulative += delta
		return out
	}

	out := a.base.Reallocate(size, b)
	shrink := oldSize - newSize
	if shrink >= a.live {
		a.live = 0
	} else {
		a.live -= shrink
	}
	return out
}

func (a *parquetTrackingAllocator) Free(b []byte) {
	a.mu.Lock()
	freed := int64(len(b))
	if freed >= a.live {
		a.live = 0
	} else if freed > 0 {
		a.live -= freed
	}
	a.mu.Unlock()
	a.base.Free(b)
}

func (a *parquetTrackingAllocator) checkBounds() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.exceeded {
		return fmt.Errorf("%w: Parquet memory cap exceeded", ErrInvalidContainer)
	}
	if a.maxLive > 0 && (a.live > a.maxLive || a.peak > a.maxLive) {
		return fmt.Errorf("%w: Parquet live allocation exceeds %d bytes", ErrInvalidContainer, a.maxLive)
	}
	if a.maxCumulative > 0 && a.cumulative > a.maxCumulative {
		return fmt.Errorf("%w: Parquet cumulative allocation exceeds %d bytes", ErrInvalidContainer, a.maxCumulative)
	}
	return nil
}

func saturatingAddInt64(a, b int64) int64 {
	if b > 0 && a > math.MaxInt64-b {
		return math.MaxInt64
	}
	return a + b
}

func approxDecodedValueBytes(v Value) int64 {
	switch v.kind {
	case KindString:
		return max(parquetMinCellDecodedBytes, int64(len(v.str)))
	case KindBytes:
		return max(parquetMinCellDecodedBytes, int64(len(v.bytes)))
	case KindArray:
		sum := parquetMinCellDecodedBytes
		for _, item := range v.arr {
			sum = saturatingAddInt64(sum, approxDecodedValueBytes(item))
		}
		return sum
	case KindMap:
		sum := parquetMinCellDecodedBytes
		for k, child := range v.obj {
			entryBytes := saturatingAddInt64(int64(len(k)), approxDecodedValueBytes(child))
			sum = saturatingAddInt64(sum, entryBytes)
		}
		return sum
	default:
		return parquetMinCellDecodedBytes
	}
}

// streamParquetFile reads a verified local Parquet file in bounded Arrow record batches
// using pure-Go arrow-go/v18 Parquet readers and converts rows into map[string]Value.
func streamParquetFile(
	ctx context.Context,
	rawPath string,
	batchSize int,
	onChunk func(rows []map[string]Value, modTimeNanos uint64) error,
) error {
	return streamParquetFileWithLimits(
		ctx,
		rawPath,
		batchSize,
		maxParquetUncompressedBytes,
		maxParquetColumns,
		onChunk,
	)
}

func streamParquetFileWithLimits(
	ctx context.Context,
	rawPath string,
	batchSize int,
	maxUncompressedBytes int64,
	maxColumns int,
	onChunk func(rows []map[string]Value, modTimeNanos uint64) error,
) (retErr error) {
	defer func() {
		if rec := recover(); rec != nil {
			if capErr, ok := rec.(parquetMemoryCapError); ok {
				retErr = fmt.Errorf("%w: %s", ErrInvalidContainer, capErr.msg)
				return
			}
			panic(rec)
		}
	}()

	if err := ctx.Err(); err != nil {
		return err
	}
	f, info, _, err := openRegularFile(rawPath)
	if err != nil {
		return err
	}
	defer f.Close()

	if info.Size() < 8 {
		return fmt.Errorf("%w: file too small to be Parquet", ErrInvalidContainer)
	}
	var head, tail [4]byte
	if _, err := f.ReadAt(head[:], 0); err != nil || !bytes.Equal(head[:], parquetMagic) {
		return fmt.Errorf("%w: missing leading PAR1 magic", ErrInvalidContainer)
	}
	if _, err := f.ReadAt(tail[:], info.Size()-4); err != nil || !bytes.Equal(tail[:], parquetMagic) {
		return fmt.Errorf("%w: missing trailing PAR1 magic", ErrInvalidContainer)
	}

	if batchSize <= 0 {
		batchSize = MaxResultsPerRecord
	}

	alloc := newParquetTrackingAllocator(
		memory.DefaultAllocator,
		maxUncompressedBytes,
		parquetCumulativeAllocCap(maxUncompressedBytes),
	)
	readProps := parquet.NewReaderProperties(alloc)
	readProps.BufferedStreamEnabled = true
	readProps.PageStreamingEnabled = true
	readProps.MaxCompressedPageSize = maxParquetCompressedPageBytes
	readProps.MaxUncompressedPageSize = maxParquetUncompressedPageSize

	pr, err := pqfile.NewParquetReader(f, pqfile.WithReadProps(readProps))
	if err != nil {
		return fmt.Errorf("%w: open Parquet reader: %w", ErrInvalidContainer, err)
	}
	defer pr.Close()
	if err := alloc.checkBounds(); err != nil {
		return err
	}

	meta := pr.MetaData()
	if meta == nil || meta.Schema == nil {
		return fmt.Errorf("%w: missing Parquet metadata", ErrInvalidContainer)
	}
	numLeafCols := meta.Schema.NumColumns()
	if numLeafCols < 0 || (maxColumns > 0 && numLeafCols > maxColumns) {
		return fmt.Errorf("%w: Parquet leaf column count %d exceeds limit %d", ErrInvalidContainer, numLeafCols, maxColumns)
	}

	var totalUncompressed int64
	var totalRows int64
	for rg := 0; rg < meta.NumRowGroups(); rg++ {
		rgMeta := meta.RowGroup(rg)
		rgRows := rgMeta.NumRows()
		if rgRows < 0 || rgRows > math.MaxInt64-totalRows {
			return fmt.Errorf("%w: invalid Parquet row count in row group %d", ErrInvalidContainer, rg)
		}
		totalRows += rgRows

		rgSize := rgMeta.TotalByteSize()
		if rgSize < 0 {
			return fmt.Errorf("%w: negative Parquet row group byte size in row group %d", ErrInvalidContainer, rg)
		}
		rgCols := rgMeta.NumColumns()
		if rgCols < 0 || (maxColumns > 0 && rgCols > maxColumns) {
			return fmt.Errorf("%w: invalid Parquet column count %d in row group %d", ErrInvalidContainer, rgCols, rg)
		}
		var colUncompressedSum int64
		for colIdx := 0; colIdx < rgCols; colIdx++ {
			cc, ccErr := rgMeta.ColumnChunk(colIdx)
			if ccErr != nil {
				return fmt.Errorf("%w: Parquet row group %d column %d metadata: %w", ErrInvalidContainer, rg, colIdx, ccErr)
			}
			ccUncompressed := cc.TotalUncompressedSize()
			if ccUncompressed < 0 || cc.TotalCompressedSize() < 0 || cc.NumValues() < 0 {
				return fmt.Errorf("%w: negative Parquet column chunk metadata in row group %d column %d", ErrInvalidContainer, rg, colIdx)
			}
			if maxUncompressedBytes > 0 && ccUncompressed > maxUncompressedBytes-colUncompressedSum {
				return fmt.Errorf("%w: Parquet uncompressed size exceeds %d bytes", ErrInvalidContainer, maxUncompressedBytes)
			}
			colUncompressedSum += ccUncompressed
		}

		effectiveRGBytes := max(rgSize, colUncompressedSum)
		if maxUncompressedBytes > 0 && effectiveRGBytes > maxUncompressedBytes-totalUncompressed {
			return fmt.Errorf("%w: Parquet uncompressed size exceeds %d bytes", ErrInvalidContainer, maxUncompressedBytes)
		}
		totalUncompressed += effectiveRGBytes
	}

	fr, err := pqarrow.NewFileReader(
		pr,
		pqarrow.ArrowReadProperties{
			Parallel:  false,
			BatchSize: int64(batchSize),
		},
		alloc,
	)
	if err != nil {
		return fmt.Errorf("%w: open Parquet Arrow reader: %w", ErrInvalidContainer, err)
	}
	if err := alloc.checkBounds(); err != nil {
		return err
	}

	recReader, err := fr.GetRecordReader(ctx, nil, nil)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		return fmt.Errorf("%w: create Parquet record reader: %w", ErrInvalidContainer, err)
	}
	defer recReader.Release()
	if err := alloc.checkBounds(); err != nil {
		return err
	}

	obs := modTimeNanos(info.ModTime())
	buffer := make([]map[string]Value, 0, batchSize)
	emittedAny := false
	var decodedBytes int64

	for recReader.Next() {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := alloc.checkBounds(); err != nil {
			return err
		}
		rec := recReader.RecordBatch()
		schema := rec.Schema()
		nRows := int(rec.NumRows())
		nCols := int(rec.NumCols())
		for rowIdx := 0; rowIdx < nRows; rowIdx++ {
			if err := ctx.Err(); err != nil {
				return err
			}
			if maxUncompressedBytes > 0 && parquetMinRowDecodedBytes > maxUncompressedBytes-decodedBytes {
				return fmt.Errorf("%w: Parquet decoded data exceeds %d bytes", ErrInvalidContainer, maxUncompressedBytes)
			}
			decodedBytes += parquetMinRowDecodedBytes
			rowMap := make(map[string]Value, nCols)
			for colIdx := 0; colIdx < nCols; colIdx++ {
				field := schema.Field(colIdx)
				val, cellErr := arrowFieldValueAt(field, rec.Column(colIdx), rowIdx)
				if cellErr != nil {
					return fmt.Errorf("%w: column %q row %d: %w", ErrInvalidContainer, field.Name, rowIdx, cellErr)
				}
				valBytes := approxDecodedValueBytes(val)
				if maxUncompressedBytes > 0 && valBytes > maxUncompressedBytes-decodedBytes {
					return fmt.Errorf("%w: Parquet decoded data exceeds %d bytes", ErrInvalidContainer, maxUncompressedBytes)
				}
				decodedBytes += valBytes
				rowMap[field.Name] = val
			}
			buffer = append(buffer, rowMap)
			if len(buffer) >= batchSize {
				emittedAny = true
				if cErr := onChunk(buffer, obs); cErr != nil {
					return cErr
				}
				buffer = make([]map[string]Value, 0, batchSize)
			}
		}
	}

	if err := alloc.checkBounds(); err != nil {
		return err
	}

	if rErr := recReader.Err(); rErr != nil {
		if errors.Is(rErr, context.Canceled) || errors.Is(rErr, context.DeadlineExceeded) || ctx.Err() != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return rErr
		}
		return fmt.Errorf("%w: read Parquet file: %w", ErrInvalidContainer, rErr)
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
	durCol := col
	durIdx := idx
	if dict, isDict := col.(*array.Dictionary); isDict {
		durCol = dict.Dictionary()
		durIdx = dict.GetValueIndex(idx)
	}
	if durArr, ok := durCol.(*array.Duration); ok && !durCol.IsNull(durIdx) {
		dt, hasDT := durArr.DataType().(*arrow.DurationType)
		if hasDT {
			raw := int64(durArr.Value(durIdx))
			switch field.Name {
			case "duration_ms", "latency_ms":
				return arrowDurationScaledValue(raw, dt.Unit, arrow.Millisecond)
			case "duration_s", "duration_sec":
				return arrowDurationScaledValue(raw, dt.Unit, arrow.Second)
			}
		}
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
		return Uint64Value(arr.Value(idx)), nil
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
		dt, ok := arr.DataType().(*arrow.DurationType)
		if !ok {
			return Int64Value(int64(arr.Value(idx))), nil
		}
		return arrowDurationToNanosValue(int64(arr.Value(idx)), dt.Unit)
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

func arrowDurationUnitNanos(unit arrow.TimeUnit) (int64, error) {
	switch unit {
	case arrow.Second:
		return 1_000_000_000, nil
	case arrow.Millisecond:
		return 1_000_000, nil
	case arrow.Microsecond:
		return 1_000, nil
	case arrow.Nanosecond:
		return 1, nil
	default:
		return 0, fmt.Errorf("unsupported Arrow duration unit %v", unit)
	}
}

func arrowDurationToNanosValue(raw int64, unit arrow.TimeUnit) (Value, error) {
	mult, err := arrowDurationUnitNanos(unit)
	if err != nil {
		return Unrecorded(), err
	}
	if mult == 1 {
		return Int64Value(raw), nil
	}
	if raw >= 0 {
		u := uint64(raw)
		um := uint64(mult)
		if u > math.MaxUint64/um {
			return Unrecorded(), fmt.Errorf("duration %d (%s) overflows uint64 nanoseconds", raw, unit)
		}
		return Uint64Value(u * um), nil
	}
	if raw < math.MinInt64/mult {
		return Unrecorded(), fmt.Errorf("duration %d (%s) overflows int64 nanoseconds", raw, unit)
	}
	return Int64Value(raw * mult), nil
}

func arrowDurationScaledValue(raw int64, fromUnit, toUnit arrow.TimeUnit) (Value, error) {
	fromNanos, err := arrowDurationUnitNanos(fromUnit)
	if err != nil {
		return Unrecorded(), err
	}
	toNanos, err := arrowDurationUnitNanos(toUnit)
	if err != nil {
		return Unrecorded(), err
	}
	if fromNanos == toNanos {
		return Int64Value(raw), nil
	}
	if fromNanos > toNanos {
		factor := fromNanos / toNanos
		if raw >= 0 {
			u := uint64(raw)
			uf := uint64(factor)
			if u > math.MaxUint64/uf {
				return Unrecorded(), fmt.Errorf("duration %d (%s) overflows uint64 %s", raw, fromUnit, toUnit)
			}
			return Uint64Value(u * uf), nil
		}
		if raw < math.MinInt64/factor {
			return Unrecorded(), fmt.Errorf("duration %d (%s) overflows int64 %s", raw, fromUnit, toUnit)
		}
		return Int64Value(raw * factor), nil
	}
	divisor := toNanos / fromNanos
	if raw%divisor == 0 {
		return Int64Value(raw / divisor), nil
	}
	return Float64Value(float64(raw) / float64(divisor)), nil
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

// readBoundedJSONLLine reads up to maxBytes of a single newline-delimited line.
// When abortOnOverflow is true, it stops reading immediately as soon as maxBytes is exceeded.
// When abortOnOverflow is false, it discards the remainder of the oversized line without allocating.
func readBoundedJSONLLine(ctx context.Context, br *bufio.Reader, maxBytes int, abortOnOverflow bool) ([]byte, bool, error) {
	slice, err := br.ReadSlice('\n')
	if err == nil {
		if len(slice) > maxBytes {
			return nil, true, nil
		}
		return bytes.Clone(slice), false, nil
	}
	if !errors.Is(err, bufio.ErrBufferFull) {
		if len(slice) > 0 && errors.Is(err, io.EOF) {
			if len(slice) > maxBytes {
				return nil, true, io.EOF
			}
			return bytes.Clone(slice), false, io.EOF
		}
		return nil, false, err
	}

	var buf bytes.Buffer
	exceeded := false
	if len(slice) > maxBytes {
		exceeded = true
		if abortOnOverflow {
			return nil, true, nil
		}
	} else {
		buf.Write(slice)
	}

	for {
		if cErr := ctx.Err(); cErr != nil {
			return nil, false, cErr
		}
		part, rErr := br.ReadSlice('\n')
		if !exceeded {
			if buf.Len()+len(part) > maxBytes {
				exceeded = true
				buf.Reset()
				if abortOnOverflow {
					return nil, true, nil
				}
			} else {
				buf.Write(part)
			}
		}
		if rErr == nil {
			if exceeded {
				return nil, true, nil
			}
			return buf.Bytes(), false, nil
		}
		if !errors.Is(rErr, bufio.ErrBufferFull) {
			if exceeded {
				return nil, true, rErr
			}
			return buf.Bytes(), false, rErr
		}
	}
}

// streamJSONLines reads newline-delimited JSON objects in bounded chunks with a per-line byte cap.
// If the first non-empty line is malformed or exceeds maxJSONLLineBytes, it fails the container upfront.
// If a later line fails while sibling lines are valid, RowFault marks that single line for BisectingWrite.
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
	buf := make([]jsonlRow, 0, batchSize)

	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		line, overflowed, err := readBoundedJSONLLine(ctx, br, maxJSONLLineBytes, !seenValid)
		if err != nil && !errors.Is(err, io.EOF) {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return err
			}
			return fmt.Errorf("%w: %w", ErrInvalidContainer, err)
		}
		if overflowed {
			lineErr := fmt.Errorf("JSONL line exceeds %d bytes", maxJSONLLineBytes)
			if !seenValid {
				return fmt.Errorf("%w: %w", ErrInvalidContainer, lineErr)
			}
			buf = append(buf, jsonlRow{RowFault: lineErr})
			if len(buf) >= batchSize {
				if cErr := onChunk(buf); cErr != nil {
					return cErr
				}
				buf = make([]jsonlRow, 0, batchSize)
			}
			if errors.Is(err, io.EOF) {
				break
			}
			continue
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
				if !seenValid {
					return fmt.Errorf("%w: %w", ErrInvalidContainer, rowErr)
				}
				buf = append(buf, jsonlRow{RowFault: rowErr})
			} else {
				seenValid = true
				buf = append(buf, jsonlRow{Value: val})
			}
			if len(buf) >= batchSize {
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
		return fmt.Errorf("%w: empty JSONL input", ErrInvalidContainer)
	}
	if len(buf) > 0 {
		return onChunk(buf)
	}
	return nil
}
