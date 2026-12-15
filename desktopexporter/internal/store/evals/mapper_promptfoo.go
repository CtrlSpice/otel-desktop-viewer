//go:build evals

package evals

import (
	"errors"
	"fmt"
	"math"
	"strings"
)

type promptfooGroupKey struct {
	model         string
	promptVariant string
}

type promptfooPromptMeta struct {
	raw           string
	label         string
	id            string
	provider      string
	summaryGrades []GradeInput
	inputTokens   *uint64
	outputTokens  *uint64
	totalTokens   *uint64
	cost          *float64
}

// MapPromptfooDocument maps a parsed Promptfoo JSON export (v2 or v3) into ExperimentBatches.
func MapPromptfooDocument(doc Value, fileStem string, sourcePath *string, observedNanos uint64) ([]ExperimentBatch, error) {
	if doc.Kind() != KindMap {
		return nil, fmt.Errorf("%w: Promptfoo JSON root must be an object", ErrInvalidContainer)
	}

	evalID := CleanOptionalID(OptString(doc.Field("evalId", "id")))
	config := doc.Field("config")
	promptsVal := doc.Field("prompts")
	resultsContainer := doc.Field("results")

	var summaryObj Value
	var resultItems []Value
	hasResultItems := false

	if resultsContainer.Kind() == KindMap {
		summaryObj = resultsContainer
		if !promptsVal.IsRecorded() {
			promptsVal = resultsContainer.Field("prompts")
		}
		if arr, ok := resultsContainer.Field("results").AsArray(); ok {
			resultItems = arr
			hasResultItems = true
		} else if tableRows := extractPromptfooLegacyTableRows(resultsContainer.Field("table")); len(tableRows) > 0 {
			resultItems = tableRows
			hasResultItems = true
		}
	} else if arr, ok := resultsContainer.AsArray(); ok {
		summaryObj = doc
		resultItems = arr
		hasResultItems = true
	} else if tableRows := extractPromptfooLegacyTableRows(doc.Field("table")); len(tableRows) > 0 {
		summaryObj = doc
		resultItems = tableRows
		hasResultItems = true
	} else if resultsContainer.Kind() == KindNull {
		summaryObj = doc
	} else {
		return nil, fmt.Errorf("%w: missing Promptfoo results payload", ErrInvalidContainer)
	}

	evaluation := extractPromptfooEvaluation(doc, config, summaryObj, fileStem, evalID)
	createdNanos := ParseTimestampNanos(firstRecorded(
		doc.NonNullField("createdAt", "timestamp"),
		summaryObj.NonNullField("timestamp", "createdAt"),
	))
	obs := observedNanos
	if createdNanos != nil && *createdNanos > 0 {
		obs = *createdNanos
	}

	promptMetas := parsePromptfooPrompts(promptsVal)
	plannedCases := extractPromptfooPlannedCases(config)
	metaVal := extractPromptfooMetadata(doc, summaryObj)

	if !hasResultItems || len(resultItems) == 0 {
		return buildPromptfooHeaderOnlyBatches(
			evaluation, evalID, sourcePath, config, metaVal, obs, createdNanos, promptMetas, plannedCases,
		), nil
	}

	var order []promptfooGroupKey
	grouped := map[promptfooGroupKey][]ResultInput{}
	for idx, rawRow := range resultItems {
		key, resInput := mapPromptfooResultRow(rawRow, uint64(idx), promptMetas, obs)
		if _, exists := grouped[key]; !exists {
			order = append(order, key)
		}
		grouped[key] = append(grouped[key], resInput)
	}

	return buildPromptfooGroupedBatches(
		evaluation, evalID, sourcePath, config, metaVal, obs, createdNanos, promptMetas, plannedCases, order, grouped,
	), nil
}

func matchPromptfooMeta(row Value, promptIdx *uint64, promptMetas []promptfooPromptMeta) *promptfooPromptMeta {
	if promptIdx != nil && *promptIdx < uint64(len(promptMetas)) {
		return &promptMetas[int(*promptIdx)]
	}
	if pID := OptString(row.Field("promptId", "prompt_id")); pID != nil {
		for i := range promptMetas {
			if promptMetas[i].id == *pID || promptMetas[i].label == *pID {
				return &promptMetas[i]
			}
		}
	}
	return nil
}

