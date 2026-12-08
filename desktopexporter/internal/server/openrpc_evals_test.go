//go:build evals

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/server/apidoc"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/server/rpc"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/evals"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/ingest"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction"
	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/ipc"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"golang.org/x/exp/jsonrpc2"
)

func strPtrEval(v string) *string   { return &v }
func u64PtrEval(v uint64) *uint64   { return &v }
func f64PtrEval(v float64) *float64 { return &v }
func boolPtrEval(v bool) *bool      { return &v }

func TestEvalsOpenRPCAndArrowEndToEnd(t *testing.T) {
	handler, st := newRPCTestHandler(t)
	s, err := NewServer("localhost:0", 0, st, zap.NewNop(), nil)
	require.NoError(t, err)
	redactor, err := redaction.Default()
	require.NoError(t, err)

	negZero := math.Copysign(0, -1)
	sharedCaseID := "case-shared"
	sharedSourceStepID := "step-shared"
	ingestRun := func(evalID, name, model, outputText string, score float64, passed bool) string {
		batch := evals.ExperimentBatch{
			Evaluation:        "orca-bench",
			Name:              name,
			Source:            "harbor",
			SourceEvalID:      strPtrEval(evalID),
			SourcePath:        strPtrEval("/runs/" + evalID),
			Model:             strPtrEval(model),
			Agent:             strPtrEval("mini-swe"),
			PromptVariant:     strPtrEval("v1"),
			ObservedTimestamp: 1700000000000000000,
			StartTime:         u64PtrEval(1700000000000000000),
			EndTime:           u64PtrEval(1700000005000000000),
			Duration:          u64PtrEval(5000000000),
			CostCurrency:      strPtrEval("USD"),
			Config:            evals.MapValue(map[string]evals.Value{"temperature": evals.Float64Value(0.2)}),
			Metadata:          evals.MapValue(map[string]evals.Value{"env": evals.StringValue("prod")}),
			SummaryGrades: []evals.GradeInput{
				{
					Name:   strPtrEval("accuracy"),
					Grader: strPtrEval("judge"),
					Passed: boolPtrEval(passed),
					Score:  f64PtrEval(score),
					Extras: evals.MapValue(map[string]evals.Value{"notes": evals.StringValue("summary")}),
				},
			},
			Results: []evals.ResultInput{
				{
					Case: evals.CaseInput{
						SourceCaseID: &sharedCaseID,
						Ordinal:      u64PtrEval(1),
						Name:         strPtrEval("Shared Investigation Case"),
						Input:        evals.MapValue(map[string]evals.Value{"prompt": evals.StringValue("Find root cause")}),
						Target:       evals.MapValue(map[string]evals.Value{"answer": evals.StringValue("oom")}),
						Metadata:     evals.MapValue(map[string]evals.Value{"difficulty": evals.StringValue("hard")}),
					},
					SourceResultID:    strPtrEval("res-1"),
					RepeatIndex:       u64PtrEval(0),
					Ordinal:           u64PtrEval(1),
					Status:            strPtrEval(map[bool]string{true: "passed", false: "failed"}[passed]),
					ObservedTimestamp: u64PtrEval(1700000000000000000),
					StartTime:         u64PtrEval(1700000001000000000),
					EndTime:           u64PtrEval(1700000004000000000),
					Duration:          u64PtrEval(3000000000),
					InputTokens:       u64PtrEval(120),
					OutputTokens:      u64PtrEval(40),
					TotalTokens:       u64PtrEval(160),
					Cost:              f64PtrEval(0.0125),
					CostCurrency:      strPtrEval("USD"),
					Output:            evals.StringValue(outputText),
					Extras: evals.MapValue(map[string]evals.Value{
						"cache_tokens":     evals.Int64Value(15),
						"reasoning_tokens": evals.Int64Value(5),
					}),
					Grades: []evals.GradeInput{
						{
							Name:        strPtrEval("accuracy"),
							Grader:      strPtrEval("judge"),
							Passed:      boolPtrEval(passed),
							Score:       f64PtrEval(score),
							Explanation: strPtrEval("Checked answer"),
						},
					},
					Steps: []evals.StepInput{
						{
							SourceStepID:      &sharedSourceStepID,
							Ordinal:           u64PtrEval(1),
							Kind:              strPtrEval("tool"),
							Name:              strPtrEval("grep_logs"),
							Status:            strPtrEval("ok"),
							ObservedTimestamp: u64PtrEval(1700000002000000000),
							StartTime:         u64PtrEval(1700000002000000000),
							EndTime:           u64PtrEval(1700000002500000000),
							Duration:          u64PtrEval(500000000),
							InputTokens:       u64PtrEval(20),
							OutputTokens:      u64PtrEval(10),
							TotalTokens:       u64PtrEval(30),
							Cost:              f64PtrEval(0.002),
							CostCurrency:      strPtrEval("USD"),
							Input:             evals.MapValue(map[string]evals.Value{"pattern": evals.StringValue("OOMKilled")}),
							Output:            evals.StringValue("matched line 42"),
							Extras:            evals.MapValue(map[string]evals.Value{"cached_tokens": evals.Int64Value(7)}),
						},
					},
				},
			},
		}
		out, inErr := evals.IngestExperiment(t.Context(), st, batch, redactor)
		require.NoError(t, inErr)
		return ingest.FormatUUID(out.ExperimentID)
	}

	run1 := ingestRun("eval-1", "Run One", "claude-sonnet-4-6", "out-1", 1.0, true)
	run2 := ingestRun("eval-2", "Run Two", "claude-opus-4-7", "out-2", negZero, false)

	// Legacy unapproved REST run endpoints must not exist in EVALS=1 either.
	for _, path := range []string{"/api/evals/runs", "/api/evals/runs/" + run1} {
		w := httptest.NewRecorder()
		s.server.Handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, http.StatusNotFound, w.Code, path)
	}

	document := apidoc.OpenRPCDocument()
	schemas := document["components"].(map[string]any)["schemas"].(map[string]any)
	validateRPC := func(method string, params any) any {
		t.Helper()
		res, callErr := handler.Handle(context.Background(), createRPCRequest(method, params))
		require.NoError(t, callErr, method)
		raw, mErr := json.Marshal(res)
		require.NoError(t, mErr)
		var value any
		require.NoError(t, rpc.DecodeParams(raw, &value))
		matched := false
		for _, spec := range document["methods"].([]apidoc.RPCMethodDescription) {
			if spec.Name == method {
				matched = true
				require.NoError(t, checkRPCWireSchema(spec.Result.Schema, value, schemas), method)
			}
		}
		require.True(t, matched, "method %q missing from OpenRPCDocument", method)
		return value
	}

	// 1. Attribute definitions (RPC + Arrow)
	attrs := validateRPC("getEvalAttributeDefinitions", map[string]any{}).([]any)
	require.NotEmpty(t, attrs)
	attrBatch := readEvalArrowDataset(t, handler, "getEvalAttributeDefinitions", `{}`)
	defer attrBatch.Release()
	require.Equal(t, len(attrs), int(attrBatch.NumRows()))

	// 2. Summary search (RPC + Arrow)
	summaries := validateRPC("searchEvalRunSummaries", map[string]any{
		"datasets": []string{"orca-bench"},
		"sort":     map[string]any{"field": "started", "direction": "desc"},
	}).([]any)
	require.Len(t, summaries, 2)
	sumBatch := readEvalArrowDataset(t, handler, "searchEvalRunSummaries", `{"datasets":["orca-bench"]}`)
	defer sumBatch.Release()
	require.Equal(t, int64(2), sumBatch.NumRows())

	// 3. Run view (RPC + Arrow)
	view := validateRPC("getEvalRunView", map[string]any{"runID": run1}).(map[string]any)
	require.Equal(t, []any{run2}, view["comparableRunIDs"])
	cases := view["cases"].([]any)
	require.Len(t, cases, 1)
	caseUUID := cases[0].(map[string]any)["id"].(string)
	require.Empty(t, view["steps"].([]any))
	results := view["results"].([]any)
	require.Len(t, results, 1)
	require.Equal(t, json.Number("1"), results[0].(map[string]any)["stepCount"])

	viewBatch := readEvalArrowDataset(t, handler, "getEvalRunView", `{"runID":"`+run1+`"}`)
	defer viewBatch.Release()
	require.Equal(t, int64(1), viewBatch.NumRows())

	// 4. Case inspection across runs (RPC + Arrow, supporting UUID or sourceCaseID)
	caseDetail := validateRPC("getEvalCase", map[string]any{
		"runIDs": []string{run1, run2},
		"caseID": sharedCaseID,
	}).(map[string]any)
	require.Len(t, caseDetail["runs"].([]any), 2)
	require.Len(t, caseDetail["results"].([]any), 2)
	require.Equal(t, caseUUID, caseDetail["case"].(map[string]any)["id"])
	caseSteps := caseDetail["steps"].([]any)
	require.Len(t, caseSteps, 2)
	stepUUID := caseSteps[0].(map[string]any)["id"].(string)

	caseBatch := readEvalArrowDataset(t, handler, "getEvalCase", `{"runIDs":["`+run1+`","`+run2+`"],"caseID":"`+caseUUID+`"}`)
	defer caseBatch.Release()
	require.Equal(t, int64(1), caseBatch.NumRows())

	// 5. Step inspection (found with runID, notFound with different step, plus Arrow)
	stepFound := validateRPC("getEvalStep", map[string]any{"stepID": stepUUID, "runID": run1}).(map[string]any)
	require.Equal(t, "found", stepFound["status"])
	require.Equal(t, run1, stepFound["runID"])

	stepNotFound := validateRPC("getEvalStep", map[string]any{"stepID": "00000000-0000-0000-0000-000000000099"}).(map[string]any)
	require.Equal(t, "notFound", stepNotFound["status"])

	stepBatch := readEvalArrowDataset(t, handler, "getEvalStep", `{"stepID":"`+stepUUID+`","runID":"`+run1+`"}`)
	defer stepBatch.Release()
	require.Equal(t, int64(1), stepBatch.NumRows())
	require.Equal(t, stepUUID, stepBatch.Column(0).(*array.String).Value(0))

	// Ambiguous / notFound HTTP codes on /api/data/{method}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/data/{method}", handler.ServeArrow)

	wMissing := httptest.NewRecorder()
	mux.ServeHTTP(wMissing, httptest.NewRequest(http.MethodPost, "/api/data/getEvalRunView", bytes.NewBufferString(`{"runID":"00000000-0000-0000-0000-000000000099"}`)))
	require.Equal(t, http.StatusNotFound, wMissing.Code)

	wBadQuery := httptest.NewRecorder()
	mux.ServeHTTP(wBadQuery, httptest.NewRequest(http.MethodPost, "/api/data/searchEvalRunSummaries", bytes.NewBufferString(`{"query":{"type":"bad"}}`)))
	require.Equal(t, http.StatusBadRequest, wBadQuery.Code)

	// Confirm empty search result Arrow stream still includes schema.
	wEmpty := httptest.NewRecorder()
	mux.ServeHTTP(wEmpty, httptest.NewRequest(http.MethodPost, "/api/data/searchEvalRunSummaries", bytes.NewBufferString(`{"datasets":["missing"]}`)))
	require.Equal(t, http.StatusOK, wEmpty.Code)
	require.Equal(t, "0", wEmpty.Header().Get("X-Arrow-Rows"))
	emptyReader, err := ipc.NewReader(bytes.NewReader(wEmpty.Body.Bytes()))
	require.NoError(t, err)
	require.NotEmpty(t, emptyReader.Schema().Fields())
	emptyReader.Release()

	// Verify missing required positional slot errors cleanly before hitting store.
	_, err = handler.Handle(context.Background(), createRPCRequest("getEvalCase", []any{[]string{run1}}))
	require.ErrorIs(t, err, jsonrpc2.ErrInvalidParams)

	// 6. Delete run & clear evals
	delRes := validateRPC("deleteEvalRun", map[string]any{"runID": run1}).(map[string]any)
	require.Equal(t, true, delRes["deleted"])
	delAgain := validateRPC("deleteEvalRun", map[string]any{"runID": run1}).(map[string]any)
	require.Equal(t, false, delAgain["deleted"])

	clearRes := validateRPC("clearEvals", map[string]any{})
	require.Equal(t, "Evals cleared successfully", clearRes)
	remaining := validateRPC("searchEvalRunSummaries", map[string]any{}).([]any)
	require.Empty(t, remaining)
}

func readEvalArrowDataset(t *testing.T, h *rpc.Handler, method, params string) arrow.RecordBatch {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/data/{method}", h.ServeArrow)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/data/"+method, bytes.NewBufferString(params)))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	reader, err := ipc.NewReader(bytes.NewReader(w.Body.Bytes()))
	require.NoError(t, err)
	defer reader.Release()
	require.True(t, reader.Next())
	rec := reader.RecordBatch()
	rec.Retain()
	return rec
}
