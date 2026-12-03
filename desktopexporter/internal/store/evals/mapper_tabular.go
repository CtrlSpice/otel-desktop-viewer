//go:build evals

package evals

import (
	"context"
	"fmt"
	"math"
	"strings"
)

type tabularExpGroupKey struct {
	evaluation    string
	name          string
	source        string
	sourceEvalID  string
	model         string
	agent         string
	promptVariant string
}

var reservedTabularRowKeys = map[string]bool{
	"evaluation": true, "experiment": true, "experiment_name": true, "source": true,
	"source_eval_id": true, "eval_id": true, "run_id": true,
	"model": true, "agent": true, "prompt_variant": true,
	"case_id": true, "source_case_id": true, "task_id": true, "sample_id": true, "example_id": true,
	"case_name": true, "case_metadata": true, "case": true,
	"input": true, "prompt": true, "question": true, "messages": true, "query": true,
	"target": true, "expected": true, "ground_truth": true, "reference": true, "ideal": true,
	"result_id": true, "source_result_id": true, "repeat_index": true, "repeat": true, "attempt": true,
	"ordinal": true, "row_index": true,
	"status": true, "error": true, "error_message": true,
	"output": true, "response": true, "completion": true, "answer": true, "prediction": true,
	"observed_timestamp": true, "timestamp": true,
	"start_time": true, "started_at": true, "end_time": true, "finished_at": true, "completed_at": true,
	"duration_ns": true, "duration_ms": true, "latency_ms": true, "duration_s": true, "duration_sec": true, "duration": true,
	"input_tokens": true, "prompt_tokens": true, "output_tokens": true, "completion_tokens": true, "total_tokens": true,
	"cost": true, "cost_currency": true, "currency": true,
	"trace_id": true, "span_id": true,
	"score": true, "passed": true, "explanation": true, "grader": true, "grades": true, "scores": true,
	"steps": true, "tool_calls": true, "extras": true,
}

