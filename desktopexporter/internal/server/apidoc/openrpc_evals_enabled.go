//go:build evals

package apidoc

import "github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/server/rpc"

func registerEvalRPCSchemas(schemas map[string]any) {
	text := map[string]any{"type": "string"}
	integer := map[string]any{"type": "integer"}
	boolean := map[string]any{"type": "boolean"}
	object := map[string]any{"type": "object"}
	nullableText := map[string]any{"type": []string{"string", "null"}}
	nullableInteger := map[string]any{"type": []string{"integer", "null"}}
	nullableBoolean := map[string]any{"type": []string{"boolean", "null"}}
	nullableDecimal := map[string]any{"anyOf": []any{rpcSchemaRef("Decimal"), map[string]any{"type": "null"}}}
	nullableDouble := map[string]any{"anyOf": []any{rpcSchemaRef("Double"), map[string]any{"type": "null"}}}
	nullableValue := map[string]any{"anyOf": []any{rpcSchemaRef("Value"), map[string]any{"type": "null"}}}

	schemas["EvalGrade"] = rpcRecord(map[string]any{
		"id":                text,
		"sourceGradeID":     nullableText,
		"name":              text,
		"rawName":           nullableText,
		"grader":            nullableText,
		"passed":            nullableBoolean,
		"score":             nullableDouble,
		"explanation":       nullableText,
		"traceID":           nullableText,
		"spanID":            nullableText,
		"observedTimestamp": nullableDecimal,
		"extras":            nullableValue,
	})

	runSummaryFields := map[string]any{
		"id":                text,
		"evaluation":        text,
		"name":              text,
		"source":            text,
		"sourceEvalID":      nullableText,
		"sourcePath":        nullableText,
		"model":             nullableText,
		"agent":             nullableText,
		"promptVariant":     nullableText,
		"observedTimestamp": rpcSchemaRef("Decimal"),
		"startTime":         nullableDecimal,
		"endTime":           nullableDecimal,
		"duration":          nullableDecimal,
		"inputTokens":       nullableDecimal,
		"outputTokens":      nullableDecimal,
		"totalTokens":       nullableDecimal,
		"totalCost":         nullableDouble,
		"costCurrency":      nullableText,
		"caseCount":         integer,
		"resultCount":       integer,
		"repeatCount":       nullableInteger,
		"passedCount":       integer,
		"failedCount":       integer,
		"errorCount":        integer,
		"hasPassRule":       boolean,
		"hasError":          boolean,
		"passRate":          nullableDouble,
		"primaryMetricName": nullableText,
		"primaryMetricMean": nullableDouble,
		"toolCallCount":     integer,
		"hasToolError":      boolean,
		"summaryGrades":     rpcArray(rpcSchemaRef("EvalGrade")),
	}
	schemas["EvalRunSummary"] = rpcRecord(runSummaryFields)
	schemas["EvalRunSummaries"] = rpcArray(rpcSchemaRef("EvalRunSummary"))

	viewRunFields := map[string]any{
		"traceID": nullableText,
		"spanID":  nullableText,
	}
	for k, v := range runSummaryFields {
		viewRunFields[k] = v
	}

	schemas["EvalViewCase"] = rpcRecord(map[string]any{
		"id":            text,
		"sourceCaseID":  nullableText,
		"ordinal":       nullableInteger,
		"name":          nullableText,
		"hasInput":      boolean,
		"inputPreview":  nullableText,
		"metadata":      nullableValue,
		"hasError":      boolean,
		"toolCallCount": integer,
		"hasToolError":  boolean,
		"matched":       boolean,
	})
	schemas["EvalViewResult"] = rpcRecord(map[string]any{
		"id":                text,
		"caseID":            text,
		"sourceResultID":    nullableText,
		"repeatIndex":       nullableInteger,
		"ordinal":           nullableInteger,
		"status":            nullableText,
		"hasError":          boolean,
		"errorMessage":      nullableText,
		"observedTimestamp": nullableDecimal,
		"startTime":         nullableDecimal,
		"endTime":           nullableDecimal,
		"duration":          nullableDecimal,
		"inputTokens":       nullableDecimal,
		"outputTokens":      nullableDecimal,
		"cacheTokens":       nullableDecimal,
		"reasoningTokens":   nullableDecimal,
		"totalTokens":       nullableDecimal,
		"cost":              nullableDouble,
		"costCurrency":      nullableText,
		"traceID":           nullableText,
		"spanID":            nullableText,
		"stepCount":         integer,
		"toolCallCount":     integer,
		"hasToolError":      boolean,
	})
	schemas["EvalViewGrade"] = rpcRecord(map[string]any{
		"id":            text,
		"resultID":      text,
		"caseID":        text,
		"sourceGradeID": nullableText,
		"name":          text,
		"rawName":       nullableText,
		"grader":        nullableText,
		"score":         nullableDouble,
		"passed":        nullableBoolean,
	})
	schemas["EvalViewStep"] = rpcRecord(map[string]any{
		"id":            text,
		"resultID":      text,
		"caseID":        text,
		"ordinal":       nullableInteger,
		"parentStepID":  nullableText,
		"kind":          nullableText,
		"name":          nullableText,
		"status":        nullableText,
		"hasError":      boolean,
		"duration":      nullableDecimal,
		"totalTokens":   nullableDecimal,
		"cost":          nullableDouble,
		"costCurrency":  nullableText,
		"toolCallCount": integer,
	})
	schemas["EvalRunView"] = rpcRecord(map[string]any{
		"run":              rpcRecord(viewRunFields),
		"comparableRunIDs": rpcSchemaRef("StringList"),
		"graders":          rpcSchemaRef("StringList"),
		"cases":            rpcArray(rpcSchemaRef("EvalViewCase")),
		"results":          rpcArray(rpcSchemaRef("EvalViewResult")),
		"grades":           rpcArray(rpcSchemaRef("EvalViewGrade")),
		"steps":            rpcArray(rpcSchemaRef("EvalViewStep")),
	})

	schemas["EvalCaseDetail"] = rpcRecord(map[string]any{
		"case": rpcRecord(map[string]any{
			"id":           text,
			"sourceCaseID": nullableText,
			"ordinal":      nullableInteger,
			"name":         nullableText,
			"input":        nullableValue,
			"target":       nullableValue,
			"metadata":     nullableValue,
		}),
		"runs": rpcArray(rpcRecord(map[string]any{
			"runID":             text,
			"evaluation":        text,
			"name":              text,
			"source":            text,
			"sourceEvalID":      nullableText,
			"sourcePath":        nullableText,
			"model":             nullableText,
			"agent":             nullableText,
			"promptVariant":     nullableText,
			"observedTimestamp": rpcSchemaRef("Decimal"),
			"startTime":         nullableDecimal,
			"endTime":           nullableDecimal,
			"duration":          nullableDecimal,
			"costCurrency":      nullableText,
			"traceID":           nullableText,
			"spanID":            nullableText,
			"config":            nullableValue,
			"metadata":          nullableValue,
			"caseFound":         boolean,
			"caseID":            nullableText,
			"caseOrdinal":       nullableInteger,
			"caseName":          nullableText,
			"hasError":          boolean,
			"toolCallCount":     integer,
			"hasToolError":      boolean,
		})),
		"results": rpcArray(rpcRecord(map[string]any{
			"runID":             text,
			"id":                text,
			"caseID":            text,
			"sourceResultID":    nullableText,
			"repeatIndex":       nullableInteger,
			"ordinal":           nullableInteger,
			"status":            nullableText,
			"hasError":          boolean,
			"errorMessage":      nullableText,
			"observedTimestamp": nullableDecimal,
			"startTime":         nullableDecimal,
			"endTime":           nullableDecimal,
			"duration":          nullableDecimal,
			"inputTokens":       nullableDecimal,
			"outputTokens":      nullableDecimal,
			"cacheTokens":       nullableDecimal,
			"reasoningTokens":   nullableDecimal,
			"totalTokens":       nullableDecimal,
			"cost":              nullableDouble,
			"costCurrency":      nullableText,
			"traceID":           nullableText,
			"spanID":            nullableText,
			"output":            nullableValue,
			"extras":            nullableValue,
			"toolCallCount":     integer,
			"hasToolError":      boolean,
		})),
		"grades": rpcArray(rpcRecord(map[string]any{
			"runID":             text,
			"id":                text,
			"resultID":          text,
			"caseID":            text,
			"sourceGradeID":     nullableText,
			"name":              text,
			"rawName":           nullableText,
			"grader":            nullableText,
			"passed":            nullableBoolean,
			"score":             nullableDouble,
			"explanation":       nullableText,
			"traceID":           nullableText,
			"spanID":            nullableText,
			"observedTimestamp": nullableDecimal,
			"extras":            nullableValue,
		})),
		"steps": rpcArray(rpcRecord(map[string]any{
			"runID":             text,
			"id":                text,
			"resultID":          text,
			"caseID":            text,
			"sourceStepID":      nullableText,
			"ordinal":           nullableInteger,
			"parentStepID":      nullableText,
			"depth":             integer,
			"childCount":        integer,
			"kind":              nullableText,
			"name":              nullableText,
			"status":            nullableText,
			"errorMessage":      nullableText,
			"hasError":          boolean,
			"observedTimestamp": nullableDecimal,
			"startTime":         nullableDecimal,
			"endTime":           nullableDecimal,
			"duration":          nullableDecimal,
			"inputTokens":       nullableDecimal,
			"outputTokens":      nullableDecimal,
			"cacheTokens":       nullableDecimal,
			"reasoningTokens":   nullableDecimal,
			"totalTokens":       nullableDecimal,
			"cost":              nullableDouble,
			"costCurrency":      nullableText,
			"traceID":           nullableText,
			"spanID":            nullableText,
			"toolCallCount":     integer,
		})),
	})

	schemas["EvalStep"] = rpcRecord(map[string]any{
		"id":                text,
		"runID":             text,
		"caseID":            text,
		"resultID":          text,
		"sourceStepID":      nullableText,
		"ordinal":           nullableInteger,
		"parentStepID":      nullableText,
		"kind":              nullableText,
		"name":              nullableText,
		"status":            nullableText,
		"errorMessage":      nullableText,
		"hasError":          boolean,
		"observedTimestamp": nullableDecimal,
		"startTime":         nullableDecimal,
		"endTime":           nullableDecimal,
		"duration":          nullableDecimal,
		"inputTokens":       nullableDecimal,
		"outputTokens":      nullableDecimal,
		"cacheTokens":       nullableDecimal,
		"reasoningTokens":   nullableDecimal,
		"totalTokens":       nullableDecimal,
		"cost":              nullableDouble,
		"costCurrency":      nullableText,
		"traceID":           nullableText,
		"spanID":            nullableText,
		"input":             nullableValue,
		"output":            nullableValue,
		"extras":            nullableValue,
	})

	schemas["EvalStepResult"] = rpcObject(map[string]any{
		"status":     map[string]any{"enum": []string{"found", "notFound", "ambiguous"}},
		"stepID":     text,
		"runID":      nullableText,
		"step":       rpcSchemaRef("EvalStep"),
		"matchCount": integer,
		"summaries":  rpcArray(object),
		"truncated":  boolean,
	}, "status")

	schemas["EvalDeleteResult"] = rpcRecord(map[string]any{
		"deleted": boolean,
	})

	if statsSchema, ok := schemas["Stats"].(map[string]any); ok {
		if props, ok := statsSchema["properties"].(map[string]any); ok {
			props["evals"] = rpcObject(map[string]any{
				"runCount":     integer,
				"caseCount":    integer,
				"resultCount":  integer,
				"errorCount":   integer,
				"lastReceived": nullableDecimal,
			}, "runCount", "caseCount", "resultCount", "errorCount", "lastReceived")
		}
		if req, ok := statsSchema["required"].([]string); ok {
			statsSchema["required"] = append(req, "evals")
		}
	}
}

