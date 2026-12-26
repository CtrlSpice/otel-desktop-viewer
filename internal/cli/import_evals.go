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

	"github.com/CtrlSpice/otel-desktop-viewer/internal/viewerquery"
)

const (
	importCommandUse   = "import <path> [path...]"
	importCommandShort = "📥 Import OTLP JSON or Evals inputs into a running viewer"
	importCommandLong  = "📥 Import OTLP JSON/JSONL files (split at 20 MiB) or Evals inputs into a running viewer. " +
		"Supported Evals inputs: bare-row or envelope JSON/JSONL, Parquet, Promptfoo SQLite/JSON/JSONL, Inspect .eval/SQLite/JSON, and Harbor directories or trial/trajectory JSON. " +
		"Later paths continue after a failure."
	importCommandExample = "  otel-desktop-viewer import telemetry.json --endpoint http://localhost:8000\n" +
		"  otel-desktop-viewer import ./harbor-job ./inspect-run.eval"
)

var (
	cliSQLiteMagic  = []byte("SQLite format 3\x00")
	cliParquetMagic = []byte("PAR1")
	cliZipLocal     = []byte{'P', 'K', 0x03, 0x04}
	cliZipEmpty     = []byte{'P', 'K', 0x05, 0x06}
	cliZipSpanned   = []byte{'P', 'K', 0x07, 0x08}
)

var cliEvalJSONKeySet = map[string]bool{
	"evalId": true, "eval": true, "gradingResult": true, "namedScores": true,
	"task_name": true, "trial_name": true, "trajectory_id": true, "schema_version": true,
	"verifier_result": true, "agent_result": true, "agent_info": true, "exception_info": true,
	"reward": true, "rewards": true,
	"evaluation": true, "experiment": true, "cases": true, "results": true, "rows": true, "data": true, "summary_grades": true,
	"input": true, "prompt": true, "question": true, "messages": true, "query": true,
	"output": true, "completion": true, "answer": true, "prediction": true,
	"target": true, "expected": true, "ground_truth": true,
	"score": true, "scores": true, "grades": true, "passed": true,
}

func isCLIOTLPWrapperKey(k string) bool {
	switch k {
	case "resourceSpans", "resourceLogs", "resourceMetrics", "resourceProfiles":
		return true
	default:
		return false
	}
}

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

const (
	maxCLIJSONLDetectionBytes      int64 = 128 << 20
	maxCLISingleJSONDetectionBytes int64 = 256 << 20
)

var errCLIJSONDetectionLimit = errors.New("JSON detection scan limit exceeded")

type cliBoundedScanReader struct {
	r         io.Reader
	remaining int64
	exceeded  bool
}

func (b *cliBoundedScanReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if b.remaining <= 0 {
		var probe [1]byte
		n, err := b.r.Read(probe[:])
		if n > 0 {
			b.exceeded = true
			return 0, errCLIJSONDetectionLimit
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
	scanLimit := maxCLISingleJSONDetectionBytes
	if ext == ".jsonl" || ext == ".ndjson" {
		scanLimit = maxCLIJSONLDetectionBytes
	}
	return isEvalsJSONStreamBounded(ctx, f, scanLimit)
}

// isEvalsJSONStream inspects JSON tokens in streaming O(1) memory without decoding
// whole documents or arrays into Go heap allocations.
func isEvalsJSONStream(ctx context.Context, r io.Reader) (bool, error) {
	return isEvalsJSONStreamBounded(ctx, r, maxCLIJSONLDetectionBytes)
}

func isEvalsJSONStreamBounded(ctx context.Context, r io.Reader, maxScanBytes int64) (bool, error) {
	var bounded *cliBoundedScanReader
	if maxScanBytes > 0 {
		bounded = &cliBoundedScanReader{r: r, remaining: maxScanBytes}
		r = bounded
	}
	checkBoundedErr := func() error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if bounded != nil && bounded.exceeded {
			return fmt.Errorf("JSON input exceeds %d bytes during format detection", maxScanBytes)
		}
		return nil
	}

	var bom [3]byte
	n, readErr := io.ReadFull(r, bom[:])
	if readErr != nil && !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
		return false, readErr
	}
	prefix := bom[:n]
	if n == 3 && bytes.Equal(prefix, []byte{0xef, 0xbb, 0xbf}) {
		prefix = nil
	}
	dec := viewerquery.NewExactJSONDecoder(io.MultiReader(bytes.NewReader(prefix), r))

	tok, err := dec.Token()
	if err != nil {
		return false, checkBoundedErr()
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return false, nil
	}

	if delim == '[' {
		if !dec.More() {
			return false, checkBoundedErr()
		}
		elemTok, elemErr := dec.Token()
		if elemErr != nil {
			return false, checkBoundedErr()
		}
		elemDelim, isElemDelim := elemTok.(json.Delim)
		if !isElemDelim || elemDelim != '{' {
			return false, nil
		}
		matchedEval, hasOTLP, objErr := inspectFirstCLIJSONObject(ctx, dec)
		if objErr != nil {
			return false, checkBoundedErr()
		}
		if hasOTLP || !matchedEval {
			return false, nil
		}
		// Stream-skip remaining array tokens in O(1) memory so broken JSON arrays still fall through to scanImportFile.
		if !skipRemainingCLIJSONContainer(ctx, dec) {
			return false, checkBoundedErr()
		}
		if extraTok, extraErr := dec.Token(); extraErr != io.EOF || extraTok != nil {
			return false, checkBoundedErr()
		}
		return true, nil
	}

	if delim != '{' {
		return false, nil
	}

	matchedEval, hasOTLP, objErr := inspectFirstCLIJSONObject(ctx, dec)
	if objErr != nil {
		return false, checkBoundedErr()
	}
	if hasOTLP {
		return false, nil
	}
	return matchedEval, nil
}