// MapGenericJSONDocument maps a parsed generic JSON evaluation envelope or single-row object.
func MapGenericJSONDocument(doc Value, fileStem string, sourcePath *string, observedNanos uint64) ([]ExperimentBatch, error) {
	if doc.Kind() != KindMap {
		return nil, fmt.Errorf("%w: expected JSON object", ErrInvalidContainer)
	}

	evaluation := firstNonEmptyStr(
		OptString(doc.Field("evaluation", "suite", "benchmark", "dataset")),
		&fileStem,
	)
	if evaluation == "" {
		evaluation = "json"
	}
	expName := firstNonEmptyStr(
		OptString(doc.Field("name", "experiment", "experiment_name")),
		&evaluation,
	)
	src := firstNonEmptyStr(OptString(doc.Field("source")), ptrStr("json"))
	evalID := CleanOptionalID(OptString(doc.Field("source_eval_id", "eval_id", "run_id")))
	model := OptString(doc.Field("model"))
	agent := OptString(doc.Field("agent"))
	variant := OptString(doc.Field("prompt_variant"))
	config := doc.NonNullField("config")
	meta := doc.NonNullField("metadata")

	start := ParseTimestampNanos(doc.Field("start_time", "started_at"))
	end := ParseTimestampNanos(doc.Field("end_time", "finished_at", "completed_at"))
	dur := parseFlexibleDuration(doc)
	if dur == nil {
		dur = ComputeDuration(start, end)
	}
	obs := observedNanos
	if explicitObs := ParseTimestampNanos(doc.Field("observed_timestamp", "timestamp")); explicitObs != nil && *explicitObs > 0 {
		obs = *explicitObs
	} else if end != nil && *end > 0 {
		obs = *end
	}

	summaryGrades := parseTabularGradesField(doc.Field("summary_grades"))
	plannedCases := parseTabularCasesField(doc.Field("cases"))

	rowsVal := doc.Field("results", "rows", "data")
	hasEnvelopeFields := doc.Field("cases", "results", "rows", "data", "summary_grades", "config").IsRecorded()

	if rowsVal.Kind() == KindArray {
		items, _ := rowsVal.AsArray()
		if len(items) == 0 {
			batch := ExperimentBatch{
				Evaluation:        evaluation,
				Name:              expName,
				Source:            src,
				SourceEvalID:      evalID,
				SourcePath:        sourcePath,
				Model:             model,
				Agent:             agent,
				PromptVariant:     variant,
				Config:            config,
				Metadata:          meta,
				ObservedTimestamp: obs,
				StartTime:         start,
				EndTime:           end,
				Duration:          dur,
				InputTokens:       OptUint64(doc.Field("input_tokens", "prompt_tokens")),
				OutputTokens:      OptUint64(doc.Field("output_tokens", "completion_tokens")),
				TotalTokens:       OptUint64(doc.Field("total_tokens")),
				Cost:              OptFloat64(doc.Field("cost")),
				CostCurrency:      OptString(doc.Field("cost_currency", "currency")),
				TraceID:           OptString(doc.Field("trace_id")),
				SummaryGrades:     summaryGrades,
				Cases:             plannedCases,
			}
			batch.SpanIDHex, batch.SpanID = extractSpanLink(doc.Field("span_id"))
			return []ExperimentBatch{batch}, nil
		}

		defaults := tabularExpGroupKey{
			evaluation:    evaluation,
			name:          expName,
			source:        src,
			sourceEvalID:  derefTrim(evalID),
			model:         derefTrim(model),
			agent:         derefTrim(agent),
			promptVariant: derefTrim(variant),
		}
		batches := mapTabularValuesToBatches(items, 0, defaults, sourcePath, obs)
		if len(batches) > 0 {
			batches[0].Config = config
			batches[0].Metadata = meta
			batches[0].StartTime = start
			batches[0].EndTime = end
			batches[0].Duration = dur
			batches[0].SummaryGrades = summaryGrades
			batches[0].Cases = plannedCases
			batches[0].InputTokens = OptUint64(doc.Field("input_tokens", "prompt_tokens"))
			batches[0].OutputTokens = OptUint64(doc.Field("output_tokens", "completion_tokens"))
			batches[0].TotalTokens = OptUint64(doc.Field("total_tokens"))
			batches[0].Cost = OptFloat64(doc.Field("cost"))
			batches[0].CostCurrency = OptString(doc.Field("cost_currency", "currency"))
			batches[0].TraceID = OptString(doc.Field("trace_id"))
			batches[0].SpanIDHex, batches[0].SpanID = extractSpanLink(doc.Field("span_id"))
		}
		return batches, nil
	}

	if hasEnvelopeFields && !doc.Field("input", "prompt", "question", "output", "score", "passed").IsRecorded() {
		batch := ExperimentBatch{
			Evaluation:        evaluation,
			Name:              expName,
			Source:            src,
			SourceEvalID:      evalID,
			SourcePath:        sourcePath,
			Model:             model,
			Agent:             agent,
			PromptVariant:     variant,
			Config:            config,
			Metadata:          meta,
			ObservedTimestamp: obs,
			StartTime:         start,
			EndTime:           end,
			Duration:          dur,
			InputTokens:       OptUint64(doc.Field("input_tokens", "prompt_tokens")),
			OutputTokens:      OptUint64(doc.Field("output_tokens", "completion_tokens")),
			TotalTokens:       OptUint64(doc.Field("total_tokens")),
			Cost:              OptFloat64(doc.Field("cost")),
			CostCurrency:      OptString(doc.Field("cost_currency", "currency")),
			TraceID:           OptString(doc.Field("trace_id")),
			SummaryGrades:     summaryGrades,
			Cases:             plannedCases,
		}
		batch.SpanIDHex, batch.SpanID = extractSpanLink(doc.Field("span_id"))
		return []ExperimentBatch{batch}, nil
	}

	// Single-row JSON object.
	defaults := tabularExpGroupKey{
		evaluation:    evaluation,
		name:          expName,
		source:        src,
		sourceEvalID:  derefTrim(evalID),
		model:         derefTrim(model),
		agent:         derefTrim(agent),
		promptVariant: derefTrim(variant),
	}
	return mapTabularValuesToBatches([]Value{doc}, 0, defaults, sourcePath, obs), nil
}

