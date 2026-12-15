//go:build evals

package evals

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// MapInspectDocument maps a parsed Inspect AI JSON log document into an ExperimentBatch.
func MapInspectDocument(doc Value, fileStem string, sourcePath *string, observedNanos uint64) (ExperimentBatch, error) {
	header, err := parseInspectHeader(doc, fileStem, sourcePath, observedNanos)
	if err != nil {
		return ExperimentBatch{}, err
	}
	reductions := doc.Field("reductions")
	if reductions.Kind() == KindArray {
		mergeInspectReductionsMetadata(&header, reductions)
	}
	if samples, ok := doc.Field("samples").AsArray(); ok {
		results := make([]ResultInput, 0, len(samples))
		runBudget := maxArchiveAttachmentExpBytes
		for idx, s := range samples {
			ord := uint64(idx)
			if s.Kind() != KindMap {
				results = append(results, ResultInput{
					Ordinal:  &ord,
					RowError: errors.New("Inspect sample must be a JSON object"),
				})
				continue
			}
			resolvedSample, _, attErr := resolveInspectSampleAttachments(s, nil, nil, &runBudget)
			if attErr != nil {
				if runBudget < 0 {
					return ExperimentBatch{}, fmt.Errorf("%w: %w", ErrInvalidContainer, attErr)
				}
				results = append(results, ResultInput{Ordinal: &ord, RowError: attErr})
				continue
			}
			results = append(results, mapInspectSample(resolvedSample, nil, ord, header.ObservedTimestamp))
		}
		header.Results = results
	}
	return header, nil
}

func deriveInspectStemIdentity(fileStem string) (string, *string) {
	trimmed := strings.TrimSpace(fileStem)
	if trimmed == "" {
		return "inspect_ai", nil
	}
	parts := strings.Split(trimmed, "_")
	if len(parts) >= 3 && strings.Contains(parts[0], "T") {
		id := parts[len(parts)-1]
		task := strings.Join(parts[1:len(parts)-1], "_")
		if task != "" {
			return task, CleanOptionalID(&id)
		}
	}
	return trimmed, nil
}

// resolveInspectSampleAttachments merges optional external attachments with sample.attachments,
// strips the raw attachments dictionary from the sample, and expands "attachment://<id>" references
// within strict per-sample and per-run byte budgets.
func resolveInspectSampleAttachments(
	sample Value,
	externalAttachments map[string]string,
	externalEvents []Value,
	remainingRunBudget *int64,
) (Value, []Value, error) {
	if sample.Kind() != KindMap {
		return sample, externalEvents, nil
	}
	combined := map[string]string{}
	for k, v := range externalAttachments {
		combined[k] = v
	}
	sampleMap, _ := sample.AsMap()
	if attMap, hasAtt := sampleMap["attachments"].AsMap(); hasAtt {
		var dictBytes int64
		for k, v := range attMap {
			if s, isStr := v.AsString(); isStr {
				dictBytes += int64(len(k)) + int64(len(s))
				if dictBytes > maxSampleAttachmentExpBytes {
					return Unrecorded(), nil, fmt.Errorf("sample attachments exceed %d bytes", maxSampleAttachmentExpBytes)
				}
				combined[k] = s
			}
		}
	}
	delete(sampleMap, "attachments")
	cleanedSample := MapValue(sampleMap)
	if len(combined) == 0 {
		return cleanedSample, externalEvents, nil
	}

	sampleBudget := maxSampleAttachmentExpBytes
	resolvedSample, err := resolveInspectAttachmentsBounded(cleanedSample, combined, &sampleBudget, remainingRunBudget)
	if err != nil {
		return Unrecorded(), nil, err
	}
	if len(externalEvents) == 0 {
		return resolvedSample, nil, nil
	}
	resolvedEvents := make([]Value, len(externalEvents))
	for i, ev := range externalEvents {
		rev, evErr := resolveInspectAttachmentsBounded(ev, combined, &sampleBudget, remainingRunBudget)
		if evErr != nil {
			return Unrecorded(), nil, evErr
		}
		resolvedEvents[i] = rev
	}
	return resolvedSample, resolvedEvents, nil
}

