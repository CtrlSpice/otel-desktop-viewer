//go:build evals

package server

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/evals"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction"
	"go.uber.org/zap"
)

const (
	maxEvalImportUploadBytes int64 = 512 << 20
	maxEvalImportPartCount   int   = 10_000
	maxEvalRelativeDepth     int   = 32
	maxEvalSmallFieldBytes   int64 = 4096
)

type evalImportResponse struct {
	Format           string   `json:"format"`
	Experiments      int      `json:"experiments"`
	WrittenRecords   int      `json:"writtenRecords"`
	WrittenResults   int      `json:"writtenResults"`
	SkippedUnchanged int      `json:"skippedUnchanged"`
	RejectedResults  int      `json:"rejectedResults"`
	Issues           []string `json:"issues,omitempty"`
}

type evalImportErrorBody struct {
	Message string `json:"message"`
}

func writeEvalImportError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, evalImportErrorBody{Message: message})
}

var errEvalImportSpoolIO = errors.New("eval import spool I/O failure")

type spoolFileWriter struct {
	file        *os.File
	writeFailed bool
}

func (w *spoolFileWriter) Write(p []byte) (int, error) {
	n, err := w.file.Write(p)
	if err != nil {
		w.writeFailed = true
	}
	return n, err
}

func (s *Server) evalsImportHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !isAllowedRPCOrigin(r) {
		writeEvalImportError(w, http.StatusForbidden, "Cross-origin request blocked")
		return
	}
	if s.store == nil {
		writeEvalImportError(w, http.StatusServiceUnavailable, "Evaluation store is unavailable")
		return
	}

	redactor, err := s.activeRedactor()
	if err != nil {
		s.logger.Error("loading active redactor for Evals import", zap.Error(err))
		writeEvalImportError(w, http.StatusInternalServerError, "Could not initialize redactor")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxEvalImportUploadBytes)

	tmpDir, err := os.MkdirTemp("", "otel-evals-import-*")
	if err != nil {
		s.logger.Error("creating Evals import temp directory", zap.Error(err))
		writeEvalImportError(w, http.StatusInternalServerError, "Could not prepare import workspace")
		return
	}
	defer func() {
		_ = os.RemoveAll(tmpDir)
	}()

	spoolTarget, displayName, spoolErr := spoolEvalImportRequest(r, tmpDir)
	if spoolErr != nil {
		if r.Context().Err() != nil {
			writeEvalImportError(w, http.StatusRequestTimeout, "Request canceled")
			return
		}
		var maxErr *http.MaxBytesError
		if errors.As(spoolErr, &maxErr) {
			writeEvalImportError(w, http.StatusRequestEntityTooLarge, "Evaluation import exceeds 512 MiB")
			return
		}
		if errors.Is(spoolErr, errEvalImportSpoolIO) {
			s.logger.Error("staging Evals import upload", zap.Error(spoolErr))
			writeEvalImportError(w, http.StatusInternalServerError, "Could not stage evaluation import upload")
			return
		}
		writeEvalImportError(w, http.StatusBadRequest, cleanEvalImportError(spoolErr, tmpDir, redactor))
		return
	}

	summary, err := evals.ImportPath(r.Context(), s.store, spoolTarget, redactor, evals.ImportOptions{
		DisplayName: displayName,
	})
	if err != nil {
		if r.Context().Err() != nil {
			writeEvalImportError(w, http.StatusRequestTimeout, "Request canceled")
			return
		}
		if errors.Is(err, evals.ErrInvalidContainer) || errors.Is(err, evals.ErrSQLiteInvalid) {
			writeEvalImportError(w, http.StatusBadRequest, cleanEvalImportError(err, tmpDir, redactor))
			return
		}
		s.logger.Error("importing evaluation container", zap.Error(err))
		writeEvalImportError(w, http.StatusInternalServerError, "Could not import evaluation container")
		return
	}

	var issues []string
	if summary.RejectedResults > 0 {
		issues = append(issues, fmt.Sprintf("Rejected %d evaluation result rows", summary.RejectedResults))
	}

	writeJSON(w, http.StatusOK, evalImportResponse{
		Format:           string(summary.Format),
		Experiments:      summary.Experiments,
		WrittenRecords:   summary.WrittenRecords,
		WrittenResults:   summary.WrittenResults,
		SkippedUnchanged: summary.SkippedUnchanged,
		RejectedResults:  summary.RejectedResults,
		Issues:           issues,
	})
}

func spoolEvalImportRequest(r *http.Request, tmpDir string) (string, string, error) {
	rawCT := strings.TrimSpace(r.Header.Get("Content-Type"))
	if rawCT != "" {
		mediaType, params, err := mime.ParseMediaType(rawCT)
		if err != nil {
			return "", "", errors.New("invalid Content-Type header")
		}
		if strings.EqualFold(mediaType, "multipart/form-data") {
			boundary := params["boundary"]
			if boundary == "" {
				return "", "", errors.New("missing multipart boundary")
			}
			return spoolMultipartEvalImport(multipart.NewReader(r.Body, boundary), tmpDir)
		}
	}
	return spoolSingleEvalBody(r, tmpDir)
}