func streamGenericParquet(
	ctx context.Context,
	rawPath string,
	fileStem string,
	sourcePath *string,
	emit func(ExperimentBatch) error,
) error {
	evalName := strings.TrimSpace(fileStem)
	if evalName == "" {
		evalName = "parquet"
	}
	defaults := tabularExpGroupKey{
		evaluation: evalName,
		name:       evalName,
		source:     "parquet",
	}
	var baseOrd uint64
	return streamParquetFile(ctx, rawPath, MaxResultsPerRecord, func(rows []map[string]Value, modTimeNanos uint64) error {
		if len(rows) == 0 {
			return emit(ExperimentBatch{
				Evaluation:        defaults.evaluation,
				Name:              defaults.name,
				Source:            defaults.source,
				SourcePath:        sourcePath,
				ObservedTimestamp: modTimeNanos,
			})
		}
		vals := make([]Value, len(rows))
		for i, r := range rows {
			vals[i] = MapValue(r)
		}
		batches := mapTabularValuesToBatches(vals, baseOrd, defaults, sourcePath, modTimeNanos)
		baseOrd += uint64(len(vals))
		for _, b := range batches {
			if err := emit(b); err != nil {
				return err
			}
		}
		return nil
	})
}

func streamGenericJSONArray(
	ctx context.Context,
	rawPath string,
	fileStem string,
	sourcePath *string,
	emit func(ExperimentBatch) error,
) error {
	f, info, _, err := openRegularFile(rawPath)
	if err != nil {
		return err
	}
	defer f.Close()

	var bom [3]byte
	n, _ := f.Read(bom[:])
	if !(n == 3 && bom[0] == 0xef && bom[1] == 0xbb && bom[2] == 0xbf) {
		if _, sErr := f.Seek(0, 0); sErr != nil {
			return fmt.Errorf("%w: %w", ErrInvalidContainer, sErr)
		}
	}

	evalName := strings.TrimSpace(fileStem)
	if evalName == "" {
		evalName = "json"
	}
	defaults := tabularExpGroupKey{
		evaluation: evalName,
		name:       evalName,
		source:     "json",
	}
	obs := modTimeNanos(info.ModTime())
	var baseOrd uint64
	return streamJSONArrayElements(ctx, f, MaxResultsPerRecord, func(items []Value) error {
		if len(items) == 0 {
			return emit(ExperimentBatch{
				Evaluation:        defaults.evaluation,
				Name:              defaults.name,
				Source:            defaults.source,
				SourcePath:        sourcePath,
				ObservedTimestamp: obs,
			})
		}
		batches := mapTabularValuesToBatches(items, baseOrd, defaults, sourcePath, obs)
		baseOrd += uint64(len(items))
		for _, b := range batches {
			if err := emit(b); err != nil {
				return err
			}
		}
		return nil
	})
}

func streamGenericJSONL(
	ctx context.Context,
	rawPath string,
	fileStem string,
	sourcePath *string,
	emit func(ExperimentBatch) error,
) error {
	f, info, _, err := openRegularFile(rawPath)
	if err != nil {
		return err
	}
	defer f.Close()

	evalName := strings.TrimSpace(fileStem)
	if evalName == "" {
		evalName = "jsonl"
	}
	defaults := tabularExpGroupKey{
		evaluation: evalName,
		name:       evalName,
		source:     "jsonl",
	}
	obs := modTimeNanos(info.ModTime())
	var baseOrd uint64

	return streamJSONLines(ctx, f, MaxResultsPerRecord, func(rows []jsonlRow) error {
		var order []tabularExpGroupKey
		grouped := map[tabularExpGroupKey][]ResultInput{}
		for _, item := range rows {
			ord := baseOrd
			baseOrd++
			if item.RowFault != nil {
				key := defaults
				if len(order) > 0 {
					key = order[0]
				} else {
					order = append(order, key)
				}
				nan := math.NaN()
				grouped[key] = append(grouped[key], ResultInput{
					Ordinal: &ord,
					Cost:    &nan,
				})
				continue
			}
			key, res := mapTabularRow(item.Value, ord, defaults, obs)
			if _, exists := grouped[key]; !exists {
				order = append(order, key)
			}
			grouped[key] = append(grouped[key], res)
		}
		for _, key := range order {
			batch := ExperimentBatch{
				Evaluation:        key.evaluation,
				Name:              key.name,
				Source:            key.source,
				SourceEvalID:      optNonEmpty(key.sourceEvalID),
				SourcePath:        sourcePath,
				Model:             optNonEmpty(key.model),
				Agent:             optNonEmpty(key.agent),
				PromptVariant:     optNonEmpty(key.promptVariant),
				ObservedTimestamp: obs,
				Results:           grouped[key],
			}
			if err := emit(batch); err != nil {
				return err
			}
		}
		return nil
	})
}

