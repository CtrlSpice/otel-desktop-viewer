package evals_test

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/evals"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/ingest"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/timerange"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

type stepErrorFacetsJSONDoc struct {
	TotalFailingSteps  int64 `json:"totalFailingSteps"`
	TotalAffectedCases int64 `json:"totalAffectedCases"`
	ToolFacets         []struct {
		Kind            string  `json:"kind"`
		Name            string  `json:"name"`
		RawName         *string `json:"rawName"`
		StepCount       int64   `json:"stepCount"`
		ResultCount     int64   `json:"resultCount"`
		CaseCount       int64   `json:"caseCount"`
		RunCount        int64   `json:"runCount"`
		TracedStepCount int64   `json:"tracedStepCount"`
		SampleTraceID   *string `json:"sampleTraceId"`
		SampleSpanID    *string `json:"sampleSpanId"`
	} `json:"toolFacets"`
	ErrorPatterns []struct {
		PatternKey        string  `json:"patternKey"`
		DisplayPattern    string  `json:"displayPattern"`
		NormalizedPattern string  `json:"normalizedPattern"`
		SampleMessage     *string `json:"sampleMessage"`
		StepCount         int64   `json:"stepCount"`
		ResultCount       int64   `json:"resultCount"`
		CaseCount         int64   `json:"caseCount"`
		RunCount          int64   `json:"runCount"`
		TracedStepCount   int64   `json:"tracedStepCount"`
		SampleTraceID     *string `json:"sampleTraceId"`
		SampleSpanID      *string `json:"sampleSpanId"`
	} `json:"errorPatterns"`
	Matches []struct {
		RunID          string  `json:"runID"`
		CaseID         string  `json:"caseID"`
		CompareKey     string  `json:"compareKey"`
		ResultID       string  `json:"resultID"`
		StepKind       string  `json:"stepKind"`
		StepName       string  `json:"stepName"`
		PatternKey     string  `json:"patternKey"`
		HitCount       int64   `json:"hitCount"`
		FirstStepID    string  `json:"firstStepID"`
		FirstStepOrder int64   `json:"firstStepOrder"`
		FirstTraceID   *string `json:"firstTraceId"`
		FirstSpanID    *string `json:"firstSpanId"`
	} `json:"matches"`
}

func expectedPatternKey(norm string) string {
	prefix := norm
	runes := []rune(prefix)
	if len(runes) > 160 {
		prefix = string(runes[:160])
	}
	sum := sha256.Sum256([]byte(prefix))
	return hex.EncodeToString(sum[:])[:16]
}

