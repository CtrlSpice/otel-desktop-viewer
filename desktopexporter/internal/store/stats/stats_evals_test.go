package stats_test

import (
	"encoding/json"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/evals"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/storetest"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type evalStatsJSON struct {
	RunCount     uint64  `json:"runCount"`
	CaseCount    uint64  `json:"caseCount"`
	ResultCount  uint64  `json:"resultCount"`
	ErrorCount   uint64  `json:"errorCount"`
	LastReceived *string `json:"lastReceived"`
}

func strPtrEvalStats(v string) *string { return &v }
func u64PtrEvalStats(v uint64) *uint64 { return &v }

func TestGetStats_EvalsCountsAndLastReceived(t *testing.T) {
	t.Parallel()
	s, ctx := storetest.New(t)
	red := redactiontest.Default(t)

	readEvalsStats := func() evalStatsJSON {
		t.Helper()
		var envelope struct {
			Evals *evalStatsJSON `json:"evals"`
		}
		require.NoError(t, json.Unmarshal(rawStats(t, s, ctx), &envelope))
		require.NotNil(t, envelope.Evals)
		return *envelope.Evals
	}

	// Empty store returns zero counts and null lastReceived.
	empty := readEvalsStats()
	assert.Equal(t, uint64(0), empty.RunCount)
	assert.Equal(t, uint64(0), empty.CaseCount)
	assert.Equal(t, uint64(0), empty.ResultCount)
	assert.Equal(t, uint64(0), empty.ErrorCount)
	assert.Nil(t, empty.LastReceived)

	// Run 1: explicit run start_time (earliest), 1 case, 2 results (1 error via status).
	_, err := evals.IngestExperiment(ctx, s, evals.ExperimentBatch{
		Evaluation:        "stats-suite",
		Name:              "run-1",
		Source:            "harbor",
		SourceEvalID:      strPtrEvalStats("run-1"),
		ObservedTimestamp: 9_000_000_000_000_000_000,
		StartTime:         u64PtrEvalStats(1_700_000_000_000_000_000),
		Results: []evals.ResultInput{
			{
				Case:              evals.CaseInput{SourceCaseID: strPtrEvalStats("c1")},
				SourceResultID:    strPtrEvalStats("r1"),
				Status:            strPtrEvalStats("passed"),
				ObservedTimestamp: u64PtrEvalStats(1_700_000_000_000_000_000),
				StartTime:         u64PtrEvalStats(1_700_000_000_100_000_000),
			},
			{
				Case:              evals.CaseInput{SourceCaseID: strPtrEvalStats("c1")},
				SourceResultID:    strPtrEvalStats("r2"),
				RepeatIndex:       u64PtrEvalStats(1),
				Status:            strPtrEvalStats("timeout"),
				ObservedTimestamp: u64PtrEvalStats(1_700_000_000_000_000_000),
				StartTime:         u64PtrEvalStats(1_700_000_000_200_000_000),
			},
		},
	}, red)
	require.NoError(t, err)

	// Run 2: null run start_time falls back to min(result.start_time); 2 cases, 2 results (1 error via error_message).
	_, err = evals.IngestExperiment(ctx, s, evals.ExperimentBatch{
		Evaluation:        "stats-suite",
		Name:              "run-2",
		Source:            "harbor",
		SourceEvalID:      strPtrEvalStats("run-2"),
		ObservedTimestamp: 9_500_000_000_000_000_000,
		Results: []evals.ResultInput{
			{
				Case:              evals.CaseInput{SourceCaseID: strPtrEvalStats("c2")},
				SourceResultID:    strPtrEvalStats("r3"),
				Status:            strPtrEvalStats("passed"),
				ObservedTimestamp: u64PtrEvalStats(1_800_000_000_000_000_000),
				StartTime:         u64PtrEvalStats(1_750_000_000_000_000_000),
			},
			{
				Case:              evals.CaseInput{SourceCaseID: strPtrEvalStats("c3")},
				SourceResultID:    strPtrEvalStats("r4"),
				Status:            strPtrEvalStats("failed"),
				ErrorMessage:      strPtrEvalStats("boom"),
				ObservedTimestamp: u64PtrEvalStats(1_800_000_000_000_000_000),
				StartTime:         u64PtrEvalStats(1_760_000_000_000_000_000),
			},
		},
	}, red)
	require.NoError(t, err)

	withMinStart := readEvalsStats()
	assert.Equal(t, uint64(2), withMinStart.RunCount)
	assert.Equal(t, uint64(3), withMinStart.CaseCount)
	assert.Equal(t, uint64(4), withMinStart.ResultCount)
	assert.Equal(t, uint64(2), withMinStart.ErrorCount)
	require.NotNil(t, withMinStart.LastReceived)
	assert.Equal(t, "1750000000000000000", *withMinStart.LastReceived)

	// Run 3: null start_time and null result start_times fall back to run observed_timestamp.
	_, err = evals.IngestExperiment(ctx, s, evals.ExperimentBatch{
		Evaluation:        "stats-suite",
		Name:              "run-3",
		Source:            "harbor",
		SourceEvalID:      strPtrEvalStats("run-3"),
		ObservedTimestamp: 1_780_000_000_000_000_000,
		SummaryGrades: []evals.GradeInput{
			{Name: strPtrEvalStats("acc"), Passed: func() *bool { b := true; return &b }()},
		},
	}, red)
	require.NoError(t, err)

	withObservedFallback := readEvalsStats()
	assert.Equal(t, uint64(3), withObservedFallback.RunCount)
	assert.Equal(t, uint64(3), withObservedFallback.CaseCount)
	assert.Equal(t, uint64(4), withObservedFallback.ResultCount)
	assert.Equal(t, uint64(2), withObservedFallback.ErrorCount)
	require.NotNil(t, withObservedFallback.LastReceived)
	assert.Equal(t, "1780000000000000000", *withObservedFallback.LastReceived)
}
