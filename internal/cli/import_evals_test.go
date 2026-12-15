package cli

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCLIUnifiedImportAutoDetectsOTLPFilesEvalsFilesAndHarborFolders(t *testing.T) {
	t.Parallel()
	viewer, _ := startCLIImportIntegration(t)
	tmp := t.TempDir()

	// 1. OTLP trace JSON file -> routed to OTLP HTTP /v1/traces.
	otlpPath := filepath.Join(tmp, "traces.json")
	require.NoError(t, os.WriteFile(otlpPath, []byte(`{
		"resourceSpans": [{
			"scopeSpans": [{
				"spans": [{
					"traceId": "0102030405060708090a0b0c0d0e0f10",
					"spanId": "0000000000000001",
					"name": "unified-cli-span",
					"startTimeUnixNano": "1000",
					"endTimeUnixNano": "2000"
				}]
			}]
		}]
	}`), 0o600))

	// 2. Promptfoo JSON file -> routed to POST /api/evals/import.
	promptfooPath := filepath.Join(tmp, "promptfoo.json")
	require.NoError(t, os.WriteFile(promptfooPath, []byte(`{
		"evalId": "cli-pf-1",
		"config": {"description": "CLI Promptfoo Suite"},
		"results": {
			"version": 3,
			"results": [{
				"id": "pf-row-1",
				"provider": {"id": "openai:gpt-4o"},
				"vars": {"q": "2+2"},
				"response": {"output": "4"},
				"cost": 0.001,
				"success": true,
				"score": 1
			}]
		}
	}`), 0o600))

	// 3. Inspect .eval Zstd archive -> routed to POST /api/evals/import.
	inspectPath := filepath.Join(tmp, "inspect-cli.eval")
	var zbuf bytes.Buffer
	zw := zip.NewWriter(&zbuf)
	zw.RegisterCompressor(93, func(out io.Writer) (io.WriteCloser, error) {
		return zstd.NewWriter(out)
	})
	hw, err := zw.CreateHeader(&zip.FileHeader{Name: "header.json", Method: 93})
	require.NoError(t, err)
	_, err = hw.Write([]byte(`{"version":2,"status":"success","eval":{"eval_id":"cli-ins-1","task":"cli-inspect-task","model":"openai/gpt-4.1"}}`))
	require.NoError(t, err)
	sw, err := zw.CreateHeader(&zip.FileHeader{Name: "samples/1_epoch_1.json", Method: 93})
	require.NoError(t, err)
	_, err = sw.Write([]byte(`{"id":1,"epoch":1,"input":"hello","target":"world","output":{"completion":"world"},"scores":{"match":{"value":"C"}}}`))
	require.NoError(t, err)
	require.NoError(t, zw.Close())
	require.NoError(t, os.WriteFile(inspectPath, zbuf.Bytes(), 0o600))

	// 4. Harbor multi-trial folder -> routed to POST /api/evals/import multipart directory upload.
	harborDir := filepath.Join(tmp, "harbor-cli-job")
	trialDir := filepath.Join(harborDir, "fix-cli__t1")
	require.NoError(t, os.MkdirAll(filepath.Join(trialDir, "verifier"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(harborDir, "config.json"), []byte(`{
		"job_id": "cli-hb-1",
		"dataset_name": "terminal-bench",
		"agent": {"name": "codex", "model_name": "openai/gpt-5"}
	}`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(trialDir, "result.json"), []byte(`{
		"task_name": "fix-cli",
		"trial_name": "fix-cli__t1",
		"agent_result": {"output": "patched"}
	}`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(trialDir, "verifier", "reward.txt"), []byte("1.0\n"), 0o600))

	output := runImportIntegrationCLI(t, viewer, otlpPath, promptfooPath, inspectPath, harborDir)
	assert.Contains(t, output, "Received")

	_, spanRes, err := requestQuery(t.Context(), http.DefaultClient, viewer, "select count(*)::varchar from spans where name = 'unified-cli-span'", 1)
	require.NoError(t, err)
	assert.Equal(t, "1", spanRes.Rows[0][0])

	_, evalRes, err := requestQuery(t.Context(), http.DefaultClient, viewer, "select count(*)::varchar from eval_experiments", 1)
	require.NoError(t, err)
	assert.Equal(t, "3", evalRes.Rows[0][0])

	// 5. Scalar or non-eval JSON arrays do not create phantom Evals Experiments.
	scalarPath := filepath.Join(tmp, "numbers.json")
	require.NoError(t, os.WriteFile(scalarPath, []byte(`[1, 2, 3]`), 0o600))
	_, _, err = importSinglePath(t.Context(), http.DefaultClient, viewer, scalarPath)
	require.ErrorContains(t, err, "OTLP input must contain JSON objects")

	_, evalResAfter, err := requestQuery(t.Context(), http.DefaultClient, viewer, "select count(*)::varchar from eval_experiments", 1)
	require.NoError(t, err)
	assert.Equal(t, "3", evalResAfter.Rows[0][0])
}

func TestParseEvalImportHTTPResponseValidatesRequiredFields(t *testing.T) {
	t.Parallel()
	for _, rawBody := range []string{
		`{}`,
		`{"format":"promptfoo_json"}`,
		`{"format":"","experiments":1,"writtenRecords":1,"writtenResults":1,"skippedUnchanged":0,"rejectedResults":0}`,
		`{"format":"promptfoo_json","experiments":-1,"writtenRecords":1,"writtenResults":1,"skippedUnchanged":0,"rejectedResults":0}`,
	} {
		resp := &http.Response{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Body:       io.NopCloser(strings.NewReader(rawBody)),
		}
		_, _, err := parseEvalImportHTTPResponse(resp)
		require.Error(t, err, "expected invalid response body %s to fail validation", rawBody)
	}
}

func TestParseEvalImportHTTPResponseCountsPartialAcceptance(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name         string
		body         string
		wantAccepted int
		wantIssues   []string
	}{
		{
			name:         "written records positive with row issues counts request as accepted",
			body:         `{"format":"generic_jsonl","experiments":1,"writtenRecords":2,"writtenResults":0,"skippedUnchanged":0,"rejectedResults":1,"issues":["Rejected 1 evaluation result rows"]}`,
			wantAccepted: 1,
			wantIssues:   []string{"Rejected 1 evaluation result rows"},
		},
		{
			name:         "written results positive with row issues counts request as accepted",
			body:         `{"format":"generic_jsonl","experiments":1,"writtenRecords":0,"writtenResults":1,"skippedUnchanged":0,"rejectedResults":1,"issues":["Rejected 1 evaluation result rows"]}`,
			wantAccepted: 1,
			wantIssues:   []string{"Rejected 1 evaluation result rows"},
		},
		{
			name:         "nothing written with row issues reports zero accepted requests",
			body:         `{"format":"generic_jsonl","experiments":0,"writtenRecords":0,"writtenResults":0,"skippedUnchanged":0,"rejectedResults":2,"issues":["Rejected 2 evaluation result rows"]}`,
			wantAccepted: 0,
			wantIssues:   []string{"Rejected 2 evaluation result rows"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := &http.Response{
				StatusCode: http.StatusOK,
				Status:     "200 OK",
				Body:       io.NopCloser(strings.NewReader(tc.body)),
			}
			accepted, issues, err := parseEvalImportHTTPResponse(resp)
			require.NoError(t, err)
			assert.Equal(t, tc.wantAccepted, accepted)
			assert.Equal(t, tc.wantIssues, issues)
		})
	}
}

func TestParseEvalImportHTTPResponseReports404EndpointMessage(t *testing.T) {
	t.Parallel()
	resp := &http.Response{
		StatusCode: http.StatusNotFound,
		Status:     "404 Not Found",
		Body:       io.NopCloser(strings.NewReader("404 page not found")),
	}
	accepted, issues, err := parseEvalImportHTTPResponse(resp)
	require.NoError(t, err)
	assert.Equal(t, 0, accepted)
	assert.Equal(t, []string{"viewer does not expose /api/evals/import (check --endpoint or viewer version)"}, issues)
}

type endlessTokenReader struct {
	prefix []byte
	fill   byte
	read   int64
}

func (r *endlessTokenReader) Read(p []byte) (int, error) {
	n := 0
	for n < len(p) {
		if r.read < int64(len(r.prefix)) {
			p[n] = r.prefix[r.read]
		} else {
			p[n] = r.fill
		}
		r.read++
		n++
	}
	return n, nil
}

func TestIsEvalsJSONStreamBoundedStopsOnOversizedFirstToken(t *testing.T) {
	t.Parallel()
	const capBytes int64 = 64 * 1024

	src := &endlessTokenReader{
		prefix: []byte(`{"input":"`),
		fill:   'x',
	}
	isEvals, err := isEvalsJSONStreamBounded(t.Context(), src, capBytes)
	require.Error(t, err)
	assert.False(t, isEvals)
	assert.Contains(t, err.Error(), "exceeds")
	assert.LessOrEqual(t, src.read, capBytes+1)

	// Valid OTLP JSONL exits on the first key even if trailing lines exceed capBytes.
	otlpStream := io.MultiReader(
		strings.NewReader(`{"resourceSpans":[]}`+"\n"),
		&endlessTokenReader{prefix: []byte(`{"resourceSpans":"`), fill: 'y'},
	)
	isOTLPEvals, err := isEvalsJSONStreamBounded(t.Context(), otlpStream, capBytes)
	require.NoError(t, err)
	assert.False(t, isOTLPEvals)

	// Valid Evals JSONL finishes on the first line even when the overall stream is larger than capBytes.
	evalsStream := io.MultiReader(
		strings.NewReader(`{"input":"hello","output":"world","score":1}`+"\n"),
		&endlessTokenReader{prefix: []byte(`{"input":"`), fill: 'z'},
	)
	isValidEvals, err := isEvalsJSONStreamBounded(t.Context(), evalsStream, capBytes)
	require.NoError(t, err)
	assert.True(t, isValidEvals)
}

func TestCLIRoutesATIFAndHarborTrialJSONWithoutFalsePositiveOnOTLP(t *testing.T) {
	t.Parallel()
	viewer, _ := startCLIImportIntegration(t)
	tmp := t.TempDir()

	// 1. ATIF Harbor trajectory JSON without schema_version or trajectory_id (session_id + agent + steps).
	atifPath := filepath.Join(tmp, "atif-traj.json")
	require.NoError(t, os.WriteFile(atifPath, []byte(`{
		"session_id": "atif-sess-1",
		"agent": {"name": "codex", "model_name": "gpt-5"},
		"steps": [
			{"step_id": 1, "source": "user", "message": "fix lint"},
			{"step_id": 2, "source": "agent", "message": "done"}
		]
	}`), 0o600))

	// 2. Harbor trial JSON without schema_version / task_name (trial_name + agent_info) is classified as Evals by CLI.
	isTrialEvals, err := isEvalsJSONStreamBounded(t.Context(), strings.NewReader(`{
		"trial_name": "cli-trial__001",
		"agent_info": {"name": "claude-code", "model_info": {"name": "claude-4"}}
	}`), 1<<20)
	require.NoError(t, err)
	assert.True(t, isTrialEvals)

	// 2b. Harbor trial result JSON (task_name + trial_name + agent_info) routes through CLI to /api/evals/import and imports.
	trialPath := filepath.Join(tmp, "trial-only.json")
	require.NoError(t, os.WriteFile(trialPath, []byte(`{
		"task_name": "cli-task",
		"trial_name": "cli-trial__001",
		"agent_info": {"name": "claude-code", "model_info": {"name": "claude-4"}},
		"started_at": "2026-05-01T10:00:00Z",
		"finished_at": "2026-05-01T10:00:05Z"
	}`), 0o600))

	output := runImportIntegrationCLI(t, viewer, atifPath, trialPath)
	assert.Contains(t, output, "Received")

	_, expRes, err := requestQuery(t.Context(), http.DefaultClient, viewer, "select count(*)::varchar from eval_experiments where source = 'harbor'", 1)
	require.NoError(t, err)
	assert.Equal(t, "2", expRes.Rows[0][0])

	_, stepRes, err := requestQuery(t.Context(), http.DefaultClient, viewer, "select count(*)::varchar from eval_steps", 1)
	require.NoError(t, err)
	assert.Equal(t, "1", stepRes.Rows[0][0])

	// 3. OTLP JSON files never false-positive as Evals even if extra fields overlap.
	for _, otlpJSON := range []string{
		`{"resourceSpans":[]}`,
		`{"resourceLogs":[]}`,
		`{"resourceMetrics":[]}`,
		`{"session_id":"s1","agent":{"name":"x"},"steps":[],"resourceSpans":[]}`,
	} {
		got, scanErr := isEvalsJSONStreamBounded(t.Context(), strings.NewReader(otlpJSON), 1<<20)
		require.NoError(t, scanErr)
		assert.False(t, got, "OTLP JSON %s must not route to Evals", otlpJSON)
	}

	// 4. Non-eval JSON without session_id+agent+steps stays non-eval.
	for _, nonEvalJSON := range []string{
		`{"id":1,"username":"alice"}`,
		`{"session_id":"only-session"}`,
		`{"session_id":null,"agent":{"name":"x"},"steps":[]}`,
	} {
		got, scanErr := isEvalsJSONStreamBounded(t.Context(), strings.NewReader(nonEvalJSON), 1<<20)
		require.NoError(t, scanErr)
		assert.False(t, got, "non-eval JSON %s must not route to Evals", nonEvalJSON)
	}
}
