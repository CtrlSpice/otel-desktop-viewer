//go:build evals

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

var (
	cliSQLiteMagic  = []byte("SQLite format 3\x00")
	cliParquetMagic = []byte("PAR1")
	cliZipLocal     = []byte{'P', 'K', 0x03, 0x04}
	cliZipEmpty     = []byte{'P', 'K', 0x05, 0x06}
	cliZipSpanned   = []byte{'P', 'K', 0x07, 0x08}
)

func importSinglePath(ctx context.Context, client *http.Client, endpoint, rawPath string) (int, []string, error) {
	if err := ctx.Err(); err != nil {
		return 0, nil, err
	}

	cleaned := filepath.Clean(rawPath)
	linfo, statErr := os.Lstat(cleaned)
	if statErr != nil {
		return 0, nil, statErr
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return 0, nil, fmt.Errorf("symlink %q is not supported", rawPath)
	}
	if linfo.IsDir() {
		return uploadHarborDirectoryToViewer(ctx, client, endpoint, cleaned)
	}
	if !linfo.Mode().IsRegular() {
		return 0, nil, errors.New("import requires a regular file or Harbor directory")
	}

	isEvals, err := classifyLocalFileForImport(ctx, cleaned)
	if err != nil {
		return 0, nil, err
	}
	if isEvals {
		return uploadSingleEvalFileToViewer(ctx, client, endpoint, cleaned)
	}
	return importOTLPFile(ctx, client, endpoint, rawPath)
}

func classifyLocalFileForImport(ctx context.Context, cleanedPath string) (bool, error) {
	ext := strings.ToLower(filepath.Ext(cleanedPath))
	switch ext {
	case ".eval", ".parquet", ".db", ".sqlite", ".sqlite3":
		return true, nil
	}

	f, err := os.Open(cleanedPath)
	if err != nil {
		return false, err
	}
	defer f.Close()

	var prefix [32]byte
	n, readErr := io.ReadFull(f, prefix[:])
	if readErr != nil && !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
		return false, readErr
	}
	head := prefix[:n]
	if len(head) >= 16 && bytes.Equal(head[:16], cliSQLiteMagic) {
		return true, nil
	}
	if len(head) >= 4 && (bytes.Equal(head[:4], cliParquetMagic) ||
		bytes.Equal(head[:4], cliZipLocal) ||
		bytes.Equal(head[:4], cliZipEmpty) ||
		bytes.Equal(head[:4], cliZipSpanned)) {
		return true, nil
	}

	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return false, err
	}
	return isEvalsJSONStream(ctx, f, ext), nil
}

func isEvalsJSONStream(ctx context.Context, r io.Reader, ext string) bool {
	var bom [3]byte
	n, _ := io.ReadFull(r, bom[:])
	prefix := bom[:n]
	if n == 3 && bytes.Equal(prefix, []byte{0xef, 0xbb, 0xbf}) {
		prefix = nil
	}
	dec := json.NewDecoder(io.MultiReader(bytes.NewReader(prefix), r))
	dec.UseNumber()

	tok, err := dec.Token()
	if err != nil {
		return false
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return false
	}
	if delim == '[' {
		// OTLP JSON files must have root JSON objects, whereas Evals tabular JSON uses arrays.
		var arr []any
		tailDec := json.NewDecoder(io.MultiReader(bytes.NewReader([]byte{'['}), dec.Buffered(), r))
		if tailDec.Decode(&arr) != nil {
			return false
		}
		var trailing any
		if tailDec.Decode(&trailing) != io.EOF {
			return false
		}
		return true
	}
	if delim != '{' {
		return false
	}

	keys := map[string]bool{}
	for dec.More() {
		if ctx.Err() != nil {
			return false
		}
		kTok, kErr := dec.Token()
		if kErr != nil {
			return false
		}
		key, isStr := kTok.(string)
		if !isStr {
			return false
		}
		var skipped json.RawMessage
		if dec.Decode(&skipped) != nil {
			return false
		}
		keys[key] = true
	}
	if endTok, endErr := dec.Token(); endErr != nil || endTok != json.Delim('}') {
		return false
	}

	// OTLP wrappers always stay on the OTLP HTTP receiver path.
	for _, otlpKey := range []string{"resourceSpans", "resourceLogs", "resourceMetrics", "resourceProfiles"} {
		if keys[otlpKey] {
			return false
		}
	}

	for _, evalKey := range []string{
		"evalId", "eval", "gradingResult", "namedScores",
		"task_name", "trajectory_id", "schema_version", "verifier_result", "agent_result",
		"evaluation", "experiment", "cases", "results", "rows", "data", "summary_grades",
		"input", "prompt", "question", "messages", "query",
		"output", "completion", "answer", "prediction",
		"target", "expected", "ground_truth",
		"score", "scores", "grades", "passed",
	} {
		if keys[evalKey] {
			return true
		}
	}

	nextTok, nextErr := dec.Token()
	if nextErr == nil && nextTok != nil && (ext == ".jsonl" || ext == ".ndjson") {
		return true
	}
	return false
}