func spoolSingleEvalBody(r *http.Request, tmpDir string) (string, string, error) {
	rawName := strings.TrimSpace(r.URL.Query().Get("name"))
	if rawName == "" {
		rawName = strings.TrimSpace(r.Header.Get("X-File-Name"))
	}
	safeName := sanitizeSingleFileName(rawName)
	destPath := filepath.Join(tmpDir, safeName)

	outFile, err := os.OpenFile(destPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", "", fmt.Errorf("%w: open temporary import file: %w", errEvalImportSpoolIO, err)
	}
	dst := &spoolFileWriter{file: outFile}
	written, copyErr := io.Copy(dst, r.Body)
	closeErr := outFile.Close()
	if copyErr != nil {
		if dst.writeFailed {
			return "", "", fmt.Errorf("%w: write temporary import file: %w", errEvalImportSpoolIO, copyErr)
		}
		return "", "", copyErr
	}
	if closeErr != nil {
		return "", "", fmt.Errorf("%w: close temporary import file: %w", errEvalImportSpoolIO, closeErr)
	}
	if written == 0 {
		return "", "", errors.New("empty evaluation import body")
	}
	return destPath, safeName, nil
}

func spoolMultipartEvalImport(mr *multipart.Reader, tmpDir string) (string, string, error) {
	bundleDir := filepath.Join(tmpDir, "bundle")
	if err := os.MkdirAll(bundleDir, 0o700); err != nil {
		return "", "", fmt.Errorf("%w: create temporary bundle directory: %w", errEvalImportSpoolIO, err)
	}

	var (
		mode         string
		explicitName string
		pendingPath  *string
		writtenPaths []string
		partCount    int
		totalBytes   int64
	)

	readSmallField := func(p *multipart.Part) (string, error) {
		b, err := io.ReadAll(io.LimitReader(p, maxEvalSmallFieldBytes+1))
		if err != nil {
			return "", err
		}
		if int64(len(b)) > maxEvalSmallFieldBytes {
			return "", fmt.Errorf("multipart form field exceeds %d bytes", maxEvalSmallFieldBytes)
		}
		return strings.TrimSpace(string(b)), nil
	}

	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", "", err
		}
		partCount++
		if partCount > maxEvalImportPartCount {
			_ = part.Close()
			return "", "", fmt.Errorf("upload exceeds %d parts", maxEvalImportPartCount)
		}

		formName := part.FormName()
		fileName := part.FileName()

		if fileName == "" && formName != "file" {
			val, readErr := readSmallField(part)
			_ = part.Close()
			if readErr != nil {
				return "", "", readErr
			}
			switch formName {
			case "mode":
				lowerMode := strings.ToLower(val)
				if lowerMode != "" && lowerMode != "file" && lowerMode != "directory" {
					return "", "", fmt.Errorf("unsupported upload mode %q", val)
				}
				mode = lowerMode
			case "name":
				explicitName = val
			case "path":
				if val == "" {
					return "", "", errors.New("empty relative path in upload")
				}
				if pendingPath != nil {
					return "", "", errors.New("unpaired relative path field in upload")
				}
				vCopy := val
				pendingPath = &vCopy
			default:
				return "", "", fmt.Errorf("unsupported multipart form field %q", formName)
			}
			continue
		}

		rawRel := ""
		if pendingPath != nil {
			rawRel = *pendingPath
			pendingPath = nil
		} else if hdrRel := strings.TrimSpace(part.Header.Get("X-Relative-Path")); hdrRel != "" {
			rawRel = hdrRel
		} else {
			rawRel = fileName
		}

		cleanRel, relErr := sanitizeRelativeImportPath(rawRel)
		if relErr != nil {
			_ = part.Close()
			return "", "", relErr
		}

		destPath := filepath.Join(bundleDir, filepath.FromSlash(cleanRel))
		if !isSubpathOf(bundleDir, destPath) {
			_ = part.Close()
			return "", "", errors.New("invalid relative file path in upload")
		}
		if err := os.MkdirAll(filepath.Dir(destPath), 0o700); err != nil {
			_ = part.Close()
			if errors.Is(err, os.ErrExist) || errors.Is(err, syscall.ENOTDIR) {
				return "", "", errors.New("conflicting relative file path in upload")
			}
			return "", "", fmt.Errorf("%w: create upload subdirectory: %w", errEvalImportSpoolIO, err)
		}
		outFile, openErr := os.OpenFile(destPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if openErr != nil {
			_ = part.Close()
			if errors.Is(openErr, os.ErrExist) || errors.Is(openErr, syscall.EISDIR) {
				return "", "", errors.New("duplicate or invalid relative file path in upload")
			}
			return "", "", fmt.Errorf("%w: open uploaded file: %w", errEvalImportSpoolIO, openErr)
		}
		dst := &spoolFileWriter{file: outFile}
		n, copyErr := io.Copy(dst, part)
		closeErr := outFile.Close()
		_ = part.Close()
		if copyErr != nil {
			if dst.writeFailed {
				return "", "", fmt.Errorf("%w: write uploaded file: %w", errEvalImportSpoolIO, copyErr)
			}
			return "", "", copyErr
		}
		if closeErr != nil {
			return "", "", fmt.Errorf("%w: close uploaded file: %w", errEvalImportSpoolIO, closeErr)
		}
		totalBytes += n
		if totalBytes > maxEvalImportUploadBytes {
			return "", "", &http.MaxBytesError{Limit: maxEvalImportUploadBytes}
		}
		writtenPaths = append(writtenPaths, cleanRel)
	}

	if pendingPath != nil {
		return "", "", errors.New("dangling relative path field without file part in upload")
	}
	if len(writtenPaths) == 0 {
		return "", "", errors.New("multipart upload contained no files")
	}
	if mode == "file" && len(writtenPaths) > 1 {
		return "", "", errors.New("single-file upload mode received multiple files")
	}

	isFolderUpload := mode == "directory" || (mode != "file" && (len(writtenPaths) > 1 || strings.Contains(writtenPaths[0], "/")))
	if !isFolderUpload {
		singleRel := writtenPaths[0]
		display := sanitizeDisplayOverride(explicitName)
		if display == "" {
			display = path.Base(singleRel)
		}
		return filepath.Join(bundleDir, filepath.FromSlash(singleRel)), display, nil
	}

	sharedTop := sharedTopDirectory(writtenPaths)
	if sharedTop != "" {
		display := sanitizeDisplayOverride(explicitName)
		if display == "" {
			display = sharedTop
		}
		return filepath.Join(bundleDir, filepath.FromSlash(sharedTop)), display, nil
	}

	display := sanitizeDisplayOverride(explicitName)
	if display == "" {
		display = "harbor-import"
	}
	return bundleDir, display, nil
}

