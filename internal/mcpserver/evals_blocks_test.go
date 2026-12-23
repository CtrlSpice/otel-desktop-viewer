package mcpserver

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEvalBlocksEmptySpillAndCompareDedupe(t *testing.T) {
	run1 := "44444444-4444-4444-4444-444444444441"
	run2 := "44444444-4444-4444-4444-444444444442"
	runMissing := "44444444-4444-4444-4444-444444444499"
	paretoPayload := []byte("eval-pareto-payload-exceeding-inline")
	run1Payload := []byte("run-one-arrow")
	run2Payload := []byte("run-two-arrow")
	casePayload := []byte("case-payload-exceeding-inline")

	ds := &stubDataSource{
		arrow: map[string][]byte{
			stubKey("searchEvalRunSummaries", []any{nil, nil, nil, nil, 100, nil}): paretoPayload,
			stubKey("getEvalRunView", []any{run1, nil}):                            run1Payload,
			stubKey("getEvalRunView", []any{run2, nil}):                            run2Payload,
			stubKey("getEvalCase", []any{[]string{run1, run2}, "case-1"}):          casePayload,
		},
	}

	// Dedupe excludes baseRunId from compareRunIds and normalizes UUID format.
	rawSpec := json.RawMessage(`{
		"version": 1,
		"title": "Eval spill and edge cases",
		"blocks": [
			{
				"kind": "eval_pareto",
				"ref": {}
			},
			{
				"kind": "eval_run_tree",
				"ref": {
					"baseRunId": "44444444444444444444444444444441",
					"compareRunIds": ["` + run1 + `", "` + run2 + `", "` + run2 + `", "` + runMissing + `"]
				}
			},
			{
				"kind": "eval_step_chart",
				"ref": {
					"runIds": ["44444444444444444444444444444441", "` + run2 + `"],
					"caseId": " case-1 "
				}
			},
			{
				"kind": "eval_run_tree",
				"ref": {"baseRunId": "` + runMissing + `"}
			},
			{
				"kind": "eval_step_chart",
				"ref": {"runIds": ["` + run1 + `"], "caseId": "missing-case"}
			}
		]
	}`)
	spec, err := DecodeAndValidateSpec(rawSpec)
	require.NoError(t, err)
	assert.Equal(t, []string{run2, runMissing}, spec.Blocks[1].EvalRunTreeRef.CompareRunIDs)
	assert.Equal(t, "case-1", spec.Blocks[2].EvalStepChartRef.CaseID)

	cache := newArrowCache(defaultMaxCacheItems, defaultMaxCacheBytes)
	// Budget allows neither full frame set nor large pareto/case frames to inline.
	resolved := NewResolver(ds, cache, 24).Resolve(context.Background(), spec)
	require.Len(t, resolved.Blocks, 5)

	// Pareto spills cleanly.
	bPareto := resolved.Blocks[0]
	assert.Equal(t, StatusOK, bPareto.Status)
	require.NotNil(t, bPareto.EvalPareto)
	assert.Equal(t, EncodingArrowHandle, bPareto.EvalPareto.Encoding)
	gotPareto, ok := cache.Get(bPareto.EvalPareto.RunsHandleID)
	require.True(t, ok)
	assert.Equal(t, paretoPayload, gotPareto)

	// Run tree spills all frames together when combined base64 exceeds budget, and notes missing compare run.
	bTree := resolved.Blocks[1]
	assert.Equal(t, StatusOK, bTree.Status)
	assert.Contains(t, bTree.Notice, "44444444")
	require.NotNil(t, bTree.EvalRunTree)
	assert.Equal(t, EncodingArrowHandle, bTree.EvalRunTree.Encoding)
	assert.Equal(t, []string{run2}, bTree.EvalRunTree.CompareRunIDs)
	require.Len(t, bTree.EvalRunTree.RunFrames, 2)
	assert.Empty(t, bTree.EvalRunTree.RunFrames[0].Frame)
	assert.Empty(t, bTree.EvalRunTree.RunFrames[1].Frame)
	gotRun1, ok := cache.Get(bTree.EvalRunTree.RunFrames[0].HandleID)
	require.True(t, ok)
	assert.Equal(t, run1Payload, gotRun1)
	gotRun2, ok := cache.Get(bTree.EvalRunTree.RunFrames[1].HandleID)
	require.True(t, ok)
	assert.Equal(t, run2Payload, gotRun2)

	// Step chart spills cleanly.
	bCase := resolved.Blocks[2]
	assert.Equal(t, StatusOK, bCase.Status)
	require.NotNil(t, bCase.EvalStepChart)
	assert.Equal(t, EncodingArrowHandle, bCase.EvalStepChart.Encoding)
	gotCase, ok := cache.Get(bCase.EvalStepChart.CaseHandleID)
	require.True(t, ok)
	assert.Equal(t, casePayload, gotCase)

	// Missing base run and missing case degrade cleanly to StatusEmpty.
	assert.Equal(t, StatusEmpty, resolved.Blocks[3].Status)
	assert.Equal(t, StatusEmpty, resolved.Blocks[4].Status)

	// Zero-row Arrow frames for pareto and step chart also return StatusEmpty.
	emptyDS := &zeroRowStubDataSource{
		arrow: map[string][]byte{
			stubKey("searchEvalRunSummaries", []any{nil, nil, nil, nil, 100, nil}): []byte("empty-schema"),
			stubKey("getEvalCase", []any{[]string{run1}, "case-empty"}):            []byte("empty-schema"),
		},
	}
	emptySpec, err := DecodeAndValidateSpec(json.RawMessage(`{
		"version": 1,
		"title": "Empty evals",
		"blocks": [
			{"kind": "eval_pareto", "ref": {}},
			{"kind": "eval_step_chart", "ref": {"runIds": ["` + run1 + `"], "caseId": "case-empty"}}
		]
	}`))
	require.NoError(t, err)
	emptyResolved := NewResolver(emptyDS, nil, defaultMaxInlineBytes).Resolve(context.Background(), emptySpec)
	assert.Equal(t, StatusEmpty, emptyResolved.Blocks[0].Status)
	assert.Equal(t, StatusEmpty, emptyResolved.Blocks[1].Status)
}

