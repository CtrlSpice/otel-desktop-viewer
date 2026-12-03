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

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/evals"
	"go.uber.org/zap"
)

const (
	maxEvalImportUploadBytes int64 = 512 << 20
	maxEvalImportPartCount   int   = 10_000
	maxEvalRelativeDepth     int   = 32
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
		writeEvalImportError(w, http.StatusBadRequest, spoolErr.Error())
		return
	}

	redactor, err := s.activeRedactor()
	if err != nil {
		s.logger.Error("loading active redactor for Evals import", zap.Error(err))
		writeEvalImportError(w, http.StatusInternalServerError, "Could not initialize redactor")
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
			writeEvalImportError(w, http.StatusBadRequest, cleanEvalImportError(err, tmpDir))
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
	mediaType, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if strings.EqualFold(mediaType, "multipart/form-data") {
		boundary := params["boundary"]
		if boundary == "" {
			return "", "", errors.New("missing multipart boundary")
		}
		return spoolMultipartEvalImport(multipart.NewReader(r.Body, boundary), tmpDir)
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
		return "", "", errors.New("could not create temporary import file")
	}
	written, copyErr := io.Copy(outFile, r.Body)
	closeErr := outFile.Close()
	if copyErr != nil {
		return "", "", copyErr
	}
	if closeErr != nil {
		return "", "", errors.New("could not finalize temporary import file")
	}
	if written == 0 {
		return "", "", errors.New("empty evaluation import body")
	}
	return destPath, safeName, nil
}

func spoolMultipartEvalImport(mr *multipart.Reader, tmpDir string) (string, string, error) {
	bundleDir := filepath.Join(tmpDir, "bundle")
	if err := os.MkdirAll(bundleDir, 0o700); err != nil {
		return "", "", errors.New("could not create temporary bundle directory")
	}

	var (
		mode         string
		explicitName string
		pendingPaths []string
		writtenPaths []string
		partCount    int
		totalBytes   int64
	)

	readSmallField := func(p *multipart.Part) (string, error) {
		b, err := io.ReadAll(io.LimitReader(p, 4096))
		if err != nil {
			return "", err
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
				mode = strings.ToLower(val)
			case "name":
				explicitName = val
			case "path":
				if val != "" {
					pendingPaths = append(pendingPaths, val)
				}
			}
			continue
		}

		rawRel := ""
		if len(pendingPaths) > 0 {
			rawRel = pendingPaths[0]
			pendingPaths = pendingPaths[1:]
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
			return "", "", errors.New("could not create upload subdirectory")
		}
		outFile, openErr := os.OpenFile(destPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if openErr != nil {
			_ = part.Close()
			return "", "", errors.New("duplicate or invalid relative file path in upload")
		}
		n, copyErr := io.Copy(outFile, part)
		closeErr := outFile.Close()
		_ = part.Close()
		if copyErr != nil {
			return "", "", copyErr
		}
		if closeErr != nil {
			return "", "", errors.New("could not finalize uploaded file")
		}
		totalBytes += n
		if totalBytes > maxEvalImportUploadBytes {
			return "", "", &http.MaxBytesError{Limit: maxEvalImportUploadBytes}
		}
		writtenPaths = append(writtenPaths, cleanRel)
	}

	if len(writtenPaths) == 0 {
		return "", "", errors.New("multipart upload contained no files")
	}

	isFolderUpload := mode == "directory" || len(writtenPaths) > 1 || strings.Contains(writtenPaths[0], "/")
	if !isFolderUpload {
		singleRel := writtenPaths[0]
		display := explicitName
		if display == "" {
			display = path.Base(singleRel)
		}
		return filepath.Join(bundleDir, filepath.FromSlash(singleRel)), display, nil
	}

	// If every uploaded relative path shares one top-level folder (e.g. "my-job/trial-1/result.json"),
	// point ImportPath at that top-level folder so Harbor sees the exact root directory structure.
	sharedTop := sharedTopDirectory(writtenPaths)
	if sharedTop != "" {
		display := explicitName
		if display == "" {
			display = sharedTop
		}
		return filepath.Join(bundleDir, filepath.FromSlash(sharedTop)), display, nil
	}

	display := explicitName
	if display == "" {
		display = "harbor-import"
	}
	return bundleDir, display, nil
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

func cleanEvalImportError(err error, tmpDir string) string {
	msg := err.Error()
	if tmpDir != "" {
		msg = strings.ReplaceAll(msg, tmpDir+string(filepath.Separator), "")
		msg = strings.ReplaceAll(msg, tmpDir, "")
	}
	if idx := strings.IndexByte(msg, '\n'); idx >= 0 {
		msg = msg[:idx]
	}
	return strings.TrimSpace(msg)
}
