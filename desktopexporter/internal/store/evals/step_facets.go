//go:build evals

package evals

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/arrowread"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/timerange"
)

const (
	defaultStepErrorFacetLimit = int64(25)
	maxStepErrorFacetLimit     = int64(100)
	maxStepErrorFacetRunIDs    = 64
)

// StepErrorFacetsOptions configures failing-tool and normalized error-pattern faceting over eval_step_rows.
type StepErrorFacetsOptions struct {
	RunIDs    []string
	Datasets  []string
	TimeRange timerange.TimeRange
	Criteria  any
	Limit     *int64
}

func evalStepErrorFirstLineSQL(msgExpr string) string {
	return `nullif(trim(regexp_replace(split_part(regexp_replace(regexp_replace(coalesce(` + msgExpr + `, ''), '^\s+|\s+$', '', 'g'), '[\r\n]+', chr(10), 'g'), chr(10), 1), '\s+', ' ', 'g')), '')`
}

func evalStepErrorNormalizedFromFirstLineSQL(firstLineExpr string) string {
	expr := firstLineExpr
	expr = `regexp_replace(` + expr + `, '\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:?\d{2})?', '<ts>', 'g')`
	expr = `regexp_replace(` + expr + `, '\b\d{2}:\d{2}:\d{2}(?:\.\d+)?\b', '<ts>', 'g')`
	expr = `regexp_replace(` + expr + `, '[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}', '<uuid>', 'g')`
	expr = `regexp_replace(` + expr + `, '\b\d{1,3}(?:\.\d{1,3}){3}(?::\d+)?\b', '<addr>', 'g')`
	expr = `regexp_replace(` + expr + `, '([a-zA-Z0-9-]+(?:\.[a-zA-Z0-9-]+)+|localhost):[0-9]{2,5}\b', '\1:<port>', 'g')`
	expr = `regexp_replace(` + expr + `, '\b\d+(?:\.\d+)?(?:ns|us|µs|ms|s|m|h)\b', '<dur>', 'g')`
	expr = `regexp_replace(` + expr + `, '\b\d{4,}\b', '<n>', 'g')`
	expr = `regexp_replace(` + expr + `, '\b(?:0x)?[0-9a-fA-F]{12,}\b', '<hex>', 'g')`
	return `case
		when ` + firstLineExpr + ` is null then null::varchar
		else ` + expr + `
	end`
}

func evalStepErrorCanonicalPatternFromNormSQL(normExpr, statusExpr string) string {
	fallbackStatus := `lower(coalesce(nullif(trim(` + statusExpr + `), ''), 'error'))`
	return `case
		when ` + normExpr + ` is null then 'Status: ' || ` + fallbackStatus + `
		else left(` + normExpr + `, 160)
	end`
}

func evalStepErrorPatternKeyFromNormSQL(normExpr, statusExpr string) string {
	fallbackStatus := `lower(coalesce(nullif(trim(` + statusExpr + `), ''), 'error'))`
	return `case
		when ` + normExpr + ` is null then '__status:' || ` + fallbackStatus + `
		else substr(sha256(left(` + normExpr + `, 160)), 1, 16)
	end`
}

func evalStepErrorPatternDisplayFromNormSQL(normExpr, statusExpr string) string {
	fallbackStatus := `lower(coalesce(nullif(trim(` + statusExpr + `), ''), 'error'))`
	return `case
		when ` + normExpr + ` is null then 'Status: ' || ` + fallbackStatus + `
		when length(` + normExpr + `) > 88 then left(` + normExpr + `, 87) || '…'
		else ` + normExpr + `
	end`
}

func evalStepErrorPatternKeySQL(alias string) string {
	normExpr := `(` + evalStepErrorNormalizedFromFirstLineSQL(evalStepErrorFirstLineSQL(alias+".error_message")) + `)`
	return `case
		when ` + fmt.Sprintf(isStepErrorSQL, alias, alias, alias) + ` then ` + evalStepErrorPatternKeyFromNormSQL(normExpr, alias+".status") + `
		else null::varchar
	end`
}