func extractPromptfooRowGroupKey(row Value, promptMetas []promptfooPromptMeta) promptfooGroupKey {
	if row.Kind() != KindMap {
		return promptfooGroupKey{}
	}
	promptIdx := OptUint64(row.Field("promptIdx", "prompt_idx"))
	matchedMeta := matchPromptfooMeta(row, promptIdx, promptMetas)
	model := extractPromptfooProviderLabel(row.Field("provider"))
	if model == "" && matchedMeta != nil {
		model = matchedMeta.provider
	}
	promptVariant := extractPromptfooVariantLabel(row.Field("prompt"), row.Field("promptId", "prompt_id"), promptIdx, matchedMeta)
	return promptfooGroupKey{model: model, promptVariant: promptVariant}
}

func mapPromptfooResultRow(row Value, defaultOrdinal uint64, promptMetas []promptfooPromptMeta, defaultObs uint64) (promptfooGroupKey, ResultInput) {
	if row.Kind() != KindMap {
		return promptfooGroupKey{}, ResultInput{
			Ordinal:  &defaultOrdinal,
			RowError: errors.New("Promptfoo result row must be an object"),
		}
	}

	promptIdx := OptUint64(row.Field("promptIdx", "prompt_idx"))
	matchedMeta := matchPromptfooMeta(row, promptIdx, promptMetas)

	model := extractPromptfooProviderLabel(row.Field("provider"))
	if model == "" && matchedMeta != nil {
		model = matchedMeta.provider
	}

	promptVariant := extractPromptfooVariantLabel(row.Field("prompt"), row.Field("promptId", "prompt_id"), promptIdx, matchedMeta)
	groupKey := promptfooGroupKey{model: model, promptVariant: promptVariant}

	testCase := row.Field("testCase", "test", "test_case")
	vars := firstRecorded(row.NonNullField("vars"), testCase.NonNullField("vars"))
	promptField := row.Field("prompt")
	inputVal := vars
	if !inputVal.IsRecorded() {
		if promptField.Kind() == KindMap {
			inputVal = firstRecorded(promptField.NonNullField("raw", "label"))
		} else if promptField.IsRecorded() && promptField.Kind() != KindNull {
			inputVal = promptField
		}
	}

	targetVal := extractPromptfooExpectedTarget(testCase)
	caseIDStr := firstString(
		testCase.Field("metadata").Field("id", "case_id", "task_id"),
		testCase.Field("id"),
	)
	testOrd := OptUint64(row.Field("testIdx", "test_idx"))
	if testOrd == nil {
		ordCopy := defaultOrdinal
		testOrd = &ordCopy
	}
	var caseOrdinal *uint64
	if caseIDStr == nil {
		caseOrdinal = testOrd
	}
	caseName := OptString(testCase.Field("description", "name"))
	caseMeta := testCase.NonNullField("metadata", "options")

	caseInput := CaseInput{
		SourceCaseID: CleanOptionalID(caseIDStr),
		Ordinal:      caseOrdinal,
		Name:         caseName,
		Input:        inputVal,
		Target:       targetVal,
		Metadata:     caseMeta,
	}

	sourceResultID := CleanOptionalID(OptString(row.Field("id")))
	resp := row.Field("response")
	var outputVal Value
	if resp.Kind() == KindMap {
		outputVal = firstRecorded(resp.NonNullField("output", "text", "content"))
	} else if resp.IsRecorded() && resp.Kind() != KindNull {
		outputVal = resp
	}
	if !outputVal.IsRecorded() {
		outputVal = row.NonNullField("output")
	}

	dur := ParseMillisToNanos(firstRecorded(
		row.NonNullField("latencyMs", "latency_ms"),
		resp.NonNullField("latencyMs", "latency_ms"),
	))

	tokUsage := firstRecorded(
		resp.NonNullField("tokenUsage", "token_usage"),
		row.NonNullField("tokenUsage", "token_usage"),
	)
	inTok := OptUint64(tokUsage.Field("prompt", "input", "promptTokens", "input_tokens"))
	outTok := OptUint64(tokUsage.Field("completion", "output", "completionTokens", "output_tokens"))
	totTok := OptUint64(tokUsage.Field("total", "totalTokens", "total_tokens"))

	cost := OptFloat64(firstRecorded(row.NonNullField("cost"), resp.NonNullField("cost")))
	var costCurrency *string
	if cost != nil {
		costCurrency = OptString(row.Field("costCurrency", "cost_currency", "currency"))
		if costCurrency == nil {
			usd := "USD"
			costCurrency = &usd
		}
	}

	errMsg := firstString(row.Field("error"), resp.Field("error"))
	success := OptBool(row.Field("success"))
	failureReason, hasFailureReason := row.Field("failureReason", "failure_reason").AsInt64()
	isAssertionFailure := hasFailureReason && failureReason == 1

	// In Promptfoo, ResultFailureReason.ERROR == 2, whereas ASSERT == 1 is an assertion failure.
	var status *string
	if hasFailureReason && failureReason == 2 {
		st := "error"
		status = &st
	} else if isAssertionFailure {
		st := "failed"
		status = &st
	} else if errMsg != nil && (success == nil || !*success) {
		st := "error"
		status = &st
	} else if success != nil {
		if *success {
			st := "passed"
			status = &st
		} else {
			st := "failed"
			status = &st
		}
	} else {
		st := "completed"
		status = &st
	}

	grades := extractPromptfooGrades(row)
	steps := extractPromptfooSteps(resp, row)

	rowMeta := row.Field("metadata")
	respMeta := resp.Field("metadata")
	traceID := firstString(
		row.Field("traceId", "trace_id"),
		rowMeta.Field("traceId", "trace_id"),
		respMeta.Field("traceId", "trace_id"),
	)
	spanHex, spanNum := extractSpanLink(firstRecorded(
		row.NonNullField("spanId", "span_id"),
		rowMeta.NonNullField("spanId", "span_id"),
		respMeta.NonNullField("spanId", "span_id"),
	))
	if traceID == nil {
		if tp := firstString(rowMeta.Field("traceparent"), respMeta.Field("traceparent")); tp != nil {
			tID, sID := parseW3CTraceparent(*tp)
			traceID = tID
			if spanHex == nil && spanNum == nil {
				spanHex = sID
			}
		}
	}

	obsPtr := ParseTimestampNanos(row.Field("createdAt", "timestamp"))
	if obsPtr == nil && defaultObs > 0 {
		o := defaultObs
		obsPtr = &o
	}

	extrasMap := map[string]Value{}
	if rowMeta.IsRecorded() && rowMeta.Kind() != KindNull {
		extrasMap["metadata"] = rowMeta
	}
	if cached := tokUsage.NonNullField("cached", "numRequests"); cached.IsRecorded() {
		extrasMap["token_usage_details"] = tokUsage
	}
	if guardrails := resp.NonNullField("guardrails"); guardrails.IsRecorded() {
		extrasMap["guardrails"] = guardrails
	}
	// Preserve assertion mismatch text without populating ErrorMessage so isResultErrorSQL stays false.
	if isAssertionFailure && errMsg != nil {
		placedInGrade := false
		if len(grades) > 0 && grades[0].Name != nil && *grades[0].Name == "overall" && grades[0].Explanation == nil {
			exp := *errMsg
			grades[0].Explanation = &exp
			placedInGrade = true
		}
		if !placedInGrade && (len(grades) == 0 || grades[0].Explanation == nil || *grades[0].Explanation != *errMsg) {
			extrasMap["assertion_error"] = StringValue(*errMsg)
		}
		errMsg = nil
	}
	var extras Value
	if len(extrasMap) > 0 {
		extras = MapValue(extrasMap)
	}

	return groupKey, ResultInput{
		Case:              caseInput,
		SourceResultID:    sourceResultID,
		Ordinal:           testOrd,
		Status:            status,
		ErrorMessage:      errMsg,
		Output:            outputVal,
		ObservedTimestamp: obsPtr,
		Duration:          dur,
		InputTokens:       inTok,
		OutputTokens:      outTok,
		TotalTokens:       totTok,
		Cost:              cost,
		CostCurrency:      costCurrency,
		TraceID:           traceID,
		SpanIDHex:         spanHex,
		SpanID:            spanNum,
		Extras:            extras,
		Grades:            grades,
		Steps:             steps,
	}
}