func evalStatsDescriptionSuffix() string {
	return "\n- Evals: latest run start (or earliest result start, or observedTimestamp)."
}

func evalRPCSpecs() []rpcMethodSpec {
	return []rpcMethodSpec{
		{
			name:        "getEvalAttributeDefinitions",
			result:      "AttributeDefinitions",
			summary:     "List attribute keys, types, and scopes indexed for Evals.",
			description: "Includes attributes recorded across experiments, cases, results, grades, and steps.",
			required:    0,
		},
		{
			name:        "searchEvalRunSummaries",
			result:      "EvalRunSummaries",
			summary:     "Find evaluation runs matching time, dataset, and search criteria.",
			description: "Returns summarized run metrics, pass rates, token and cost totals, and summary grades. Large case inputs, outputs, and step payloads are omitted.",
			required:    0,
		},
		{
			name:        "getEvalRunView",
			result:      "EvalRunView",
			summary:     "UI view: Read the lightweight case, result, and grade tree for one evaluation run.",
			description: "Returns summary metadata, grader columns, comparable run IDs, and case/result rows with per-result stepCount without full case inputs, result outputs, grade explanations, or collapsed steps. Optional query sets matched per case while returning the full run tree. Use getEvalCase and getEvalStep for steps and full detail.",
			required:    1,
		},
		{
			name:        "getEvalCase",
			result:      "EvalCaseDetail",
			summary:     "Read full inputs, targets, results, grades, and step summaries for one test case across one or more runs.",
			description: "caseID accepts either the stored case UUID or an unambiguous sourceCaseID or case name.",
			required:    2,
		},
		{
			name:        "getEvalStep",
			result:      "EvalStepResult",
			summary:     "Read full step inputs, outputs, metadata, and metrics by step ID and optional run ID.",
			description: "Supply runID when known. Over JSON-RPC, an unambiguous stepID resolves to found or lists up to limit matching run summaries under ambiguous.",
			required:    1,
		},
		{
			name:        "deleteEvalRun",
			result:      "EvalDeleteResult",
			summary:     "Delete one stored evaluation run and its search catalogue entries.",
			description: "Removes all recorded chunks for the specified run and prunes orphaned search catalogue entries.",
			required:    1,
		},
		{
			name:        "clearEvals",
			result:      "String",
			summary:     "Delete all retained evaluation runs.",
			description: "Removes all evaluation records, evaluation rejections, and their search catalogue entries.",
			required:    0,
		},
	}
}