func inspectFirstCLIJSONObject(ctx context.Context, dec *json.Decoder) (bool, bool, error) {
	matchedEval := false
	var hasSessionID, hasStepsArray, hasAgent bool
	for dec.More() {
		if err := ctx.Err(); err != nil {
			return false, false, err
		}
		kTok, kErr := dec.Token()
		if kErr != nil {
			return false, false, kErr
		}
		key, isStr := kTok.(string)
		if !isStr {
			return false, false, errors.New("non-string key")
		}
		if isCLIOTLPWrapperKey(key) {
			return false, true, nil
		}
		if cliEvalJSONKeySet[key] {
			matchedEval = true
		}
		switch key {
		case "session_id":
			tok, err := skipCLIJSONValueToken(ctx, dec)
			if err != nil {
				return false, false, err
			}
			if tok != nil {
				hasSessionID = true
			}
		case "steps":
			tok, err := skipCLIJSONValueToken(ctx, dec)
			if err != nil {
				return false, false, err
			}
			if d, isDelim := tok.(json.Delim); isDelim && d == '[' {
				hasStepsArray = true
			}
		case "agent":
			hasAgent = true
			if err := skipCLIJSONValue(ctx, dec); err != nil {
				return false, false, err
			}
		default:
			if err := skipCLIJSONValue(ctx, dec); err != nil {
				return false, false, err
			}
		}
	}
	endTok, endErr := dec.Token()
	if endErr != nil || endTok != json.Delim('}') {
		if endErr != nil {
			return false, false, endErr
		}
		return false, false, errors.New("unclosed object")
	}
	if hasSessionID && hasStepsArray && hasAgent {
		matchedEval = true
	}
	return matchedEval, false, nil
}

func skipCLIJSONValueToken(ctx context.Context, dec *json.Decoder) (json.Token, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	delim, isDelim := tok.(json.Delim)
	if !isDelim {
		return tok, nil
	}
	if delim != '{' && delim != '[' {
		return nil, errors.New("unexpected closing delimiter")
	}
	if !skipRemainingCLIJSONContainer(ctx, dec) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("unclosed container")
	}
	return tok, nil
}

func skipCLIJSONValue(ctx context.Context, dec *json.Decoder) error {
	_, err := skipCLIJSONValueToken(ctx, dec)
	return err
}

func skipRemainingCLIJSONContainer(ctx context.Context, dec *json.Decoder) bool {
	depth := 1
	for depth > 0 {
		if ctx.Err() != nil {
			return false
		}
		tok, err := dec.Token()
		if err != nil {
			return false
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
	return true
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
		return 0, []string{"viewer does not expose /api/evals/import (check --endpoint or viewer version)"}, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var errPayload struct {
			Message string `json:"message"`
		}
		if decodeExactJSON(body, &errPayload) == nil && strings.TrimSpace(errPayload.Message) != "" {
			return 0, []string{strings.TrimSpace(errPayload.Message)}, nil
		}
		if txt := strings.TrimSpace(string(body)); txt != "" {
			return 0, []string{txt}, nil
		}
		return 0, []string{"HTTP " + resp.Status}, nil
	}

	var parsed struct {
		Format           *string  `json:"format"`
		Experiments      *int     `json:"experiments"`
		WrittenRecords   *int     `json:"writtenRecords"`
		WrittenResults   *int     `json:"writtenResults"`
		SkippedUnchanged *int     `json:"skippedUnchanged"`
		RejectedResults  *int     `json:"rejectedResults"`
		Issues           []string `json:"issues"`
	}
	if err := decodeExactJSON(body, &parsed); err != nil {
		return 0, nil, errors.New("invalid Evals import response from viewer")
	}
	if parsed.Format == nil || strings.TrimSpace(*parsed.Format) == "" ||
		parsed.Experiments == nil || *parsed.Experiments < 0 ||
		parsed.WrittenRecords == nil || *parsed.WrittenRecords < 0 ||
		parsed.WrittenResults == nil || *parsed.WrittenResults < 0 ||
		parsed.SkippedUnchanged == nil || *parsed.SkippedUnchanged < 0 ||
		parsed.RejectedResults == nil || *parsed.RejectedResults < 0 {
		return 0, nil, errors.New("invalid Evals import response from viewer")
	}
	if len(parsed.Issues) > 0 {
		if *parsed.WrittenRecords > 0 || *parsed.WrittenResults > 0 {
			return 1, parsed.Issues, nil
		}
		return 0, parsed.Issues, nil
	}
	return 1, nil, nil
}
