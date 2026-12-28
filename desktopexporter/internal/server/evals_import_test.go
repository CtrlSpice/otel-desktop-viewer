package server

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/evals"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/ingest"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/storetest"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction"
	"github.com/klauspost/compress/zstd"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestEvalsImportEndpointOriginsSingleFilesAndHarborFolders(t *testing.T) {
	t.Parallel()
	st, ctx := storetest.New(t)
	srv, err := NewServer("localhost:0", 0, st, zap.NewNop(), nil)
	require.NoError(t, err)

	doPost := func(path string, body []byte, headers map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
		req.Host = "localhost:8000"
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		srv.server.Handler.ServeHTTP(w, req)
		return w
	}

	// 1. Cross-origin browser requests are blocked with 403.
	forbidden := doPost(
		"/api/evals/import?name=eval.json",
		[]byte(`{"evalId":"x","results":{"version":3,"results":[]}}`),
		map[string]string{"Origin": "https://evil.example", "Content-Type": "application/json"},
	)
	require.Equal(t, http.StatusForbidden, forbidden.Code)

	crossSite := doPost(
		"/api/evals/import?name=eval.json",
		[]byte(`{"evalId":"x","results":{"version":3,"results":[]}}`),
		map[string]string{"Sec-Fetch-Site": "cross-site", "Content-Type": "application/json"},
	)
	require.Equal(t, http.StatusForbidden, crossSite.Code)

	// 2. Single-file Zstd Inspect .eval archive import succeeds and stores rows.
	var zbuf bytes.Buffer
	zw := zip.NewWriter(&zbuf)
	zw.RegisterCompressor(93, func(out io.Writer) (io.WriteCloser, error) {
		return zstd.NewWriter(out)
	})
	hw, err := zw.CreateHeader(&zip.FileHeader{Name: "header.json", Method: 93})
	require.NoError(t, err)
	_, err = hw.Write([]byte(`{"version":2,"status":"success","eval":{"eval_id":"http-ins-1","task":"http-task","model":"openai/gpt-4.1"}}`))
	require.NoError(t, err)
	sw, err := zw.CreateHeader(&zip.FileHeader{Name: "samples/1_epoch_1.json", Method: 93})
	require.NoError(t, err)
	_, err = sw.Write([]byte(`{"id":1,"epoch":1,"input":"2+2","target":"4","output":{"completion":"4"},"scores":{"match":{"value":"C"}}}`))
	require.NoError(t, err)
	require.NoError(t, zw.Close())

	okEval := doPost(
		"/api/evals/import?name=http-task.eval",
		zbuf.Bytes(),
		map[string]string{"Origin": "http://localhost:3001", "Content-Type": "application/octet-stream"},
	)
	require.Equal(t, http.StatusOK, okEval.Code, okEval.Body.String())
	var evalReply evalImportResponse
	require.NoError(t, json.Unmarshal(okEval.Body.Bytes(), &evalReply))
	assert.Equal(t, "inspect_archive", evalReply.Format)
	assert.Equal(t, 1, evalReply.Experiments)
	assert.Equal(t, 1, evalReply.WrittenResults)

	// 3. Multipart Harbor folder upload succeeds while path traversal is rejected.
	buildMultipart := func(relPath string, content string) ([]byte, string) {
		var b bytes.Buffer
		mw := multipart.NewWriter(&b)
		require.NoError(t, mw.WriteField("mode", "directory"))
		require.NoError(t, mw.WriteField("name", "harbor-http"))
		require.NoError(t, mw.WriteField("path", relPath))
		fw, cErr := mw.CreateFormFile("file", "result.json")
		require.NoError(t, cErr)
		_, cErr = fw.Write([]byte(content))
		require.NoError(t, cErr)
		require.NoError(t, mw.Close())
		return b.Bytes(), mw.FormDataContentType()
	}

	travBody, travCT := buildMultipart("../escape/result.json", `{"task_name":"bad"}`)
	travResp := doPost("/api/evals/import", travBody, map[string]string{"Content-Type": travCT})
	require.Equal(t, http.StatusBadRequest, travResp.Code)

	harborBody, harborCT := buildMultipart(
		"harbor-http/trial-1/result.json",
		`{"task_name":"fix-lint","trial_name":"fix-lint__1","verifier_result":{"rewards":{"reward":1.0}}}`,
	)
	harborResp := doPost("/api/evals/import", harborBody, map[string]string{"Content-Type": harborCT})
	require.Equal(t, http.StatusOK, harborResp.Code, harborResp.Body.String())

	// 4. Malformed Content-Type, invalid mode, oversized form field, unpaired/empty/dangling path fields, and scalar arrays return 400.
	badCTResp := doPost(
		"/api/evals/import?name=eval.json",
		[]byte(`{"evalId":"x","results":{"version":3,"results":[]}}`),
		map[string]string{"Content-Type": "multipart/form-data; boundary="},
	)
	require.Equal(t, http.StatusBadRequest, badCTResp.Code)

	buildCustomMultipart := func(write func(mw *multipart.Writer)) ([]byte, string) {
		var b bytes.Buffer
		mw := multipart.NewWriter(&b)
		write(mw)
		require.NoError(t, mw.Close())
		return b.Bytes(), mw.FormDataContentType()
	}

	badModeBody, badModeCT := buildCustomMultipart(func(mw *multipart.Writer) {
		require.NoError(t, mw.WriteField("mode", "archive"))
		fw, cErr := mw.CreateFormFile("file", "result.json")
		require.NoError(t, cErr)
		_, _ = fw.Write([]byte(`{"input":"q","output":"a"}`))
	})
	require.Equal(t, http.StatusBadRequest, doPost("/api/evals/import", badModeBody, map[string]string{"Content-Type": badModeCT}).Code)

	emptyPathBody, emptyPathCT := buildCustomMultipart(func(mw *multipart.Writer) {
		require.NoError(t, mw.WriteField("mode", "directory"))
		require.NoError(t, mw.WriteField("path", ""))
		fw, cErr := mw.CreateFormFile("file", "result.json")
		require.NoError(t, cErr)
		_, _ = fw.Write([]byte(`{"task_name":"a"}`))
	})
	require.Equal(t, http.StatusBadRequest, doPost("/api/evals/import", emptyPathBody, map[string]string{"Content-Type": emptyPathCT}).Code)

	unpairedPathBody, unpairedPathCT := buildCustomMultipart(func(mw *multipart.Writer) {
		require.NoError(t, mw.WriteField("mode", "directory"))
		require.NoError(t, mw.WriteField("path", "job/t1/result.json"))
		require.NoError(t, mw.WriteField("path", "job/t2/result.json"))
		fw, cErr := mw.CreateFormFile("file", "result.json")
		require.NoError(t, cErr)
		_, _ = fw.Write([]byte(`{"task_name":"a"}`))
	})
	require.Equal(t, http.StatusBadRequest, doPost("/api/evals/import", unpairedPathBody, map[string]string{"Content-Type": unpairedPathCT}).Code)

	danglingPathBody, danglingPathCT := buildCustomMultipart(func(mw *multipart.Writer) {
		require.NoError(t, mw.WriteField("mode", "directory"))
		require.NoError(t, mw.WriteField("path", "job/t1/result.json"))
		fw, cErr := mw.CreateFormFile("file", "result.json")
		require.NoError(t, cErr)
		_, _ = fw.Write([]byte(`{"task_name":"a"}`))
		require.NoError(t, mw.WriteField("path", "job/t2/result.json"))
	})
	require.Equal(t, http.StatusBadRequest, doPost("/api/evals/import", danglingPathBody, map[string]string{"Content-Type": danglingPathCT}).Code)

	longFieldBody, longFieldCT := buildCustomMultipart(func(mw *multipart.Writer) {
		require.NoError(t, mw.WriteField("name", strings.Repeat("x", 4100)))
		fw, cErr := mw.CreateFormFile("file", "result.json")
		require.NoError(t, cErr)
		_, _ = fw.Write([]byte(`{"input":"q","output":"a"}`))
	})
	require.Equal(t, http.StatusBadRequest, doPost("/api/evals/import", longFieldBody, map[string]string{"Content-Type": longFieldCT}).Code)

	scalarArrayResp := doPost(
		"/api/evals/import?name=numbers.json",
		[]byte(`[1, 2, 3]`),
		map[string]string{"Content-Type": "application/json"},
	)
	require.Equal(t, http.StatusBadRequest, scalarArrayResp.Code)

	// 5. Malformed .eval container returns 400 without exposing local temp paths and tallies ingest_rejections.
	badResp := doPost(
		"/api/evals/import?name=broken.eval",
		[]byte("PK\x03\x04corrupt"),
		map[string]string{"Content-Type": "application/octet-stream"},
	)
	require.Equal(t, http.StatusBadRequest, badResp.Code)
	assert.NotContains(t, badResp.Body.String(), "otel-evals-import-")

	var expCount int
	var rejCount sql.NullInt64
	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		if err := db.QueryRowContext(ctx, `select count(*) from eval_experiments`).Scan(&expCount); err != nil {
			return err
		}
		return db.QueryRowContext(ctx, `
			select sum(occurrences) from ingest_rejections where signal = 'evals' and kind = 'eval_container_invalid'
		`).Scan(&rejCount)
	}))
	assert.Equal(t, 2, expCount)
	assert.Equal(t, int64(2), rejCount.Int64)

	// 6. Client path collisions (file vs subdir / nested subdir / dir vs file) return 400, not 500.
	conflictFileFirstBody, conflictFileFirstCT := buildCustomMultipart(func(mw *multipart.Writer) {
		require.NoError(t, mw.WriteField("mode", "directory"))
		require.NoError(t, mw.WriteField("path", "job/a"))
		fw1, cErr := mw.CreateFormFile("file", "a")
		require.NoError(t, cErr)
		_, _ = fw1.Write([]byte(`{}`))
		require.NoError(t, mw.WriteField("path", "job/a/nested/result.json"))
		fw2, cErr := mw.CreateFormFile("file", "result.json")
		require.NoError(t, cErr)
		_, _ = fw2.Write([]byte(`{}`))
	})
	conflictResp1 := doPost("/api/evals/import", conflictFileFirstBody, map[string]string{"Content-Type": conflictFileFirstCT})
	require.Equal(t, http.StatusBadRequest, conflictResp1.Code, conflictResp1.Body.String())
	assert.Contains(t, conflictResp1.Body.String(), "conflicting relative file path in upload")

	conflictDirFirstBody, conflictDirFirstCT := buildCustomMultipart(func(mw *multipart.Writer) {
		require.NoError(t, mw.WriteField("mode", "directory"))
		require.NoError(t, mw.WriteField("path", "job/sub/result.json"))
		fw1, cErr := mw.CreateFormFile("file", "result.json")
		require.NoError(t, cErr)
		_, _ = fw1.Write([]byte(`{}`))
		require.NoError(t, mw.WriteField("path", "job/sub"))
		fw2, cErr := mw.CreateFormFile("file", "sub")
		require.NoError(t, cErr)
		_, _ = fw2.Write([]byte(`{}`))
	})
	conflictResp2 := doPost("/api/evals/import", conflictDirFirstBody, map[string]string{"Content-Type": conflictDirFirstCT})
	require.Equal(t, http.StatusBadRequest, conflictResp2.Code, conflictResp2.Body.String())
	assert.Contains(t, conflictResp2.Body.String(), "duplicate or invalid relative file path in upload")

	// 7. Local spool I/O failure is marked errEvalImportSpoolIO rather than exposed as 400.
	roDir := t.TempDir()
	_, _, ioErr := spoolSingleEvalBody(httptest.NewRequest(http.MethodPost, "/api/evals/import?name=a.json", strings.NewReader(`{}`)), roDir+"/missing-parent")
	require.ErrorIs(t, ioErr, errEvalImportSpoolIO)
}

