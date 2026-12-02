//go:build evals

package evals

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/ingest"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/searchindex"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/util"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction"
	"github.com/duckdb/duckdb-go/v2"
	"github.com/google/uuid"
)

// ErrInvalidContainer reports a malformed Eval container or Experiment header.
var ErrInvalidContainer = errors.New("invalid eval container")

type preparedGrade struct {
	id                duckdb.UUID
	sourceGradeID     *string
	name              *string
	grader            *string
	passed            *bool
	score             *float64
	explanation       *string
	traceID           *duckdb.UUID
	spanID            *uint64
	observedTimestamp *uint64
	extrasBytes       []byte
	searchObj         searchindex.Object
}

type preparedStep struct {
	id                duckdb.UUID
	sourceStepID      *string
	ordinal           *uint64
	kind              *string
	name              *string
	status            *string
	errorMessage      *string
	inputBytes        []byte
	outputBytes       []byte
	observedTimestamp *uint64
	startTime         *uint64
	endTime           *uint64
	duration          *uint64
	inputTokens       *uint64
	outputTokens      *uint64
	totalTokens       *uint64
	cost              *float64
	costCurrency      *string
	traceID           *duckdb.UUID
	spanID            *uint64
	extrasBytes       []byte
	searchObj         searchindex.Object
}

type preparedCase struct {
	id            duckdb.UUID
	sourceCaseID  *string
	ordinal       *uint64
	name          *string
	inputBytes    []byte
	targetBytes   []byte
	metadataBytes []byte
	searchObj     searchindex.Object
}

type preparedResult struct {
	id                duckdb.UUID
	caseItem          preparedCase
	caseID            duckdb.UUID
	sourceResultID    *string
	repeatIndex       *uint64
	ordinal           *uint64
	status            *string
	errorMessage      *string
	outputBytes       []byte
	observedTimestamp *uint64
	startTime         *uint64
	endTime           *uint64
	duration          *uint64
	inputTokens       *uint64
	outputTokens      *uint64
	totalTokens       *uint64
	cost              *float64
	costCurrency      *string
	traceID           *duckdb.UUID
	spanID            *uint64
	extrasBytes       []byte
	grades            []preparedGrade
	steps             []preparedStep
	searchObj         searchindex.Object
}

type preparedExperiment struct {
	id                duckdb.UUID
	evaluation        string
	name              string
	source            string
	sourceEvalID      *string
	sourcePath        *string
	model             *string
	agent             *string
	promptVariant     *string
	configBytes       []byte
	metadataBytes     []byte
	observedTimestamp uint64
	startTime         *uint64
	endTime           *uint64
	duration          *uint64
	inputTokens       *uint64
	outputTokens      *uint64
	totalTokens       *uint64
	cost              *float64
	costCurrency      *string
	traceID           *duckdb.UUID
	spanID            *uint64
	summaryGrades     []preparedGrade
	plannedCases      []preparedCase
	searchObj         searchindex.Object
}

const pruneSupersededRecordsSQL = `delete from eval_records
where id = $1::uuid
  and record_id not in (
      select record_id from (
          select record_id
          from eval_records
          where id = $1::uuid
          qualify row_number() over(partition by id order by received_order desc) = 1
      ) latest_exp
      union
      select record_id from (
          select record_id
          from (
              select record_id, received_order, unnest(cases) as c
              from eval_records
              where id = $1::uuid
          ) raw_cases
          qualify row_number() over(partition by c.id order by received_order desc) = 1
      ) latest_cases
      union
      select record_id from (
          select record_id
          from (
              select record_id, received_order, unnest(results) as r
              from eval_records
              where id = $1::uuid
          ) raw_results
          qualify row_number() over(partition by r.id order by received_order desc) = 1
      ) latest_results
  )`

// RecordContainerFailure tallies an upfront container or header failure into
// ingest_rejections under signal "evals" with zero writes to eval_records.
func RecordContainerFailure(ctx context.Context, st *store.Store, count int) error {
	if count <= 0 {
		return nil
	}
	return st.WithConn(func(conn driver.Conn) error {
		return ingest.RecordRejections(ctx, conn, []ingest.RejectionRecord{
			{Signal: RejectionSignal, Kind: KindContainerInvalid, Count: count},
		})
	})
}