func buildEvalImportURL(endpoint, fileNameQuery string) (string, error) {
	base, err := url.Parse(endpoint)
	if err != nil || base.Scheme == "" || base.Host == "" {
		return "", fmt.Errorf("invalid viewer endpoint %q", endpoint)
	}
	base.Path = strings.TrimRight(base.Path, "/") + "/api/evals/import"
	base.RawPath = ""
	base.Fragment = ""
	if fileNameQuery != "" {
		q := url.Values{}
		q.Set("name", fileNameQuery)
		base.RawQuery = q.Encode()
	} else {
		base.RawQuery = ""
	}
	return base.String(), nil
}

func uploadSingleEvalFileToViewer(ctx context.Context, client *http.Client, endpoint, cleanedPath string) (int, []string, error) {
	f, err := os.Open(cleanedPath)
	if err != nil {
		return 0, nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return 0, nil, err
	}
	if !info.Mode().IsRegular() {
		return 0, nil, errors.New("import requires a regular file")
	}

	targetURL, err := buildEvalImportURL(endpoint, filepath.Base(cleanedPath))
	if err != nil {
		return 0, nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, f)
	if err != nil {
		return 0, nil, err
	}
	req.ContentLength = info.Size()
	req.Header.Set("Content-Type", "application/octet-stream")

	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0, nil, ctx.Err()
		}
		return 0, []string{err.Error()}, nil
	}
	return parseEvalImportHTTPResponse(resp)
}

func uploadHarborDirectoryToViewer(ctx context.Context, client *http.Client, endpoint, rootDir string) (int, []string, error) {
	type fileEntry struct {
		fullPath string
		relSlash string
	}
	var files []fileEntry
	rootBase := filepath.Base(rootDir)
	if rootBase == "." || rootBase == string(filepath.Separator) || rootBase == "" {
		rootBase = "harbor-job"
	}

	var walk func(rel string) error
	walk = func(rel string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		dir := rootDir
		if rel != "" {
			dir = filepath.Join(rootDir, filepath.FromSlash(rel))
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			name := entry.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			childRel := name
			if rel != "" {
				childRel = rel + "/" + name
			}
			full := filepath.Join(dir, name)
			info, err := os.Lstat(full)
			if err != nil {
				return err
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("symlink %q is not supported", childRel)
			}
			if info.IsDir() {
				if err := walk(childRel); err != nil {
					return err
				}
				continue
			}
			if info.Mode().IsRegular() {
				files = append(files, fileEntry{
					fullPath: full,
					relSlash: rootBase + "/" + childRel,
				})
			}
		}
		return nil
	}

	if err := walk(""); err != nil {
		return 0, nil, err
	}
	if len(files) == 0 {
		return 0, nil, fmt.Errorf("directory %q contains no files to import", rootDir)
	}

	targetURL, err := buildEvalImportURL(endpoint, "")
	if err != nil {
		return 0, nil, err
	}

	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	contentType := mw.FormDataContentType()

	go func() {
		writeErr := func() error {
			if err := mw.WriteField("mode", "directory"); err != nil {
				return err
			}
			if err := mw.WriteField("name", rootBase); err != nil {
				return err
			}
			for _, item := range files {
				if err := ctx.Err(); err != nil {
					return err
				}
				if err := mw.WriteField("path", item.relSlash); err != nil {
					return err
				}
				partWriter, err := mw.CreateFormFile("file", filepath.Base(item.fullPath))
				if err != nil {
					return err
				}
				srcFile, err := os.Open(item.fullPath)
				if err != nil {
					return err
				}
				_, copyErr := io.Copy(partWriter, srcFile)
				_ = srcFile.Close()
				if copyErr != nil {
					return copyErr
				}
			}
			return mw.Close()
		}()
		_ = pw.CloseWithError(writeErr)
	}()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, pr)
	if err != nil {
		_ = pr.Close()
		return 0, nil, err
	}
	req.Header.Set("Content-Type", contentType)

	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0, nil, ctx.Err()
		}
		return 0, []string{err.Error()}, nil
	}
	return parseEvalImportHTTPResponse(resp)
}

func parseEvalImportHTTPResponse(resp *http.Response) (int, []string, error) {
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, err
	}

	if resp.StatusCode == http.StatusNotFound {
		return 0, []string{"running viewer does not have Evals enabled"}, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var errPayload struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(body, &errPayload) == nil && strings.TrimSpace(errPayload.Message) != "" {
			return 0, []string{strings.TrimSpace(errPayload.Message)}, nil
		}
		if txt := strings.TrimSpace(string(body)); txt != "" {
			return 0, []string{txt}, nil
		}
		return 0, []string{"HTTP " + resp.Status}, nil
	}

	var parsed struct {
		Issues []string `json:"issues"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return 0, nil, errors.New("invalid Evals import response from viewer")
	}
	if len(parsed.Issues) > 0 {
		return 0, parsed.Issues, nil
	}
	return 1, nil, nil
}
