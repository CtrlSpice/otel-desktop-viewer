//go:build evals

package evals

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/arrowread"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/search"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/timerange"
)

// DatasetOverviewOptions configures dataset overview and hardest-case queries across Arrow and JSON-RPC.
type DatasetOverviewOptions struct {
	TimeRange timerange.TimeRange
	Criteria  any
	Datasets  []string
	MinRuns   *int64
	CaseLimit *int64
	CaseSort  *search.Sort
}

// DatasetCaseOutcomesOptions configures single-case cross-run outcome queries across Arrow and JSON-RPC.
type DatasetCaseOutcomesOptions struct {
	TimeRange        timerange.TimeRange
	Criteria         any
	Datasets         []string
	CanonicalCaseKey string
	Limit            *int64
}

type experimentFilterPlan struct {
	targetWhere string
	timeWhere   string
	args        []any
	empty       bool
	searchTree  *search.QueryNode
	matchedIDs  map[string]bool
}

func (p *experimentFilterPlan) bind(v any) string {
	p.args = append(p.args, v)
	return "$" + strconv.Itoa(len(p.args))
}

func resolveExperimentFilterPlan(
	ctx context.Context,
	db *sql.DB,
	timeRange timerange.TimeRange,
	criteria any,
	datasets []string,
) (*experimentFilterPlan, error) {
	var searchTree *search.QueryNode
	if criteria != nil {
		var err error
		searchTree, err = search.ParseQueryTree(criteria)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidEvalQuery, err)
		}
	}

	var matchedIDs []string
	var matchedIDSet map[string]bool
	empty := false
	if searchTree != nil {
		var findErr error
		matchedIDs, findErr = findMatchingExperimentIDs(ctx, db, searchTree)
		if findErr != nil {
			if errors.Is(findErr, errEvalQueryBuild) || errors.Is(findErr, search.ErrInvalidQuery) {
				return nil, fmt.Errorf("%w: %w", ErrInvalidEvalQuery, findErr)
			}
			return nil, findErr
		}
		if len(matchedIDs) == 0 {
			empty = true
		} else {
			matchedIDSet = make(map[string]bool, len(matchedIDs))
			for _, id := range matchedIDs {
				matchedIDSet[id] = true
			}
		}
	}

	plan := &experimentFilterPlan{
		empty:      empty,
		searchTree: searchTree,
		matchedIDs: matchedIDSet,
	}

	cleanedDatasets := cleanDatasetsList(datasets)
	if empty {
		plan.targetWhere = "false"
	} else {
		var targetFilters []string
		if len(matchedIDs) > 0 {
			targetFilters = append(targetFilters, "e.id in (select id from uuid_list("+plan.bind(matchedIDs)+"))")
		}
		if len(cleanedDatasets) > 0 {
			targetFilters = append(targetFilters, "e.evaluation = any("+plan.bind(cleanedDatasets)+"::varchar[])")
		}
		plan.targetWhere = "true"
		if len(targetFilters) > 0 {
			plan.targetWhere = strings.Join(targetFilters, " and ")
		}
	}

	var timeFilters []string
	if timeRange.Start != nil {
		timeFilters = append(timeFilters, "coalesce(te.start_time, rt.min_start_time, te.observed_timestamp) >= "+plan.bind(strconv.FormatUint(*timeRange.Start, 10))+"::ubigint")
	}
	if timeRange.End != nil {
		timeFilters = append(timeFilters, "coalesce(te.start_time, rt.min_start_time, te.observed_timestamp) <= "+plan.bind(strconv.FormatUint(*timeRange.End, 10))+"::ubigint")
	}
	plan.timeWhere = "true"
	if len(timeFilters) > 0 {
		plan.timeWhere = strings.Join(timeFilters, " and ")
	}

	return plan, nil
}

func resolveOverviewCaseSortSQL(sort *search.Sort) (string, error) {
	const tieBreaker = "canonical_case_key asc"
	if sort == nil {
		return "pass_pow_k asc nulls last, pass_at_1 asc nulls last, (failed_trials + error_trials) desc, run_count desc, " + tieBreaker, nil
	}
	dir, err := search.SortDirectionSQL(sort.Direction)
	if err != nil {
		return "", err
	}
	orderMap := map[string]string{
		"canonicalCaseKey":  "canonical_case_key " + dir,
		"caseName":          "lower(case_name) " + dir + " nulls last, " + tieBreaker,
		"name":              "lower(case_name) " + dir + " nulls last, " + tieBreaker,
		"minOrdinal":        "min_ordinal " + dir + " nulls last, " + tieBreaker,
		"ordinal":           "min_ordinal " + dir + " nulls last, " + tieBreaker,
		"runCount":          "run_count " + dir + ", pass_pow_k asc nulls last, " + tieBreaker,
		"evaluatedRunCount": "evaluated_run_count " + dir + ", pass_pow_k asc nulls last, " + tieBreaker,
		"passedAllRuns":     "passed_all_runs " + dir + ", " + tieBreaker,
		"passedAnyRuns":     "passed_any_runs " + dir + ", " + tieBreaker,
		"failedAllRuns":     "failed_all_runs " + dir + ", " + tieBreaker,
		"errorRuns":         "error_runs " + dir + ", pass_pow_k asc nulls last, " + tieBreaker,
		"errors":            "error_runs " + dir + ", pass_pow_k asc nulls last, " + tieBreaker,
		"failedTrials":      "(failed_trials + error_trials) " + dir + ", pass_pow_k asc nulls last, " + tieBreaker,
		"failures":          "(failed_trials + error_trials) " + dir + ", pass_pow_k asc nulls last, " + tieBreaker,
		"passAt1":           "pass_at_1 " + dir + " nulls last, pass_pow_k asc nulls last, " + tieBreaker,
		"passPowK":          "pass_pow_k " + dir + " nulls last, pass_at_1 asc nulls last, " + tieBreaker,
		"passAtK":           "pass_at_k " + dir + " nulls last, pass_pow_k asc nulls last, " + tieBreaker,
		"meanScore":         "mean_score " + dir + " nulls last, " + tieBreaker,
		"meanCost":          "mean_cost " + dir + " nulls last, " + tieBreaker,
		"cost":              "mean_cost " + dir + " nulls last, " + tieBreaker,
		"meanDuration":      "mean_duration " + dir + " nulls last, " + tieBreaker,
		"duration":          "mean_duration " + dir + " nulls last, " + tieBreaker,
		"meanToolCalls":     "mean_tool_calls " + dir + " nulls last, " + tieBreaker,
		"toolCalls":         "mean_tool_calls " + dir + " nulls last, " + tieBreaker,
	}
	clause, ok := orderMap[sort.Field]
	if !ok {
		return "", fmt.Errorf("unsupported overview case sort field %q: %w", sort.Field, search.ErrInvalidSort)
	}
	return clause, nil
}