func extractPromptfooGrades(row Value) []GradeInput {
	var grades []GradeInput
	grading := row.Field("gradingResult", "grading_result")
	topScore := OptFloat64(firstRecorded(grading.NonNullField("score"), row.NonNullField("score")))
	topPass := OptBool(firstRecorded(grading.NonNullField("pass"), row.NonNullField("success")))
	topReason := OptString(grading.Field("reason"))

	if grading.Kind() == KindMap || topScore != nil || topPass != nil {
		name := "overall"
		grader := OptString(grading.Field("assertion").Field("type"))
		var extras Value
		if grading.Kind() == KindMap {
			if tok := grading.NonNullField("tokensUsed"); tok.IsRecorded() {
				extras = MapValue(map[string]Value{"tokensUsed": tok})
			}
		}
		grades = append(grades, GradeInput{
			Name:        &name,
			Grader:      grader,
			Passed:      topPass,
			Score:       topScore,
			Explanation: topReason,
			Extras:      extras,
		})
	}

	emittedMetric := map[string]bool{}
	if comps, ok := grading.Field("componentResults").AsArray(); ok {
		for idx, comp := range comps {
			assertion := comp.Field("assertion")
			grader := OptString(assertion.Field("type"))
			metricName := OptString(assertion.Field("metric"))
			if metricName == nil {
				if grader != nil {
					metricName = grader
				} else {
					fallback := fmt.Sprintf("assertion_%d", idx+1)
					metricName = &fallback
				}
			} else {
				emittedMetric[*metricName] = true
			}
			grades = append(grades, GradeInput{
				Name:        metricName,
				Grader:      grader,
				Passed:      OptBool(comp.Field("pass")),
				Score:       OptFloat64(comp.Field("score")),
				Explanation: OptString(comp.Field("reason")),
			})
		}
	}

	if named, ok := firstRecorded(row.NonNullField("namedScores", "named_scores"), grading.NonNullField("namedScores")).AsMap(); ok {
		for _, k := range sortedMapKeys(named) {
			if emittedMetric[k] {
				continue
			}
			if s := OptFloat64(named[k]); s != nil {
				name := k
				grades = append(grades, GradeInput{
					Name:  &name,
					Score: s,
				})
			}
		}
	}
	return grades
}

