package mcpserver

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSearchEvalsRunsOverviewErrorsTags(t *testing.T) {
	run1 := "11111111-1111-1111-1111-111111111111"
	ds := &stubDataSource{
		rpc: map[string]json.RawMessage{
			stubKey("searchEvalRunSummaries", map[string]any{
				"startTime": nil,
				"endTime":   nil,
				"query":     nil,
				"limit":     26,
			}): json.RawMessage(`[
				{"id":"` + run1 + `","evaluation":"orca-bench","name":"baseline","model":"deepseek","caseCount":10,"resultCount":10,"passedCount":7,"failedCount":3,"errorCount":0,"passRate":0.7,"passAt1":0.7,"passPowK":0.7,"passAtK":0.7,"repeatScope":"full","totalCost":0.12,"costCurrency":"USD","duration":1200}
			]`),
			stubKey("searchEvalRunSummaries", map[string]any{
				"startTime": nil,
				"endTime":   nil,
				"query": map[string]any{
					"type":  "text",
					"query": map[string]any{"fieldOperator": "CONTAINS", "value": "deepseek"},
				},
				"limit":    2,
				"datasets": []string{"orca-bench"},
				"sort":     map[string]any{"field": "passPowK", "direction": "asc"},
			}): json.RawMessage(`[
				{"id":"` + run1 + `","evaluation":"orca-bench","name":"r1","model":"deepseek"},
				{"id":"22222222-2222-2222-2222-222222222222","evaluation":"orca-bench","name":"r2","model":"deepseek"}
			]`),
			stubKey("getEvalDatasetOverview", map[string]any{
				"startTime": nil,
				"endTime":   nil,
				"query":     nil,
				"minRuns":   2,
				"caseLimit": 25,
				"datasets":  []string{"orca-bench"},
			}): json.RawMessage(`{
				"summary":{"runCount":3,"modelCount":2,"distinctCaseCount":5,"totalResultCount":15,"meanPassAt1":0.6},
				"cases":[{"canonicalCaseKey":"task-1","caseName":"Task One","runCount":3,"evaluatedRunCount":3,"failedAllRuns":2}]
			}`),
			stubKey("getEvalDatasetCaseOutcomes", map[string]any{
				"startTime":        nil,
				"endTime":          nil,
				"query":            nil,
				"canonicalCaseKey": "task-1",
				"limit":            25,
				"datasets":         []string{"orca-bench"},
			}): json.RawMessage(`{
				"canonicalCaseKey":"task-1",
				"sourceCaseID":"task-1",
				"caseName":"Task One",
				"inputPreview":"check health",
				"metadata":{"kind":"string","value":"smoke"},
				"outcomes":[{"runID":"` + run1 + `","runName":"baseline","model":"deepseek","passedTrials":1,"failedTrials":0}]
			}`),
			stubKey("getEvalStepErrorFacets", map[string]any{
				"limit":     25,
				"startTime": nil,
				"endTime":   nil,
				"query":     nil,
				"datasets":  []string{"orca-bench"},
			}): json.RawMessage(`{
				"totalFailingSteps":4,
				"totalAffectedCases":2,
				"toolFacets":[{"kind":"tool","name":"query_telemetry","stepCount":4,"caseCount":2}],
				"errorPatterns":[{"patternKey":"p1","displayPattern":"binder error","stepCount":4}]
			}`),
			stubKey("getEvalStepErrorFacets", map[string]any{
				"limit":  10,
				"runIDs": []string{run1},
			}): json.RawMessage(`{
				"totalFailingSteps":1,
				"totalAffectedCases":1,
				"toolFacets":[{"kind":"tool","name":"get_metric","stepCount":1}],
				"errorPatterns":[{"patternKey":"p2","displayPattern":"not found","stepCount":1}],
				"matches":[{"runID":"` + run1 + `","caseID":"c1","stepName":"get_metric","hitCount":1}]
			}`),
			stubKey("listEvalTags", map[string]any{
				"evaluation": "orca-bench",
			}): json.RawMessage(`{
				"tags":[{"tag":"flaky","scopeKind":"case","count":2,"lastUsedAt":"2026-10-01T00:00:00Z"}]
			}`),
		},
	}

	ctx := context.Background()

	t.Run("runs default all time", func(t *testing.T) {
		res := handleSearchEvals(ctx, ds, json.RawMessage(`{}`), defaultMaxQueryBytes)
		assert.False(t, res.IsError)
		text := textFromCallResult(t, res)
		assert.Contains(t, text, run1)
		assert.Contains(t, text, "orca-bench")
	})

	t.Run("runs with dataset query sort and truncation", func(t *testing.T) {
		res := handleSearchEvals(ctx, ds, json.RawMessage(`{"datasets":["orca-bench"],"query":"deepseek","sort":"passPowK:asc","limit":1}`), defaultMaxQueryBytes)
		assert.False(t, res.IsError)
		text := textFromCallResult(t, res)
		assert.Contains(t, text, "r1")
		assert.NotContains(t, text, "r2")
		assert.Contains(t, text, "higher limit")
	})

	t.Run("overview summary", func(t *testing.T) {
		res := handleSearchEvals(ctx, ds, json.RawMessage(`{"kind":"overview","datasets":["orca-bench"],"minRuns":2}`), defaultMaxQueryBytes)
		assert.False(t, res.IsError)
		text := textFromCallResult(t, res)
		assert.Contains(t, text, "DATASET SUMMARY")
		assert.Contains(t, text, "HARDEST CASES (1)")
		assert.Contains(t, text, "task-1")
	})

	t.Run("overview case outcomes", func(t *testing.T) {
		res := handleSearchEvals(ctx, ds, json.RawMessage(`{"kind":"overview","datasets":["orca-bench"],"caseKey":"task-1"}`), defaultMaxQueryBytes)
		assert.False(t, res.IsError)
		text := textFromCallResult(t, res)
		assert.Contains(t, text, "CASE")
		assert.Contains(t, text, "METADATA")
		assert.Contains(t, text, "OUTCOMES (1)")
		assert.Contains(t, text, "smoke")
	})

	t.Run("errors dataset mode", func(t *testing.T) {
		res := handleSearchEvals(ctx, ds, json.RawMessage(`{"kind":"errors","datasets":["orca-bench"]}`), defaultMaxQueryBytes)
		assert.False(t, res.IsError)
		text := textFromCallResult(t, res)
		assert.Contains(t, text, "STEP ERROR SUMMARY")
		assert.Contains(t, text, "FAILING TOOLS (1)")
		assert.Contains(t, text, "binder error")
		assert.NotContains(t, text, "MATCHES (")
	})

	t.Run("errors runIds mode", func(t *testing.T) {
		res := handleSearchEvals(ctx, ds, json.RawMessage(`{"kind":"errors","runIds":["`+run1+`"],"limit":10}`), defaultMaxQueryBytes)
		assert.False(t, res.IsError)
		text := textFromCallResult(t, res)
		assert.Contains(t, text, "MATCHES (1)")
		assert.Contains(t, text, "get_metric")
	})

	t.Run("tags single dataset", func(t *testing.T) {
		res := handleSearchEvals(ctx, ds, json.RawMessage(`{"kind":"tags","datasets":["orca-bench"]}`), defaultMaxQueryBytes)
		assert.False(t, res.IsError)
		text := textFromCallResult(t, res)
		assert.Contains(t, text, "LOCAL TAGS (1)")
		assert.Contains(t, text, "flaky")
	})

	t.Run("validation errors", func(t *testing.T) {
		for _, raw := range []string{
			`{"kind":"bogus"}`,
			`{"kind":"runs","runIds":["` + run1 + `"]}`,
			`{"kind":"errors","runIds":["` + run1 + `"],"datasets":["orca-bench"]}`,
			`{"kind":"errors","limit":101}`,
			`{"kind":"overview","caseKey":"task-1","minRuns":2}`,
			`{"kind":"overview","caseKey":"task-1","sort":"passPowK:asc"}`,
			`{"kind":"tags","query":"foo"}`,
			`{"kind":"tags","datasets":["a","b"]}`,
			`{"kind":"runs","sort":"passPowK:sideways"}`,
		} {
			res := handleSearchEvals(ctx, ds, json.RawMessage(raw), defaultMaxQueryBytes)
			assert.True(t, res.IsError, "expected error for %s", raw)
		}
	})
}

