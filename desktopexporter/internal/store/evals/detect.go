//go:build evals

package evals

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// SourceFormat identifies the detected container and schema family for an input path.
type SourceFormat string

const (
	FormatOTLP            SourceFormat = "otlp"
	FormatHarborDir       SourceFormat = "harbor_dir"
	FormatHarborFile      SourceFormat = "harbor_file"
	FormatPromptfooSQLite SourceFormat = "promptfoo_sqlite"
	FormatPromptfooJSON   SourceFormat = "promptfoo_json"
	FormatPromptfooJSONL  SourceFormat = "promptfoo_jsonl"
	FormatInspectArchive  SourceFormat = "inspect_archive"
	FormatInspectSQLite   SourceFormat = "inspect_sqlite"
	FormatInspectJSON     SourceFormat = "inspect_json"
	FormatParquet         SourceFormat = "parquet"
	FormatGenericJSON     SourceFormat = "generic_json"
	FormatGenericJSONL    SourceFormat = "generic_jsonl"
	FormatUnknownJSON     SourceFormat = "unknown_json"
)

// IsEvalsFormat reports whether format belongs to an Evals adapter rather than OTLP.
func (f SourceFormat) IsEvalsFormat() bool {
	return f != "" && f != FormatOTLP && f != FormatUnknownJSON
}

// checkPreDetectFileBounds rejects oversized single-document JSON files upfront before
// format detection or full-document decoding runs. Streaming formats (.jsonl, .ndjson,
// Parquet, SQLite, and .eval archives) enforce their own container and stream limits.
func checkPreDetectFileBounds(rawPath string) error {
	normalized, err := normalizeSQLitePath(rawPath)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidContainer, err)
	}
	cleaned := filepath.Clean(normalized)
	info, err := os.Lstat(cleaned)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidContainer, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%w: symlink %q is not supported", ErrInvalidContainer, cleaned)
	}
	if info.IsDir() {
		return nil
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%w: %q is not a regular file or directory", ErrInvalidContainer, cleaned)
	}
	if info.Size() <= maxSingleJSONFileBytes {
		return nil
	}

	ext := strings.ToLower(filepath.Ext(cleaned))
	switch ext {
	case ".eval", ".parquet", ".db", ".sqlite", ".sqlite3", ".jsonl", ".ndjson":
		return nil
	}

	f, _, _, err := openRegularFile(cleaned)
	if err != nil {
		return err
	}
	defer f.Close()

	var prefix [32]byte
	n, readErr := io.ReadFull(f, prefix[:])
	if readErr != nil && !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
		return fmt.Errorf("%w: %w", ErrInvalidContainer, readErr)
	}
	head := prefix[:n]
	if (len(head) >= 16 && bytes.Equal(head[:16], sqliteHeaderMagic)) ||
		(len(head) >= 4 && bytes.Equal(head[:4], parquetMagic)) ||
		hasZipMagic(head) {
		return nil
	}
	return fmt.Errorf("%w: %q exceeds %d bytes", ErrInvalidContainer, rawPath, maxSingleJSONFileBytes)
}