func extractPromptfooSteps(resp, row Value) []StepInput {
	rawCalls, hasCalls := firstRecorded(resp.Field("toolCalls", "tool_calls", "functionCall"), row.Field("toolCalls", "tool_calls")).AsArray()
	if hasCalls && len(rawCalls) > 0 {
		steps := make([]StepInput, 0, len(rawCalls))
		for i, tc := range rawCalls {
			ord := uint64(i)
			kind := "tool"
			fn := tc.Field("function")
			name := firstString(tc.Field("name"), fn.Field("name"))
			args := firstRecorded(tc.NonNullField("arguments", "args", "input"), fn.NonNullField("arguments"))
			out := tc.NonNullField("output", "result")
			id := CleanOptionalID(OptString(tc.Field("id", "tool_call_id")))
			parentID := CleanOptionalID(OptString(tc.Field("parent_step_id", "parentStepID", "parent_id", "parentId")))
			turnID := CleanOptionalID(OptString(tc.Field("turn_step_id", "turnStepID", "model_step_id", "modelStepID")))
			steps = append(steps, StepInput{
				SourceStepID: id,
				ParentStepID: parentID,
				TurnStepID:   turnID,
				Ordinal:      &ord,
				Kind:         &kind,
				Name:         name,
				Input:        args,
				Output:       out,
			})
		}
		return steps
	}

	turnsVal := firstRecorded(
		resp.NonNullField("turns", "messages"),
		row.NonNullField("turns", "messages"),
		row.Field("metadata").NonNullField("turns", "messages"),
	)
	turns, hasTurns := turnsVal.AsArray()
	if !hasTurns || len(turns) == 0 {
		return nil
	}

	hasAssistantToolCalls := false
	toolOutputs := map[string]Value{}
	toolErrors := map[string]*string{}
	for _, msg := range turns {
		if msg.Kind() != KindMap {
			continue
		}
		role := strings.ToLower(derefTrim(OptString(msg.Field("role", "source"))))
		if role == "tool" {
			if callID := CleanOptionalID(OptString(msg.Field("tool_call_id", "toolCallId", "id"))); callID != nil {
				if out := msg.NonNullField("content", "output", "result"); out.IsRecorded() {
					toolOutputs[*callID] = out
				}
				if errMsg := OptString(msg.Field("error")); errMsg != nil {
					toolErrors[*callID] = errMsg
				}
			}
			continue
		}
		if role == "assistant" || role == "model" || (role == "" && msg.Field("toolCalls", "tool_calls").IsRecorded()) {
			if tcs, ok := msg.Field("toolCalls", "tool_calls").AsArray(); ok && len(tcs) > 0 {
				hasAssistantToolCalls = true
			}
		}
	}
	if !hasAssistantToolCalls {
		return nil
	}

	var steps []StepInput
	var ord uint64
	for turnIdx, msg := range turns {
		if msg.Kind() != KindMap {
			continue
		}
		role := strings.ToLower(derefTrim(OptString(msg.Field("role", "source"))))
		if role == "user" || role == "system" || role == "tool" {
			continue
		}
		tcs, hasTC := msg.Field("toolCalls", "tool_calls").AsArray()
		content := msg.NonNullField("content", "output", "text", "message")
		if !content.IsRecorded() && (!hasTC || len(tcs) == 0) {
			continue
		}

		modelOrd := ord
		ord++
		modelKind := "model"
		modelLocalKey := fmt.Sprintf("promptfoo:turn:%d", turnIdx)
		msgParent := CleanOptionalID(OptString(msg.Field("parent_step_id", "parentStepID", "parent_id", "parentId")))
		modelName := OptString(msg.Field("model"))
		if modelName == nil {
			modelName = optNonEmpty(extractPromptfooProviderLabel(row.Field("provider")))
		}
		steps = append(steps, StepInput{
			SourceStepID: CleanOptionalID(OptString(msg.Field("source_step_id", "step_id", "id"))),
			ParentStepID: msgParent,
			Ordinal:      &modelOrd,
			Kind:         &modelKind,
			Name:         modelName,
			Output:       content,
			localKey:     modelLocalKey,
		})

		for _, tc := range tcs {
			toolOrd := ord
			ord++
			toolKind := "tool"
			fn := tc.Field("function")
			name := firstString(tc.Field("name"), fn.Field("name"))
			args := firstRecorded(tc.NonNullField("arguments", "args", "input"), fn.NonNullField("arguments"))
			out := tc.NonNullField("output", "result")
			callID := CleanOptionalID(OptString(tc.Field("id", "tool_call_id")))
			var errMsg, status *string
			if callID != nil {
				if !out.IsRecorded() {
					out = toolOutputs[*callID]
				}
				errMsg = toolErrors[*callID]
			}
			if errMsg != nil {
				st := "error"
				status = &st
			} else if out.IsRecorded() {
				st := "ok"
				status = &st
			}
			explicitParent := CleanOptionalID(OptString(tc.Field("parent_step_id", "parentStepID", "parent_id", "parentId")))
			if explicitParent == nil {
				explicitParent = msgParent
			}
			explicitTurn := CleanOptionalID(OptString(tc.Field("turn_step_id", "turnStepID", "model_step_id", "modelStepID")))
			turnLocalKey := ""
			if explicitTurn == nil {
				turnLocalKey = modelLocalKey
			}
			steps = append(steps, StepInput{
				SourceStepID: callID,
				ParentStepID: explicitParent,
				TurnStepID:   explicitTurn,
				Ordinal:      &toolOrd,
				Kind:         &toolKind,
				Name:         name,
				Status:       status,
				ErrorMessage: errMsg,
				Input:        args,
				Output:       out,
				turnLocalKey: turnLocalKey,
			})
		}
	}
	return steps
}

