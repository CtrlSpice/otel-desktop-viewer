//go:build evals

package evals

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	maxHarborRewardDetailsDepth     = 32
	maxHarborRewardExplanationRunes = 4000
)

type harborGroupKey struct {
	agent string
	model string
}

// MapHarborBundle maps a read Harbor single-trial or multi-trial job directory into one or more ExperimentBatches.
func MapHarborBundle(bundle HarborJobBundle, sourcePath *string) ([]ExperimentBatch, error) {
	if len(bundle.Trials) == 0 && !bundle.JobResult.IsRecorded() && !bundle.JobConfig.IsRecorded() {
		return nil, fmt.Errorf("%w: empty Harbor bundle", ErrInvalidContainer)
	}

	evaluation := extractHarborEvaluation(bundle)
	baseName := extractHarborJobName(bundle, evaluation)
	jobEvalID := extractHarborJobID(bundle)
	jobConfig := bundle.JobConfig
	jobMeta := extractHarborJobMetadata(bundle.JobResult)
	jobStart, jobEnd, jobDur := extractHarborTiming(bundle.JobResult)
	jobSummaryGrades := extractHarborSummaryGrades(bundle.JobResult)

	if len(bundle.Trials) == 0 {
		agent, model := extractHarborAgentModel(bundle.JobResult, bundle.JobConfig, Unrecorded())
		exp := ExperimentBatch{
			Evaluation:        evaluation,
			Name:              baseName,
			Source:            "harbor",
			SourceEvalID:      jobEvalID,
			SourcePath:        sourcePath,
			Model:             optNonEmpty(model),
			Agent:             optNonEmpty(agent),
			Config:            jobConfig,
			Metadata:          jobMeta,
			ObservedTimestamp: bundle.ObservedNanos,
			StartTime:         jobStart,
			EndTime:           jobEnd,
			Duration:          jobDur,
			SummaryGrades:     jobSummaryGrades,
		}
		applyHarborHeaderTotals(&exp, bundle.JobResult)
		return []ExperimentBatch{exp}, nil
	}

	jobDefaultAgent, jobDefaultModel := extractHarborAgentModel(bundle.JobResult, bundle.JobConfig, Unrecorded())

	var groupOrder []harborGroupKey
	type harborGroupedTrial struct {
		trial  HarborTrialFiles
		mapped *harborMappedTrial
	}
	grouped := map[harborGroupKey][]harborGroupedTrial{}
	validMapped := make([]*harborMappedTrial, 0, len(bundle.Trials))
	for _, trial := range bundle.Trials {
		if trial.RowDecodeError != nil {
			key := harborGroupKey{agent: jobDefaultAgent, model: jobDefaultModel}
			if len(groupOrder) > 0 {
				key = groupOrder[0]
			}
			if _, exists := grouped[key]; !exists {
				groupOrder = append(groupOrder, key)
			}
			grouped[key] = append(grouped[key], harborGroupedTrial{trial: trial})
			continue
		}
		agent, model := extractHarborAgentModel(trial.Result, trial.Config, trial.Trajectory)
		if agent == "" {
			agent = jobDefaultAgent
		}
		if model == "" {
			model = jobDefaultModel
		}
		key := harborGroupKey{agent: agent, model: model}
		if _, exists := grouped[key]; !exists {
			groupOrder = append(groupOrder, key)
		}
		m := mapHarborTrialWithDetails(trial, uint64(len(grouped[key])))
		mappedPtr := &m
		validMapped = append(validMapped, mappedPtr)
		grouped[key] = append(grouped[key], harborGroupedTrial{trial: trial, mapped: mappedPtr})
	}

	reconcileHarborBundleCases(validMapped)

	multiGroup := len(groupOrder) > 1
	batches := make([]ExperimentBatch, 0, len(groupOrder))
	for _, key := range groupOrder {
		trials := grouped[key]
		expName := baseName
		if multiGroup {
			suffix := strings.TrimSpace(strings.Trim(key.agent+"/"+key.model, "/"))
			if suffix != "" {
				expName = baseName + " (" + suffix + ")"
			}
		}

		expEvalID := jobEvalID
		expConfig := jobConfig
		if len(bundle.Trials) == 1 && !expConfig.IsRecorded() {
			expConfig = trials[0].trial.Config
		}
		if expEvalID == nil && len(bundle.Trials) == 1 {
			expEvalID = extractSingleHarborTrialEvalID(trials[0].trial)
		}

		obs := bundle.ObservedNanos
		results := make([]ResultInput, 0, len(trials))
		var minStart, maxEnd *uint64
		for idx, item := range trials {
			if item.trial.ObservedNanos > obs {
				obs = item.trial.ObservedNanos
			}
			if item.trial.RowDecodeError != nil {
				ord := uint64(idx)
				results = append(results, ResultInput{
					Ordinal:  &ord,
					RowError: item.trial.RowDecodeError,
				})
				continue
			}
			res := item.mapped.result
			if res.StartTime != nil && (minStart == nil || *res.StartTime < *minStart) {
				v := *res.StartTime
				minStart = &v
			}
			if res.EndTime != nil && (maxEnd == nil || *res.EndTime > *maxEnd) {
				v := *res.EndTime
				maxEnd = &v
			}
			results = append(results, res)
		}

		start := jobStart
		if start == nil {
			start = minStart
		}
		end := jobEnd
		if end == nil {
			end = maxEnd
		}
		dur := jobDur
		if dur == nil {
			dur = ComputeDuration(start, end)
		}

		var summaryGrades []GradeInput
		if !multiGroup {
			summaryGrades = jobSummaryGrades
		}

		exp := ExperimentBatch{
			Evaluation:        evaluation,
			Name:              expName,
			Source:            "harbor",
			SourceEvalID:      expEvalID,
			SourcePath:        sourcePath,
			Model:             optNonEmpty(key.model),
			Agent:             optNonEmpty(key.agent),
			Config:            expConfig,
			Metadata:          jobMeta,
			ObservedTimestamp: obs,
			StartTime:         start,
			EndTime:           end,
			Duration:          dur,
			SummaryGrades:     summaryGrades,
			Results:           results,
		}
		if !multiGroup {
			applyHarborHeaderTotals(&exp, bundle.JobResult)
		}
		batches = append(batches, exp)
	}
	return batches, nil
}

// MapHarborSingleDocument maps a standalone Harbor result.json or ATIF trajectory.json file.
func MapHarborSingleDocument(doc Value, fileStem string, sourcePath *string, observedNanos uint64) ([]ExperimentBatch, error) {
	if doc.Kind() != KindMap {
		return nil, fmt.Errorf("%w: Harbor JSON document must be an object", ErrInvalidContainer)
	}
	trial := HarborTrialFiles{
		DirName:       fileStem,
		RelPath:       ".",
		ObservedNanos: observedNanos,
	}
	if doc.Field("steps").Kind() == KindArray {
		trial.Trajectory = doc
	} else {
		trial.Result = doc
	}
	bundle := HarborJobBundle{
		RootName:      fileStem,
		ObservedNanos: observedNanos,
		Trials:        []HarborTrialFiles{trial},
	}
	return MapHarborBundle(bundle, sourcePath)
}

func extractHarborEvaluation(bundle HarborJobBundle) string {
	for _, src := range []Value{bundle.JobConfig, bundle.JobResult} {
		if !src.IsRecorded() {
			continue
		}
		if ds := extractDatasetName(src); ds != "" {
			return ds
		}
	}
	for _, t := range bundle.Trials {
		for _, src := range []Value{t.Config, t.Result, t.Trajectory.Field("extra", "metadata")} {
			if ds := extractDatasetName(src); ds != "" {
				return ds
			}
		}
	}
	if len(bundle.Trials) == 1 {
		if tn := OptString(bundle.Trials[0].Result.Field("task_name", "benchmark", "suite")); tn != nil {
			return *tn
		}
	}
	if strings.TrimSpace(bundle.RootName) != "" {
		return strings.TrimSpace(bundle.RootName)
	}
	return "harbor"
}

func extractDatasetName(v Value) string {
	if v.Kind() != KindMap {
		return ""
	}
	if s := OptString(v.Field("dataset_name", "benchmark", "suite", "evaluation")); s != nil {
		return *s
	}
	ds := v.Field("dataset")
	if s := OptString(ds); s != nil {
		return *s
	}
	if ds.Kind() == KindMap {
		if s := OptString(ds.Field("name", "id", "dataset_name")); s != nil {
			return *s
		}
	}
	if datasets, ok := v.Field("datasets").AsArray(); ok && len(datasets) > 0 {
		if s := OptString(datasets[0]); s != nil {
			return *s
		}
		if s := OptString(datasets[0].Field("name", "id", "path")); s != nil {
			return *s
		}
	}
	return ""
}