func resolveInspectAttachmentsBounded(
	v Value,
	attachments map[string]string,
	sampleBudget *int64,
	runBudget *int64,
) (Value, error) {
	if len(attachments) == 0 {
		return v, nil
	}
	switch v.Kind() {
	case KindString:
		s, _ := v.AsString()
		if strings.HasPrefix(s, "attachment://") {
			attID := strings.TrimPrefix(s, "attachment://")
			if resolved, ok := attachments[attID]; ok {
				sz := int64(len(resolved))
				if sampleBudget != nil {
					*sampleBudget -= sz
					if *sampleBudget < 0 {
						return Unrecorded(), fmt.Errorf("expanded Inspect sample attachments exceed %d bytes", maxSampleAttachmentExpBytes)
					}
				}
				if runBudget != nil {
					*runBudget -= sz
					if *runBudget < 0 {
						return Unrecorded(), fmt.Errorf("expanded Inspect archive attachments exceed %d bytes", maxArchiveAttachmentExpBytes)
					}
				}
				return StringValue(resolved), nil
			}
		}
		return v, nil
	case KindArray:
		items, _ := v.AsArray()
		for i, child := range items {
			rc, err := resolveInspectAttachmentsBounded(child, attachments, sampleBudget, runBudget)
			if err != nil {
				return Unrecorded(), err
			}
			items[i] = rc
		}
		return ArrayValue(items...), nil
	case KindMap:
		entries, _ := v.AsMap()
		for k, child := range entries {
			rc, err := resolveInspectAttachmentsBounded(child, attachments, sampleBudget, runBudget)
			if err != nil {
				return Unrecorded(), err
			}
			entries[k] = rc
		}
		return MapValue(entries), nil
	default:
		return v, nil
	}
}

func parseInspectHeader(doc Value, fileStem string, sourcePath *string, defaultObs uint64) (ExperimentBatch, error) {
	if doc.Kind() != KindMap {
		return ExperimentBatch{}, fmt.Errorf("%w: Inspect header must be a JSON object", ErrInvalidContainer)
	}
	evalObj := doc.Field("eval")
	if evalObj.Kind() != KindMap {
		return ExperimentBatch{}, fmt.Errorf("%w: Inspect header missing eval section", ErrInvalidContainer)
	}

	task := firstString(evalObj.Field("task"), evalObj.Field("dataset").Field("name"))
	evaluation := fileStem
	if task != nil {
		evaluation = *task
	}
	if strings.TrimSpace(evaluation) == "" {
		evaluation = "inspect_ai"
	}

	evalID := CleanOptionalID(firstString(evalObj.Field("eval_id"), evalObj.Field("run_id")))
	model := OptString(evalObj.Field("model"))
	planObj := doc.Field("plan")
	agent := firstString(
		evalObj.Field("solver"),
		planObj.Field("name"),
	)

	name := evaluation
	if model != nil && *model != "" && !strings.Contains(name, *model) {
		name = evaluation + " (" + *model + ")"
	}

	stats := doc.Field("stats")
	start := ParseTimestampNanos(firstRecorded(stats.NonNullField("started_at"), evalObj.NonNullField("created")))
	end := ParseTimestampNanos(stats.NonNullField("completed_at"))
	dur := ComputeDuration(start, end)

	obs := defaultObs
	if end != nil && *end > 0 {
		obs = *end
	} else if start != nil && *start > 0 {
		obs = *start
	}

	inTok, outTok, totTok, cost, costCurr := sumInspectModelUsage(stats.Field("model_usage"))
	if costCurr == nil {
		costCurr = OptString(stats.Field("cost_currency", "currency"))
	}

	summaryGrades := extractInspectSummaryGrades(doc.Field("results"))

	cfgMap := map[string]Value{}
	for _, k := range []string{"config", "model_args", "task_args", "model_generate_config"} {
		if v := evalObj.NonNullField(k); v.IsRecorded() {
			cfgMap[k] = v
		}
	}
	if planObj.IsRecorded() && planObj.Kind() != KindNull {
		cfgMap["plan"] = planObj
	}
	var cfgVal Value
	if len(cfgMap) > 0 {
		cfgVal = MapValue(cfgMap)
	}

	metaMap := map[string]Value{}
	for _, k := range []string{"status", "version", "error", "git", "Revision"} {
		if v := doc.NonNullField(k); v.IsRecorded() {
			metaMap[k] = v
		}
	}
	for _, k := range []string{"task_id", "task_version", "run_id", "dataset", "packages", "metadata"} {
		if v := evalObj.NonNullField(k); v.IsRecorded() {
			metaMap[k] = v
		}
	}
	var metaVal Value
	if len(metaMap) > 0 {
		metaVal = MapValue(metaMap)
	}

	return ExperimentBatch{
		Evaluation:        evaluation,
		Name:              name,
		Source:            "inspect_ai",
		SourceEvalID:      evalID,
		SourcePath:        sourcePath,
		Model:             model,
		Agent:             agent,
		Config:            cfgVal,
		Metadata:          metaVal,
		ObservedTimestamp: obs,
		StartTime:         start,
		EndTime:           end,
		Duration:          dur,
		InputTokens:       inTok,
		OutputTokens:      outTok,
		TotalTokens:       totTok,
		Cost:              cost,
		CostCurrency:      costCurr,
		SummaryGrades:     summaryGrades,
	}, nil
}