// IngestExperiment scrubs secrets, validates numeric/UUID invariants, encodes
// Variant payloads outside the store lock, skips unchanged items, isolates
// faulty Result rows via BisectingWrite, prunes superseded batches, and indexes search_owners atomically.
func IngestExperiment(ctx context.Context, st *store.Store, batch ExperimentBatch, redactor *redaction.Redactor) (IngestOutcome, error) {
	if redactor == nil {
		var err error
		redactor, err = redaction.Default()
		if err != nil {
			return IngestOutcome{}, fmt.Errorf("load default redactor: %w", err)
		}
	}

	exp, results, skip, err := prepareBatch(batch, redactor)
	if err != nil {
		_ = RecordContainerFailure(ctx, st, 1)
		return IngestOutcome{}, err
	}

	var outcome IngestOutcome
	outcome.ExperimentID = exp.id

	err = st.WithConn(func(conn driver.Conn) error {
		existing, err := loadExistingCatalogue(ctx, conn, exp.id)
		if err != nil {
			return err
		}

		headerChanged := isExperimentHeaderChanged(exp, existing)
		changedPlanned := make([]preparedCase, 0, len(exp.plannedCases))
		for _, c := range exp.plannedCases {
			if isCaseChanged(c, existing) {
				changedPlanned = append(changedPlanned, c)
			}
		}

		selectedResults := make([]preparedResult, 0, len(results))
		selectedSkip := map[int]error{}
		for i, r := range results {
			if reason, bad := skip[i]; bad {
				idx := len(selectedResults)
				selectedResults = append(selectedResults, r)
				selectedSkip[idx] = reason
				continue
			}
			if !isResultChanged(r, existing) && !isCaseChanged(r.caseItem, existing) {
				outcome.SkippedUnchanged++
				continue
			}
			selectedResults = append(selectedResults, r)
		}

		committedCases := map[duckdb.UUID]bool{}
		var rejected ingest.Rejected
		if len(selectedResults) > 0 {
			var writeErr error
			rejected, writeErr = ingest.BisectingWrite(ctx, len(selectedResults), selectedSkip, func(lo, hi int) error {
				slice := make([]preparedResult, 0, hi-lo)
				for idx := lo; idx < hi; idx++ {
					if _, bad := selectedSkip[idx]; bad {
						continue
					}
					slice = append(slice, selectedResults[idx])
				}
				if len(slice) == 0 {
					return nil
				}

				var intervalRecords int
				intervalCases := make([]duckdb.UUID, 0, len(slice)+len(changedPlanned))
				txErr := ingest.InTransaction(ctx, conn, func() error {
					var allCases []preparedCase
					seenIntervalCase := map[duckdb.UUID]bool{}
					plannedIdx := 0
					for start := 0; start < len(slice); start += MaxResultsPerRecord {
						if err := ctx.Err(); err != nil {
							return err
						}
						end := min(start+MaxResultsPerRecord, len(slice))
						chunk := slice[start:end]
						chunkCases := uniqueCasesForResults(chunk)
						chunkCaseSet := make(map[duckdb.UUID]bool, len(chunkCases))
						for _, c := range chunkCases {
							chunkCaseSet[c.id] = true
						}
						for plannedIdx < len(changedPlanned) && len(chunkCases) < MaxResultsPerRecord {
							pc := changedPlanned[plannedIdx]
							plannedIdx++
							if committedCases[pc.id] || seenIntervalCase[pc.id] || chunkCaseSet[pc.id] {
								continue
							}
							chunkCases = append(chunkCases, pc)
							chunkCaseSet[pc.id] = true
						}
						for _, c := range chunkCases {
							if !seenIntervalCase[c.id] {
								seenIntervalCase[c.id] = true
								allCases = append(allCases, c)
								intervalCases = append(intervalCases, c.id)
							}
						}
						recordID := duckdb.UUID(uuid.New())
						if err := insertEvalRecord(ctx, conn, exp, recordID, chunkCases, chunk); err != nil {
							return err
						}
						intervalRecords++
					}

					exec := searchindex.ConnExecutor(conn)
					if _, err := exec.ExecContext(ctx, pruneSupersededRecordsSQL, ingest.FormatUUID(exp.id)); err != nil {
						return fmt.Errorf("%w: %w", ingest.ErrNotRowFault, err)
					}
					objs := collectCatalogueObjects(exp, allCases, slice)
					if err := searchindex.Write(ctx, exec, objs); err != nil {
						return fmt.Errorf("%w: %w", ingest.ErrNotRowFault, err)
					}
					if err := searchindex.CollectGarbage(ctx, exec); err != nil {
						return fmt.Errorf("%w: %w", ingest.ErrNotRowFault, err)
					}
					return nil
				})
				if txErr == nil {
					outcome.WrittenRecords += intervalRecords
					outcome.WrittenResults += len(slice)
					for _, cid := range intervalCases {
						committedCases[cid] = true
					}
				}
				return txErr
			})
			if writeErr != nil {
				return writeErr
			}
		}

		// Commit any changed planned Cases not covered by committed Result chunks,
		// or a pure Experiment header update when zero Result chunks were written.
		remainingCases := make([]preparedCase, 0, len(changedPlanned))
		for _, c := range changedPlanned {
			if !committedCases[c.id] {
				remainingCases = append(remainingCases, c)
			}
		}
		if len(remainingCases) > 0 || (outcome.WrittenRecords == 0 && headerChanged) {
			var extraRecords int
			if err := ingest.InTransaction(ctx, conn, func() error {
				if len(remainingCases) == 0 {
					recordID := duckdb.UUID(uuid.New())
					if err := insertEvalRecord(ctx, conn, exp, recordID, nil, nil); err != nil {
						return err
					}
					extraRecords++
				} else {
					for start := 0; start < len(remainingCases); start += MaxResultsPerRecord {
						if err := ctx.Err(); err != nil {
							return err
						}
						end := min(start+MaxResultsPerRecord, len(remainingCases))
						recordID := duckdb.UUID(uuid.New())
						if err := insertEvalRecord(ctx, conn, exp, recordID, remainingCases[start:end], nil); err != nil {
							return err
						}
						extraRecords++
					}
				}
				exec := searchindex.ConnExecutor(conn)
				if _, err := exec.ExecContext(ctx, pruneSupersededRecordsSQL, ingest.FormatUUID(exp.id)); err != nil {
					return err
				}
				objs := collectCatalogueObjects(exp, remainingCases, nil)
				if err := searchindex.Write(ctx, exec, objs); err != nil {
					return err
				}
				return searchindex.CollectGarbage(ctx, exec)
			}); err != nil {
				return err
			}
			outcome.WrittenRecords += extraRecords
		}

		if len(rejected.Items) > 0 {
			outcome.RejectedResults = len(rejected.Items)
			records := ingest.Tally(
				RejectionSignal,
				rejected,
				func(error) string { return KindEvalRefused },
				func(int) (string, string) { return "", "" },
			)
			if err := ingest.RecordRejections(ctx, conn, records); err != nil {
				return err
			}
		}
		return nil
	})
	return outcome, err
}