func TestEvalsImportHandlerSpoolFailureReturnsGeneric500(t *testing.T) {
	st, _ := storetest.New(t)
	srv, err := NewServer("localhost:0", 0, st, zap.NewNop(), nil)
	require.NoError(t, err)

	notADir := filepath.Join(t.TempDir(), "not-a-directory")
	require.NoError(t, os.WriteFile(notADir, []byte("x"), 0o600))
	t.Setenv("TMPDIR", notADir)
	t.Setenv("TMP", notADir)
	t.Setenv("TEMP", notADir)

	req := httptest.NewRequest(http.MethodPost, "/api/evals/import?name=eval.json", strings.NewReader(`{}`))
	req.Host = "localhost:8000"
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.server.Handler.ServeHTTP(w, req)

	require.Equal(t, http.StatusInternalServerError, w.Code)
	assert.Contains(t, w.Body.String(), "Could not prepare import workspace")
	assert.NotContains(t, w.Body.String(), notADir)
}

func TestEvalsImportMultipartModeFileWithSubdirectoryPath(t *testing.T) {
	t.Parallel()
	st, ctx := storetest.New(t)
	srv, err := NewServer("localhost:0", 0, st, zap.NewNop(), nil)
	require.NoError(t, err)

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	require.NoError(t, mw.WriteField("mode", "file"))
	require.NoError(t, mw.WriteField("path", "sub/sample.json"))
	fw, err := mw.CreateFormFile("file", "sample.json")
	require.NoError(t, err)
	_, err = fw.Write([]byte(`{"input":"2+2","output":"4","score":1.0,"passed":true}`))
	require.NoError(t, err)
	require.NoError(t, mw.Close())

	req := httptest.NewRequest(http.MethodPost, "/api/evals/import", bytes.NewReader(body.Bytes()))
	req.Host = "localhost:8000"
	req.Header.Set("Content-Type", mw.FormDataContentType())
	w := httptest.NewRecorder()
	srv.server.Handler.ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var reply evalImportResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &reply))
	assert.Equal(t, "generic_json", reply.Format)
	assert.Equal(t, 1, reply.Experiments)
	assert.Equal(t, 1, reply.WrittenResults)

	var expCount int
	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		return db.QueryRowContext(ctx, `select count(*) from eval_experiments`).Scan(&expCount)
	}))
	assert.Equal(t, 1, expCount)
}