func extractHarborJobName(bundle HarborJobBundle, fallback string) string {
	for _, src := range []Value{bundle.JobResult, bundle.JobConfig} {
		if s := OptString(src.Field("job_name", "name")); s != nil {
			return *s
		}
	}
	if strings.TrimSpace(bundle.RootName) != "" {
		return strings.TrimSpace(bundle.RootName)
	}
	return fallback
}

func extractHarborJobID(bundle HarborJobBundle) *string {
	for _, src := range []Value{bundle.JobResult, bundle.JobConfig} {
		if id := CleanOptionalID(OptString(src.Field("id", "job_id", "run_id"))); id != nil {
			return id
		}
	}
	return nil
}

func extractSingleHarborTrialEvalID(t HarborTrialFiles) *string {
	if id := CleanOptionalID(OptString(t.Result.Field("id", "trial_id", "trial_name", "run_id"))); id != nil {
		return id
	}
	if id := CleanOptionalID(OptString(t.Trajectory.Field("trajectory_id", "session_id"))); id != nil {
		return id
	}
	return nil
}

func extractHarborAgentModel(result, config, trajectory Value) (string, string) {
	var agent, model string

	agentInfo := result.Field("agent_info")
	if s := OptString(agentInfo.Field("name", "agent_name")); s != nil {
		agent = *s
	}
	if s := OptString(agentInfo.Field("model_info").Field("name", "id")); s != nil {
		model = *s
	}
	if model == "" {
		if s := OptString(agentInfo.Field("model_name", "model")); s != nil {
			model = *s
		}
	}

	if agent == "" {
		if s := OptString(result.Field("agent_name")); s != nil {
			agent = *s
		} else if s := OptString(result.Field("agent")); s != nil {
			agent = *s
		}
	}
	if model == "" {
		if s := OptString(result.Field("model_name", "model")); s != nil {
			model = *s
		}
	}

	cfgAgent := config.Field("agent")
	if agent == "" {
		if s := OptString(cfgAgent); s != nil {
			agent = *s
		} else if s := OptString(cfgAgent.Field("name", "import_path")); s != nil {
			agent = *s
		} else if agents, ok := config.Field("agents").AsArray(); ok && len(agents) > 0 {
			if s := OptString(agents[0].Field("name")); s != nil {
				agent = *s
			}
		}
	}
	if model == "" {
		if s := OptString(cfgAgent.Field("model_name", "model")); s != nil {
			model = *s
		} else if s := OptString(config.Field("model_name", "model")); s != nil {
			model = *s
		} else if agents, ok := config.Field("agents").AsArray(); ok && len(agents) > 0 {
			if s := OptString(agents[0].Field("model_name", "model")); s != nil {
				model = *s
			}
		}
	}

	trajAgent := trajectory.Field("agent")
	if agent == "" {
		if s := OptString(trajAgent); s != nil {
			agent = *s
		} else if s := OptString(trajAgent.Field("name")); s != nil {
			agent = *s
		}
	}
	if model == "" {
		if s := OptString(trajAgent.Field("model_name", "model")); s != nil {
			model = *s
		} else if s := OptString(trajectory.Field("model_name", "model")); s != nil {
			model = *s
		}
	}
	return agent, model
}

func extractHarborJobMetadata(jobResult Value) Value {
	if jobResult.Kind() != KindMap {
		return Unrecorded()
	}
	meta := map[string]Value{}
	for _, k := range []string{"stats", "metrics", "n_total_trials", "n_completed_trials", "n_errors", "metadata"} {
		if v := jobResult.NonNullField(k); v.IsRecorded() {
			meta[k] = v
		}
	}
	if len(meta) == 0 {
		return Unrecorded()
	}
	return MapValue(meta)
}

func isHarborCountKey(k string) bool {
	lower := strings.ToLower(strings.TrimSpace(k))
	if strings.HasPrefix(lower, "n_") {
		return true
	}
	switch lower {
	case "trials", "total_trials", "completed_trials", "errors", "count", "total":
		return true
	default:
		return false
	}
}

func extractHarborSummaryGrades(jobResult Value) []GradeInput {
	if jobResult.Kind() != KindMap {
		return nil
	}
	var grades []GradeInput
	seen := map[string]bool{}
	appendFiniteGrade := func(rawName string, val Value) {
		trimmed := strings.TrimSpace(rawName)
		if trimmed == "" || isHarborCountKey(trimmed) || seen[trimmed] {
			return
		}
		score := OptFloat64(val)
		if score == nil || math.IsNaN(*score) || math.IsInf(*score, 0) {
			return
		}
		seen[trimmed] = true
		grades = append(grades, GradeInput{
			Name:  &trimmed,
			Score: score,
		})
	}

	stats := jobResult.Field("stats", "metrics")
	if m, ok := stats.AsMap(); ok {
		for _, k := range sortedMapKeys(m) {
			if k == "evals" {
				continue
			}
			appendFiniteGrade(k, m[k])
		}
		if evalsMap, hasEvals := m["evals"].AsMap(); hasEvals {
			evalKeys := sortedMapKeys(evalsMap)
			multiEval := len(evalKeys) > 1
			for _, evalKey := range evalKeys {
				metricsVal := evalsMap[evalKey].Field("metrics")
				prefix := ""
				if multiEval {
					prefix = evalKey + "/"
				}
				if mm, isMap := metricsVal.AsMap(); isMap {
					for _, mk := range sortedMapKeys(mm) {
						appendFiniteGrade(prefix+mk, mm[mk])
					}
				} else if marr, isArr := metricsVal.AsArray(); isArr {
					for _, item := range marr {
						im, itemIsMap := item.AsMap()
						if !itemIsMap {
							continue
						}
						if explicitName := OptString(item.Field("name", "metric")); explicitName != nil {
							appendFiniteGrade(prefix+*explicitName, item.Field("value", "score"))
							continue
						}
						for _, mk := range sortedMapKeys(im) {
							appendFiniteGrade(prefix+mk, im[mk])
						}
					}
				}
			}
		}
	}

	if meanReward := OptFloat64(jobResult.Field("mean_reward", "pass_rate", "accuracy")); meanReward != nil &&
		!math.IsNaN(*meanReward) && !math.IsInf(*meanReward, 0) {
		appendFiniteGrade("mean_reward", Float64Value(*meanReward))
	}
	return grades
}

func applyHarborHeaderTotals(exp *ExperimentBatch, jobResult Value) {
	if jobResult.Kind() != KindMap {
		return
	}
	exp.InputTokens = OptUint64(jobResult.Field("n_input_tokens", "input_tokens", "total_input_tokens"))
	exp.OutputTokens = OptUint64(jobResult.Field("n_output_tokens", "output_tokens", "total_output_tokens"))
	exp.TotalTokens = OptUint64(jobResult.Field("n_total_tokens", "total_tokens"))
	cost, currency := extractHarborCost(jobResult)
	exp.Cost = cost
	exp.CostCurrency = currency
	exp.TraceID = OptString(jobResult.Field("trace_id", "otel_trace_id"))
	exp.SpanIDHex, exp.SpanID = extractSpanLink(jobResult.Field("span_id", "otel_span_id"))
}

func extractHarborTiming(v Value) (*uint64, *uint64, *uint64) {
	if v.Kind() != KindMap {
		return nil, nil, nil
	}
	start := ParseTimestampNanos(v.Field("started_at", "start_time", "created_at"))
	end := ParseTimestampNanos(v.Field("finished_at", "completed_at", "end_time"))
	dur := OptUint64(v.Field("duration_ns"))
	if dur == nil {
		dur = ParseMillisToNanos(v.Field("duration_ms", "latency_ms"))
	}
	if dur == nil {
		dur = ParseSecondsToNanos(v.Field("duration_sec", "duration_s", "duration"))
	}
	if dur == nil {
		dur = ComputeDuration(start, end)
	}
	return start, end, dur
}