func uniqueCasesForResults(results []preparedResult) []preparedCase {
	seen := make(map[duckdb.UUID]bool, len(results))
	out := make([]preparedCase, 0, len(results))
	for _, r := range results {
		if !seen[r.caseID] {
			seen[r.caseID] = true
			out = append(out, r.caseItem)
		}
	}
	return out
}

func prepareBatch(batch ExperimentBatch, r *redaction.Redactor) (*preparedExperiment, []preparedResult, map[int]error, error) {
	evaluation := strings.TrimSpace(r.String(batch.Evaluation))
	source := strings.TrimSpace(r.String(batch.Source))
	if evaluation == "" {
		return nil, nil, nil, fmt.Errorf("%w: evaluation name is required", ErrInvalidContainer)
	}
	if source == "" {
		return nil, nil, nil, fmt.Errorf("%w: source is required", ErrInvalidContainer)
	}
	name := strings.TrimSpace(r.String(batch.Name))
	if name == "" {
		name = evaluation
	}

	sourceEvalID := redactOptStr(r, batch.SourceEvalID)
	sourcePath := redactOptStr(r, batch.SourcePath)
	model := redactOptStr(r, batch.Model)
	agent := redactOptStr(r, batch.Agent)
	promptVariant := redactOptStr(r, batch.PromptVariant)
	costCurrency := redactOptStr(r, batch.CostCurrency)

	if err := validateOptFinite("experiment cost", batch.Cost); err != nil {
		return nil, nil, nil, fmt.Errorf("%w: %w", ErrInvalidContainer, err)
	}
	traceID, err := NormalizeTraceID(batch.TraceID)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("%w: %w", ErrInvalidContainer, err)
	}
	spanID, err := NormalizeSpanID(batch.SpanIDHex, batch.SpanID)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("%w: %w", ErrInvalidContainer, err)
	}

	cfgVal := batch.Config.Redact(r)
	cfgBytes, err := cfgVal.EncodeVariant()
	if err != nil {
		return nil, nil, nil, fmt.Errorf("%w: experiment config: %w", ErrInvalidContainer, err)
	}
	metaVal := batch.Metadata.Redact(r)
	metaBytes, err := metaVal.EncodeVariant()
	if err != nil {
		return nil, nil, nil, fmt.Errorf("%w: experiment metadata: %w", ErrInvalidContainer, err)
	}

	observed := batch.ObservedTimestamp
	if observed == 0 {
		observed = uint64(time.Now().UnixNano())
	}

	expID := ExperimentID(source, sourceEvalID, evaluation, name, model, agent, promptVariant)
	rootKey := ingest.FormatUUID(expID)
	expRef := "experiment:experiment:" + rootKey

	rawSummaryGrades := make([]preparedGrade, 0, len(batch.SummaryGrades))
	for i, g := range batch.SummaryGrades {
		pg, gErr := prepareGrade(r, rootKey, expRef, g, func(src, gName, grader *string) duckdb.UUID {
			return SummaryGradeID(expID, src, gName, grader, uint64(i))
		})
		if gErr != nil {
			return nil, nil, nil, fmt.Errorf("%w: summary_grades[%d]: %w", ErrInvalidContainer, i, gErr)
		}
		rawSummaryGrades = append(rawSummaryGrades, pg)
	}
	summaryGrades := dedupGradesByID(rawSummaryGrades)

	expObj := searchindex.Object{
		Ref:       expRef,
		Signal:    "experiment",
		Owner:     "experiment",
		RootKey:   rootKey,
		RecordKey: rootKey,
	}
	addStrEntry(&expObj, "evaluation", evaluation)
	addStrEntry(&expObj, "name", name)
	addStrEntry(&expObj, "source", source)
	addOptStrEntry(&expObj, "source_eval_id", sourceEvalID)
	addOptStrEntry(&expObj, "source_path", sourcePath)
	addOptStrEntry(&expObj, "model", model)
	addOptStrEntry(&expObj, "agent", agent)
	addOptStrEntry(&expObj, "prompt_variant", promptVariant)
	addOptU64Entry(&expObj, "start_time", batch.StartTime)
	addOptU64Entry(&expObj, "end_time", batch.EndTime)
	addOptU64Entry(&expObj, "duration", batch.Duration)
	addOptU64Entry(&expObj, "input_tokens", batch.InputTokens)
	addOptU64Entry(&expObj, "output_tokens", batch.OutputTokens)
	addOptU64Entry(&expObj, "total_tokens", batch.TotalTokens)
	addOptF64Entry(&expObj, "cost", batch.Cost)
	addOptStrEntry(&expObj, "cost_currency", costCurrency)
	addOptUUIDEntry(&expObj, "trace_id", traceID)
	addOptU64Entry(&expObj, "span_id", spanID)
	if cfgBytes != nil {
		if err := expObj.AddNativeDocument("config", cfgBytes); err != nil {
			return nil, nil, nil, fmt.Errorf("%w: index config: %w", ErrInvalidContainer, err)
		}
	}
	if metaBytes != nil {
		if err := expObj.AddNativeDocument("metadata", metaBytes); err != nil {
			return nil, nil, nil, fmt.Errorf("%w: index metadata: %w", ErrInvalidContainer, err)
		}
	}

	// Build one canonical Case definition per CaseID across batch.Cases and surviving
	// valid Results so rejected or superseded Result rows never mutate shared Cases.
	canonicalInputs := map[duckdb.UUID]CaseInput{}
	plannedOrder := make([]duckdb.UUID, 0, len(batch.Cases))
	seenPlanned := map[duckdb.UUID]bool{}
	for i, c := range batch.Cases {
		cid, redacted, cErr := redactAndIdentifyCase(r, c)
		if cErr != nil {
			return nil, nil, nil, fmt.Errorf("%w: cases[%d]: %w", ErrInvalidContainer, i, cErr)
		}
		canonicalInputs[cid] = mergeCaseInput(canonicalInputs[cid], redacted)
		if !seenPlanned[cid] {
			seenPlanned[cid] = true
			plannedOrder = append(plannedOrder, cid)
		}
	}

	rawResults := make([]preparedResult, len(batch.Results))
	rawCases := make([]CaseInput, len(batch.Results))
	rawSkip := map[int]error{}
	for i, item := range batch.Results {
		cid, redactedCase, cErr := redactAndIdentifyCase(r, item.Case)
		if cErr != nil {
			rawSkip[i] = cErr
			continue
		}
		caseRef := "experiment:case:" + rootKey + ":" + ingest.FormatUUID(cid)
		pr, rErr := prepareResult(r, expID, observed, cid, caseRef, item)
		if rErr != nil {
			rawSkip[i] = rErr
			continue
		}
		rawResults[i] = pr
		rawCases[i] = redactedCase
	}

	// Deduplicate valid Results by ResultID (last received wins) while keeping every skipped error.
	lastValidIndex := make(map[duckdb.UUID]int, len(rawResults))
	for i, pr := range rawResults {
		if _, bad := rawSkip[i]; bad {
			continue
		}
		lastValidIndex[pr.id] = i
	}
	results := make([]preparedResult, 0, len(rawResults))
	skip := map[int]error{}
	for i, pr := range rawResults {
		if reason, bad := rawSkip[i]; bad {
			idx := len(results)
			results = append(results, pr)
			skip[idx] = reason
			continue
		}
		if lastValidIndex[pr.id] != i {
			continue
		}
		canonicalInputs[pr.caseID] = mergeCaseInput(canonicalInputs[pr.caseID], rawCases[i])
		results = append(results, pr)
	}

	canonicalCases := make(map[duckdb.UUID]preparedCase, len(canonicalInputs))
	for cid, merged := range canonicalInputs {
		pc, cErr := buildPreparedCase(expID, expRef, cid, merged)
		if cErr != nil {
			return nil, nil, nil, fmt.Errorf("%w: %w", ErrInvalidContainer, cErr)
		}
		canonicalCases[cid] = pc
	}

	plannedCases := make([]preparedCase, 0, len(plannedOrder))
	for _, cid := range plannedOrder {
		plannedCases = append(plannedCases, canonicalCases[cid])
	}
	for i := range results {
		if _, bad := skip[i]; bad {
			continue
		}
		results[i].caseItem = canonicalCases[results[i].caseID]
	}

	exp := &preparedExperiment{
		id:                expID,
		evaluation:        evaluation,
		name:              name,
		source:            source,
		sourceEvalID:      sourceEvalID,
		sourcePath:        sourcePath,
		model:             model,
		agent:             agent,
		promptVariant:     promptVariant,
		configBytes:       cfgBytes,
		metadataBytes:     metaBytes,
		observedTimestamp: observed,
		startTime:         cloneOpt(batch.StartTime),
		endTime:           cloneOpt(batch.EndTime),
		duration:          cloneOpt(batch.Duration),
		inputTokens:       cloneOpt(batch.InputTokens),
		outputTokens:      cloneOpt(batch.OutputTokens),
		totalTokens:       cloneOpt(batch.TotalTokens),
		cost:              cloneOpt(batch.Cost),
		costCurrency:      costCurrency,
		traceID:           traceID,
		spanID:            spanID,
		summaryGrades:     summaryGrades,
		plannedCases:      plannedCases,
		searchObj:         expObj,
	}
	return exp, results, skip, nil
}