func TestEvalsImportErrorRedaction(t *testing.T) {
	t.Parallel()
	st, _ := storetest.New(t)
	customRedactor, err := redaction.WithCustomRules(nil, []string{`\bacme_secret_[0-9]+\b`})
	require.NoError(t, err)

	srv, err := NewServer(
		"localhost:0",
		0,
		st,
		zap.NewNop(),
		nil,
		WithRedactorProvider(func() *redaction.Redactor { return customRedactor }),
	)
	require.NoError(t, err)

	postMultipart := func(write func(mw *multipart.Writer)) *httptest.ResponseRecorder {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		write(mw)
		require.NoError(t, mw.Close())

		req := httptest.NewRequest(http.MethodPost, "/api/evals/import", bytes.NewReader(body.Bytes()))
		req.Host = "localhost:8000"
		req.Header.Set("Content-Type", mw.FormDataContentType())
		w := httptest.NewRecorder()
		srv.server.Handler.ServeHTTP(w, req)
		return w
	}

	// Secret in unsupported mode field is redacted in HTTP 400 body.
	openAIKey := "sk-proj-" + strings.Repeat("aB1_", 8)
	modeResp := postMultipart(func(mw *multipart.Writer) {
		require.NoError(t, mw.WriteField("mode", openAIKey))
		fw, cErr := mw.CreateFormFile("file", "result.json")
		require.NoError(t, cErr)
		_, _ = fw.Write([]byte(`{"input":"q","output":"a"}`))
	})
	require.Equal(t, http.StatusBadRequest, modeResp.Code)
	assert.NotContains(t, modeResp.Body.String(), openAIKey)
	assert.Contains(t, modeResp.Body.String(), redaction.Mask)

	// Custom redactor masks secret in unsupported multipart formName.
	fieldResp := postMultipart(func(mw *multipart.Writer) {
		require.NoError(t, mw.WriteField("acme_secret_42", "val"))
		fw, cErr := mw.CreateFormFile("file", "result.json")
		require.NoError(t, cErr)
		_, _ = fw.Write([]byte(`{"input":"q","output":"a"}`))
	})
	require.Equal(t, http.StatusBadRequest, fieldResp.Code)
	assert.NotContains(t, fieldResp.Body.String(), "acme_secret_42")
	assert.Contains(t, fieldResp.Body.String(), redaction.Mask)

	// Multiline PEM secret in cleanEvalImportError is masked before newline truncation.
	pemErr := errors.New("bad input -----BEGIN PRIVATE KEY-----\nsecret-line\n-----END PRIVATE KEY-----\nsecond line")
	cleaned := cleanEvalImportError(pemErr, "", customRedactor)
	assert.Equal(t, "bad input ****", cleaned)
	assert.NotContains(t, cleaned, "BEGIN PRIVATE KEY")
	assert.NotContains(t, cleaned, "secret-line")
}