func TestStepErrorFacetsSingleCompareAndDatasetScope(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	defer st.Close()
	red := redactiontest.Default(t)

	traceA := "0123456789abcdef0123456789abcdef"
	spanAVal := uint64(0x1122334455667788)
	spanA := "1122334455667788"
	traceB := "fedcba9876543210fedcba9876543210"
	spanBVal := uint64(0x8877665544332211)

	// Run 1: two cases, repeats, tool + model failures, traced and untraced steps, plus passing steps.
	run1Out, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "o11y-bench",
		Name:              "run-1",
		Source:            "harbor",
		SourceEvalID:      ptr("run-1"),
		Model:             ptr("claude-opus-4-7"),
		ObservedTimestamp: 1_700_000_200_000_000_000,
		StartTime:         ptr(uint64(1_700_000_200_000_000_000)),
		Results: []evals.ResultInput{
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("checkout-500"),
					Ordinal:      ptr(uint64(0)),
					Name:         ptr("Checkout 500"),
				},
				RepeatIndex: ptr(uint64(0)),
				Status:      ptr("failed"),
				Steps: []evals.StepInput{
					{
						SourceStepID: ptr("m0"),
						Ordinal:      ptr(uint64(0)),
						Kind:         ptr("model"),
						Name:         ptr("claude-opus-4-7"),
						Status:       ptr("error"),
						ErrorMessage: ptr("rate limit 429 from upstream"),
					},
					{
						SourceStepID: ptr("t0"),
						Ordinal:      ptr(uint64(1)),
						Kind:         ptr("tool"),
						Name:         ptr("grafana_query_prometheus"),
						Status:       ptr("error"),
						ErrorMessage: ptr("PromQL timeout after 1500ms at 2026-12-10T10:00:00Z"),
						TraceID:      ptr(traceA),
						SpanID:       ptr(spanAVal),
					},
					{
						SourceStepID: ptr("t1"),
						Ordinal:      ptr(uint64(2)),
						Kind:         ptr("tool"),
						Name:         ptr("grafana_query_prometheus"),
						Status:       ptr("error"),
						ErrorMessage: ptr("PromQL timeout after 2400ms at 2026-12-10T10:00:02Z"),
					},
					{
						SourceStepID: ptr("t-ok"),
						Ordinal:      ptr(uint64(3)),
						Kind:         ptr("tool"),
						Name:         ptr("read_logs"),
						Status:       ptr("ok"),
					},
				},
			},
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("checkout-500"),
					Ordinal:      ptr(uint64(0)),
				},
				RepeatIndex: ptr(uint64(1)),
				Status:      ptr("passed"),
				Steps: []evals.StepInput{
					{
						SourceStepID: ptr("t-ok-r1"),
						Ordinal:      ptr(uint64(0)),
						Kind:         ptr("tool"),
						Name:         ptr("grafana_query_prometheus"),
						Status:       ptr("ok"),
					},
				},
			},
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("auth-retry"),
					Ordinal:      ptr(uint64(1)),
					Name:         ptr("Auth Retry"),
				},
				Status: ptr("failed"),
				Steps: []evals.StepInput{
					{
						SourceStepID: ptr("t-auth"),
						Ordinal:      ptr(uint64(0)),
						Kind:         ptr("tool"),
						Name:         ptr("fetch_token"),
						Status:       ptr("FAILED"),
					},
				},
			},
		},
	}, red)
	require.NoError(t, err)
	run1ID := ingest.FormatUUID(run1Out.ExperimentID)

	// Run 2 shares checkout-500 (same compareKey, different run) and fails same tool pattern once.
	run2Out, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "o11y-bench",
		Name:              "run-2",
		Source:            "harbor",
		SourceEvalID:      ptr("run-2"),
		Model:             ptr("gpt-5"),
		ObservedTimestamp: 1_700_000_300_000_000_000,
		StartTime:         ptr(uint64(1_700_000_300_000_000_000)),
		Results: []evals.ResultInput{
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("checkout-500"),
					Ordinal:      ptr(uint64(0)),
					Name:         ptr("Checkout 500"),
				},
				Status: ptr("failed"),
				Steps: []evals.StepInput{
					{
						SourceStepID: ptr("r2-t0"),
						Ordinal:      ptr(uint64(0)),
						Kind:         ptr("tool"),
						Name:         ptr("grafana_query_prometheus"),
						Status:       ptr("error"),
						ErrorMessage: ptr("PromQL timeout after 3100ms at 2026-12-10T11:00:00Z"),
						TraceID:      ptr(traceB),
						SpanID:       ptr(spanBVal),
					},
				},
			},
		},
	}, red)
	require.NoError(t, err)
	run2ID := ingest.FormatUUID(run2Out.ExperimentID)

	// Run 3 in another dataset & later timestamp, must be excluded when filtering dataset=o11y-bench.
	run3Out, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "other-bench",
		Name:              "run-3",
		Source:            "harbor",
		SourceEvalID:      ptr("run-3"),
		ObservedTimestamp: 1_700_000_900_000_000_000,
		StartTime:         ptr(uint64(1_700_000_900_000_000_000)),
		Results: []evals.ResultInput{
			{
				Case:   evals.CaseInput{SourceCaseID: ptr("other-case"), Ordinal: ptr(uint64(0))},
				Status: ptr("error"),
				Steps: []evals.StepInput{
					{
						Kind:         ptr("tool"),
						Name:         ptr("other_tool"),
						Status:       ptr("error"),
						ErrorMessage: ptr("other dataset failure"),
					},
				},
			},
		},
	}, red)
	require.NoError(t, err)
	_ = run3Out

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		// 1. Single-run mode: JSON & Arrow parity, compareKey uses case_id directly.
		singleRaw, err := evals.GetStepErrorFacetsJSON(ctx, db, evals.StepErrorFacetsOptions{
			RunIDs: []string{run1ID},
		})
		require.NoError(t, err)
		var singleDoc stepErrorFacetsJSONDoc
		require.NoError(t, json.Unmarshal(singleRaw, &singleDoc))

		assert.Equal(t, int64(4), singleDoc.TotalFailingSteps)
		assert.Equal(t, int64(2), singleDoc.TotalAffectedCases)
		require.Len(t, singleDoc.ToolFacets, 3)
		// Tools ordered before model, then caseCount desc, stepCount desc, name asc.
		assert.Equal(t, "tool", singleDoc.ToolFacets[0].Kind)
		assert.Equal(t, "grafana_query_prometheus", singleDoc.ToolFacets[0].Name)
		assert.Equal(t, int64(2), singleDoc.ToolFacets[0].StepCount)
		assert.Equal(t, int64(1), singleDoc.ToolFacets[0].ResultCount)
		assert.Equal(t, int64(1), singleDoc.ToolFacets[0].CaseCount)
		assert.Equal(t, int64(1), singleDoc.ToolFacets[0].RunCount)
		assert.Equal(t, int64(1), singleDoc.ToolFacets[0].TracedStepCount)
		require.NotNil(t, singleDoc.ToolFacets[0].SampleTraceID)
		assert.Equal(t, traceA, *singleDoc.ToolFacets[0].SampleTraceID)
		require.NotNil(t, singleDoc.ToolFacets[0].SampleSpanID)
		assert.Equal(t, spanA, *singleDoc.ToolFacets[0].SampleSpanID)

		assert.Equal(t, "tool", singleDoc.ToolFacets[1].Kind)
		assert.Equal(t, "fetch_token", singleDoc.ToolFacets[1].Name)
		assert.Nil(t, singleDoc.ToolFacets[1].SampleTraceID)
		assert.Nil(t, singleDoc.ToolFacets[1].SampleSpanID)
		assert.Equal(t, "model", singleDoc.ToolFacets[2].Kind)
		assert.Equal(t, "claude-opus-4-7", singleDoc.ToolFacets[2].Name)

		require.Len(t, singleDoc.ErrorPatterns, 3)
		promKey := expectedPatternKey("PromQL timeout after <dur> at <ts>")
		rateKey := expectedPatternKey("rate limit 429 from upstream")
		var gotKeys []string
		for _, ep := range singleDoc.ErrorPatterns {
			gotKeys = append(gotKeys, ep.PatternKey)
			if ep.PatternKey == promKey {
				assert.Equal(t, "PromQL timeout after <dur> at <ts>", ep.DisplayPattern)
				assert.Equal(t, int64(2), ep.StepCount)
				require.NotNil(t, ep.SampleMessage)
				assert.Equal(t, "PromQL timeout after 1500ms at 2026-12-10T10:00:00Z", *ep.SampleMessage)
			}
			if ep.PatternKey == "__status:failed" {
				assert.Equal(t, "Status: failed", ep.DisplayPattern)
				assert.Nil(t, ep.SampleMessage)
			}
		}
		assert.Contains(t, gotKeys, promKey)
		assert.Contains(t, gotKeys, rateKey)
		assert.Contains(t, gotKeys, "__status:failed")

		require.Len(t, singleDoc.Matches, 3)
		matchByTool := make(map[string]int)
		for i, m := range singleDoc.Matches {
			// Single-run compareKey is caseID directly (not source_case_id).
			assert.Equal(t, m.CaseID, m.CompareKey)
			matchByTool[m.StepName] = i
		}
		promMatch := singleDoc.Matches[matchByTool["grafana_query_prometheus"]]
		assert.Equal(t, int64(2), promMatch.HitCount)
		assert.Equal(t, int64(1), promMatch.FirstStepOrder)
		require.NotNil(t, promMatch.FirstTraceID)
		assert.Equal(t, traceA, *promMatch.FirstTraceID)

		// Arrow schema & parity check in single-run mode.
		singleArrow, err := evals.GetStepErrorFacetsArrow(ctx, db, evals.StepErrorFacetsOptions{
			RunIDs: []string{run1ID},
		})
		require.NoError(t, err)
		defer singleArrow.Close()
		require.Equal(t, int64(1), singleArrow.NumRows())
		rec := readArrowSingleBatch(t, singleArrow)
		assert.Equal(t, int64(4), rec.Column(rec.Schema().FieldIndices("totalFailingSteps")[0]).(*array.Int64).Value(0))
		assert.Equal(t, int64(2), rec.Column(rec.Schema().FieldIndices("totalAffectedCases")[0]).(*array.Int64).Value(0))
		toolList := rec.Column(rec.Schema().FieldIndices("toolFacets")[0]).(*array.List)
		assert.Equal(t, 3, toolList.ListValues().Len())
		matchList := rec.Column(rec.Schema().FieldIndices("matches")[0]).(*array.List)
		assert.Equal(t, 3, matchList.ListValues().Len())

		// Verify getEvalCase errorPatternKey projection on checkout-500 steps.
		caseRaw, err := evals.GetCaseJSON(ctx, db, []string{run1ID}, "checkout-500")
		require.NoError(t, err)
		var caseDoc struct {
			Steps []struct {
				SourceStepID    *string `json:"sourceStepID"`
				HasError        bool    `json:"hasError"`
				ErrorPatternKey *string `json:"errorPatternKey"`
			} `json:"steps"`
		}
		require.NoError(t, json.Unmarshal(caseRaw, &caseDoc))
		require.Len(t, caseDoc.Steps, 5)
		for _, s := range caseDoc.Steps {
			require.NotNil(t, s.SourceStepID)
			switch *s.SourceStepID {
			case "m0":
				assert.True(t, s.HasError)
				require.NotNil(t, s.ErrorPatternKey)
				assert.Equal(t, rateKey, *s.ErrorPatternKey)
			case "t0", "t1":
				assert.True(t, s.HasError)
				require.NotNil(t, s.ErrorPatternKey)
				assert.Equal(t, promKey, *s.ErrorPatternKey)
			case "t-ok", "t-ok-r1":
				assert.False(t, s.HasError)
				assert.Nil(t, s.ErrorPatternKey)
			}
		}

		// 2. Compare mode across run1 & run2: checkout-500 deduplicated across runs (caseCount=1, runCount=2, stepCount=3).
		compareRaw, err := evals.GetStepErrorFacetsJSON(ctx, db, evals.StepErrorFacetsOptions{
			RunIDs: []string{run1ID, run2ID},
		})
		require.NoError(t, err)
		var compareDoc stepErrorFacetsJSONDoc
		require.NoError(t, json.Unmarshal(compareRaw, &compareDoc))
		assert.Equal(t, int64(5), compareDoc.TotalFailingSteps)
		assert.Equal(t, int64(2), compareDoc.TotalAffectedCases)
		require.Equal(t, "grafana_query_prometheus", compareDoc.ToolFacets[0].Name)
		assert.Equal(t, int64(3), compareDoc.ToolFacets[0].StepCount)
		assert.Equal(t, int64(2), compareDoc.ToolFacets[0].ResultCount)
		assert.Equal(t, int64(1), compareDoc.ToolFacets[0].CaseCount)
		assert.Equal(t, int64(2), compareDoc.ToolFacets[0].RunCount)
		assert.Equal(t, int64(2), compareDoc.ToolFacets[0].TracedStepCount)
		// Shortest/earliest run1 step wins sampleTraceId.
		require.NotNil(t, compareDoc.ToolFacets[0].SampleTraceID)
		assert.Equal(t, traceA, *compareDoc.ToolFacets[0].SampleTraceID)
		require.Len(t, compareDoc.Matches, 4)
		var compareRun2CheckoutFound bool
		for _, m := range compareDoc.Matches {
			if m.RunID == run2ID && m.StepName == "grafana_query_prometheus" {
				assert.Equal(t, "checkout-500", m.CompareKey)
				compareRun2CheckoutFound = true
			}
		}
		assert.True(t, compareRun2CheckoutFound)

		// 3. Dataset/time/query mode: matches empty while typed Arrow schema preserved.
		start := uint64(1_700_000_150_000_000_000)
		end := uint64(1_700_000_400_000_000_000)
		dsArrow, err := evals.GetStepErrorFacetsArrow(ctx, db, evals.StepErrorFacetsOptions{
			Datasets:  []string{"o11y-bench"},
			TimeRange: timerange.TimeRange{Start: &start, End: &end},
			Criteria: map[string]any{
				"type": "condition",
				"query": map[string]any{
					"field":         map[string]any{"name": "model", "searchScope": "field"},
					"fieldOperator": "=",
					"value":         "gpt-5",
				},
			},
		})
		require.NoError(t, err)
		defer dsArrow.Close()
		dsRec := readArrowSingleBatch(t, dsArrow)
		assert.Equal(t, int64(1), dsRec.Column(dsRec.Schema().FieldIndices("totalFailingSteps")[0]).(*array.Int64).Value(0))
		dsMatches := dsRec.Column(dsRec.Schema().FieldIndices("matches")[0]).(*array.List)
		assert.Equal(t, 0, dsMatches.ListValues().Len())
		_, okStruct := dsMatches.ListValues().(*array.Struct)
		assert.True(t, okStruct, "matches list must preserve typed struct schema in dataset mode")

		// 4. Composed runIDs + dataset filter resulting in empty intersection yields 0s without error.
		emptyComposeRaw, err := evals.GetStepErrorFacetsJSON(ctx, db, evals.StepErrorFacetsOptions{
			RunIDs:   []string{run1ID},
			Datasets: []string{"other-bench"},
		})
		require.NoError(t, err)
		var emptyComposeDoc stepErrorFacetsJSONDoc
		require.NoError(t, json.Unmarshal(emptyComposeRaw, &emptyComposeDoc))
		assert.Zero(t, emptyComposeDoc.TotalFailingSteps)
		assert.Zero(t, emptyComposeDoc.TotalAffectedCases)
		assert.Empty(t, emptyComposeDoc.ToolFacets)
		assert.Empty(t, emptyComposeDoc.ErrorPatterns)
		assert.Empty(t, emptyComposeDoc.Matches)

		// 5. Limit truncation + validation errors.
		limOne := int64(1)
		limitedRaw, err := evals.GetStepErrorFacetsJSON(ctx, db, evals.StepErrorFacetsOptions{
			RunIDs: []string{run1ID},
			Limit:  &limOne,
		})
		require.NoError(t, err)
		var limitedDoc stepErrorFacetsJSONDoc
		require.NoError(t, json.Unmarshal(limitedRaw, &limitedDoc))
		assert.Equal(t, int64(4), limitedDoc.TotalFailingSteps)
		assert.Len(t, limitedDoc.ToolFacets, 1)
		assert.Len(t, limitedDoc.ErrorPatterns, 1)

		badLimLow := int64(0)
		_, err = evals.GetStepErrorFacetsJSON(ctx, db, evals.StepErrorFacetsOptions{RunIDs: []string{run1ID}, Limit: &badLimLow})
		require.ErrorIs(t, err, evals.ErrInvalidEvalLimit)
		badLimHigh := int64(101)
		_, err = evals.GetStepErrorFacetsJSON(ctx, db, evals.StepErrorFacetsOptions{RunIDs: []string{run1ID}, Limit: &badLimHigh})
		require.ErrorIs(t, err, evals.ErrInvalidEvalLimit)

		_, err = evals.GetStepErrorFacetsJSON(ctx, db, evals.StepErrorFacetsOptions{RunIDs: []string{"not-a-uuid"}})
		require.ErrorIs(t, err, evals.ErrInvalidRunID)

		_, err = evals.GetStepErrorFacetsJSON(ctx, db, evals.StepErrorFacetsOptions{RunIDs: []string{uuid.NewString()}})
		require.ErrorIs(t, err, evals.ErrRunNotFound)

		tooMany := make([]string, 65)
		for i := range tooMany {
			tooMany[i] = run1ID
		}
		_, err = evals.GetStepErrorFacetsJSON(ctx, db, evals.StepErrorFacetsOptions{RunIDs: tooMany})
		require.ErrorIs(t, err, evals.ErrInvalidRunID)

		_, err = evals.GetStepErrorFacetsJSON(ctx, db, evals.StepErrorFacetsOptions{
			Criteria: map[string]any{"type": "condition", "query": map[string]any{"field": map[string]any{"name": "noSuchField", "searchScope": "field"}, "fieldOperator": "=", "value": "x"}},
		})
		require.ErrorIs(t, err, evals.ErrInvalidEvalQuery)

		return nil
	}))
}