func redactAndIdentifyCase(r *redaction.Redactor, c CaseInput) (duckdb.UUID, CaseInput, error) {
	redacted := CaseInput{
		SourceCaseID: NamedCaseID(redactOptStr(r, c.SourceCaseID)),
		Ordinal:      cloneOpt(c.Ordinal),
		Name:         redactOptStr(r, c.Name),
		Input:        c.Input.Redact(r),
		Target:       c.Target.Redact(r),
		Metadata:     c.Metadata.Redact(r),
	}
	if err := redacted.Metadata.Validate(); err != nil {
		return duckdb.UUID{}, CaseInput{}, fmt.Errorf("case metadata: %w", err)
	}
	id, err := CaseID(redacted.SourceCaseID, redacted.Input, redacted.Target)
	if err != nil {
		return duckdb.UUID{}, CaseInput{}, err
	}
	return id, redacted, nil
}

func mergeCaseInput(base, incoming CaseInput) CaseInput {
	out := incoming
	if out.SourceCaseID == nil {
		out.SourceCaseID = base.SourceCaseID
	}
	if out.Ordinal == nil {
		out.Ordinal = base.Ordinal
	}
	if out.Name == nil {
		out.Name = base.Name
	}
	if !out.Metadata.IsRecorded() && base.Metadata.IsRecorded() {
		out.Metadata = base.Metadata
	}
	return out
}