func TestGetEvalRunCompareCaseStep(t *testing.T) {
	run1 := "11111111-1111-1111-1111-111111111111"
	run2 := "22222222-2222-2222-2222-222222222222"
	step1 := "33333333-3333-3333-3333-333333333333"
	stepMissing := "44444444-4444-4444-4444-444444444444"
	stepAmbig := "55555555-5555-5555-5555-555555555555"

	ds := &stubDataSource{
		rpc: map[string]json.RawMessage{
			stubKey("getEvalRunView", map[string]any{"runID": run1}): json.RawMessage(`{
				"run":{"id":"` + run1 + `","evaluation":"orca-bench","name":"v5","model":"deepseek","caseCount":1,"passedCount":1,"failedCount":0,"errorCount":0,"passRate":1.0,"summaryGrades":[{"name":"pass","grader":"rule","passed":true,"score":1}]},
				"comparableRunIDs":["` + run2 + `"],
				"cases":[{"id":"c1","sourceCaseID":"task-1","compareKey":"task-1","ordinal":0,"name":"Task One","hasError":false}],
				"results":[{"id":"r1","caseID":"c1","repeatIndex":0,"status":"passed","hasError":false,"stepCount":2}],
				"grades":[{"resultID":"r1","caseID":"c1","name":"pass","passed":true,"score":1}],
				"steps":[{"id":"` + step1 + `","resultID":"r1","ordinal":0,"kind":"tool","name":"discover_telemetry","status":"ok"}]
			}`),
			stubKey("getEvalRunView", map[string]any{"runID": run2}): json.RawMessage(`{
				"run":{"id":"` + run2 + `","evaluation":"orca-bench","name":"v6","model":"deepseek","caseCount":1,"passedCount":0,"failedCount":1,"errorCount":0,"passRate":0.0},
				"cases":[{"id":"c2","sourceCaseID":"task-1","compareKey":"task-1","ordinal":0,"name":"Task One","hasError":false}],
				"results":[{"id":"r2","caseID":"c2","repeatIndex":0,"status":"failed","hasError":false,"stepCount":1}],
				"grades":[]
			}`),
			stubKey("getEvalCase", map[string]any{"runIDs": []string{run1, run2}, "caseID": "task-1"}): json.RawMessage(`{
				"case":{"id":"c1","sourceCaseID":"task-1","compareKey":"task-1","name":"Task One","input":{"kind":"string","value":"find bug"},"target":{"kind":"string","value":"root cause"}},
				"runs":[{"runID":"` + run1 + `","name":"v5","model":"deepseek","caseFound":true}],
				"results":[{"runID":"` + run1 + `","id":"r1","status":"passed","output":{"kind":"string","value":"found it"}}],
				"grades":[{"runID":"` + run1 + `","resultID":"r1","name":"pass","passed":true,"score":1}],
				"steps":[{"runID":"` + run1 + `","resultID":"r1","id":"` + step1 + `","name":"discover_telemetry"}]
			}`),
			stubKey("getEvalStep", map[string]any{"stepID": step1, "runID": run1}): json.RawMessage(`{
				"status":"found",
				"stepID":"` + step1 + `",
				"runID":"` + run1 + `",
				"step":{"id":"` + step1 + `","runID":"` + run1 + `","kind":"tool","name":"discover_telemetry","status":"ok","input":{"kind":"string","value":"{}"},"output":{"kind":"string","value":"ok"},"extras":{"kind":"empty"}}
			}`),
			stubKey("getEvalStep", map[string]any{"stepID": stepMissing, "limit": 25}): json.RawMessage(`{
				"status":"notFound",
				"stepID":"` + stepMissing + `"
			}`),
			stubKey("getEvalStep", map[string]any{"stepID": stepAmbig, "limit": 25}): json.RawMessage(`{
				"status":"ambiguous",
				"stepID":"` + stepAmbig + `",
				"matchCount":2,
				"truncated":false,
				"summaries":[
					{"runID":"` + run1 + `","stepID":"` + stepAmbig + `","name":"s1"},
					{"runID":"` + run2 + `","stepID":"` + stepAmbig + `","name":"s2"}
				]
			}`),
		},
	}

	ctx := context.Background()

	t.Run("single run", func(t *testing.T) {
		res := handleGetEval(ctx, ds, json.RawMessage(`{"runIds":["`+run1+`"]}`), defaultMaxQueryBytes)
		assert.False(t, res.IsError)
		text := textFromCallResult(t, res)
		assert.Contains(t, text, "RUN")
		assert.Contains(t, text, "SUMMARY GRADES (1)")
		assert.Contains(t, text, "COMPARABLE RUNS (1)")
		assert.Contains(t, text, "STEPS (1)")
	})

	t.Run("compare two runs", func(t *testing.T) {
		res := handleGetEval(ctx, ds, json.RawMessage(`{"runIds":["`+run1+`","`+run2+`"]}`), defaultMaxQueryBytes)
		assert.False(t, res.IsError)
		text := textFromCallResult(t, res)
		assert.Contains(t, text, "COMPARED RUNS (2)")
		assert.Contains(t, text, "CASES COMPARISON (1)")
		assert.Contains(t, text, "passed")
		assert.Contains(t, text, "failed")
	})

	t.Run("case across runs", func(t *testing.T) {
		res := handleGetEval(ctx, ds, json.RawMessage(`{"runIds":["`+run1+`","`+run2+`"],"caseId":"task-1"}`), defaultMaxQueryBytes)
		assert.False(t, res.IsError)
		text := textFromCallResult(t, res)
		assert.Contains(t, text, "CASE")
		assert.Contains(t, text, "find bug")
		assert.Contains(t, text, "found it")
		assert.Contains(t, text, "RESULTS (1)")
	})

	t.Run("step found", func(t *testing.T) {
		res := handleGetEval(ctx, ds, json.RawMessage(`{"stepId":"`+step1+`","runIds":["`+run1+`"]}`), defaultMaxQueryBytes)
		assert.False(t, res.IsError)
		text := textFromCallResult(t, res)
		assert.Contains(t, text, "STEP")
		assert.Contains(t, text, "TIMING AND TOKENS")
		assert.Contains(t, text, "discover_telemetry")
	})

	t.Run("step notFound", func(t *testing.T) {
		res := handleGetEval(ctx, ds, json.RawMessage(`{"stepId":"`+stepMissing+`"}`), defaultMaxQueryBytes)
		assert.False(t, res.IsError)
		assert.Contains(t, textFromCallResult(t, res), "was not found")
	})

	t.Run("step ambiguous", func(t *testing.T) {
		res := handleGetEval(ctx, ds, json.RawMessage(`{"stepId":"`+stepAmbig+`"}`), defaultMaxQueryBytes)
		assert.False(t, res.IsError)
		text := textFromCallResult(t, res)
		assert.Contains(t, text, "STEP SUMMARIES (2 matches)")
		assert.Contains(t, text, "s1")
		assert.Contains(t, text, "s2")
	})

	t.Run("validation errors", func(t *testing.T) {
		for _, raw := range []string{
			`{}`,
			`{"caseId":"task-1"}`,
			`{"runIds":["` + run1 + `"],"caseId":"task-1","stepId":"` + step1 + `"}`,
			`{"runIds":["` + run1 + `","` + run2 + `"],"stepId":"` + step1 + `"}`,
			`{"limit":101,"stepId":"` + step1 + `"}`,
		} {
			res := handleGetEval(ctx, ds, json.RawMessage(raw), defaultMaxQueryBytes)
			assert.True(t, res.IsError, "expected error for %s", raw)
		}
	})
}