type zeroRowStubDataSource struct {
	arrow map[string][]byte
}

func (z *zeroRowStubDataSource) ReadArrow(_ context.Context, method string, params any) ([]byte, int64, error) {
	data, ok := z.arrow[stubKey(method, params)]
	if !ok {
		return nil, 0, ErrNotFound
	}
	return data, 0, nil
}

func (z *zeroRowStubDataSource) CallRPC(_ context.Context, _ string, _ any) (json.RawMessage, error) {
	return nil, ErrNotFound
}

func TestServerInspectEvalCaseInlineAndSpill(t *testing.T) {
	run1 := "55555555-5555-5555-5555-555555555551"
	run2 := "55555555-5555-5555-5555-555555555552"
	smallCase := []byte("small-case")         // len 10, base64 len 16
	boundaryCase := []byte("012345678901234") // len 15, base64 len 20 (> maxInlineBytes 16)
	ds := &stubDataSource{
		arrow: map[string][]byte{
			stubKey("getEvalCase", []any{[]string{run1}, "case-small"}):          smallCase,
			stubKey("getEvalCase", []any{[]string{run1, run2}, "case-boundary"}): boundaryCase,
		},
	}

	ctx := context.Background()
	srv := NewServer(ds, WithMaxInlineBytes(16))
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	serverSession, err := srv.Connect(ctx, serverTransport, nil)
	require.NoError(t, err)
	defer serverSession.Close()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.1"}, uiClientOptions())
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	require.NoError(t, err)
	defer clientSession.Close()

	inlineRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      ToolInspectEvalCase,
		Arguments: map[string]any{"runIds": []any{"55555555555555555555555555555551"}, "caseId": "case-small"},
	})
	require.NoError(t, err)
	assert.False(t, inlineRes.IsError)
	inlineMap, ok := inlineRes.StructuredContent.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, string(EncodingArrowBase64), inlineMap["encoding"])
	assert.Equal(t, []any{run1}, inlineMap["runIds"])
	assert.Equal(t, "case-small", inlineMap["caseId"])
	assert.Equal(t, base64.StdEncoding.EncodeToString(smallCase), inlineMap["caseFrame"])

	spilledRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      ToolInspectEvalCase,
		Arguments: map[string]any{"runIds": []any{run1, run2}, "caseId": "case-boundary"},
	})
	require.NoError(t, err)
	assert.False(t, spilledRes.IsError)
	spilledMap, ok := spilledRes.StructuredContent.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, string(EncodingArrowHandle), spilledMap["encoding"])
	handleID, ok := spilledMap["caseHandleId"].(string)
	require.True(t, ok)
	require.NotEmpty(t, handleID)

	fetchRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      ToolFetchArrowFrame,
		Arguments: map[string]any{"handleId": handleID},
	})
	require.NoError(t, err)
	assert.False(t, fetchRes.IsError)
	fetchMap, ok := fetchRes.StructuredContent.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, base64.StdEncoding.EncodeToString(boundaryCase), fetchMap["frame"])

	missingRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      ToolInspectEvalCase,
		Arguments: map[string]any{"runIds": []any{run1}, "caseId": "missing"},
	})
	require.NoError(t, err)
	assert.True(t, missingRes.IsError)
}