func buildPreparedCase(expID duckdb.UUID, expRef string, id duckdb.UUID, c CaseInput) (preparedCase, error) {
	inBytes, err := c.Input.EncodeVariant()
	if err != nil {
		return preparedCase{}, fmt.Errorf("case input: %w", err)
	}
	targetBytes, err := c.Target.EncodeVariant()
	if err != nil {
		return preparedCase{}, fmt.Errorf("case target: %w", err)
	}
	metaBytes, err := c.Metadata.EncodeVariant()
	if err != nil {
		return preparedCase{}, fmt.Errorf("case metadata: %w", err)
	}

	rootKey := ingest.FormatUUID(expID)
	recKey := rootKey + ":" + ingest.FormatUUID(id)
	obj := searchindex.Object{
		Ref:       "experiment:case:" + recKey,
		Signal:    "experiment",
		Owner:     "case",
		RootKey:   rootKey,
		RecordKey: recKey,
		ParentRef: expRef,
	}
	addOptStrEntry(&obj, "source_case_id", c.SourceCaseID)
	addOptU64Entry(&obj, "ordinal", c.Ordinal)
	addOptStrEntry(&obj, "name", c.Name)
	if inBytes != nil {
		if err := obj.AddNativeDocument("input", inBytes); err != nil {
			return preparedCase{}, err
		}
	}
	if targetBytes != nil {
		if err := obj.AddNativeDocument("target", targetBytes); err != nil {
			return preparedCase{}, err
		}
	}
	if metaBytes != nil {
		if err := obj.AddNativeDocument("metadata", metaBytes); err != nil {
			return preparedCase{}, err
		}
	}

	return preparedCase{
		id:            id,
		sourceCaseID:  c.SourceCaseID,
		ordinal:       c.Ordinal,
		name:          c.Name,
		inputBytes:    inBytes,
		targetBytes:   targetBytes,
		metadataBytes: metaBytes,
		searchObj:     obj,
	}, nil
}

