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
		"traceId":           nullableText,
		"spanId":            nullableText,
		"observedTimestamp": nullableDecimal,
		"extras":            nullableValue,
	})

	sourceEnum := map[string]any{"type": "string", "enum": []string{"stored", "computed", "none"}}
	repeatScopeEnum := map[string]any{"type": "string", "enum": []string{"summary", "single", "uniform", "partial", "none"}}

	schemas["EvalTagFacet"] = rpcRecord(map[string]any{
		"tag":   text,
		"count": integer,
	})
	schemas["EvalStoredFacet"] = rpcRecord(map[string]any{
		"key":   text,
		"value": text,
		"count": integer,
	})

	runSummaryFields := map[string]any{
		"id":                  text,
		"evaluation":          text,
		"name":                text,
		"source":              text,
		"sourceEvalID":        nullableText,
		"sourcePath":          nullableText,
		"model":               nullableText,
		"agent":               nullableText,
		"promptVariant":       nullableText,
		"reasoningEffort":     nullableText,
		"observedTimestamp":   rpcSchemaRef("Decimal"),
		"startTime":           nullableDecimal,
		"endTime":             nullableDecimal,
		"duration":            nullableDecimal,
		"storedDuration":      nullableDecimal,
		"computedDuration":    nullableDecimal,
		"durationSource":      sourceEnum,
		"inputTokens":         nullableDecimal,
		"outputTokens":        nullableDecimal,
		"totalTokens":         nullableDecimal,
		"totalCost":           nullableDouble,
		"storedCost":          nullableDouble,
		"computedCost":        nullableDouble,
		"costSource":          sourceEnum,
		"costCurrency":        nullableText,
		"caseCount":           integer,
		"resultCount":         integer,
		"repeatCount":         nullableInteger,
		"minRepeats":          nullableInteger,
		"maxRepeats":          nullableInteger,
		"repeatScope":         repeatScopeEnum,
		"passedCount":         integer,
		"failedCount":         integer,
		"errorCount":          integer,
		"gradedCaseCount":     integer,
		"ungradedCaseCount":   integer,
		"unrunCaseCount":      integer,
		"gradedResultCount":   integer,
		"ungradedResultCount": integer,
		"errorResultCount":    integer,
		"hasPassRule":         boolean,
		"hasError":            boolean,
		"passRate":            nullableDouble,
		"passAt1":             nullableDouble,
		"passPowK":            nullableDouble,
		"passAtK":             nullableDouble,
		"primaryMetricName":   nullableText,
		"primaryMetricMean":   nullableDouble,
		"toolCallCount":       integer,
		"hasToolError":        boolean,
		"summaryGrades":       rpcArray(rpcSchemaRef("EvalGrade")),
		"localTags":           rpcArray(text),
		"localNote":           nullableText,
		"taggedCaseCount":     integer,
		"availableLocalTags":  rpcArray(rpcSchemaRef("EvalTagFacet")),
	}
	schemas["EvalRunSummary"] = rpcRecord(runSummaryFields)
	schemas["EvalRunSummaries"] = rpcArray(rpcSchemaRef("EvalRunSummary"))

	viewRunFields := map[string]any{
		"traceId": nullableText,
		"spanId":  nullableText,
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
		"compareKey":    text,
		"localTags":     rpcArray(text),
		"localNote":     nullableText,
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
		"traceId":           nullableText,
		"spanId":            nullableText,
		"stepCount":         integer,
		"toolCallCount":     integer,
		"hasToolError":      boolean,
		"turnCount":         integer,
		"turnMask":          text,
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
		"turnStepID":    nullableText,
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
		"storedFacets":     rpcArray(rpcSchemaRef("EvalStoredFacet")),
		"localTagFacets":   rpcArray(rpcSchemaRef("EvalTagFacet")),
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
			"compareKey":   text,
			"localTags":    rpcArray(text),
			"localNote":    nullableText,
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
			"traceId":           nullableText,
			"spanId":            nullableText,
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
			"traceId":           nullableText,
			"spanId":            nullableText,
			"output":            nullableValue,
			"extras":            nullableValue,
			"toolCallCount":     integer,
			"hasToolError":      boolean,
			"turnCount":         integer,
			"turnMask":          text,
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
			"traceId":           nullableText,
			"spanId":            nullableText,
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
			"turnStepID":        nullableText,
			"depth":             integer,
			"childCount":        integer,
			"kind":              nullableText,
			"name":              nullableText,
			"status":            nullableText,
			"errorMessage":      nullableText,
			"hasError":          boolean,
			"errorPatternKey":   nullableText,
			"inputPreview":      nullableText,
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
			"traceId":           nullableText,
			"spanId":            nullableText,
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
		"turnStepID":        nullableText,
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
		"traceId":           nullableText,
		"spanId":            nullableText,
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

	schemas["EvalOverviewSummary"] = rpcRecord(map[string]any{
		"runCount":                 integer,
		"modelCount":               integer,
		"distinctCaseCount":        integer,
		"totalResultCount":         integer,
		"partialRepeatRunCount":    integer,
		"ungradedResultCount":      integer,
		"errorResultCount":         integer,
		"storedCostRunCount":       integer,
		"computedCostRunCount":     integer,
		"storedDurationRunCount":   integer,
		"computedDurationRunCount": integer,
		"meanPassAt1":              nullableDouble,
		"meanPassPowK":             nullableDouble,
		"meanPassAtK":              nullableDouble,
		"medianRunCost":            nullableDouble,
		"costCurrency":             nullableText,
		"medianRunDuration":        nullableDecimal,
	})

	schemas["EvalOverviewCase"] = rpcRecord(map[string]any{
		"canonicalCaseKey":  text,
		"sourceCaseID":      nullableText,
		"caseName":          nullableText,
		"minOrdinal":        nullableInteger,
		"runCount":          integer,
		"evaluatedRunCount": integer,
		"passedAllRuns":     integer,
		"passedAnyRuns":     integer,
		"failedAllRuns":     integer,
		"errorRuns":         integer,
		"totalTrials":       integer,
		"passedTrials":      integer,
		"failedTrials":      integer,
		"errorTrials":       integer,
		"ungradedTrials":    integer,
		"passAt1":           nullableDouble,
		"passPowK":          nullableDouble,
		"passAtK":           nullableDouble,
		"meanScore":         nullableDouble,
		"meanCost":          nullableDouble,
		"costCurrency":      nullableText,
		"meanDuration":      nullableDecimal,
		"meanToolCalls":     nullableDouble,
	})

	schemas["EvalDatasetOverview"] = rpcRecord(map[string]any{
		"summary": rpcSchemaRef("EvalOverviewSummary"),
		"cases":   rpcArray(rpcSchemaRef("EvalOverviewCase")),
	})

	schemas["EvalDatasetCaseOutcome"] = rpcRecord(map[string]any{
		"runID":             text,
		"runName":           text,
		"model":             nullableText,
		"agent":             nullableText,
		"promptVariant":     nullableText,
		"caseID":            text,
		"trialCount":        integer,
		"passedTrials":      integer,
		"failedTrials":      integer,
		"errorTrials":       integer,
		"ungradedTrials":    integer,
		"passedAll":         boolean,
		"passedAny":         boolean,
		"meanScore":         nullableDouble,
		"cost":              nullableDouble,
		"costCurrency":      nullableText,
		"duration":          nullableDecimal,
		"toolCallCount":     integer,
		"firstErrorMessage": nullableText,
	})

	schemas["EvalDatasetCaseOutcomes"] = rpcRecord(map[string]any{
		"canonicalCaseKey": text,
		"sourceCaseID":     nullableText,
		"caseName":         nullableText,
		"inputPreview":     nullableText,
		"metadata":         nullableValue,
		"outcomes":         rpcArray(rpcSchemaRef("EvalDatasetCaseOutcome")),
	})

	schemas["EvalToolErrorFacet"] = rpcRecord(map[string]any{
		"kind":            text,
		"name":            text,
		"rawName":         nullableText,
		"stepCount":       integer,
		"resultCount":     integer,
		"caseCount":       integer,
		"runCount":        integer,
		"tracedStepCount": integer,
		"sampleTraceId":   nullableText,
		"sampleSpanId":    nullableText,
	})

	schemas["EvalErrorPatternFacet"] = rpcRecord(map[string]any{
		"patternKey":        text,
		"displayPattern":    text,
		"normalizedPattern": text,
		"sampleMessage":     nullableText,
		"stepCount":         integer,
		"resultCount":       integer,
		"caseCount":         integer,
		"runCount":          integer,
		"tracedStepCount":   integer,
		"sampleTraceId":     nullableText,
		"sampleSpanId":      nullableText,
	})

	schemas["EvalStepErrorMatch"] = rpcRecord(map[string]any{
		"runID":          text,
		"caseID":         text,
		"compareKey":     text,
		"resultID":       text,
		"stepKind":       text,
		"stepName":       text,
		"patternKey":     text,
		"hitCount":       integer,
		"firstStepID":    text,
		"firstStepOrder": integer,
		"firstTraceId":   nullableText,
		"firstSpanId":    nullableText,
	})

	schemas["EvalStepErrorFacets"] = rpcRecord(map[string]any{
		"totalFailingSteps":  integer,
		"totalAffectedCases": integer,
		"toolFacets":         rpcArray(rpcSchemaRef("EvalToolErrorFacet")),
		"errorPatterns":      rpcArray(rpcSchemaRef("EvalErrorPatternFacet")),
		"matches":            rpcArray(rpcSchemaRef("EvalStepErrorMatch")),
	})

	scopeEnum := map[string]any{"type": "string", "enum": []string{"experiment", "case"}}
	schemas["EvalAddTagResult"] = rpcRecord(map[string]any{
		"scopeKind":  scopeEnum,
		"evaluation": text,
		"scopeKey":   text,
		"tags":       rpcArray(text),
		"tag":        text,
		"updatedAt":  integer,
	})
	schemas["EvalRemoveTagResult"] = rpcRecord(map[string]any{
		"scopeKind":  scopeEnum,
		"evaluation": text,
		"scopeKey":   text,
		"tags":       rpcArray(text),
		"updatedAt":  integer,
	})
	schemas["EvalSetNoteResult"] = rpcRecord(map[string]any{
		"scopeKind":  scopeEnum,
		"evaluation": text,
		"scopeKey":   text,
		"note":       text,
		"updatedAt":  integer,
	})
	schemas["EvalTagSummary"] = rpcRecord(map[string]any{
		"tag":        text,
		"scopeKind":  scopeEnum,
		"count":      integer,
		"lastUsedAt": integer,
	})
	schemas["EvalTagListResult"] = rpcRecord(map[string]any{
		"tags": rpcArray(rpcSchemaRef("EvalTagSummary")),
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
			name:        "getEvalDatasetOverview",
			result:      "EvalDatasetOverview",
			summary:     "Read dataset-level reliability rollups, repeat metrics, and hardest cases across matching runs.",
			description: "Aggregates Pass@1, Pass^k, Pass@k, stored vs computed cost and duration sources, and cross-run task failure summaries grouped by canonicalCaseKey.",
			required:    0,
		},
		{
			name:        "getEvalDatasetCaseOutcomes",
			result:      "EvalDatasetCaseOutcomes",
			summary:     "Read per-run trial outcomes for one canonical test case across all matching runs.",
			description: "Supports datasets with more than 64 runs by returning per-run verdict summaries without step trees or full payloads.",
			required:    5,
		},
		{
			name:        "getEvalStepErrorFacets",
			result:      "EvalStepErrorFacets",
			summary:     "Aggregate failing tools and normalized error patterns over scalar step metadata.",
			description: "Reads only eval_step_rows without joining step payloads. Supports run, multi-run compare, and dataset or query scopes, returning ranked failing tools, normalized error pattern buckets, and step matches when runIDs are supplied.",
			required:    0,
		},
		{
			name:        "addEvalTag",
			result:      "EvalAddTagResult",
			summary:     "Attach a normalized local tag to an evaluation run or case.",
			description: "Normalizes internal and surrounding whitespace, lowercases the tag, and stores it in eval_tags keyed by (scopeKind, evaluation, scopeKey).",
			required:    4,
		},
		{
			name:        "removeEvalTag",
			result:      "EvalRemoveTagResult",
			summary:     "Remove a local tag from an evaluation run or case.",
			description: "Deletes the normalized tag from eval_tags for the specified target and returns the remaining sorted tags.",
			required:    4,
		},
		{
			name:        "setEvalNote",
			result:      "EvalSetNoteResult",
			summary:     "Set or clear a short local triage note on an evaluation run or case.",
			description: "Trims surrounding whitespace and enforces a 2000-rune limit. Saving an empty string removes the stored row from eval_notes.",
			required:    4,
		},
		{
			name:        "listEvalTags",
			result:      "EvalTagListResult",
			summary:     "List local evaluation tags and their usage counts.",
			description: "Returns distinct local tags across runs and cases with target counts and last-used timestamps, optionally filtered to one evaluation.",
			required:    0,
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
		if spec.name == "getEvalStepErrorFacets" {
			return map[string]any{"type": "array", "minItems": 0, "maxItems": 64, "items": rpcSchemaRef("EntityID")}, "Optional evaluation run UUIDs (0 to 64) in display order. Omit or pass empty to scope by datasets, time range, and query.", true
		}
		return map[string]any{"type": "array", "minItems": 1, "items": rpcSchemaRef("EntityID")}, "One or more evaluation run UUIDs in display order.", true
	case "caseID":
		return map[string]any{"type": "string", "minLength": 1}, "Test case UUID, or an unambiguous sourceCaseID or case name.", true
	case "stepID":
		return rpcSchemaRef("EntityID"), "Stored step UUID (32 hex or dashed UUID).", true
	case "datasets":
		if spec.name == "getEvalDatasetCaseOutcomes" {
			return map[string]any{"anyOf": []any{rpcArray(map[string]any{"type": "string"}), map[string]any{"type": "null"}}}, "Optional exact dataset filter. Matches any listed dataset.", true
		}
		return rpcArray(map[string]any{"type": "string"}), "Optional exact dataset filter. Matches any listed dataset.", true
	case "minRuns":
		return rpcSchemaRef("IntInput"), "Minimum number of matching runs containing a case (positive int64). Omit or pass null for 1.", true
	case "caseLimit":
		return rpcSchemaRef("IntInput"), "Maximum number of hardest cases to return (positive int64). Omit or pass null for no limit.", true
	case "caseSort":
		return rpcSchemaRef("Sort"), "Sort hardest cases before applying caseLimit.", true
	case "canonicalCaseKey":
		return map[string]any{"type": "string", "minLength": 1}, "Canonical cross-run case key (trimmed sourceCaseID when present, otherwise stored case UUID).", true
	case "limit":
		if spec.name == "getEvalStep" {
			return rpcSchemaRef("IntInput"), "JSON-RPC only: maximum summaries for an ambiguous step ID (1 through 9223372036854775806). Omit or pass null for 25.", true
		}
		if spec.name == "getEvalStepErrorFacets" {
			return map[string]any{"anyOf": []any{
				map[string]any{"type": "integer", "minimum": 1, "maximum": 100},
				map[string]any{"type": "string", "pattern": "^(100|[1-9][0-9]?)$"},
			}}, "Maximum failing tools and error patterns to return (1 through 100). Omit or pass null for 25.", true
		}
		return rpcSchemaRef("IntInput"), "Positive int64. Omit or pass null for no limit.", true
	case "sort":
		if spec.name == "searchEvalRunSummaries" {
			return rpcSchemaRef("Sort"), "Sort matching runs before applying limit.", true
		}
	case "scopeKind":
		return map[string]any{"type": "string", "enum": []string{"experiment", "case"}}, "Annotation target scope kind ('experiment' or 'case').", true
	case "evaluation":
		if spec.name == "listEvalTags" {
			return map[string]any{"type": "string"}, "Optional evaluation name filter. Omit or pass empty string for all evaluations.", true
		}
		return map[string]any{"type": []string{"string", "null"}}, "Evaluation name for 'case' scope (empty string or null for 'experiment' scope).", true
	case "scopeKey":
		return map[string]any{"type": "string", "minLength": 1}, "Experiment UUID for 'experiment' scope, or compareKey for 'case' scope.", true
	case "tag":
		return map[string]any{"type": "string", "minLength": 1, "maxLength": 48}, "Local tag label (normalized to lowercase, 1 to 48 runes, no control characters).", true
	case "note":
		return map[string]any{"type": "string", "maxLength": 2000}, "Short local triage note (up to 2000 runes after trimming). An empty string clears the note.", true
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
	case "getEvalDatasetOverview":
		methodErrors = append(methodErrors,
			map[string]any{"code": rpc.ErrCodeInvalidQuery, "message": "Invalid query"},
		)
	case "getEvalDatasetCaseOutcomes":
		methodErrors = append(methodErrors,
			map[string]any{"code": rpc.ErrCodeInvalidQuery, "message": "Invalid query"},
			map[string]any{"code": rpc.ErrCodeInvalidEvalCaseID, "message": "Invalid evaluation case ID"},
			map[string]any{"code": rpc.ErrCodeEvalCaseNotFound, "message": "Evaluation case not found"},
		)
	case "getEvalStepErrorFacets":
		methodErrors = append(methodErrors,
			map[string]any{"code": rpc.ErrCodeEvalRunNotFound, "message": "Evaluation run not found"},
			map[string]any{"code": rpc.ErrCodeInvalidQuery, "message": "Invalid query"},
		)
	case "addEvalTag", "removeEvalTag":
		methodErrors = append(methodErrors,
			map[string]any{"code": rpc.ErrCodeInvalidEvalAnnotationScope, "message": "Invalid evaluation annotation scope"},
			map[string]any{"code": rpc.ErrCodeInvalidEvalTag, "message": "Invalid evaluation tag"},
			map[string]any{"code": rpc.ErrCodeEvalAnnotationTargetNotFound, "message": "Evaluation annotation target not found"},
		)
	case "setEvalNote":
		methodErrors = append(methodErrors,
			map[string]any{"code": rpc.ErrCodeInvalidEvalAnnotationScope, "message": "Invalid evaluation annotation scope"},
			map[string]any{"code": rpc.ErrCodeEvalNoteTooLong, "message": "Evaluation note exceeds maximum length"},
			map[string]any{"code": rpc.ErrCodeEvalAnnotationTargetNotFound, "message": "Evaluation annotation target not found"},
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
	case "getEvalDatasetOverview":
		params = []map[string]any{{"name": "startTime", "value": "18446744073709551615"}, {"name": "endTime", "value": "0"}}
		result = map[string]any{
			"summary": map[string]any{
				"runCount":                 0,
				"modelCount":               0,
				"distinctCaseCount":        0,
				"totalResultCount":         0,
				"partialRepeatRunCount":    0,
				"ungradedResultCount":      0,
				"errorResultCount":         0,
				"storedCostRunCount":       0,
				"computedCostRunCount":     0,
				"storedDurationRunCount":   0,
				"computedDurationRunCount": 0,
				"meanPassAt1":              nil,
				"meanPassPowK":             nil,
				"meanPassAtK":              nil,
				"medianRunCost":            nil,
				"costCurrency":             nil,
				"medianRunDuration":        nil,
			},
			"cases": []any{},
		}
	case "getEvalStepErrorFacets":
		params = []map[string]any{
			{"name": "runIDs", "value": nil},
			{"name": "datasets", "value": nil},
			{"name": "startTime", "value": "18446744073709551615"},
			{"name": "endTime", "value": "0"},
		}
		result = map[string]any{
			"totalFailingSteps":  0,
			"totalAffectedCases": 0,
			"toolFacets":         []any{},
			"errorPatterns":      []any{},
			"matches":            []any{},
		}
	case "listEvalTags":
		params = []map[string]any{}
		result = map[string]any{
			"tags": []any{},
		}
	default:
		return nil
	}
	return []map[string]any{{"name": "empty-store", "params": params, "result": map[string]any{"name": "result", "value": result}}}
}