// DetectPathFormat inspects magic bytes, SQLite tables, directory structure, or streaming JSON tokens
// to classify path without materializing full JSON documents in memory.
func DetectPathFormat(ctx context.Context, rawPath string) (SourceFormat, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	normalized, err := normalizeSQLitePath(rawPath)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidContainer, err)
	}
	cleaned := filepath.Clean(normalized)
	info, err := os.Lstat(cleaned)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidContainer, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("%w: symlink %q is not supported", ErrInvalidContainer, cleaned)
	}
	if info.IsDir() {
		return FormatHarborDir, nil
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%w: %q is not a regular file or directory", ErrInvalidContainer, cleaned)
	}

	ext := strings.ToLower(filepath.Ext(cleaned))
	f, finfo, absPath, err := openRegularFile(cleaned)
	if err != nil {
		return "", err
	}
	var prefix [32]byte
	n, readErr := io.ReadFull(f, prefix[:])
	if readErr != nil && !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
		_ = f.Close()
		return "", fmt.Errorf("%w: %w", ErrInvalidContainer, readErr)
	}
	head := prefix[:n]

	// 1. SQLite magic or explicit SQLite extension.
	if len(head) >= 16 && bytes.Equal(head[:16], sqliteHeaderMagic) {
		_ = f.Close()
		return detectSQLiteFormat(ctx, absPath)
	}
	if ext == ".db" || ext == ".sqlite" || ext == ".sqlite3" {
		_ = f.Close()
		return "", fmt.Errorf("%w: %q does not have a valid SQLite header", ErrInvalidContainer, cleaned)
	}

	// 2. Parquet magic or explicit .parquet extension.
	if (len(head) >= 4 && bytes.Equal(head[:4], parquetMagic)) || ext == ".parquet" {
		_ = f.Close()
		return FormatParquet, nil
	}

	// 3. Inspect .eval archive or ZIP magic.
	if ext == ".eval" || hasZipMagic(head) {
		_ = f.Close()
		return FormatInspectArchive, nil
	}

	// 4. Streaming JSON / JSONL token inspection.
	defer f.Close()
	if ext != ".jsonl" && ext != ".ndjson" && finfo.Size() > maxSingleJSONFileBytes {
		return "", fmt.Errorf("%w: %q exceeds %d bytes", ErrInvalidContainer, rawPath, maxSingleJSONFileBytes)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidContainer, err)
	}
	format, err := detectJSONStreamFormat(ctx, f, ext)
	if err != nil {
		return "", err
	}
	if (format == FormatPromptfooJSON || format == FormatInspectJSON || format == FormatHarborFile) && finfo.Size() > maxSingleJSONFileBytes {
		return "", fmt.Errorf("%w: %q exceeds %d bytes", ErrInvalidContainer, rawPath, maxSingleJSONFileBytes)
	}
	return format, nil
}

func hasZipMagic(head []byte) bool {
	if len(head) < 4 {
		return false
	}
	p := head[:4]
	return bytes.Equal(p, zipLocalMagic) || bytes.Equal(p, zipEmptyMagic) || bytes.Equal(p, zipSpannedSign)
}

func detectSQLiteFormat(ctx context.Context, absPath string) (SourceFormat, error) {
	db, err := OpenSQLiteReadOnly(ctx, absPath)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidContainer, err)
	}
	defer db.Close()

	tables, err := sqliteTableNames(ctx, db)
	if err != nil {
		return "", err
	}

	if tables["evals"] {
		cols, colErr := sqliteTableColumns(ctx, db, "evals")
		if colErr != nil {
			return "", colErr
		}
		if tables["eval_results"] || cols["results"] || cols["config"] || cols["prompts"] {
			return FormatPromptfooSQLite, nil
		}
	}

	if tables["eval_logs"] {
		return FormatInspectSQLite, nil
	}
	if tables["samples"] {
		cols, colErr := sqliteTableColumns(ctx, db, "samples")
		if colErr != nil {
			return "", colErr
		}
		if tables["events"] || tables["attachments"] || tables["header"] || tables["eval"] ||
			cols["epoch"] || cols["summary"] || cols["scores"] || cols["data"] {
			return FormatInspectSQLite, nil
		}
	}

	return "", fmt.Errorf("%w: unrecognized SQLite evaluation schema", ErrInvalidContainer)
}

type jsonFieldShape uint8

const (
	jsonFieldAbsent jsonFieldShape = iota
	jsonFieldNull
	jsonFieldBool
	jsonFieldNumber
	jsonFieldString
	jsonFieldArray
	jsonFieldObject
)

type jsonObjectSummary struct {
	hasOTLPWrapper      bool
	fields              map[string]jsonFieldShape
	resultsChildFields  map[string]jsonFieldShape
	evalNonNullChildren map[string]bool
	versionInt          int64
	hasVersionInt       bool
	schemaVersionUpper  string
}