func TestServerInspectEvalStepInlineSpillAndValidation(t *testing.T) {
	run1 := "66666666-6666-6666-6666-666666666661"
	smallStep := []byte("small-step")         // len 10, base64 len 16
	boundaryStep := []byte("012345678901234") // len 15, base64 len 20 (> maxInlineBytes 16)
	ds := &stubDataSource{
		arrow: map[string][]byte{
			stubKey("getEvalStep", []any{"step-small", run1}):   smallStep,
			stubKey("getEvalStep", []any{"step-norun", nil}):    smallStep,
			stubKey("getEvalStep", []any{"step-big", run1}):     boundaryStep,
			stubKey("getEvalStep", []any{"step-missing", run1}): {},
		},
	}
	delete(ds.arrow, stubKey("getEvalStep", []any{"step-missing", run1}))

	ctx := context.Background()
	srv := NewServer(ds, WithMaxInlineBytes(16))
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	serverSession, err := srv.Connect(ctx, serverTransport, nil)
	require.NoError(t, err)
	defer serverSession.Close()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.1"}, uiClientOptions())
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	require.NoError(t, err)
	defer clientSession.Close()

	inlineRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      ToolInspectEvalStep,
		Arguments: map[string]any{"runId": "66666666666666666666666666666661", "stepId": " step-small "},
	})
	require.NoError(t, err)
	assert.False(t, inlineRes.IsError)
	inlineMap, ok := inlineRes.StructuredContent.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, string(EncodingArrowBase64), inlineMap["encoding"])
	assert.Equal(t, run1, inlineMap["runId"])
	assert.Equal(t, "step-small", inlineMap["stepId"])
	assert.Equal(t, base64.StdEncoding.EncodeToString(smallStep), inlineMap["stepFrame"])

	noRunRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      ToolInspectEvalStep,
		Arguments: map[string]any{"stepId": "step-norun"},
	})
	require.NoError(t, err)
	assert.False(t, noRunRes.IsError)
	noRunMap, ok := noRunRes.StructuredContent.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, string(EncodingArrowBase64), noRunMap["encoding"])
	_, hasRunID := noRunMap["runId"]
	assert.False(t, hasRunID)
	assert.Equal(t, "step-norun", noRunMap["stepId"])
	assert.Equal(t, base64.StdEncoding.EncodeToString(smallStep), noRunMap["stepFrame"])

	spilledRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      ToolInspectEvalStep,
		Arguments: map[string]any{"runId": run1, "stepId": "step-big"},
	})
	require.NoError(t, err)
	assert.False(t, spilledRes.IsError)
	spilledMap, ok := spilledRes.StructuredContent.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, string(EncodingArrowHandle), spilledMap["encoding"])
	handleID, ok := spilledMap["stepHandleId"].(string)
	require.True(t, ok)
	require.NotEmpty(t, handleID)

	fetchRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      ToolFetchArrowFrame,
		Arguments: map[string]any{"handleId": handleID},
	})
	require.NoError(t, err)
	assert.False(t, fetchRes.IsError)
	fetchMap, ok := fetchRes.StructuredContent.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, base64.StdEncoding.EncodeToString(boundaryStep), fetchMap["frame"])

	for _, badArgs := range []map[string]any{
		{},
		{"stepId": "   "},
		{"stepId": "step-small", "runId": "not-a-uuid"},
		{"stepId": "step-small", "extra": true},
	} {
		badRes, badErr := clientSession.CallTool(ctx, &mcp.CallToolParams{
			Name:      ToolInspectEvalStep,
			Arguments: badArgs,
		})
		require.NoError(t, badErr)
		assert.True(t, badRes.IsError, "expected error for args %v", badArgs)
	}

	missingRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      ToolInspectEvalStep,
		Arguments: map[string]any{"runId": run1, "stepId": "step-missing"},
	})
	require.NoError(t, err)
	assert.True(t, missingRes.IsError)
}

func TestInspectEvalIDLengthValidation(t *testing.T) {
	ctx := context.Background()
	srv := NewServer(&stubDataSource{})
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	serverSession, err := srv.Connect(ctx, serverTransport, nil)
	require.NoError(t, err)
	defer serverSession.Close()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.1"}, uiClientOptions())
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	require.NoError(t, err)
	defer clientSession.Close()

	tooLong := strings.Repeat("x", MaxEvalCaseIDLength+1)
	caseRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      ToolInspectEvalCase,
		Arguments: map[string]any{"runIds": []any{"55555555-5555-5555-5555-555555555551"}, "caseId": tooLong},
	})
	require.NoError(t, err)
	assert.True(t, caseRes.IsError)
	assert.Contains(t, textFromCallResult(t, caseRes), "caseId:")

	stepRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      ToolInspectEvalStep,
		Arguments: map[string]any{"stepId": tooLong},
	})
	require.NoError(t, err)
	assert.True(t, stepRes.IsError)
	assert.Contains(t, textFromCallResult(t, stepRes), "stepId:")
}
