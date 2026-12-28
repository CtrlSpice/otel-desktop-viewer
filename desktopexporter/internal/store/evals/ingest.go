package evals

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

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

// storedString holds an optional text value safe to persist because it was
// either freshly sealed by a Redactor or scanned back from already-redacted
// DuckDB storage in loadStoredExperimentState.
type storedString struct {
	redacted redaction.RedactedString
	fromDB   string
	isFromDB bool
}

func storedFromRedacted(rs *redaction.RedactedString) *storedString {
	if rs == nil {
		return nil
	}
	return &storedString{redacted: *rs}
}

func scanStoredOptStr(v driver.Value) *storedString {
	if s, ok := v.(string); ok {
		return &storedString{fromDB: s, isFromDB: true}
	}
	return nil
}

func (s *storedString) value() (string, error) {
	if s == nil {
		return "", redaction.ErrUnsealedPayload
	}
	if s.isFromDB {
		return s.fromDB, nil
	}
	return s.redacted.Value()
}

// stepLink holds a step parent or turn reference that is either a canonical
// UUID, a freshly sealed RedactedString, or a string extracted directly from
// an already-sealed RedactedValue.
type stepLink struct {
	uuidVal       duckdb.UUID
	isUUID        bool
	redacted      redaction.RedactedString
	fromSealedVal string
	isFromVal     bool
}

func stepLinkFromUUID(id duckdb.UUID) *stepLink {
	return &stepLink{uuidVal: id, isUUID: true}
}

func stepLinkFromRedacted(rs *redaction.RedactedString) *stepLink {
	if rs == nil {
		return nil
	}
	return &stepLink{redacted: *rs}
}

func (l *stepLink) value() (string, error) {
	if l == nil {
		return "", redaction.ErrUnsealedPayload
	}
	if l.isUUID {
		return ingest.FormatUUID(l.uuidVal), nil
	}
	if l.isFromVal {
		return l.fromSealedVal, nil
	}
	return l.redacted.Value()
}

type redactedCaseInput struct {
	sourceCaseID *redaction.RedactedString
	ordinal      *uint64
	name         *redaction.RedactedString
	input        RedactedValue
	target       RedactedValue
	metadata     RedactedValue
}

type preparedGrade struct {
	id                duckdb.UUID
	sourceGradeID     *storedString
	name              *storedString
	grader            *storedString
	passed            *bool
	score             *float64
	explanation       *storedString
	traceID           *duckdb.UUID
	spanID            *uint64
	observedTimestamp *uint64
	extrasBytes       []byte
	searchObj         searchindex.Object
}

type preparedStep struct {
	id                duckdb.UUID
	sourceStepID      *redaction.RedactedString
	parentStepID      *stepLink
	turnStepID        *stepLink
	sourceKey         string
	localKey          string
	parentLocalKey    string
	turnLocalKey      string
	ordinal           *uint64
	kind              *redaction.RedactedString
	name              *redaction.RedactedString
	status            *redaction.RedactedString
	errorMessage      *redaction.RedactedString
	inputBytes        []byte
	outputBytes       []byte
	observedTimestamp *uint64
	startTime         *uint64
	endTime           *uint64
	duration          *uint64
	inputTokens       *uint64
	outputTokens      *uint64
	cacheTokens       *uint64
	reasoningTokens   *uint64
	totalTokens       *uint64
	cost              *float64
	costCurrency      *redaction.RedactedString
	traceID           *duckdb.UUID
	spanID            *uint64
	extrasBytes       []byte
	searchObj         searchindex.Object
}

type preparedCase struct {
	id            duckdb.UUID
	sourceCaseID  *storedString
	ordinal       *uint64
	name          *storedString
	inputBytes    []byte
	targetBytes   []byte
	metadataBytes []byte
	searchObj     searchindex.Object
}

type preparedResult struct {
	id                duckdb.UUID
	caseItem          preparedCase
	caseID            duckdb.UUID
	sourceResultID    *redaction.RedactedString
	repeatIndex       *uint64
	ordinal           *uint64
	status            *redaction.RedactedString
	errorMessage      *redaction.RedactedString
	outputBytes       []byte
	observedTimestamp *uint64
	explicitObserved  bool
	startTime         *uint64
	endTime           *uint64
	duration          *uint64
	inputTokens       *uint64
	outputTokens      *uint64
	totalTokens       *uint64
	cost              *float64
	costCurrency      *redaction.RedactedString
	traceID           *duckdb.UUID
	spanID            *uint64
	extrasBytes       []byte
	grades            []preparedGrade
	steps             []preparedStep
	searchObj         searchindex.Object
}

type preparedExperiment struct {
	id                duckdb.UUID
	evaluation        redaction.RedactedString
	name              redaction.RedactedString
	source            redaction.RedactedString
	sourceEvalID      *redaction.RedactedString
	sourcePath        *storedString
	model             *redaction.RedactedString
	agent             *redaction.RedactedString
	promptVariant     *redaction.RedactedString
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
	costCurrency      *storedString
	traceID           *duckdb.UUID
	spanID            *uint64
	summaryGrades     []preparedGrade
	plannedCases      []preparedCase
	searchObj         searchindex.Object
}

const stripSupersededElementsSQL = `with latest_exp as (
    select max(received_order) as max_order
    from eval_records
    where id = $1::uuid
),
winning_cases as (
    select record_id, list(case_id) as case_ids
    from (
        select record_id, case_id
        from (
            select record_id, received_order, (unnest(cases)).id as case_id
            from eval_records
            where id = $1::uuid
        ) raw_cases
        qualify row_number() over(partition by case_id order by received_order desc) = 1
    ) latest_cases
    group by record_id
),
winning_results as (
    select record_id, list(result_id) as result_ids
    from (
        select record_id, result_id
        from (
            select record_id, received_order, (unnest(results)).id as result_id
            from eval_records
            where id = $1::uuid
        ) raw_results
        qualify row_number() over(partition by result_id order by received_order desc) = 1
    ) latest_results
    group by record_id
),
stale_rows as (
    select old_er.record_id,
           coalesce(wc.case_ids, []::uuid[]) as keep_case_ids,
           coalesce(wr.result_ids, []::uuid[]) as keep_result_ids
    from eval_records old_er
    join latest_exp le on old_er.received_order < le.max_order
    left join winning_cases wc on wc.record_id = old_er.record_id
    left join winning_results wr on wr.record_id = old_er.record_id
    where old_er.id = $1::uuid
)
update eval_records as er
set summary_grades = list_filter(er.summary_grades, lambda _: false),
    cases = list_filter(er.cases, lambda c: list_contains(sr.keep_case_ids, c.id)),
    results = list_filter(er.results, lambda r: list_contains(sr.keep_result_ids, r.id)),
    grades = list_filter(er.grades, lambda g: list_contains(sr.keep_result_ids, g.result_id))
from stale_rows sr
where er.record_id = sr.record_id`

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