func isOTLPWrapperKeyName(k string) bool {
	switch k {
	case "resourceSpans", "resourceLogs", "resourceMetrics", "resourceProfiles":
		return true
	default:
		return false
	}
}

const maxJSONLDetectionBytes int64 = int64(maxJSONLLineBytes) * 2

var errJSONDetectionLimit = errors.New("JSON stream exceeds maximum detection scan size")

type boundedScanReader struct {
	r         io.Reader
	remaining int64
}

func (b *boundedScanReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if b.remaining <= 0 {
		var probe [1]byte
		n, err := b.r.Read(probe[:])
		if n > 0 {
			return 0, errJSONDetectionLimit
		}
		if err != nil {
			return 0, err
		}
		return 0, io.EOF
	}
	if int64(len(p)) > b.remaining {
		p = p[:b.remaining]
	}
	n, err := b.r.Read(p)
	b.remaining -= int64(n)
	return n, err
}

func detectJSONStreamFormat(ctx context.Context, r io.Reader, ext string) (SourceFormat, error) {
	scanLimit := maxSingleJSONFileBytes
	if ext == ".jsonl" || ext == ".ndjson" {
		scanLimit = maxJSONLDetectionBytes
	}
	return detectJSONStreamFormatBounded(ctx, r, ext, scanLimit)
}

func newJSONStreamDecoder(r io.Reader, maxScanBytes int64) (*json.Decoder, error) {
	if maxScanBytes > 0 {
		r = &boundedScanReader{r: r, remaining: maxScanBytes}
	}
	var bom [3]byte
	n, readErr := io.ReadFull(r, bom[:])
	if readErr != nil && !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
		return nil, fmt.Errorf("%w: %w", ErrInvalidContainer, readErr)
	}
	prefix := bom[:n]
	if n == 3 && bytes.Equal(prefix, []byte{0xef, 0xbb, 0xbf}) {
		prefix = nil
	}
	combined := io.MultiReader(bytes.NewReader(prefix), r)
	dec := json.NewDecoder(combined)
	dec.UseNumber()
	return dec, nil
}

func peekJSONRootIsArray(r io.Reader, maxScanBytes int64) (bool, error) {
	dec, err := newJSONStreamDecoder(r, maxScanBytes)
	if err != nil {
		return false, err
	}
	tok, err := dec.Token()
	if err != nil {
		return false, fmt.Errorf("%w: invalid JSON: %w", ErrInvalidContainer, err)
	}
	delim, isDelim := tok.(json.Delim)
	if !isDelim {
		return false, fmt.Errorf("%w: JSON root must be an object or array", ErrInvalidContainer)
	}
	return delim == '[', nil
}