func mergeInspectReductionsMetadata(header *ExperimentBatch, reductions Value) {
	if !reductions.IsRecorded() || reductions.Kind() == KindNull {
		return
	}
	meta := map[string]Value{}
	if existing, ok := header.Metadata.AsMap(); ok {
		meta = existing
	}
	meta["reductions"] = reductions
	header.Metadata = MapValue(meta)
}

func addUint64Saturating(a, b uint64) uint64 {
	if a > math.MaxUint64-b {
		return math.MaxUint64
	}
	return a + b
}

func sumInspectModelUsage(usageVal Value) (*uint64, *uint64, *uint64, *float64, *string) {
	m, ok := usageVal.AsMap()
	if !ok || len(m) == 0 {
		return nil, nil, nil, nil, nil
	}
	// Sum across all recorded model usage entries in the run or sample.
	var sumIn, sumOut, sumTot uint64
	var hasIn, hasOut, hasTot bool
	var sumCost float64
	var hasCost bool
	var curr *string

	for _, k := range sortedMapKeys(m) {
		entry := m[k]
		if entry.Kind() != KindMap {
			continue
		}
		if u := OptUint64(entry.Field("input_tokens")); u != nil {
			sumIn = addUint64Saturating(sumIn, *u)
			hasIn = true
		}
		if u := OptUint64(entry.Field("output_tokens")); u != nil {
			sumOut = addUint64Saturating(sumOut, *u)
			hasOut = true
		}
		if u := OptUint64(entry.Field("total_tokens")); u != nil {
			sumTot = addUint64Saturating(sumTot, *u)
			hasTot = true
		}
		if c := OptFloat64(entry.Field("cost", "total_cost")); c != nil {
			sumCost += *c
			hasCost = true
		}
		if curr == nil {
			curr = OptString(entry.Field("cost_currency", "currency"))
		}
	}
	var inPtr, outPtr, totPtr *uint64
	var costPtr *float64
	if hasIn {
		inPtr = &sumIn
	}
	if hasOut {
		outPtr = &sumOut
	}
	if hasTot {
		totPtr = &sumTot
	}
	if hasCost {
		costPtr = &sumCost
	}
	return inPtr, outPtr, totPtr, costPtr, curr
}

func extractInspectSummaryGrades(resultsVal Value) []GradeInput {
	scoresArr, ok := resultsVal.Field("scores").AsArray()
	if !ok || len(scoresArr) == 0 {
		return nil
	}
	var grades []GradeInput
	for _, scorerEntry := range scoresArr {
		scorerName := firstString(scorerEntry.Field("name"), scorerEntry.Field("scorer"))
		metricsMap, ok := scorerEntry.Field("metrics").AsMap()
		if !ok {
			continue
		}
		for _, metricKey := range sortedMapKeys(metricsMap) {
			metricObj := metricsMap[metricKey]
			score := OptFloat64(metricObj.Field("value"))
			if score == nil || math.IsNaN(*score) || math.IsInf(*score, 0) {
				continue
			}
			mName := OptString(metricObj.Field("name"))
			if mName == nil {
				kCopy := metricKey
				mName = &kCopy
			}
			grades = append(grades, GradeInput{
				Name:   mName,
				Grader: scorerName,
				Score:  score,
			})
		}
	}
	return grades
}

