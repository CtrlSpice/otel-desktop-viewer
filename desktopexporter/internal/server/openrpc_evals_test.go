//go:build evals

package server

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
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
			Config: evals.MapValue(map[string]evals.Value{
				"temperature":           evals.Float64Value(0.2),
				"model_generate_config": evals.MapValue(map[string]evals.Value{"reasoning_effort": evals.StringValue("high")}),
			}),
			Metadata: evals.MapValue(map[string]evals.Value{"env": evals.StringValue("prod")}),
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
	require.Equal(t, "high", summaries[0].(map[string]any)["reasoningEffort"])
	effortCol := sumBatch.Column(sumBatch.Schema().FieldIndices("reasoningEffort")[0]).(*array.String)
	require.Equal(t, "high", effortCol.Value(0))

	// 3. Run view (RPC + Arrow, without and with query)
	view := validateRPC("getEvalRunView", map[string]any{"runID": run1}).(map[string]any)
	require.Equal(t, []any{run2}, view["comparableRunIDs"])
	cases := view["cases"].([]any)
	require.Len(t, cases, 1)
	require.Equal(t, true, cases[0].(map[string]any)["matched"])
	caseUUID := cases[0].(map[string]any)["id"].(string)
	require.Empty(t, view["steps"].([]any))
	results := view["results"].([]any)
	require.Len(t, results, 1)
	require.Equal(t, json.Number("1"), results[0].(map[string]any)["stepCount"])
	require.Equal(t, json.Number("1"), results[0].(map[string]any)["turnCount"])
	require.Equal(t, "o", results[0].(map[string]any)["turnMask"])

	filteredView := validateRPC("getEvalRunView", map[string]any{
		"runID": run1,
		"query": map[string]any{
			"type":  "text",
			"query": map[string]any{"fieldOperator": "CONTAINS", "value": "unmatched_needle"},
		},
	}).(map[string]any)
	filteredCases := filteredView["cases"].([]any)
	require.Len(t, filteredCases, 1)
	require.Equal(t, false, filteredCases[0].(map[string]any)["matched"])

	_, badViewErr := handler.Handle(context.Background(), createRPCRequest("getEvalRunView", map[string]any{
		"runID": run1,
		"query": map[string]any{"type": "bad"},
	}))
	require.ErrorIs(t, badViewErr, rpc.ErrInvalidQuery)

	viewBatch := readEvalArrowDataset(t, handler, "getEvalRunView", `{"runID":"`+run1+`"}`)
	defer viewBatch.Release()
	require.Equal(t, int64(1), viewBatch.NumRows())

	filteredViewBatch := readEvalArrowDataset(t, handler, "getEvalRunView", `{"runID":"`+run1+`","query":{"type":"text","query":{"fieldOperator":"CONTAINS","value":"OOMKilled"}}}`)
	defer filteredViewBatch.Release()
	require.Equal(t, int64(1), filteredViewBatch.NumRows())
	filteredCasesArrow := filteredViewBatch.Column(filteredViewBatch.Schema().FieldIndices("cases")[0]).(*array.List).ListValues().(*array.Struct)
	matchedIdx := filteredCasesArrow.DataType().(*arrow.StructType).FieldIndices("matched")[0]
	require.True(t, filteredCasesArrow.Field(matchedIdx).(*array.Boolean).Value(0))

	// 4. Case inspection across runs (RPC + Arrow, supporting UUID or sourceCaseID)
	caseDetail := validateRPC("getEvalCase", map[string]any{
		"runIDs": []string{run1, run2},
		"caseID": sharedCaseID,
	}).(map[string]any)
	require.Len(t, caseDetail["runs"].([]any), 2)
	caseResults := caseDetail["results"].([]any)
	require.Len(t, caseResults, 2)
	require.Equal(t, json.Number("1"), caseResults[0].(map[string]any)["turnCount"])
	require.Equal(t, "o", caseResults[0].(map[string]any)["turnMask"])
	require.Equal(t, caseUUID, caseDetail["case"].(map[string]any)["id"])
	caseSteps := caseDetail["steps"].([]any)
	require.Len(t, caseSteps, 2)
	caseStep0 := caseSteps[0].(map[string]any)
	stepUUID := caseStep0["id"].(string)
	require.Equal(t, json.Number("0"), caseStep0["depth"])
	require.Equal(t, json.Number("0"), caseStep0["childCount"])
	require.Equal(t, `{pattern: "OOMKilled"}`, caseStep0["inputPreview"])

	caseBatch := readEvalArrowDataset(t, handler, "getEvalCase", `{"runIDs":["`+run1+`","`+run2+`"],"caseID":"`+caseUUID+`"}`)
	defer caseBatch.Release()
	require.Equal(t, int64(1), caseBatch.NumRows())
	caseStepsCol := caseBatch.Column(caseBatch.Schema().FieldIndices("steps")[0]).(*array.List).ListValues().(*array.Struct)
	caseStepsType := caseStepsCol.DataType().(*arrow.StructType)
	require.NotEmpty(t, caseStepsType.FieldIndices("depth"))
	require.NotEmpty(t, caseStepsType.FieldIndices("childCount"))
	require.NotEmpty(t, caseStepsType.FieldIndices("parentStepID"))
	require.NotEmpty(t, caseStepsType.FieldIndices("turnStepID"))
	require.NotEmpty(t, caseStepsType.FieldIndices("errorPatternKey"))
	inputPreviewIdx := caseStepsType.FieldIndices("inputPreview")
	require.NotEmpty(t, inputPreviewIdx)
	require.Equal(t, `{pattern: "OOMKilled"}`, caseStepsCol.Field(inputPreviewIdx[0]).(*array.String).Value(0))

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
	require.NotEmpty(t, stepBatch.Schema().FieldIndices("turnStepID"))

	// Validate non-null turnStepID, parentStepID, turnCount, and turnMask against OpenRPC and Arrow.
	hierBatch := evals.ExperimentBatch{
		Evaluation:        "orca-bench-hier",
		Name:              "Turn Link Run",
		Source:            "harbor",
		SourceEvalID:      strPtrEval("eval-hier"),
		ObservedTimestamp: 1700000001000000000,
		Results: []evals.ResultInput{
			{
				Case: evals.CaseInput{
					SourceCaseID: strPtrEval("case-hier"),
					Ordinal:      u64PtrEval(0),
					Name:         strPtrEval("Hierarchy Case"),
					Input:        evals.StringValue("check hierarchy"),
				},
				SourceResultID: strPtrEval("res-hier"),
				Status:         strPtrEval("passed"),
				Steps: []evals.StepInput{
					{SourceStepID: strPtrEval("sub"), Ordinal: u64PtrEval(0), Kind: strPtrEval("subtask"), Name: strPtrEval("worker")},
					{SourceStepID: strPtrEval("m1"), ParentStepID: strPtrEval("sub"), Ordinal: u64PtrEval(1), Kind: strPtrEval("model"), Name: strPtrEval("gpt-5")},
					{SourceStepID: strPtrEval("t1"), ParentStepID: strPtrEval("sub"), TurnStepID: strPtrEval("m1"), Ordinal: u64PtrEval(2), Kind: strPtrEval("tool"), Name: strPtrEval("search")},
				},
			},
		},
	}
	hierOut, err := evals.IngestExperiment(t.Context(), st, hierBatch, redactor)
	require.NoError(t, err)
	hierRunID := ingest.FormatUUID(hierOut.ExperimentID)

	hierView := validateRPC("getEvalRunView", map[string]any{"runID": hierRunID}).(map[string]any)
	hierRes := hierView["results"].([]any)[0].(map[string]any)
	require.Equal(t, json.Number("2"), hierRes["turnCount"])
	require.Equal(t, "st", hierRes["turnMask"])

	hierCase := validateRPC("getEvalCase", map[string]any{"runIDs": []string{hierRunID}, "caseID": "case-hier"}).(map[string]any)
	hierCaseRes := hierCase["results"].([]any)[0].(map[string]any)
	require.Equal(t, json.Number("2"), hierCaseRes["turnCount"])
	require.Equal(t, "st", hierCaseRes["turnMask"])
	hierSteps := hierCase["steps"].([]any)
	require.Len(t, hierSteps, 3)
	subStep := hierSteps[0].(map[string]any)
	modelStep := hierSteps[1].(map[string]any)
	toolStep := hierSteps[2].(map[string]any)
	require.Equal(t, subStep["id"], modelStep["parentStepID"])
	require.Equal(t, subStep["id"], toolStep["parentStepID"])
	require.Equal(t, modelStep["id"], toolStep["turnStepID"])

	hierStepFound := validateRPC("getEvalStep", map[string]any{"stepID": toolStep["id"], "runID": hierRunID}).(map[string]any)
	hierStepObj := hierStepFound["step"].(map[string]any)
	require.Equal(t, subStep["id"], hierStepObj["parentStepID"])
	require.Equal(t, modelStep["id"], hierStepObj["turnStepID"])

	// Ambiguous / notFound / badRequest HTTP codes on /api/data/{method}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/data/{method}", handler.ServeArrow)

	wMissing := httptest.NewRecorder()
	mux.ServeHTTP(wMissing, httptest.NewRequest(http.MethodPost, "/api/data/getEvalRunView", bytes.NewBufferString(`{"runID":"00000000-0000-0000-0000-000000000099"}`)))
	require.Equal(t, http.StatusNotFound, wMissing.Code)

	wStepMissing := httptest.NewRecorder()
	mux.ServeHTTP(wStepMissing, httptest.NewRequest(http.MethodPost, "/api/data/getEvalStep", bytes.NewBufferString(`{"stepID":"00000000-0000-0000-0000-000000000099"}`)))
	require.Equal(t, http.StatusNotFound, wStepMissing.Code)

	wStepLimit := httptest.NewRecorder()
	mux.ServeHTTP(wStepLimit, httptest.NewRequest(http.MethodPost, "/api/data/getEvalStep", bytes.NewBufferString(`{"stepID":"`+stepUUID+`","limit":1}`)))
	require.Equal(t, http.StatusBadRequest, wStepLimit.Code)

	wStepLimitPos := httptest.NewRecorder()
	mux.ServeHTTP(wStepLimitPos, httptest.NewRequest(http.MethodPost, "/api/data/getEvalStep", bytes.NewBufferString(`["`+stepUUID+`",null,1]`)))
	require.Equal(t, http.StatusBadRequest, wStepLimitPos.Code)

	// Duplicate step UUID onto run2 so getEvalStep without runID sees an ambiguous match across runs.
	require.NoError(t, st.WithDBWrite(func(db *sql.DB) error {
		_, execErr := db.ExecContext(context.Background(), `
			insert into eval_step_rows (
				id, experiment_id, result_id, case_id, step_order, kind, name
			) values ($1::uuid, $2::uuid, $3::uuid, $4::uuid, 1, 'tool', 'grep_logs')
		`, stepUUID, run2, "00000000-0000-0000-0000-00000000aa02", caseUUID)
		return execErr
	}))

	wStepAmbiguous := httptest.NewRecorder()
	mux.ServeHTTP(wStepAmbiguous, httptest.NewRequest(http.MethodPost, "/api/data/getEvalStep", bytes.NewBufferString(`{"stepID":"`+stepUUID+`"}`)))
	require.Equal(t, http.StatusBadRequest, wStepAmbiguous.Code)
	require.Contains(t, wStepAmbiguous.Body.String(), "-32019")

	wViewBadQuery := httptest.NewRecorder()
	mux.ServeHTTP(wViewBadQuery, httptest.NewRequest(http.MethodPost, "/api/data/getEvalRunView", bytes.NewBufferString(`{"runID":"`+run1+`","query":{"type":"bad"}}`)))
	require.Equal(t, http.StatusBadRequest, wViewBadQuery.Code)

	wViewMissingValidQuery := httptest.NewRecorder()
	mux.ServeHTTP(wViewMissingValidQuery, httptest.NewRequest(http.MethodPost, "/api/data/getEvalRunView", bytes.NewBufferString(`{"runID":"00000000-0000-0000-0000-000000000099","query":{"type":"text","query":{"fieldOperator":"CONTAINS","value":"ok"}}}`)))
	require.Equal(t, http.StatusNotFound, wViewMissingValidQuery.Code)

	wBadQuery := httptest.NewRecorder()
	mux.ServeHTTP(wBadQuery, httptest.NewRequest(http.MethodPost, "/api/data/searchEvalRunSummaries", bytes.NewBufferString(`{"query":{"type":"bad"}}`)))
	require.Equal(t, http.StatusBadRequest, wBadQuery.Code)

	// getEvalCase rejects > 64 runIDs on both JSON-RPC and Arrow.
	tooManyRuns := make([]string, 65)
	for i := range tooManyRuns {
		tooManyRuns[i] = run1
	}
	_, err = handler.Handle(context.Background(), createRPCRequest("getEvalCase", map[string]any{"runIDs": tooManyRuns, "caseID": caseUUID}))
	require.ErrorIs(t, err, jsonrpc2.ErrInvalidParams)
	tooManyRunsJSON, err := json.Marshal(map[string]any{"runIDs": tooManyRuns, "caseID": caseUUID})
	require.NoError(t, err)
	wTooManyRuns := httptest.NewRecorder()
	mux.ServeHTTP(wTooManyRuns, httptest.NewRequest(http.MethodPost, "/api/data/getEvalCase", bytes.NewReader(tooManyRunsJSON)))
	require.Equal(t, http.StatusBadRequest, wTooManyRuns.Code)

	// 5.5 Dataset Overview & Cross-Run Case Outcomes (RPC + Arrow + OpenRPC validation)
	overview := validateRPC("getEvalDatasetOverview", map[string]any{
		"datasets":  []string{"orca-bench"},
		"minRuns":   1,
		"caseLimit": 10,
		"caseSort":  map[string]any{"field": "passPowK", "direction": "asc"},
	}).(map[string]any)
	overviewSummary := overview["summary"].(map[string]any)
	require.Equal(t, json.Number("2"), overviewSummary["runCount"])
	require.Equal(t, json.Number("2"), overviewSummary["modelCount"])
	require.Equal(t, json.Number("1"), overviewSummary["distinctCaseCount"])
	overviewCases := overview["cases"].([]any)
	require.Len(t, overviewCases, 1)
	require.Equal(t, sharedCaseID, overviewCases[0].(map[string]any)["canonicalCaseKey"])

	overviewBatch := readEvalArrowDataset(t, handler, "getEvalDatasetOverview", `{"datasets":["orca-bench"],"minRuns":1}`)
	defer overviewBatch.Release()
	require.Equal(t, int64(1), overviewBatch.NumRows())
	overviewCasesArrow := overviewBatch.Column(overviewBatch.Schema().FieldIndices("cases")[0]).(*array.List).ListValues().(*array.Struct)
	require.Equal(t, 1, overviewCasesArrow.Len())

	caseOutcomes := validateRPC("getEvalDatasetCaseOutcomes", map[string]any{
		"datasets":         []string{"orca-bench"},
		"canonicalCaseKey": sharedCaseID,
		"limit":            10,
	}).(map[string]any)
	require.Equal(t, sharedCaseID, caseOutcomes["canonicalCaseKey"])
	require.Len(t, caseOutcomes["outcomes"].([]any), 2)

	caseOutcomesBatch := readEvalArrowDataset(t, handler, "getEvalDatasetCaseOutcomes", `{"datasets":["orca-bench"],"canonicalCaseKey":"`+sharedCaseID+`"}`)
	defer caseOutcomesBatch.Release()
	require.Equal(t, int64(1), caseOutcomesBatch.NumRows())
	outcomesArrow := caseOutcomesBatch.Column(caseOutcomesBatch.Schema().FieldIndices("outcomes")[0]).(*array.List).ListValues().(*array.Struct)
	require.Equal(t, 2, outcomesArrow.Len())

	// Overview & outcomes error mapping over JSON-RPC and Arrow (/api/data/{method})
	wOverviewBadSort := httptest.NewRecorder()
	mux.ServeHTTP(wOverviewBadSort, httptest.NewRequest(http.MethodPost, "/api/data/getEvalDatasetOverview", bytes.NewBufferString(`{"caseSort":{"field":"bad","direction":"asc"}}`)))
	require.Equal(t, http.StatusBadRequest, wOverviewBadSort.Code)

	wOverviewBadLimit := httptest.NewRecorder()
	mux.ServeHTTP(wOverviewBadLimit, httptest.NewRequest(http.MethodPost, "/api/data/getEvalDatasetOverview", bytes.NewBufferString(`{"minRuns":0}`)))
	require.Equal(t, http.StatusBadRequest, wOverviewBadLimit.Code)

	wOutcomesMissing := httptest.NewRecorder()
	mux.ServeHTTP(wOutcomesMissing, httptest.NewRequest(http.MethodPost, "/api/data/getEvalDatasetCaseOutcomes", bytes.NewBufferString(`{"canonicalCaseKey":"missing-case"}`)))
	require.Equal(t, http.StatusNotFound, wOutcomesMissing.Code)

	wOutcomesBlank := httptest.NewRecorder()
	mux.ServeHTTP(wOutcomesBlank, httptest.NewRequest(http.MethodPost, "/api/data/getEvalDatasetCaseOutcomes", bytes.NewBufferString(`{"canonicalCaseKey":"   "}`)))
	require.Equal(t, http.StatusBadRequest, wOutcomesBlank.Code)

	// Confirm empty dataset overview Arrow stream preserves summary + 23-field cases list schema.
	wOverviewEmpty := httptest.NewRecorder()
	mux.ServeHTTP(wOverviewEmpty, httptest.NewRequest(http.MethodPost, "/api/data/getEvalDatasetOverview", bytes.NewBufferString(`{"datasets":["missing"]}`)))
	require.Equal(t, http.StatusOK, wOverviewEmpty.Code)
	require.Equal(t, "1", wOverviewEmpty.Header().Get("X-Arrow-Rows"))
	ovEmptyReader, err := ipc.NewReader(bytes.NewReader(wOverviewEmpty.Body.Bytes()))
	require.NoError(t, err)
	require.True(t, ovEmptyReader.Next())
	ovEmptyRec := ovEmptyReader.RecordBatch()
	ovCasesType := ovEmptyRec.Column(ovEmptyRec.Schema().FieldIndices("cases")[0]).DataType().(*arrow.ListType).Elem().(*arrow.StructType)
	require.Equal(t, 23, ovCasesType.NumFields())
	ovEmptyReader.Release()

	// Confirm empty search result Arrow stream still includes schema including new EvalRunSummary fields.
	wEmpty := httptest.NewRecorder()
	mux.ServeHTTP(wEmpty, httptest.NewRequest(http.MethodPost, "/api/data/searchEvalRunSummaries", bytes.NewBufferString(`{"datasets":["missing"]}`)))
	require.Equal(t, http.StatusOK, wEmpty.Code)
	require.Equal(t, "0", wEmpty.Header().Get("X-Arrow-Rows"))
	emptyReader, err := ipc.NewReader(bytes.NewReader(wEmpty.Body.Bytes()))
	require.NoError(t, err)
	require.NotEmpty(t, emptyReader.Schema().Fields())
	require.NotEmpty(t, emptyReader.Schema().FieldIndices("passAt1"))
	require.NotEmpty(t, emptyReader.Schema().FieldIndices("passPowK"))
	require.NotEmpty(t, emptyReader.Schema().FieldIndices("passAtK"))
	require.NotEmpty(t, emptyReader.Schema().FieldIndices("repeatScope"))
	require.NotEmpty(t, emptyReader.Schema().FieldIndices("costSource"))
	require.NotEmpty(t, emptyReader.Schema().FieldIndices("durationSource"))
	emptyReader.Release()

	// Verify OpenAPI /api/data/{method} advertises overview Arrow methods when Evals are built.
	openAPI := apidoc.OpenAPIDocument()
	dataMethodParam := openAPI["paths"].(map[string]any)["/api/data/{method}"].(map[string]any)["post"].(map[string]any)["parameters"].([]any)[0].(map[string]any)
	enumMethods := dataMethodParam["schema"].(map[string]any)["enum"].([]string)
	require.Contains(t, enumMethods, "getEvalDatasetOverview")
	require.Contains(t, enumMethods, "getEvalDatasetCaseOutcomes")
	require.Contains(t, enumMethods, "getEvalStepErrorFacets")

	// Verify getEvalStepErrorFacets over OpenRPC JSON-RPC, Arrow IPC, and parameter limits.
	facetsRes := validateRPC("getEvalStepErrorFacets", map[string]any{
		"runIDs": []string{run1, run2},
	}).(map[string]any)
	require.Contains(t, facetsRes, "totalFailingSteps")
	require.Contains(t, facetsRes, "totalAffectedCases")
	require.Contains(t, facetsRes, "toolFacets")
	require.Contains(t, facetsRes, "errorPatterns")
	require.Contains(t, facetsRes, "matches")

	facetsDatasetRes := validateRPC("getEvalStepErrorFacets", map[string]any{
		"datasets": []string{"o11y-bench"},
		"limit":    10,
	}).(map[string]any)
	require.Empty(t, facetsDatasetRes["matches"].([]any))

	facetsBatch := readEvalArrowDataset(t, handler, "getEvalStepErrorFacets", `{"runIDs":["`+run1+`","`+run2+`"],"limit":10}`)
	defer facetsBatch.Release()
	require.Equal(t, int64(1), facetsBatch.NumRows())
	require.NotEmpty(t, facetsBatch.Schema().FieldIndices("toolFacets"))
	require.NotEmpty(t, facetsBatch.Schema().FieldIndices("errorPatterns"))
	require.NotEmpty(t, facetsBatch.Schema().FieldIndices("matches"))

	for _, badParams := range []any{
		map[string]any{"limit": 0},
		map[string]any{"limit": 101},
		map[string]any{"runIDs": tooManyRuns},
	} {
		_, err = handler.Handle(context.Background(), createRPCRequest("getEvalStepErrorFacets", badParams))
		require.ErrorIs(t, err, jsonrpc2.ErrInvalidParams)
	}
	wBadFacets := httptest.NewRecorder()
	mux.ServeHTTP(wBadFacets, httptest.NewRequest(http.MethodPost, "/api/data/getEvalStepErrorFacets", bytes.NewBufferString(`{"limit":101}`)))
	require.Equal(t, http.StatusBadRequest, wBadFacets.Code)

	_, err = handler.Handle(context.Background(), createRPCRequest("getEvalStepErrorFacets", map[string]any{"runIDs": []string{"not-a-uuid"}}))
	require.ErrorIs(t, err, rpc.ErrInvalidEvalRunID)
	_, err = handler.Handle(context.Background(), createRPCRequest("getEvalStepErrorFacets", map[string]any{"runIDs": []string{"00000000-0000-0000-0000-000000000099"}}))
	require.ErrorIs(t, err, rpc.ErrEvalRunNotFound)

	// Verify getEvalStepErrorFacets optional params wrap nullable anyOf once (not double-wrapped).
	for _, m := range document["methods"].([]apidoc.RPCMethodDescription) {
		if m.Name != "getEvalStepErrorFacets" {
			continue
		}
		for _, p := range m.Params {
			if p.Name != "runIDs" && p.Name != "datasets" && p.Name != "limit" {
				continue
			}
			branches, ok := p.Schema["anyOf"].([]any)
			require.True(t, ok, "param %s should have top-level anyOf", p.Name)
			require.Len(t, branches, 2, "param %s should have exactly 2 anyOf branches", p.Name)
			require.Equal(t, map[string]any{"type": "null"}, branches[1], "param %s second branch should be null", p.Name)
			inner, ok := branches[0].(map[string]any)
			require.True(t, ok)
			if innerAnyOf, hasInner := inner["anyOf"].([]any); hasInner {
				for _, b := range innerAnyOf {
					require.NotEqual(t, map[string]any{"type": "null"}, b, "param %s must not double-wrap null", p.Name)
				}
			}
		}
	}

	// Verify missing required positional slot errors cleanly before hitting store.
	_, err = handler.Handle(context.Background(), createRPCRequest("getEvalCase", []any{[]string{run1}}))
	require.ErrorIs(t, err, jsonrpc2.ErrInvalidParams)

	// 5.6 Local Eval Tags & Notes (OpenRPC, error codes -32020..-32023, commitbridge revision, Arrow & JSON hydration)
	revBefore, _, closed := st.CommitSnapshot()
	require.False(t, closed)

	addCaseTag := validateRPC("addEvalTag", map[string]any{
		"scopeKind":  "case",
		"evaluation": "orca-bench",
		"scopeKey":   sharedCaseID,
		"tag":        "  Bad   Grader ",
	}).(map[string]any)
	require.Equal(t, "case", addCaseTag["scopeKind"])
	require.Equal(t, "orca-bench", addCaseTag["evaluation"])
	require.Equal(t, sharedCaseID, addCaseTag["scopeKey"])
	require.Equal(t, "bad grader", addCaseTag["tag"])
	require.Equal(t, []any{"bad grader"}, addCaseTag["tags"])

	revAfterTag, _, _ := st.CommitSnapshot()
	require.Greater(t, revAfterTag, revBefore)

	_ = validateRPC("addEvalTag", map[string]any{
		"scopeKind":  "experiment",
		"evaluation": "",
		"scopeKey":   run1,
		"tag":        "baseline",
	})
	_ = validateRPC("setEvalNote", map[string]any{
		"scopeKind":  "case",
		"evaluation": "orca-bench",
		"scopeKey":   sharedCaseID,
		"note":       "  flaky verifier timeout  ",
	})
	setExpNote := validateRPC("setEvalNote", map[string]any{
		"scopeKind":  "experiment",
		"evaluation": "",
		"scopeKey":   run1,
		"note":       "run1 note",
	}).(map[string]any)
	require.Equal(t, "run1 note", setExpNote["note"])

	listedTags := validateRPC("listEvalTags", map[string]any{"evaluation": "orca-bench"}).(map[string]any)
	require.Len(t, listedTags["tags"].([]any), 2)

	// Verify hydrated fields in searchEvalRunSummaries, getEvalRunView, and getEvalCase (RPC + Arrow).
	hydratedSums := validateRPC("searchEvalRunSummaries", map[string]any{"datasets": []string{"orca-bench"}}).([]any)
	require.Len(t, hydratedSums, 2)
	var run1Summary map[string]any
	for _, entry := range hydratedSums {
		m := entry.(map[string]any)
		if m["id"] == run1 {
			run1Summary = m
		}
	}
	require.NotNil(t, run1Summary)
	require.Equal(t, []any{"baseline"}, run1Summary["localTags"])
	require.Equal(t, "run1 note", run1Summary["localNote"])
	require.Equal(t, json.Number("1"), run1Summary["taggedCaseCount"])
	require.NotEmpty(t, run1Summary["availableLocalTags"].([]any))

	hydratedView := validateRPC("getEvalRunView", map[string]any{"runID": run2}).(map[string]any)
	require.Equal(t, json.Number("1"), hydratedView["run"].(map[string]any)["taggedCaseCount"])
	require.NotEmpty(t, hydratedView["storedFacets"].([]any))
	require.Equal(t, []any{map[string]any{"tag": "bad grader", "count": json.Number("1")}}, hydratedView["localTagFacets"])
	viewCase := hydratedView["cases"].([]any)[0].(map[string]any)
	require.Equal(t, sharedCaseID, viewCase["compareKey"])
	require.Equal(t, []any{"bad grader"}, viewCase["localTags"])
	require.Equal(t, "flaky verifier timeout", viewCase["localNote"])

	hydratedCase := validateRPC("getEvalCase", map[string]any{"runIDs": []string{run2}, "caseID": sharedCaseID}).(map[string]any)
	caseObj := hydratedCase["case"].(map[string]any)
	require.Equal(t, sharedCaseID, caseObj["compareKey"])
	require.Equal(t, []any{"bad grader"}, caseObj["localTags"])
	require.Equal(t, "flaky verifier timeout", caseObj["localNote"])

	hydratedSumBatch := readEvalArrowDataset(t, handler, "searchEvalRunSummaries", `{"datasets":["orca-bench"]}`)
	defer hydratedSumBatch.Release()
	require.NotEmpty(t, hydratedSumBatch.Schema().FieldIndices("localTags"))
	require.NotEmpty(t, hydratedSumBatch.Schema().FieldIndices("localNote"))
	require.NotEmpty(t, hydratedSumBatch.Schema().FieldIndices("taggedCaseCount"))
	require.NotEmpty(t, hydratedSumBatch.Schema().FieldIndices("availableLocalTags"))

	hydratedViewBatch := readEvalArrowDataset(t, handler, "getEvalRunView", `{"runID":"`+run2+`"}`)
	defer hydratedViewBatch.Release()
	require.NotEmpty(t, hydratedViewBatch.Schema().FieldIndices("storedFacets"))
	require.NotEmpty(t, hydratedViewBatch.Schema().FieldIndices("localTagFacets"))

	hydratedCaseBatch := readEvalArrowDataset(t, handler, "getEvalCase", `{"runIDs":["`+run2+`"],"caseID":"`+sharedCaseID+`"}`)
	defer hydratedCaseBatch.Release()
	hydratedCaseStruct := hydratedCaseBatch.Column(hydratedCaseBatch.Schema().FieldIndices("case")[0]).(*array.Struct).DataType().(*arrow.StructType)
	require.NotEmpty(t, hydratedCaseStruct.FieldIndices("compareKey"))
	require.NotEmpty(t, hydratedCaseStruct.FieldIndices("localTags"))
	require.NotEmpty(t, hydratedCaseStruct.FieldIndices("localNote"))

	// Annotation error codes -32020..-32023.
	_, err = handler.Handle(context.Background(), createRPCRequest("addEvalTag", map[string]any{
		"scopeKind": "invalid", "evaluation": "", "scopeKey": run1, "tag": "flaky",
	}))
	require.ErrorIs(t, err, rpc.ErrInvalidEvalAnnotationScope)
	_, err = handler.Handle(context.Background(), createRPCRequest("addEvalTag", map[string]any{
		"scopeKind": "case", "evaluation": "orca-bench", "scopeKey": sharedCaseID, "tag": "   ",
	}))
	require.ErrorIs(t, err, rpc.ErrInvalidEvalTag)
	_, err = handler.Handle(context.Background(), createRPCRequest("setEvalNote", map[string]any{
		"scopeKind": "case", "evaluation": "orca-bench", "scopeKey": sharedCaseID, "note": string(bytes.Repeat([]byte("a"), 2001)),
	}))
	require.ErrorIs(t, err, rpc.ErrEvalNoteTooLong)
	_, err = handler.Handle(context.Background(), createRPCRequest("addEvalTag", map[string]any{
		"scopeKind": "experiment", "evaluation": "", "scopeKey": "00000000-0000-0000-0000-000000000099", "tag": "flaky",
	}))
	require.ErrorIs(t, err, rpc.ErrEvalAnnotationTargetNotFound)

	// Clear note and remove tag via RPC.
	clearedNoteRes := validateRPC("setEvalNote", map[string]any{
		"scopeKind": "case", "evaluation": "orca-bench", "scopeKey": sharedCaseID, "note": "",
	}).(map[string]any)
	require.Equal(t, "", clearedNoteRes["note"])
	remTagRes := validateRPC("removeEvalTag", map[string]any{
		"scopeKind": "case", "evaluation": "orca-bench", "scopeKey": sharedCaseID, "tag": "BAD GRADER",
	}).(map[string]any)
	require.Empty(t, remTagRes["tags"].([]any))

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