func detectJSONStreamFormatBounded(ctx context.Context, r io.Reader, ext string, maxScanBytes int64) (SourceFormat, error) {
	dec, err := newJSONStreamDecoder(r, maxScanBytes)
	if err != nil {
		return "", err
	}

	tok, err := dec.Token()
	if err != nil {
		return "", fmt.Errorf("%w: invalid JSON: %w", ErrInvalidContainer, err)
	}
	delim, isDelim := tok.(json.Delim)
	if !isDelim {
		return "", fmt.Errorf("%w: JSON root must be an object or array", ErrInvalidContainer)
	}

	if delim == '[' {
		if !dec.More() {
			endTok, endErr := dec.Token()
			if endErr != nil || endTok != json.Delim(']') {
				return "", fmt.Errorf("%w: unclosed JSON array", ErrInvalidContainer)
			}
			if extraTok, extraErr := dec.Token(); extraErr != io.EOF || extraTok != nil {
				return "", fmt.Errorf("%w: unexpected trailing data after JSON array", ErrInvalidContainer)
			}
			return FormatUnknownJSON, nil
		}
		elemTok, elemErr := dec.Token()
		if elemErr != nil {
			return "", fmt.Errorf("%w: invalid JSON array element: %w", ErrInvalidContainer, elemErr)
		}
		elemDelim, elemIsDelim := elemTok.(json.Delim)
		if !elemIsDelim || elemDelim != '{' {
			// Skip the first scalar/array element and verify the array syntax is valid before classifying as unknown JSON.
			if elemIsDelim {
				if err := skipOpenContainer(ctx, dec, elemDelim); err != nil {
					return "", err
				}
			}
			if err := skipOpenContainer(ctx, dec, '['); err != nil {
				return "", err
			}
			if extraTok, extraErr := dec.Token(); extraErr != io.EOF || extraTok != nil {
				return "", fmt.Errorf("%w: unexpected trailing data after JSON array", ErrInvalidContainer)
			}
			return FormatUnknownJSON, nil
		}

		elemSummary, sumErr := scanJSONObjectSummary(ctx, dec, false)
		if sumErr != nil {
			return "", sumErr
		}
		if !elemSummary.hasOTLPWrapper &&
			(looksLikeGenericEvalSummary(elemSummary) || looksLikePromptfooRowSummary(elemSummary) || looksLikeHarborSummary(elemSummary)) {
			return FormatGenericJSON, nil
		}
		if err := skipOpenContainer(ctx, dec, '['); err != nil {
			return "", err
		}
		if extraTok, extraErr := dec.Token(); extraErr != io.EOF || extraTok != nil {
			return "", fmt.Errorf("%w: unexpected trailing data after JSON array", ErrInvalidContainer)
		}
		return FormatUnknownJSON, nil
	}

	if delim != '{' {
		return "", fmt.Errorf("%w: unexpected JSON delimiter", ErrInvalidContainer)
	}

	summary, err := scanJSONObjectSummary(ctx, dec, true)
	if err != nil {
		return "", err
	}
	if summary.hasOTLPWrapper {
		return FormatOTLP, nil
	}

	nextTok, nextErr := dec.Token()
	if nextErr != nil && !errors.Is(nextErr, io.EOF) {
		return "", fmt.Errorf("%w: invalid trailing JSON token: %w", ErrInvalidContainer, nextErr)
	}
	hasSecondRoot := nextErr == nil && nextTok != nil
	isJSONL := hasSecondRoot || ext == ".jsonl" || ext == ".ndjson"

	if isJSONL {
		if looksLikePromptfooRowSummary(summary) || looksLikePromptfooDocSummary(summary) {
			return FormatPromptfooJSONL, nil
		}
		if looksLikeGenericEvalSummary(summary) || looksLikeHarborSummary(summary) || looksLikeInspectDocSummary(summary) {
			return FormatGenericJSONL, nil
		}
		return FormatUnknownJSON, nil
	}

	if looksLikePromptfooDocSummary(summary) {
		return FormatPromptfooJSON, nil
	}
	if looksLikeInspectDocSummary(summary) {
		return FormatInspectJSON, nil
	}
	if looksLikeHarborSummary(summary) {
		return FormatHarborFile, nil
	}
	if looksLikeGenericEvalSummary(summary) {
		return FormatGenericJSON, nil
	}
	return FormatUnknownJSON, nil
}