func sanitizeDisplayOverride(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	cleaned := strings.ReplaceAll(trimmed, `\`, "/")
	base := path.Base(cleaned)
	if base == "" || base == "." || base == "/" || base == ".." || strings.ContainsAny(base, "\x00:") {
		return ""
	}
	return base
}

func sharedTopDirectory(relPaths []string) string {
	var common string
	for _, rel := range relPaths {
		idx := strings.IndexByte(rel, '/')
		if idx <= 0 {
			return ""
		}
		top := rel[:idx]
		if common == "" {
			common = top
		} else if common != top {
			return ""
		}
	}
	return common
}

func sanitizeSingleFileName(raw string) string {
	cleaned := strings.ReplaceAll(strings.TrimSpace(raw), `\`, "/")
	base := path.Base(cleaned)
	if base == "" || base == "." || base == "/" || base == ".." || strings.ContainsAny(base, "\x00:") {
		return "upload.json"
	}
	return base
}

func sanitizeRelativeImportPath(raw string) (string, error) {
	replaced := strings.ReplaceAll(strings.TrimSpace(raw), `\`, "/")
	replaced = strings.TrimPrefix(replaced, "/")
	if replaced == "" {
		return "", errors.New("empty relative path in upload")
	}
	segments := strings.Split(replaced, "/")
	if len(segments) > maxEvalRelativeDepth {
		return "", errors.New("relative upload path exceeds maximum directory depth")
	}
	cleanSegs := make([]string, 0, len(segments))
	for _, seg := range segments {
		if seg == "" || seg == "." || seg == ".." {
			return "", errors.New("unsafe relative path segment in upload")
		}
		if strings.ContainsAny(seg, "\x00:") {
			return "", errors.New("invalid character in upload path")
		}
		for _, r := range seg {
			if r < 0x20 {
				return "", errors.New("control character in upload path")
			}
		}
		cleanSegs = append(cleanSegs, seg)
	}
	return strings.Join(cleanSegs, "/"), nil
}

func isSubpathOf(root, candidate string) bool {
	rel, err := filepath.Rel(root, candidate)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && rel != "."
}

func cleanEvalImportError(err error, tmpDir string, redactor *redaction.Redactor) string {
	msg := err.Error()
	stripDirForms := func(dir string) {
		if dir == "" {
			return
		}
		slashed := filepath.ToSlash(dir)
		msg = strings.ReplaceAll(msg, dir+string(filepath.Separator), "")
		msg = strings.ReplaceAll(msg, dir, "")
		msg = strings.ReplaceAll(msg, slashed+"/", "")
		msg = strings.ReplaceAll(msg, slashed, "")
	}
	if tmpDir != "" {
		if resolved, rErr := filepath.EvalSymlinks(tmpDir); rErr == nil && resolved != tmpDir {
			stripDirForms(resolved)
		}
		stripDirForms(tmpDir)
	}
	if redactor != nil {
		msg = redactor.String(msg)
	}
	if idx := strings.IndexByte(msg, '\n'); idx >= 0 {
		msg = msg[:idx]
	}
	return strings.TrimSpace(msg)
}