func evalStepErrorCanonicalPatternSQL(alias string) string {
	normExpr := `(` + evalStepErrorNormalizedFromFirstLineSQL(evalStepErrorFirstLineSQL(alias+".error_message")) + `)`
	return `case
		when ` + fmt.Sprintf(isStepErrorSQL, alias, alias, alias) + ` then ` + evalStepErrorCanonicalPatternFromNormSQL(normExpr, alias+".status") + `
		else null::varchar
	end`
}

func buildStepErrorFacetsPlan(ctx context.Context, db *sql.DB, opts StepErrorFacetsOptions, arrow bool) (string, []any, error) {
	limit := defaultStepErrorFacetLimit
	if opts.Limit != nil {
		if *opts.Limit < 1 || *opts.Limit > maxStepErrorFacetLimit {
			return "", nil, ErrInvalidEvalLimit
		}
		limit = *opts.Limit
	}

	if len(opts.RunIDs) > maxStepErrorFacetRunIDs {
		return "", nil, fmt.Errorf("%w: too many run IDs (max %d)", ErrInvalidRunID, maxStepErrorFacetRunIDs)
	}
	canonicalRuns := make([]string, 0, len(opts.RunIDs))
	seenRuns := make(map[string]bool, len(opts.RunIDs))
	for _, raw := range opts.RunIDs {
		canon, err := normalizeCanonicalUUID(raw, ErrInvalidRunID)
		if err != nil {
			return "", nil, err
		}
		if !seenRuns[canon] {
			seenRuns[canon] = true
			canonicalRuns = append(canonicalRuns, canon)
		}
	}

	if len(canonicalRuns) > 0 {
		var existingCount int
		if err := db.QueryRowContext(ctx, `select count(*) from eval_experiments where id in (select id from uuid_list($1))`, canonicalRuns).Scan(&existingCount); err != nil {
			return "", nil, err
		}
		if existingCount != len(canonicalRuns) {
			return "", nil, ErrRunNotFound
		}
	}

	cleanedDatasets := cleanDatasetsList(opts.Datasets)
	hasScopeFilters := opts.Criteria != nil || len(cleanedDatasets) > 0 || opts.TimeRange.Start != nil || opts.TimeRange.End != nil
	hasTimeFilter := opts.TimeRange.Start != nil || opts.TimeRange.End != nil

	var plan *experimentFilterPlan
	if len(canonicalRuns) == 0 || hasScopeFilters {
		var err error
		plan, err = resolveExperimentFilterPlan(ctx, db, opts.TimeRange, opts.Criteria, cleanedDatasets)
		if err != nil {
			return "", nil, err
		}
	} else {
		plan = &experimentFilterPlan{targetWhere: "true", timeWhere: "true"}
	}

	var sqlBuf strings.Builder
	sqlBuf.WriteString("with ")

	switch {
	case len(canonicalRuns) == 1 && !hasScopeFilters:
		runParam := plan.bind(canonicalRuns[0])
		sqlBuf.WriteString(`target_experiments as materialized (
			select ` + runParam + `::uuid as id, 1::bigint as run_ord
		),`)
	case len(canonicalRuns) > 1 && !hasScopeFilters:
		runsParam := plan.bind(canonicalRuns)
		sqlBuf.WriteString(`target_experiments as materialized (
			select u.raw_id::uuid as id, u.ord::bigint as run_ord
			from unnest(` + runsParam + `::varchar[]) with ordinality as u(raw_id, ord)
		),`)
	case len(canonicalRuns) > 0 && hasScopeFilters:
		var requestedSQL string
		if len(canonicalRuns) == 1 {
			requestedSQL = `select ` + plan.bind(canonicalRuns[0]) + `::uuid as id, 1::bigint as run_ord`
		} else {
			requestedSQL = `select u.raw_id::uuid as id, u.ord::bigint as run_ord from unnest(` + plan.bind(canonicalRuns) + `::varchar[]) with ordinality as u(raw_id, ord)`
		}
		sqlBuf.WriteString(`requested_runs as materialized (
			` + requestedSQL + `
		),
		candidate_experiments as materialized (
			select e.id, rr.run_ord, e.observed_timestamp, e.start_time
			from requested_runs rr
			join eval_experiments e on e.id = rr.id
			where ` + plan.targetWhere + `
		),`)
		if hasTimeFilter {
			sqlBuf.WriteString(`
		dedup_result_starts as (
			select raw_r.experiment_id, raw_r.r.start_time as start_time
			from (
				select id as experiment_id, received_order, unnest(results) as r
				from eval_records
				where id in (select id from candidate_experiments)
			) raw_r
			qualify row_number() over(partition by raw_r.r.id order by raw_r.received_order desc) = 1
		),
		result_totals as (
			select experiment_id, min(start_time) as min_start_time
			from dedup_result_starts
			group by experiment_id
		),
		target_experiments as materialized (
			select te.id, te.run_ord
			from candidate_experiments te
			left join result_totals rt on rt.experiment_id = te.id
			where ` + plan.timeWhere + `
		),`)
		} else {
			sqlBuf.WriteString(`
		target_experiments as materialized (
			select te.id, te.run_ord
			from candidate_experiments te
			where ` + plan.timeWhere + `
		),`)
		}
	default:
		sqlBuf.WriteString(`candidate_experiments as materialized (
			select e.id, e.observed_timestamp, e.start_time
			from eval_experiments e
			where ` + plan.targetWhere + `
		),`)
		if hasTimeFilter {
			sqlBuf.WriteString(`
		dedup_result_starts as (
			select raw_r.experiment_id, raw_r.r.start_time as start_time
			from (
				select id as experiment_id, received_order, unnest(results) as r
				from eval_records
				where id in (select id from candidate_experiments)
			) raw_r
			qualify row_number() over(partition by raw_r.r.id order by raw_r.received_order desc) = 1
		),
		result_totals as (
			select experiment_id, min(start_time) as min_start_time
			from dedup_result_starts
			group by experiment_id
		),
		target_experiments as materialized (
			select te.id,
			       row_number() over(order by te.observed_timestamp desc, te.id asc)::bigint as run_ord
			from candidate_experiments te
			left join result_totals rt on rt.experiment_id = te.id
			where ` + plan.timeWhere + `
		),`)
		} else {
			sqlBuf.WriteString(`
		target_experiments as materialized (
			select te.id,
			       row_number() over(order by te.observed_timestamp desc, te.id asc)::bigint as run_ord
			from candidate_experiments te
			where ` + plan.timeWhere + `
		),`)
		}
	}

	caseScopeFilterSQL := ""
	caseScopeJoinSQL := ""
	if len(canonicalRuns) > 0 && plan.searchTree != nil {
		var matchedRunCasePairs []string
		for _, runID := range canonicalRuns {
			if !plan.matchedIDs[runID] {
				continue
			}
			matchedCases, err := findMatchingCaseIDsForRun(ctx, db, runID, plan.searchTree)
			if err != nil {
				return "", nil, err
			}
			for _, caseID := range matchedCases {
				matchedRunCasePairs = append(matchedRunCasePairs, runID+":"+caseID)
			}
		}
		if len(matchedRunCasePairs) == 0 {
			caseScopeFilterSQL = "\n\t\t  and false"
		} else {
			pairsParam := plan.bind(matchedRunCasePairs)
			sqlBuf.WriteString(`
	matched_run_cases as materialized (
		select split_part(u.pair, ':', 1)::uuid as experiment_id,
		       split_part(u.pair, ':', 2)::uuid as case_id
		from unnest(` + pairsParam + `::varchar[]) as u(pair)
	),`)
			caseScopeJoinSQL = `
		join matched_run_cases mrc
		  on mrc.experiment_id = s.experiment_id and mrc.case_id = s.case_id`
		}
	}

	toolLimitParam := plan.bind(limit)
	patternLimitParam := plan.bind(limit)
	matchesWhere := "where false"
	if len(canonicalRuns) > 0 {
		matchesWhere = ""
	}

	sqlBuf.WriteString(`
	failing_steps as materialized (
		select s.experiment_id,
		       te.run_ord,
		       s.result_id,
		       s.case_id,
		       s.id as step_id,
		       s.step_order,
		       coalesce(nullif(lower(trim(s.kind)), ''), 'unknown') as step_kind,
		       coalesce(nullif(trim(s.name), ''), nullif(lower(trim(s.kind)), ''), 'step') as step_name,
		       nullif(trim(s.name), '') as raw_name,
		       nullif(trim(s.status), '') as status,
		       nullif(regexp_replace(coalesce(s.error_message, ''), '^\s+|\s+$', '', 'g'), '') as raw_error_message,
		       (s.trace_id is not null) as has_trace,
		       trace_id_wire(s.trace_id) as trace_id,
		       case when s.span_id is null then null::varchar else span_id_wire(s.span_id) end as span_id
		from eval_step_rows s
		join target_experiments te on te.id = s.experiment_id` + caseScopeJoinSQL + `
		where ` + fmt.Sprintf(isStepErrorSQL, "s", "s", "s") + caseScopeFilterSQL + `
	),`)

	if len(canonicalRuns) != 1 {
		sqlBuf.WriteString(`
	case_keys as materialized (
		select raw_c.experiment_id,
		       raw_c.c.id as case_id,
		       coalesce(nullif(trim(raw_c.c.source_case_id), ''), raw_c.c.id::varchar) as compare_key
		from (
			select id as experiment_id, received_order, unnest(cases) as c
			from eval_records
			where id in (select id from target_experiments)
		) raw_c
		qualify row_number() over(partition by raw_c.experiment_id, raw_c.c.id order by raw_c.received_order desc) = 1
	),
	step_first_lines as (
		select fs.*,
		       coalesce(ck.compare_key, fs.case_id::varchar) as logical_case_key,
		       case
		           when fs.raw_error_message is null then null::varchar
		           else ` + evalStepErrorFirstLineSQL("fs.raw_error_message") + `
		       end as first_line
		from failing_steps fs
		left join case_keys ck
		  on ck.experiment_id = fs.experiment_id and ck.case_id = fs.case_id
	),`)
	} else {
		sqlBuf.WriteString(`
	step_first_lines as (
		select fs.*,
		       fs.case_id::varchar as logical_case_key,
		       case
		           when fs.raw_error_message is null then null::varchar
		           else ` + evalStepErrorFirstLineSQL("fs.raw_error_message") + `
		       end as first_line
		from failing_steps fs
	),`)
	}

	sqlBuf.WriteString(`
	normalized_steps as materialized (
		select *,
		       ` + evalStepErrorNormalizedFromFirstLineSQL("first_line") + ` as norm_text
		from step_first_lines
	),
	bucketed_steps as materialized (
		select *,
		       ` + evalStepErrorPatternKeyFromNormSQL("norm_text", "status") + ` as pattern_key,
		       ` + evalStepErrorPatternDisplayFromNormSQL("norm_text", "status") + ` as display_pattern,
		       ` + evalStepErrorCanonicalPatternFromNormSQL("norm_text", "status") + ` as normalized_pattern
		from normalized_steps
	),
	tool_facets as (
		select step_kind as kind,
		       step_name as name,
		       raw_name,
		       count(*)::bigint as step_count,
		       count(distinct result_id)::bigint as result_count,
		       count(distinct logical_case_key)::bigint as case_count,
		       count(distinct experiment_id)::bigint as run_count,
		       count(*) filter (where has_trace)::bigint as traced_step_count,
		       arg_min(trace_id, struct_pack(r := run_ord, o := step_order, s := step_id)) filter (where has_trace) as sample_trace_id,
		       arg_min(span_id, struct_pack(r := run_ord, o := step_order, s := step_id)) filter (where has_trace) as sample_span_id
		from bucketed_steps
		group by step_kind, step_name, raw_name
		order by case when step_kind = 'tool' then 0 else 1 end asc,
		         case_count desc,
		         step_count desc,
		         step_name asc,
		         raw_name asc nulls first
		limit ` + toolLimitParam + `
	),
	error_patterns as (
		select pattern_key,
		       min(display_pattern) as display_pattern,
		       min(normalized_pattern) as normalized_pattern,
		       arg_min(
		           case
		               when raw_error_message is null then null::varchar
		               else left(trim(regexp_replace(raw_error_message, '\s+', ' ', 'g')), 300)
		           end,
		           struct_pack(len := coalesce(length(raw_error_message), 0), r := run_ord, o := step_order, s := step_id)
		       ) as sample_message,
		       count(*)::bigint as step_count,
		       count(distinct result_id)::bigint as result_count,
		       count(distinct logical_case_key)::bigint as case_count,
		       count(distinct experiment_id)::bigint as run_count,
		       count(*) filter (where has_trace)::bigint as traced_step_count,
		       arg_min(trace_id, struct_pack(r := run_ord, o := step_order, s := step_id)) filter (where has_trace) as sample_trace_id,
		       arg_min(span_id, struct_pack(r := run_ord, o := step_order, s := step_id)) filter (where has_trace) as sample_span_id
		from bucketed_steps
		group by pattern_key
		order by case_count desc, step_count desc, display_pattern asc, pattern_key asc
		limit ` + patternLimitParam + `
	),
	step_matches as (
		select experiment_id::varchar as run_id,
		       run_ord,
		       case_id::varchar as case_id,
		       logical_case_key as compare_key,
		       result_id::varchar as result_id,
		       step_kind,
		       step_name,
		       pattern_key,
		       count(*)::bigint as hit_count,
		       arg_min(step_id::varchar, struct_pack(o := step_order, s := step_id)) as first_step_id,
		       min(step_order)::bigint as first_step_order,
		       arg_min(trace_id, struct_pack(o := step_order, s := step_id)) filter (where has_trace) as first_trace_id,
		       arg_min(span_id, struct_pack(o := step_order, s := step_id)) filter (where has_trace) as first_span_id
		from bucketed_steps
		` + matchesWhere + `
		group by experiment_id, run_ord, case_id, logical_case_key, result_id, step_kind, step_name, pattern_key
		order by run_ord asc, first_step_order asc, first_step_id asc
	)`)

	const toolOrderSQL = "case when tf.kind = 'tool' then 0 else 1 end asc, tf.case_count desc, tf.step_count desc, tf.name asc, tf.raw_name asc nulls first"
	const patternOrderSQL = "ep.case_count desc, ep.step_count desc, ep.display_pattern asc, ep.pattern_key asc"
	const matchOrderSQL = "sm.run_ord asc, sm.first_step_order asc, sm.first_step_id asc"

	if arrow {
		sqlBuf.WriteString(`
		select (select count(*)::bigint from bucketed_steps) as totalFailingSteps,
		       (select count(distinct logical_case_key)::bigint from bucketed_steps) as totalAffectedCases,
		       (select coalesce(list(struct_pack(
		           kind := tf.kind,
		           name := tf.name,
		           rawName := tf.raw_name,
		           stepCount := tf.step_count,
		           resultCount := tf.result_count,
		           caseCount := tf.case_count,
		           runCount := tf.run_count,
		           tracedStepCount := tf.traced_step_count,
		           sampleTraceID := tf.sample_trace_id,
		           sampleSpanID := tf.sample_span_id
		       ) order by ` + toolOrderSQL + `), []) from tool_facets tf) as toolFacets,
		       (select coalesce(list(struct_pack(
		           patternKey := ep.pattern_key,
		           displayPattern := ep.display_pattern,
		           normalizedPattern := ep.normalized_pattern,
		           sampleMessage := ep.sample_message,
		           stepCount := ep.step_count,
		           resultCount := ep.result_count,
		           caseCount := ep.case_count,
		           runCount := ep.run_count,
		           tracedStepCount := ep.traced_step_count,
		           sampleTraceID := ep.sample_trace_id,
		           sampleSpanID := ep.sample_span_id
		       ) order by ` + patternOrderSQL + `), []) from error_patterns ep) as errorPatterns,
		       (select coalesce(list(struct_pack(
		           runID := sm.run_id,
		           caseID := sm.case_id,
		           compareKey := sm.compare_key,
		           resultID := sm.result_id,
		           stepKind := sm.step_kind,
		           stepName := sm.step_name,
		           patternKey := sm.pattern_key,
		           hitCount := sm.hit_count,
		           firstStepID := sm.first_step_id,
		           firstStepOrder := sm.first_step_order,
		           firstTraceID := sm.first_trace_id,
		           firstSpanID := sm.first_span_id
		       ) order by ` + matchOrderSQL + `), []) from step_matches sm) as matches`)
		return sqlBuf.String(), plan.args, nil
	}

	sqlBuf.WriteString(`
	select json_object(
		'totalFailingSteps', (select count(*)::bigint from bucketed_steps),
		'totalAffectedCases', (select count(distinct logical_case_key)::bigint from bucketed_steps),
		'toolFacets', coalesce((select to_json(list(json_object(
			'kind', tf.kind,
			'name', tf.name,
			'rawName', tf.raw_name,
			'stepCount', tf.step_count,
			'resultCount', tf.result_count,
			'caseCount', tf.case_count,
			'runCount', tf.run_count,
			'tracedStepCount', tf.traced_step_count,
			'sampleTraceID', tf.sample_trace_id,
			'sampleSpanID', tf.sample_span_id
		) order by ` + toolOrderSQL + `)) from tool_facets tf), json('[]')),
		'errorPatterns', coalesce((select to_json(list(json_object(
			'patternKey', ep.pattern_key,
			'displayPattern', ep.display_pattern,
			'normalizedPattern', ep.normalized_pattern,
			'sampleMessage', ep.sample_message,
			'stepCount', ep.step_count,
			'resultCount', ep.result_count,
			'caseCount', ep.case_count,
			'runCount', ep.run_count,
			'tracedStepCount', ep.traced_step_count,
			'sampleTraceID', ep.sample_trace_id,
			'sampleSpanID', ep.sample_span_id
		) order by ` + patternOrderSQL + `)) from error_patterns ep), json('[]')),
		'matches', coalesce((select to_json(list(json_object(
			'runID', sm.run_id,
			'caseID', sm.case_id,
			'compareKey', sm.compare_key,
			'resultID', sm.result_id,
			'stepKind', sm.step_kind,
			'stepName', sm.step_name,
			'patternKey', sm.pattern_key,
			'hitCount', sm.hit_count,
			'firstStepID', sm.first_step_id,
			'firstStepOrder', sm.first_step_order,
			'firstTraceID', sm.first_trace_id,
			'firstSpanID', sm.first_span_id
		) order by ` + matchOrderSQL + `)) from step_matches sm), json('[]'))
	)::varchar`)
	return sqlBuf.String(), plan.args, nil
}

// GetStepErrorFacetsArrow streams failing-tool and normalized error-pattern facets from eval_step_rows as Arrow IPC.
func GetStepErrorFacetsArrow(ctx context.Context, db *sql.DB, opts StepErrorFacetsOptions) (*arrowread.Result, error) {
	query, args, err := buildStepErrorFacetsPlan(ctx, db, opts, true)
	if err != nil {
		return nil, err
	}
	return arrowread.Read(ctx, db, query, args...)
}

// GetStepErrorFacetsJSON returns failing-tool and normalized error-pattern facets from eval_step_rows as JSON bytes.
func GetStepErrorFacetsJSON(ctx context.Context, db *sql.DB, opts StepErrorFacetsOptions) (json.RawMessage, error) {
	query, args, err := buildStepErrorFacetsPlan(ctx, db, opts, false)
	if err != nil {
		return nil, err
	}
	var raw []byte
	if err := db.QueryRowContext(ctx, query, args...).Scan(&raw); err != nil {
		return nil, err
	}
	return json.RawMessage(raw), nil
}