func scanJSONObjectSummary(ctx context.Context, dec *json.Decoder, stopOnOTLP bool) (jsonObjectSummary, error) {
	s := jsonObjectSummary{
		fields:              map[string]jsonFieldShape{},
		resultsChildFields:  map[string]jsonFieldShape{},
		evalNonNullChildren: map[string]bool{},
	}
	for dec.More() {
		if err := ctx.Err(); err != nil {
			return s, err
		}
		kTok, kErr := dec.Token()
		if kErr != nil {
			return s, fmt.Errorf("%w: invalid JSON object key: %w", ErrInvalidContainer, kErr)
		}
		key, ok := kTok.(string)
		if !ok {
			return s, fmt.Errorf("%w: expected string key in JSON object", ErrInvalidContainer)
		}
		if isOTLPWrapperKeyName(key) {
			s.hasOTLPWrapper = true
			if stopOnOTLP {
				return s, nil
			}
		}

		switch key {
		case "version":
			shape, num, _, vErr := readJSONValueScalarOrSkip(ctx, dec)
			if vErr != nil {
				return s, vErr
			}
			s.fields[key] = shape
			if shape == jsonFieldNumber {
				if iv, pErr := num.Int64(); pErr == nil {
					s.versionInt = iv
					s.hasVersionInt = true
				}
			}
		case "schema_version":
			shape, _, strVal, vErr := readJSONValueScalarOrSkip(ctx, dec)
			if vErr != nil {
				return s, vErr
			}
			s.fields[key] = shape
			if shape == jsonFieldString {
				trimmed := strings.TrimSpace(strVal)
				if len(trimmed) > 16 {
					trimmed = trimmed[:16]
				}
				s.schemaVersionUpper = strings.ToUpper(trimmed)
			}
		case "results":
			tok, tErr := dec.Token()
			if tErr != nil {
				return s, fmt.Errorf("%w: invalid JSON value for %q: %w", ErrInvalidContainer, key, tErr)
			}
			if d, isD := tok.(json.Delim); isD && d == '{' {
				s.fields[key] = jsonFieldObject
				if err := scanShallowChildFieldShapes(ctx, dec, s.resultsChildFields); err != nil {
					return s, err
				}
			} else {
				shape, sErr := finishJSONTokenShape(ctx, dec, tok)
				if sErr != nil {
					return s, sErr
				}
				s.fields[key] = shape
			}
		case "eval":
			tok, tErr := dec.Token()
			if tErr != nil {
				return s, fmt.Errorf("%w: invalid JSON value for %q: %w", ErrInvalidContainer, key, tErr)
			}
			if d, isD := tok.(json.Delim); isD && d == '{' {
				s.fields[key] = jsonFieldObject
				childShapes := map[string]jsonFieldShape{}
				if err := scanShallowChildFieldShapes(ctx, dec, childShapes); err != nil {
					return s, err
				}
				for ck, cShape := range childShapes {
					if cShape != jsonFieldAbsent && cShape != jsonFieldNull {
						s.evalNonNullChildren[ck] = true
					}
				}
			} else {
				shape, sErr := finishJSONTokenShape(ctx, dec, tok)
				if sErr != nil {
					return s, sErr
				}
				s.fields[key] = shape
			}
		default:
			shape, _, _, vErr := readJSONValueScalarOrSkip(ctx, dec)
			if vErr != nil {
				return s, vErr
			}
			s.fields[key] = shape
		}
	}
	endTok, endErr := dec.Token()
	if endErr != nil || endTok != json.Delim('}') {
		return s, fmt.Errorf("%w: unclosed JSON object", ErrInvalidContainer)
	}
	return s, nil
}

func scanShallowChildFieldShapes(ctx context.Context, dec *json.Decoder, dst map[string]jsonFieldShape) error {
	for dec.More() {
		if err := ctx.Err(); err != nil {
			return err
		}
		kTok, kErr := dec.Token()
		if kErr != nil {
			return fmt.Errorf("%w: invalid nested JSON key: %w", ErrInvalidContainer, kErr)
		}
		key, ok := kTok.(string)
		if !ok {
			return fmt.Errorf("%w: expected nested string key", ErrInvalidContainer)
		}
		shape, _, _, vErr := readJSONValueScalarOrSkip(ctx, dec)
		if vErr != nil {
			return vErr
		}
		dst[key] = shape
	}
	endTok, endErr := dec.Token()
	if endErr != nil || endTok != json.Delim('}') {
		return fmt.Errorf("%w: unclosed nested JSON object", ErrInvalidContainer)
	}
	return nil
}