func extractPromptfooEvaluation(doc, config, summary Value, fileStem string, evalID *string) string {
	for _, candidate := range []Value{
		doc.Field("description"),
		config.Field("description"),
		summary.Field("description"),
	} {
		if s := OptString(candidate); s != nil {
			return *s
		}
	}
	if strings.TrimSpace(fileStem) != "" {
		return strings.TrimSpace(fileStem)
	}
	if evalID != nil {
		return *evalID
	}
	return "promptfoo"
}

func extractPromptfooProviderLabel(provider Value) string {
	if s := OptString(provider); s != nil {
		return *s
	}
	if provider.Kind() == KindMap {
		if s := firstString(provider.Field("label"), provider.Field("id")); s != nil {
			return *s
		}
	}
	return ""
}

func extractPromptfooVariantLabel(promptVal, promptIDVal Value, promptIdx *uint64, meta *promptfooPromptMeta) string {
	if promptVal.Kind() == KindMap {
		if s := firstString(promptVal.Field("label"), promptVal.Field("id")); s != nil {
			return *s
		}
	}
	if meta != nil && meta.label != "" {
		return meta.label
	}
	if s := OptString(promptIDVal); s != nil {
		return *s
	}
	if meta != nil && meta.id != "" {
		return meta.id
	}
	if promptIdx != nil && *promptIdx > 0 {
		return fmt.Sprintf("prompt_%d", *promptIdx)
	}
	return ""
}