func TestEvalsDatasetCaseOutcomesOver64RunsOpenRPCAndArrow(t *testing.T) {
	handler, st := newRPCTestHandler(t)
	redactor, err := redaction.Default()
	require.NoError(t, err)

	const totalRuns = 73
	for i := 0; i < totalRuns; i++ {
		passed := i%4 == 0
		status := "failed"
		if passed {
			status = "passed"
		}
		_, inErr := evals.IngestExperiment(t.Context(), st, evals.ExperimentBatch{
			Evaluation:        "o11y-bench",
			Name:              fmt.Sprintf("run-%02d", i),
			Source:            "harbor",
			SourceEvalID:      strPtrEval(fmt.Sprintf("eval-73-%02d", i)),
			Model:             strPtrEval("model-x"),
			ObservedTimestamp: uint64(1700000000000000000 + i*1000),
			Results: []evals.ResultInput{
				{
					Case: evals.CaseInput{
						SourceCaseID: strPtrEval("shared-hard-case"),
						Name:         strPtrEval("Shared Hard Case"),
						Input:        evals.StringValue("task prompt"),
					},
					Status: ptrStatus(status),
					Grades: []evals.GradeInput{{Name: strPtrEval("reward"), Passed: boolPtrEval(passed), Score: f64PtrEval(map[bool]float64{true: 1.0, false: 0.0}[passed])}},
				},
			},
		}, redactor)
		require.NoError(t, inErr)
	}

	document := apidoc.OpenRPCDocument()
	schemas := document["components"].(map[string]any)["schemas"].(map[string]any)
	var outcomesSpec apidoc.RPCMethodDescription
	for _, spec := range document["methods"].([]apidoc.RPCMethodDescription) {
		if spec.Name == "getEvalDatasetCaseOutcomes" {
			outcomesSpec = spec
			break
		}
	}
	require.Equal(t, "getEvalDatasetCaseOutcomes", outcomesSpec.Name)

	res, callErr := handler.Handle(context.Background(), createRPCRequest("getEvalDatasetCaseOutcomes", map[string]any{
		"datasets":         []string{"o11y-bench"},
		"canonicalCaseKey": "shared-hard-case",
	}))
	require.NoError(t, callErr)
	raw, mErr := json.Marshal(res)
	require.NoError(t, mErr)
	var decoded any
	require.NoError(t, rpc.DecodeParams(raw, &decoded))
	require.NoError(t, checkRPCWireSchema(outcomesSpec.Result.Schema, decoded, schemas))
	require.Len(t, decoded.(map[string]any)["outcomes"].([]any), totalRuns)

	batch := readEvalArrowDataset(t, handler, "getEvalDatasetCaseOutcomes", `{"datasets":["o11y-bench"],"canonicalCaseKey":"shared-hard-case"}`)
	defer batch.Release()
	outcomesCol := batch.Column(batch.Schema().FieldIndices("outcomes")[0]).(*array.List).ListValues().(*array.Struct)
	require.Equal(t, totalRuns, outcomesCol.Len())
}

func ptrStatus(s string) *string { return &s }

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