func evalRPCParamDescriptor(spec rpcMethodSpec, name string) (map[string]any, string, bool) {
	switch name {
	case "runID":
		return rpcSchemaRef("EntityID"), "Stored evaluation run UUID (32 hex or dashed UUID).", true
	case "runIDs":
		return map[string]any{"type": "array", "minItems": 1, "items": rpcSchemaRef("EntityID")}, "One or more evaluation run UUIDs in display order.", true
	case "caseID":
		return map[string]any{"type": "string", "minLength": 1}, "Test case UUID, or an unambiguous sourceCaseID or case name.", true
	case "stepID":
		return rpcSchemaRef("EntityID"), "Stored step UUID (32 hex or dashed UUID).", true
	case "datasets":
		return rpcArray(map[string]any{"type": "string"}), "Optional exact dataset filter. Matches any listed dataset.", true
	case "limit":
		if spec.name == "getEvalStep" {
			return rpcSchemaRef("IntInput"), "JSON-RPC only: maximum summaries for an ambiguous step ID (1 through 9223372036854775806). Omit or pass null for 25.", true
		}
		return rpcSchemaRef("IntInput"), "Positive int64. Omit or pass null for no limit.", true
	case "sort":
		if spec.name == "searchEvalRunSummaries" {
			return rpcSchemaRef("Sort"), "Sort matching runs before applying limit.", true
		}
	}
	return nil, "", false
}