func TestStepErrorNormalizationRules(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	defer st.Close()
	red := redactiontest.Default(t)

	longPrefix := strings.Repeat("x", 85)
	longA := longPrefix + " alpha-tail"
	longB := longPrefix + " beta-tail"
	veryLongPrefix := strings.Repeat("y", 160)
	veryLongA := veryLongPrefix + " suffix-1"
	veryLongB := veryLongPrefix + " suffix-2"

	runOut, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "norm-bench",
		Name:              "norm-run",
		Source:            "harbor",
		ObservedTimestamp: 1_700_001_000_000_000_000,
		Results: []evals.ResultInput{
			{
				Case:   evals.CaseInput{SourceCaseID: ptr("norm-case"), Ordinal: ptr(uint64(0))},
				Status: ptr("failed"),
				Steps: []evals.StepInput{
					// Pair 1: timestamp + UUID + hex + IP:port + :port + duration + 4+ digit int + multiline leading blank.
					{
						Kind:   ptr("tool"),
						Name:   ptr("call_api"),
						Status: ptr("error"),
						ErrorMessage: ptr("\n\n  Request at 2026-12-10T15:04:05.123456Z trace 0xdeadbeefcafebabe1234 " +
							"req 123e4567-e89b-12d3-a456-426614174000 to 10.0.1.5:8080 db.host:5432 took 250ms id 12345 HTTP 503\n  at handler.go:42"),
					},
					{
						Kind:   ptr("tool"),
						Name:   ptr("call_api"),
						Status: ptr("error"),
						ErrorMessage: ptr("Request at 2026-12-11 01:02:03-07:00 trace 4bf92f3577b34da6a3ce929d0e0e4736 " +
							"req ffffffff-ffff-ffff-ffff-ffffffffffff to 192.168.1.9:9000 db.host:5433 took 1.5s id 99999 HTTP 503\n  at other.go:99"),
					},
					// 3-digit codes preserved separately from 503 above.
					{
						Kind:         ptr("tool"),
						Name:         ptr("call_api"),
						Status:       ptr("error"),
						ErrorMessage: ptr("HTTP 429 retry"),
					},
					// >88 char messages differing before 160 chars truncate cleanly yet keep distinct patternKey.
					{Kind: ptr("tool"), Name: ptr("trunc"), Status: ptr("error"), ErrorMessage: ptr(longA)},
					{Kind: ptr("tool"), Name: ptr("trunc"), Status: ptr("error"), ErrorMessage: ptr(longB)},
					// Messages sharing first 160 chars bucket together.
					{Kind: ptr("tool"), Name: ptr("hash160"), Status: ptr("error"), ErrorMessage: ptr(veryLongA)},
					{Kind: ptr("tool"), Name: ptr("hash160"), Status: ptr("error"), ErrorMessage: ptr(veryLongB)},
					// Status-only failures (nil or whitespace-only error_message) + fallback kind/name.
					{Kind: nil, Name: nil, Status: ptr("FAILED"), ErrorMessage: nil},
					{Kind: ptr("observation"), Name: ptr("obs"), Status: ptr("failed"), ErrorMessage: ptr("   \n\t  ")},
				},
			},
		},
	}, red)
	require.NoError(t, err)
	runID := ingest.FormatUUID(runOut.ExperimentID)

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		raw, err := evals.GetStepErrorFacetsJSON(ctx, db, evals.StepErrorFacetsOptions{
			RunIDs: []string{runID},
		})
		require.NoError(t, err)
		var doc stepErrorFacetsJSONDoc
		require.NoError(t, json.Unmarshal(raw, &doc))

		assert.Equal(t, int64(9), doc.TotalFailingSteps)
		expectedNorm := "Request at <ts> trace <hex> req <uuid> to <addr> db.host:<port> took <dur> id <n> HTTP 503"
		expectedDisplay := expectedNorm[:87] + "…"
		expectedKey := expectedPatternKey(expectedNorm)

		byKey := make(map[string]struct {
			display    string
			normalized string
			count      int64
		})
		for _, ep := range doc.ErrorPatterns {
			byKey[ep.PatternKey] = struct {
				display    string
				normalized string
				count      int64
			}{ep.DisplayPattern, ep.NormalizedPattern, ep.StepCount}
		}

		require.Contains(t, byKey, expectedKey)
		assert.Equal(t, int64(2), byKey[expectedKey].count)
		assert.Equal(t, 88, utf8.RuneCountInString(byKey[expectedKey].display))
		assert.Equal(t, expectedDisplay, byKey[expectedKey].display)
		assert.Equal(t, expectedNorm, byKey[expectedKey].normalized)

		assert.Contains(t, byKey, expectedPatternKey("HTTP 429 retry"))
		assert.Contains(t, byKey, expectedPatternKey(longA))
		assert.Contains(t, byKey, expectedPatternKey(longB))
		assert.Equal(t, longA[:87]+"…", byKey[expectedPatternKey(longA)].display)
		assert.Equal(t, longB[:87]+"…", byKey[expectedPatternKey(longB)].display)
		assert.Equal(t, longA, byKey[expectedPatternKey(longA)].normalized)
		assert.Equal(t, longB, byKey[expectedPatternKey(longB)].normalized)

		key160 := expectedPatternKey(veryLongA)
		require.Contains(t, byKey, key160)
		assert.Equal(t, int64(2), byKey[key160].count)
		assert.Equal(t, veryLongPrefix, byKey[key160].normalized)

		// Status-only failure note: "   \n\t  " has trim = "\n\t" unless whitespace trimmed; check both status keys or __status:failed.
		require.Contains(t, byKey, "__status:failed")
		assert.Equal(t, "Status: failed", byKey["__status:failed"].display)
		assert.Equal(t, "Status: failed", byKey["__status:failed"].normalized)

		// Fallback tool kind/name when kind & name are nil.
		var sawUnknownStep bool
		for _, tf := range doc.ToolFacets {
			if tf.Kind == "unknown" && tf.Name == "step" && tf.RawName == nil {
				sawUnknownStep = true
			}
		}
		assert.True(t, sawUnknownStep)
		return nil
	}))
}