// mapInspectSample maps one Inspect sample JSON object.
// Integer sample.id maps to CaseInput.Ordinal (SourceCaseID: nil).
// String sample.id maps to CaseInput.SourceCaseID.
func mapInspectSample(sample Value, externalEvents []Value, fallbackOrdinal uint64, defaultObs uint64) ResultInput {
	if sample.Kind() != KindMap {
		return ResultInput{
			Ordinal:  &fallbackOrdinal,
			RowError: errors.New("Inspect sample must be a JSON object"),
		}
	}

	var sourceCaseID *string
	var caseOrdinal *uint64
	idVal := sample.Field("id")
	switch idVal.Kind() {
	case KindString:
		sourceCaseID = CleanOptionalID(OptString(idVal))
	case KindInt64, KindUint64, KindFloat64:
		caseOrdinal = OptUint64(idVal)
	}

	inputVal := sample.NonNullField("input")
	targetVal := sample.NonNullField("target")
	caseMeta := sample.NonNullField("metadata")

	caseInput := CaseInput{
		SourceCaseID: sourceCaseID,
		Ordinal:      caseOrdinal,
		Input:        inputVal,
		Target:       targetVal,
		Metadata:     caseMeta,
	}

	var repeatIdx *uint64
	if epoch := OptUint64(sample.Field("epoch")); epoch != nil {
		var rep uint64
		if *epoch >= 1 {
			rep = *epoch - 1
		}
		repeatIdx = &rep
	}

	sourceResultID := CleanOptionalID(OptString(sample.Field("uuid")))

	outObj := sample.Field("output")
	var outputVal Value
	if outObj.Kind() == KindMap {
		outputVal = firstRecorded(outObj.NonNullField("completion"), outObj)
	} else if outObj.IsRecorded() && outObj.Kind() != KindNull {
		outputVal = outObj
	}

	errObj := sample.NonNullField("error")
	var errMsg *string
	if errObj.Kind() == KindMap {
		errMsg = firstString(errObj.Field("message"), errObj.Field("traceback"))
	} else if s := OptString(errObj); s != nil {
		errMsg = s
	}

	grades := extractInspectSampleGrades(sample)

	var status *string
	if errMsg != nil {
		st := "error"
		status = &st
	} else if limit := OptString(sample.Field("limit")); limit != nil {
		st := "limit_" + *limit
		status = &st
	} else {
		for _, g := range grades {
			if g.Passed != nil {
				st := "failed"
				if *g.Passed {
					st = "passed"
				}
				status = &st
				break
			}
		}
		if status == nil {
			st := "completed"
			status = &st
		}
	}

	dur := ParseSecondsToNanos(firstRecorded(sample.NonNullField("total_time"), sample.NonNullField("working_time")))
	inTok, outTok, totTok, cost, costCurr := sumInspectModelUsage(sample.Field("model_usage"))
	if inTok == nil && outTok == nil && outObj.Kind() == KindMap {
		usage := outObj.Field("usage")
		inTok = OptUint64(usage.Field("input_tokens"))
		outTok = OptUint64(usage.Field("output_tokens"))
		totTok = OptUint64(usage.Field("total_tokens"))
	}
	if cost == nil {
		cost = OptFloat64(sample.Field("cost"))
	}
	if costCurr == nil {
		// Never invent "USD" on Inspect AI samples unless explicitly recorded.
		costCurr = OptString(sample.Field("cost_currency", "currency"))
	}

	events := externalEvents
	if sampleEvents, ok := sample.Field("events").AsArray(); ok && len(sampleEvents) > 0 {
		events = sampleEvents
	}
	steps, firstStepTS, lastStepTS := extractInspectSteps(events, sample.Field("messages"))

	var startTime, endTime *uint64
	startTime = firstStepTS
	endTime = lastStepTS
	if dur == nil {
		dur = ComputeDuration(startTime, endTime)
	}

	var obsPtr *uint64
	if endTime != nil {
		obsPtr = endTime
	} else if defaultObs > 0 {
		o := defaultObs
		obsPtr = &o
	}

	traceID := firstString(
		sample.Field("trace_id"),
		sample.Field("metadata").Field("trace_id", "otel_trace_id"),
	)
	spanHex, spanNum := extractSpanLink(firstRecorded(
		sample.NonNullField("span_id"),
		sample.Field("metadata").NonNullField("span_id", "otel_span_id"),
	))

	extrasMap := map[string]Value{}
	for _, k := range []string{"sandbox", "files", "setup", "limit", "working_time"} {
		if v := sample.NonNullField(k); v.IsRecorded() {
			extrasMap[k] = v
		}
	}
	var extras Value
	if len(extrasMap) > 0 {
		extras = MapValue(extrasMap)
	}

	ord := fallbackOrdinal
	if caseOrdinal != nil {
		ord = *caseOrdinal
	}
	return ResultInput{
		Case:              caseInput,
		SourceResultID:    sourceResultID,
		RepeatIndex:       repeatIdx,
		Ordinal:           &ord,
		Status:            status,
		ErrorMessage:      errMsg,
		Output:            outputVal,
		ObservedTimestamp: obsPtr,
		StartTime:         startTime,
		EndTime:           endTime,
		Duration:          dur,
		InputTokens:       inTok,
		OutputTokens:      outTok,
		TotalTokens:       totTok,
		Cost:              cost,
		CostCurrency:      costCurr,
		TraceID:           traceID,
		SpanIDHex:         spanHex,
		SpanID:            spanNum,
		Extras:            extras,
		Grades:            grades,
		Steps:             steps,
	}
}

func extractInspectSampleGrades(sample Value) []GradeInput {
	var grades []GradeInput
	if scoresMap, ok := sample.Field("scores").AsMap(); ok {
		for _, scorerName := range sortedMapKeys(scoresMap) {
			if g, valid := parseInspectScoreEntry(scorerName, scoresMap[scorerName]); valid {
				grades = append(grades, g)
			}
		}
		return grades
	}
	if legacyScore := sample.NonNullField("score"); legacyScore.IsRecorded() {
		if g, valid := parseInspectScoreEntry("score", legacyScore); valid {
			grades = append(grades, g)
		}
	}
	return grades
}