func prepareResult(r *redaction.Redactor, expID duckdb.UUID, defaultObserved uint64, caseID duckdb.UUID, caseRef string, item ResultInput) (preparedResult, error) {
	if err := validateOptFinite("result cost", item.Cost); err != nil {
		return preparedResult{}, err
	}
	traceID, err := NormalizeTraceID(item.TraceID)
	if err != nil {
		return preparedResult{}, err
	}
	spanID, err := NormalizeSpanID(item.SpanIDHex, item.SpanID)
	if err != nil {
		return preparedResult{}, err
	}

	sourceResultID := redactOptStr(r, item.SourceResultID)
	status := redactOptStr(r, item.Status)
	errMsg := redactOptStr(r, item.ErrorMessage)
	costCurrency := redactOptStr(r, item.CostCurrency)
	outVal := item.Output.Redact(r)
	outBytes, err := outVal.EncodeVariant()
	if err != nil {
		return preparedResult{}, fmt.Errorf("result output: %w", err)
	}
	extrasVal := item.Extras.Redact(r)
	extrasBytes, err := extrasVal.EncodeVariant()
	if err != nil {
		return preparedResult{}, fmt.Errorf("result extras: %w", err)
	}

	resID := ResultID(expID, sourceResultID, caseID, item.RepeatIndex)
	rootKey := ingest.FormatUUID(expID)
	resKey := ingest.FormatUUID(resID)
	resRef := "experiment:result:" + resKey

	obs := defaultObserved
	if item.ObservedTimestamp != nil && *item.ObservedTimestamp != 0 {
		obs = *item.ObservedTimestamp
	}

	rawGrades := make([]preparedGrade, 0, len(item.Grades))
	for i, g := range item.Grades {
		pg, gErr := prepareGrade(r, rootKey, resRef, g, func(src, gName, grader *string) duckdb.UUID {
			return ResultGradeID(resID, src, gName, grader, uint64(i))
		})
		if gErr != nil {
			return preparedResult{}, fmt.Errorf("grades[%d]: %w", i, gErr)
		}
		rawGrades = append(rawGrades, pg)
	}
	grades := dedupGradesByID(rawGrades)

	rawSteps := make([]preparedStep, 0, len(item.Steps))
	for i, s := range item.Steps {
		ps, sErr := prepareStep(r, rootKey, resRef, resID, uint64(i), s)
		if sErr != nil {
			return preparedResult{}, fmt.Errorf("steps[%d]: %w", i, sErr)
		}
		rawSteps = append(rawSteps, ps)
	}
	steps := dedupStepsByID(rawSteps)

	obj := searchindex.Object{
		Ref:       resRef,
		Signal:    "experiment",
		Owner:     "result",
		RootKey:   rootKey,
		RecordKey: resKey,
		ParentRef: caseRef,
	}
	addStrEntry(&obj, "case_id", ingest.FormatUUID(caseID))
	addOptStrEntry(&obj, "source_result_id", sourceResultID)
	addOptU64Entry(&obj, "repeat_index", item.RepeatIndex)
	addOptU64Entry(&obj, "ordinal", item.Ordinal)
	addOptStrEntry(&obj, "status", status)
	addOptStrEntry(&obj, "error_message", errMsg)
	addOptU64Entry(&obj, "start_time", item.StartTime)
	addOptU64Entry(&obj, "end_time", item.EndTime)
	addOptU64Entry(&obj, "duration", item.Duration)
	addOptU64Entry(&obj, "input_tokens", item.InputTokens)
	addOptU64Entry(&obj, "output_tokens", item.OutputTokens)
	addOptU64Entry(&obj, "total_tokens", item.TotalTokens)
	addOptF64Entry(&obj, "cost", item.Cost)
	addOptStrEntry(&obj, "cost_currency", costCurrency)
	addOptUUIDEntry(&obj, "trace_id", traceID)
	addOptU64Entry(&obj, "span_id", spanID)
	if outBytes != nil {
		if err := obj.AddNativeDocument("output", outBytes); err != nil {
			return preparedResult{}, err
		}
	}
	if extrasBytes != nil {
		if err := obj.AddNativeDocument("extras", extrasBytes); err != nil {
			return preparedResult{}, err
		}
	}

	return preparedResult{
		id:                resID,
		caseID:            caseID,
		sourceResultID:    sourceResultID,
		repeatIndex:       cloneOpt(item.RepeatIndex),
		ordinal:           cloneOpt(item.Ordinal),
		status:            status,
		errorMessage:      errMsg,
		outputBytes:       outBytes,
		observedTimestamp: &obs,
		startTime:         cloneOpt(item.StartTime),
		endTime:           cloneOpt(item.EndTime),
		duration:          cloneOpt(item.Duration),
		inputTokens:       cloneOpt(item.InputTokens),
		outputTokens:      cloneOpt(item.OutputTokens),
		totalTokens:       cloneOpt(item.TotalTokens),
		cost:              cloneOpt(item.Cost),
		costCurrency:      costCurrency,
		traceID:           traceID,
		spanID:            spanID,
		extrasBytes:       extrasBytes,
		grades:            grades,
		steps:             steps,
		searchObj:         obj,
	}, nil
}

func dedupGradesByID(items []preparedGrade) []preparedGrade {
	if len(items) <= 1 {
		return items
	}
	last := make(map[duckdb.UUID]int, len(items))
	for i, g := range items {
		last[g.id] = i
	}
	if len(last) == len(items) {
		return items
	}
	out := make([]preparedGrade, 0, len(last))
	for i, g := range items {
		if last[g.id] == i {
			out = append(out, g)
		}
	}
	return out
}

func dedupStepsByID(items []preparedStep) []preparedStep {
	if len(items) <= 1 {
		return items
	}
	last := make(map[duckdb.UUID]int, len(items))
	for i, s := range items {
		last[s.id] = i
	}
	if len(last) == len(items) {
		return items
	}
	out := make([]preparedStep, 0, len(last))
	for i, s := range items {
		if last[s.id] == i {
			out = append(out, s)
		}
	}
	return out
}

func prepareGrade(
	r *redaction.Redactor,
	rootKey, parentRef string,
	g GradeInput,
	idFn func(src, name, grader *string) duckdb.UUID,
) (preparedGrade, error) {
	if err := validateOptFinite("grade score", g.Score); err != nil {
		return preparedGrade{}, err
	}
	traceID, err := NormalizeTraceID(g.TraceID)
	if err != nil {
		return preparedGrade{}, err
	}
	spanID, err := NormalizeSpanID(g.SpanIDHex, g.SpanID)
	if err != nil {
		return preparedGrade{}, err
	}
	src := redactOptStr(r, g.SourceGradeID)
	name := redactOptStr(r, g.Name)
	grader := redactOptStr(r, g.Grader)
	explanation := redactOptStr(r, g.Explanation)
	extrasVal := g.Extras.Redact(r)
	extrasBytes, err := extrasVal.EncodeVariant()
	if err != nil {
		return preparedGrade{}, fmt.Errorf("grade extras: %w", err)
	}

	id := idFn(src, name, grader)
	recKey := ingest.FormatUUID(id)
	obj := searchindex.Object{
		Ref:       "experiment:grade:" + recKey,
		Signal:    "experiment",
		Owner:     "grade",
		RootKey:   rootKey,
		RecordKey: recKey,
		ParentRef: parentRef,
	}
	addOptStrEntry(&obj, "source_grade_id", src)
	addOptStrEntry(&obj, "name", name)
	addOptStrEntry(&obj, "grader", grader)
	addOptBoolEntry(&obj, "passed", g.Passed)
	addOptF64Entry(&obj, "score", g.Score)
	addOptStrEntry(&obj, "explanation", explanation)
	addOptUUIDEntry(&obj, "trace_id", traceID)
	addOptU64Entry(&obj, "span_id", spanID)
	if extrasBytes != nil {
		if err := obj.AddNativeDocument("extras", extrasBytes); err != nil {
			return preparedGrade{}, err
		}
	}

	return preparedGrade{
		id:                id,
		sourceGradeID:     src,
		name:              name,
		grader:            grader,
		passed:            cloneOpt(g.Passed),
		score:             cloneOpt(g.Score),
		explanation:       explanation,
		traceID:           traceID,
		spanID:            spanID,
		observedTimestamp: cloneOpt(g.ObservedTimestamp),
		extrasBytes:       extrasBytes,
		searchObj:         obj,
	}, nil
}