func readJSONValueScalarOrSkip(ctx context.Context, dec *json.Decoder) (jsonFieldShape, json.Number, string, error) {
	tok, err := dec.Token()
	if err != nil {
		return jsonFieldAbsent, "", "", fmt.Errorf("%w: invalid JSON value: %w", ErrInvalidContainer, err)
	}
	switch v := tok.(type) {
	case nil:
		return jsonFieldNull, "", "", nil
	case bool:
		return jsonFieldBool, "", "", nil
	case json.Number:
		return jsonFieldNumber, v, "", nil
	case float64:
		return jsonFieldNumber, "", "", nil
	case string:
		return jsonFieldString, "", v, nil
	case json.Delim:
		shape, sErr := finishJSONTokenShape(ctx, dec, v)
		return shape, "", "", sErr
	default:
		return jsonFieldAbsent, "", "", fmt.Errorf("%w: unexpected JSON token %T", ErrInvalidContainer, tok)
	}
}

func finishJSONTokenShape(ctx context.Context, dec *json.Decoder, tok json.Token) (jsonFieldShape, error) {
	switch d := tok.(type) {
	case nil:
		return jsonFieldNull, nil
	case bool:
		return jsonFieldBool, nil
	case json.Number, float64:
		return jsonFieldNumber, nil
	case string:
		return jsonFieldString, nil
	case json.Delim:
		if d == '{' {
			if err := skipOpenContainer(ctx, dec, '{'); err != nil {
				return jsonFieldAbsent, err
			}
			return jsonFieldObject, nil
		}
		if d == '[' {
			if err := skipOpenContainer(ctx, dec, '['); err != nil {
				return jsonFieldAbsent, err
			}
			return jsonFieldArray, nil
		}
		return jsonFieldAbsent, fmt.Errorf("%w: unexpected closing delimiter %v", ErrInvalidContainer, d)
	default:
		return jsonFieldAbsent, fmt.Errorf("%w: unexpected JSON token %T", ErrInvalidContainer, tok)
	}
}

func skipOpenContainer(ctx context.Context, dec *json.Decoder, open json.Delim) error {
	depth := 1
	_ = open
	for depth > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		tok, err := dec.Token()
		if err != nil {
			return fmt.Errorf("%w: malformed JSON container: %w", ErrInvalidContainer, err)
		}
		if d, ok := tok.(json.Delim); ok {
			switch d {
			case '{', '[':
				depth++
			case '}', ']':
				depth--
			}
		}
	}
	return nil
}

func (s jsonObjectSummary) hasRecorded(keys ...string) bool {
	for _, k := range keys {
		if s.fields[k] != jsonFieldAbsent {
			return true
		}
	}
	return false
}

func (s jsonObjectSummary) hasNonNull(keys ...string) bool {
	for _, k := range keys {
		sh := s.fields[k]
		if sh != jsonFieldAbsent && sh != jsonFieldNull {
			return true
		}
	}
	return false
}

func looksLikePromptfooDocSummary(s jsonObjectSummary) bool {
	if s.hasNonNull("evalId") && s.hasRecorded("results") {
		return true
	}
	if s.fields["results"] == jsonFieldObject {
		rc := s.resultsChildFields
		if rc["results"] == jsonFieldArray && (rc["prompts"] != jsonFieldAbsent || rc["version"] != jsonFieldAbsent || rc["stats"] != jsonFieldAbsent) {
			return true
		}
		if rc["table"] == jsonFieldObject && (rc["version"] != jsonFieldAbsent || rc["stats"] != jsonFieldAbsent) {
			return true
		}
	}
	if s.fields["results"] == jsonFieldArray && (s.fields["prompts"] == jsonFieldArray || s.fields["table"] == jsonFieldObject) {
		if s.hasVersionInt && (s.versionInt == 2 || s.versionInt == 3) {
			return true
		}
		if s.fields["stats"] == jsonFieldObject && s.fields["prompts"] == jsonFieldArray {
			return true
		}
	}
	return false
}

func looksLikePromptfooRowSummary(s jsonObjectSummary) bool {
	if s.fields["gradingResult"] == jsonFieldObject {
		return true
	}
	if s.hasRecorded("provider") && s.hasRecorded("prompt") &&
		s.hasRecorded("vars", "testCase", "namedScores", "latencyMs") {
		return true
	}
	return false
}

