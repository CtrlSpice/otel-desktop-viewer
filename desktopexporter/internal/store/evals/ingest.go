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
// faulty Result rows via BisectingWrite, and indexes search_owners atomically.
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
		plannedToWrite := filterChangedCases(exp.plannedCases, existing)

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

		// Pure header or planned-case update (including summary-only runs with zero Results).
		if len(selectedResults) == 0 {
			if !headerChanged && len(plannedToWrite) == 0 {
				return nil
			}
			if err := ingest.InTransaction(ctx, conn, func() error {
				recordID := duckdb.UUID(uuid.New())
				if err := insertEvalRecord(ctx, conn, exp, recordID, plannedToWrite, nil); err != nil {
					return err
				}
				objs := collectCatalogueObjects(exp, plannedToWrite, nil)
				exec := searchindex.ConnExecutor(conn)
				if err := searchindex.Write(ctx, exec, objs); err != nil {
					return err
				}
				return searchindex.CollectGarbage(ctx, exec)
			}); err != nil {
				return err
			}
			outcome.WrittenRecords = 1
			return nil
		}

		rejected, writeErr := ingest.BisectingWrite(ctx, len(selectedResults), selectedSkip, func(lo, hi int) error {
			var committedRecords, committedResults int
			err := ingest.InTransaction(ctx, conn, func() error {
				slice := make([]preparedResult, 0, hi-lo)
				caseByID := map[duckdb.UUID]preparedCase{}
				caseOrder := make([]duckdb.UUID, 0, len(plannedToWrite)+(hi-lo))
				if lo == 0 {
					for _, c := range plannedToWrite {
						if _, ok := caseByID[c.id]; !ok {
							caseByID[c.id] = c
							caseOrder = append(caseOrder, c.id)
						}
					}
				}
				for idx := lo; idx < hi; idx++ {
					if _, bad := selectedSkip[idx]; bad {
						continue
					}
					r := selectedResults[idx]
					slice = append(slice, r)
					if isCaseChanged(r.caseItem, existing) {
						if _, ok := caseByID[r.caseID]; !ok {
							caseByID[r.caseID] = r.caseItem
							caseOrder = append(caseOrder, r.caseID)
						}
					}
				}
				casesForBatch := make([]preparedCase, 0, len(caseOrder))
				for _, cid := range caseOrder {
					casesForBatch = append(casesForBatch, caseByID[cid])
				}

				recordsWritten := 0
				if len(slice) == 0 {
					if !headerChanged && len(casesForBatch) == 0 {
						return nil
					}
					recordID := duckdb.UUID(uuid.New())
					if err := insertEvalRecord(ctx, conn, exp, recordID, casesForBatch, nil); err != nil {
						return err
					}
					recordsWritten++
				} else {
					for start := 0; start < len(slice); start += MaxResultsPerRecord {
						if err := ctx.Err(); err != nil {
							return err
						}
						end := min(start+MaxResultsPerRecord, len(slice))
						chunkCases := []preparedCase(nil)
						if start == 0 {
							chunkCases = casesForBatch
						}
						recordID := duckdb.UUID(uuid.New())
						if err := insertEvalRecord(ctx, conn, exp, recordID, chunkCases, slice[start:end]); err != nil {
							return err
						}
						recordsWritten++
					}
				}

				exec := searchindex.ConnExecutor(conn)
				objs := collectCatalogueObjects(exp, casesForBatch, slice)
				if err := searchindex.Write(ctx, exec, objs); err != nil {
					return fmt.Errorf("%w: %w", ingest.ErrNotRowFault, err)
				}
				if err := searchindex.CollectGarbage(ctx, exec); err != nil {
					return fmt.Errorf("%w: %w", ingest.ErrNotRowFault, err)
				}
				committedRecords = recordsWritten
				committedResults = len(slice)
				return nil
			})
			if err == nil {
				outcome.WrittenRecords += committedRecords
				outcome.WrittenResults += committedResults
			}
			return err
		})
		if writeErr != nil {
			return writeErr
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

	summaryGrades := make([]preparedGrade, 0, len(batch.SummaryGrades))
	for i, g := range batch.SummaryGrades {
		pg, gErr := prepareGrade(r, rootKey, expRef, g, func(src, gName, grader *string) duckdb.UUID {
			return SummaryGradeID(expID, src, gName, grader, uint64(i))
		})
		if gErr != nil {
			return nil, nil, nil, fmt.Errorf("%w: summary_grades[%d]: %w", ErrInvalidContainer, i, gErr)
		}
		summaryGrades = append(summaryGrades, pg)
	}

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
		if err := expObj.AddNative("config", cfgBytes); err != nil {
			return nil, nil, nil, fmt.Errorf("%w: index config: %w", ErrInvalidContainer, err)
		}
	}
	if metaBytes != nil {
		if err := expObj.AddNative("metadata", metaBytes); err != nil {
			return nil, nil, nil, fmt.Errorf("%w: index metadata: %w", ErrInvalidContainer, err)
		}
	}

	seenPlanned := map[duckdb.UUID]bool{}
	plannedCases := make([]preparedCase, 0, len(batch.Cases))
	for i, c := range batch.Cases {
		pc, cErr := prepareCase(r, expID, expRef, c)
		if cErr != nil {
			return nil, nil, nil, fmt.Errorf("%w: cases[%d]: %w", ErrInvalidContainer, i, cErr)
		}
		if !seenPlanned[pc.id] {
			seenPlanned[pc.id] = true
			plannedCases = append(plannedCases, pc)
		}
	}

	results := make([]preparedResult, len(batch.Results))
	skip := map[int]error{}
	for i, item := range batch.Results {
		pr, rErr := prepareResult(r, expID, expRef, observed, item)
		if rErr != nil {
			skip[i] = rErr
			continue
		}
		results[i] = pr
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

func prepareCase(r *redaction.Redactor, expID duckdb.UUID, expRef string, c CaseInput) (preparedCase, error) {
	named := NamedCaseID(redactOptStr(r, c.SourceCaseID))
	name := redactOptStr(r, c.Name)
	inVal := c.Input.Redact(r)
	targetVal := c.Target.Redact(r)
	metaVal := c.Metadata.Redact(r)

	id, err := CaseID(named, inVal, targetVal)
	if err != nil {
		return preparedCase{}, err
	}
	inBytes, err := inVal.EncodeVariant()
	if err != nil {
		return preparedCase{}, fmt.Errorf("case input: %w", err)
	}
	targetBytes, err := targetVal.EncodeVariant()
	if err != nil {
		return preparedCase{}, fmt.Errorf("case target: %w", err)
	}
	metaBytes, err := metaVal.EncodeVariant()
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
	addOptStrEntry(&obj, "source_case_id", named)
	addOptU64Entry(&obj, "ordinal", c.Ordinal)
	addOptStrEntry(&obj, "name", name)
	if inBytes != nil {
		if err := obj.AddNative("input", inBytes); err != nil {
			return preparedCase{}, err
		}
	}
	if targetBytes != nil {
		if err := obj.AddNative("target", targetBytes); err != nil {
			return preparedCase{}, err
		}
	}
	if metaBytes != nil {
		if err := obj.AddNative("metadata", metaBytes); err != nil {
			return preparedCase{}, err
		}
	}

	return preparedCase{
		id:            id,
		sourceCaseID:  named,
		ordinal:       cloneOpt(c.Ordinal),
		name:          name,
		inputBytes:    inBytes,
		targetBytes:   targetBytes,
		metadataBytes: metaBytes,
		searchObj:     obj,
	}, nil
}

func prepareResult(r *redaction.Redactor, expID duckdb.UUID, expRef string, defaultObserved uint64, item ResultInput) (preparedResult, error) {
	pc, err := prepareCase(r, expID, expRef, item.Case)
	if err != nil {
		return preparedResult{}, err
	}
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

	resID := ResultID(expID, sourceResultID, pc.id, item.RepeatIndex)
	rootKey := ingest.FormatUUID(expID)
	resKey := ingest.FormatUUID(resID)
	resRef := "experiment:result:" + resKey

	obs := defaultObserved
	if item.ObservedTimestamp != nil && *item.ObservedTimestamp != 0 {
		obs = *item.ObservedTimestamp
	}

	grades := make([]preparedGrade, 0, len(item.Grades))
	for i, g := range item.Grades {
		pg, gErr := prepareGrade(r, rootKey, resRef, g, func(src, gName, grader *string) duckdb.UUID {
			return ResultGradeID(resID, src, gName, grader, uint64(i))
		})
		if gErr != nil {
			return preparedResult{}, fmt.Errorf("grades[%d]: %w", i, gErr)
		}
		grades = append(grades, pg)
	}

	steps := make([]preparedStep, 0, len(item.Steps))
	for i, s := range item.Steps {
		ps, sErr := prepareStep(r, rootKey, resRef, resID, uint64(i), s)
		if sErr != nil {
			return preparedResult{}, fmt.Errorf("steps[%d]: %w", i, sErr)
		}
		steps = append(steps, ps)
	}

	obj := searchindex.Object{
		Ref:       resRef,
		Signal:    "experiment",
		Owner:     "result",
		RootKey:   rootKey,
		RecordKey: resKey,
		ParentRef: pc.searchObj.Ref,
	}
	addStrEntry(&obj, "case_id", ingest.FormatUUID(pc.id))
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
		if err := obj.AddNative("output", outBytes); err != nil {
			return preparedResult{}, err
		}
	}
	if extrasBytes != nil {
		if err := obj.AddNative("extras", extrasBytes); err != nil {
			return preparedResult{}, err
		}
	}

	return preparedResult{
		id:                resID,
		caseItem:          pc,
		caseID:            pc.id,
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
		if err := obj.AddNative("extras", extrasBytes); err != nil {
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
	fallbackOrdinal uint64,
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

	id := StepID(resID, src, s.Ordinal, fallbackOrdinal, kind, name)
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
		if err := obj.AddNative("input", inBytes); err != nil {
			return preparedStep{}, err
		}
	}
	if outBytes != nil {
		if err := obj.AddNative("output", outBytes); err != nil {
			return preparedStep{}, err
		}
	}
	if extrasBytes != nil {
		if err := obj.AddNative("extras", extrasBytes); err != nil {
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

func filterChangedCases(cases []preparedCase, existing existingCatalogue) []preparedCase {
	var out []preparedCase
	for _, c := range cases {
		if isCaseChanged(c, existing) {
			out = append(out, c)
		}
	}
	return out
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