func prepareStep(
	r *redaction.Redactor,
	rootKey, parentRef string,
	resID duckdb.UUID,
	sliceIndex uint64,
	s StepInput,
) (preparedStep, error) {
	if err := validateOptFinite("step cost", s.Cost); err != nil {
		return preparedStep{}, err
	}
	traceID, err := NormalizeTraceID(s.TraceID)
	if err != nil {
		return preparedStep{}, err
	}
	spanID, err := NormalizeSpanID(s.SpanIDHex, s.SpanID)
	if err != nil {
		return preparedStep{}, err
	}

	src := redactOptStr(r, s.SourceStepID)
	kind := redactOptStr(r, s.Kind)
	name := redactOptStr(r, s.Name)
	status := redactOptStr(r, s.Status)
	errMsg := redactOptStr(r, s.ErrorMessage)
	costCurrency := redactOptStr(r, s.CostCurrency)
	inBytes, err := s.Input.Redact(r).EncodeVariant()
	if err != nil {
		return preparedStep{}, fmt.Errorf("step input: %w", err)
	}
	outBytes, err := s.Output.Redact(r).EncodeVariant()
	if err != nil {
		return preparedStep{}, fmt.Errorf("step output: %w", err)
	}
	extrasBytes, err := s.Extras.Redact(r).EncodeVariant()
	if err != nil {
		return preparedStep{}, fmt.Errorf("step extras: %w", err)
	}

	id := StepID(resID, src, s.Ordinal, sliceIndex, kind, name)
	recKey := ingest.FormatUUID(id)
	obj := searchindex.Object{
		Ref:       "experiment:step:" + recKey,
		Signal:    "experiment",
		Owner:     "step",
		RootKey:   rootKey,
		RecordKey: recKey,
		ParentRef: parentRef,
	}
	addOptStrEntry(&obj, "source_step_id", src)
	addOptU64Entry(&obj, "ordinal", s.Ordinal)
	addOptStrEntry(&obj, "kind", kind)
	addOptStrEntry(&obj, "name", name)
	addOptStrEntry(&obj, "status", status)
	addOptStrEntry(&obj, "error_message", errMsg)
	addOptU64Entry(&obj, "start_time", s.StartTime)
	addOptU64Entry(&obj, "end_time", s.EndTime)
	addOptU64Entry(&obj, "duration", s.Duration)
	addOptU64Entry(&obj, "input_tokens", s.InputTokens)
	addOptU64Entry(&obj, "output_tokens", s.OutputTokens)
	addOptU64Entry(&obj, "total_tokens", s.TotalTokens)
	addOptF64Entry(&obj, "cost", s.Cost)
	addOptStrEntry(&obj, "cost_currency", costCurrency)
	addOptUUIDEntry(&obj, "trace_id", traceID)
	addOptU64Entry(&obj, "span_id", spanID)
	if inBytes != nil {
		if err := obj.AddNativeDocument("input", inBytes); err != nil {
			return preparedStep{}, err
		}
	}
	if outBytes != nil {
		if err := obj.AddNativeDocument("output", outBytes); err != nil {
			return preparedStep{}, err
		}
	}
	if extrasBytes != nil {
		if err := obj.AddNativeDocument("extras", extrasBytes); err != nil {
			return preparedStep{}, err
		}
	}

	return preparedStep{
		id:                id,
		sourceStepID:      src,
		ordinal:           cloneOpt(s.Ordinal),
		kind:              kind,
		name:              name,
		status:            status,
		errorMessage:      errMsg,
		inputBytes:        inBytes,
		outputBytes:       outBytes,
		observedTimestamp: cloneOpt(s.ObservedTimestamp),
		startTime:         cloneOpt(s.StartTime),
		endTime:           cloneOpt(s.EndTime),
		duration:          cloneOpt(s.Duration),
		inputTokens:       cloneOpt(s.InputTokens),
		outputTokens:      cloneOpt(s.OutputTokens),
		totalTokens:       cloneOpt(s.TotalTokens),
		cost:              cloneOpt(s.Cost),
		costCurrency:      costCurrency,
		traceID:           traceID,
		spanID:            spanID,
		extrasBytes:       extrasBytes,
		searchObj:         obj,
	}, nil
}

type existingCatalogue struct {
	fingerprints map[string]string
	childCounts  map[string]int
}