func extractHarborCost(v Value) (*float64, *string) {
	if v.Kind() != KindMap {
		return nil, nil
	}
	if usd := v.NonNullField("cost_usd", "total_cost_usd"); usd.IsRecorded() {
		if c := OptFloat64(usd); c != nil {
			curr := "USD"
			return c, &curr
		}
	}
	if raw := v.NonNullField("cost", "total_cost"); raw.IsRecorded() {
		if c := OptFloat64(raw); c != nil {
			curr := OptString(v.Field("cost_currency", "currency"))
			return c, curr
		}
	}
	return nil, nil
}

type harborMappedTrial struct {
	result           ResultInput
	taskChecksum     string
	hasExplicitInput bool
	sortKey          string
}

type harborCaseRecord struct {
	caseInput        CaseInput
	taskChecksum     string
	hasExplicitInput bool
	sortKey          string
	origIdx          int
	reconciled       bool
}

type harborCaseGroupKey struct {
	sourceCaseID string
	checksum     string
}

func harborTrialSortKey(relPath, dirName string) string {
	if trimmed := strings.TrimSpace(relPath); trimmed != "" && trimmed != "." {
		return trimmed
	}
	return strings.TrimSpace(dirName)
}

func extractHarborTaskName(res, cfg, traj Value, dirName string) *string {
	taskName := OptString(res.Field("task_name", "task_id", "problem_id"))
	if taskName == nil {
		taskName = OptString(cfg.Field("task_name", "task_id", "problem_id"))
	}
	if taskName == nil {
		taskName = OptString(traj.Field("extra", "metadata").Field("task_name", "task_id", "problem_id"))
	}
	if taskName == nil && strings.TrimSpace(dirName) != "" {
		stripped := stripHarborTrialSuffix(dirName)
		if stripped != "" {
			taskName = &stripped
		}
	}
	return taskName
}

func extractHarborCaseInput(res, cfg, traj Value, dirName string) (CaseInput, bool) {
	taskName := extractHarborTaskName(res, cfg, traj, dirName)
	explicitInput := firstRecorded(
		res.NonNullField("instruction", "prompt", "input", "task_instruction"),
		cfg.NonNullField("instruction", "prompt", "input", "task_instruction"),
	)
	hasExplicitInput := explicitInput.IsRecorded()
	inputVal := explicitInput
	if !hasExplicitInput {
		inputVal = extractFirstATIFUserPrompt(traj)
	}
	targetVal := firstRecorded(
		res.NonNullField("target", "expected", "ground_truth"),
		cfg.NonNullField("target", "expected", "ground_truth"),
	)
	caseMeta := extractHarborCaseMetadata(res, cfg, traj)
	return CaseInput{
		SourceCaseID: CleanOptionalID(taskName),
		Name:         taskName,
		Input:        inputVal,
		Target:       targetVal,
		Metadata:     caseMeta,
	}, hasExplicitInput
}

// reconcileHarborBundleCases aligns sibling trials of the same Harbor task across the bundle
// so errored repeats or differing trajectory timestamps share one CaseID.
func reconcileHarborBundleCases(mapped []*harborMappedTrial) {
	if len(mapped) <= 1 {
		return
	}
	records := make([]*harborCaseRecord, len(mapped))
	for i, m := range mapped {
		records[i] = &harborCaseRecord{
			caseInput:        m.result.Case,
			taskChecksum:     m.taskChecksum,
			hasExplicitInput: m.hasExplicitInput,
			sortKey:          m.sortKey,
			origIdx:          i,
		}
	}
	reconcileHarborCaseRecords(records)
	for i, rec := range records {
		mapped[i].result.Case = rec.caseInput
	}
}

// reconcileHarborCaseRecords computes canonical Input, Target, Name, and unioned Metadata
// for each Harbor task group (splitting only when >= 2 distinct non-empty task_checksum values exist).
func reconcileHarborCaseRecords(records []*harborCaseRecord) {
	if len(records) <= 1 {
		return
	}

	checksumsByCase := make(map[string]map[string]bool)
	for _, rec := range records {
		cleanID := CleanOptionalID(rec.caseInput.SourceCaseID)
		if cleanID == nil || rec.taskChecksum == "" {
			continue
		}
		set := checksumsByCase[*cleanID]
		if set == nil {
			set = map[string]bool{}
			checksumsByCase[*cleanID] = set
		}
		set[rec.taskChecksum] = true
	}

	var groupOrder []harborCaseGroupKey
	groups := make(map[harborCaseGroupKey][]*harborCaseRecord)
	for _, rec := range records {
		cleanID := CleanOptionalID(rec.caseInput.SourceCaseID)
		if cleanID == nil {
			continue
		}
		key := harborCaseGroupKey{sourceCaseID: *cleanID}
		if len(checksumsByCase[*cleanID]) >= 2 {
			key.checksum = rec.taskChecksum
		}
		if _, exists := groups[key]; !exists {
			groupOrder = append(groupOrder, key)
		}
		groups[key] = append(groups[key], rec)
	}

	for _, key := range groupOrder {
		members := groups[key]
		if len(members) <= 1 {
			continue
		}
		sort.Slice(members, func(i, j int) bool {
			if members[i].sortKey != members[j].sortKey {
				return members[i].sortKey < members[j].sortKey
			}
			return members[i].origIdx < members[j].origIdx
		})

		var explicitInput, trajInput, canonicalTarget Value
		var canonicalName *string
		var firstNonMapMeta Value
		mergedMeta := map[string]Value{}

		for _, m := range members {
			c := m.caseInput
			if m.hasExplicitInput {
				if !explicitInput.IsRecorded() && c.Input.IsRecorded() {
					explicitInput = c.Input
				}
			} else if !trajInput.IsRecorded() && c.Input.IsRecorded() {
				trajInput = c.Input
			}
			if !canonicalTarget.IsRecorded() && c.Target.IsRecorded() {
				canonicalTarget = c.Target
			}
			if canonicalName == nil {
				canonicalName = CleanOptionalID(c.Name)
			}
			if c.Metadata.Kind() == KindMap {
				if metaMap, ok := c.Metadata.AsMap(); ok {
					for _, mk := range sortedMapKeys(metaMap) {
						val := metaMap[mk]
						if !val.IsRecorded() {
							continue
						}
						if _, exists := mergedMeta[mk]; !exists {
							mergedMeta[mk] = val
						}
					}
				}
			} else if c.Metadata.IsRecorded() && !firstNonMapMeta.IsRecorded() {
				firstNonMapMeta = c.Metadata
			}
		}

		canonicalInput := explicitInput
		if !canonicalInput.IsRecorded() {
			canonicalInput = trajInput
		}

		canonicalMeta := Unrecorded()
		if len(mergedMeta) > 0 {
			canonicalMeta = MapValue(mergedMeta)
		} else if firstNonMapMeta.IsRecorded() {
			canonicalMeta = firstNonMapMeta
		}

		cleanID := key.sourceCaseID
		for _, m := range members {
			m.caseInput.SourceCaseID = &cleanID
			m.caseInput.Input = canonicalInput
			m.caseInput.Target = canonicalTarget
			m.caseInput.Name = canonicalName
			m.caseInput.Metadata = canonicalMeta
			m.reconciled = true
		}
	}
}

func mapHarborTrial(trial HarborTrialFiles, ordinal uint64) ResultInput {
	return mapHarborTrialWithDetails(trial, ordinal).result
}

func mapHarborTrialWithDetails(trial HarborTrialFiles, ordinal uint64) harborMappedTrial {
	res := trial.Result
	cfg := trial.Config
	traj := trial.Trajectory

	caseInput, hasExplicitInput := extractHarborCaseInput(res, cfg, traj, trial.DirName)
	return harborMappedTrial{
		result:           mapHarborTrialWithCase(trial, caseInput, ordinal),
		taskChecksum:     derefTrim(OptString(res.Field("task_checksum"))),
		hasExplicitInput: hasExplicitInput,
		sortKey:          harborTrialSortKey(trial.RelPath, trial.DirName),
	}
}