func extractPromptfooExpectedTarget(testCase Value) Value {
	if testCase.Kind() != KindMap {
		return Unrecorded()
	}
	if exp := testCase.NonNullField("expected", "target"); exp.IsRecorded() {
		return exp
	}
	assertArr, ok := testCase.Field("assert").AsArray()
	if !ok || len(assertArr) == 0 {
		return Unrecorded()
	}
	if len(assertArr) == 1 {
		if val := assertArr[0].NonNullField("value"); val.IsRecorded() {
			return val
		}
	}
	return testCase.Field("assert")
}

func parsePromptfooPrompts(promptsVal Value) []promptfooPromptMeta {
	arr, ok := promptsVal.AsArray()
	if !ok {
		return nil
	}
	out := make([]promptfooPromptMeta, 0, len(arr))
	for _, p := range arr {
		pm := promptfooPromptMeta{
			raw:      derefTrim(OptString(p.Field("raw"))),
			label:    derefTrim(OptString(p.Field("label", "display"))),
			id:       derefTrim(OptString(p.Field("id"))),
			provider: derefTrim(OptString(p.Field("provider"))),
		}
		metrics := p.Field("metrics")
		if metrics.Kind() == KindMap {
			tok := metrics.Field("tokenUsage")
			pm.inputTokens = OptUint64(tok.Field("prompt", "input"))
			pm.outputTokens = OptUint64(tok.Field("completion", "output"))
			pm.totalTokens = OptUint64(tok.Field("total"))
			pm.cost = OptFloat64(metrics.Field("cost", "totalCost"))

			if score := OptFloat64(metrics.Field("score")); score != nil && !math.IsNaN(*score) && !math.IsInf(*score, 0) {
				name := "score"
				pm.summaryGrades = append(pm.summaryGrades, GradeInput{Name: &name, Score: score})
			}
			if named, ok := metrics.Field("namedScores").AsMap(); ok {
				for _, k := range sortedMapKeys(named) {
					if s := OptFloat64(named[k]); s != nil && !math.IsNaN(*s) && !math.IsInf(*s, 0) {
						name := k
						pm.summaryGrades = append(pm.summaryGrades, GradeInput{Name: &name, Score: s})
					}
				}
			}
		}
		out = append(out, pm)
	}
	return out
}

func extractPromptfooPlannedCases(config Value) []CaseInput {
	tests, ok := config.Field("tests").AsArray()
	if !ok || len(tests) == 0 {
		return nil
	}
	cases := make([]CaseInput, 0, len(tests))
	for i, tc := range tests {
		if tc.Kind() != KindMap {
			continue
		}
		ord := uint64(i)
		caseID := firstString(tc.Field("metadata").Field("id", "case_id"), tc.Field("id"))
		var caseOrd *uint64
		if caseID == nil {
			caseOrd = &ord
		}
		cases = append(cases, CaseInput{
			SourceCaseID: CleanOptionalID(caseID),
			Ordinal:      caseOrd,
			Name:         OptString(tc.Field("description", "name")),
			Input:        tc.NonNullField("vars"),
			Target:       extractPromptfooExpectedTarget(tc),
			Metadata:     tc.NonNullField("metadata"),
		})
	}
	return cases
}