func loadExistingCatalogue(ctx context.Context, conn driver.Conn, expID duckdb.UUID) (existingCatalogue, error) {
	out := existingCatalogue{
		fingerprints: map[string]string{},
		childCounts:  map[string]int{},
	}
	dconn, ok := conn.(*duckdb.Conn)
	if !ok {
		return out, fmt.Errorf("connection is not a *duckdb.Conn")
	}
	rows, err := dconn.QueryContext(ctx, `select ref, owner, coalesce(parent_ref, ''), fingerprint
		from search_owners where signal = 'experiment' and root_key = ?`,
		[]driver.NamedValue{{Ordinal: 1, Value: ingest.FormatUUID(expID)}})
	if err != nil {
		return out, err
	}
	defer rows.Close()
	dest := make([]driver.Value, 4)
	for {
		if err := rows.Next(dest); err != nil {
			break
		}
		ref, _ := dest[0].(string)
		owner, _ := dest[1].(string)
		parent, _ := dest[2].(string)
		fp, _ := dest[3].(string)
		out.fingerprints[ref] = fp
		if (owner == "grade" || owner == "step") && parent != "" {
			out.childCounts[parent]++
		}
	}
	return out, nil
}

func isExperimentHeaderChanged(exp *preparedExperiment, existing existingCatalogue) bool {
	if existing.fingerprints[exp.searchObj.Ref] != exp.searchObj.Fingerprint() {
		return true
	}
	if existing.childCounts[exp.searchObj.Ref] != len(exp.summaryGrades) {
		return true
	}
	for _, g := range exp.summaryGrades {
		if existing.fingerprints[g.searchObj.Ref] != g.searchObj.Fingerprint() {
			return true
		}
	}
	return false
}

func isCaseChanged(c preparedCase, existing existingCatalogue) bool {
	return existing.fingerprints[c.searchObj.Ref] != c.searchObj.Fingerprint()
}

func isResultChanged(r preparedResult, existing existingCatalogue) bool {
	if existing.fingerprints[r.searchObj.Ref] != r.searchObj.Fingerprint() {
		return true
	}
	if existing.childCounts[r.searchObj.Ref] != len(r.grades)+len(r.steps) {
		return true
	}
	for _, g := range r.grades {
		if existing.fingerprints[g.searchObj.Ref] != g.searchObj.Fingerprint() {
			return true
		}
	}
	for _, s := range r.steps {
		if existing.fingerprints[s.searchObj.Ref] != s.searchObj.Fingerprint() {
			return true
		}
	}
	return false
}

func collectCatalogueObjects(exp *preparedExperiment, cases []preparedCase, results []preparedResult) []searchindex.Object {
	objs := make([]searchindex.Object, 0, 1+len(exp.summaryGrades)+len(cases)+len(results)*3)
	objs = append(objs, exp.searchObj)
	for _, g := range exp.summaryGrades {
		objs = append(objs, g.searchObj)
	}
	for _, c := range cases {
		objs = append(objs, c.searchObj)
	}
	for _, r := range results {
		objs = append(objs, r.caseItem.searchObj, r.searchObj)
		for _, g := range r.grades {
			objs = append(objs, g.searchObj)
		}
		for _, s := range r.steps {
			objs = append(objs, s.searchObj)
		}
	}
	return objs
}

func redactOptStr(r *redaction.Redactor, s *string) *string {
	if s == nil {
		return nil
	}
	out := r.String(*s)
	return &out
}

func cloneOpt[T any](v *T) *T {
	if v == nil {
		return nil
	}
	cp := *v
	return &cp
}

func validateOptFinite(label string, v *float64) error {
	if v == nil {
		return nil
	}
	if math.IsNaN(*v) || math.IsInf(*v, 0) {
		return fmt.Errorf("%s: %w: %v", label, ErrNonFiniteFloat, *v)
	}
	return nil
}

func addStrEntry(o *searchindex.Object, key, val string) {
	v := val
	o.Entries = append(o.Entries, searchindex.Entry{
		Path:       []any{key},
		Kind:       "string",
		NativeText: &v,
	})
}

func addOptStrEntry(o *searchindex.Object, key string, val *string) {
	if val == nil {
		return
	}
	addStrEntry(o, key, *val)
}

func addOptUUIDEntry(o *searchindex.Object, key string, val *duckdb.UUID) {
	if val == nil {
		return
	}
	addStrEntry(o, key, ingest.FormatUUID(*val))
}

func addOptU64Entry(o *searchindex.Object, key string, val *uint64) {
	if val == nil {
		return
	}
	text := strconv.FormatUint(*val, 10)
	o.Entries = append(o.Entries, searchindex.Entry{
		Path:       []any{key},
		Kind:       "int64",
		NativeText: &text,
	})
}

func addOptF64Entry(o *searchindex.Object, key string, val *float64) {
	if val == nil {
		return
	}
	text := strconv.FormatFloat(*val, 'g', -1, 64)
	bits := strconv.FormatUint(math.Float64bits(util.CanonicalDouble(*val)), 16)
	o.Entries = append(o.Entries, searchindex.Entry{
		Path:           []any{key},
		Kind:           "double",
		NativeText:     &text,
		NativeIdentity: sha256Hex("double", bits),
	})
}

func addOptBoolEntry(o *searchindex.Object, key string, val *bool) {
	if val == nil {
		return
	}
	text := strconv.FormatBool(*val)
	o.Entries = append(o.Entries, searchindex.Entry{
		Path:       []any{key},
		Kind:       "bool",
		NativeText: &text,
	})
}