// IngestExperiment scrubs secrets, validates numeric/UUID/UTF-8 invariants, encodes
// Variant payloads outside the store lock, skips unchanged items, refuses
// invalid Result rows up front, prunes superseded batches, and indexes search_owners atomically.
func IngestExperiment(ctx context.Context, st *store.Store, batch ExperimentBatch, redactor *redaction.Redactor) (IngestOutcome, error) {
	if redactor == nil {
		return IngestOutcome{}, redaction.ErrNilRedactor
	}

	defaultNow := uint64(time.Now().UnixNano())
	exp, results, skip, err := prepareBatch(batch, redactor, defaultNow)
	if err != nil {
		if errors.Is(err, redaction.ErrNilRedactor) || errors.Is(err, redaction.ErrUnsealedPayload) {
			return IngestOutcome{}, err
		}
		return IngestOutcome{}, errors.Join(err, RecordContainerFailure(ctx, st, 1))
	}

	var outcome IngestOutcome
	outcome.ExperimentID = exp.id

	err = st.WithConn(func(conn driver.Conn) error {
		existing, err := loadExistingCatalogue(ctx, conn, exp.id)
		if err != nil {
			return err
		}
		hadPriorState := existing.hadPrior
		if _, hasExp := existing.fingerprints[exp.searchObj.Ref]; hasExp {
			storedState, err := loadStoredExperimentState(ctx, conn, exp.id)
			if err != nil {
				return err
			}
			if storedState != nil {
				if err := inheritStoredState(exp, results, skip, batch, storedState); err != nil {
					return err
				}
			}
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
		rejected := ingest.NewRejected(selectedSkip)
		if len(selectedResults) > 0 {
			slice := make([]preparedResult, 0, len(selectedResults)-len(selectedSkip))
			for idx, r := range selectedResults {
				if _, bad := selectedSkip[idx]; bad {
					continue
				}
				slice = append(slice, r)
			}
			if len(slice) > 0 {
				var intervalRecords int
				var writtenMap map[string]string
				var removedRefs []string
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
					expUUID := ingest.FormatUUID(exp.id)
					if hadPriorState && len(slice) > 0 {
						sliceResultIDs := make([]string, len(slice))
						for i, r := range slice {
							sliceResultIDs[i] = ingest.FormatUUID(r.id)
						}
						if _, err := exec.ExecContext(ctx, `delete from eval_step_payloads
							where experiment_id = $1::uuid
							  and step_id in (
							      select id from eval_step_rows
							      where experiment_id = $1::uuid
							        and result_id in (select id from uuid_list($2))
							  )`, expUUID, sliceResultIDs); err != nil {
							return err
						}
						if _, err := exec.ExecContext(ctx, `delete from eval_step_rows
							where experiment_id = $1::uuid
							  and result_id in (select id from uuid_list($2))`, expUUID, sliceResultIDs); err != nil {
							return err
						}
					}
					if err := insertEvalSteps(ctx, conn, exp.id, slice); err != nil {
						return err
					}
					if _, err := exec.ExecContext(ctx, stripSupersededElementsSQL, expUUID); err != nil {
						return err
					}
					if _, err := exec.ExecContext(ctx, pruneSupersededRecordsSQL, expUUID); err != nil {
						return err
					}
					objs, txWritten := collectCatalogueObjects(exp, allCases, slice, existing)
					writtenMap = txWritten
					if len(objs) > 0 {
						if err := searchindex.Write(ctx, exec, objs); err != nil {
							return err
						}
					}
					var staleIDs []int64
					if hadPriorState && len(existing.ownerIDs) > 0 {
						var staleRefs []string
						var staleErr error
						staleIDs, staleRefs, staleErr = findStaleExperimentOwnerIDs(ctx, conn, exp.id, existing.ownerIDs)
						if staleErr != nil {
							return staleErr
						}
						removedRefs = staleRefs
						if len(staleIDs) > 0 {
							if err := searchindex.DeleteOwnersByIDs(ctx, exec, staleIDs); err != nil {
								return err
							}
						}
					}
					if hadPriorState && (hasUpdatedCatalogueObject(objs) || len(staleIDs) > 0) {
						if err := rebuildExperimentRootTokens(ctx, conn, exp.id); err != nil {
							return err
						}
					}
					return nil
				})
				if txErr != nil {
					return txErr
				}
				outcome.WrittenRecords += intervalRecords
				outcome.WrittenResults += len(slice)
				for _, cid := range intervalCases {
					committedCases[cid] = true
				}
				for _, ref := range removedRefs {
					delete(existing.ownerIDs, ref)
					delete(existing.fingerprints, ref)
				}
				for ref, fp := range writtenMap {
					existing.fingerprints[ref] = fp
				}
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
		skipEmptyFailedExperiment := !hadPriorState && len(batch.Results) > 0 && outcome.WrittenResults == 0 && len(remainingCases) == 0 && len(exp.summaryGrades) == 0
		if !skipEmptyFailedExperiment && (len(remainingCases) > 0 || (outcome.WrittenRecords == 0 && headerChanged)) {
			var extraRecords int
			var writtenMap map[string]string
			var removedRefs []string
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
				expUUID := ingest.FormatUUID(exp.id)
				if _, err := exec.ExecContext(ctx, stripSupersededElementsSQL, expUUID); err != nil {
					return err
				}
				if _, err := exec.ExecContext(ctx, pruneSupersededRecordsSQL, expUUID); err != nil {
					return err
				}
				objs, txWritten := collectCatalogueObjects(exp, remainingCases, nil, existing)
				writtenMap = txWritten
				if len(objs) > 0 {
					if err := searchindex.Write(ctx, exec, objs); err != nil {
						return err
					}
				}
				var staleIDs []int64
				if hadPriorState && len(existing.ownerIDs) > 0 {
					var staleRefs []string
					var staleErr error
					staleIDs, staleRefs, staleErr = findStaleExperimentOwnerIDs(ctx, conn, exp.id, existing.ownerIDs)
					if staleErr != nil {
						return staleErr
					}
					removedRefs = staleRefs
					if len(staleIDs) > 0 {
						if err := searchindex.DeleteOwnersByIDs(ctx, exec, staleIDs); err != nil {
							return err
						}
					}
				}
				if hadPriorState && (hasUpdatedCatalogueObject(objs) || len(staleIDs) > 0) {
					if err := rebuildExperimentRootTokens(ctx, conn, exp.id); err != nil {
						return err
					}
				}
				return nil
			}); err != nil {
				return err
			}
			for _, ref := range removedRefs {
				delete(existing.ownerIDs, ref)
				delete(existing.fingerprints, ref)
			}
			for ref, fp := range writtenMap {
				existing.fingerprints[ref] = fp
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

func prepareBatch(batch ExperimentBatch, r *redaction.Redactor, defaultNow uint64) (*preparedExperiment, []preparedResult, map[int]error, error) {
	if r == nil {
		return nil, nil, nil, redaction.ErrNilRedactor
	}
	for _, field := range []struct {
		label string
		value string
	}{
		{"evaluation", batch.Evaluation},
		{"source", batch.Source},
		{"name", batch.Name},
	} {
		if err := validateUTF8(field.label, field.value); err != nil {
			return nil, nil, nil, fmt.Errorf("%w: %w", ErrInvalidContainer, err)
		}
	}
	for _, field := range []struct {
		label string
		value *string
	}{
		{"source_eval_id", batch.SourceEvalID},
		{"source_path", batch.SourcePath},
		{"model", batch.Model},
		{"agent", batch.Agent},
		{"prompt_variant", batch.PromptVariant},
		{"cost_currency", batch.CostCurrency},
	} {
		if err := validateOptUTF8(field.label, field.value); err != nil {
			return nil, nil, nil, fmt.Errorf("%w: %w", ErrInvalidContainer, err)
		}
	}
	evaluation, evalEmpty, err := sealTrimmedString(r, batch.Evaluation)
	if err != nil {
		return nil, nil, nil, err
	}
	if evalEmpty {
		return nil, nil, nil, fmt.Errorf("%w: evaluation name is required", ErrInvalidContainer)
	}
	source, sourceEmpty, err := sealTrimmedString(r, batch.Source)
	if err != nil {
		return nil, nil, nil, err
	}
	if sourceEmpty {
		return nil, nil, nil, fmt.Errorf("%w: source is required", ErrInvalidContainer)
	}
	name, nameEmpty, err := sealTrimmedString(r, batch.Name)
	if err != nil {
		return nil, nil, nil, err
	}
	if nameEmpty {
		name = evaluation
	}

	rawEvaluation := strings.TrimSpace(batch.Evaluation)
	rawSource := strings.TrimSpace(batch.Source)
	rawName := strings.TrimSpace(batch.Name)
	if rawName == "" {
		rawName = rawEvaluation
	}

	sourceEvalID, err := r.SealOptString(batch.SourceEvalID)
	if err != nil {
		return nil, nil, nil, err
	}
	sourcePathSealed, err := r.SealOptString(batch.SourcePath)
	if err != nil {
		return nil, nil, nil, err
	}
	model, err := r.SealOptString(batch.Model)
	if err != nil {
		return nil, nil, nil, err
	}
	agent, err := r.SealOptString(batch.Agent)
	if err != nil {
		return nil, nil, nil, err
	}
	promptVariant, err := r.SealOptString(batch.PromptVariant)
	if err != nil {
		return nil, nil, nil, err
	}
	costCurrencySealed, err := r.SealOptString(batch.CostCurrency)
	if err != nil {
		return nil, nil, nil, err
	}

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

	cfgVal, err := batch.Config.Redact(r)
	if err != nil {
		return nil, nil, nil, err
	}
	cfgBytes, err := cfgVal.EncodeVariant()
	if err != nil {
		if errors.Is(err, redaction.ErrUnsealedPayload) {
			return nil, nil, nil, err
		}
		return nil, nil, nil, fmt.Errorf("%w: experiment config: %w", ErrInvalidContainer, err)
	}
	metaVal, err := batch.Metadata.Redact(r)
	if err != nil {
		return nil, nil, nil, err
	}
	metaBytes, err := metaVal.EncodeVariant()
	if err != nil {
		if errors.Is(err, redaction.ErrUnsealedPayload) {
			return nil, nil, nil, err
		}
		return nil, nil, nil, fmt.Errorf("%w: experiment metadata: %w", ErrInvalidContainer, err)
	}

	observed := batch.ObservedTimestamp
	if observed == 0 {
		observed = defaultNow
	}

	expID := ExperimentID(rawSource, batch.SourceEvalID, rawEvaluation, rawName, batch.Model, batch.Agent, batch.PromptVariant)
	rootKey := ingest.FormatUUID(expID)
	expRef := "experiment:experiment:" + rootKey

	rawSummaryGrades := make([]preparedGrade, 0, len(batch.SummaryGrades))
	for i, g := range batch.SummaryGrades {
		pg, gErr := prepareGrade(r, rootKey, expRef, g, func(src, gName, grader *string) duckdb.UUID {
			return SummaryGradeID(expID, src, gName, grader, uint64(i))
		})
		if gErr != nil {
			if errors.Is(gErr, redaction.ErrNilRedactor) || errors.Is(gErr, redaction.ErrUnsealedPayload) {
				return nil, nil, nil, gErr
			}
			return nil, nil, nil, fmt.Errorf("%w: summary_grades[%d]: %w", ErrInvalidContainer, i, gErr)
		}
		rawSummaryGrades = append(rawSummaryGrades, pg)
	}
	summaryGrades := dedupByID(rawSummaryGrades, func(g preparedGrade) duckdb.UUID { return g.id })

	// Build one canonical Case definition per CaseID across batch.Cases and surviving
	// valid Results so rejected or superseded Result rows never mutate shared Cases.
	canonicalInputs := map[duckdb.UUID]redactedCaseInput{}
	plannedOrder := make([]duckdb.UUID, 0, len(batch.Cases))
	seenPlanned := map[duckdb.UUID]bool{}
	for i, c := range batch.Cases {
		cid, redacted, cErr := redactAndIdentifyCase(r, c)
		if cErr != nil {
			if errors.Is(cErr, redaction.ErrNilRedactor) || errors.Is(cErr, redaction.ErrUnsealedPayload) {
				return nil, nil, nil, cErr
			}
			return nil, nil, nil, fmt.Errorf("%w: cases[%d]: %w", ErrInvalidContainer, i, cErr)
		}
		canonicalInputs[cid] = mergeRedactedCaseInput(canonicalInputs[cid], redacted)
		if !seenPlanned[cid] {
			seenPlanned[cid] = true
			plannedOrder = append(plannedOrder, cid)
		}
	}

	rawResults := make([]preparedResult, len(batch.Results))
	rawCases := make([]redactedCaseInput, len(batch.Results))
	rawSkip := map[int]error{}
	for i, item := range batch.Results {
		if item.RowError != nil {
			rawSkip[i] = item.RowError
			continue
		}
		cid, redactedCase, cErr := redactAndIdentifyCase(r, item.Case)
		if cErr != nil {
			if errors.Is(cErr, redaction.ErrNilRedactor) || errors.Is(cErr, redaction.ErrUnsealedPayload) {
				return nil, nil, nil, cErr
			}
			rawSkip[i] = cErr
			continue
		}
		caseRef := "experiment:case:" + rootKey + ":" + ingest.FormatUUID(cid)
		pr, rErr := prepareResult(r, expID, observed, cid, caseRef, item)
		if rErr != nil {
			if errors.Is(rErr, redaction.ErrNilRedactor) || errors.Is(rErr, redaction.ErrUnsealedPayload) {
				return nil, nil, nil, rErr
			}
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
		canonicalInputs[pr.caseID] = mergeRedactedCaseInput(canonicalInputs[pr.caseID], rawCases[i])
		results = append(results, pr)
	}

	canonicalCases := make(map[duckdb.UUID]preparedCase, len(canonicalInputs))
	for cid, merged := range canonicalInputs {
		pc, cErr := buildPreparedCase(expID, expRef, cid, merged)
		if cErr != nil {
			if errors.Is(cErr, redaction.ErrUnsealedPayload) {
				return nil, nil, nil, cErr
			}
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
		sourcePath:        storedFromRedacted(sourcePathSealed),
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
		costCurrency:      storedFromRedacted(costCurrencySealed),
		traceID:           traceID,
		spanID:            spanID,
		summaryGrades:     summaryGrades,
		plannedCases:      plannedCases,
	}
	expObj, err := buildExperimentSearchObj(exp)
	if err != nil {
		if errors.Is(err, redaction.ErrUnsealedPayload) {
			return nil, nil, nil, err
		}
		return nil, nil, nil, fmt.Errorf("%w: %w", ErrInvalidContainer, err)
	}
	exp.searchObj = expObj
	return exp, results, skip, nil
}

func buildExperimentSearchObj(exp *preparedExperiment) (searchindex.Object, error) {
	rootKey := ingest.FormatUUID(exp.id)
	expObj := searchindex.Object{
		Ref:       "experiment:experiment:" + rootKey,
		Signal:    "experiment",
		Owner:     "experiment",
		RootKey:   rootKey,
		RecordKey: rootKey,
	}
	if err := addStrEntry(&expObj, "evaluation", exp.evaluation); err != nil {
		return searchindex.Object{}, err
	}
	if err := addStrEntry(&expObj, "name", exp.name); err != nil {
		return searchindex.Object{}, err
	}
	if err := addStrEntry(&expObj, "source", exp.source); err != nil {
		return searchindex.Object{}, err
	}
	if err := addOptStrEntry(&expObj, "source_eval_id", exp.sourceEvalID); err != nil {
		return searchindex.Object{}, err
	}
	if err := addOptStoredStrEntry(&expObj, "source_path", exp.sourcePath); err != nil {
		return searchindex.Object{}, err
	}
	if err := addOptStrEntry(&expObj, "model", exp.model); err != nil {
		return searchindex.Object{}, err
	}
	if err := addOptStrEntry(&expObj, "agent", exp.agent); err != nil {
		return searchindex.Object{}, err
	}
	if err := addOptStrEntry(&expObj, "prompt_variant", exp.promptVariant); err != nil {
		return searchindex.Object{}, err
	}
	addOptU64Entry(&expObj, "observed_timestamp", &exp.observedTimestamp)
	addOptU64Entry(&expObj, "start_time", exp.startTime)
	addOptU64Entry(&expObj, "end_time", exp.endTime)
	addOptU64Entry(&expObj, "duration", exp.duration)
	addOptU64Entry(&expObj, "input_tokens", exp.inputTokens)
	addOptU64Entry(&expObj, "output_tokens", exp.outputTokens)
	addOptU64Entry(&expObj, "total_tokens", exp.totalTokens)
	addOptF64Entry(&expObj, "cost", exp.cost)
	if err := addOptStoredStrEntry(&expObj, "cost_currency", exp.costCurrency); err != nil {
		return searchindex.Object{}, err
	}
	addOptUUIDEntry(&expObj, "trace_id", exp.traceID)
	addOptU64Entry(&expObj, "span_id", exp.spanID)
	if exp.configBytes != nil {
		if err := expObj.AddNativeDocument("config", exp.configBytes); err != nil {
			return searchindex.Object{}, fmt.Errorf("index config: %w", err)
		}
	}
	if exp.metadataBytes != nil {
		if err := expObj.AddNativeDocument("metadata", exp.metadataBytes); err != nil {
			return searchindex.Object{}, fmt.Errorf("index metadata: %w", err)
		}
	}
	return expObj, nil
}

func redactAndIdentifyCase(r *redaction.Redactor, c CaseInput) (duckdb.UUID, redactedCaseInput, error) {
	if r == nil {
		return duckdb.UUID{}, redactedCaseInput{}, redaction.ErrNilRedactor
	}
	if err := validateOptUTF8("source_case_id", c.SourceCaseID); err != nil {
		return duckdb.UUID{}, redactedCaseInput{}, err
	}
	if err := validateOptUTF8("case name", c.Name); err != nil {
		return duckdb.UUID{}, redactedCaseInput{}, err
	}
	if err := c.Metadata.Validate(); err != nil {
		return duckdb.UUID{}, redactedCaseInput{}, fmt.Errorf("case metadata: %w", err)
	}
	id, err := CaseID(c.SourceCaseID, c.Input, c.Target)
	if err != nil {
		return duckdb.UUID{}, redactedCaseInput{}, err
	}
	sourceCaseID, err := sealCleanOptionalID(r, c.SourceCaseID)
	if err != nil {
		return duckdb.UUID{}, redactedCaseInput{}, err
	}
	name, err := r.SealOptString(c.Name)
	if err != nil {
		return duckdb.UUID{}, redactedCaseInput{}, err
	}
	inVal, err := c.Input.Redact(r)
	if err != nil {
		return duckdb.UUID{}, redactedCaseInput{}, err
	}
	targetVal, err := c.Target.Redact(r)
	if err != nil {
		return duckdb.UUID{}, redactedCaseInput{}, err
	}
	metaVal, err := c.Metadata.Redact(r)
	if err != nil {
		return duckdb.UUID{}, redactedCaseInput{}, err
	}
	redacted := redactedCaseInput{
		sourceCaseID: sourceCaseID,
		ordinal:      cloneOpt(c.Ordinal),
		name:         name,
		input:        inVal,
		target:       targetVal,
		metadata:     metaVal,
	}
	return id, redacted, nil
}

func mergeRedactedCaseInput(base, incoming redactedCaseInput) redactedCaseInput {
	out := incoming
	if out.sourceCaseID == nil {
		out.sourceCaseID = base.sourceCaseID
	}
	if out.ordinal == nil {
		out.ordinal = base.ordinal
	}
	if out.name == nil {
		out.name = base.name
	}
	if !out.metadata.IsRecorded() && base.metadata.IsRecorded() {
		out.metadata = base.metadata
	}
	return out
}

func buildPreparedCase(expID duckdb.UUID, expRef string, id duckdb.UUID, c redactedCaseInput) (preparedCase, error) {
	inBytes, err := c.input.EncodeVariant()
	if err != nil {
		return preparedCase{}, fmt.Errorf("case input: %w", err)
	}
	targetBytes, err := c.target.EncodeVariant()
	if err != nil {
		return preparedCase{}, fmt.Errorf("case target: %w", err)
	}
	metaBytes, err := c.metadata.EncodeVariant()
	if err != nil {
		return preparedCase{}, fmt.Errorf("case metadata: %w", err)
	}
	pc := preparedCase{
		id:            id,
		sourceCaseID:  storedFromRedacted(c.sourceCaseID),
		ordinal:       c.ordinal,
		name:          storedFromRedacted(c.name),
		inputBytes:    inBytes,
		targetBytes:   targetBytes,
		metadataBytes: metaBytes,
	}
	obj, err := buildCaseSearchObj(expID, expRef, pc)
	if err != nil {
		return preparedCase{}, err
	}
	pc.searchObj = obj
	return pc, nil
}

func buildCaseSearchObj(expID duckdb.UUID, expRef string, c preparedCase) (searchindex.Object, error) {
	rootKey := ingest.FormatUUID(expID)
	recKey := rootKey + ":" + ingest.FormatUUID(c.id)
	obj := searchindex.Object{
		Ref:       "experiment:case:" + recKey,
		Signal:    "experiment",
		Owner:     "case",
		RootKey:   rootKey,
		RecordKey: recKey,
		ParentRef: expRef,
	}
	if err := addOptStoredStrEntry(&obj, "source_case_id", c.sourceCaseID); err != nil {
		return searchindex.Object{}, err
	}
	addOptU64Entry(&obj, "ordinal", c.ordinal)
	if err := addOptStoredStrEntry(&obj, "name", c.name); err != nil {
		return searchindex.Object{}, err
	}
	if c.inputBytes != nil {
		if err := obj.AddNativeDocument("input", c.inputBytes); err != nil {
			return searchindex.Object{}, err
		}
	}
	if c.targetBytes != nil {
		if err := obj.AddNativeDocument("target", c.targetBytes); err != nil {
			return searchindex.Object{}, err
		}
	}
	if c.metadataBytes != nil {
		if err := obj.AddNativeDocument("metadata", c.metadataBytes); err != nil {
			return searchindex.Object{}, err
		}
	}
	return obj, nil
}

func prepareResult(r *redaction.Redactor, expID duckdb.UUID, defaultObserved uint64, caseID duckdb.UUID, caseRef string, item ResultInput) (preparedResult, error) {
	if r == nil {
		return preparedResult{}, redaction.ErrNilRedactor
	}
	for _, field := range []struct {
		label string
		value *string
	}{
		{"source_result_id", item.SourceResultID},
		{"status", item.Status},
		{"error_message", item.ErrorMessage},
		{"cost_currency", item.CostCurrency},
	} {
		if err := validateOptUTF8(field.label, field.value); err != nil {
			return preparedResult{}, err
		}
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

	resID := ResultID(expID, item.SourceResultID, caseID, item.RepeatIndex)
	sourceResultID, err := r.SealOptString(item.SourceResultID)
	if err != nil {
		return preparedResult{}, err
	}
	status, err := r.SealOptString(item.Status)
	if err != nil {
		return preparedResult{}, err
	}
	errMsg, err := r.SealOptString(item.ErrorMessage)
	if err != nil {
		return preparedResult{}, err
	}
	costCurrency, err := r.SealOptString(item.CostCurrency)
	if err != nil {
		return preparedResult{}, err
	}
	outVal, err := item.Output.Redact(r)
	if err != nil {
		return preparedResult{}, err
	}
	outBytes, err := outVal.EncodeVariant()
	if err != nil {
		return preparedResult{}, fmt.Errorf("result output: %w", err)
	}
	extrasVal, err := item.Extras.Redact(r)
	if err != nil {
		return preparedResult{}, err
	}
	extrasBytes, err := extrasVal.EncodeVariant()
	if err != nil {
		return preparedResult{}, fmt.Errorf("result extras: %w", err)
	}

	rootKey := ingest.FormatUUID(expID)
	resKey := ingest.FormatUUID(resID)
	resRef := "experiment:result:" + resKey

	obs := defaultObserved
	explicitObserved := false
	if item.ObservedTimestamp != nil && *item.ObservedTimestamp != 0 {
		obs = *item.ObservedTimestamp
		explicitObserved = true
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
	grades := dedupByID(rawGrades, func(g preparedGrade) duckdb.UUID { return g.id })

	rawSteps := make([]preparedStep, 0, len(item.Steps))
	for i, s := range item.Steps {
		ps, sErr := prepareStep(r, rootKey, resRef, resID, uint64(i), s)
		if sErr != nil {
			return preparedResult{}, fmt.Errorf("steps[%d]: %w", i, sErr)
		}
		rawSteps = append(rawSteps, ps)
	}
	steps := dedupByID(rawSteps, func(s preparedStep) duckdb.UUID { return s.id })
	if err := resolveStepLinks(steps); err != nil {
		return preparedResult{}, err
	}

	pr := preparedResult{
		id:                resID,
		caseID:            caseID,
		sourceResultID:    sourceResultID,
		repeatIndex:       cloneOpt(item.RepeatIndex),
		ordinal:           cloneOpt(item.Ordinal),
		status:            status,
		errorMessage:      errMsg,
		outputBytes:       outBytes,
		observedTimestamp: &obs,
		explicitObserved:  explicitObserved,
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
	}
	obj, err := buildResultSearchObj(rootKey, caseRef, pr)
	if err != nil {
		return preparedResult{}, err
	}
	pr.searchObj = obj
	return pr, nil
}

func buildResultSearchObj(rootKey, caseRef string, r preparedResult) (searchindex.Object, error) {
	resKey := ingest.FormatUUID(r.id)
	obj := searchindex.Object{
		Ref:       "experiment:result:" + resKey,
		Signal:    "experiment",
		Owner:     "result",
		RootKey:   rootKey,
		RecordKey: resKey,
		ParentRef: caseRef,
	}
	addUUIDEntry(&obj, "case_id", r.caseID)
	if err := addOptStrEntry(&obj, "source_result_id", r.sourceResultID); err != nil {
		return searchindex.Object{}, err
	}
	addOptU64Entry(&obj, "repeat_index", r.repeatIndex)
	addOptU64Entry(&obj, "ordinal", r.ordinal)
	if err := addOptStrEntry(&obj, "status", r.status); err != nil {
		return searchindex.Object{}, err
	}
	if err := addOptStrEntry(&obj, "error_message", r.errorMessage); err != nil {
		return searchindex.Object{}, err
	}
	addOptU64Entry(&obj, "observed_timestamp", r.observedTimestamp)
	addOptU64Entry(&obj, "start_time", r.startTime)
	addOptU64Entry(&obj, "end_time", r.endTime)
	addOptU64Entry(&obj, "duration", r.duration)
	addOptU64Entry(&obj, "input_tokens", r.inputTokens)
	addOptU64Entry(&obj, "output_tokens", r.outputTokens)
	addOptU64Entry(&obj, "total_tokens", r.totalTokens)
	addOptF64Entry(&obj, "cost", r.cost)
	if err := addOptStrEntry(&obj, "cost_currency", r.costCurrency); err != nil {
		return searchindex.Object{}, err
	}
	addOptUUIDEntry(&obj, "trace_id", r.traceID)
	addOptU64Entry(&obj, "span_id", r.spanID)
	if r.outputBytes != nil {
		if err := obj.AddNativeDocument("output", r.outputBytes); err != nil {
			return searchindex.Object{}, err
		}
	}
	if r.extrasBytes != nil {
		if err := obj.AddNativeDocument("extras", r.extrasBytes); err != nil {
			return searchindex.Object{}, err
		}
	}
	return obj, nil
}

func hasUpdatedCatalogueObject(objs []searchindex.Object) bool {
	for _, o := range objs {
		if !o.NewOwner {
			return true
		}
	}
	return false
}

func nonEmptyVariantPartsExpr(col string) string {
	emptyCheck := col + " is null or (variant_type(" + col + ") = 'OBJECT' and len(variant_keys(" + col + ")) = 0)"
	parts := "variant_to_parquet_variant(variant_normalize(" + col + "))::struct(metadata blob, value blob)"
	return "case when " + emptyCheck + " then null::blob else (" + parts + ").metadata end, " +
		"case when " + emptyCheck + " then null::blob else (" + parts + ").value end"
}

func rebuildExperimentRootTokens(ctx context.Context, conn driver.Conn, expID duckdb.UUID) error {
	dconn, ok := conn.(*duckdb.Conn)
	if !ok {
		return fmt.Errorf("connection is not a *duckdb.Conn")
	}
	expUUID := ingest.FormatUUID(expID)
	w := searchindex.NewRootTokenWriter()
	addStrVal := func(v driver.Value) {
		if s, ok := v.(string); ok && s != "" {
			w.AddText(searchindex.SignalCodeExperiment, expUUID, s)
		}
	}
	addFloatVal := func(v driver.Value) {
		if f, ok := v.(float64); ok {
			w.AddText(searchindex.SignalCodeExperiment, expUUID, strconv.FormatFloat(f, 'g', -1, 64))
		}
	}
	addDocVal := func(metaV, valV driver.Value) error {
		meta := scanOptBytes(metaV)
		val := scanOptBytes(valV)
		if len(meta) == 0 && len(val) == 0 {
			return nil
		}
		return w.AddVariant(searchindex.SignalCodeExperiment, expUUID, meta, val, true)
	}
	runQuery := func(q string, ncols int, fn func([]driver.Value) error) error {
		rows, err := dconn.QueryContext(ctx, q, []driver.NamedValue{{Ordinal: 1, Value: expUUID}})
		if err != nil {
			return err
		}
		dest := make([]driver.Value, ncols)
		for {
			if err := rows.Next(dest); err != nil {
				if errors.Is(err, io.EOF) {
					break
				}
				_ = rows.Close()
				return err
			}
			if err := fn(dest); err != nil {
				_ = rows.Close()
				return err
			}
		}
		return rows.Close()
	}

	if err := runQuery(`select
		evaluation, name, source, source_eval_id, source_path, model, agent, prompt_variant,
		observed_timestamp::varchar, start_time::varchar, end_time::varchar, duration::varchar,
		input_tokens::varchar, output_tokens::varchar, total_tokens::varchar, cost, cost_currency,
		trace_id::varchar, span_id::varchar,
		`+nonEmptyVariantPartsExpr("config")+`,
		`+nonEmptyVariantPartsExpr("metadata")+`
		from eval_experiments where id = ?::uuid`, 23, func(d []driver.Value) error {
		for _, idx := range []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 16, 17, 18} {
			addStrVal(d[idx])
		}
		addFloatVal(d[15])
		if err := addDocVal(d[19], d[20]); err != nil {
			return err
		}
		return addDocVal(d[21], d[22])
	}); err != nil {
		return err
	}

	if err := runQuery(`select
		source_case_id, ordinal::varchar, name,
		`+nonEmptyVariantPartsExpr("input")+`,
		`+nonEmptyVariantPartsExpr("target")+`,
		`+nonEmptyVariantPartsExpr("metadata")+`
		from eval_cases where experiment_id = ?::uuid`, 9, func(d []driver.Value) error {
		for _, idx := range []int{0, 1, 2} {
			addStrVal(d[idx])
		}
		if err := addDocVal(d[3], d[4]); err != nil {
			return err
		}
		if err := addDocVal(d[5], d[6]); err != nil {
			return err
		}
		return addDocVal(d[7], d[8])
	}); err != nil {
		return err
	}

	if err := runQuery(`select
		case_id::varchar, source_result_id, repeat_index::varchar, ordinal::varchar, status, error_message,
		observed_timestamp::varchar, start_time::varchar, end_time::varchar, duration::varchar,
		input_tokens::varchar, output_tokens::varchar, total_tokens::varchar, cost, cost_currency,
		trace_id::varchar, span_id::varchar,
		`+nonEmptyVariantPartsExpr("output")+`,
		`+nonEmptyVariantPartsExpr("extras")+`
		from eval_results where experiment_id = ?::uuid`, 21, func(d []driver.Value) error {
		for _, idx := range []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 14, 15, 16} {
			addStrVal(d[idx])
		}
		addFloatVal(d[13])
		if err := addDocVal(d[17], d[18]); err != nil {
			return err
		}
		return addDocVal(d[19], d[20])
	}); err != nil {
		return err
	}

	if err := runQuery(`select
		source_grade_id, name, grader, passed::varchar, score, explanation,
		trace_id::varchar, span_id::varchar, observed_timestamp::varchar,
		`+nonEmptyVariantPartsExpr("extras")+`
		from eval_grades where experiment_id = ?::uuid`, 11, func(d []driver.Value) error {
		for _, idx := range []int{0, 1, 2, 3, 5, 6, 7, 8} {
			addStrVal(d[idx])
		}
		addFloatVal(d[4])
		return addDocVal(d[9], d[10])
	}); err != nil {
		return err
	}

	if err := runQuery(`select
		s.source_step_id, s.ordinal::varchar, s.kind, s.name, s.status, s.error_message,
		s.observed_timestamp::varchar, s.start_time::varchar, s.end_time::varchar, s.duration::varchar,
		s.input_tokens::varchar, s.output_tokens::varchar, s.total_tokens::varchar, s.cost, s.cost_currency,
		s.trace_id::varchar, s.span_id::varchar,
		`+nonEmptyVariantPartsExpr("p.input")+`,
		`+nonEmptyVariantPartsExpr("p.output")+`,
		`+nonEmptyVariantPartsExpr("p.extras")+`
		from eval_step_rows s
		left join eval_step_payloads p on p.experiment_id = s.experiment_id and p.step_id = s.id
		where s.experiment_id = ?::uuid`, 23, func(d []driver.Value) error {
		for _, idx := range []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 14, 15, 16} {
			addStrVal(d[idx])
		}
		addFloatVal(d[13])
		if err := addDocVal(d[17], d[18]); err != nil {
			return err
		}
		if err := addDocVal(d[19], d[20]); err != nil {
			return err
		}
		return addDocVal(d[21], d[22])
	}); err != nil {
		return err
	}

	return w.ReplaceRoots(ctx, searchindex.ConnExecutor(conn), searchindex.SignalCodeExperiment, []string{expUUID})
}

func dedupByID[T any](items []T, idOf func(T) duckdb.UUID) []T {
	if len(items) <= 1 {
		return items
	}
	last := make(map[duckdb.UUID]int, len(items))
	for i, item := range items {
		last[idOf(item)] = i
	}
	if len(last) == len(items) {
		return items
	}
	out := make([]T, 0, len(last))
	for i, item := range items {
		if last[idOf(item)] == i {
			out = append(out, item)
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
	if r == nil {
		return preparedGrade{}, redaction.ErrNilRedactor
	}
	for _, field := range []struct {
		label string
		value *string
	}{
		{"source_grade_id", g.SourceGradeID},
		{"grade name", g.Name},
		{"grader", g.Grader},
		{"explanation", g.Explanation},
	} {
		if err := validateOptUTF8(field.label, field.value); err != nil {
			return preparedGrade{}, err
		}
	}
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
	id := idFn(g.SourceGradeID, g.Name, g.Grader)
	src, err := r.SealOptString(g.SourceGradeID)
	if err != nil {
		return preparedGrade{}, err
	}
	name, err := r.SealOptString(g.Name)
	if err != nil {
		return preparedGrade{}, err
	}
	grader, err := r.SealOptString(g.Grader)
	if err != nil {
		return preparedGrade{}, err
	}
	explanation, err := r.SealOptString(g.Explanation)
	if err != nil {
		return preparedGrade{}, err
	}
	extrasVal, err := g.Extras.Redact(r)
	if err != nil {
		return preparedGrade{}, err
	}
	extrasBytes, err := extrasVal.EncodeVariant()
	if err != nil {
		return preparedGrade{}, fmt.Errorf("grade extras: %w", err)
	}

	pg := preparedGrade{
		id:                id,
		sourceGradeID:     storedFromRedacted(src),
		name:              storedFromRedacted(name),
		grader:            storedFromRedacted(grader),
		passed:            cloneOpt(g.Passed),
		score:             cloneOpt(g.Score),
		explanation:       storedFromRedacted(explanation),
		traceID:           traceID,
		spanID:            spanID,
		observedTimestamp: cloneOpt(g.ObservedTimestamp),
		extrasBytes:       extrasBytes,
	}
	obj, err := buildGradeSearchObj(rootKey, parentRef, pg)
	if err != nil {
		return preparedGrade{}, err
	}
	pg.searchObj = obj
	return pg, nil
}

func buildGradeSearchObj(rootKey, parentRef string, g preparedGrade) (searchindex.Object, error) {
	recKey := ingest.FormatUUID(g.id)
	obj := searchindex.Object{
		Ref:       "experiment:grade:" + recKey,
		Signal:    "experiment",
		Owner:     "grade",
		RootKey:   rootKey,
		RecordKey: recKey,
		ParentRef: parentRef,
	}
	if err := addOptStoredStrEntry(&obj, "source_grade_id", g.sourceGradeID); err != nil {
		return searchindex.Object{}, err
	}
	if err := addOptStoredStrEntry(&obj, "name", g.name); err != nil {
		return searchindex.Object{}, err
	}
	if err := addOptStoredStrEntry(&obj, "grader", g.grader); err != nil {
		return searchindex.Object{}, err
	}
	addOptBoolEntry(&obj, "passed", g.passed)
	addOptF64Entry(&obj, "score", g.score)
	if err := addOptStoredStrEntry(&obj, "explanation", g.explanation); err != nil {
		return searchindex.Object{}, err
	}
	addOptUUIDEntry(&obj, "trace_id", g.traceID)
	addOptU64Entry(&obj, "span_id", g.spanID)
	addOptU64Entry(&obj, "observed_timestamp", g.observedTimestamp)
	if g.extrasBytes != nil {
		if err := obj.AddNativeDocument("extras", g.extrasBytes); err != nil {
			return searchindex.Object{}, err
		}
	}
	return obj, nil
}

func extractOptU64FromMap(entries map[string]Value, keys ...string) *uint64 {
	for _, key := range keys {
		val, ok := entries[key]
		if !ok {
			continue
		}
		switch val.kind {
		case KindInt64:
			if val.i64 >= 0 {
				u := uint64(val.i64)
				return &u
			}
		case KindUint64:
			u := val.u64
			return &u
		}
	}
	return nil
}

func extractStepLinkFromExtras(extras RedactedValue, keys ...string) (*stepLink, error) {
	if !extras.sealed {
		return nil, redaction.ErrUnsealedPayload
	}
	if extras.val.kind != KindMap || len(extras.val.obj) == 0 {
		return nil, nil
	}
	for _, key := range keys {
		if v, ok := extras.val.obj[key]; ok && v.kind == KindString {
			if cleaned := CleanOptionalID(&v.str); cleaned != nil {
				return &stepLink{fromSealedVal: *cleaned, isFromVal: true}, nil
			}
		}
	}
	return nil, nil
}

func extractStepScalarExtras(extras RedactedValue) (*stepLink, *stepLink, *uint64, *uint64, error) {
	if !extras.sealed {
		return nil, nil, nil, nil, redaction.ErrUnsealedPayload
	}
	if extras.val.kind != KindMap || len(extras.val.obj) == 0 {
		return nil, nil, nil, nil, nil
	}
	parentStepID, err := extractStepLinkFromExtras(extras, "parent_step_id", "parentStepID", "parent_id", "parentId")
	if err != nil {
		return nil, nil, nil, nil, err
	}
	turnStepID, err := extractStepLinkFromExtras(extras, "turn_step_id", "turnStepID", "model_step_id", "modelStepID")
	if err != nil {
		return nil, nil, nil, nil, err
	}
	cacheTokens := extractOptU64FromMap(extras.val.obj, "cached_tokens", "cache_tokens", "cache_read_tokens")
	reasoningTokens := extractOptU64FromMap(extras.val.obj, "reasoning_tokens")
	return parentStepID, turnStepID, cacheTokens, reasoningTokens, nil
}

func resolveStepLinks(steps []preparedStep) error {
	if len(steps) == 0 {
		return nil
	}
	byUUID := make(map[string]duckdb.UUID, len(steps))
	idxByUUID := make(map[string]int, len(steps))
	bySource := make(map[string]duckdb.UUID, len(steps))
	byLocal := make(map[string]duckdb.UUID, len(steps))
	for i, st := range steps {
		canon := ingest.FormatUUID(st.id)
		byUUID[canon] = st.id
		idxByUUID[canon] = i
		if st.sourceKey != "" {
			if _, exists := bySource[st.sourceKey]; !exists {
				bySource[st.sourceKey] = st.id
			}
		}
		if st.localKey != "" {
			if _, exists := byLocal[st.localKey]; !exists {
				byLocal[st.localKey] = st.id
			}
		}
	}
	resolveRef := func(explicit *stepLink, localKey, selfID, sourceKey string) (*stepLink, error) {
		var resolved *stepLink
		if explicit != nil {
			if explicit.isUUID {
				cand := ingest.FormatUUID(explicit.uuidVal)
				if target, ok := byUUID[cand]; ok {
					resolved = stepLinkFromUUID(target)
				} else {
					resolved = stepLinkFromUUID(explicit.uuidVal)
				}
			} else {
				var raw string
				var keptFallback *stepLink
				if explicit.isFromVal {
					raw = strings.TrimSpace(explicit.fromSealedVal)
					keptFallback = &stepLink{fromSealedVal: raw, isFromVal: true}
				} else {
					trimmed, err := explicit.redacted.TrimSpace()
					if err != nil {
						return nil, err
					}
					var errVal error
					raw, errVal = trimmed.Value()
					if errVal != nil {
						return nil, errVal
					}
					keptFallback = stepLinkFromRedacted(&trimmed)
				}
				if raw != "" {
					if parsed, err := uuid.Parse(raw); err == nil {
						candID := duckdb.UUID(parsed)
						cand := ingest.FormatUUID(candID)
						if target, ok := byUUID[cand]; ok {
							resolved = stepLinkFromUUID(target)
						} else {
							resolved = stepLinkFromUUID(candID)
						}
					} else if target, ok := bySource[raw]; ok {
						resolved = stepLinkFromUUID(target)
					} else if target, ok := byLocal[raw]; ok {
						resolved = stepLinkFromUUID(target)
					} else {
						resolved = keptFallback
					}
				}
			}
		} else if localKey != "" {
			if target, ok := byLocal[localKey]; ok {
				resolved = stepLinkFromUUID(target)
			}
		}
		if resolved != nil {
			val, err := resolved.value()
			if err != nil {
				return nil, err
			}
			if val == selfID || (sourceKey != "" && val == sourceKey) {
				resolved = nil
			}
		}
		return resolved, nil
	}

	// Pass 1: resolve explicit or mapper-local parent and turn references to canonical UUIDs.
	for i := range steps {
		selfID := ingest.FormatUUID(steps[i].id)
		parent, err := resolveRef(steps[i].parentStepID, steps[i].parentLocalKey, selfID, steps[i].sourceKey)
		if err != nil {
			return err
		}
		turn, err := resolveRef(steps[i].turnStepID, steps[i].turnLocalKey, selfID, steps[i].sourceKey)
		if err != nil {
			return err
		}
		steps[i].parentStepID = parent
		steps[i].turnStepID = turn
	}

	// Pass 2: normalize external or legacy tool/observation steps whose parent_step_id points to a model step.
	for i := range steps {
		if steps[i].turnStepID != nil || steps[i].parentStepID == nil {
			continue
		}
		stepKind, err := derefTrimRedacted(steps[i].kind)
		if err != nil {
			return err
		}
		stepKind = strings.ToLower(stepKind)
		if stepKind != "tool" && stepKind != "observation" {
			continue
		}
		parentVal, err := steps[i].parentStepID.value()
		if err != nil {
			return err
		}
		targetIdx, ok := idxByUUID[parentVal]
		if !ok || targetIdx == i {
			continue
		}
		targetKind, err := derefTrimRedacted(steps[targetIdx].kind)
		if err != nil {
			return err
		}
		if strings.ToLower(targetKind) != "model" {
			continue
		}
		steps[i].turnStepID = stepLinkFromUUID(steps[targetIdx].id)
		lifted := cloneOpt(steps[targetIdx].parentStepID)
		if lifted != nil {
			liftedVal, err := lifted.value()
			if err != nil {
				return err
			}
			if liftedVal == ingest.FormatUUID(steps[i].id) {
				lifted = nil
			}
		}
		steps[i].parentStepID = lifted
	}

	// Pass 3: break any 2+ node turnStepID cycles by promoting the earliest-index cycle member to a root.
	visitState := make([]uint8, len(steps))
	posInPath := make([]int, len(steps))
	for i := range steps {
		if visitState[i] != 0 {
			continue
		}
		var path []int
		cursor := i
		for {
			if visitState[cursor] == 2 {
				break
			}
			if visitState[cursor] == 1 {
				cycleStart := posInPath[cursor]
				minIdx := path[cycleStart]
				for _, idx := range path[cycleStart+1:] {
					if idx < minIdx {
						minIdx = idx
					}
				}
				steps[minIdx].turnStepID = nil
				break
			}
			visitState[cursor] = 1
			posInPath[cursor] = len(path)
			path = append(path, cursor)
			if steps[cursor].turnStepID == nil {
				break
			}
			turnVal, err := steps[cursor].turnStepID.value()
			if err != nil {
				return err
			}
			nextIdx, ok := idxByUUID[turnVal]
			if !ok || nextIdx == cursor {
				break
			}
			cursor = nextIdx
		}
		for _, idx := range path {
			visitState[idx] = 2
		}
	}
	return nil
}

func prepareStep(
	r *redaction.Redactor,
	rootKey, parentRef string,
	resID duckdb.UUID,
	sliceIndex uint64,
	s StepInput,
) (preparedStep, error) {
	if r == nil {
		return preparedStep{}, redaction.ErrNilRedactor
	}
	for _, field := range []struct {
		label string
		value *string
	}{
		{"source_step_id", s.SourceStepID},
		{"parent_step_id", s.ParentStepID},
		{"turn_step_id", s.TurnStepID},
		{"step kind", s.Kind},
		{"step name", s.Name},
		{"step status", s.Status},
		{"step error_message", s.ErrorMessage},
		{"step cost_currency", s.CostCurrency},
	} {
		if err := validateOptUTF8(field.label, field.value); err != nil {
			return preparedStep{}, err
		}
	}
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

	id := StepID(resID, s.SourceStepID, s.Ordinal, sliceIndex, s.Kind, s.Name)
	src, err := r.SealOptString(s.SourceStepID)
	if err != nil {
		return preparedStep{}, err
	}
	kind, err := r.SealOptString(s.Kind)
	if err != nil {
		return preparedStep{}, err
	}
	name, err := r.SealOptString(s.Name)
	if err != nil {
		return preparedStep{}, err
	}
	status, err := r.SealOptString(s.Status)
	if err != nil {
		return preparedStep{}, err
	}
	errMsg, err := r.SealOptString(s.ErrorMessage)
	if err != nil {
		return preparedStep{}, err
	}
	costCurrency, err := r.SealOptString(s.CostCurrency)
	if err != nil {
		return preparedStep{}, err
	}
	inVal, err := s.Input.Redact(r)
	if err != nil {
		return preparedStep{}, err
	}
	inBytes, err := inVal.EncodeVariant()
	if err != nil {
		return preparedStep{}, fmt.Errorf("step input: %w", err)
	}
	outVal, err := s.Output.Redact(r)
	if err != nil {
		return preparedStep{}, err
	}
	outBytes, err := outVal.EncodeVariant()
	if err != nil {
		return preparedStep{}, fmt.Errorf("step output: %w", err)
	}
	extrasVal, err := s.Extras.Redact(r)
	if err != nil {
		return preparedStep{}, err
	}
	extrasBytes, err := extrasVal.EncodeVariant()
	if err != nil {
		return preparedStep{}, fmt.Errorf("step extras: %w", err)
	}
	extraParentStepID, extraTurnStepID, cacheTokens, reasoningTokens, err := extractStepScalarExtras(extrasVal)
	if err != nil {
		return preparedStep{}, err
	}
	parentStepID, err := sealCleanOptionalID(r, s.ParentStepID)
	if err != nil {
		return preparedStep{}, err
	}
	parentLink := stepLinkFromRedacted(parentStepID)
	if parentLink == nil {
		parentLink = extraParentStepID
	}
	turnStepID, err := sealCleanOptionalID(r, s.TurnStepID)
	if err != nil {
		return preparedStep{}, err
	}
	turnLink := stepLinkFromRedacted(turnStepID)
	if turnLink == nil {
		turnLink = extraTurnStepID
	}
	sourceKey, err := derefTrimRedacted(src)
	if err != nil {
		return preparedStep{}, err
	}

	recKey := ingest.FormatUUID(id)
	obj := searchindex.Object{
		Ref:       "experiment:step:" + recKey,
		Signal:    "experiment",
		Owner:     "step",
		RootKey:   rootKey,
		RecordKey: recKey,
		ParentRef: parentRef,
	}
	if err := addOptStrEntry(&obj, "source_step_id", src); err != nil {
		return preparedStep{}, err
	}
	addOptU64Entry(&obj, "ordinal", s.Ordinal)
	if err := addOptStrEntry(&obj, "kind", kind); err != nil {
		return preparedStep{}, err
	}
	if err := addOptStrEntry(&obj, "name", name); err != nil {
		return preparedStep{}, err
	}
	if err := addOptStrEntry(&obj, "status", status); err != nil {
		return preparedStep{}, err
	}
	if err := addOptStrEntry(&obj, "error_message", errMsg); err != nil {
		return preparedStep{}, err
	}
	addOptU64Entry(&obj, "observed_timestamp", s.ObservedTimestamp)
	addOptU64Entry(&obj, "start_time", s.StartTime)
	addOptU64Entry(&obj, "end_time", s.EndTime)
	addOptU64Entry(&obj, "duration", s.Duration)
	addOptU64Entry(&obj, "input_tokens", s.InputTokens)
	addOptU64Entry(&obj, "output_tokens", s.OutputTokens)
	addOptU64Entry(&obj, "total_tokens", s.TotalTokens)
	addOptF64Entry(&obj, "cost", s.Cost)
	if err := addOptStrEntry(&obj, "cost_currency", costCurrency); err != nil {
		return preparedStep{}, err
	}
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
		parentStepID:      parentLink,
		turnStepID:        turnLink,
		sourceKey:         sourceKey,
		localKey:          s.localKey,
		parentLocalKey:    s.parentLocalKey,
		turnLocalKey:      s.turnLocalKey,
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
		cacheTokens:       cacheTokens,
		reasoningTokens:   reasoningTokens,
		totalTokens:       cloneOpt(s.TotalTokens),
		cost:              cloneOpt(s.Cost),
		costCurrency:      costCurrency,
		traceID:           traceID,
		spanID:            spanID,
		extrasBytes:       extrasBytes,
		searchObj:         obj,
	}, nil
}

type storedCaseState struct {
	sourceCaseID  *storedString
	ordinal       *uint64
	name          *storedString
	metadataBytes []byte
}

type storedExperimentState struct {
	sourcePath        *storedString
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
	costCurrency      *storedString
	traceID           *duckdb.UUID
	spanID            *uint64
	summaryGrades     []preparedGrade
	cases             map[duckdb.UUID]storedCaseState
}

func variantBytesExpr(col string) string {
	parts := "variant_to_parquet_variant(variant_normalize(" + col + "))::struct(metadata blob, value blob)"
	return "case when " + col + " is null then null else (" + parts + ").metadata || (" + parts + ").value end"
}

func loadStoredExperimentState(ctx context.Context, conn driver.Conn, expID duckdb.UUID) (*storedExperimentState, error) {
	dconn, ok := conn.(*duckdb.Conn)
	if !ok {
		return nil, fmt.Errorf("connection is not a *duckdb.Conn")
	}
	expUUID := ingest.FormatUUID(expID)
	rootKey := expUUID
	expRef := "experiment:experiment:" + rootKey

	rows, err := dconn.QueryContext(ctx, `select
		source_path,
		`+variantBytesExpr("config")+`,
		`+variantBytesExpr("metadata")+`,
		observed_timestamp,
		start_time,
		end_time,
		duration,
		input_tokens,
		output_tokens,
		total_tokens,
		cost,
		cost_currency,
		trace_id::varchar,
		span_id
		from eval_experiments where id = ?::uuid`,
		[]driver.NamedValue{{Ordinal: 1, Value: expUUID}})
	if err != nil {
		return nil, err
	}
	dest := make([]driver.Value, 14)
	err = rows.Next(dest)
	if errors.Is(err, io.EOF) {
		_ = rows.Close()
		return nil, nil
	}
	if err != nil {
		_ = rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	obs, ok := dest[3].(uint64)
	if !ok {
		return nil, fmt.Errorf("unexpected stored observed_timestamp type %T", dest[3])
	}
	traceID, err := scanOptUUID(dest[12])
	if err != nil {
		return nil, err
	}

	state := &storedExperimentState{
		sourcePath:        scanStoredOptStr(dest[0]),
		configBytes:       scanOptBytes(dest[1]),
		metadataBytes:     scanOptBytes(dest[2]),
		observedTimestamp: obs,
		startTime:         scanOptU64(dest[4]),
		endTime:           scanOptU64(dest[5]),
		duration:          scanOptU64(dest[6]),
		inputTokens:       scanOptU64(dest[7]),
		outputTokens:      scanOptU64(dest[8]),
		totalTokens:       scanOptU64(dest[9]),
		cost:              scanOptF64(dest[10]),
		costCurrency:      scanStoredOptStr(dest[11]),
		traceID:           traceID,
		spanID:            scanOptU64(dest[13]),
		cases:             map[duckdb.UUID]storedCaseState{},
	}

	gRows, err := dconn.QueryContext(ctx, `select
		g.id::varchar,
		g.source_grade_id,
		g.name,
		g.grader,
		g.passed,
		g.score,
		g.explanation,
		g.trace_id::varchar,
		g.span_id,
		g.observed_timestamp,
		`+variantBytesExpr("g.extras")+`
		from (select unnest(summary_grades) as g from eval_experiments where id = ?::uuid) summary`,
		[]driver.NamedValue{{Ordinal: 1, Value: expUUID}})
	if err != nil {
		return nil, err
	}
	gDest := make([]driver.Value, 11)
	for {
		if err := gRows.Next(gDest); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			_ = gRows.Close()
			return nil, err
		}
		gid, err := parseRequiredUUID(gDest[0])
		if err != nil {
			_ = gRows.Close()
			return nil, err
		}
		gTrace, err := scanOptUUID(gDest[7])
		if err != nil {
			_ = gRows.Close()
			return nil, err
		}
		pg := preparedGrade{
			id:                gid,
			sourceGradeID:     scanStoredOptStr(gDest[1]),
			name:              scanStoredOptStr(gDest[2]),
			grader:            scanStoredOptStr(gDest[3]),
			passed:            scanOptBool(gDest[4]),
			score:             scanOptF64(gDest[5]),
			explanation:       scanStoredOptStr(gDest[6]),
			traceID:           gTrace,
			spanID:            scanOptU64(gDest[8]),
			observedTimestamp: scanOptU64(gDest[9]),
			extrasBytes:       scanOptBytes(gDest[10]),
		}
		obj, err := buildGradeSearchObj(rootKey, expRef, pg)
		if err != nil {
			_ = gRows.Close()
			return nil, err
		}
		pg.searchObj = obj
		state.summaryGrades = append(state.summaryGrades, pg)
	}
	if err := gRows.Close(); err != nil {
		return nil, err
	}

	cRows, err := dconn.QueryContext(ctx, `select
		id::varchar,
		source_case_id,
		ordinal,
		name,
		`+variantBytesExpr("metadata")+`
		from eval_cases where experiment_id = ?::uuid`,
		[]driver.NamedValue{{Ordinal: 1, Value: expUUID}})
	if err != nil {
		return nil, err
	}
	cDest := make([]driver.Value, 5)
	for {
		if err := cRows.Next(cDest); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			_ = cRows.Close()
			return nil, err
		}
		cid, err := parseRequiredUUID(cDest[0])
		if err != nil {
			_ = cRows.Close()
			return nil, err
		}
		state.cases[cid] = storedCaseState{
			sourceCaseID:  scanStoredOptStr(cDest[1]),
			ordinal:       scanOptU64(cDest[2]),
			name:          scanStoredOptStr(cDest[3]),
			metadataBytes: scanOptBytes(cDest[4]),
		}
	}
	if err := cRows.Close(); err != nil {
		return nil, err
	}
	return state, nil
}

func inheritStoredState(
	exp *preparedExperiment,
	results []preparedResult,
	skip map[int]error,
	batch ExperimentBatch,
	stored *storedExperimentState,
) error {
	if batch.ObservedTimestamp == 0 {
		exp.observedTimestamp = stored.observedTimestamp
	}
	if batch.SourcePath == nil {
		exp.sourcePath = stored.sourcePath
	}
	if !batch.Config.IsRecorded() {
		exp.configBytes = stored.configBytes
	}
	if !batch.Metadata.IsRecorded() {
		exp.metadataBytes = stored.metadataBytes
	}
	if batch.StartTime == nil {
		exp.startTime = stored.startTime
	}
	if batch.EndTime == nil {
		exp.endTime = stored.endTime
	}
	if batch.Duration == nil {
		exp.duration = stored.duration
	}
	if batch.InputTokens == nil {
		exp.inputTokens = stored.inputTokens
	}
	if batch.OutputTokens == nil {
		exp.outputTokens = stored.outputTokens
	}
	if batch.TotalTokens == nil {
		exp.totalTokens = stored.totalTokens
	}
	if batch.Cost == nil {
		exp.cost = stored.cost
	}
	if batch.CostCurrency == nil {
		exp.costCurrency = stored.costCurrency
	}
	if batch.TraceID == nil {
		exp.traceID = stored.traceID
	}
	if batch.SpanID == nil && batch.SpanIDHex == nil {
		exp.spanID = stored.spanID
	}
	if batch.SummaryGrades == nil {
		exp.summaryGrades = stored.summaryGrades
	}
	expObj, err := buildExperimentSearchObj(exp)
	if err != nil {
		return err
	}
	exp.searchObj = expObj

	rootKey := ingest.FormatUUID(exp.id)
	expRef := "experiment:experiment:" + rootKey
	inheritCase := func(c preparedCase) (preparedCase, error) {
		prev, ok := stored.cases[c.id]
		if !ok {
			return c, nil
		}
		changed := false
		if c.sourceCaseID == nil && prev.sourceCaseID != nil {
			c.sourceCaseID = prev.sourceCaseID
			changed = true
		}
		if c.ordinal == nil && prev.ordinal != nil {
			c.ordinal = prev.ordinal
			changed = true
		}
		if c.name == nil && prev.name != nil {
			c.name = prev.name
			changed = true
		}
		if c.metadataBytes == nil && prev.metadataBytes != nil {
			c.metadataBytes = prev.metadataBytes
			changed = true
		}
		if !changed {
			return c, nil
		}
		obj, err := buildCaseSearchObj(exp.id, expRef, c)
		if err != nil {
			return preparedCase{}, err
		}
		c.searchObj = obj
		return c, nil
	}

	for i, pc := range exp.plannedCases {
		updated, err := inheritCase(pc)
		if err != nil {
			return err
		}
		exp.plannedCases[i] = updated
	}

	for i := range results {
		if _, bad := skip[i]; bad {
			continue
		}
		updatedCase, err := inheritCase(results[i].caseItem)
		if err != nil {
			return err
		}
		results[i].caseItem = updatedCase
		if !results[i].explicitObserved && *results[i].observedTimestamp != exp.observedTimestamp {
			obs := exp.observedTimestamp
			results[i].observedTimestamp = &obs
			caseRef := "experiment:case:" + rootKey + ":" + ingest.FormatUUID(results[i].caseID)
			resObj, err := buildResultSearchObj(rootKey, caseRef, results[i])
			if err != nil {
				return err
			}
			results[i].searchObj = resObj
		}
	}
	return nil
}

func scanOptBytes(v driver.Value) []byte {
	if b, ok := v.([]byte); ok && len(b) > 0 {
		out := make([]byte, len(b))
		copy(out, b)
		return out
	}
	return nil
}

func scanOptU64(v driver.Value) *uint64 {
	if n, ok := v.(uint64); ok {
		return &n
	}
	return nil
}

func scanOptF64(v driver.Value) *float64 {
	if f, ok := v.(float64); ok {
		return &f
	}
	return nil
}

func scanOptBool(v driver.Value) *bool {
	if b, ok := v.(bool); ok {
		return &b
	}
	return nil
}

func scanOptUUID(v driver.Value) (*duckdb.UUID, error) {
	s, ok := v.(string)
	if !ok || s == "" {
		return nil, nil
	}
	parsed, err := uuid.Parse(s)
	if err != nil {
		return nil, err
	}
	out := duckdb.UUID(parsed)
	return &out, nil
}

func parseRequiredUUID(v driver.Value) (duckdb.UUID, error) {
	s, ok := v.(string)
	if !ok {
		return duckdb.UUID{}, fmt.Errorf("expected UUID string, got %T", v)
	}
	parsed, err := uuid.Parse(s)
	if err != nil {
		return duckdb.UUID{}, err
	}
	return duckdb.UUID(parsed), nil
}

type existingCatalogue struct {
	fingerprints map[string]string
	childCounts  map[string]int
	ownerIDs     map[string]int64
	hadPrior     bool
}

func connHasAnyRow(ctx context.Context, dconn *duckdb.Conn, query string, value any) (bool, error) {
	rows, err := dconn.QueryContext(ctx, query, []driver.NamedValue{{Ordinal: 1, Value: value}})
	if err != nil {
		return false, err
	}
	defer rows.Close()
	dest := make([]driver.Value, 1)
	if err := rows.Next(dest); err != nil {
		if errors.Is(err, io.EOF) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func loadExistingCatalogue(ctx context.Context, conn driver.Conn, expID duckdb.UUID) (existingCatalogue, error) {
	out := existingCatalogue{
		fingerprints: map[string]string{},
		childCounts:  map[string]int{},
		ownerIDs:     map[string]int64{},
	}
	dconn, ok := conn.(*duckdb.Conn)
	if !ok {
		return out, fmt.Errorf("connection is not a *duckdb.Conn")
	}
	expUUID := ingest.FormatUUID(expID)
	hasRecord, err := connHasAnyRow(ctx, dconn, `select 1 from eval_records where id = ?::uuid limit 1`, expUUID)
	if err != nil {
		return out, err
	}
	if !hasRecord {
		hasRootOwner, ownerErr := connHasAnyRow(ctx, dconn, `select 1 from search_owners where ref = ? limit 1`, "experiment:experiment:"+expUUID)
		if ownerErr != nil || !hasRootOwner {
			return out, ownerErr
		}
	}
	out.hadPrior = true

	q := `with ` + evalRefsFromRecordsSQL(
		`target_exp as materialized (select $1::uuid as id), refs as (`,
		` where id = (select id from target_exp)`,
	) + `) select o.id, o.ref, o.owner, coalesce(o.parent_ref, ''), o.fingerprint
		from refs r
		join search_owners o using(ref)`
	rows, err := dconn.QueryContext(ctx, q, []driver.NamedValue{{Ordinal: 1, Value: expUUID}})
	if err != nil {
		return out, err
	}
	defer rows.Close()
	dest := make([]driver.Value, 5)
	for {
		if err := rows.Next(dest); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return out, err
		}
		ownerID, ok := dest[0].(int64)
		if !ok {
			return out, fmt.Errorf("unexpected search_owners.id type %T", dest[0])
		}
		ref, ok := dest[1].(string)
		if !ok {
			return out, fmt.Errorf("unexpected search_owners.ref type %T", dest[1])
		}
		owner, ok := dest[2].(string)
		if !ok {
			return out, fmt.Errorf("unexpected search_owners.owner type %T", dest[2])
		}
		parent, ok := dest[3].(string)
		if !ok {
			return out, fmt.Errorf("unexpected search_owners.parent_ref type %T", dest[3])
		}
		fp, ok := dest[4].(string)
		if !ok {
			return out, fmt.Errorf("unexpected search_owners.fingerprint type %T", dest[4])
		}
		out.ownerIDs[ref] = ownerID
		out.fingerprints[ref] = fp
		if (owner == "grade" || owner == "step") && parent != "" {
			out.childCounts[parent]++
		}
	}
	return out, nil
}

func findStaleExperimentOwnerIDs(
	ctx context.Context,
	conn driver.Conn,
	expID duckdb.UUID,
	priorOwnerIDs map[string]int64,
) ([]int64, []string, error) {
	if len(priorOwnerIDs) == 0 {
		return nil, nil, nil
	}
	dconn, ok := conn.(*duckdb.Conn)
	if !ok {
		return nil, nil, fmt.Errorf("connection is not a *duckdb.Conn")
	}
	q := `with ` + evalRefsFromRecordsSQL(
		`target_exp as materialized (select $1::uuid as id), refs as (`,
		` where id = (select id from target_exp)`,
	) + `) select ref from refs`
	rows, err := dconn.QueryContext(ctx, q, []driver.NamedValue{{Ordinal: 1, Value: ingest.FormatUUID(expID)}})
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	surviving := make(map[string]bool, len(priorOwnerIDs))
	dest := make([]driver.Value, 1)
	for {
		if err := rows.Next(dest); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, nil, err
		}
		if ref, ok := dest[0].(string); ok {
			surviving[ref] = true
		}
	}
	var staleIDs []int64
	var staleRefs []string
	for ref, ownerID := range priorOwnerIDs {
		if !surviving[ref] {
			staleIDs = append(staleIDs, ownerID)
			staleRefs = append(staleRefs, ref)
		}
	}
	return staleIDs, staleRefs, nil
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

func collectCatalogueObjects(
	exp *preparedExperiment,
	cases []preparedCase,
	results []preparedResult,
	existing existingCatalogue,
) ([]searchindex.Object, map[string]string) {
	dedup := make(map[string]searchindex.Object, 1+len(exp.summaryGrades)+len(cases)+len(results)*3)
	order := make([]string, 0, 1+len(exp.summaryGrades)+len(cases)+len(results)*3)
	add := func(o searchindex.Object) {
		if _, exists := dedup[o.Ref]; !exists {
			order = append(order, o.Ref)
		}
		dedup[o.Ref] = o
	}
	add(exp.searchObj)
	for _, g := range exp.summaryGrades {
		add(g.searchObj)
	}
	for _, c := range cases {
		add(c.searchObj)
	}
	for _, r := range results {
		add(r.caseItem.searchObj)
		add(r.searchObj)
		for _, g := range r.grades {
			add(g.searchObj)
		}
		for _, s := range r.steps {
			add(s.searchObj)
		}
	}
	objs := make([]searchindex.Object, 0, len(order))
	written := make(map[string]string, len(order))
	for _, ref := range order {
		o := dedup[ref]
		fp := o.Fingerprint()
		prevFP, exists := existing.fingerprints[ref]
		if exists && prevFP == fp {
			continue
		}
		o.NewOwner = !exists
		objs = append(objs, o)
		written[ref] = fp
	}
	return objs, written
}

func sealTrimmedString(r *redaction.Redactor, raw string) (redaction.RedactedString, bool, error) {
	sealed, err := r.SealString(raw)
	if err != nil {
		return redaction.RedactedString{}, false, err
	}
	trimmed, err := sealed.TrimSpace()
	if err != nil {
		return redaction.RedactedString{}, false, err
	}
	val, err := trimmed.Value()
	if err != nil {
		return redaction.RedactedString{}, false, err
	}
	return trimmed, val == "", nil
}

func sealCleanOptionalID(r *redaction.Redactor, raw *string) (*redaction.RedactedString, error) {
	if r == nil {
		return nil, redaction.ErrNilRedactor
	}
	if raw == nil {
		return nil, nil
	}
	trimmed, empty, err := sealTrimmedString(r, *raw)
	if err != nil || empty {
		return nil, err
	}
	return &trimmed, nil
}

func derefTrimRedacted(rs *redaction.RedactedString) (string, error) {
	if rs == nil {
		return "", nil
	}
	trimmed, err := rs.TrimSpace()
	if err != nil {
		return "", err
	}
	return trimmed.Value()
}

func cloneOpt[T any](v *T) *T {
	if v == nil {
		return nil
	}
	cp := *v
	return &cp
}

func validateUTF8(label, v string) error {
	if utf8.ValidString(v) {
		return nil
	}
	return fmt.Errorf("%s: %w", label, ingest.ErrInvalidUTF8)
}

func validateOptUTF8(label string, v *string) error {
	if v == nil {
		return nil
	}
	return validateUTF8(label, *v)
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

func addStrEntry(o *searchindex.Object, key string, val redaction.RedactedString) error {
	v, err := val.Value()
	if err != nil {
		return err
	}
	o.Entries = append(o.Entries, searchindex.Entry{
		Path: []any{key},
		Kind: "string",
		Text: v,
	})
	return nil
}

func addOptStrEntry(o *searchindex.Object, key string, val *redaction.RedactedString) error {
	if val == nil {
		return nil
	}
	return addStrEntry(o, key, *val)
}

func addOptStoredStrEntry(o *searchindex.Object, key string, val *storedString) error {
	if val == nil {
		return nil
	}
	v, err := val.value()
	if err != nil {
		return err
	}
	o.Entries = append(o.Entries, searchindex.Entry{
		Path: []any{key},
		Kind: "string",
		Text: v,
	})
	return nil
}

func addUUIDEntry(o *searchindex.Object, key string, val duckdb.UUID) {
	v := ingest.FormatUUID(val)
	o.Entries = append(o.Entries, searchindex.Entry{
		Path: []any{key},
		Kind: "string",
		Text: v,
	})
}

func addOptUUIDEntry(o *searchindex.Object, key string, val *duckdb.UUID) {
	if val == nil {
		return
	}
	addUUIDEntry(o, key, *val)
}

func addOptU64Entry(o *searchindex.Object, key string, val *uint64) {
	if val == nil {
		return
	}
	text := strconv.FormatUint(*val, 10)
	o.Entries = append(o.Entries, searchindex.Entry{
		Path: []any{key},
		Kind: "int64",
		Text: text,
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
		Text:           text,
		NativeIdentity: sha256Hex("double", bits),
	})
}

func addOptBoolEntry(o *searchindex.Object, key string, val *bool) {
	if val == nil {
		return
	}
	text := strconv.FormatBool(*val)
	o.Entries = append(o.Entries, searchindex.Entry{
		Path: []any{key},
		Kind: "bool",
		Text: text,
	})
}