func extractPromptfooMetadata(doc, summary Value) Value {
	m := map[string]Value{}
	if v := doc.NonNullField("metadata", "author", "version"); v.IsRecorded() {
		m["document"] = v
	}
	if st := summary.NonNullField("stats"); st.IsRecorded() {
		m["stats"] = st
	}
	if v := summary.NonNullField("version"); v.IsRecorded() {
		m["schema_version"] = v
	}
	if len(m) == 0 {
		return Unrecorded()
	}
	return MapValue(m)
}

func extractPromptfooLegacyTableRows(tableVal Value) []Value {
	if tableVal.Kind() != KindMap {
		return nil
	}
	head := tableVal.Field("head")
	prompts, _ := head.Field("prompts").AsArray()
	varNames, _ := head.Field("vars").AsArray()
	body, ok := tableVal.Field("body").AsArray()
	if !ok || len(body) == 0 {
		return nil
	}
	var out []Value
	for testIdx, bodyRow := range body {
		outputs, ok := bodyRow.Field("outputs").AsArray()
		if !ok {
			continue
		}
		varsMap := map[string]Value{}
		if varVals, hasVars := bodyRow.Field("vars").AsArray(); hasVars {
			for vIdx, vv := range varVals {
				key := fmt.Sprintf("var_%d", vIdx)
				if vIdx < len(varNames) {
					if vn := OptString(varNames[vIdx]); vn != nil {
						key = *vn
					}
				}
				varsMap[key] = vv
			}
		}
		for pIdx, cell := range outputs {
			if cell.Kind() != KindMap {
				continue
			}
			rowMap := mustAsMap(cell)
			rowMap["testIdx"] = Int64Value(int64(testIdx))
			rowMap["promptIdx"] = Int64Value(int64(pIdx))
			if len(varsMap) > 0 && !cell.Field("vars").IsRecorded() {
				rowMap["vars"] = MapValue(varsMap)
			}
			if tc := bodyRow.NonNullField("test"); tc.IsRecorded() && !cell.Field("testCase").IsRecorded() {
				rowMap["testCase"] = tc
			}
			if pIdx < len(prompts) {
				p := prompts[pIdx]
				if !cell.Field("provider").IsRecorded() {
					if prov := p.NonNullField("provider"); prov.IsRecorded() {
						rowMap["provider"] = prov
					}
				}
				if !cell.Field("prompt").IsRecorded() {
					rowMap["prompt"] = p
				}
			}
			if !cell.Field("response").IsRecorded() {
				if text := cell.NonNullField("text"); text.IsRecorded() {
					rowMap["response"] = MapValue(map[string]Value{"output": text})
				}
			}
			if !cell.Field("success").IsRecorded() {
				if pass := cell.NonNullField("pass"); pass.IsRecorded() {
					rowMap["success"] = pass
				}
			}
			out = append(out, MapValue(rowMap))
		}
	}
	return out
}

func buildPromptfooHeaderOnlyBatches(
	evaluation string,
	evalID *string,
	sourcePath *string,
	config, meta Value,
	obs uint64,
	createdNanos *uint64,
	promptMetas []promptfooPromptMeta,
	plannedCases []CaseInput,
) []ExperimentBatch {
	if len(promptMetas) == 0 {
		return []ExperimentBatch{{
			Evaluation:        evaluation,
			Name:              evaluation,
			Source:            "promptfoo",
			SourceEvalID:      evalID,
			SourcePath:        sourcePath,
			Config:            config,
			Metadata:          meta,
			ObservedTimestamp: obs,
			StartTime:         createdNanos,
			Cases:             plannedCases,
		}}
	}
	multi := len(promptMetas) > 1
	batches := make([]ExperimentBatch, 0, len(promptMetas))
	for _, pm := range promptMetas {
		variant := pm.label
		if variant == "" {
			variant = pm.id
		}
		key := promptfooGroupKey{model: pm.provider, promptVariant: variant}
		expName := evaluation
		if suffix := formatPromptfooGroupSuffix(key, multi); suffix != "" {
			expName = evaluation + " (" + suffix + ")"
		}
		batch := ExperimentBatch{
			Evaluation:        evaluation,
			Name:              expName,
			Source:            "promptfoo",
			SourceEvalID:      evalID,
			SourcePath:        sourcePath,
			Model:             optNonEmpty(pm.provider),
			PromptVariant:     optNonEmpty(variant),
			Config:            config,
			Metadata:          meta,
			ObservedTimestamp: obs,
			StartTime:         createdNanos,
			Cases:             plannedCases,
			SummaryGrades:     pm.summaryGrades,
			InputTokens:       pm.inputTokens,
			OutputTokens:      pm.outputTokens,
			TotalTokens:       pm.totalTokens,
		}
		if pm.cost != nil {
			usd := "USD"
			batch.Cost = pm.cost
			batch.CostCurrency = &usd
		}
		batches = append(batches, batch)
	}
	return batches
}