func TestStepErrorFacetsAndScalarSearchUseZeroPayloads(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	defer st.Close()
	red := redactiontest.Default(t)

	traceID := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	spanIDVal := uint64(0xbbbbbbbbbbbbbbbb)
	spanID := "bbbbbbbbbbbbbbbb"

	runFailOut, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "payloadless-bench",
		Name:              "fail-run",
		Source:            "harbor",
		ObservedTimestamp: 1_700_002_000_000_000_000,
		Results: []evals.ResultInput{
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("case-fail"),
					Ordinal:      ptr(uint64(0)),
					Name:         ptr("Case Fail"),
				},
				Status: ptr("failed"),
				Steps: []evals.StepInput{
					{
						SourceStepID: ptr("fail-tool"),
						Ordinal:      ptr(uint64(0)),
						Kind:         ptr("tool"),
						Name:         ptr("grafana_query_loki"),
						Status:       ptr("error"),
						ErrorMessage: ptr("Loki timeout after 1200ms"),
						Input:        evals.MapValue(map[string]evals.Value{"query": evals.StringValue("secret_payload_text")}),
						Output:       evals.StringValue("payload output"),
						TraceID:      ptr(traceID),
						SpanID:       ptr(spanIDVal),
					},
				},
			},
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("case-pass"),
					Ordinal:      ptr(uint64(1)),
					Name:         ptr("Case Pass"),
				},
				Status: ptr("passed"),
				Steps: []evals.StepInput{
					{
						SourceStepID: ptr("ok-tool"),
						Ordinal:      ptr(uint64(0)),
						Kind:         ptr("tool"),
						Name:         ptr("grafana_query_loki"),
						Status:       ptr("ok"),
						Input:        evals.MapValue(map[string]evals.Value{"query": evals.StringValue("healthy")}),
					},
				},
			},
		},
	}, red)
	require.NoError(t, err)
	runFailID := ingest.FormatUUID(runFailOut.ExperimentID)

	runPassOut, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "payloadless-bench",
		Name:              "pass-run",
		Source:            "harbor",
		ObservedTimestamp: 1_700_002_100_000_000_000,
		Results: []evals.ResultInput{
			{
				Case:   evals.CaseInput{SourceCaseID: ptr("pass-only"), Ordinal: ptr(uint64(0))},
				Status: ptr("passed"),
				Steps: []evals.StepInput{
					{
						Kind:   ptr("tool"),
						Name:   ptr("read_file"),
						Status: ptr("ok"),
					},
				},
			},
		},
	}, red)
	require.NoError(t, err)
	_ = runPassOut

	// Drop all eval_step_payloads rows to prove payload-free queries never read eval_step_payloads.
	require.NoError(t, st.WithDBWrite(func(db *sql.DB) error {
		_, delErr := db.ExecContext(ctx, `delete from eval_step_payloads`)
		return delErr
	}))

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		facetsRaw, err := evals.GetStepErrorFacetsJSON(ctx, db, evals.StepErrorFacetsOptions{
			RunIDs: []string{runFailID},
		})
		require.NoError(t, err)
		var doc stepErrorFacetsJSONDoc
		require.NoError(t, json.Unmarshal(facetsRaw, &doc))
		assert.Equal(t, int64(1), doc.TotalFailingSteps)
		require.Len(t, doc.ToolFacets, 1)
		assert.Equal(t, traceID, *doc.ToolFacets[0].SampleTraceID)
		assert.Equal(t, spanID, *doc.ToolFacets[0].SampleSpanID)

		// step.hasError = true and step.errorPattern CONTAINS "<dur>" match only fail-run and only case-fail.
		for _, q := range []map[string]any{
			{
				"type": "condition",
				"query": map[string]any{
					"field":         map[string]any{"name": "step.hasError", "searchScope": "field", "type": "boolean"},
					"fieldOperator": "=",
					"value":         "true",
				},
			},
			{
				"type": "condition",
				"query": map[string]any{
					"field":         map[string]any{"name": "step.errorPattern", "searchScope": "field", "type": "string"},
					"fieldOperator": "CONTAINS",
					"value":         "Loki timeout after <dur>",
				},
			},
			{
				"type": "condition",
				"query": map[string]any{
					"field":         map[string]any{"name": "step.errorPattern", "searchScope": "field", "type": "string"},
					"fieldOperator": "IS NOT NULL",
				},
			},
		} {
			summariesRaw, sErr := evals.SearchRunSummariesJSON(ctx, db, evals.SearchRunSummariesOptions{
				Criteria: q,
			})
			require.NoError(t, sErr)
			var summaries []struct {
				ID string `json:"id"`
			}
			require.NoError(t, json.Unmarshal(summariesRaw, &summaries))
			require.Len(t, summaries, 1)
			assert.Equal(t, runFailID, summaries[0].ID)

			viewRaw, vErr := evals.GetRunViewJSON(ctx, db, runFailID, q)
			require.NoError(t, vErr)
			var viewDoc struct {
				Cases []struct {
					SourceCaseID *string `json:"sourceCaseID"`
					Matched      bool    `json:"matched"`
				} `json:"cases"`
			}
			require.NoError(t, json.Unmarshal(viewRaw, &viewDoc))
			require.Len(t, viewDoc.Cases, 2)
			for _, c := range viewDoc.Cases {
				require.NotNil(t, c.SourceCaseID)
				if *c.SourceCaseID == "case-fail" {
					assert.True(t, c.Matched)
				} else {
					assert.False(t, c.Matched)
				}
			}
		}

		// Verify step.hasError = false matches pass-run (which has no error steps).
		noErrRaw, err := evals.SearchRunSummariesJSON(ctx, db, evals.SearchRunSummariesOptions{
			Criteria: map[string]any{
				"type": "condition",
				"query": map[string]any{
					"field":         map[string]any{"name": "step.hasError", "searchScope": "field", "type": "boolean"},
					"fieldOperator": "=",
					"value":         "false",
				},
			},
		})
		require.NoError(t, err)
		var noErrSummaries []struct {
			ID string `json:"id"`
		}
		require.NoError(t, json.Unmarshal(noErrRaw, &noErrSummaries))
		require.Len(t, noErrSummaries, 2)
		return nil
	}))
}