func TestParseSearchEvalsAndGetEvalMatrices(t *testing.T) {
	const (
		run1  = "11111111-1111-1111-1111-111111111111"
		step1 = "33333333-3333-3333-3333-333333333333"
	)

	t.Run("tags preserves limit and handleSearchEvalTags slices", func(t *testing.T) {
		req, err := parseSearchEvalsRequest(json.RawMessage(`{"kind":"tags","limit":1}`))
		require.NoError(t, err)
		tr, ok := req.(evalTagsRequest)
		require.True(t, ok)
		assert.Equal(t, 1, tr.Limit)

		ds := &stubDataSource{
			rpc: map[string]json.RawMessage{
				stubKey("listEvalTags", map[string]any{}): json.RawMessage(`{"tags":[{"tag":"alpha","scopeKind":"case","count":2,"lastUsedAt":"1"},{"tag":"beta","scopeKind":"case","count":1,"lastUsedAt":"2"}]}`),
			},
		}
		res := handleSearchEvals(context.Background(), ds, json.RawMessage(`{"kind":"tags","limit":1}`), defaultMaxQueryBytes)
		require.False(t, res.IsError)
		text := textFromCallResult(t, res)
		assert.Contains(t, text, "LOCAL TAGS (showing 1 of 2)")
		assert.Contains(t, text, "up to 200")
		assert.NotContains(t, text, "WHERE")
		assert.Contains(t, text, "alpha")
		assert.NotContains(t, text, "beta")
	})

	t.Run("get_eval invalid runIds uses get_eval hint", func(t *testing.T) {
		_, err := parseGetEvalRequest(json.RawMessage(`{"runIds":["not-a-uuid"]}`))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "stepId")
		assert.NotContains(t, err.Error(), `"kind": "runs"`)
	})

	t.Run("search_evals resolveWindow error keeps Hint", func(t *testing.T) {
		ds := &stubDataSource{rpc: map[string]json.RawMessage{}}
		res := handleSearchEvals(context.Background(), ds, json.RawMessage(`{"kind":"runs","startTime":"bogus"}`), defaultMaxQueryBytes)
		require.True(t, res.IsError)
		assert.Contains(t, textFromCallResult(t, res), "Hint:")
	})

	t.Run("get_eval rejects limit except ambiguous stepId lookup", func(t *testing.T) {
		for _, raw := range []string{
			`{"runIds":["` + run1 + `"],"limit":5}`,
			`{"runIds":["` + run1 + `"],"caseId":"c1","limit":5}`,
			`{"runIds":["` + run1 + `"],"stepId":"` + step1 + `","limit":5}`,
		} {
			_, err := parseGetEvalRequest(json.RawMessage(raw))
			require.Error(t, err, "expected error for %s", raw)
			assert.Contains(t, err.Error(), "limit is only valid when looking up a stepId without runIds")
		}
		req, err := parseGetEvalRequest(json.RawMessage(`{"stepId":"` + step1 + `","limit":5}`))
		require.NoError(t, err)
		sr, ok := req.(evalGetStepRequest)
		require.True(t, ok)
		assert.Equal(t, 5, sr.Limit)
	})
}