func mapTabularValuesToBatches(
	items []Value,
	baseOrd uint64,
	defaults tabularExpGroupKey,
	sourcePath *string,
	obs uint64,
) []ExperimentBatch {
	var order []tabularExpGroupKey
	grouped := map[tabularExpGroupKey][]ResultInput{}
	for i, item := range items {
		ord := baseOrd + uint64(i)
		key, res := mapTabularRow(item, ord, defaults, obs)
		if _, exists := grouped[key]; !exists {
			order = append(order, key)
		}
		grouped[key] = append(grouped[key], res)
	}
	batches := make([]ExperimentBatch, 0, len(order))
	for _, key := range order {
		batches = append(batches, ExperimentBatch{
			Evaluation:        key.evaluation,
			Name:              key.name,
			Source:            key.source,
			SourceEvalID:      optNonEmpty(key.sourceEvalID),
			SourcePath:        sourcePath,
			Model:             optNonEmpty(key.model),
			Agent:             optNonEmpty(key.agent),
			PromptVariant:     optNonEmpty(key.promptVariant),
			ObservedTimestamp: obs,
			Results:           grouped[key],
		})
	}
	return batches
}

func mapTabularRow(row Value, defaultOrd uint64, defaults tabularExpGroupKey, defaultObs uint64) (tabularExpGroupKey, ResultInput) {
	if row.Kind() != KindMap {
		nan := math.NaN()
		return defaults, ResultInput{Ordinal: &defaultOrd, Cost: &nan}
	}

	key := defaults
	if s := OptString(row.Field("evaluation")); s != nil {
		key.evaluation = *s
	}
	if s := OptString(row.Field("experiment", "experiment_name")); s != nil {
		key.name = *s
	} else if key.evaluation != defaults.evaluation && defaults.name == defaults.evaluation {
		key.name = key.evaluation
	}
	if s := OptString(row.Field("source")); s != nil {
		key.source = *s
	}
	if s := OptString(row.Field("source_eval_id", "eval_id", "run_id")); s != nil {
		key.sourceEvalID = *s
	}
	if s := OptString(row.Field("model")); s != nil {
		key.model = *s
	}
	if s := OptString(row.Field("agent")); s != nil {
		key.agent = *s
	}
	if s := OptString(row.Field("prompt_variant")); s != nil {
		key.promptVariant = *s
	}
	// Disambiguate display name when rows carry multiple models under a shared default experiment name.
	if key.name == defaults.name && key.model != "" && defaults.model == "" && key.sourceEvalID == "" {
		key.name = defaults.name + " (" + key.model + ")"
	}

	nestedCase := row.Field("case")
	idVal := firstRecorded(
		row.NonNullField("source_case_id", "case_id", "task_id", "sample_id", "example_id"),
		nestedCase.NonNullField("source_case_id", "id", "case_id"),
	)
	var sourceCaseID *string
	var caseOrd *uint64
	switch idVal.Kind() {
	case KindString:
		sourceCaseID = CleanOptionalID(OptString(idVal))
	case KindInt64, KindFloat64:
		caseOrd = OptUint64(idVal)
	}

	ord := OptUint64(row.Field("ordinal", "row_index"))
	if ord == nil {
		o := defaultOrd
		ord = &o
	}
	if sourceCaseID == nil && caseOrd == nil {
		caseOrd = ord
	}

	caseInput := CaseInput{
		SourceCaseID: sourceCaseID,
		Ordinal:      caseOrd,
		Name:         firstString(row.Field("case_name"), nestedCase.Field("name")),
		Input: firstRecorded(
			row.Field("input", "prompt", "question", "messages", "query"),
			nestedCase.Field("input"),
		),
		Target: firstRecorded(
			row.Field("target", "expected", "ground_truth", "reference", "ideal"),
			nestedCase.Field("target"),
		),
		Metadata: firstRecorded(
			row.NonNullField("case_metadata"),
			nestedCase.NonNullField("metadata"),
		),
	}

	start := ParseTimestampNanos(row.Field("start_time", "started_at"))
	end := ParseTimestampNanos(row.Field("end_time", "finished_at", "completed_at"))
	dur := parseFlexibleDuration(row)
	if dur == nil {
		dur = ComputeDuration(start, end)
	}

	obs := ParseTimestampNanos(row.Field("observed_timestamp", "timestamp"))
	if obs == nil && end != nil {
		obs = end
	}
	if obs == nil && defaultObs > 0 {
		o := defaultObs
		obs = &o
	}

	errMsg := OptString(row.Field("error_message", "error"))
	status := OptString(row.Field("status"))
	if status == nil && errMsg != nil {
		st := "error"
		status = &st
	}

	// Never invent CostCurrency or convert currencies on generic tabular/stream rows.
	cost := OptFloat64(row.NonNullField("cost"))
	costCurr := OptString(row.Field("cost_currency", "currency"))

	grades := extractTabularRowGrades(row)
	steps := extractTabularRowSteps(row.Field("steps", "tool_calls"))
	spanHex, spanNum := extractSpanLink(row.NonNullField("span_id"))

	rowMap, _ := row.AsMap()
	extraFields := map[string]Value{}
	if explicitExtras, ok := row.Field("extras").AsMap(); ok {
		for k, v := range explicitExtras {
			extraFields[k] = v
		}
	}
	for k, v := range rowMap {
		if reservedTabularRowKeys[k] || !v.IsRecorded() || v.Kind() == KindNull {
			continue
		}
		extraFields[k] = v
	}
	var extras Value
	if len(extraFields) > 0 {
		extras = MapValue(extraFields)
	}

	return key, ResultInput{
		Case:              caseInput,
		SourceResultID:    CleanOptionalID(OptString(row.Field("source_result_id", "result_id"))),
		RepeatIndex:       OptUint64(row.Field("repeat_index", "repeat", "attempt")),
		Ordinal:           ord,
		Status:            status,
		ErrorMessage:      errMsg,
		Output:            row.Field("output", "response", "completion", "answer", "prediction"),
		ObservedTimestamp: obs,
		StartTime:         start,
		EndTime:           end,
		Duration:          dur,
		InputTokens:       OptUint64(row.Field("input_tokens", "prompt_tokens")),
		OutputTokens:      OptUint64(row.Field("output_tokens", "completion_tokens")),
		TotalTokens:       OptUint64(row.Field("total_tokens")),
		Cost:              cost,
		CostCurrency:      costCurr,
		TraceID:           OptString(row.Field("trace_id")),
		SpanIDHex:         spanHex,
		SpanID:            spanNum,
		Extras:            extras,
		Grades:            grades,
		Steps:             steps,
	}
}