func TestStepErrorFacetsReviewRegressions(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	defer st.Close()
	red := redactiontest.Default(t)

	prefix87 := strings.Repeat("p", 87)
	msgAlpha := prefix87 + " tail-branch-alpha failed at 12:34:56.789"
	msgBeta := prefix87 + " tail-branch-beta failed on line:1024 at api.svc.local:8080"

	runOut, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "review-bench",
		Name:              "review-run",
		Source:            "harbor",
		ObservedTimestamp: 1_700_002_000_000_000_000,
		Results: []evals.ResultInput{
			{
				Case:   evals.CaseInput{SourceCaseID: ptr("case-alpha"), Ordinal: ptr(uint64(0))},
				Status: ptr("failed"),
				Steps: []evals.StepInput{
					{
						Kind:         ptr("tool"),
						Name:         ptr("tool_alpha"),
						Status:       ptr("error"),
						ErrorMessage: ptr(msgAlpha),
					},
					// Explicit name="model" alongside nameless kind="model" must stay separate.
					{
						Kind:         ptr("model"),
						Name:         ptr("model"),
						Status:       ptr("error"),
						ErrorMessage: ptr("epoch 1733890123456 trace a1b2c3d4e5f60718"),
					},
				},
			},
			{
				Case:   evals.CaseInput{SourceCaseID: ptr("case-beta"), Ordinal: ptr(uint64(1))},
				Status: ptr("failed"),
				Steps: []evals.StepInput{
					{
						Kind:         ptr("tool"),
						Name:         ptr("tool_beta"),
						Status:       ptr("error"),
						ErrorMessage: ptr(msgBeta),
					},
					{
						Kind:         ptr("model"),
						Name:         nil,
						Status:       ptr("error"),
						ErrorMessage: ptr("time 12:34:56 line:1024 host api.svc.local:8080"),
					},
					{
						Kind:         ptr("observation"),
						Name:         ptr("   "),
						Status:       ptr("failed"),
						ErrorMessage: ptr("obs failure"),
					},
				},
			},
		},
	}, red)
	require.NoError(t, err)
	runID := ingest.FormatUUID(runOut.ExperimentID)

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		raw, err := evals.GetStepErrorFacetsJSON(ctx, db, evals.StepErrorFacetsOptions{
			RunIDs: []string{runID},
		})
		require.NoError(t, err)
		var doc stepErrorFacetsJSONDoc
		require.NoError(t, json.Unmarshal(raw, &doc))

		// 1. Canonical 160-char normalizedPattern distinguishes errors sharing first 87 chars.
		normAlpha := prefix87 + " tail-branch-alpha failed at <ts>"
		normBeta := prefix87 + " tail-branch-beta failed on line:<n> at api.svc.local:<port>"
		patternsByKey := make(map[string]struct {
			display    string
			normalized string
		}, len(doc.ErrorPatterns))
		for _, ep := range doc.ErrorPatterns {
			patternsByKey[ep.PatternKey] = struct {
				display    string
				normalized string
			}{ep.DisplayPattern, ep.NormalizedPattern}
		}
		keyAlpha := expectedPatternKey(normAlpha)
		keyBeta := expectedPatternKey(normBeta)
		require.Contains(t, patternsByKey, keyAlpha)
		require.Contains(t, patternsByKey, keyBeta)
		assert.Equal(t, prefix87+"…", patternsByKey[keyAlpha].display)
		assert.Equal(t, prefix87+"…", patternsByKey[keyBeta].display)
		assert.Equal(t, normAlpha, patternsByKey[keyAlpha].normalized)
		assert.Equal(t, normBeta, patternsByKey[keyBeta].normalized)

		// 4. Regex ordering: epoch ms -> <n>, hex -> <hex>, HH:MM:SS -> <ts>, line:1024 -> line:<n>, host:port -> host:<port>.
		normOrderingEpochHex := "epoch <n> trace <hex>"
		require.Contains(t, patternsByKey, expectedPatternKey(normOrderingEpochHex))
		assert.Equal(t, normOrderingEpochHex, patternsByKey[expectedPatternKey(normOrderingEpochHex)].normalized)
		normOrderingTimeLineHost := "time <ts> line:<n> host api.svc.local:<port>"
		require.Contains(t, patternsByKey, expectedPatternKey(normOrderingTimeLineHost))
		assert.Equal(t, normOrderingTimeLineHost, patternsByKey[expectedPatternKey(normOrderingTimeLineHost)].normalized)

		// Verify scalar search distinguishes exact normalizedPattern and CONTAINS past char 88.
		for _, tc := range []struct {
			name     string
			query    map[string]any
			wantCase string
		}{
			{
				name: "exact normalizedPattern alpha",
				query: map[string]any{
					"type": "condition",
					"query": map[string]any{
						"field":         map[string]any{"name": "step.errorPattern", "searchScope": "field", "type": "string"},
						"fieldOperator": "=",
						"value":         normAlpha,
					},
				},
				wantCase: "case-alpha",
			},
			{
				name: "contains past char 88 beta",
				query: map[string]any{
					"type": "condition",
					"query": map[string]any{
						"field":         map[string]any{"name": "step.errorPattern", "searchScope": "field", "type": "string"},
						"fieldOperator": "CONTAINS",
						"value":         "tail-branch-beta",
					},
				},
				wantCase: "case-beta",
			},
		} {
			viewRaw, vErr := evals.GetRunViewJSON(ctx, db, runID, tc.query)
			require.NoError(t, vErr, tc.name)
			var viewDoc struct {
				Cases []struct {
					SourceCaseID *string `json:"sourceCaseID"`
					Matched      bool    `json:"matched"`
				} `json:"cases"`
			}
			require.NoError(t, json.Unmarshal(viewRaw, &viewDoc))
			for _, c := range viewDoc.Cases {
				require.NotNil(t, c.SourceCaseID)
				assert.Equal(t, *c.SourceCaseID == tc.wantCase, c.Matched, tc.name)
			}
		}

		// 2. Nameless failing model & observation stay separate from explicit name="model".
		var sawExplicitModel, sawNamelessModel, sawNamelessObs bool
		for _, tf := range doc.ToolFacets {
			if tf.Kind == "model" && tf.Name == "model" && tf.RawName != nil && *tf.RawName == "model" {
				sawExplicitModel = true
			}
			if tf.Kind == "model" && tf.Name == "model" && tf.RawName == nil {
				sawNamelessModel = true
			}
			if tf.Kind == "observation" && tf.Name == "observation" && tf.RawName == nil {
				sawNamelessObs = true
			}
		}
		assert.True(t, sawExplicitModel)
		assert.True(t, sawNamelessModel)
		assert.True(t, sawNamelessObs)

		// Arrow stream exposes normalizedPattern and nullable rawName.
		arrowRes, aErr := evals.GetStepErrorFacetsArrow(ctx, db, evals.StepErrorFacetsOptions{
			RunIDs: []string{runID},
		})
		require.NoError(t, aErr)
		defer arrowRes.Close()
		rec := readArrowSingleBatch(t, arrowRes)
		toolList := rec.Column(rec.Schema().FieldIndices("toolFacets")[0]).(*array.List)
		toolStruct := toolList.ListValues().(*array.Struct)
		require.NotEmpty(t, toolStruct.DataType().(*arrow.StructType).FieldIndices("rawName"))
		patternList := rec.Column(rec.Schema().FieldIndices("errorPatterns")[0]).(*array.List)
		patternStruct := patternList.ListValues().(*array.Struct)
		require.NotEmpty(t, patternStruct.DataType().(*arrow.StructType).FieldIndices("normalizedPattern"))

		// 3. Run-scoped GetStepErrorFacets restricts facets to cases matching Criteria.
		caseAlphaCriteria := map[string]any{
			"type": "condition",
			"query": map[string]any{
				"field":         map[string]any{"name": "case.sourceCaseID", "searchScope": "field", "type": "string"},
				"fieldOperator": "=",
				"value":         "case-alpha",
			},
		}
		scopedRaw, sErr := evals.GetStepErrorFacetsJSON(ctx, db, evals.StepErrorFacetsOptions{
			RunIDs:   []string{runID},
			Criteria: caseAlphaCriteria,
		})
		require.NoError(t, sErr)
		var scopedDoc stepErrorFacetsJSONDoc
		require.NoError(t, json.Unmarshal(scopedRaw, &scopedDoc))
		assert.Equal(t, int64(2), scopedDoc.TotalFailingSteps)
		assert.Equal(t, int64(1), scopedDoc.TotalAffectedCases)
		var scopedTools []string
		for _, tf := range scopedDoc.ToolFacets {
			scopedTools = append(scopedTools, tf.Name)
		}
		assert.ElementsMatch(t, []string{"tool_alpha", "model"}, scopedTools)
		assert.NotContains(t, scopedTools, "tool_beta")
		assert.NotContains(t, scopedTools, "observation")

		// Non-scalar step query narrows run-scoped facets consistently with getEvalRunView(runID, query).
		stepBetaCriteria := map[string]any{
			"type": "condition",
			"query": map[string]any{
				"field":         map[string]any{"name": "step.name", "searchScope": "field", "type": "string"},
				"fieldOperator": "=",
				"value":         "tool_beta",
			},
		}
		stepScopedRaw, ssErr := evals.GetStepErrorFacetsJSON(ctx, db, evals.StepErrorFacetsOptions{
			RunIDs:   []string{runID},
			Criteria: stepBetaCriteria,
		})
		require.NoError(t, ssErr)
		var stepScopedDoc stepErrorFacetsJSONDoc
		require.NoError(t, json.Unmarshal(stepScopedRaw, &stepScopedDoc))
		assert.Equal(t, int64(3), stepScopedDoc.TotalFailingSteps)
		assert.Equal(t, int64(1), stepScopedDoc.TotalAffectedCases)
		for _, m := range stepScopedDoc.Matches {
			assert.NotEqual(t, "tool_alpha", m.StepName)
		}

		// Zero-match Criteria yields empty facets.
		zeroRaw, zErr := evals.GetStepErrorFacetsJSON(ctx, db, evals.StepErrorFacetsOptions{
			RunIDs: []string{runID},
			Criteria: map[string]any{
				"type": "condition",
				"query": map[string]any{
					"field":         map[string]any{"name": "case.sourceCaseID", "searchScope": "field", "type": "string"},
					"fieldOperator": "=",
					"value":         "does-not-exist",
				},
			},
		})
		require.NoError(t, zErr)
		var zeroDoc stepErrorFacetsJSONDoc
		require.NoError(t, json.Unmarshal(zeroRaw, &zeroDoc))
		assert.Zero(t, zeroDoc.TotalFailingSteps)
		assert.Empty(t, zeroDoc.ToolFacets)
		assert.Empty(t, zeroDoc.ErrorPatterns)
		assert.Empty(t, zeroDoc.Matches)

		return nil
	}))
}