func appendEvalRPCErrors(spec rpcMethodSpec, paramNames []string, methodErrors []map[string]any) []map[string]any {
	hasParam := func(target string) bool {
		for _, p := range paramNames {
			if p == target {
				return true
			}
		}
		return false
	}
	if hasParam("runID") || hasParam("runIDs") {
		methodErrors = append(methodErrors, map[string]any{"code": rpc.ErrCodeInvalidEvalRunID, "message": "Invalid evaluation run ID"})
	}
	if hasParam("caseID") {
		methodErrors = append(methodErrors, map[string]any{"code": rpc.ErrCodeInvalidEvalCaseID, "message": "Invalid evaluation case ID"})
	}
	if hasParam("stepID") {
		methodErrors = append(methodErrors, map[string]any{"code": rpc.ErrCodeInvalidEvalStepID, "message": "Invalid evaluation step ID"})
	}
	switch spec.name {
	case "searchEvalRunSummaries":
		methodErrors = append(methodErrors, map[string]any{"code": rpc.ErrCodeInvalidQuery, "message": "Invalid query"})
	case "getEvalRunView":
		methodErrors = append(methodErrors,
			map[string]any{"code": rpc.ErrCodeInvalidQuery, "message": "Invalid query"},
			map[string]any{"code": rpc.ErrCodeEvalRunNotFound, "message": "Evaluation run not found"},
		)
	case "getEvalCase":
		methodErrors = append(methodErrors,
			map[string]any{"code": rpc.ErrCodeEvalRunNotFound, "message": "Evaluation run not found"},
			map[string]any{"code": rpc.ErrCodeEvalCaseNotFound, "message": "Evaluation case not found"},
			map[string]any{"code": rpc.ErrCodeAmbiguousEvalCase, "message": "Evaluation case identifier matches multiple cases"},
		)
	}
	return methodErrors
}

func evalRPCExamples(method string) []map[string]any {
	var params []map[string]any
	var result any
	switch method {
	case "getEvalAttributeDefinitions":
		params = []map[string]any{}
		result = []any{}
	case "searchEvalRunSummaries":
		params = []map[string]any{{"name": "startTime", "value": "18446744073709551615"}, {"name": "endTime", "value": "0"}}
		result = []any{}
	case "getEvalStep":
		params = []map[string]any{{"name": "stepID", "value": "00000000-0000-0000-0000-000000000001"}, {"name": "runID", "value": "00000000-0000-0000-0000-000000000002"}}
		result = map[string]any{"status": "notFound", "stepID": "00000000-0000-0000-0000-000000000001", "runID": "00000000-0000-0000-0000-000000000002"}
	default:
		return nil
	}
	return []map[string]any{{"name": "empty-store", "params": params, "result": map[string]any{"name": "result", "value": result}}}
}