func buildPromptfooGroupedBatches(
	evaluation string,
	evalID *string,
	sourcePath *string,
	config, meta Value,
	obs uint64,
	createdNanos *uint64,
	promptMetas []promptfooPromptMeta,
	plannedCases []CaseInput,
	order []promptfooGroupKey,
	grouped map[promptfooGroupKey][]ResultInput,
) []ExperimentBatch {
	providers := map[string]bool{}
	for _, key := range order {
		if key.model != "" {
			providers[key.model] = true
		}
	}
	distinctProviders := len(providers)

	multi := len(order) > 1
	batches := make([]ExperimentBatch, 0, len(order))
	for _, key := range order {
		expName := evaluation
		if suffix := formatPromptfooGroupSuffix(key, multi); suffix != "" {
			expName = evaluation + " (" + suffix + ")"
		}
		batch := ExperimentBatch{
			Evaluation:        evaluation,
			Name:              expName,
			Source:            "promptfoo",
			SourceEvalID:      evalID,
			SourcePath:        sourcePath,
			Model:             optNonEmpty(key.model),
			PromptVariant:     optNonEmpty(key.promptVariant),
			Config:            config,
			Metadata:          meta,
			ObservedTimestamp: obs,
			StartTime:         createdNanos,
			Cases:             plannedCases,
			Results:           grouped[key],
		}
		applyPromptfooMetaToHeader(&batch, key, promptMetas, distinctProviders)
		batches = append(batches, batch)
	}
	return batches
}

func promptfooVariantMatches(pm promptfooPromptMeta, variant string) bool {
	if pm.label != "" && pm.label == variant {
		return true
	}
	if pm.id != "" && pm.id == variant {
		return true
	}
	return pm.label == "" && pm.id == "" && variant == ""
}

func applyMatchedPromptfooMeta(batch *ExperimentBatch, pm promptfooPromptMeta) {
	if len(pm.summaryGrades) > 0 {
		batch.SummaryGrades = pm.summaryGrades
	}
	batch.InputTokens = pm.inputTokens
	batch.OutputTokens = pm.outputTokens
	batch.TotalTokens = pm.totalTokens
	if pm.cost != nil && !math.IsNaN(*pm.cost) && !math.IsInf(*pm.cost, 0) {
		usd := "USD"
		batch.Cost = pm.cost
		batch.CostCurrency = &usd
	}
}

func applyPromptfooMetaToHeader(batch *ExperimentBatch, key promptfooGroupKey, promptMetas []promptfooPromptMeta, distinctProviders int) {
	// First prefer an explicit provider match.
	for _, pm := range promptMetas {
		if pm.provider != "" && pm.provider == key.model && promptfooVariantMatches(pm, key.promptVariant) {
			applyMatchedPromptfooMeta(batch, pm)
			return
		}
	}
	// Only attach provider-agnostic prompt totals when the run does not span multiple providers.
	if distinctProviders > 1 {
		return
	}
	for _, pm := range promptMetas {
		if pm.provider == "" && promptfooVariantMatches(pm, key.promptVariant) {
			applyMatchedPromptfooMeta(batch, pm)
			return
		}
	}
}

func formatPromptfooGroupSuffix(key promptfooGroupKey, multi bool) string {
	if !multi {
		return ""
	}
	if key.model != "" && key.promptVariant != "" && key.model != key.promptVariant {
		return key.model + " / " + key.promptVariant
	}
	if key.model != "" {
		return key.model
	}
	return key.promptVariant
}

func parseW3CTraceparent(raw string) (*string, *string) {
	parts := strings.Split(strings.TrimSpace(raw), "-")
	if len(parts) != 4 || len(parts[1]) != 32 || len(parts[2]) != 16 {
		return nil, nil
	}
	tid := parts[1]
	sid := parts[2]
	return &tid, &sid
}