func buildDatasetOverviewPlan(ctx context.Context, db *sql.DB, opts DatasetOverviewOptions, arrow bool) (string, []any, error) {
	minRuns := int64(1)
	if opts.MinRuns != nil {
		if *opts.MinRuns < 1 {
			return "", nil, ErrInvalidEvalLimit
		}
		minRuns = *opts.MinRuns
	}
	if opts.CaseLimit != nil && *opts.CaseLimit < 1 {
		return "", nil, ErrInvalidEvalLimit
	}
	orderSQL, err := resolveOverviewCaseSortSQL(opts.CaseSort)
	if err != nil {
		return "", nil, err
	}

	filterPlan, err := resolveExperimentFilterPlan(ctx, db, opts.TimeRange, opts.Criteria, opts.Datasets)
	if err != nil {
		return "", nil, err
	}

	minRunsParam := filterPlan.bind(minRuns)
	limitClause := ""
	if opts.CaseLimit != nil {
		limitClause = " limit " + filterPlan.bind(*opts.CaseLimit)
	}

	sqlText := `with target_experiments as materialized (
		select e.id,
		       e.evaluation,
		       e.name,
		       e.model,
		       e.agent,
		       e.prompt_variant,
		       e.observed_timestamp,
		       e.start_time,
		       e.duration,
		       e.cost,
		       e.cost_currency,
		       e.summary_grades
		from eval_experiments e
		where ` + filterPlan.targetWhere + `
	),
	latest_result_records as materialized (
		select experiment_id, record_id, received_order, r.id as result_id
		from (
			select id as experiment_id, record_id, received_order, unnest(results) as r
			from eval_records
			where id in (select id from target_experiments)
		) raw_results
		qualify row_number() over(partition by r.id order by received_order desc) = 1
	),
	ordered_result_grades as (
		select g_rows.experiment_id,
		       win.received_order,
		       g_rows.ord as grade_ord,
		       g_rows.g.result_id,
		       coalesce(nullif(trim(g_rows.g.name), ''), nullif(trim(g_rows.g.grader), ''), 'score') as metric_name,
		       g_rows.g.passed,
		       g_rows.g.score
		from (
			select id as experiment_id,
			       record_id,
			       unnest(grades) as g,
			       generate_subscripts(grades, 1) as ord
			from eval_records
			where id in (select id from target_experiments)
		) g_rows
		join latest_result_records win
		  on win.record_id = g_rows.record_id and win.result_id = g_rows.g.result_id
	),
	ordered_summary_grades as (
		select sg.experiment_id,
		       sg.ord as grade_ord,
		       coalesce(nullif(trim(sg.g.name), ''), nullif(trim(sg.g.grader), ''), 'score') as metric_name,
		       sg.g.passed,
		       sg.g.score
		from (
			select id as experiment_id,
			       unnest(summary_grades) as g,
			       generate_subscripts(summary_grades, 1) as ord
			from target_experiments
		) sg
	),
	primary_result_grader as (
		select experiment_id,
		       arg_min(metric_name, struct_pack(r := received_order, o := grade_ord)) as metric_name,
		       coalesce(bool_or(passed is not null), false) as any_grade_passed_rule
		from ordered_result_grades
		group by experiment_id
	),
	primary_summary_grader as (
		select experiment_id,
		       arg_min(metric_name, grade_ord) as metric_name,
		       arg_min(passed, grade_ord) as first_passed,
		       coalesce(bool_or(passed is not null), false) as any_summary_passed_rule
		from ordered_summary_grades
		group by experiment_id
	),
	result_primary_grades as (
		select g.experiment_id,
		       g.result_id,
		       g.passed,
		       g.score
		from ordered_result_grades g
		join primary_result_grader prg
		  on prg.experiment_id = g.experiment_id and prg.metric_name = g.metric_name
		qualify row_number() over(partition by g.experiment_id, g.result_id order by g.grade_ord asc) = 1
	),
	exp_cases as materialized (
		select raw_c.experiment_id,
		       raw_c.c.id as case_id,
		       nullif(trim(raw_c.c.source_case_id), '') as source_case_id,
		       coalesce(nullif(trim(raw_c.c.source_case_id), ''), raw_c.c.id::varchar) as canonical_case_key,
		       nullif(trim(raw_c.c.name), '') as case_name,
		       raw_c.c.ordinal as case_ordinal
		from (
			select id as experiment_id, received_order, unnest(cases) as c
			from eval_records
			where id in (select id from target_experiments)
		) raw_c
		qualify row_number() over(partition by raw_c.experiment_id, raw_c.c.id order by raw_c.received_order desc) = 1
	),
	exp_results as materialized (
		select raw_r.experiment_id,
		       raw_r.r.id as result_id,
		       raw_r.r.case_id,
		       ` + fmt.Sprintf(isResultErrorSQL, "raw_r.r", "raw_r.r", "raw_r.r") + ` as is_error,
		       ` + effectivePassedExprSQL("raw_r.r", "rpg") + ` as effective_passed,
		       rpg.score as primary_score,
		       raw_r.r.start_time,
		       raw_r.r.duration,
		       raw_r.r.cost,
		       nullif(trim(raw_r.r.cost_currency), '') as cost_currency
		from (
			select id as experiment_id, received_order, unnest(results) as r
			from eval_records
			where id in (select id from target_experiments)
		) raw_r
		left join result_primary_grades rpg
		  on rpg.experiment_id = raw_r.experiment_id and rpg.result_id = raw_r.r.id
		qualify row_number() over(partition by raw_r.r.id order by raw_r.received_order desc) = 1
	),
	result_totals as (
		select experiment_id,
		       count(*)::bigint as result_count,
		       count(*) filter (where effective_passed is null and not is_error)::bigint as ungraded_result_count,
		       count(*) filter (where is_error)::bigint as error_result_count,
		       coalesce(bool_or(effective_passed is not null), false) as any_result_pass_rule,
		       min(start_time) as min_start_time,
		       sum(duration) as sum_duration,
		       sum(cost) as sum_cost,
		       count(distinct cost_currency) as currency_count,
		       case when count(distinct cost_currency) = 1 then min(cost_currency) else null end as single_currency
		from exp_results
		group by experiment_id
	),
	active_experiments as materialized (
		select te.*
		from target_experiments te
		left join result_totals rt on rt.experiment_id = te.id
		where ` + filterPlan.timeWhere + `
	),
	case_run_rollups as materialized (
		select c.experiment_id,
		       c.canonical_case_key,
		       any_value(c.source_case_id) filter (where c.source_case_id is not null) as source_case_id,
		       any_value(c.case_name) filter (where c.case_name is not null) as case_name,
		       min(c.case_ordinal) as case_ordinal,
		       count(r.result_id)::bigint as trial_count,
		       count(*) filter (where r.effective_passed is true and not r.is_error)::bigint as passed_trials,
		       count(*) filter (where r.effective_passed is false and not r.is_error)::bigint as failed_trials,
		       count(*) filter (where r.is_error)::bigint as error_trials,
		       count(*) filter (where r.result_id is not null and r.effective_passed is null and not r.is_error)::bigint as ungraded_trials,
		       avg(r.primary_score) as mean_score,
		       sum(r.duration)::hugeint as total_duration,
		       case when count(distinct r.cost_currency) <= 1 then sum(r.cost) else null::double end as total_cost,
		       case when count(distinct r.cost_currency) = 1 then min(r.cost_currency) else null end as single_currency
		from exp_cases c
		left join exp_results r
		  on r.experiment_id = c.experiment_id and r.case_id = c.case_id
		where c.experiment_id in (select id from active_experiments)
		group by c.experiment_id, c.canonical_case_key
	),
	run_case_totals as (
		select experiment_id,
		       count(*)::bigint as case_count,
		       count(*) filter (where trial_count = 0)::bigint as unrun_cases,
		       count(*) filter (where trial_count > 0 and (passed_trials + failed_trials + error_trials) > 0)::bigint as evaluated_case_count,
		       min(trial_count) filter (where trial_count > 0) as min_repeats,
		       max(trial_count) filter (where trial_count > 0) as max_repeats,
		       count(*) filter (where trial_count > 0 and passed_trials = trial_count and error_trials = 0)::bigint as passed_cases,
		       count(*) filter (where trial_count > 0 and passed_trials >= 1)::bigint as passed_any_cases,
		       avg(case when trial_count > 0 and (passed_trials + failed_trials + error_trials) > 0
		                then passed_trials::double / trial_count::double
		                else null::double end) as pass_at_1_mean
		from case_run_rollups
		group by experiment_id
	),
	run_rollups as (
		select ae.id,
		       ae.model,
		       case when ae.duration is not null then ae.duration::hugeint else rt.sum_duration end as duration,
		       ` + durationSourceExprSQL("ae.duration", "rt.sum_duration") + ` as duration_source,
		       case
		           when ae.cost is not null then ae.cost
		           when coalesce(rt.currency_count, 0) <= 1 then rt.sum_cost
		           else null::double
		       end as total_cost,
		       coalesce(nullif(trim(ae.cost_currency), ''), rt.single_currency) as cost_currency,
		       ` + costSourceExprSQL("ae.cost", "rt.currency_count", "rt.sum_cost") + ` as cost_source,
		       coalesce(rt.result_count, 0)::bigint as result_count,
		       coalesce(rt.ungraded_result_count, 0)::bigint as ungraded_result_count,
		       coalesce(rt.error_result_count, 0)::bigint as error_result_count,
		       coalesce(ct.case_count, 0)::bigint as case_count,
		       coalesce(ct.unrun_cases, 0)::bigint as unrun_cases,
		       coalesce(ct.evaluated_case_count, 0)::bigint as evaluated_case_count,
		       coalesce(ct.passed_cases, 0)::bigint as passed_cases,
		       coalesce(ct.passed_any_cases, 0)::bigint as passed_any_cases,
		       ct.min_repeats,
		       ct.max_repeats,
		       ct.pass_at_1_mean,
		       case
		           when coalesce(ct.case_count, 0) > 0
		               then coalesce(rt.any_result_pass_rule, false) or coalesce(prg.any_grade_passed_rule, false)
		           else coalesce(psg.any_summary_passed_rule, false)
		       end as has_pass_rule,
		       psg.first_passed as summary_first_passed
		from active_experiments ae
		left join result_totals rt on rt.experiment_id = ae.id
		left join run_case_totals ct on ct.experiment_id = ae.id
		left join primary_result_grader prg on prg.experiment_id = ae.id
		left join primary_summary_grader psg on psg.experiment_id = ae.id
	),
	run_metrics as (
		select *,
		       ` + repeatScopeExprSQL("case_count", "result_count", "has_pass_rule", "unrun_cases", "min_repeats", "max_repeats") + ` as repeat_scope,
		       ` + passAt1ExprSQL("has_pass_rule", "case_count", "evaluated_case_count", "pass_at_1_mean", "summary_first_passed") + ` as pass_at_1,
		       ` + passRatioExprSQL("has_pass_rule", "case_count", "evaluated_case_count", "passed_cases", "summary_first_passed") + ` as pass_pow_k,
		       ` + passRatioExprSQL("has_pass_rule", "case_count", "evaluated_case_count", "passed_any_cases", "summary_first_passed") + ` as pass_at_k
		from run_rollups
	),
	summary_row as (
		select count(*)::bigint as run_count,
		       count(distinct nullif(trim(model), ''))::bigint as model_count,
		       (select count(distinct canonical_case_key)::bigint from case_run_rollups) as distinct_case_count,
		       coalesce(sum(result_count), 0)::bigint as total_result_count,
		       count(*) filter (where repeat_scope = 'partial')::bigint as partial_repeat_run_count,
		       coalesce(sum(ungraded_result_count), 0)::bigint as ungraded_result_count,
		       coalesce(sum(error_result_count), 0)::bigint as error_result_count,
		       count(*) filter (where cost_source = 'stored')::bigint as stored_cost_run_count,
		       count(*) filter (where cost_source = 'computed')::bigint as computed_cost_run_count,
		       count(*) filter (where duration_source = 'stored')::bigint as stored_duration_run_count,
		       count(*) filter (where duration_source = 'computed')::bigint as computed_duration_run_count,
		       avg(pass_at_1) as mean_pass_at_1,
		       avg(pass_pow_k) as mean_pass_pow_k,
		       avg(pass_at_k) as mean_pass_at_k,
		       case
		           when count(distinct nullif(trim(cost_currency), '')) filter (where total_cost is not null) <= 1
		               then median(total_cost)
		           else null::double
		       end as median_run_cost,
		       case
		           when count(distinct nullif(trim(cost_currency), '')) filter (where total_cost is not null) = 1
		               then min(nullif(trim(cost_currency), '')) filter (where total_cost is not null)
		           else null::varchar
		       end as cost_currency,
		       round(median(duration::double))::hugeint as median_run_duration
		from run_metrics
	),
	step_case_tools as (
		select s.experiment_id,
		       ec.canonical_case_key,
		       count(*) filter (where lower(coalesce(s.kind, '')) = 'tool')::bigint as tool_call_count
		from eval_step_rows s
		join exp_cases ec
		  on ec.experiment_id = s.experiment_id and ec.case_id = s.case_id
		where s.experiment_id in (select id from active_experiments)
		group by s.experiment_id, ec.canonical_case_key
	),
	hardest_cases as (
		select crr.canonical_case_key as canonical_case_key,
		       min(crr.source_case_id) filter (where crr.source_case_id is not null) as source_case_id,
		       coalesce(
		           min(crr.case_name) filter (where crr.case_name is not null),
		           min(crr.source_case_id) filter (where crr.source_case_id is not null),
		           crr.canonical_case_key
		       ) as case_name,
		       min(crr.case_ordinal) as min_ordinal,
		       count(distinct crr.experiment_id)::bigint as run_count,
		       count(distinct crr.experiment_id) filter (
		           where crr.trial_count > 0 and (crr.passed_trials + crr.failed_trials + crr.error_trials) > 0
		       )::bigint as evaluated_run_count,
		       count(distinct crr.experiment_id) filter (
		           where crr.trial_count > 0 and crr.passed_trials = crr.trial_count and crr.error_trials = 0
		       )::bigint as passed_all_runs,
		       count(distinct crr.experiment_id) filter (
		           where crr.trial_count > 0 and crr.passed_trials >= 1
		       )::bigint as passed_any_runs,
		       count(distinct crr.experiment_id) filter (
		           where crr.trial_count > 0 and crr.passed_trials = 0 and (crr.failed_trials + crr.error_trials) > 0
		       )::bigint as failed_all_runs,
		       count(distinct crr.experiment_id) filter (where crr.error_trials > 0)::bigint as error_runs,
		       sum(crr.trial_count)::bigint as total_trials,
		       sum(crr.passed_trials)::bigint as passed_trials,
		       sum(crr.failed_trials)::bigint as failed_trials,
		       sum(crr.error_trials)::bigint as error_trials,
		       sum(crr.ungraded_trials)::bigint as ungraded_trials,
		       avg(case when crr.trial_count > 0 and (crr.passed_trials + crr.failed_trials + crr.error_trials) > 0
		                then crr.passed_trials::double / crr.trial_count::double
		                else null::double end) as pass_at_1,
		       case when count(distinct crr.experiment_id) filter (
		                where crr.trial_count > 0 and (crr.passed_trials + crr.failed_trials + crr.error_trials) > 0
		            ) > 0
		            then count(distinct crr.experiment_id) filter (
		                where crr.trial_count > 0 and crr.passed_trials = crr.trial_count and crr.error_trials = 0
		            )::double / count(distinct crr.experiment_id) filter (
		                where crr.trial_count > 0 and (crr.passed_trials + crr.failed_trials + crr.error_trials) > 0
		            )::double
		            else null::double end as pass_pow_k,
		       case when count(distinct crr.experiment_id) filter (
		                where crr.trial_count > 0 and (crr.passed_trials + crr.failed_trials + crr.error_trials) > 0
		            ) > 0
		            then count(distinct crr.experiment_id) filter (
		                where crr.trial_count > 0 and crr.passed_trials >= 1
		            )::double / count(distinct crr.experiment_id) filter (
		                where crr.trial_count > 0 and (crr.passed_trials + crr.failed_trials + crr.error_trials) > 0
		            )::double
		            else null::double end as pass_at_k,
		       avg(crr.mean_score) as mean_score,
		       case when count(distinct crr.single_currency) filter (where crr.total_cost is not null) <= 1
		                then avg(crr.total_cost)
		            else null::double end as mean_cost,
		       case when count(distinct crr.single_currency) filter (where crr.total_cost is not null) = 1
		                then min(crr.single_currency) filter (where crr.total_cost is not null)
		            else null::varchar end as cost_currency,
		       round(avg(crr.total_duration::double))::hugeint as mean_duration,
		       avg(case when crr.trial_count > 0 then coalesce(sct.tool_call_count, 0)::double else null::double end) as mean_tool_calls
		from case_run_rollups crr
		left join step_case_tools sct
		  on sct.experiment_id = crr.experiment_id and sct.canonical_case_key = crr.canonical_case_key
		group by crr.canonical_case_key
		having count(distinct crr.experiment_id) >= ` + minRunsParam + `::bigint
	),
	ordered_cases as (
		select *
		from hardest_cases
		order by ` + orderSQL + limitClause + `
	)`

	if arrow {
		sqlText += `
		select struct_pack(
			runCount := sr.run_count,
			modelCount := sr.model_count,
			distinctCaseCount := sr.distinct_case_count,
			totalResultCount := sr.total_result_count,
			partialRepeatRunCount := sr.partial_repeat_run_count,
			ungradedResultCount := sr.ungraded_result_count,
			errorResultCount := sr.error_result_count,
			storedCostRunCount := sr.stored_cost_run_count,
			computedCostRunCount := sr.computed_cost_run_count,
			storedDurationRunCount := sr.stored_duration_run_count,
			computedDurationRunCount := sr.computed_duration_run_count,
			meanPassAt1 := sr.mean_pass_at_1,
			meanPassPowK := sr.mean_pass_pow_k,
			meanPassAtK := sr.mean_pass_at_k,
			medianRunCost := sr.median_run_cost,
			costCurrency := sr.cost_currency,
			medianRunDuration := sr.median_run_duration
		) as summary,
		(select coalesce(list(struct_pack(
			canonicalCaseKey := oc.canonical_case_key,
			sourceCaseID := oc.source_case_id,
			caseName := oc.case_name,
			minOrdinal := oc.min_ordinal,
			runCount := oc.run_count,
			evaluatedRunCount := oc.evaluated_run_count,
			passedAllRuns := oc.passed_all_runs,
			passedAnyRuns := oc.passed_any_runs,
			failedAllRuns := oc.failed_all_runs,
			errorRuns := oc.error_runs,
			totalTrials := oc.total_trials,
			passedTrials := oc.passed_trials,
			failedTrials := oc.failed_trials,
			errorTrials := oc.error_trials,
			ungradedTrials := oc.ungraded_trials,
			passAt1 := oc.pass_at_1,
			passPowK := oc.pass_pow_k,
			passAtK := oc.pass_at_k,
			meanScore := oc.mean_score,
			meanCost := oc.mean_cost,
			costCurrency := oc.cost_currency,
			meanDuration := oc.mean_duration,
			meanToolCalls := oc.mean_tool_calls
		) order by ` + orderSQL + `), []) from ordered_cases oc) as cases
		from summary_row sr`
		return sqlText, filterPlan.args, nil
	}

	sqlText += `
	select json_object(
		'summary', json_object(
			'runCount', sr.run_count,
			'modelCount', sr.model_count,
			'distinctCaseCount', sr.distinct_case_count,
			'totalResultCount', sr.total_result_count,
			'partialRepeatRunCount', sr.partial_repeat_run_count,
			'ungradedResultCount', sr.ungraded_result_count,
			'errorResultCount', sr.error_result_count,
			'storedCostRunCount', sr.stored_cost_run_count,
			'computedCostRunCount', sr.computed_cost_run_count,
			'storedDurationRunCount', sr.stored_duration_run_count,
			'computedDurationRunCount', sr.computed_duration_run_count,
			'meanPassAt1', double_wire_json(sr.mean_pass_at_1),
			'meanPassPowK', double_wire_json(sr.mean_pass_pow_k),
			'meanPassAtK', double_wire_json(sr.mean_pass_at_k),
			'medianRunCost', double_wire_json(sr.median_run_cost),
			'costCurrency', sr.cost_currency,
			'medianRunDuration', sr.median_run_duration::varchar
		),
		'cases', coalesce((select to_json(list(json_object(
			'canonicalCaseKey', oc.canonical_case_key,
			'sourceCaseID', oc.source_case_id,
			'caseName', oc.case_name,
			'minOrdinal', oc.min_ordinal,
			'runCount', oc.run_count,
			'evaluatedRunCount', oc.evaluated_run_count,
			'passedAllRuns', oc.passed_all_runs,
			'passedAnyRuns', oc.passed_any_runs,
			'failedAllRuns', oc.failed_all_runs,
			'errorRuns', oc.error_runs,
			'totalTrials', oc.total_trials,
			'passedTrials', oc.passed_trials,
			'failedTrials', oc.failed_trials,
			'errorTrials', oc.error_trials,
			'ungradedTrials', oc.ungraded_trials,
			'passAt1', double_wire_json(oc.pass_at_1),
			'passPowK', double_wire_json(oc.pass_pow_k),
			'passAtK', double_wire_json(oc.pass_at_k),
			'meanScore', double_wire_json(oc.mean_score),
			'meanCost', double_wire_json(oc.mean_cost),
			'costCurrency', oc.cost_currency,
			'meanDuration', oc.mean_duration::varchar,
			'meanToolCalls', double_wire_json(oc.mean_tool_calls)
		) order by ` + orderSQL + `)) from ordered_cases oc), json('[]'))
	)::varchar
	from summary_row sr`
	return sqlText, filterPlan.args, nil
}