func parseFlexibleDuration(v Value) *uint64 {
	if d := OptUint64(v.Field("duration_ns")); d != nil {
		return d
	}
	if d := ParseMillisToNanos(v.Field("duration_ms", "latency_ms")); d != nil {
		return d
	}
	if d := ParseSecondsToNanos(v.Field("duration_s", "duration_sec")); d != nil {
		return d
	}
	return OptUint64(v.Field("duration"))
}

func extractTabularRowGrades(row Value) []GradeInput {
	grades := parseTabularGradesField(row.Field("grades"))
	if scoresMap, ok := row.Field("scores").AsMap(); ok {
		for _, k := range sortedMapKeys(scoresMap) {
			entry := scoresMap[k]
			if entry.Kind() == KindMap {
				name := k
				grades = append(grades, GradeInput{
					Name:        &name,
					Grader:      OptString(entry.Field("grader")),
					Passed:      OptBool(entry.Field("passed", "pass")),
					Score:       OptFloat64(entry.NonNullField("score", "value")),
					Explanation: OptString(entry.Field("explanation", "reason")),
				})
			} else if s := OptFloat64(entry); s != nil {
				name := k
				grades = append(grades, GradeInput{Name: &name, Score: s})
			} else if b := OptBool(entry); b != nil {
				name := k
				grades = append(grades, GradeInput{Name: &name, Passed: b})
			}
		}
	}
	score := OptFloat64(row.NonNullField("score"))
	passed := OptBool(row.NonNullField("passed"))
	explanation := OptString(row.Field("explanation"))
	grader := OptString(row.Field("grader"))
	if len(grades) == 0 && (score != nil || passed != nil || explanation != nil) {
		name := "score"
		grades = append(grades, GradeInput{
			Name:        &name,
			Grader:      grader,
			Passed:      passed,
			Score:       score,
			Explanation: explanation,
		})
	}
	return grades
}