func parseInspectScoreEntry(scorerName string, entry Value) (GradeInput, bool) {
	if !entry.IsRecorded() || entry.Kind() == KindNull {
		return GradeInput{}, false
	}
	name := scorerName
	grader := scorerName

	if entry.Kind() != KindMap {
		score, passed := interpretInspectScoreScalar(entry)
		return GradeInput{
			Name:   &name,
			Grader: &grader,
			Passed: passed,
			Score:  score,
		}, score != nil || passed != nil
	}

	rawVal := entry.Field("value")
	score, passed := interpretInspectScoreScalar(rawVal)
	if explicitPass := OptBool(entry.Field("passed", "pass")); explicitPass != nil {
		passed = explicitPass
	}
	explanation := OptString(entry.Field("explanation"))

	extrasMap := map[string]Value{}
	for _, k := range []string{"answer", "metadata", "value"} {
		if v := entry.NonNullField(k); v.IsRecorded() {
			if k == "value" && (score != nil || passed == nil) && v.Kind() != KindMap && v.Kind() != KindString {
				continue
			}
			extrasMap[k] = v
		}
	}
	var extras Value
	if len(extrasMap) > 0 {
		extras = MapValue(extrasMap)
	}
	return GradeInput{
		Name:        &name,
		Grader:      &grader,
		Passed:      passed,
		Score:       score,
		Explanation: explanation,
		Extras:      extras,
	}, true
}

func interpretInspectScoreScalar(v Value) (*float64, *bool) {
	if !v.IsRecorded() || v.Kind() == KindNull {
		return nil, nil
	}
	if b, ok := v.AsBool(); ok {
		return nil, &b
	}
	if f, ok := v.AsFloat64(); ok {
		return &f, nil
	}
	if s, ok := v.AsString(); ok {
		upper := strings.ToUpper(strings.TrimSpace(s))
		switch upper {
		case "C", "CORRECT", "PASS", "PASSED", "TRUE":
			t := true
			return nil, &t
		case "I", "INCORRECT", "FAIL", "FAILED", "FALSE":
			f := false
			return nil, &f
		default:
			if parsed, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err == nil {
				return &parsed, nil
			}
		}
	}
	return nil, nil
}

func extractInspectSpanEndTimes(events []Value, dest map[string]*uint64) {
	for _, ev := range events {
		if ev.Kind() != KindMap {
			continue
		}
		evType := strings.ToLower(derefTrim(OptString(ev.Field("event"))))
		if evType == "span_end" {
			if id := CleanOptionalID(firstString(ev.Field("id"), ev.Field("span_id"))); id != nil {
				if endTS := ParseTimestampNanos(firstRecorded(ev.NonNullField("completed"), ev.NonNullField("timestamp"))); endTS != nil {
					dest[*id] = endTS
				}
			}
		}
		if nested, ok := ev.Field("events").AsArray(); ok && len(nested) > 0 {
			extractInspectSpanEndTimes(nested, dest)
		}
	}
}

func collectInspectModelToolCallIDs(ev Value) []string {
	var ids []string
	seen := map[string]bool{}
	addCalls := func(v Value) {
		arr, ok := v.AsArray()
		if !ok {
			return
		}
		for _, tc := range arr {
			if id := CleanOptionalID(firstString(tc.Field("id"), tc.Field("tool_call_id"))); id != nil && !seen[*id] {
				seen[*id] = true
				ids = append(ids, *id)
			}
		}
	}

	outObj := ev.Field("output")
	if choices, ok := outObj.Field("choices").AsArray(); ok {
		for _, ch := range choices {
			addCalls(ch.Field("message").Field("tool_calls"))
			addCalls(ch.Field("tool_calls"))
		}
	}
	addCalls(outObj.Field("message").Field("tool_calls"))
	addCalls(ev.Field("tool_calls"))
	return ids
}

func extractInspectEventParent(
	explicitParent *string,
	spanRef *string,
	defaultParentLocalKey string,
	spanLocalByID map[string]string,
) (*string, string) {
	if explicitParent != nil {
		if pKey, ok := spanLocalByID[*explicitParent]; ok {
			return nil, pKey
		}
		return explicitParent, ""
	}
	if spanRef != nil {
		if pKey, ok := spanLocalByID[*spanRef]; ok {
			return nil, pKey
		}
		return spanRef, ""
	}
	return nil, defaultParentLocalKey
}