// GetDatasetOverviewArrow streams dataset-level rollups and hardest cases as Arrow IPC.
func GetDatasetOverviewArrow(ctx context.Context, db *sql.DB, opts DatasetOverviewOptions) (*arrowread.Result, error) {
	query, args, err := buildDatasetOverviewPlan(ctx, db, opts, true)
	if err != nil {
		return nil, err
	}
	return arrowread.Read(ctx, db, query, args...)
}

// GetDatasetOverviewJSON returns dataset-level rollups and hardest cases as JSON bytes.
func GetDatasetOverviewJSON(ctx context.Context, db *sql.DB, opts DatasetOverviewOptions) (json.RawMessage, error) {
	query, args, err := buildDatasetOverviewPlan(ctx, db, opts, false)
	if err != nil {
		return nil, err
	}
	var raw []byte
	if err := db.QueryRowContext(ctx, query, args...).Scan(&raw); err != nil {
		return nil, err
	}
	return json.RawMessage(raw), nil
}

func buildDatasetCaseOutcomesPlan(ctx context.Context, db *sql.DB, opts DatasetCaseOutcomesOptions, arrow bool) (string, []any, error) {
	canonicalKey := strings.TrimSpace(opts.CanonicalCaseKey)
	if canonicalKey == "" {
		return "", nil, ErrInvalidCaseID
	}
	if opts.Limit != nil && *opts.Limit < 1 {
		return "", nil, ErrInvalidEvalLimit
	}

	filterPlan, err := resolveExperimentFilterPlan(ctx, db, opts.TimeRange, opts.Criteria, opts.Datasets)
	if err != nil {
		return "", nil, err
	}

	keyParam := filterPlan.bind(canonicalKey)
	limitClause := ""
	if opts.Limit != nil {
		limitClause = " limit " + filterPlan.bind(*opts.Limit)
	}

	const outcomeOrderSQL = "passed_all asc, passed_trials asc, mean_score asc nulls last, observed_timestamp desc, run_id asc"

	sqlText := `with target_experiments as materialized (
		select e.id,
		       e.evaluation,
		       e.name,
		       e.model,
		       e.agent,
		       e.prompt_variant,
		       e.observed_timestamp,
		       e.start_time
		from eval_experiments e
		where ` + filterPlan.targetWhere + `
	),
	exp_cases as materialized (
		select raw_c.experiment_id,
		       raw_c.c.id as case_id,
		       nullif(trim(raw_c.c.source_case_id), '') as source_case_id,
		       coalesce(nullif(trim(raw_c.c.source_case_id), ''), raw_c.c.id::varchar) as canonical_case_key,
		       nullif(trim(raw_c.c.name), '') as case_name,
		       raw_c.c.ordinal as case_ordinal,
		       raw_c.c.input,
		       raw_c.c.metadata
		from (
			select id as experiment_id, received_order, unnest(cases) as c
			from eval_records
			where id in (select id from target_experiments)
		) raw_c
		where coalesce(nullif(trim(raw_c.c.source_case_id), ''), raw_c.c.id::varchar) = ` + keyParam + `
		qualify row_number() over(partition by raw_c.experiment_id, raw_c.c.id order by raw_c.received_order desc) = 1
	),
	latest_result_records as materialized (
		select experiment_id, record_id, received_order, r.id as result_id
		from (
			select id as experiment_id, record_id, received_order, unnest(results) as r
			from eval_records
			where id in (select id from target_experiments)
		) raw_results
		qualify row_number() over(partition by r.id order by received_order desc) = 1
	),
	ordered_result_grades as (
		select g_rows.experiment_id,
		       win.received_order,
		       g_rows.ord as grade_ord,
		       g_rows.g.result_id,
		       coalesce(nullif(trim(g_rows.g.name), ''), nullif(trim(g_rows.g.grader), ''), 'score') as metric_name,
		       g_rows.g.passed,
		       g_rows.g.score
		from (
			select id as experiment_id,
			       record_id,
			       unnest(grades) as g,
			       generate_subscripts(grades, 1) as ord
			from eval_records
			where id in (select id from target_experiments)
		) g_rows
		join latest_result_records win
		  on win.record_id = g_rows.record_id and win.result_id = g_rows.g.result_id
	),
	primary_result_grader as (
		select experiment_id,
		       arg_min(metric_name, struct_pack(r := received_order, o := grade_ord)) as metric_name
		from ordered_result_grades
		group by experiment_id
	),
	result_primary_grades as (
		select g.experiment_id,
		       g.result_id,
		       g.passed,
		       g.score
		from ordered_result_grades g
		join primary_result_grader prg
		  on prg.experiment_id = g.experiment_id and prg.metric_name = g.metric_name
		qualify row_number() over(partition by g.experiment_id, g.result_id order by g.grade_ord asc) = 1
	),
	exp_results_all as materialized (
		select raw_r.experiment_id,
		       raw_r.r.id as result_id,
		       raw_r.r.case_id,
		       raw_r.r.repeat_index,
		       raw_r.r.ordinal,
		       raw_r.r.status,
		       raw_r.r.error_message,
		       raw_r.r.start_time,
		       raw_r.r.duration,
		       raw_r.r.cost,
		       nullif(trim(raw_r.r.cost_currency), '') as cost_currency
		from (
			select id as experiment_id, received_order, unnest(results) as r
			from eval_records
			where id in (select id from target_experiments)
		) raw_r
		qualify row_number() over(partition by raw_r.r.id order by raw_r.received_order desc) = 1
	),
	result_totals as (
		select experiment_id,
		       min(start_time) as min_start_time
		from exp_results_all
		group by experiment_id
	),
	active_experiments as materialized (
		select te.*
		from target_experiments te
		left join result_totals rt on rt.experiment_id = te.id
		where ` + filterPlan.timeWhere + `
	),
	matched_cases as materialized (
		select c.*,
		       ae.observed_timestamp
		from exp_cases c
		join active_experiments ae on ae.id = c.experiment_id
		qualify row_number() over(partition by c.experiment_id order by c.case_ordinal asc nulls last, c.case_id::varchar asc) = 1
	),
	case_results as materialized (
		select r.experiment_id,
		       r.result_id,
		       r.case_id,
		       r.repeat_index,
		       r.ordinal,
		       r.error_message,
		       ` + fmt.Sprintf(isResultErrorSQL, "r", "r", "r") + ` as is_error,
		       ` + effectivePassedExprSQL("r", "rpg") + ` as effective_passed,
		       rpg.score as primary_score,
		       r.duration,
		       r.cost,
		       r.cost_currency
		from exp_results_all r
		join matched_cases mc
		  on mc.experiment_id = r.experiment_id and mc.case_id = r.case_id
		left join result_primary_grades rpg
		  on rpg.experiment_id = r.experiment_id and rpg.result_id = r.result_id
	),
	case_run_rollups as (
		select mc.experiment_id,
		       mc.case_id,
		       count(r.result_id)::bigint as trial_count,
		       count(*) filter (where r.effective_passed is true and not r.is_error)::bigint as passed_trials,
		       count(*) filter (where r.effective_passed is false and not r.is_error)::bigint as failed_trials,
		       count(*) filter (where r.is_error)::bigint as error_trials,
		       count(*) filter (where r.result_id is not null and r.effective_passed is null and not r.is_error)::bigint as ungraded_trials,
		       avg(r.primary_score) as mean_score,
		       sum(r.duration)::hugeint as total_duration,
		       case when count(distinct r.cost_currency) <= 1 then sum(r.cost) else null::double end as total_cost,
		       case when count(distinct r.cost_currency) = 1 then min(r.cost_currency) else null end as single_currency
		from matched_cases mc
		left join case_results r
		  on r.experiment_id = mc.experiment_id and r.case_id = mc.case_id
		group by mc.experiment_id, mc.case_id
	),
	step_case_tools as (
		select s.experiment_id,
		       s.case_id,
		       count(*) filter (where lower(coalesce(s.kind, '')) = 'tool')::bigint as tool_call_count
		from eval_step_rows s
		join matched_cases mc
		  on mc.experiment_id = s.experiment_id and mc.case_id = s.case_id
		group by s.experiment_id, s.case_id
	),
	first_err as (
		select experiment_id,
		       case_id,
		       arg_min(
		           error_message,
		           struct_pack(
		               has_rep := (repeat_index is not null),
		               rep := coalesce(repeat_index, 0::ubigint),
		               has_ord := (ordinal is null),
		               ord := coalesce(ordinal, 0::ubigint),
		               id := result_id::varchar
		           )
		       ) as error_message
		from case_results
		where error_message is not null and trim(error_message) <> ''
		group by experiment_id, case_id
	),
	case_header as (
		select min(canonical_case_key) as canonical_case_key,
		       arg_max(source_case_id, sort_key) filter (where source_case_id is not null) as source_case_id,
		       coalesce(
		           arg_max(case_name, sort_key) filter (where case_name is not null),
		           arg_max(source_case_id, sort_key) filter (where source_case_id is not null),
		           min(canonical_case_key)
		       ) as case_name,
		       arg_max(input_preview, sort_key) filter (where input_preview is not null) as input_preview,
		       arg_max(metadata, sort_key) filter (where metadata is not null and variant_type(metadata) <> 'VARIANT_NULL') as metadata
		from (
			select mc.canonical_case_key,
			       mc.source_case_id,
			       mc.case_name,
			       case
			           when mc.input is not null and variant_type(mc.input) <> 'VARIANT_NULL'
			               then native_body_preview(mc.input)
			           else null::varchar
			       end as input_preview,
			       mc.metadata,
			       struct_pack(t := mc.observed_timestamp, id := mc.experiment_id::varchar) as sort_key
			from matched_cases mc
		)
		having count(*) > 0
	),
	outcomes_rows as (
		select ae.id::varchar as run_id,
		       ae.name as run_name,
		       ae.model as model,
		       ae.agent as agent,
		       ae.prompt_variant as prompt_variant,
		       ae.observed_timestamp as observed_timestamp,
		       crr.case_id::varchar as case_id,
		       crr.trial_count,
		       crr.passed_trials,
		       crr.failed_trials,
		       crr.error_trials,
		       crr.ungraded_trials,
		       (crr.trial_count > 0 and crr.passed_trials = crr.trial_count and crr.error_trials = 0) as passed_all,
		       (crr.trial_count > 0 and crr.passed_trials >= 1) as passed_any,
		       crr.mean_score,
		       crr.total_cost as cost,
		       crr.single_currency as cost_currency,
		       crr.total_duration as duration,
		       coalesce(sct.tool_call_count, 0)::bigint as tool_call_count,
		       fe.error_message as first_error_message
		from active_experiments ae
		join case_run_rollups crr on crr.experiment_id = ae.id
		left join step_case_tools sct on sct.experiment_id = ae.id and sct.case_id = crr.case_id
		left join first_err fe on fe.experiment_id = ae.id and fe.case_id = crr.case_id
		order by ` + outcomeOrderSQL + limitClause + `
	)`

	if arrow {
		sqlText += `
		select ch.canonical_case_key as canonicalCaseKey,
		       ch.source_case_id as sourceCaseID,
		       ch.case_name as caseName,
		       ch.input_preview as inputPreview,
		       ch.metadata as metadata,
		       (select coalesce(list(struct_pack(
		           runID := o.run_id,
		           runName := o.run_name,
		           model := o.model,
		           agent := o.agent,
		           promptVariant := o.prompt_variant,
		           caseID := o.case_id,
		           trialCount := o.trial_count,
		           passedTrials := o.passed_trials,
		           failedTrials := o.failed_trials,
		           errorTrials := o.error_trials,
		           ungradedTrials := o.ungraded_trials,
		           passedAll := o.passed_all,
		           passedAny := o.passed_any,
		           meanScore := o.mean_score,
		           cost := o.cost,
		           costCurrency := o.cost_currency,
		           duration := o.duration,
		           toolCallCount := o.tool_call_count,
		           firstErrorMessage := o.first_error_message
		       ) order by ` + outcomeOrderSQL + `), []) from outcomes_rows o) as outcomes
		from case_header ch`
		return sqlText, filterPlan.args, nil
	}

	sqlText += `
	select json_object(
		'canonicalCaseKey', ch.canonical_case_key,
		'sourceCaseID', ch.source_case_id,
		'caseName', ch.case_name,
		'inputPreview', ch.input_preview,
		'metadata', case when ch.metadata is null then null else otel_value_json(ch.metadata) end,
		'outcomes', coalesce((select to_json(list(json_object(
			'runID', o.run_id,
			'runName', o.run_name,
			'model', o.model,
			'agent', o.agent,
			'promptVariant', o.prompt_variant,
			'caseID', o.case_id,
			'trialCount', o.trial_count,
			'passedTrials', o.passed_trials,
			'failedTrials', o.failed_trials,
			'errorTrials', o.error_trials,
			'ungradedTrials', o.ungraded_trials,
			'passedAll', o.passed_all,
			'passedAny', o.passed_any,
			'meanScore', double_wire_json(o.mean_score),
			'cost', double_wire_json(o.cost),
			'costCurrency', o.cost_currency,
			'duration', o.duration::varchar,
			'toolCallCount', o.tool_call_count,
			'firstErrorMessage', o.first_error_message
		) order by ` + outcomeOrderSQL + `)) from outcomes_rows o), json('[]'))
	)::varchar
	from case_header ch`
	return sqlText, filterPlan.args, nil
}

// GetDatasetCaseOutcomesArrow streams cross-run outcomes for one canonical case key as Arrow IPC.
func GetDatasetCaseOutcomesArrow(ctx context.Context, db *sql.DB, opts DatasetCaseOutcomesOptions) (*arrowread.Result, error) {
	query, args, err := buildDatasetCaseOutcomesPlan(ctx, db, opts, true)
	if err != nil {
		return nil, err
	}
	res, err := arrowread.Read(ctx, db, query, args...)
	if err != nil {
		return nil, err
	}
	if res.NumRows() == 0 {
		res.Close()
		return nil, ErrCaseNotFound
	}
	return res, nil
}

// GetDatasetCaseOutcomesJSON returns cross-run outcomes for one canonical case key as JSON bytes.
func GetDatasetCaseOutcomesJSON(ctx context.Context, db *sql.DB, opts DatasetCaseOutcomesOptions) (json.RawMessage, error) {
	query, args, err := buildDatasetCaseOutcomesPlan(ctx, db, opts, false)
	if err != nil {
		return nil, err
	}
	var raw []byte
	err = db.QueryRowContext(ctx, query, args...).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrCaseNotFound
	}
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, ErrCaseNotFound
	}
	return json.RawMessage(raw), nil
}