func looksLikeInspectDocSummary(s jsonObjectSummary) bool {
	if s.fields["eval"] != jsonFieldObject {
		return false
	}
	if !s.evalNonNullChildren["eval_id"] && !s.evalNonNullChildren["task"] && !s.evalNonNullChildren["task_id"] {
		return false
	}
	return s.hasRecorded("samples", "results", "stats", "plan", "reductions")
}

func looksLikeHarborSummary(s jsonObjectSummary) bool {
	if strings.HasPrefix(s.schemaVersionUpper, "ATIF") {
		return true
	}
	if s.hasNonNull("trajectory_id") && s.fields["steps"] == jsonFieldArray {
		return true
	}
	if s.hasNonNull("session_id") && s.fields["steps"] == jsonFieldArray && s.hasRecorded("agent") {
		return true
	}
	if s.hasNonNull("task_name") && s.hasRecorded("verifier_result", "agent_result", "trial_name", "exception_info") {
		return true
	}
	return false
}

func looksLikeHarborDocument(doc Value) bool {
	if sv, ok := doc.Field("schema_version").AsString(); ok && strings.HasPrefix(strings.ToUpper(strings.TrimSpace(sv)), "ATIF") {
		return true
	}
	if doc.NonNullField("trajectory_id").IsRecorded() && doc.Field("steps").Kind() == KindArray {
		return true
	}
	if doc.NonNullField("session_id").IsRecorded() && doc.Field("steps").Kind() == KindArray && doc.Field("agent").IsRecorded() {
		return true
	}
	if doc.NonNullField("task_name").IsRecorded() && doc.Field("verifier_result", "agent_result", "trial_name", "exception_info").IsRecorded() {
		return true
	}
	return false
}

func looksLikeHarborTrial(trial HarborTrialFiles) bool {
	if trial.RewardText != nil || trial.RewardJSON.IsRecorded() {
		return true
	}
	if trial.Trajectory.IsRecorded() && (looksLikeHarborDocument(trial.Trajectory) || trial.Trajectory.Field("steps").Kind() == KindArray) {
		return true
	}
	if trial.Result.IsRecorded() {
		if looksLikeHarborDocument(trial.Result) {
			return true
		}
		if trial.Result.Field("reward", "rewards", "verifier_result", "agent_result", "task_name", "trial_name", "agent_info").IsRecorded() {
			return true
		}
	}
	return false
}

func looksLikePromptfooDocument(doc Value) bool {
	if doc.NonNullField("evalId").IsRecorded() && doc.Field("results").IsRecorded() {
		return true
	}
	res := doc.Field("results")
	if res.Kind() == KindMap {
		if res.Field("results").Kind() == KindArray && (res.Field("prompts").IsRecorded() || res.Field("version").IsRecorded() || res.Field("stats").IsRecorded()) {
			return true
		}
		if res.Field("table").Kind() == KindMap && (res.Field("version").IsRecorded() || res.Field("stats").IsRecorded()) {
			return true
		}
	}
	if res.Kind() == KindArray && (doc.Field("prompts").Kind() == KindArray || doc.Field("table").Kind() == KindMap) {
		if v, ok := doc.Field("version").AsInt64(); ok && (v == 2 || v == 3) {
			return true
		}
		if doc.Field("stats").Kind() == KindMap && doc.Field("prompts").Kind() == KindArray {
			return true
		}
	}
	return false
}

var genericEvalKeys = []string{
	"evaluation", "experiment", "cases", "results", "rows", "data", "summary_grades",
	"input", "prompt", "question", "messages", "query",
	"output", "completion", "answer", "prediction",
	"target", "expected", "ground_truth",
	"score", "scores", "grades", "passed",
}

func looksLikeGenericEvalSummary(s jsonObjectSummary) bool {
	return s.hasRecorded(genericEvalKeys...)
}

func looksLikeGenericEvalObject(doc Value) bool {
	for _, k := range genericEvalKeys {
		if doc.Field(k).IsRecorded() {
			return true
		}
	}
	return false
}