func extractInspectSteps(events []Value, messagesVal Value) ([]StepInput, *uint64, *uint64) {
	if len(events) > 0 {
		var steps []StepInput
		var firstTS, lastTS *uint64
		var ord uint64

		spanEndByID := map[string]*uint64{}
		extractInspectSpanEndTimes(events, spanEndByID)

		spanLocalByID := map[string]string{}
		modelLocalByCallID := map[string]string{}

		noteTS := func(ts, endTS *uint64) {
			if ts != nil && (firstTS == nil || *ts < *firstTS) {
				v := *ts
				firstTS = &v
			}
			candEnd := endTS
			if candEnd == nil {
				candEnd = ts
			}
			if candEnd != nil && (lastTS == nil || *candEnd > *lastTS) {
				v := *candEnd
				lastTS = &v
			}
		}

		var walkEvents func(evs []Value, defaultParentLocalKey string, depth int)
		walkEvents = func(evs []Value, defaultParentLocalKey string, depth int) {
			if depth > 16 {
				return
			}
			for _, ev := range evs {
				if ev.Kind() != KindMap {
					continue
				}
				ts := ParseTimestampNanos(ev.Field("timestamp"))
				endTS := ParseTimestampNanos(ev.Field("completed"))
				dur := ParseSecondsToNanos(ev.Field("working_time"))
				if endTS == nil && ts != nil && dur != nil {
					e := addUint64Saturating(*ts, *dur)
					endTS = &e
				}
				noteTS(ts, endTS)

				evType := strings.ToLower(derefTrim(OptString(ev.Field("event"))))
				switch evType {
				case "span_begin":
					stepOrd := ord
					ord++
					kind := "span"
					spanID := CleanOptionalID(firstString(ev.Field("id"), ev.Field("uuid")))
					if spanID == nil {
						spanID = CleanOptionalID(OptString(ev.Field("span_id")))
					}
					if spanID != nil && endTS == nil {
						if resolvedEnd, ok := spanEndByID[*spanID]; ok {
							endTS = resolvedEnd
						}
					}
					if dur == nil {
						dur = ComputeDuration(ts, endTS)
					}
					noteTS(ts, endTS)

					explicitParent := CleanOptionalID(firstString(ev.Field("parent_step_id", "parentStepID", "parent_id")))
					var spanRef *string
					if ev.Field("id").IsRecorded() {
						if cand := CleanOptionalID(OptString(ev.Field("span_id"))); cand != nil && (spanID == nil || *cand != *spanID) {
							spanRef = cand
						}
					}
					parentStepID, parentLocalKey := extractInspectEventParent(explicitParent, spanRef, defaultParentLocalKey, spanLocalByID)
					localKey := fmt.Sprintf("inspect:span:%d", stepOrd)
					if spanID != nil {
						spanLocalByID[*spanID] = localKey
					}

					extrasMap := map[string]Value{}
					for _, k := range []string{"type", "metadata"} {
						if v := ev.NonNullField(k); v.IsRecorded() {
							extrasMap[k] = v
						}
					}
					var extras Value
					if len(extrasMap) > 0 {
						extras = MapValue(extrasMap)
					}

					steps = append(steps, StepInput{
						SourceStepID:      spanID,
						ParentStepID:      parentStepID,
						Ordinal:           &stepOrd,
						Kind:              &kind,
						Name:              firstString(ev.Field("name"), ev.Field("type")),
						ObservedTimestamp: ts,
						StartTime:         ts,
						EndTime:           endTS,
						Duration:          dur,
						Extras:            extras,
						localKey:          localKey,
						parentLocalKey:    parentLocalKey,
					})
					if nested, ok := ev.Field("events").AsArray(); ok && len(nested) > 0 {
						walkEvents(nested, localKey, depth+1)
					}

				case "subtask":
					stepOrd := ord
					ord++
					kind := "subtask"
					subID := CleanOptionalID(firstString(ev.Field("id"), ev.Field("uuid")))
					if subID != nil && endTS == nil {
						if resolvedEnd, ok := spanEndByID[*subID]; ok {
							endTS = resolvedEnd
						}
					}
					if dur == nil {
						dur = ComputeDuration(ts, endTS)
					}
					noteTS(ts, endTS)

					explicitParent := CleanOptionalID(firstString(ev.Field("parent_step_id", "parentStepID", "parent_id")))
					var spanRef *string
					if cand := CleanOptionalID(OptString(ev.Field("span_id"))); cand != nil && (subID == nil || *cand != *subID) {
						spanRef = cand
					}
					parentStepID, parentLocalKey := extractInspectEventParent(explicitParent, spanRef, defaultParentLocalKey, spanLocalByID)
					localKey := fmt.Sprintf("inspect:subtask:%d", stepOrd)
					if subID != nil {
						spanLocalByID[*subID] = localKey
					}

					extrasMap := map[string]Value{}
					for _, k := range []string{"type", "metadata"} {
						if v := ev.NonNullField(k); v.IsRecorded() {
							extrasMap[k] = v
						}
					}
					var extras Value
					if len(extrasMap) > 0 {
						extras = MapValue(extrasMap)
					}

					steps = append(steps, StepInput{
						SourceStepID:      subID,
						ParentStepID:      parentStepID,
						Ordinal:           &stepOrd,
						Kind:              &kind,
						Name:              firstString(ev.Field("name"), ev.Field("type")),
						Input:             ev.NonNullField("input"),
						Output:            ev.NonNullField("result", "output"),
						ObservedTimestamp: ts,
						StartTime:         ts,
						EndTime:           endTS,
						Duration:          dur,
						Extras:            extras,
						localKey:          localKey,
						parentLocalKey:    parentLocalKey,
					})
					if nested, ok := ev.Field("events").AsArray(); ok && len(nested) > 0 {
						walkEvents(nested, localKey, depth+1)
					}

				case "model":
					stepOrd := ord
					ord++
					kind := "model"
					name := OptString(ev.Field("model"))
					outObj := ev.Field("output")
					usage := outObj.Field("usage")
					var errMsg *string
					var status *string
					if s := OptString(outObj.Field("error")); s != nil {
						errMsg = s
						st := "error"
						status = &st
					}
					explicitParent := CleanOptionalID(firstString(ev.Field("parent_step_id", "parentStepID", "parent_id")))
					spanRef := CleanOptionalID(OptString(ev.Field("span_id")))
					parentStepID, parentLocalKey := extractInspectEventParent(explicitParent, spanRef, defaultParentLocalKey, spanLocalByID)
					modelLocalKey := fmt.Sprintf("inspect:model:%d", stepOrd)
					for _, callID := range collectInspectModelToolCallIDs(ev) {
						modelLocalByCallID[callID] = modelLocalKey
					}

					steps = append(steps, StepInput{
						SourceStepID:      CleanOptionalID(OptString(ev.Field("uuid"))),
						ParentStepID:      parentStepID,
						Ordinal:           &stepOrd,
						Kind:              &kind,
						Name:              name,
						Status:            status,
						ErrorMessage:      errMsg,
						Input:             ev.NonNullField("input"),
						Output:            firstRecorded(outObj.NonNullField("completion"), outObj),
						ObservedTimestamp: ts,
						StartTime:         ts,
						EndTime:           endTS,
						Duration:          dur,
						InputTokens:       OptUint64(usage.Field("input_tokens")),
						OutputTokens:      OptUint64(usage.Field("output_tokens")),
						TotalTokens:       OptUint64(usage.Field("total_tokens")),
						Cost:              OptFloat64(usage.Field("cost", "total_cost")),
						CostCurrency:      OptString(usage.Field("cost_currency", "currency")),
						localKey:          modelLocalKey,
						parentLocalKey:    parentLocalKey,
					})

				case "tool":
					stepOrd := ord
					ord++
					kind := "tool"
					name := firstString(ev.Field("function"), ev.Field("name"))
					var errMsg *string
					var status *string
					if errObj := ev.NonNullField("error"); errObj.IsRecorded() {
						st := "error"
						status = &st
						errMsg = firstString(errObj.Field("message"), errObj)
					} else {
						st := "ok"
						status = &st
					}

					toolStepID := CleanOptionalID(firstString(ev.Field("id"), ev.Field("uuid")))
					callRef := CleanOptionalID(firstString(ev.Field("id"), ev.Field("tool_call_id"), ev.Field("call_id")))
					explicitParent := CleanOptionalID(firstString(ev.Field("parent_step_id", "parentStepID", "parent_id")))
					explicitTurn := CleanOptionalID(firstString(ev.Field("turn_step_id", "turnStepID", "model_step_id", "modelStepID")))
					spanRef := CleanOptionalID(OptString(ev.Field("span_id")))

					parentStepID, parentLocalKey := extractInspectEventParent(explicitParent, spanRef, defaultParentLocalKey, spanLocalByID)
					turnLocalKey := ""
					if explicitTurn == nil && callRef != nil && modelLocalByCallID[*callRef] != "" {
						turnLocalKey = modelLocalByCallID[*callRef]
					}

					toolLocalKey := fmt.Sprintf("inspect:tool:%d", stepOrd)
					steps = append(steps, StepInput{
						SourceStepID:      toolStepID,
						ParentStepID:      parentStepID,
						TurnStepID:        explicitTurn,
						Ordinal:           &stepOrd,
						Kind:              &kind,
						Name:              name,
						Status:            status,
						ErrorMessage:      errMsg,
						Input:             ev.NonNullField("arguments"),
						Output:            ev.NonNullField("result"),
						ObservedTimestamp: ts,
						StartTime:         ts,
						EndTime:           endTS,
						Duration:          dur,
						localKey:          toolLocalKey,
						parentLocalKey:    parentLocalKey,
						turnLocalKey:      turnLocalKey,
					})
					if nested, ok := ev.Field("events").AsArray(); ok && len(nested) > 0 {
						walkEvents(nested, toolLocalKey, depth+1)
					}
				}
			}
		}

		walkEvents(events, "", 0)
		return steps, firstTS, lastTS
	}

	msgs, ok := messagesVal.AsArray()
	if !ok || len(msgs) == 0 {
		return nil, nil, nil
	}
	toolOutputs := map[string]Value{}
	toolErrors := map[string]*string{}
	for _, msg := range msgs {
		if strings.ToLower(derefTrim(OptString(msg.Field("role")))) == "tool" {
			if callID := OptString(msg.Field("tool_call_id")); callID != nil {
				toolOutputs[*callID] = msg.NonNullField("content")
				if errObj := msg.NonNullField("error"); errObj.IsRecorded() {
					toolErrors[*callID] = firstString(errObj.Field("message"), errObj)
				}
			}
		}
	}
	var steps []StepInput
	var ord uint64
	for _, msg := range msgs {
		if strings.ToLower(derefTrim(OptString(msg.Field("role")))) != "assistant" {
			continue
		}
		content := msg.NonNullField("content")
		tcs, hasTC := msg.Field("tool_calls").AsArray()
		msgParent := CleanOptionalID(OptString(msg.Field("parent_step_id", "parentStepID", "parent_id")))
		var msgLocalKey string
		if content.IsRecorded() || (hasTC && len(tcs) > 0) {
			stepOrd := ord
			ord++
			kind := "model"
			name := OptString(msg.Field("model"))
			msgLocalKey = fmt.Sprintf("inspect:msg:%d", stepOrd)
			steps = append(steps, StepInput{
				SourceStepID: CleanOptionalID(OptString(msg.Field("id"))),
				ParentStepID: msgParent,
				Ordinal:      &stepOrd,
				Kind:         &kind,
				Name:         name,
				Output:       content,
				localKey:     msgLocalKey,
			})
		}
		if hasTC {
			for _, tc := range tcs {
				stepOrd := ord
				ord++
				kind := "tool"
				callID := CleanOptionalID(OptString(tc.Field("id")))
				name := firstString(tc.Field("function"), tc.Field("function").Field("name"))
				args := firstRecorded(tc.NonNullField("arguments"), tc.Field("function").NonNullField("arguments"))
				var out Value
				var errMsg, status *string
				if callID != nil {
					out = toolOutputs[*callID]
					errMsg = toolErrors[*callID]
				}
				if errMsg != nil {
					st := "error"
					status = &st
				} else if out.IsRecorded() {
					st := "ok"
					status = &st
				}
				tcExplicitParent := CleanOptionalID(OptString(tc.Field("parent_step_id", "parentStepID", "parent_id")))
				if tcExplicitParent == nil {
					tcExplicitParent = msgParent
				}
				tcExplicitTurn := CleanOptionalID(OptString(tc.Field("turn_step_id", "turnStepID", "model_step_id", "modelStepID")))
				tcTurnLocalKey := ""
				if tcExplicitTurn == nil {
					tcTurnLocalKey = msgLocalKey
				}
				steps = append(steps, StepInput{
					SourceStepID: callID,
					ParentStepID: tcExplicitParent,
					TurnStepID:   tcExplicitTurn,
					Ordinal:      &stepOrd,
					Kind:         &kind,
					Name:         name,
					Status:       status,
					ErrorMessage: errMsg,
					Input:        args,
					Output:       out,
					turnLocalKey: tcTurnLocalKey,
				})
			}
		}
	}
	return steps, nil, nil
}

func inspectSampleDedupKey(sample Value) string {
	idVal := sample.Field("id")
	var idPart string
	if s, ok := idVal.AsString(); ok {
		idPart = "s:" + s
	} else if u, ok := idVal.AsUint64(); ok {
		idPart = "u:" + strconv.FormatUint(u, 10)
	} else if i, ok := idVal.AsInt64(); ok {
		idPart = fmt.Sprintf("i:%d", i)
	} else {
		return ""
	}
	epoch := int64(1)
	if ep, ok := sample.Field("epoch").AsInt64(); ok {
		epoch = ep
	}
	return fmt.Sprintf("%s#%d", idPart, epoch)
}