func TestServerRPCEvalAnnotationsRedactorHotSwap(t *testing.T) {
	t.Parallel()
	st, ctx := storetest.New(t)

	baseRedactor, err := redaction.Default()
	require.NoError(t, err)
	customRedactor, err := redaction.WithCustomRules(nil, []string{`\bhot_secret_[0-9]+\b`})
	require.NoError(t, err)

	var active atomic.Pointer[redaction.Redactor]
	active.Store(baseRedactor)

	srv, err := NewServer(
		"localhost:0",
		0,
		st,
		zap.NewNop(),
		nil,
		WithRedactorProvider(func() *redaction.Redactor { return active.Load() }),
	)
	require.NoError(t, err)

	out, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "harbor/rpc-swap",
		Name:              "run-swap",
		Source:            "harbor",
		ObservedTimestamp: 1_700_000_000_000_000_000,
		Results: []evals.ResultInput{
			{
				Case:   evals.CaseInput{Input: evals.StringValue("prompt")},
				Status: ptr("passed"),
			},
		},
	}, baseRedactor)
	require.NoError(t, err)
	runID := ingest.FormatUUID(out.ExperimentID)

	callRPC := func(method string, params []any) map[string]any {
		payload, mErr := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      1,
			"method":  method,
			"params":  params,
		})
		require.NoError(t, mErr)
		req := httptest.NewRequest(http.MethodPost, "/rpc", bytes.NewReader(payload))
		req.Host = "localhost:8000"
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		srv.server.Handler.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())

		var resp struct {
			Result map[string]any `json:"result"`
			Error  any            `json:"error"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		require.Nil(t, resp.Error, "unexpected RPC error: %v", resp.Error)
		return resp.Result
	}

	// Before swap, custom pattern is not masked.
	beforeTag := callRPC("addEvalTag", []any{evals.AnnotationScopeExperiment, "", runID, "hot_secret_1"})
	assert.Equal(t, "hot_secret_1", beforeTag["tag"])
	beforeNote := callRPC("setEvalNote", []any{evals.AnnotationScopeExperiment, "", runID, "note hot_secret_1"})
	assert.Equal(t, "note hot_secret_1", beforeNote["note"])

	// Swap active redactor so subsequent RPC calls immediately mask custom pattern.
	active.Store(customRedactor)

	afterTag := callRPC("addEvalTag", []any{evals.AnnotationScopeExperiment, "", runID, "hot_secret_2"})
	assert.Equal(t, redaction.Mask, afterTag["tag"])
	afterNote := callRPC("setEvalNote", []any{evals.AnnotationScopeExperiment, "", runID, "note hot_secret_2"})
	assert.Equal(t, "note ****", afterNote["note"])
}

func ptr[T any](v T) *T { return &v }
