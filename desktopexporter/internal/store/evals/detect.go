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

// DetectPathFormat inspects magic bytes, SQLite tables, directory structure, or JSON keys
// to classify path without mutating any state.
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
	f, _, absPath, err := openRegularFile(cleaned)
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

	// 4. JSON / JSONL inspection.
	defer f.Close()
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidContainer, err)
	}
	return detectJSONStreamFormat(ctx, f, ext)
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

func detectJSONStreamFormat(ctx context.Context, r io.Reader, ext string) (SourceFormat, error) {
	var bom [3]byte
	n, _ := io.ReadFull(r, bom[:])
	prefix := bom[:n]
	if n == 3 && bytes.Equal(prefix, []byte{0xef, 0xbb, 0xbf}) {
		prefix = nil
	}
	combined := io.MultiReader(bytes.NewReader(prefix), r)
	dec := json.NewDecoder(combined)
	dec.UseNumber()

	tok, err := dec.Token()
	if err != nil {
		return "", fmt.Errorf("%w: invalid JSON: %w", ErrInvalidContainer, err)
	}
	delim, isDelim := tok.(json.Delim)
	if !isDelim {
		return "", fmt.Errorf("%w: JSON root must be an object or array", ErrInvalidContainer)
	}
	if delim == '[' {
		return FormatGenericJSON, nil
	}
	if delim != '{' {
		return "", fmt.Errorf("%w: unexpected JSON delimiter", ErrInvalidContainer)
	}

	// Parse the first top-level JSON object's keys and top-level values.
	firstMap := map[string]Value{}
	for dec.More() {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		kTok, kErr := dec.Token()
		if kErr != nil {
			return "", fmt.Errorf("%w: invalid JSON object key: %w", ErrInvalidContainer, kErr)
		}
		key, ok := kTok.(string)
		if !ok {
			return "", fmt.Errorf("%w: expected string key in JSON object", ErrInvalidContainer)
		}
		var rawVal any
		if vErr := dec.Decode(&rawVal); vErr != nil {
			return "", fmt.Errorf("%w: invalid JSON value for %q: %w", ErrInvalidContainer, key, vErr)
		}
		val, convErr := ValueFromJSONAny(rawVal)
		if convErr != nil {
			return "", fmt.Errorf("%w: %w", ErrInvalidContainer, convErr)
		}
		firstMap[key] = val
	}
	if endTok, endErr := dec.Token(); endErr != nil || endTok != json.Delim('}') {
		return "", fmt.Errorf("%w: unclosed JSON root object", ErrInvalidContainer)
	}

	if hasOTLPWrapperKey(firstMap) {
		return FormatOTLP, nil
	}

	// Peek whether another root value follows (making this JSONL).
	nextTok, nextErr := dec.Token()
	hasSecondRoot := nextErr == nil && nextTok != nil
	isJSONL := hasSecondRoot || ext == ".jsonl" || ext == ".ndjson"

	firstVal := MapValue(firstMap)
	if isJSONL {
		if looksLikePromptfooRow(firstVal) {
			return FormatPromptfooJSONL, nil
		}
		if hasSecondRoot || looksLikeGenericEvalObject(firstVal) {
			return FormatGenericJSONL, nil
		}
		return FormatUnknownJSON, nil
	}

	if looksLikePromptfooDocument(firstVal) {
		return FormatPromptfooJSON, nil
	}
	if looksLikeInspectDocument(firstVal) {
		return FormatInspectJSON, nil
	}
	if looksLikeHarborDocument(firstVal) {
		return FormatHarborFile, nil
	}
	if looksLikeGenericEvalObject(firstVal) {
		return FormatGenericJSON, nil
	}
	return FormatUnknownJSON, nil
}

func hasOTLPWrapperKey(m map[string]Value) bool {
	for _, k := range []string{"resourceSpans", "resourceLogs", "resourceMetrics", "resourceProfiles"} {
		if _, ok := m[k]; ok {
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

func looksLikePromptfooRow(row Value) bool {
	if row.Kind() != KindMap {
		return false
	}
	if row.Field("gradingResult").Kind() == KindMap {
		return true
	}
	if row.Field("provider").IsRecorded() && row.Field("prompt").IsRecorded() &&
		(row.Field("vars", "testCase", "namedScores", "latencyMs").IsRecorded()) {
		return true
	}
	return false
}

func looksLikeInspectDocument(doc Value) bool {
	evalObj := doc.Field("eval")
	if evalObj.Kind() != KindMap {
		return false
	}
	if !evalObj.NonNullField("eval_id", "task", "task_id").IsRecorded() {
		return false
	}
	return doc.Field("samples", "results", "stats", "plan", "reductions").IsRecorded()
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

func looksLikeGenericEvalObject(doc Value) bool {
	for _, k := range []string{
		"evaluation", "experiment", "cases", "results", "rows", "data", "summary_grades",
		"input", "prompt", "question", "messages", "query",
		"output", "completion", "answer", "prediction",
		"target", "expected", "ground_truth",
		"score", "scores", "grades", "passed",
	} {
		if doc.Field(k).IsRecorded() {
			return true
		}
	}
	return false
}