func parseTabularGradesField(v Value) []GradeInput {
	arr, ok := v.AsArray()
	if !ok || len(arr) == 0 {
		return nil
	}
	out := make([]GradeInput, 0, len(arr))
	for _, g := range arr {
		if g.Kind() != KindMap {
			continue
		}
		spanHex, spanNum := extractSpanLink(g.NonNullField("span_id"))
		out = append(out, GradeInput{
			SourceGradeID:     CleanOptionalID(OptString(g.Field("source_grade_id", "id"))),
			Name:              OptString(g.Field("name")),
			Grader:            OptString(g.Field("grader")),
			Passed:            OptBool(g.Field("passed", "pass")),
			Score:             OptFloat64(g.NonNullField("score", "value")),
			Explanation:       OptString(g.Field("explanation", "reason")),
			TraceID:           OptString(g.Field("trace_id")),
			SpanIDHex:         spanHex,
			SpanID:            spanNum,
			ObservedTimestamp: ParseTimestampNanos(g.Field("observed_timestamp", "timestamp")),
			Extras:            g.NonNullField("extras"),
		})
	}
	return out
}

func parseTabularCasesField(v Value) []CaseInput {
	arr, ok := v.AsArray()
	if !ok || len(arr) == 0 {
		return nil
	}
	out := make([]CaseInput, 0, len(arr))
	for i, c := range arr {
		if c.Kind() != KindMap {
			continue
		}
		idVal := c.NonNullField("source_case_id", "id", "case_id")
		var srcID *string
		var ord *uint64
		switch idVal.Kind() {
		case KindString:
			srcID = CleanOptionalID(OptString(idVal))
		case KindInt64, KindFloat64:
			ord = OptUint64(idVal)
		}
		if ord == nil {
			ord = OptUint64(c.Field("ordinal"))
		}
		if srcID == nil && ord == nil {
			idx := uint64(i)
			ord = &idx
		}
		out = append(out, CaseInput{
			SourceCaseID: srcID,
			Ordinal:      ord,
			Name:         OptString(c.Field("name")),
			Input:        c.Field("input", "prompt", "question"),
			Target:       c.Field("target", "expected"),
			Metadata:     c.NonNullField("metadata"),
		})
	}
	return out
}

func extractTabularRowSteps(v Value) []StepInput {
	arr, ok := v.AsArray()
	if !ok || len(arr) == 0 {
		return nil
	}
	out := make([]StepInput, 0, len(arr))
	for i, s := range arr {
		if s.Kind() != KindMap {
			continue
		}
		ord := OptUint64(s.Field("ordinal"))
		if ord == nil {
			idx := uint64(i)
			ord = &idx
		}
		spanHex, spanNum := extractSpanLink(s.NonNullField("span_id"))
		start := ParseTimestampNanos(s.Field("start_time", "started_at"))
		end := ParseTimestampNanos(s.Field("end_time", "finished_at"))
		dur := parseFlexibleDuration(s)
		if dur == nil {
			dur = ComputeDuration(start, end)
		}
		out = append(out, StepInput{
			SourceStepID:      CleanOptionalID(OptString(s.Field("source_step_id", "id", "tool_call_id"))),
			Ordinal:           ord,
			Kind:              OptString(s.Field("kind", "type")),
			Name:              OptString(s.Field("name", "function", "tool")),
			Status:            OptString(s.Field("status")),
			ErrorMessage:      OptString(s.Field("error_message", "error")),
			Input:             s.Field("input", "arguments", "args"),
			Output:            s.Field("output", "result"),
			ObservedTimestamp: ParseTimestampNanos(s.Field("observed_timestamp", "timestamp")),
			StartTime:         start,
			EndTime:           end,
			Duration:          dur,
			InputTokens:       OptUint64(s.Field("input_tokens", "prompt_tokens")),
			OutputTokens:      OptUint64(s.Field("output_tokens", "completion_tokens")),
			TotalTokens:       OptUint64(s.Field("total_tokens")),
			Cost:              OptFloat64(s.NonNullField("cost")),
			CostCurrency:      OptString(s.Field("cost_currency", "currency")),
			TraceID:           OptString(s.Field("trace_id")),
			SpanIDHex:         spanHex,
			SpanID:            spanNum,
			Extras:            s.NonNullField("extras"),
		})
	}
	return out
}

func firstNonEmptyStr(vals ...*string) string {
	for _, v := range vals {
		if v != nil {
			if t := strings.TrimSpace(*v); t != "" {
				return t
			}
		}
	}
	return ""
}

func ptrStr(s string) *string { return &s }