func mapHarborTrialWithCase(trial HarborTrialFiles, caseInput CaseInput, ordinal uint64) ResultInput {
	res := trial.Result
	traj := trial.Trajectory

	sourceResultID := CleanOptionalID(OptString(res.Field("trial_name", "trial_id", "id")))
	if sourceResultID == nil {
		sourceResultID = CleanOptionalID(OptString(traj.Field("trajectory_id", "session_id")))
	}
	if sourceResultID == nil && trial.RelPath != "." && trial.RelPath != "" {
		rel := trial.RelPath
		sourceResultID = &rel
	}

	repeatIdx := OptUint64(res.Field("trial_index", "repeat_index", "attempt", "n_attempt"))
	if repeatIdx == nil {
		if epoch := OptUint64(res.Field("epoch")); epoch != nil && *epoch >= 1 {
			r := *epoch - 1
			repeatIdx = &r
		}
	}

	agentRes := res.Field("agent_result")
	finalMetrics := traj.Field("final_metrics", "metrics")

	inTokens := firstUint64(
		agentRes.Field("n_input_tokens", "input_tokens", "prompt_tokens"),
		res.Field("n_input_tokens", "input_tokens", "prompt_tokens"),
		finalMetrics.Field("total_prompt_tokens", "prompt_tokens", "input_tokens"),
	)
	outTokens := firstUint64(
		agentRes.Field("n_output_tokens", "output_tokens", "completion_tokens"),
		res.Field("n_output_tokens", "output_tokens", "completion_tokens"),
		finalMetrics.Field("total_completion_tokens", "completion_tokens", "output_tokens"),
	)
	totalTokens := firstUint64(
		agentRes.Field("n_total_tokens", "total_tokens"),
		res.Field("n_total_tokens", "total_tokens"),
		finalMetrics.Field("total_tokens"),
	)

	cost, costCurrency := extractHarborCost(agentRes)
	if cost == nil {
		cost, costCurrency = extractHarborCost(res)
	}
	if cost == nil {
		cost, costCurrency = extractHarborCost(finalMetrics)
	}

	steps, trajFirstTS, trajLastTS, lastAgentMsg := mapATIFTrajectorySteps(traj, trial.SubagentTrajectories)

	start, end, dur := extractHarborTiming(res)
	if start == nil {
		start, _, _ = extractHarborTiming(agentRes)
	}
	if start == nil {
		start = trajFirstTS
	}
	if end == nil {
		_, end, _ = extractHarborTiming(agentRes)
	}
	if end == nil {
		end = trajLastTS
	}
	if dur == nil {
		dur = ComputeDuration(start, end)
	}

	outputVal := firstRecorded(
		agentRes.NonNullField("output", "final_output", "response", "answer"),
		res.NonNullField("output", "final_output", "response", "answer"),
		lastAgentMsg,
	)

	grades := extractHarborTrialGrades(res, trial.RewardJSON, trial.RewardText)
	hasRewardDetails := isHarborRewardDetails(trial.RewardDetails)
	if hasRewardDetails {
		applyHarborRewardDetailExplanations(grades, trial.RewardDetails)
	}
	status, errMsg := extractHarborStatusAndError(res, agentRes, grades)

	traceID := firstString(
		res.Field("trace_id", "otel_trace_id"),
		agentRes.Field("trace_id", "otel_trace_id"),
		traj.Field("trace_id", "otel_trace_id"),
		traj.Field("extra", "metadata").Field("trace_id", "otel_trace_id"),
	)
	spanHex, spanNum := extractSpanLink(firstRecorded(
		res.NonNullField("span_id", "otel_span_id"),
		agentRes.NonNullField("span_id", "otel_span_id"),
		traj.NonNullField("span_id", "otel_span_id"),
		traj.Field("extra", "metadata").NonNullField("span_id", "otel_span_id"),
	))

	extrasMap := map[string]Value{}
	for _, k := range []string{"agent_execution", "verifier_execution", "environment_setup", "exception_info"} {
		if v := res.NonNullField(k); v.IsRecorded() {
			extrasMap[k] = v
		}
	}
	if v := agentRes.NonNullField("n_cache_tokens", "cache_tokens"); v.IsRecorded() {
		extrasMap["cache_tokens"] = v
	}
	if v := agentRes.NonNullField("metadata"); v.IsRecorded() {
		extrasMap["agent_metadata"] = v
	}
	if hasRewardDetails {
		extrasMap["reward_details"] = trial.RewardDetails
	}
	var extras Value
	if len(extrasMap) > 0 {
		extras = MapValue(extrasMap)
	}

	var obsPtr *uint64
	if end != nil {
		obsPtr = end
	} else if trial.ObservedNanos > 0 {
		obs := trial.ObservedNanos
		obsPtr = &obs
	}

	ord := ordinal
	return ResultInput{
		Case:              caseInput,
		SourceResultID:    sourceResultID,
		RepeatIndex:       repeatIdx,
		Ordinal:           &ord,
		Status:            status,
		ErrorMessage:      errMsg,
		Output:            outputVal,
		ObservedTimestamp: obsPtr,
		StartTime:         start,
		EndTime:           end,
		Duration:          dur,
		InputTokens:       inTokens,
		OutputTokens:      outTokens,
		TotalTokens:       totalTokens,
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

func stripHarborTrialSuffix(dirName string) string {
	trimmed := strings.TrimSpace(dirName)
	if idx := strings.LastIndex(trimmed, "__"); idx > 0 {
		return trimmed[:idx]
	}
	return trimmed
}

func extractHarborCaseMetadata(res, cfg, traj Value) Value {
	meta := map[string]Value{}
	for _, src := range []Value{cfg, res, traj.Field("extra", "metadata")} {
		if src.Kind() != KindMap {
			continue
		}
		for _, k := range []string{"difficulty", "category", "domain", "tags", "environment", "task_metadata", "orca_category"} {
			if v := src.NonNullField(k); v.IsRecorded() {
				if _, exists := meta[k]; !exists {
					meta[k] = v
				}
			}
		}
	}
	if len(meta) == 0 {
		return Unrecorded()
	}
	return MapValue(meta)
}

func extractHarborStatusAndError(res, agentRes Value, grades []GradeInput) (*string, *string) {
	var errMsg *string
	exc := res.NonNullField("exception_info")
	if exc.Kind() == KindMap {
		errMsg = firstString(
			exc.Field("exception_message", "message", "error"),
			exc.Field("exception_type", "type"),
		)
	} else if s := OptString(exc); s != nil {
		errMsg = s
	}
	if errMsg == nil {
		errMsg = firstString(
			res.Field("error", "error_message"),
			agentRes.Field("error", "error_message"),
		)
	}

	explicitStatus := OptString(res.Field("status"))
	if errMsg != nil {
		if explicitStatus != nil {
			return explicitStatus, errMsg
		}
		st := "error"
		return &st, errMsg
	}
	if explicitStatus != nil {
		return explicitStatus, nil
	}
	for _, g := range grades {
		if g.Passed != nil {
			if *g.Passed {
				st := "passed"
				return &st, nil
			}
			st := "failed"
			return &st, nil
		}
	}
	st := "completed"
	return &st, nil
}

func extractHarborTrialGrades(res, rewardJSON Value, rewardText *string) []GradeInput {
	var grades []GradeInput
	seen := map[string]bool{}
	grader := "verifier"

	verifier := res.Field("verifier_result")
	explanation := OptString(verifier.Field("explanation", "reason", "output"))

	appendMetricMap := func(m map[string]Value) {
		for _, k := range sortedMapKeys(m) {
			if seen[k] {
				continue
			}
			g, ok := harborValueToGrade(k, grader, m[k], explanation)
			if ok {
				seen[k] = true
				grades = append(grades, g)
			}
		}
	}

	if rewardsMap, ok := verifier.Field("rewards").AsMap(); ok {
		appendMetricMap(rewardsMap)
	}
	if !seen["reward"] {
		if g, ok := harborValueToGrade("reward", grader, verifier.NonNullField("reward", "score"), explanation); ok {
			seen["reward"] = true
			grades = append(grades, g)
		}
	}
	if rewardsMap, ok := res.Field("rewards").AsMap(); ok {
		appendMetricMap(rewardsMap)
	}
	if !seen["reward"] {
		if g, ok := harborValueToGrade("reward", grader, res.NonNullField("reward", "score"), explanation); ok {
			seen["reward"] = true
			grades = append(grades, g)
		}
	}

	if rewardJSON.IsRecorded() && rewardJSON.Kind() != KindNull {
		if m, ok := rewardJSON.AsMap(); ok {
			// Check if reward.json is itself a single grade object {"reward": 1.0, "explanation": "..."} or metric dictionary.
			rewExp := OptString(m["explanation"])
			if rewExp == nil {
				rewExp = explanation
			}
			for _, k := range sortedMapKeys(m) {
				if k == "explanation" || k == "reason" || k == "metadata" || seen[k] {
					continue
				}
				if g, ok := harborValueToGrade(k, grader, m[k], rewExp); ok {
					seen[k] = true
					grades = append(grades, g)
				}
			}
		} else if !seen["reward"] {
			if g, ok := harborValueToGrade("reward", grader, rewardJSON, explanation); ok {
				seen["reward"] = true
				grades = append(grades, g)
			}
		}
	}

	if rewardText != nil && *rewardText != "" && !seen["reward"] {
		if parsed, err := strconv.ParseFloat(strings.TrimSpace(*rewardText), 64); err == nil {
			name := "reward"
			var passed *bool
			if parsed == 1.0 {
				p := true
				passed = &p
			} else if parsed == 0.0 {
				p := false
				passed = &p
			}
			grades = append(grades, GradeInput{
				Name:        &name,
				Grader:      &grader,
				Score:       &parsed,
				Passed:      passed,
				Explanation: explanation,
			})
		}
	}
	return grades
}

func harborValueToGrade(metricName, defaultGrader string, v Value, fallbackExp *string) (GradeInput, bool) {
	if !v.IsRecorded() || v.Kind() == KindNull {
		return GradeInput{}, false
	}
	name := metricName
	grader := defaultGrader
	if m, ok := v.AsMap(); ok {
		score := OptFloat64(v.Field("score", "value", "reward"))
		passed := OptBool(v.Field("passed", "pass", "success"))
		exp := firstString(v.Field("explanation", "reason"), Value{})
		if exp == nil {
			exp = fallbackExp
		}
		if g := OptString(v.Field("grader")); g != nil {
			grader = *g
		}
		if score == nil && passed == nil {
			return GradeInput{}, false
		}
		extras := copyWithoutKeys(m, "score", "value", "reward", "passed", "pass", "success", "explanation", "reason", "grader")
		return GradeInput{
			Name:        &name,
			Grader:      &grader,
			Passed:      passed,
			Score:       score,
			Explanation: exp,
			Extras:      extras,
		}, true
	}
	if b, ok := v.AsBool(); ok {
		return GradeInput{
			Name:        &name,
			Grader:      &grader,
			Passed:      &b,
			Explanation: fallbackExp,
		}, true
	}
	if f := OptFloat64(v); f != nil {
		var passed *bool
		if name == "reward" && (*f == 1.0 || *f == 0.0) {
			p := *f == 1.0
			passed = &p
		}
		return GradeInput{
			Name:        &name,
			Grader:      &grader,
			Passed:      passed,
			Score:       f,
			Explanation: fallbackExp,
		}, true
	}
	return GradeInput{}, false
}

func extractFirstATIFUserPrompt(traj Value) Value {
	steps, ok := traj.Field("steps").AsArray()
	if !ok {
		return Unrecorded()
	}
	for _, step := range steps {
		src := strings.ToLower(derefTrim(OptString(step.Field("source", "role"))))
		if src == "user" {
			if msg := step.NonNullField("message", "content"); msg.IsRecorded() {
				return msg
			}
		}
	}
	for _, step := range steps {
		src := strings.ToLower(derefTrim(OptString(step.Field("source", "role"))))
		if src == "system" {
			if msg := step.NonNullField("message", "content"); msg.IsRecorded() {
				return msg
			}
		}
	}
	return Unrecorded()
}

type atifObservationResult struct {
	output        Value
	status        *string
	errMsg        *string
	extras        Value
	subagentRefs  []Value
	sourceCallID  *string
	sourceStepIdx int
	consumed      bool
}

type harborATIFWalkState struct {
	out           []StepInput
	firstTS       *uint64
	lastTS        *uint64
	lastAgentMsg  Value
	nextOrdinal   uint64
	subagentTrajs map[string]Value
	activeSubRefs map[string]bool
}

func (w *harborATIFWalkState) noteTiming(ts, endTS *uint64) {
	if ts != nil && (w.firstTS == nil || *ts < *w.firstTS) {
		v := *ts
		w.firstTS = &v
	}
	stepEnd := endTS
	if stepEnd == nil {
		stepEnd = ts
	}
	if stepEnd != nil && (w.lastTS == nil || *stepEnd > *w.lastTS) {
		v := *stepEnd
		w.lastTS = &v
	}
}

func extractATIFStepRef(v Value, keys ...string) *string {
	field := v.Field(keys...)
	if s := CleanOptionalID(OptString(field)); s != nil {
		return s
	}
	if i, isInt := field.AsInt64(); isInt {
		formatted := fmt.Sprintf("step_%d", i)
		return &formatted
	}
	return nil
}

func qualifyHarborStepRef(prefix string, ref *string) *string {
	if ref == nil {
		return nil
	}
	if prefix == "" {
		return ref
	}
	qualified := prefix + *ref
	return &qualified
}

func extractATIFSubagentRefs(v Value) []Value {
	refVal := v.Field("subagent_trajectory_ref")
	if !refVal.IsRecorded() || refVal.Kind() == KindNull {
		return nil
	}
	switch refVal.Kind() {
	case KindMap:
		return []Value{refVal}
	case KindArray:
		items, ok := refVal.AsArray()
		if !ok {
			return nil
		}
		var refs []Value
		for _, item := range items {
			if item.Kind() == KindMap {
				refs = append(refs, item)
			}
		}
		return refs
	default:
		return nil
	}
}

func resolveATIFSubagentTrajectory(ref Value, subagentTrajs map[string]Value) (Value, string) {
	if ref.Kind() != KindMap {
		return Unrecorded(), ""
	}
	sessionID := derefTrim(OptString(ref.Field("session_id")))
	if steps := ref.Field("steps"); steps.Kind() == KindArray {
		return ref, sessionID
	}
	if nested := ref.Field("trajectory"); nested.Kind() == KindMap && nested.Field("steps").Kind() == KindArray {
		return nested, sessionID
	}
	if rawPath := OptString(ref.Field("trajectory_path", "path")); rawPath != nil {
		if len(subagentTrajs) > 0 {
			if traj, ok := subagentTrajs[*rawPath]; ok {
				if sessionID == "" {
					sessionID = derefTrim(OptString(traj.Field("session_id", "trajectory_id")))
				}
				return traj, *rawPath
			}
			slashed := strings.TrimSpace(strings.ReplaceAll(*rawPath, "\\", "/"))
			if traj, ok := subagentTrajs[slashed]; ok {
				return traj, slashed
			}
		}
		return Unrecorded(), *rawPath
	}
	return Unrecorded(), sessionID
}

// mapATIFTrajectorySteps converts ATIF trajectory.json steps (agent turns, tool calls, and observations) into StepInputs.
func mapATIFTrajectorySteps(traj Value, subagentTrajs map[string]Value) ([]StepInput, *uint64, *uint64, Value) {
	state := &harborATIFWalkState{
		lastAgentMsg:  Unrecorded(),
		subagentTrajs: subagentTrajs,
		activeSubRefs: map[string]bool{},
	}
	state.mapTrajectory(traj, "", "", "", nil, true, 0)
	return state.out, state.firstTS, state.lastTS, state.lastAgentMsg
}

func (w *harborATIFWalkState) appendSubagentTrajectory(
	ref Value,
	parentLocalKey string,
	keyPrefix string,
	idPrefix string,
	refIdx int,
	depth int,
) {
	if depth >= 8 {
		return
	}
	subTraj, refIdentity := resolveATIFSubagentTrajectory(ref, w.subagentTrajs)
	if !subTraj.IsRecorded() || subTraj.Field("steps").Kind() != KindArray {
		return
	}
	if refIdentity != "" {
		if w.activeSubRefs[refIdentity] {
			return
		}
		w.activeSubRefs[refIdentity] = true
		defer delete(w.activeSubRefs, refIdentity)
	}
	sessionLabel := derefTrim(OptString(ref.Field("session_id")))
	if sessionLabel == "" {
		sessionLabel = derefTrim(OptString(subTraj.Field("session_id", "trajectory_id")))
	}
	if sessionLabel == "" {
		sessionLabel = fmt.Sprintf("r%d", refIdx)
	}
	subKeyPrefix := fmt.Sprintf("%ssub_%d_", keyPrefix, refIdx)
	subIDPrefix := fmt.Sprintf("%ssub:%s:", idPrefix, sessionLabel)
	w.mapTrajectory(subTraj, subKeyPrefix, subIDPrefix, parentLocalKey, nil, false, depth+1)
}

func (w *harborATIFWalkState) mapTrajectory(
	traj Value,
	keyPrefix string,
	idPrefix string,
	defaultParentLocalKey string,
	defaultParentStepID *string,
	captureFinalMsg bool,
	depth int,
) {
	rawSteps, ok := traj.Field("steps").AsArray()
	if !ok || len(rawSteps) == 0 {
		return
	}

	// Pre-index observations keyed by tool_call_id / source_call_id across all steps so
	// separate environment/tool turns still pair cleanly with their originating tool_call.
	obsByCallID := map[string]*atifObservationResult{}
	for stepIdx, rawStep := range rawSteps {
		if rawStep.Kind() != KindMap {
			continue
		}
		src := strings.ToLower(derefTrim(OptString(rawStep.Field("source", "role"))))
		obsIdx := -1
		if src != "agent" && src != "assistant" && src != "model" {
			obsIdx = stepIdx
		}
		collectATIFObservationByID(rawStep.Field("observation"), obsByCallID, obsIdx)
		if src == "tool" || src == "environment" {
			if callID := OptString(rawStep.Field("tool_call_id", "source_call_id")); callID != nil {
				if _, exists := obsByCallID[*callID]; !exists {
					res := parseATIFSingleObservation(rawStep)
					res.sourceCallID = callID
					res.sourceStepIdx = stepIdx
					obsByCallID[*callID] = &res
				}
			}
		}
	}

	consumedRawSteps := map[int]bool{}
	toolLocalByCallID := map[string]string{}

	for idx, rawStep := range rawSteps {
		if rawStep.Kind() != KindMap {
			continue
		}
		ts := ParseTimestampNanos(rawStep.Field("timestamp", "started_at", "start_time"))
		endTS := ParseTimestampNanos(rawStep.Field("finished_at", "end_time"))
		w.noteTiming(ts, endTS)

		src := strings.ToLower(derefTrim(OptString(rawStep.Field("source", "role"))))
		if src == "user" || src == "system" {
			continue
		}

		rawStepID := extractATIFStepRef(rawStep, "step_id", "id")
		stepIDStr := qualifyHarborStepRef(idPrefix, rawStepID)
		explicitParentID := qualifyHarborStepRef(idPrefix, extractATIFStepRef(rawStep, "parent_step_id", "parentStepID", "parent_id"))

		msg := rawStep.NonNullField("message", "content")
		reasoning := rawStep.NonNullField("reasoning_content", "thought", "reasoning")
		metrics := rawStep.Field("metrics", "usage")
		toolCalls, hasToolCalls := rawStep.Field("tool_calls").AsArray()
		localObs := parseATIFLocalObservations(rawStep.Field("observation"))

		isAgentTurn := src == "agent" || src == "assistant" || src == "model" ||
			(src == "" && (msg.IsRecorded() || reasoning.IsRecorded() || metrics.IsRecorded() || (hasToolCalls && len(toolCalls) > 0)))

		if captureFinalMsg && isAgentTurn && msg.IsRecorded() {
			w.lastAgentMsg = msg
		}

		turnParentStepID := explicitParentID
		turnParentLocalKey := ""
		if turnParentStepID == nil {
			turnParentStepID = defaultParentStepID
			turnParentLocalKey = defaultParentLocalKey
		}

		var modelLocalKey string
		if isAgentTurn && (msg.IsRecorded() || reasoning.IsRecorded() || metrics.IsRecorded() || !hasToolCalls || len(toolCalls) > 0) {
			ord := w.nextOrdinal
			w.nextOrdinal++
			kind := "model"
			name := firstString(
				rawStep.Field("model_name", "model"),
				traj.Field("agent").Field("model_name", "model"),
				traj.Field("model_name", "model"),
			)
			if name == nil {
				n := "agent_turn"
				name = &n
			}
			inTok := OptUint64(metrics.Field("prompt_tokens", "input_tokens", "n_input_tokens"))
			outTok := OptUint64(metrics.Field("completion_tokens", "output_tokens", "n_output_tokens"))
			totTok := OptUint64(metrics.Field("total_tokens", "n_total_tokens"))
			cost, curr := extractHarborCost(metrics)
			dur := ParseMillisToNanos(metrics.Field("latency_ms", "duration_ms"))
			if dur == nil {
				dur = ParseSecondsToNanos(metrics.Field("duration_sec", "duration_s"))
			}
			if dur == nil {
				dur = ComputeDuration(ts, endTS)
			}

			extrasMap := map[string]Value{}
			if reasoning.IsRecorded() {
				extrasMap["reasoning_content"] = reasoning
			}
			if cached := metrics.NonNullField("cached_tokens", "cache_read_tokens"); cached.IsRecorded() {
				extrasMap["cached_tokens"] = cached
			}
			if extra := rawStep.NonNullField("extra"); extra.IsRecorded() {
				extrasMap["extra"] = extra
			}
			var stepExtras Value
			if len(extrasMap) > 0 {
				stepExtras = MapValue(extrasMap)
			}

			traceID := OptString(rawStep.Field("trace_id"))
			spanHex, spanNum := extractSpanLink(rawStep.Field("span_id"))
			modelLocalKey = fmt.Sprintf("%sturn#%d", keyPrefix, idx)

			w.out = append(w.out, StepInput{
				SourceStepID:      stepIDStr,
				ParentStepID:      turnParentStepID,
				Ordinal:           &ord,
				Kind:              &kind,
				Name:              name,
				Output:            msg,
				ObservedTimestamp: ts,
				StartTime:         ts,
				EndTime:           endTS,
				Duration:          dur,
				InputTokens:       inTok,
				OutputTokens:      outTok,
				TotalTokens:       totTok,
				Cost:              cost,
				CostCurrency:      curr,
				TraceID:           traceID,
				SpanIDHex:         spanHex,
				SpanID:            spanNum,
				Extras:            stepExtras,
				localKey:          modelLocalKey,
				parentLocalKey:    turnParentLocalKey,
			})
		}

		if hasToolCalls && len(toolCalls) > 0 {
			for tcIdx, tc := range toolCalls {
				ord := w.nextOrdinal
				w.nextOrdinal++
				kind := "tool"
				rawCallID := CleanOptionalID(OptString(tc.Field("tool_call_id", "id")))
				callID := qualifyHarborStepRef(idPrefix, rawCallID)
				fnObj := tc.Field("function")
				toolName := firstString(
					tc.Field("function_name", "name", "tool"),
					fnObj.Field("name"),
				)
				args := firstRecorded(
					tc.NonNullField("arguments", "input", "args"),
					fnObj.NonNullField("arguments", "input"),
				)

				var matched *atifObservationResult
				if rawCallID != nil {
					if byID, found := obsByCallID[*rawCallID]; found {
						byID.consumed = true
						if byID.sourceStepIdx >= 0 {
							consumedRawSteps[byID.sourceStepIdx] = true
						}
						matched = byID
					}
				}
				if matched == nil && tcIdx < len(localObs) && !localObs[tcIdx].consumed {
					localObs[tcIdx].consumed = true
					matched = &localObs[tcIdx]
				}

				tcExplicitParent := qualifyHarborStepRef(idPrefix, extractATIFStepRef(tc, "parent_step_id", "parentStepID", "parent_id"))
				tcParentStepID := tcExplicitParent
				tcParentLocalKey := ""
				if tcParentStepID == nil {
					tcParentStepID = turnParentStepID
					tcParentLocalKey = turnParentLocalKey
				}
				tcExplicitTurn := qualifyHarborStepRef(idPrefix, extractATIFStepRef(tc, "turn_step_id", "turnStepID", "model_step_id", "modelStepID"))
				tcTurnLocalKey := ""
				if tcExplicitTurn == nil && modelLocalKey != "" {
					tcTurnLocalKey = modelLocalKey
				}

				toolLocalKey := fmt.Sprintf("%stool#%d#%d", keyPrefix, idx, tcIdx)
				if rawCallID != nil {
					toolLocalByCallID[*rawCallID] = toolLocalKey
				}

				step := StepInput{
					SourceStepID:      callID,
					ParentStepID:      tcParentStepID,
					TurnStepID:        tcExplicitTurn,
					Ordinal:           &ord,
					Kind:              &kind,
					Name:              toolName,
					Input:             args,
					ObservedTimestamp: ts,
					StartTime:         ts,
					localKey:          toolLocalKey,
					parentLocalKey:    tcParentLocalKey,
					turnLocalKey:      tcTurnLocalKey,
				}
				subRefs := extractATIFSubagentRefs(tc)
				if matched != nil {
					step.Output = matched.output
					step.Status = matched.status
					step.ErrorMessage = matched.errMsg
					step.Extras = matched.extras
					if len(matched.subagentRefs) > 0 {
						subRefs = append(subRefs, matched.subagentRefs...)
					}
				}
				w.out = append(w.out, step)

				for refIdx, ref := range subRefs {
					w.appendSubagentTrajectory(ref, toolLocalKey, fmt.Sprintf("%s#%d#%d_", keyPrefix, idx, tcIdx), idPrefix, refIdx, depth)
				}
			}
			continue
		}

		// Standalone observation or environment feedback turn not already consumed by tool_call_id.
		if src == "environment" || src == "tool" || rawStep.Field("observation").IsRecorded() {
			if consumedRawSteps[idx] {
				continue
			}
			allConsumed := len(localObs) > 0
			for _, lo := range localObs {
				if !lo.consumed {
					allConsumed = false
					break
				}
			}
			if allConsumed {
				continue
			}
			obs := parseATIFSingleObservation(rawStep)
			if obs.output.IsRecorded() || obs.errMsg != nil || len(obs.subagentRefs) > 0 {
				ord := w.nextOrdinal
				w.nextOrdinal++
				kind := "observation"
				name := OptString(rawStep.Field("name", "tool_name"))
				if name == nil {
					n := fmt.Sprintf("observation_%d", idx+1)
					name = &n
				}
				obsCallID := CleanOptionalID(firstString(
					rawStep.Field("tool_call_id", "source_call_id"),
					rawStep.Field("observation").Field("source_call_id", "tool_call_id"),
				))
				if obsCallID == nil && obs.sourceCallID != nil {
					obsCallID = CleanOptionalID(obs.sourceCallID)
				}
				var obsParentStepID *string
				var obsParentLocalKey string
				if explicitParentID != nil {
					obsParentStepID = explicitParentID
				} else if obsCallID != nil {
					if toolKey, found := toolLocalByCallID[*obsCallID]; found {
						obsParentLocalKey = toolKey
					} else {
						obsParentStepID = defaultParentStepID
						obsParentLocalKey = defaultParentLocalKey
					}
				} else {
					obsParentStepID = defaultParentStepID
					obsParentLocalKey = defaultParentLocalKey
				}

				obsExplicitTurn := qualifyHarborStepRef(idPrefix, extractATIFStepRef(rawStep, "turn_step_id", "turnStepID", "model_step_id", "modelStepID"))
				obsLocalKey := fmt.Sprintf("%sobs#%d", keyPrefix, idx)
				w.out = append(w.out, StepInput{
					SourceStepID:      stepIDStr,
					ParentStepID:      obsParentStepID,
					TurnStepID:        obsExplicitTurn,
					Ordinal:           &ord,
					Kind:              &kind,
					Name:              name,
					Status:            obs.status,
					ErrorMessage:      obs.errMsg,
					Output:            obs.output,
					ObservedTimestamp: ts,
					StartTime:         ts,
					Extras:            obs.extras,
					localKey:          obsLocalKey,
					parentLocalKey:    obsParentLocalKey,
				})
				subRefs := append(extractATIFSubagentRefs(rawStep), obs.subagentRefs...)
				for refIdx, ref := range subRefs {
					w.appendSubagentTrajectory(ref, obsLocalKey, fmt.Sprintf("%sobs#%d_", keyPrefix, idx), idPrefix, refIdx, depth)
				}
			}
		}
	}
}

func collectATIFObservationByID(obsVal Value, dest map[string]*atifObservationResult, stepIdx int) {
	if obsVal.Kind() != KindMap {
		return
	}
	if results, ok := obsVal.Field("results").AsArray(); ok {
		for _, item := range results {
			if id := OptString(item.Field("source_call_id", "tool_call_id", "id")); id != nil {
				if _, exists := dest[*id]; !exists {
					parsed := parseATIFSingleObservation(item)
					parsed.sourceCallID = id
					parsed.sourceStepIdx = stepIdx
					dest[*id] = &parsed
				}
			}
		}
	} else if id := OptString(obsVal.Field("source_call_id", "tool_call_id", "id")); id != nil {
		if _, exists := dest[*id]; !exists {
			parsed := parseATIFSingleObservation(obsVal)
			parsed.sourceCallID = id
			parsed.sourceStepIdx = stepIdx
			dest[*id] = &parsed
		}
	}
}

func parseATIFLocalObservations(obsVal Value) []atifObservationResult {
	if !obsVal.IsRecorded() || obsVal.Kind() == KindNull {
		return nil
	}
	if results, ok := obsVal.Field("results").AsArray(); ok {
		out := make([]atifObservationResult, 0, len(results))
		for _, item := range results {
			out = append(out, parseATIFSingleObservation(item))
		}
		return out
	}
	return []atifObservationResult{parseATIFSingleObservation(obsVal)}
}

func parseATIFSingleObservation(v Value) atifObservationResult {
	if v.Kind() != KindMap {
		return atifObservationResult{output: v, sourceStepIdx: -1}
	}
	if nested := v.NonNullField("observation"); nested.IsRecorded() && !v.Field("content", "output", "stdout").IsRecorded() {
		local := parseATIFLocalObservations(nested)
		if len(local) > 0 {
			res := local[0]
			if len(res.subagentRefs) == 0 {
				res.subagentRefs = extractATIFSubagentRefs(v)
			}
			return res
		}
	}
	output := firstRecorded(
		v.NonNullField("content", "output", "result", "message", "stdout"),
	)
	var status, errMsg *string
	if isErr := OptBool(v.Field("is_error")); isErr != nil {
		if *isErr {
			st := "error"
			status = &st
			errMsg = firstString(v.Field("error", "stderr", "content", "output"))
		} else {
			st := "ok"
			status = &st
		}
	}
	if exitCode, hasExit := v.Field("exit_code", "returncode").AsInt64(); hasExit {
		if exitCode != 0 {
			st := "error"
			status = &st
			if errMsg == nil {
				errMsg = OptString(v.Field("stderr", "error"))
			}
		} else if status == nil {
			st := "ok"
			status = &st
		}
	}
	if errMsg == nil {
		if e := OptString(v.Field("error", "error_message")); e != nil {
			errMsg = e
			if status == nil {
				st := "error"
				status = &st
			}
		}
	}
	extras := copyWithoutKeys(
		mustAsMap(v),
		"source_call_id", "tool_call_id", "id", "content", "output", "result", "message", "is_error", "error", "error_message",
	)
	return atifObservationResult{
		output:        output,
		status:        status,
		errMsg:        errMsg,
		extras:        extras,
		subagentRefs:  extractATIFSubagentRefs(v),
		sourceCallID:  CleanOptionalID(OptString(v.Field("source_call_id", "tool_call_id"))),
		sourceStepIdx: -1,
	}
}

func firstUint64(vals ...Value) *uint64 {
	for _, v := range vals {
		if u := OptUint64(v); u != nil {
			return u
		}
	}
	return nil
}

func extractSpanLink(v Value) (*string, *uint64) {
	if !v.IsRecorded() || v.Kind() == KindNull {
		return nil, nil
	}
	if s := OptString(v); s != nil {
		return s, nil
	}
	if u := OptUint64(v); u != nil {
		return nil, u
	}
	return nil, nil
}

func sortedMapKeys(m map[string]Value) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func mustAsMap(v Value) map[string]Value {
	if m, ok := v.AsMap(); ok {
		return m
	}
	return nil
}

func copyWithoutKeys(m map[string]Value, excluded ...string) Value {
	if len(m) == 0 {
		return Unrecorded()
	}
	skip := make(map[string]bool, len(excluded))
	for _, k := range excluded {
		skip[k] = true
	}
	out := map[string]Value{}
	for k, v := range m {
		if skip[k] || !v.IsRecorded() {
			continue
		}
		out[k] = v
	}
	if len(out) == 0 {
		return Unrecorded()
	}
	return MapValue(out)
}

func isFiniteRewardNumber(v Value) (float64, bool) {
	f, ok := v.AsFloat64()
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

func isHarborRewardDetails(v Value) bool {
	m, ok := v.AsMap()
	if !ok || len(m) == 0 {
		return false
	}
	for k, child := range m {
		if k == "" || !isHarborRewardDetailNode(child, 0) {
			return false
		}
	}
	return true
}

func isHarborRewardDetailNode(v Value, depth int) bool {
	if depth > maxHarborRewardDetailsDepth {
		return false
	}
	if arr, ok := v.AsArray(); ok {
		if len(arr) == 0 {
			return false
		}
		for _, item := range arr {
			if !isHarborRewardLeaf(item) {
				return false
			}
		}
		return true
	}
	return isHarborRewardLeaf(v) || isHarborRewardGroup(v, depth)
}

func isHarborRewardLeaf(v Value) bool {
	m, ok := v.AsMap()
	if !ok {
		return false
	}
	kindVal, hasKind := m["kind"]
	if !hasKind || !kindVal.IsRecorded() {
		return false
	}
	kind, ok := kindVal.AsString()
	if !ok || kind == "group" {
		return false
	}
	scoreVal, hasScore := m["score"]
	if !hasScore || !scoreVal.IsRecorded() {
		return false
	}
	if _, ok := isFiniteRewardNumber(scoreVal); !ok {
		return false
	}
	critVal, hasCrit := m["criteria"]
	if !hasCrit || !critVal.IsRecorded() {
		return false
	}
	criteria, ok := critVal.AsArray()
	if !ok {
		return false
	}
	for _, item := range criteria {
		if !isHarborRewardCriterion(item) {
			return false
		}
	}
	if warnVal, hasWarn := m["warnings"]; hasWarn && warnVal.IsRecorded() && warnVal.Kind() != KindNull {
		warns, ok := warnVal.AsArray()
		if !ok {
			return false
		}
		for _, w := range warns {
			if w.Kind() != KindString {
				return false
			}
		}
	}
	if joVal, hasJO := m["judge_output"]; hasJO && joVal.IsRecorded() && joVal.Kind() != KindNull {
		if joVal.Kind() != KindString {
			return false
		}
	}
	return true
}

func isHarborRewardCriterion(v Value) bool {
	m, ok := v.AsMap()
	if !ok {
		return false
	}
	nameVal, hasName := m["name"]
	if !hasName || !nameVal.IsRecorded() {
		return false
	}
	if _, ok := nameVal.AsString(); !ok {
		return false
	}
	valVal, hasVal := m["value"]
	if !hasVal || !valVal.IsRecorded() {
		return false
	}
	if _, ok := isFiniteRewardNumber(valVal); !ok {
		return false
	}
	weightVal, hasWeight := m["weight"]
	if !hasWeight || !weightVal.IsRecorded() {
		return false
	}
	if _, ok := isFiniteRewardNumber(weightVal); !ok {
		return false
	}
	for _, optKey := range []string{"description", "error", "reasoning"} {
		if optVal, exists := m[optKey]; exists && optVal.IsRecorded() && optVal.Kind() != KindNull {
			if optVal.Kind() != KindString {
				return false
			}
		}
	}
	return true
}

func isHarborRewardGroup(v Value, depth int) bool {
	m, ok := v.AsMap()
	if !ok {
		return false
	}
	kindVal, hasKind := m["kind"]
	if !hasKind || !kindVal.IsRecorded() {
		return false
	}
	kind, ok := kindVal.AsString()
	if !ok || kind != "group" {
		return false
	}
	scoreVal, hasScore := m["score"]
	if !hasScore || !scoreVal.IsRecorded() {
		return false
	}
	if _, ok := isFiniteRewardNumber(scoreVal); !ok {
		return false
	}
	aggVal, hasAgg := m["aggregation"]
	if !hasAgg || !aggVal.IsRecorded() {
		return false
	}
	if _, ok := aggVal.AsString(); !ok {
		return false
	}
	if threshVal, hasThresh := m["threshold"]; hasThresh && threshVal.IsRecorded() && threshVal.Kind() != KindNull {
		if _, ok := isFiniteRewardNumber(threshVal); !ok {
			return false
		}
	}
	compVal, hasComp := m["components"]
	if !hasComp || !compVal.IsRecorded() {
		return false
	}
	comps, ok := compVal.AsArray()
	if !ok {
		return false
	}
	for _, comp := range comps {
		cm, ok := comp.AsMap()
		if !ok {
			return false
		}
		cName, hasName := cm["name"]
		if !hasName || !cName.IsRecorded() {
			return false
		}
		if _, ok := cName.AsString(); !ok {
			return false
		}
		cWeight, hasWeight := cm["weight"]
		if !hasWeight || !cWeight.IsRecorded() {
			return false
		}
		if _, ok := isFiniteRewardNumber(cWeight); !ok {
			return false
		}
		cDetail, hasDetail := cm["detail"]
		if !hasDetail || !cDetail.IsRecorded() {
			return false
		}
		if !isHarborRewardDetailNode(cDetail, depth+1) {
			return false
		}
	}
	return true
}

func joinRewardPrefix(prefix, part string) string {
	prefix = strings.TrimSpace(prefix)
	part = strings.TrimSpace(part)
	if prefix == "" {
		return part
	}
	if part == "" {
		return prefix
	}
	return prefix + " / " + part
}

func prefixLabel(prefix, text string) string {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		return text
	}
	return prefix + ": " + text
}

func formatHarborRewardDetailExplanation(detail Value) *string {
	var lines []string
	var walk func(node Value, prefix string, depth int)
	walk = func(node Value, prefix string, depth int) {
		if depth > maxHarborRewardDetailsDepth {
			return
		}
		if arr, ok := node.AsArray(); ok {
			if len(arr) == 1 {
				walk(arr[0], prefix, depth)
			} else {
				for i, item := range arr {
					walk(item, joinRewardPrefix(prefix, fmt.Sprintf("[%d]", i)), depth)
				}
			}
			return
		}
		m, ok := node.AsMap()
		if !ok {
			return
		}
		kind, _ := m["kind"].AsString()
		if kind == "group" {
			comps, _ := m["components"].AsArray()
			for _, comp := range comps {
				cm, ok := comp.AsMap()
				if !ok {
					continue
				}
				compName, _ := cm["name"].AsString()
				walk(cm["detail"], joinRewardPrefix(prefix, compName), depth+1)
			}
			return
		}

		if warns, ok := m["warnings"].AsArray(); ok {
			for _, wVal := range warns {
				if w, ok := wVal.AsString(); ok {
					w = strings.TrimSpace(w)
					if w != "" {
						lines = append(lines, prefixLabel(prefix, "warning: "+w))
					}
				}
			}
		}

		wroteCriterionText := false
		if criteria, ok := m["criteria"].AsArray(); ok {
			for _, cVal := range criteria {
				cm, ok := cVal.AsMap()
				if !ok {
					continue
				}
				reasoningStr, _ := cm["reasoning"].AsString()
				reasoning := strings.TrimSpace(reasoningStr)
				errStr, _ := cm["error"].AsString()
				errText := strings.TrimSpace(errStr)
				if reasoning == "" && errText == "" {
					continue
				}
				wroteCriterionText = true
				critName, _ := cm["name"].AsString()
				critVal, _ := cm["value"].AsFloat64()
				label := fmt.Sprintf("%s (%s)", joinRewardPrefix(prefix, critName), strconv.FormatFloat(critVal, 'f', -1, 64))
				if reasoning != "" {
					lines = append(lines, label+": "+reasoning)
				}
				if errText != "" {
					lines = append(lines, label+" error: "+errText)
				}
			}
		}

		if !wroteCriterionText {
			if joStr, ok := m["judge_output"].AsString(); ok {
				judgeOutput := strings.TrimSpace(joStr)
				if judgeOutput != "" {
					lines = append(lines, prefixLabel(prefix, judgeOutput))
				}
			}
		}
	}

	walk(detail, "", 0)
	text := strings.TrimSpace(strings.Join(lines, "\n"))
	if text == "" {
		return nil
	}
	if utf8.RuneCountInString(text) > maxHarborRewardExplanationRunes {
		runes := []rune(text)
		text = string(runes[:maxHarborRewardExplanationRunes-1]) + "…"
	}
	return &text
}

func applyHarborRewardDetailExplanations(grades []GradeInput, details Value) {
	m, ok := details.AsMap()
	if !ok {
		return
	}
	for i := range grades {
		if grades[i].Name == nil || *grades[i].Name == "" {
			continue
		}
		if grades[i].Explanation != nil && strings.TrimSpace(*grades[i].Explanation) != "" {
			continue
		}
		entry, exists := m[*grades[i].Name]
		if !exists {
			continue
		}
		if exp := formatHarborRewardDetailExplanation(entry); exp != nil {
			grades[i].Explanation = exp
		}
	}
}
