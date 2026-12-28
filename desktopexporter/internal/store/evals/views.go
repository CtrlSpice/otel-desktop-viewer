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
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/searchindex"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/timerange"
	"github.com/google/uuid"
)

type queryRower interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// SearchRunSummariesOptions configures Evals summary search queries across Arrow and JSON-RPC.
type SearchRunSummariesOptions struct {
	TimeRange timerange.TimeRange
	Criteria  any
	Datasets  []string
	Options   search.ResultOptions
}

func normalizeCanonicalUUID(raw string, invalidErr error) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) != 32 && len(trimmed) != 36 {
		return "", fmt.Errorf("%w: %q", invalidErr, raw)
	}
	parsed, err := uuid.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("%w: %q: %w", invalidErr, raw, err)
	}
	return parsed.String(), nil
}

func optionalTokenFromExtrasSQL(expr string, keys ...string) string {
	var branches strings.Builder
	branches.WriteString("case when variant_type(" + expr + ") = 'OBJECT' then case")
	for _, key := range keys {
		quoted := "'" + key + "'"
		branches.WriteString(" when contains(variant_type(" + expr + "[" + quoted + "]), 'INT') then try_cast(" + expr + "[" + quoted + "] as ubigint)")
	}
	branches.WriteString(" else null::ubigint end else null::ubigint end")
	return branches.String()
}

const isResultErrorSQL = `((%s.error_message is not null and trim(%s.error_message) <> '') or lower(coalesce(%s.status, '')) in ('error', 'errored', 'crashed', 'timeout'))`
const isStepErrorSQL = `((%s.error_message is not null and trim(%s.error_message) <> '') or lower(coalesce(%s.status, '')) in ('error', 'errored', 'fail', 'failed'))`

func effectivePassedExprSQL(resultAlias, gradeAlias string) string {
	return `case
		when ` + gradeAlias + `.passed is not null then ` + gradeAlias + `.passed
		when lower(coalesce(` + resultAlias + `.status, '')) in ('pass', 'passed') then true
		when lower(coalesce(` + resultAlias + `.status, '')) in ('fail', 'failed') then false
		else null
	end`
}

func effectiveTotalTokensExprSQL(alias string) string {
	return `case
		when ` + alias + `.total_tokens is not null then ` + alias + `.total_tokens::hugeint
		when ` + alias + `.input_tokens is not null or ` + alias + `.output_tokens is not null
			then coalesce(` + alias + `.input_tokens::hugeint, 0::hugeint) + coalesce(` + alias + `.output_tokens::hugeint, 0::hugeint)
		else null::hugeint
	end`
}

func repeatScopeExprSQL(caseCount, resultCount, hasPassRule, unrunCases, minRepeats, maxRepeats string) string {
	return `case
		when ` + caseCount + ` = 0 and ` + hasPassRule + ` then 'summary'
		when ` + caseCount + ` = 0 or ` + resultCount + ` = 0 then 'none'
		when ` + unrunCases + ` > 0 and coalesce(` + maxRepeats + `, 0) > 1 then 'partial'
		when ` + minRepeats + ` = 1 and ` + maxRepeats + ` = 1 then 'single'
		when ` + minRepeats + ` = ` + maxRepeats + ` and ` + minRepeats + ` > 1 then 'uniform'
		when ` + minRepeats + ` <> ` + maxRepeats + ` then 'partial'
		else 'none'
	end`
}

func passAt1ExprSQL(hasPassRule, caseCount, evaluatedCases, passAt1Mean, summaryFirstPassed string) string {
	return `case
		when ` + hasPassRule + ` and ` + evaluatedCases + ` > 0 then ` + passAt1Mean + `
		when ` + hasPassRule + ` and ` + caseCount + ` = 0 then case when ` + summaryFirstPassed + ` is true then 1.0::double else 0.0::double end
		else null::double
	end`
}

func passRatioExprSQL(hasPassRule, caseCount, evaluatedCases, numeratorCount, summaryFirstPassed string) string {
	return `case
		when ` + hasPassRule + ` and ` + evaluatedCases + ` > 0 then ` + numeratorCount + `::double / ` + evaluatedCases + `::double
		when ` + hasPassRule + ` and ` + caseCount + ` = 0 then case when ` + summaryFirstPassed + ` is true then 1.0::double else 0.0::double end
		else null::double
	end`
}

func costSourceExprSQL(storedCost, currencyCount, sumCost string) string {
	return `case
		when ` + storedCost + ` is not null then 'stored'
		when coalesce(` + currencyCount + `, 0) <= 1 and ` + sumCost + ` is not null then 'computed'
		else 'none'
	end`
}

func durationSourceExprSQL(storedDuration, sumDuration string) string {
	return `case
		when ` + storedDuration + ` is not null then 'stored'
		when ` + sumDuration + ` is not null then 'computed'
		else 'none'
	end`
}

func resolveSummarySortSQL(sort *search.Sort) (string, error) {
	if sort == nil {
		return "effective_time desc, observed_timestamp desc, id asc", nil
	}
	dir, err := search.SortDirectionSQL(sort.Direction)
	if err != nil {
		return "", err
	}
	orderMap := map[string]string{
		"started":           "effective_time " + dir + ", observed_timestamp " + dir + ", id asc",
		"startTime":         "effective_time " + dir + ", observed_timestamp " + dir + ", id asc",
		"observedTimestamp": "observed_timestamp " + dir + ", id asc",
		"duration":          "duration " + dir + " nulls last, effective_time desc, id asc",
		"dataset":           "evaluation " + dir + ", effective_time desc, id asc",
		"evaluation":        "evaluation " + dir + ", effective_time desc, id asc",
		"name":              "name " + dir + ", effective_time desc, id asc",
		"source":            "source " + dir + ", effective_time desc, id asc",
		"model":             "model " + dir + " nulls last, effective_time desc, id asc",
		"caseCount":         "case_count " + dir + ", effective_time desc, id asc",
		"resultCount":       "result_count " + dir + ", effective_time desc, id asc",
		"passedCount":       "passed_count " + dir + ", effective_time desc, id asc",
		"failedCount":       "failed_count " + dir + ", effective_time desc, id asc",
		"errorCount":        "error_count " + dir + ", effective_time desc, id asc",
		"passRate":          "pass_rate " + dir + " nulls last, effective_time desc, id asc",
		"passAt1":           "pass_at_1 " + dir + " nulls last, effective_time desc, id asc",
		"passPowK":          "pass_pow_k " + dir + " nulls last, effective_time desc, id asc",
		"passAtK":           "pass_at_k " + dir + " nulls last, effective_time desc, id asc",
		"totalCost":         "total_cost " + dir + " nulls last, effective_time desc, id asc",
		"cost":              "total_cost " + dir + " nulls last, effective_time desc, id asc",
		"totalTokens":       "total_tokens " + dir + " nulls last, effective_time desc, id asc",
		"toolCallCount":     "tool_call_count " + dir + ", effective_time desc, id asc",
	}
	clause, ok := orderMap[sort.Field]
	if !ok {
		return "", fmt.Errorf("unsupported sort field %q: %w", sort.Field, search.ErrInvalidSort)
	}
	return clause, nil
}

func cleanDatasetsList(datasets []string) []string {
	out := make([]string, 0, len(datasets))
	seen := make(map[string]bool, len(datasets))
	for _, ds := range datasets {
		if trimmed := strings.TrimSpace(ds); trimmed != "" && !seen[trimmed] {
			seen[trimmed] = true
			out = append(out, trimmed)
		}
	}
	return out
}

type summaryFilterPlan struct {
	idWhere      string
	datasetWhere string
	timeWhere    string
	args         []any
	empty        bool
}

func (p *summaryFilterPlan) bind(v any) string {
	p.args = append(p.args, v)
	return "$" + strconv.Itoa(len(p.args))
}

func resolveSummaryFilterPlan(
	ctx context.Context,
	db *sql.DB,
	timeRange timerange.TimeRange,
	criteria any,
	datasets []string,
) (*summaryFilterPlan, error) {
	var searchTree *search.QueryNode
	if criteria != nil {
		var err error
		searchTree, err = search.ParseQueryTree(criteria)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidEvalQuery, err)
		}
	}

	var matchedIDs []string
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
			return &summaryFilterPlan{empty: true}, nil
		}
	}

	plan := &summaryFilterPlan{
		idWhere:      "true",
		datasetWhere: "true",
		timeWhere:    "true",
	}
	if len(matchedIDs) > 0 {
		plan.idWhere = "er.id in (select id from uuid_list(" + plan.bind(matchedIDs) + "))"
	}
	cleanedDatasets := cleanDatasetsList(datasets)
	if len(cleanedDatasets) > 0 {
		plan.datasetWhere = "latest_evaluation = any(" + plan.bind(cleanedDatasets) + "::varchar[])"
	}

	var timeFilters []string
	if timeRange.Start != nil {
		timeFilters = append(timeFilters, "coalesce(te.start_time, rt.min_start_time, te.observed_timestamp) >= "+plan.bind(strconv.FormatUint(*timeRange.Start, 10))+"::ubigint")
	}
	if timeRange.End != nil {
		timeFilters = append(timeFilters, "coalesce(te.start_time, rt.min_start_time, te.observed_timestamp) <= "+plan.bind(strconv.FormatUint(*timeRange.End, 10))+"::ubigint")
	}
	if len(timeFilters) > 0 {
		plan.timeWhere = strings.Join(timeFilters, " and ")
	}
	return plan, nil
}

func buildSearchRunSummariesPlan(ctx context.Context, db *sql.DB, opts SearchRunSummariesOptions, arrow bool) (string, []any, bool, error) {
	if opts.Options.Limit != nil && *opts.Options.Limit < 1 {
		return "", nil, false, ErrInvalidEvalLimit
	}
	orderSQL, err := resolveSummarySortSQL(opts.Options.Sort)
	if err != nil {
		return "", nil, false, err
	}

	filterPlan, err := resolveSummaryFilterPlan(ctx, db, opts.TimeRange, opts.Criteria, opts.Datasets)
	if err != nil {
		return "", nil, false, err
	}
	if filterPlan.empty {
		return "", nil, true, nil
	}

	limitClause := ""
	if opts.Options.Limit != nil {
		limitClause = " limit " + filterPlan.bind(*opts.Options.Limit)
	}
	idWhere := filterPlan.idWhere
	datasetWhere := filterPlan.datasetWhere
	timeWhere := filterPlan.timeWhere
	args := filterPlan.args

	summaryGradeItem := `struct_pack(
		id := sg.g.id::varchar,
		sourceGradeID := sg.g.source_grade_id,
		name := sg.metric_name,
		rawName := sg.g.name,
		grader := sg.g.grader,
		passed := sg.g.passed,
		score := sg.g.score,
		explanation := sg.g.explanation,
		traceId := trace_id_wire(sg.g.trace_id),
		spanId := case when sg.g.span_id is null then null else span_id_wire(sg.g.span_id) end,
		observedTimestamp := sg.g.observed_timestamp,
		extras := sg.g.extras
	)`
	if !arrow {
		summaryGradeItem = `json_object(
			'id', sg.g.id::varchar,
			'sourceGradeID', sg.g.source_grade_id,
			'name', sg.metric_name,
			'rawName', sg.g.name,
			'grader', sg.g.grader,
			'passed', sg.g.passed,
			'score', double_wire_json(sg.g.score),
			'explanation', sg.g.explanation,
			'traceId', trace_id_wire(sg.g.trace_id),
			'spanId', case when sg.g.span_id is null then null else span_id_wire(sg.g.span_id) end,
			'observedTimestamp', sg.g.observed_timestamp::varchar,
			'extras', case when sg.g.extras is null then null else otel_value_json(sg.g.extras) end
		)`
	}

	latestEvalCol := ""
	datasetWhereClause := ""
	if datasetWhere != "true" {
		latestEvalCol = `
			       first_value(er.evaluation) over (partition by er.id order by er.received_order desc) as latest_evaluation,`
		datasetWhereClause = `
		where ` + datasetWhere
	}

	targetExpInnerSQL := `select tr.id,
		       tr.evaluation,
		       tr.name,
		       tr.source,
		       tr.source_eval_id,
		       tr.source_path,
		       tr.model,
		       tr.agent,
		       tr.prompt_variant,
		       tr.config,
		       tr.metadata,
		       tr.observed_timestamp,
		       tr.start_time,
		       tr.end_time,
		       tr.duration,
		       tr.input_tokens,
		       tr.output_tokens,
		       tr.total_tokens,
		       tr.cost,
		       tr.cost_currency,
		       tr.summary_grades
		from target_records tr
		where tr.exp_rev = 1`

	sqlText := `with target_records as materialized (
		select id,
		       record_id,
		       received_order,
		       exp_rev,
		       evaluation,
		       name,
		       source,
		       source_eval_id,
		       source_path,
		       model,
		       agent,
		       prompt_variant,
		       case when exp_rev = 1 then config else null::variant end as config,
		       case when exp_rev = 1 then metadata else null::variant end as metadata,
		       observed_timestamp,
		       start_time,
		       end_time,
		       duration,
		       input_tokens,
		       output_tokens,
		       total_tokens,
		       cost,
		       cost_currency,
		       case when exp_rev = 1 then summary_grades else null end as summary_grades,
		       cases,
		       results,
		       grades
		from (
			select er.id,
			       er.record_id,
			       er.received_order,
			       row_number() over (partition by er.id order by er.received_order desc) as exp_rev,` + latestEvalCol + `
			       er.evaluation,
			       er.name,
			       er.source,
			       er.source_eval_id,
			       er.source_path,
			       er.model,
			       er.agent,
			       er.prompt_variant,
			       er.config,
			       er.metadata,
			       er.observed_timestamp,
			       er.start_time,
			       er.end_time,
			       er.duration,
			       er.input_tokens,
			       er.output_tokens,
			       er.total_tokens,
			       er.cost,
			       er.cost_currency,
			       er.summary_grades,
			       list_transform(er.cases, lambda c: struct_pack(
			           id := c.id,
			           source_case_id := c.source_case_id
			       )) as cases,
			       list_transform(er.results, lambda r: struct_pack(
			           id := r.id,
			           case_id := r.case_id,
			           status := r.status,
			           error_message := r.error_message,
			           start_time := r.start_time,
			           end_time := r.end_time,
			           duration := r.duration,
			           input_tokens := r.input_tokens,
			           output_tokens := r.output_tokens,
			           total_tokens := r.total_tokens,
			           cost := r.cost,
			           cost_currency := r.cost_currency
			       )) as results,
			       list_transform(er.grades, lambda g: struct_pack(
			           result_id := g.result_id,
			           name := g.name,
			           grader := g.grader,
			           passed := g.passed,
			           score := g.score
			       )) as grades
			from eval_records er
			where ` + idWhere + `
		) ranked` + datasetWhereClause + `
	),
	target_experiments as materialized (
		` + wrapWithReasoningEffortSQL(targetExpInnerSQL, "config", "metadata") + `
	),
	exp_results as materialized (
		select raw_r.experiment_id,
		       raw_r.record_id,
		       raw_r.received_order,
		       raw_r.r.id,
		       raw_r.r.case_id,
		       raw_r.r.status,
		       raw_r.r.error_message,
		       raw_r.r.start_time,
		       raw_r.r.end_time,
		       raw_r.r.duration,
		       raw_r.r.input_tokens,
		       raw_r.r.output_tokens,
		       raw_r.r.total_tokens,
		       raw_r.r.cost,
		       raw_r.r.cost_currency
		from (
			select id as experiment_id, record_id, received_order, unnest(results) as r
			from target_records
		) raw_r
		qualify row_number() over(partition by raw_r.r.id order by raw_r.received_order desc) = 1
	),
	ordered_result_grades as materialized (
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
			from target_records
		) g_rows
		join exp_results win
		  on win.record_id = g_rows.record_id and win.id = g_rows.g.result_id
	),
	exp_summary_grades as materialized (
		select sg.experiment_id,
		       sg.ord as grade_ord,
		       sg.g as g,
		       coalesce(nullif(trim(sg.g.name), ''), nullif(trim(sg.g.grader), ''), 'score') as metric_name,
		       sg.g.passed as passed,
		       sg.g.score as score
		from (
			select id as experiment_id,
			       unnest(summary_grades) as g,
			       generate_subscripts(summary_grades, 1) as ord
			from target_experiments
		) sg
	),
	primary_result_grader as materialized (
		select experiment_id,
		       arg_min(metric_name, struct_pack(r := received_order, o := grade_ord)) as metric_name,
		       coalesce(bool_or(passed is not null), false) as any_grade_passed_rule
		from ordered_result_grades
		group by experiment_id
	),
	primary_summary_grader as (
		select experiment_id,
		       arg_min(metric_name, grade_ord) as metric_name,
		       arg_min(score, grade_ord) as first_score,
		       arg_min(passed, grade_ord) as first_passed,
		       coalesce(bool_or(passed is not null), false) as any_summary_passed_rule
		from exp_summary_grades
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
		       raw_c.c.id,
		       coalesce(nullif(trim(raw_c.c.source_case_id), ''), raw_c.c.id::varchar) as compare_key
		from (
			select id as experiment_id, received_order, unnest(cases) as c
			from target_records
		) raw_c
		qualify row_number() over(partition by raw_c.experiment_id, raw_c.c.id order by raw_c.received_order desc) = 1
	),
	result_rollups as materialized (
		select r.experiment_id,
		       r.id as result_id,
		       r.case_id,
		       ` + fmt.Sprintf(isResultErrorSQL, "r", "r", "r") + ` as is_error,
		       ` + effectivePassedExprSQL("r", "rpg") + ` as effective_passed,
		       rpg.score as primary_score,
		       r.start_time,
		       r.end_time,
		       r.duration,
		       r.input_tokens,
		       r.output_tokens,
		       ` + effectiveTotalTokensExprSQL("r") + ` as effective_total_tokens,
		       r.cost,
		       nullif(trim(r.cost_currency), '') as cost_currency
		from exp_results r
		left join result_primary_grades rpg
		  on rpg.experiment_id = r.experiment_id and rpg.result_id = r.id
	),
	result_totals as (
		select experiment_id,
		       count(*) as result_count,
		       count(*) filter (where effective_passed is not null and not is_error) as graded_result_count,
		       count(*) filter (where effective_passed is null and not is_error) as ungraded_result_count,
		       count(*) filter (where is_error) as error_result_count,
		       coalesce(bool_or(is_error), false) as any_result_error,
		       coalesce(bool_or(effective_passed is not null), false) as any_result_pass_rule,
		       min(start_time) as min_start_time,
		       max(end_time) as max_end_time,
		       sum(duration) as sum_duration,
		       sum(input_tokens) as sum_input_tokens,
		       sum(output_tokens) as sum_output_tokens,
		       sum(effective_total_tokens) as sum_total_tokens,
		       sum(cost) as sum_cost,
		       count(distinct cost_currency) as currency_count,
		       case when count(distinct cost_currency) = 1 then min(cost_currency) else null end as single_currency
		from result_rollups
		group by experiment_id
	),
	case_rollups as (
		select c.experiment_id,
		       c.id as case_id,
		       count(rr.result_id) as res_count,
		       coalesce(bool_or(rr.is_error), false) as case_has_error,
		       count(*) filter (where rr.effective_passed is true and not rr.is_error) as res_passed_count,
		       count(*) filter (where rr.effective_passed is false or rr.is_error) as res_failed_count,
		       count(*) filter (where rr.is_error) as res_error_count,
		       count(*) filter (where rr.result_id is not null and rr.effective_passed is null and not rr.is_error) as res_ungraded_count,
		       avg(rr.primary_score) as case_mean_score
		from exp_cases c
		left join result_rollups rr
		  on rr.experiment_id = c.experiment_id and rr.case_id = c.id
		group by c.experiment_id, c.id
	),
	case_totals as (
		select experiment_id,
		       count(*) as case_count,
		       count(*) filter (where res_count = 0) as unrun_cases,
		       count(*) filter (where res_count > 0 and (res_passed_count + res_failed_count) > 0) as evaluated_case_count,
		       count(*) filter (where res_count > 0 and (res_passed_count + res_failed_count) = 0) as ungraded_cases,
		       min(res_count) filter (where res_count > 0) as min_repeats,
		       max(res_count) filter (where res_count > 0) as max_repeats,
		       count(*) filter (where res_count > 0 and res_passed_count = res_count and res_error_count = 0) as passed_cases,
		       count(*) filter (where res_count > 0 and res_passed_count >= 1) as passed_any_cases,
		       count(*) filter (where res_count > 0 and res_passed_count = 0 and res_failed_count > 0) as failed_cases,
		       count(*) filter (where case_has_error) as error_cases,
		       avg(case when res_count > 0 and (res_passed_count + res_failed_count) > 0
		                then res_passed_count::double / res_count::double
		                else null::double end) as pass_at_1_mean,
		       avg(case_mean_score) as mean_primary_score
		from case_rollups
		group by experiment_id
	),
	step_totals as (
		select s.experiment_id,
		       count(*) filter (where lower(coalesce(s.kind, '')) = 'tool') as tool_call_count,
		       coalesce(bool_or(
		           lower(coalesce(s.kind, '')) = 'tool' and ` + fmt.Sprintf(isStepErrorSQL, "s", "s", "s") + `
		       ), false) as has_tool_error
		from eval_step_rows s
		join target_experiments te on te.id = s.experiment_id
		group by s.experiment_id
	),
	summary_grades_agg as (
		select sg.experiment_id,
		       ` + func() string {
		if arrow {
			return "list(" + summaryGradeItem + " order by sg.grade_ord)"
		}
		return "to_json(list(" + summaryGradeItem + " order by sg.grade_ord))"
	}() + ` as items
		from exp_summary_grades sg
		group by sg.experiment_id
	),
	exp_local_tags as (
		select t.scope_key as experiment_id,
		       list(t.tag order by t.tag asc) as tags
		from eval_tags t
		join target_experiments te on te.id::varchar = t.scope_key
		where t.scope_kind = 'experiment'
		  and t.evaluation = ''
		group by t.scope_key
	),
	exp_local_notes as (
		select n.scope_key as experiment_id,
		       n.note
		from eval_notes n
		join target_experiments te on te.id::varchar = n.scope_key
		where n.scope_kind = 'experiment'
		  and n.evaluation = ''
	),
	annotated_case_keys as (
		select evaluation, scope_key from eval_tags where scope_kind = 'case'
		union
		select evaluation, scope_key from eval_notes where scope_kind = 'case'
	),
	exp_tagged_cases as (
		select ec.experiment_id,
		       count(distinct ec.compare_key)::bigint as tagged_case_count
		from exp_cases ec
		join target_experiments te on te.id = ec.experiment_id
		join annotated_case_keys ack
		  on ack.evaluation = trim(te.evaluation)
		 and ack.scope_key = ec.compare_key
		group by ec.experiment_id
	),
	assembled as (
		select te.id::varchar as id,
		       te.evaluation as evaluation,
		       te.name as name,
		       te.source as source,
		       te.source_eval_id as source_eval_id,
		       te.source_path as source_path,
		       te.model as model,
		       te.agent as agent,
		       te.prompt_variant as prompt_variant,
		       te.reasoning_effort as reasoning_effort,
		       te.observed_timestamp as observed_timestamp,
		       coalesce(te.start_time, rt.min_start_time) as start_time,
		       coalesce(te.end_time, rt.max_end_time) as end_time,
		       coalesce(te.start_time, rt.min_start_time, te.observed_timestamp) as effective_time,
		       case
		           when te.duration is not null then te.duration::hugeint
		           else rt.sum_duration
		       end as duration,
		       te.duration::hugeint as stored_duration,
		       rt.sum_duration as computed_duration,
		       ` + durationSourceExprSQL("te.duration", "rt.sum_duration") + ` as duration_source,
		       case
		           when te.input_tokens is not null then te.input_tokens::hugeint
		           else rt.sum_input_tokens
		       end as input_tokens,
		       case
		           when te.output_tokens is not null then te.output_tokens::hugeint
		           else rt.sum_output_tokens
		       end as output_tokens,
		       case
		           when te.total_tokens is not null then te.total_tokens::hugeint
		           when te.input_tokens is not null or te.output_tokens is not null
		               then coalesce(te.input_tokens::hugeint, 0::hugeint) + coalesce(te.output_tokens::hugeint, 0::hugeint)
		           else rt.sum_total_tokens
		       end as total_tokens,
		       case
		           when te.cost is not null then te.cost
		           when coalesce(rt.currency_count, 0) <= 1 then rt.sum_cost
		           else null::double
		       end as total_cost,
		       te.cost as stored_cost,
		       case when coalesce(rt.currency_count, 0) <= 1 then rt.sum_cost else null::double end as computed_cost,
		       ` + costSourceExprSQL("te.cost", "rt.currency_count", "rt.sum_cost") + ` as cost_source,
		       coalesce(nullif(trim(te.cost_currency), ''), rt.single_currency) as cost_currency,
		       coalesce(ct.case_count, 0)::bigint as case_count,
		       coalesce(rt.result_count, 0)::bigint as result_count,
		       case
		           when coalesce(ct.case_count, 0) > 0 and coalesce(ct.unrun_cases, 0) = 0 and ct.min_repeats = ct.max_repeats and ct.min_repeats > 1
		               then ct.min_repeats::bigint
		           else null::bigint
		       end as repeat_count,
		       ct.min_repeats::bigint as min_repeats,
		       ct.max_repeats::bigint as max_repeats,
		       coalesce(ct.evaluated_case_count, 0)::bigint as graded_case_count,
		       coalesce(ct.ungraded_cases, 0)::bigint as ungraded_case_count,
		       coalesce(ct.unrun_cases, 0)::bigint as unrun_case_count,
		       coalesce(rt.graded_result_count, 0)::bigint as graded_result_count,
		       coalesce(rt.ungraded_result_count, 0)::bigint as ungraded_result_count,
		       coalesce(rt.error_result_count, 0)::bigint as error_result_count,
		       case
		           when coalesce(ct.case_count, 0) > 0 then coalesce(ct.passed_cases, 0)::bigint
		           when psg.first_passed is true then 1::bigint
		           else 0::bigint
		       end as passed_count,
		       coalesce(ct.passed_any_cases, 0)::bigint as passed_any_cases,
		       case
		           when coalesce(ct.case_count, 0) > 0 then coalesce(ct.failed_cases, 0)::bigint
		           when psg.first_passed is false then 1::bigint
		           else 0::bigint
		       end as failed_count,
		       case
		           when coalesce(ct.case_count, 0) > 0 then coalesce(ct.error_cases, 0)::bigint
		           else 0::bigint
		       end as error_count,
		       case
		           when coalesce(ct.case_count, 0) > 0
		               then coalesce(rt.any_result_pass_rule, false) or coalesce(prg.any_grade_passed_rule, false)
		           else coalesce(psg.any_summary_passed_rule, false)
		       end as has_pass_rule,
		       coalesce(rt.any_result_error, false) as has_error,
		       ct.pass_at_1_mean as pass_at_1_mean,
		       coalesce(prg.metric_name, psg.metric_name) as primary_metric_name,
		       case
		           when prg.metric_name is not null then ct.mean_primary_score
		           else psg.first_score
		       end as primary_metric_mean,
		       coalesce(st.tool_call_count, 0)::bigint as tool_call_count,
		       coalesce(st.has_tool_error, false) as has_tool_error,
		       psg.first_passed as summary_first_passed,
		       sga.items as summary_grades_items,
		       coalesce(elt.tags, []::varchar[]) as local_tags,
		       eln.note as local_note,
		       coalesce(etc.tagged_case_count, 0)::bigint as tagged_case_count
		from target_experiments te
		left join result_totals rt on rt.experiment_id = te.id
		left join case_totals ct on ct.experiment_id = te.id
		left join primary_result_grader prg on prg.experiment_id = te.id
		left join primary_summary_grader psg on psg.experiment_id = te.id
		left join step_totals st on st.experiment_id = te.id
		left join summary_grades_agg sga on sga.experiment_id = te.id
		left join exp_local_tags elt on elt.experiment_id = te.id::varchar
		left join exp_local_notes eln on eln.experiment_id = te.id::varchar
		left join exp_tagged_cases etc on etc.experiment_id = te.id
		where ` + timeWhere + `
	),
	with_pass_rate as (
		select *,
		       ` + repeatScopeExprSQL("case_count", "result_count", "has_pass_rule", "unrun_case_count", "min_repeats", "max_repeats") + ` as repeat_scope,
		       case
		           when has_pass_rule and case_count > 0
		               then passed_count::double / case_count::double
		           when has_pass_rule and case_count = 0
		               then case when summary_first_passed is true then 1.0::double else 0.0::double end
		           else null::double
		       end as pass_rate,
		       ` + passAt1ExprSQL("has_pass_rule", "case_count", "graded_case_count", "pass_at_1_mean", "summary_first_passed") + ` as pass_at_1,
		       ` + passRatioExprSQL("has_pass_rule", "case_count", "graded_case_count", "passed_count", "summary_first_passed") + ` as pass_pow_k,
		       ` + passRatioExprSQL("has_pass_rule", "case_count", "graded_case_count", "passed_any_cases", "summary_first_passed") + ` as pass_at_k
		from assembled
	),
	ordered as materialized (
		select *
		from with_pass_rate
		order by ` + orderSQL + limitClause + `
	),
	matched_case_keys as (
		select distinct trim(te.evaluation) as evaluation,
		       ec.compare_key
		from ordered o
		join target_experiments te on te.id::varchar = o.id
		join exp_cases ec on ec.experiment_id = te.id
	),
	available_local_tags as (
		select tag, count(*)::bigint as count
		from (
			select t.tag
			from eval_tags t
			join ordered o on o.id = t.scope_key
			where t.scope_kind = 'experiment'
			  and t.evaluation = ''
			union all
			select t.tag
			from eval_tags t
			join matched_case_keys mk
			  on mk.evaluation = t.evaluation
			 and mk.compare_key = t.scope_key
			where t.scope_kind = 'case'
		) scoped
		group by tag
		order by count desc, tag asc
	)`

	emptySummaryGradesArrow := `(select coalesce(list(struct_pack(
		id := sg.g.id::varchar,
		sourceGradeID := sg.g.source_grade_id,
		name := coalesce(nullif(trim(sg.g.name), ''), nullif(trim(sg.g.grader), ''), 'score'),
		rawName := sg.g.name,
		grader := sg.g.grader,
		passed := sg.g.passed,
		score := sg.g.score,
		explanation := sg.g.explanation,
		traceId := trace_id_wire(sg.g.trace_id),
		spanId := case when sg.g.span_id is null then null else span_id_wire(sg.g.span_id) end,
		observedTimestamp := sg.g.observed_timestamp,
		extras := sg.g.extras
	)), []) from (select unnest([]::struct(
		id uuid,
		source_grade_id varchar,
		name varchar,
		grader varchar,
		passed boolean,
		score double,
		explanation varchar,
		trace_id uuid,
		span_id ubigint,
		observed_timestamp ubigint,
		extras variant
	)[]) as g) sg where false)`

	if arrow {
		sqlText += `
		select id,
		       evaluation,
		       name,
		       source,
		       source_eval_id as sourceEvalID,
		       source_path as sourcePath,
		       model,
		       agent,
		       prompt_variant as promptVariant,
		       reasoning_effort as reasoningEffort,
		       observed_timestamp as observedTimestamp,
		       start_time as startTime,
		       end_time as endTime,
		       duration,
		       stored_duration as storedDuration,
		       computed_duration as computedDuration,
		       duration_source as durationSource,
		       input_tokens as inputTokens,
		       output_tokens as outputTokens,
		       total_tokens as totalTokens,
		       total_cost as totalCost,
		       stored_cost as storedCost,
		       computed_cost as computedCost,
		       cost_source as costSource,
		       cost_currency as costCurrency,
		       case_count as caseCount,
		       result_count as resultCount,
		       repeat_count as repeatCount,
		       min_repeats as minRepeats,
		       max_repeats as maxRepeats,
		       repeat_scope as repeatScope,
		       passed_count as passedCount,
		       failed_count as failedCount,
		       error_count as errorCount,
		       graded_case_count as gradedCaseCount,
		       ungraded_case_count as ungradedCaseCount,
		       unrun_case_count as unrunCaseCount,
		       graded_result_count as gradedResultCount,
		       ungraded_result_count as ungradedResultCount,
		       error_result_count as errorResultCount,
		       has_pass_rule as hasPassRule,
		       has_error as hasError,
		       pass_rate as passRate,
		       pass_at_1 as passAt1,
		       pass_pow_k as passPowK,
		       pass_at_k as passAtK,
		       primary_metric_name as primaryMetricName,
		       primary_metric_mean as primaryMetricMean,
		       tool_call_count as toolCallCount,
		       has_tool_error as hasToolError,
		       coalesce(summary_grades_items, ` + emptySummaryGradesArrow + `) as summaryGrades,
		       local_tags as localTags,
		       local_note as localNote,
		       tagged_case_count as taggedCaseCount,
		       (select coalesce(list(struct_pack(tag := alt.tag, count := alt.count) order by alt.count desc, alt.tag asc), []::struct(tag varchar, count bigint)[]) from available_local_tags alt) as availableLocalTags
		from ordered
		order by ` + orderSQL
		return sqlText, args, false, nil
	}

	sqlText += `
	select coalesce(to_json(list(json_object(
		'id', id,
		'evaluation', evaluation,
		'name', name,
		'source', source,
		'sourceEvalID', source_eval_id,
		'sourcePath', source_path,
		'model', model,
		'agent', agent,
		'promptVariant', prompt_variant,
		'reasoningEffort', reasoning_effort,
		'observedTimestamp', observed_timestamp::varchar,
		'startTime', start_time::varchar,
		'endTime', end_time::varchar,
		'duration', duration::varchar,
		'storedDuration', stored_duration::varchar,
		'computedDuration', computed_duration::varchar,
		'durationSource', duration_source,
		'inputTokens', input_tokens::varchar,
		'outputTokens', output_tokens::varchar,
		'totalTokens', total_tokens::varchar,
		'totalCost', double_wire_json(total_cost),
		'storedCost', double_wire_json(stored_cost),
		'computedCost', double_wire_json(computed_cost),
		'costSource', cost_source,
		'costCurrency', cost_currency,
		'caseCount', case_count,
		'resultCount', result_count,
		'repeatCount', repeat_count,
		'minRepeats', min_repeats,
		'maxRepeats', max_repeats,
		'repeatScope', repeat_scope,
		'passedCount', passed_count,
		'failedCount', failed_count,
		'errorCount', error_count,
		'gradedCaseCount', graded_case_count,
		'ungradedCaseCount', ungraded_case_count,
		'unrunCaseCount', unrun_case_count,
		'gradedResultCount', graded_result_count,
		'ungradedResultCount', ungraded_result_count,
		'errorResultCount', error_result_count,
		'hasPassRule', has_pass_rule,
		'hasError', has_error,
		'passRate', double_wire_json(pass_rate),
		'passAt1', double_wire_json(pass_at_1),
		'passPowK', double_wire_json(pass_pow_k),
		'passAtK', double_wire_json(pass_at_k),
		'primaryMetricName', primary_metric_name,
		'primaryMetricMean', double_wire_json(primary_metric_mean),
		'toolCallCount', tool_call_count,
		'hasToolError', has_tool_error,
		'summaryGrades', coalesce(summary_grades_items, json('[]')),
		'localTags', coalesce(to_json(local_tags), json('[]')),
		'localNote', local_note,
		'taggedCaseCount', tagged_case_count,
		'availableLocalTags', coalesce((select to_json(list(json_object('tag', alt.tag, 'count', alt.count) order by alt.count desc, alt.tag asc)) from available_local_tags alt), json('[]'))
	) order by ` + orderSQL + `)), json('[]'))::varchar
	from ordered`
	return sqlText, args, false, nil
}

// SearchRunSummariesArrow returns an Arrow IPC batch of matching Evals run summaries.
func SearchRunSummariesArrow(ctx context.Context, db *sql.DB, opts SearchRunSummariesOptions) (*arrowread.Result, error) {
	query, args, empty, err := buildSearchRunSummariesPlan(ctx, db, opts, true)
	if err != nil {
		return nil, err
	}
	if empty {
		// Re-run with an impossible ID predicate so DuckDB supplies the exact typed Arrow schema with 0 rows.
		emptyOpts := opts
		emptyOpts.Criteria = nil
		emptyOpts.Datasets = nil
		emptyOpts.Options.Limit = nil
		schemaQuery, schemaArgs, _, schemaErr := buildSearchRunSummariesPlan(ctx, db, emptyOpts, true)
		if schemaErr != nil {
			return nil, schemaErr
		}
		return arrowread.Read(ctx, db, `select * from (`+schemaQuery+`) where false`, schemaArgs...)
	}
	return arrowread.Read(ctx, db, query, args...)
}

// SearchRunSummariesJSON returns matching Evals run summaries as JSON array bytes.
func SearchRunSummariesJSON(ctx context.Context, db *sql.DB, opts SearchRunSummariesOptions) (json.RawMessage, error) {
	query, args, empty, err := buildSearchRunSummariesPlan(ctx, db, opts, false)
	if err != nil {
		return nil, err
	}
	if empty {
		return json.RawMessage("[]"), nil
	}
	var raw []byte
	if err := db.QueryRowContext(ctx, query, args...).Scan(&raw); err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return json.RawMessage("[]"), nil
	}
	return json.RawMessage(raw), nil
}

func checkRunExists(ctx context.Context, db queryRower, runID string) error {
	var found int
	err := db.QueryRowContext(ctx, `select 1 from eval_records where id = $1::uuid limit 1`, runID).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrRunNotFound
	}
	return err
}

const (
	runViewMatchRecordsCTEs = `run_records as materialized (
		select er.id,
		       er.record_id,
		       er.received_order,
		       row_number() over (order by er.received_order desc) as exp_rev,
		       er.evaluation,
		       er.name,
		       er.source,
		       er.source_eval_id,
		       er.source_path,
		       er.model,
		       er.agent,
		       er.prompt_variant,
		       er.config,
		       er.metadata,
		       er.observed_timestamp,
		       er.start_time,
		       er.end_time,
		       er.duration,
		       er.input_tokens,
		       er.output_tokens,
		       er.total_tokens,
		       er.cost,
		       er.cost_currency,
		       er.trace_id,
		       er.span_id,
		       er.summary_grades,
		       er.cases,
		       er.results,
		       er.grades
		from eval_records er
		where er.id = $1::uuid
	),
	exp_header as materialized (
		select * exclude(record_id, received_order, exp_rev, cases, results, grades)
		from run_records
		where exp_rev = 1
	),`

	runViewMatchSupportCTEs = `exp_match_results as materialized (
		select raw_results.record_id as _record_id,
		       raw_results.r.id,
		       raw_results.r.case_id,
		       raw_results.r.source_result_id,
		       raw_results.r.repeat_index,
		       raw_results.r.ordinal,
		       raw_results.r.status,
		       raw_results.r.error_message,
		       raw_results.r.output,
		       raw_results.r.observed_timestamp,
		       raw_results.r.start_time,
		       raw_results.r.end_time,
		       raw_results.r.duration,
		       raw_results.r.input_tokens,
		       raw_results.r.output_tokens,
		       raw_results.r.total_tokens,
		       raw_results.r.cost,
		       raw_results.r.cost_currency,
		       raw_results.r.trace_id,
		       raw_results.r.span_id,
		       raw_results.r.extras
		from (
			select record_id, received_order, unnest(results) as r
			from run_records
		) raw_results
		qualify row_number() over(partition by raw_results.r.id order by raw_results.received_order desc) = 1
	),
	exp_all_grades as materialized (
		select 'experiment'::varchar as target_kind,
		       null::uuid as result_id,
		       null::uuid as case_id,
		       sg.g.id,
		       sg.g.source_grade_id,
		       sg.g.name,
		       sg.g.grader,
		       sg.g.passed,
		       sg.g.score,
		       sg.g.explanation,
		       sg.g.trace_id,
		       sg.g.span_id,
		       sg.g.observed_timestamp,
		       sg.g.extras
		from (
			select unnest(summary_grades) as g
			from exp_header
		) sg
		union all
		select 'result'::varchar as target_kind,
		       g_rows.g.result_id,
		       g_rows.g.case_id,
		       g_rows.g.id,
		       g_rows.g.source_grade_id,
		       g_rows.g.name,
		       g_rows.g.grader,
		       g_rows.g.passed,
		       g_rows.g.score,
		       g_rows.g.explanation,
		       g_rows.g.trace_id,
		       g_rows.g.span_id,
		       g_rows.g.observed_timestamp,
		       g_rows.g.extras
		from (
			select record_id,
			       unnest(grades) as g
			from run_records
		) g_rows
		join exp_match_results win
		  on win._record_id = g_rows.record_id and win.id = g_rows.g.result_id
	)`
)

func variantScalarTextSQL(valExpr string) string {
	return `case
		when ` + valExpr + ` is null or variant_type(` + valExpr + `) in ('VARIANT_NULL', 'OBJECT', 'ARRAY') then null::varchar
		when variant_type(` + valExpr + `) = 'VARCHAR' then nullif(trim(try_cast(` + valExpr + ` as varchar)), '')
		else nullif(trim(` + valExpr + `::varchar), '')
	end`
}

// wrapWithReasoningEffortSQL wraps a SELECT query exposing metadata and config columns
// and computes reasoning_effort via staged single-reference projections so DuckDB
// parses and optimizes an O(1) AST rather than an exponentially nested CASE tree.
func wrapWithReasoningEffortSQL(innerSQL string, extraExclude ...string) string {
	excludeCols := []string{"m", "c", "m_mgc", "m_meta", "c_mgc", "c_cfg", "c_agents", "c_agent", "c_a0", "c_agent_kw", "c_a0_kw"}
	excludeCols = append(excludeCols, extraExclude...)
	return `select s3.* exclude(` + strings.Join(excludeCols, ", ") + `),
		       list_extract(
		           list_filter(
		               list_transform(
		                   [
		                       case when s3.m is not null then s3.m['reasoning_effort'] else null::variant end,
		                       case when s3.m_mgc is not null and variant_type(s3.m_mgc) = 'OBJECT' then s3.m_mgc['reasoning_effort'] else null::variant end,
		                       case when s3.m_meta is not null and variant_type(s3.m_meta) = 'OBJECT' then s3.m_meta['reasoning_effort'] else null::variant end,
		                       case when s3.c_mgc is not null and variant_type(s3.c_mgc) = 'OBJECT' then s3.c_mgc['reasoning_effort'] else null::variant end,
		                       case when s3.c is not null then s3.c['reasoning_effort'] else null::variant end,
		                       case when s3.c_cfg is not null and variant_type(s3.c_cfg) = 'OBJECT' then s3.c_cfg['reasoning_effort'] else null::variant end,
		                       case when s3.c_a0_kw is not null and variant_type(s3.c_a0_kw) = 'OBJECT' then s3.c_a0_kw['reasoning_effort'] else null::variant end,
		                       case when s3.c_a0 is not null and variant_type(s3.c_a0) = 'OBJECT' then s3.c_a0['reasoning_effort'] else null::variant end,
		                       case when s3.c_agent_kw is not null and variant_type(s3.c_agent_kw) = 'OBJECT' then s3.c_agent_kw['reasoning_effort'] else null::variant end,
		                       case when s3.c_agent is not null and variant_type(s3.c_agent) = 'OBJECT' then s3.c_agent['reasoning_effort'] else null::variant end
		                   ],
		                   lambda v: ` + variantScalarTextSQL("v") + `
		               ),
		               lambda s: s is not null
		           ),
		           1
		       ) as reasoning_effort
		from (
			select s2.*,
			       case when s2.c_a0 is not null and variant_type(s2.c_a0) = 'OBJECT' then s2.c_a0['kwargs'] else null::variant end as c_a0_kw
			from (
				select s1.*,
				       case when s1.c_agents is not null and variant_type(s1.c_agents) = 'ARRAY' then (s1.c_agents::variant[])[1] else null::variant end as c_a0,
				       case when s1.c_agent is not null and variant_type(s1.c_agent) = 'OBJECT' then s1.c_agent['kwargs'] else null::variant end as c_agent_kw
				from (
					select s0.*,
					       case when s0.m is not null then s0.m['model_generate_config'] else null::variant end as m_mgc,
					       case when s0.m is not null then s0.m['metadata'] else null::variant end as m_meta,
					       case when s0.c is not null then s0.c['model_generate_config'] else null::variant end as c_mgc,
					       case when s0.c is not null then s0.c['config'] else null::variant end as c_cfg,
					       case when s0.c is not null then s0.c['agents'] else null::variant end as c_agents,
					       case when s0.c is not null then s0.c['agent'] else null::variant end as c_agent
					from (
						select base.*,
						       case when base.metadata is not null and variant_type(base.metadata) = 'OBJECT' then base.metadata else null::variant end as m,
						       case when base.config is not null and variant_type(base.config) = 'OBJECT' then base.config else null::variant end as c
						from (
							` + innerSQL + `
						) base
					) s0
				) s1
			) s2
		) s3`
}

func firstNonNullVariantTextSQL(candidates []string) string {
	return `list_extract(
		list_filter(
			list_transform([` + strings.Join(candidates, ", ") + `], lambda v: ` + variantScalarTextSQL("v") + `),
			lambda s: s is not null
		),
		1
	)`
}

func variantToArrayOrSingletonSQL(expr string) string {
	return `case
		when ` + expr + ` is null then []::variant[]
		when variant_type(` + expr + `) = 'ARRAY' then ` + expr + `::variant[]
		else [` + expr + `]
	end`
}

func storedFacetsCTEsSQL() string {
	return `case_meta_objects as materialized (
		select case_id,
		       case when c_obj is not null then c_obj['category'] else null::variant end as c_cat,
		       case when c_obj is not null then c_obj['orca_category'] else null::variant end as c_ocat,
		       case when t_obj is not null then t_obj['category'] else null::variant end as t_cat,
		       case when t_obj is not null then t_obj['orca_category'] else null::variant end as t_ocat,
		       case when e_obj is not null then e_obj['category'] else null::variant end as e_cat,
		       case when e_obj is not null then e_obj['orca_category'] else null::variant end as e_ocat,
		       case when c_obj is not null then c_obj['difficulty'] else null::variant end as c_diff,
		       case when t_obj is not null then t_obj['difficulty'] else null::variant end as t_diff,
		       case when e_obj is not null then e_obj['difficulty'] else null::variant end as e_diff,
		       case when c_obj is not null then c_obj['domain'] else null::variant end as c_dom,
		       case when t_obj is not null then t_obj['domain'] else null::variant end as t_dom,
		       case when e_obj is not null then e_obj['domain'] else null::variant end as e_dom,
		       case when c_obj is not null then c_obj['tags'] else null::variant end as c_tags,
		       case when t_obj is not null then t_obj['tags'] else null::variant end as t_tags,
		       case when e_obj is not null then e_obj['tags'] else null::variant end as e_tags
		from (
			select eck.case_id,
			       case when eck.case_metadata is not null and variant_type(eck.case_metadata) = 'OBJECT' then eck.case_metadata else null::variant end as c_obj,
			       case
			           when eck.case_metadata is not null
			            and variant_type(eck.case_metadata) = 'OBJECT'
			            and eck.case_metadata['task_metadata'] is not null
			            and variant_type(eck.case_metadata['task_metadata']) = 'OBJECT'
			               then eck.case_metadata['task_metadata']
			           else null::variant
			       end as t_obj,
			       case when eck.exp_metadata is not null and variant_type(eck.exp_metadata) = 'OBJECT' then eck.exp_metadata else null::variant end as e_obj
			from exp_case_keys eck
		) objs
	),
	case_stored_facet_entries as (
		select distinct case_id, key, value
		from (
			select cmo.case_id,
			       sf.f.key as key,
			       sf.f.value as value
			from case_meta_objects cmo
			cross join unnest([
				struct_pack(key := 'category'::varchar, value := ` + firstNonNullVariantTextSQL([]string{"cmo.c_cat", "cmo.c_ocat", "cmo.t_cat", "cmo.t_ocat", "cmo.e_cat", "cmo.e_ocat"}) + `),
				struct_pack(key := 'difficulty'::varchar, value := ` + firstNonNullVariantTextSQL([]string{"cmo.c_diff", "cmo.t_diff", "cmo.e_diff"}) + `),
				struct_pack(key := 'domain'::varchar, value := ` + firstNonNullVariantTextSQL([]string{"cmo.c_dom", "cmo.t_dom", "cmo.e_dom"}) + `)
			]) as sf(f)
			union all
			select cmo.case_id,
			       'tags'::varchar as key,
			       ` + variantScalarTextSQL("tag_item.val") + ` as value
			from case_meta_objects cmo
			cross join unnest(
				list_concat(
					list_concat(
						` + variantToArrayOrSingletonSQL("cmo.c_tags") + `,
						` + variantToArrayOrSingletonSQL("cmo.t_tags") + `
					),
					` + variantToArrayOrSingletonSQL("cmo.e_tags") + `
				)
			) as tag_item(val)
		) raw_facets
		where value is not null
	),
	stored_facets as (
		select key, value, count(distinct case_id)::bigint as count
		from case_stored_facet_entries
		group by key, value
	)`
}

func buildRunViewSQL(arrow bool, matchCTEs []string, matchPredicate, literalMatchedExpr string) string {
	resultCacheTokens := optionalTokenFromExtrasSQL("r.extras", "cache_tokens", "cached_tokens", "cache_read_tokens")
	resultReasoningTokens := optionalTokenFromExtrasSQL("r.extras", "reasoning_tokens")
	hasMatch := matchPredicate != ""
	matchedExpr := "true"
	caseJoinSQL := ""
	if literalMatchedExpr != "" {
		matchedExpr = literalMatchedExpr
	} else if hasMatch {
		matchedExpr = "(mc.case_id is not null)"
		caseJoinSQL = " left join matched_cases mc on mc.case_id = c.id"
	}

	caseStruct := func(alias string) string {
		if arrow {
			return `struct_pack(
				id := ` + alias + `.id::varchar,
				sourceCaseID := ` + alias + `.source_case_id,
				ordinal := ` + alias + `.ordinal,
				name := ` + alias + `.name,
				hasInput := (` + alias + `.input is not null and variant_type(` + alias + `.input) <> 'VARIANT_NULL'),
				inputPreview := case when ` + alias + `.input is not null and variant_type(` + alias + `.input) <> 'VARIANT_NULL' then native_body_preview(` + alias + `.input) else null::varchar end,
				metadata := ` + alias + `.metadata,
				hasError := coalesce(cr.has_error, false),
				toolCallCount := coalesce(cr.tool_call_count, 0)::bigint,
				hasToolError := coalesce(cr.has_tool_error, false),
				matched := ` + matchedExpr + `,
				compareKey := eck.compare_key,
				localTags := coalesce(clt.tags, []::varchar[]),
				localNote := cln.note
			)`
		}
		return `json_object(
			'id', ` + alias + `.id::varchar,
			'sourceCaseID', ` + alias + `.source_case_id,
			'ordinal', ` + alias + `.ordinal,
			'name', ` + alias + `.name,
			'hasInput', (` + alias + `.input is not null and variant_type(` + alias + `.input) <> 'VARIANT_NULL'),
			'inputPreview', case when ` + alias + `.input is not null and variant_type(` + alias + `.input) <> 'VARIANT_NULL' then native_body_preview(` + alias + `.input) else null::varchar end,
			'metadata', case when ` + alias + `.metadata is null then null else otel_value_json(` + alias + `.metadata) end,
			'hasError', coalesce(cr.has_error, false),
			'toolCallCount', coalesce(cr.tool_call_count, 0)::bigint,
			'hasToolError', coalesce(cr.has_tool_error, false),
			'matched', ` + matchedExpr + `,
			'compareKey', eck.compare_key,
			'localTags', coalesce(to_json(clt.tags), json('[]')),
			'localNote', cln.note
		)`
	}

	resultStruct := func(alias string) string {
		if arrow {
			return `struct_pack(
				id := ` + alias + `.id::varchar,
				caseID := ` + alias + `.case_id::varchar,
				sourceResultID := ` + alias + `.source_result_id,
				repeatIndex := ` + alias + `.repeat_index,
				ordinal := ` + alias + `.ordinal,
				status := ` + alias + `.status,
				hasError := ` + alias + `.is_error,
				errorMessage := ` + alias + `.error_message,
				observedTimestamp := ` + alias + `.observed_timestamp,
				startTime := ` + alias + `.start_time,
				endTime := ` + alias + `.end_time,
				duration := ` + alias + `.duration,
				inputTokens := ` + alias + `.input_tokens,
				outputTokens := ` + alias + `.output_tokens,
				cacheTokens := ` + alias + `.cache_tokens,
				reasoningTokens := ` + alias + `.reasoning_tokens,
				totalTokens := ` + alias + `.effective_total_tokens,
				cost := ` + alias + `.cost,
				costCurrency := ` + alias + `.cost_currency,
				traceId := ` + alias + `.trace_id,
				spanId := ` + alias + `.span_id,
				stepCount := coalesce(sr.step_count, 0)::bigint,
				toolCallCount := coalesce(sr.tool_call_count, 0)::bigint,
				hasToolError := coalesce(sr.has_tool_error, false),
				turnCount := coalesce(sr.turn_count, 0)::bigint,
				turnMask := coalesce(sr.turn_mask, '')
			)`
		}
		return `json_object(
			'id', ` + alias + `.id::varchar,
			'caseID', ` + alias + `.case_id::varchar,
			'sourceResultID', ` + alias + `.source_result_id,
			'repeatIndex', ` + alias + `.repeat_index,
			'ordinal', ` + alias + `.ordinal,
			'status', ` + alias + `.status,
			'hasError', ` + alias + `.is_error,
			'errorMessage', ` + alias + `.error_message,
			'observedTimestamp', ` + alias + `.observed_timestamp::varchar,
			'startTime', ` + alias + `.start_time::varchar,
			'endTime', ` + alias + `.end_time::varchar,
			'duration', ` + alias + `.duration::varchar,
			'inputTokens', ` + alias + `.input_tokens::varchar,
			'outputTokens', ` + alias + `.output_tokens::varchar,
			'cacheTokens', ` + alias + `.cache_tokens::varchar,
			'reasoningTokens', ` + alias + `.reasoning_tokens::varchar,
			'totalTokens', ` + alias + `.effective_total_tokens::varchar,
			'cost', double_wire_json(` + alias + `.cost),
			'costCurrency', ` + alias + `.cost_currency,
			'traceId', ` + alias + `.trace_id,
			'spanId', ` + alias + `.span_id,
			'stepCount', coalesce(sr.step_count, 0)::bigint,
			'toolCallCount', coalesce(sr.tool_call_count, 0)::bigint,
			'hasToolError', coalesce(sr.has_tool_error, false),
			'turnCount', coalesce(sr.turn_count, 0)::bigint,
			'turnMask', coalesce(sr.turn_mask, '')
		)`
	}

	gradeStruct := func(alias string) string {
		if arrow {
			return `struct_pack(
				id := ` + alias + `.id::varchar,
				resultID := ` + alias + `.result_id::varchar,
				caseID := ` + alias + `.case_id::varchar,
				sourceGradeID := ` + alias + `.source_grade_id,
				name := ` + alias + `.metric_name,
				rawName := ` + alias + `.raw_name,
				grader := ` + alias + `.grader,
				score := ` + alias + `.score,
				passed := ` + alias + `.passed
			)`
		}
		return `json_object(
			'id', ` + alias + `.id::varchar,
			'resultID', ` + alias + `.result_id::varchar,
			'caseID', ` + alias + `.case_id::varchar,
			'sourceGradeID', ` + alias + `.source_grade_id,
			'name', ` + alias + `.metric_name,
			'rawName', ` + alias + `.raw_name,
			'grader', ` + alias + `.grader,
			'score', double_wire_json(` + alias + `.score),
			'passed', ` + alias + `.passed
		)`
	}

	stepStruct := func(alias string) string {
		if arrow {
			return `struct_pack(
				id := ` + alias + `.id::varchar,
				resultID := ` + alias + `.result_id::varchar,
				caseID := ` + alias + `.case_id::varchar,
				ordinal := ` + alias + `.ordinal,
				parentStepID := ` + alias + `.parent_step_id,
				turnStepID := ` + alias + `.turn_step_id,
				kind := ` + alias + `.kind,
				name := ` + alias + `.name,
				status := ` + alias + `.status,
				hasError := ` + alias + `.has_error,
				duration := ` + alias + `.duration,
				totalTokens := ` + alias + `.effective_total_tokens,
				cost := ` + alias + `.cost,
				costCurrency := ` + alias + `.cost_currency,
				toolCallCount := ` + alias + `.tool_call_count
			)`
		}
		return `json_object(
			'id', ` + alias + `.id::varchar,
			'resultID', ` + alias + `.result_id::varchar,
			'caseID', ` + alias + `.case_id::varchar,
			'ordinal', ` + alias + `.ordinal,
			'parentStepID', ` + alias + `.parent_step_id,
			'turnStepID', ` + alias + `.turn_step_id,
			'kind', ` + alias + `.kind,
			'name', ` + alias + `.name,
			'status', ` + alias + `.status,
			'hasError', ` + alias + `.has_error,
			'duration', ` + alias + `.duration::varchar,
			'totalTokens', ` + alias + `.effective_total_tokens::varchar,
			'cost', double_wire_json(` + alias + `.cost),
			'costCurrency', ` + alias + `.cost_currency,
			'toolCallCount', ` + alias + `.tool_call_count
		)`
	}

	summaryGradeItem := `struct_pack(
		id := sg.g.id::varchar,
		sourceGradeID := sg.g.source_grade_id,
		name := sg.metric_name,
		rawName := sg.g.name,
		grader := sg.g.grader,
		passed := sg.g.passed,
		score := sg.g.score,
		explanation := sg.g.explanation,
		traceId := trace_id_wire(sg.g.trace_id),
		spanId := case when sg.g.span_id is null then null else span_id_wire(sg.g.span_id) end,
		observedTimestamp := sg.g.observed_timestamp,
		extras := sg.g.extras
	)`
	if !arrow {
		summaryGradeItem = `json_object(
			'id', sg.g.id::varchar,
			'sourceGradeID', sg.g.source_grade_id,
			'name', sg.metric_name,
			'rawName', sg.g.name,
			'grader', sg.g.grader,
			'passed', sg.g.passed,
			'score', double_wire_json(sg.g.score),
			'explanation', sg.g.explanation,
			'traceId', trace_id_wire(sg.g.trace_id),
			'spanId', case when sg.g.span_id is null then null else span_id_wire(sg.g.span_id) end,
			'observedTimestamp', sg.g.observed_timestamp::varchar,
			'extras', case when sg.g.extras is null then null else otel_value_json(sg.g.extras) end
		)`
	}

	inlineMatch := hasMatch && literalMatchedExpr == ""
	caseTargetCol := ""
	runRecordsCasesExpr := `list_transform(er.cases, lambda c: struct_pack(
			           id := c.id,
			           source_case_id := c.source_case_id,
			           ordinal := c.ordinal,
			           name := c.name,
			           input := c.input,
			           metadata := c.metadata
			       )) as cases`
	runRecordsResultsExpr := `list_transform(er.results, lambda r: struct_pack(
			           id := r.id,
			           case_id := r.case_id,
			           source_result_id := r.source_result_id,
			           repeat_index := r.repeat_index,
			           ordinal := r.ordinal,
			           status := r.status,
			           error_message := r.error_message,
			           observed_timestamp := r.observed_timestamp,
			           start_time := r.start_time,
			           end_time := r.end_time,
			           duration := r.duration,
			           input_tokens := r.input_tokens,
			           output_tokens := r.output_tokens,
			           total_tokens := r.total_tokens,
			           cost := r.cost,
			           cost_currency := r.cost_currency,
			           trace_id := r.trace_id,
			           span_id := r.span_id,
			           extras := r.extras
			       )) as results`
	runRecordsGradesExpr := `list_transform(er.grades, lambda g: struct_pack(
			           id := g.id,
			           result_id := g.result_id,
			           case_id := g.case_id,
			           source_grade_id := g.source_grade_id,
			           name := g.name,
			           grader := g.grader,
			           passed := g.passed,
			           score := g.score
			       )) as grades`
	headerExcludeCols := []string{"config"}
	if inlineMatch {
		caseTargetCol = `
		       c.target,`
		runRecordsCasesExpr = `er.cases`
		runRecordsResultsExpr = `er.results`
		runRecordsGradesExpr = `er.grades`
		headerExcludeCols = nil
	}

	expHeaderInnerSQL := `select rr.id,
		       rr.evaluation,
		       rr.name,
		       rr.source,
		       rr.source_eval_id,
		       rr.source_path,
		       rr.model,
		       rr.agent,
		       rr.prompt_variant,
		       rr.config,
		       rr.metadata,
		       rr.observed_timestamp,
		       rr.start_time,
		       rr.end_time,
		       rr.duration,
		       rr.input_tokens,
		       rr.output_tokens,
		       rr.total_tokens,
		       rr.cost,
		       rr.cost_currency,
		       rr.trace_id,
		       rr.span_id,
		       rr.summary_grades
		from run_records rr
		where rr.exp_rev = 1`

	sqlText := `with recursive run_records as materialized (
		select id,
		       record_id,
		       received_order,
		       exp_rev,
		       evaluation,
		       name,
		       source,
		       source_eval_id,
		       source_path,
		       model,
		       agent,
		       prompt_variant,
		       case when exp_rev = 1 then config else null::variant end as config,
		       case when exp_rev = 1 then metadata else null::variant end as metadata,
		       observed_timestamp,
		       start_time,
		       end_time,
		       duration,
		       input_tokens,
		       output_tokens,
		       total_tokens,
		       cost,
		       cost_currency,
		       trace_id,
		       span_id,
		       case when exp_rev = 1 then summary_grades else null end as summary_grades,
		       cases,
		       results,
		       grades
		from (
			select er.id,
			       er.record_id,
			       er.received_order,
			       row_number() over (order by er.received_order desc) as exp_rev,
			       er.evaluation,
			       er.name,
			       er.source,
			       er.source_eval_id,
			       er.source_path,
			       er.model,
			       er.agent,
			       er.prompt_variant,
			       er.config,
			       er.metadata,
			       er.observed_timestamp,
			       er.start_time,
			       er.end_time,
			       er.duration,
			       er.input_tokens,
			       er.output_tokens,
			       er.total_tokens,
			       er.cost,
			       er.cost_currency,
			       er.trace_id,
			       er.span_id,
			       er.summary_grades,
			       ` + runRecordsCasesExpr + `,
			       ` + runRecordsResultsExpr + `,
			       ` + runRecordsGradesExpr + `
			from eval_records er
			where er.id = $1::uuid
		) ranked
	),
	exp_header as materialized (
		` + wrapWithReasoningEffortSQL(expHeaderInnerSQL, headerExcludeCols...) + `
	),
	exp_cases as materialized (
		select c.id,
		       c.source_case_id,
		       c.ordinal,
		       c.name,
		       c.input,` + caseTargetCol + `
		       c.metadata
		from (
			select received_order, unnest(cases) as c
			from run_records
		) raw_cases
		qualify row_number() over(partition by c.id order by received_order desc) = 1
	),
	exp_results as materialized (
		select raw_results.record_id,
		       raw_results.received_order,
		       r.id,
		       r.case_id,
		       r.source_result_id,
		       r.repeat_index,
		       r.ordinal,
		       r.status,
		       r.error_message,
		       ` + fmt.Sprintf(isResultErrorSQL, "r", "r", "r") + ` as is_error,
		       r.observed_timestamp,
		       r.start_time,
		       r.end_time,
		       r.duration,
		       r.input_tokens,
		       r.output_tokens,
		       ` + resultCacheTokens + ` as cache_tokens,
		       ` + resultReasoningTokens + ` as reasoning_tokens,
		       case
		           when r.total_tokens is not null then r.total_tokens::hugeint
		           when r.input_tokens is not null or r.output_tokens is not null
		               then coalesce(r.input_tokens::hugeint, 0::hugeint) + coalesce(r.output_tokens::hugeint, 0::hugeint)
		           else null::hugeint
		       end as effective_total_tokens,
		       r.cost,
		       nullif(trim(r.cost_currency), '') as cost_currency,
		       trace_id_wire(r.trace_id) as trace_id,
		       case when r.span_id is null then null else span_id_wire(r.span_id) end as span_id
		from (
			select record_id, received_order, unnest(results) as r
			from run_records
		) raw_results
		qualify row_number() over(partition by r.id order by received_order desc) = 1
	),
	exp_grades as materialized (
		select win.received_order,
		       g_rows.ord as grade_ord,
		       g_rows.g.id,
		       g_rows.g.result_id,
		       g_rows.g.case_id,
		       g_rows.g.source_grade_id,
		       coalesce(nullif(trim(g_rows.g.name), ''), nullif(trim(g_rows.g.grader), ''), 'score') as metric_name,
		       g_rows.g.name as raw_name,
		       g_rows.g.grader,
		       g_rows.g.passed,
		       g_rows.g.score
		from (
			select record_id,
			       unnest(grades) as g,
			       generate_subscripts(grades, 1) as ord
			from run_records
		) g_rows
		join exp_results win
		  on win.record_id = g_rows.record_id and win.id = g_rows.g.result_id
	),
	rollup_raw_steps as materialized (
		select s.experiment_id,
		       s.result_id,
		       s.id,
		       s.step_order,
		       s.ordinal,
		       s.source_step_id,
		       s.parent_step_id,
		       s.turn_step_id,
		       s.kind,
		       ` + fmt.Sprintf(isStepErrorSQL, "s", "s", "s") + ` as has_error
		from eval_step_rows s
		where s.experiment_id = $1::uuid
	),
	` + stepResolutionCTEsSQL("rollup_raw_steps", "rollup_") + `,
	` + stepRollupsFromResolvedCTEsSQL("rollup_resolved_steps") + `,
	exp_summary_grades as materialized (
		select sg.ord as grade_ord,
		       sg.g as g,
		       coalesce(nullif(trim(sg.g.name), ''), nullif(trim(sg.g.grader), ''), 'score') as metric_name,
		       sg.g.passed as passed,
		       sg.g.score as score
		from (
			select unnest(summary_grades) as g,
			       generate_subscripts(summary_grades, 1) as ord
			from exp_header
		) sg
	),
	grader_order_rows as materialized (
		select metric_name,
		       row_number() over(order by first_seen) as ord
		from (
			select metric_name,
			       min(struct_pack(r := received_order, o := grade_ord)) as first_seen
			from exp_grades
			group by metric_name
		)
	),
	summary_grader_order_rows as (
		select metric_name,
		       min(grade_ord) as ord
		from exp_summary_grades
		group by metric_name
	),
	primary_result_grader as materialized (
		select metric_name,
		       (select coalesce(bool_or(passed is not null), false) from exp_grades) as any_grade_passed_rule
		from grader_order_rows
		order by ord asc
		limit 1
	),
	primary_summary_grader as (
		select arg_min(metric_name, grade_ord) as metric_name,
		       arg_min(score, grade_ord) as first_score,
		       arg_min(passed, grade_ord) as first_passed,
		       coalesce(bool_or(passed is not null), false) as any_summary_passed_rule
		from exp_summary_grades
	),
	result_primary_grades as (
		select g.result_id, g.passed, g.score
		from exp_grades g
		join primary_result_grader prg on prg.metric_name = g.metric_name
		qualify row_number() over(partition by g.result_id order by g.grade_ord asc) = 1
	),
	result_rollups as materialized (
		select r.id as result_id,
		       r.case_id,
		       r.is_error,
		       ` + effectivePassedExprSQL("r", "rpg") + ` as effective_passed,
		       rpg.score as primary_score,
		       r.start_time,
		       r.end_time,
		       r.duration,
		       r.input_tokens,
		       r.output_tokens,
		       r.effective_total_tokens,
		       r.cost,
		       r.cost_currency
		from exp_results r
		left join result_primary_grades rpg on rpg.result_id = r.id
	),
	result_totals as (
		select count(*) as result_count,
		       count(*) filter (where effective_passed is not null and not is_error) as graded_result_count,
		       count(*) filter (where effective_passed is null and not is_error) as ungraded_result_count,
		       count(*) filter (where is_error) as error_result_count,
		       coalesce(bool_or(is_error), false) as any_result_error,
		       coalesce(bool_or(effective_passed is not null), false) as any_result_pass_rule,
		       min(start_time) as min_start_time,
		       max(end_time) as max_end_time,
		       sum(duration) as sum_duration,
		       sum(input_tokens) as sum_input_tokens,
		       sum(output_tokens) as sum_output_tokens,
		       sum(effective_total_tokens) as sum_total_tokens,
		       sum(cost) as sum_cost,
		       count(distinct cost_currency) as currency_count,
		       case when count(distinct cost_currency) = 1 then min(cost_currency) else null end as single_currency
		from result_rollups
	),
	case_rollups as materialized (
		select c.id as case_id,
		       count(rr.result_id) as res_count,
		       coalesce(bool_or(rr.is_error), false) as has_error,
		       coalesce(sum(coalesce(sr.tool_call_count, 0)), 0)::bigint as tool_call_count,
		       coalesce(bool_or(coalesce(sr.has_tool_error, false)), false) as has_tool_error,
		       count(*) filter (where rr.effective_passed is true and not rr.is_error) as res_passed_count,
		       count(*) filter (where rr.effective_passed is false or rr.is_error) as res_failed_count,
		       count(*) filter (where rr.is_error) as res_error_count,
		       count(*) filter (where rr.result_id is not null and rr.effective_passed is null and not rr.is_error) as res_ungraded_count,
		       avg(rr.primary_score) as case_mean_score
		from exp_cases c
		left join result_rollups rr on rr.case_id = c.id
		left join step_rollups_by_result sr on sr.result_id = rr.result_id
		group by c.id
	),
	case_totals as (
		select count(*) as case_count,
		       count(*) filter (where res_count = 0) as unrun_cases,
		       count(*) filter (where res_count > 0 and (res_passed_count + res_failed_count) > 0) as evaluated_case_count,
		       count(*) filter (where res_count > 0 and (res_passed_count + res_failed_count) = 0) as ungraded_cases,
		       min(res_count) filter (where res_count > 0) as min_repeats,
		       max(res_count) filter (where res_count > 0) as max_repeats,
		       count(*) filter (where res_count > 0 and res_passed_count = res_count and res_error_count = 0) as passed_cases,
		       count(*) filter (where res_count > 0 and res_passed_count >= 1) as passed_any_cases,
		       count(*) filter (where res_count > 0 and res_passed_count = 0 and res_failed_count > 0) as failed_cases,
		       count(*) filter (where has_error) as error_cases,
		       avg(case when res_count > 0 and (res_passed_count + res_failed_count) > 0
		                then res_passed_count::double / res_count::double
		                else null::double end) as pass_at_1_mean,
		       avg(case_mean_score) as mean_primary_score
		from case_rollups
	),
	step_totals as (
		select coalesce(sum(sr.tool_call_count), 0)::bigint as tool_call_count,
		       coalesce(bool_or(sr.has_tool_error), false) as has_tool_error
		from exp_results r
		join step_rollups_by_result sr on sr.result_id = r.id
	),
	exp_case_keys as materialized (
		select c.id as case_id,
		       coalesce(nullif(trim(c.source_case_id), ''), c.id::varchar) as compare_key,
		       trim(eh.evaluation) as evaluation,
		       c.metadata as case_metadata,
		       eh.metadata as exp_metadata
		from exp_cases c
		cross join exp_header eh
	),
	case_local_tags as (
		select eck.case_id,
		       list(t.tag order by t.tag asc) as tags
		from exp_case_keys eck
		join eval_tags t
		  on t.scope_kind = 'case'
		 and t.evaluation = eck.evaluation
		 and t.scope_key = eck.compare_key
		group by eck.case_id
	),
	case_local_notes as (
		select eck.case_id,
		       n.note
		from exp_case_keys eck
		join eval_notes n
		  on n.scope_kind = 'case'
		 and n.evaluation = eck.evaluation
		 and n.scope_key = eck.compare_key
	),
	annotated_case_keys as (
		select evaluation, scope_key from eval_tags where scope_kind = 'case'
		union
		select evaluation, scope_key from eval_notes where scope_kind = 'case'
	),
	run_tagged_case_count as (
		select count(distinct eck.compare_key)::bigint as tagged_case_count
		from exp_case_keys eck
		join annotated_case_keys ack
		  on ack.evaluation = eck.evaluation
		 and ack.scope_key = eck.compare_key
	),
	local_tag_facets as (
		select t.tag,
		       count(distinct eck.case_id)::bigint as count
		from exp_case_keys eck
		join eval_tags t
		  on t.scope_kind = 'case'
		 and t.evaluation = eck.evaluation
		 and t.scope_key = eck.compare_key
		group by t.tag
	),
	run_available_local_tags as (
		select tag, count(*)::bigint as count
		from (
			select t.tag
			from eval_tags t
			where t.scope_kind = 'experiment'
			  and t.evaluation = ''
			  and t.scope_key = $1::uuid::varchar
			union all
			select t.tag
			from eval_tags t
			join (select distinct evaluation, compare_key from exp_case_keys) ck
			  on ck.evaluation = t.evaluation
			 and ck.compare_key = t.scope_key
			where t.scope_kind = 'case'
		) scoped
		group by tag
	),
	` + storedFacetsCTEsSQL() + `,
	other_records as materialized (
		select er.id,
		       er.received_order,
		       er.evaluation,
		       row_number() over (partition by er.id order by er.received_order desc) as exp_rev,
		       list_transform(er.cases, lambda c: struct_pack(
		           id := c.id,
		           source_case_id := c.source_case_id
		       )) as cases
		from eval_records er
		where er.id <> $1::uuid
	),
	other_exps as materialized (
		select id, evaluation
		from other_records
		where exp_rev = 1
	),
	other_cases as materialized (
		select raw_c.experiment_id,
		       raw_c.c.id as case_id,
		       nullif(trim(raw_c.c.source_case_id), '') as source_key
		from (
			select id as experiment_id, received_order, unnest(cases) as c
			from other_records
		) raw_c
		qualify row_number() over(partition by raw_c.experiment_id, raw_c.c.id order by raw_c.received_order desc) = 1
	),
	comparable_runs as materialized (
		select id
		from (
			select oc.experiment_id::varchar as id
			from other_cases oc
			join (select distinct id as case_id from exp_cases) bc
			  on bc.case_id = oc.case_id
			union
			select oc.experiment_id::varchar as id
			from other_cases oc
			join other_exps oe on oe.id = oc.experiment_id
			join (
				select distinct nullif(trim(c.source_case_id), '') as source_key,
				       eh.evaluation
				from exp_cases c
				cross join exp_header eh
				where nullif(trim(c.source_case_id), '') is not null
			) bs
			  on bs.source_key = oc.source_key
			where bs.evaluation = oe.evaluation
			   or trim(bs.evaluation) = ''
			   or trim(oe.evaluation) = ''
		) matched_runs
		order by id asc
	),
	header_summary as (
		select te.id::varchar as id,
		       te.evaluation,
		       te.name,
		       te.source,
		       te.source_eval_id,
		       te.source_path,
		       te.model,
		       te.agent,
		       te.prompt_variant,
		       te.reasoning_effort,
		       trace_id_wire(te.trace_id) as trace_id,
		       case when te.span_id is null then null else span_id_wire(te.span_id) end as span_id,
		       te.observed_timestamp,
		       coalesce(te.start_time, rt.min_start_time) as start_time,
		       coalesce(te.end_time, rt.max_end_time) as end_time,
		       case when te.duration is not null then te.duration::hugeint else rt.sum_duration end as duration,
		       te.duration::hugeint as stored_duration,
		       rt.sum_duration as computed_duration,
		       ` + durationSourceExprSQL("te.duration", "rt.sum_duration") + ` as duration_source,
		       case when te.input_tokens is not null then te.input_tokens::hugeint else rt.sum_input_tokens end as input_tokens,
		       case when te.output_tokens is not null then te.output_tokens::hugeint else rt.sum_output_tokens end as output_tokens,
		       case
		           when te.total_tokens is not null then te.total_tokens::hugeint
		           when te.input_tokens is not null or te.output_tokens is not null
		               then coalesce(te.input_tokens::hugeint, 0::hugeint) + coalesce(te.output_tokens::hugeint, 0::hugeint)
		           else rt.sum_total_tokens
		       end as total_tokens,
		       case when te.cost is not null then te.cost when coalesce(rt.currency_count, 0) <= 1 then rt.sum_cost else null::double end as total_cost,
		       te.cost as stored_cost,
		       case when coalesce(rt.currency_count, 0) <= 1 then rt.sum_cost else null::double end as computed_cost,
		       ` + costSourceExprSQL("te.cost", "rt.currency_count", "rt.sum_cost") + ` as cost_source,
		       coalesce(nullif(trim(te.cost_currency), ''), rt.single_currency) as cost_currency,
		       coalesce(ct.case_count, 0)::bigint as case_count,
		       coalesce(rt.result_count, 0)::bigint as result_count,
		       case when coalesce(ct.case_count, 0) > 0 and coalesce(ct.unrun_cases, 0) = 0 and ct.min_repeats = ct.max_repeats and ct.min_repeats > 1 then ct.min_repeats::bigint else null::bigint end as repeat_count,
		       ct.min_repeats::bigint as min_repeats,
		       ct.max_repeats::bigint as max_repeats,
		       coalesce(ct.evaluated_case_count, 0)::bigint as graded_case_count,
		       coalesce(ct.ungraded_cases, 0)::bigint as ungraded_case_count,
		       coalesce(ct.unrun_cases, 0)::bigint as unrun_case_count,
		       coalesce(rt.graded_result_count, 0)::bigint as graded_result_count,
		       coalesce(rt.ungraded_result_count, 0)::bigint as ungraded_result_count,
		       coalesce(rt.error_result_count, 0)::bigint as error_result_count,
		       case when coalesce(ct.case_count, 0) > 0 then coalesce(ct.passed_cases, 0)::bigint when psg.first_passed is true then 1::bigint else 0::bigint end as passed_count,
		       coalesce(ct.passed_any_cases, 0)::bigint as passed_any_cases,
		       case when coalesce(ct.case_count, 0) > 0 then coalesce(ct.failed_cases, 0)::bigint when psg.first_passed is false then 1::bigint else 0::bigint end as failed_count,
		       case when coalesce(ct.case_count, 0) > 0 then coalesce(ct.error_cases, 0)::bigint else 0::bigint end as error_count,
		       case when coalesce(ct.case_count, 0) > 0 then coalesce(rt.any_result_pass_rule, false) or coalesce(prg.any_grade_passed_rule, false) else coalesce(psg.any_summary_passed_rule, false) end as has_pass_rule,
		       coalesce(rt.any_result_error, false) as has_error,
		       ct.pass_at_1_mean as pass_at_1_mean,
		       coalesce(prg.metric_name, psg.metric_name) as primary_metric_name,
		       case when prg.metric_name is not null then ct.mean_primary_score else psg.first_score end as primary_metric_mean,
		       coalesce(st.tool_call_count, 0)::bigint as tool_call_count,
		       coalesce(st.has_tool_error, false) as has_tool_error,
		       psg.first_passed as summary_first_passed
		from exp_header te
		cross join result_totals rt
		cross join case_totals ct
		cross join primary_summary_grader psg
		cross join step_totals st
		left join primary_result_grader prg on true
	)`

	if hasMatch && literalMatchedExpr == "" {
		sqlText += ",\n\t" + runViewMatchSupportCTEs
		if len(matchCTEs) > 0 {
			sqlText += ",\n\t" + strings.Join(matchCTEs, ",\n\t")
		}
		sqlText += `,
	matched_cases as materialized (
		select c.id as case_id
		from exp_header e
		cross join exp_cases c
		where (` + matchPredicate + `)
	)`
	}

	if arrow {
		return sqlText + `
		select struct_pack(
			id := h.id,
			evaluation := h.evaluation,
			name := h.name,
			source := h.source,
			sourceEvalID := h.source_eval_id,
			sourcePath := h.source_path,
			model := h.model,
			agent := h.agent,
			promptVariant := h.prompt_variant,
			reasoningEffort := h.reasoning_effort,
			traceId := h.trace_id,
			spanId := h.span_id,
			observedTimestamp := h.observed_timestamp,
			startTime := h.start_time,
			endTime := h.end_time,
			duration := h.duration,
			storedDuration := h.stored_duration,
			computedDuration := h.computed_duration,
			durationSource := h.duration_source,
			inputTokens := h.input_tokens,
			outputTokens := h.output_tokens,
			totalTokens := h.total_tokens,
			totalCost := h.total_cost,
			storedCost := h.stored_cost,
			computedCost := h.computed_cost,
			costSource := h.cost_source,
			costCurrency := h.cost_currency,
			caseCount := h.case_count,
			resultCount := h.result_count,
			repeatCount := h.repeat_count,
			minRepeats := h.min_repeats,
			maxRepeats := h.max_repeats,
			repeatScope := ` + repeatScopeExprSQL("h.case_count", "h.result_count", "h.has_pass_rule", "h.unrun_case_count", "h.min_repeats", "h.max_repeats") + `,
			passedCount := h.passed_count,
			failedCount := h.failed_count,
			errorCount := h.error_count,
			gradedCaseCount := h.graded_case_count,
			ungradedCaseCount := h.ungraded_case_count,
			unrunCaseCount := h.unrun_case_count,
			gradedResultCount := h.graded_result_count,
			ungradedResultCount := h.ungraded_result_count,
			errorResultCount := h.error_result_count,
			hasPassRule := h.has_pass_rule,
			hasError := h.has_error,
			passRate := case
				when h.has_pass_rule and h.case_count > 0 then h.passed_count::double / h.case_count::double
				when h.has_pass_rule and h.case_count = 0 then case when h.summary_first_passed is true then 1.0::double else 0.0::double end
				else null::double
			end,
			passAt1 := ` + passAt1ExprSQL("h.has_pass_rule", "h.case_count", "h.graded_case_count", "h.pass_at_1_mean", "h.summary_first_passed") + `,
			passPowK := ` + passRatioExprSQL("h.has_pass_rule", "h.case_count", "h.graded_case_count", "h.passed_count", "h.summary_first_passed") + `,
			passAtK := ` + passRatioExprSQL("h.has_pass_rule", "h.case_count", "h.graded_case_count", "h.passed_any_cases", "h.summary_first_passed") + `,
			primaryMetricName := h.primary_metric_name,
			primaryMetricMean := h.primary_metric_mean,
			toolCallCount := h.tool_call_count,
			hasToolError := h.has_tool_error,
			summaryGrades := (select coalesce(list(` + summaryGradeItem + ` order by sg.grade_ord), []) from exp_summary_grades sg),
			localTags := coalesce((
				select list(t.tag order by t.tag asc)
				from eval_tags t
				where t.scope_kind = 'experiment'
				  and t.evaluation = ''
				  and t.scope_key = $1::uuid::varchar
			), []::varchar[]),
			localNote := (
				select n.note
				from eval_notes n
				where n.scope_kind = 'experiment'
				  and n.evaluation = ''
				  and n.scope_key = $1::uuid::varchar
				limit 1
			),
			taggedCaseCount := coalesce((select tagged_case_count from run_tagged_case_count), 0::bigint),
			availableLocalTags := (select coalesce(list(struct_pack(tag := alt.tag, count := alt.count) order by alt.count desc, alt.tag asc), []::struct(tag varchar, count bigint)[]) from run_available_local_tags alt)
		) as run,
		(select coalesce(list(id order by id asc), []) from comparable_runs) as comparableRunIDs,
		coalesce(
			(select list(metric_name order by ord asc) from grader_order_rows),
			(select list(metric_name order by ord asc) from summary_grader_order_rows),
			[]::varchar[]
		) as graders,
		(select coalesce(list(` + caseStruct("c") + ` order by c.ordinal asc nulls last, c.source_case_id asc nulls last, c.id::varchar asc), [])
			from exp_cases c
			left join case_rollups cr on cr.case_id = c.id
			left join exp_case_keys eck on eck.case_id = c.id
			left join case_local_tags clt on clt.case_id = c.id
			left join case_local_notes cln on cln.case_id = c.id` + caseJoinSQL + `) as cases,
		(select coalesce(list(` + resultStruct("r") + ` order by r.case_id::varchar asc, r.repeat_index asc nulls first, r.ordinal asc nulls last, r.id::varchar asc), [])
			from exp_results r left join step_rollups_by_result sr on sr.result_id = r.id) as results,
		(select coalesce(list(` + gradeStruct("g") + ` order by g.received_order asc, g.grade_ord asc), [])
			from exp_grades g) as grades,
		(select coalesce(list(` + stepStruct("st") + `), []) from (select
			null::uuid as id,
			null::uuid as result_id,
			null::uuid as case_id,
			null::ubigint as ordinal,
			null::varchar as parent_step_id,
			null::varchar as turn_step_id,
			null::varchar as kind,
			null::varchar as name,
			null::varchar as status,
			null::boolean as has_error,
			null::ubigint as duration,
			null::hugeint as effective_total_tokens,
			null::double as cost,
			null::varchar as cost_currency,
			null::bigint as tool_call_count
		) st where false) as steps,
		(select coalesce(list(struct_pack(key := sf.key, value := sf.value, count := sf.count) order by sf.key asc, sf.count desc, sf.value asc), []::struct(key varchar, value varchar, count bigint)[]) from stored_facets sf) as storedFacets,
		(select coalesce(list(struct_pack(tag := ltf.tag, count := ltf.count) order by ltf.count desc, ltf.tag asc), []::struct(tag varchar, count bigint)[]) from local_tag_facets ltf) as localTagFacets
		from header_summary h`
	}

	return sqlText + `
	select json_object(
		'run', json_object(
			'id', h.id,
			'evaluation', h.evaluation,
			'name', h.name,
			'source', h.source,
			'sourceEvalID', h.source_eval_id,
			'sourcePath', h.source_path,
			'model', h.model,
			'agent', h.agent,
			'promptVariant', h.prompt_variant,
			'reasoningEffort', h.reasoning_effort,
			'traceId', h.trace_id,
			'spanId', h.span_id,
			'observedTimestamp', h.observed_timestamp::varchar,
			'startTime', h.start_time::varchar,
			'endTime', h.end_time::varchar,
			'duration', h.duration::varchar,
			'storedDuration', h.stored_duration::varchar,
			'computedDuration', h.computed_duration::varchar,
			'durationSource', h.duration_source,
			'inputTokens', h.input_tokens::varchar,
			'outputTokens', h.output_tokens::varchar,
			'totalTokens', h.total_tokens::varchar,
			'totalCost', double_wire_json(h.total_cost),
			'storedCost', double_wire_json(h.stored_cost),
			'computedCost', double_wire_json(h.computed_cost),
			'costSource', h.cost_source,
			'costCurrency', h.cost_currency,
			'caseCount', h.case_count,
			'resultCount', h.result_count,
			'repeatCount', h.repeat_count,
			'minRepeats', h.min_repeats,
			'maxRepeats', h.max_repeats,
			'repeatScope', ` + repeatScopeExprSQL("h.case_count", "h.result_count", "h.has_pass_rule", "h.unrun_case_count", "h.min_repeats", "h.max_repeats") + `,
			'passedCount', h.passed_count,
			'failedCount', h.failed_count,
			'errorCount', h.error_count,
			'gradedCaseCount', h.graded_case_count,
			'ungradedCaseCount', h.ungraded_case_count,
			'unrunCaseCount', h.unrun_case_count,
			'gradedResultCount', h.graded_result_count,
			'ungradedResultCount', h.ungraded_result_count,
			'errorResultCount', h.error_result_count,
			'hasPassRule', h.has_pass_rule,
			'hasError', h.has_error,
			'passRate', double_wire_json(case
				when h.has_pass_rule and h.case_count > 0 then h.passed_count::double / h.case_count::double
				when h.has_pass_rule and h.case_count = 0 then case when h.summary_first_passed is true then 1.0::double else 0.0::double end
				else null::double
			end),
			'passAt1', double_wire_json(` + passAt1ExprSQL("h.has_pass_rule", "h.case_count", "h.graded_case_count", "h.pass_at_1_mean", "h.summary_first_passed") + `),
			'passPowK', double_wire_json(` + passRatioExprSQL("h.has_pass_rule", "h.case_count", "h.graded_case_count", "h.passed_count", "h.summary_first_passed") + `),
			'passAtK', double_wire_json(` + passRatioExprSQL("h.has_pass_rule", "h.case_count", "h.graded_case_count", "h.passed_any_cases", "h.summary_first_passed") + `),
			'primaryMetricName', h.primary_metric_name,
			'primaryMetricMean', double_wire_json(h.primary_metric_mean),
			'toolCallCount', h.tool_call_count,
			'hasToolError', h.has_tool_error,
			'summaryGrades', coalesce((select to_json(list(` + summaryGradeItem + ` order by sg.grade_ord)) from exp_summary_grades sg), json('[]')),
			'localTags', coalesce((
				select to_json(list(t.tag order by t.tag asc))
				from eval_tags t
				where t.scope_kind = 'experiment'
				  and t.evaluation = ''
				  and t.scope_key = $1::uuid::varchar
			), json('[]')),
			'localNote', (
				select n.note
				from eval_notes n
				where n.scope_kind = 'experiment'
				  and n.evaluation = ''
				  and n.scope_key = $1::uuid::varchar
				limit 1
			),
			'taggedCaseCount', coalesce((select tagged_case_count from run_tagged_case_count), 0::bigint),
			'availableLocalTags', coalesce((select to_json(list(json_object('tag', alt.tag, 'count', alt.count) order by alt.count desc, alt.tag asc)) from run_available_local_tags alt), json('[]'))
		),
		'comparableRunIDs', coalesce((select to_json(list(id order by id asc)) from comparable_runs), json('[]')),
		'graders', coalesce(
			(select to_json(list(metric_name order by ord asc)) from grader_order_rows),
			(select to_json(list(metric_name order by ord asc)) from summary_grader_order_rows),
			json('[]')
		),
		'cases', coalesce((select to_json(list(` + caseStruct("c") + ` order by c.ordinal asc nulls last, c.source_case_id asc nulls last, c.id::varchar asc))
			from exp_cases c
			left join case_rollups cr on cr.case_id = c.id
			left join exp_case_keys eck on eck.case_id = c.id
			left join case_local_tags clt on clt.case_id = c.id
			left join case_local_notes cln on cln.case_id = c.id` + caseJoinSQL + `), json('[]')),
		'results', coalesce((select to_json(list(` + resultStruct("r") + ` order by r.case_id::varchar asc, r.repeat_index asc nulls first, r.ordinal asc nulls last, r.id::varchar asc))
			from exp_results r left join step_rollups_by_result sr on sr.result_id = r.id), json('[]')),
		'grades', coalesce((select to_json(list(` + gradeStruct("g") + ` order by g.received_order asc, g.grade_ord asc))
			from exp_grades g), json('[]')),
		'steps', json('[]'),
		'storedFacets', coalesce((select to_json(list(json_object('key', sf.key, 'value', sf.value, 'count', sf.count) order by sf.key asc, sf.count desc, sf.value asc)) from stored_facets sf), json('[]')),
		'localTagFacets', coalesce((select to_json(list(json_object('tag', ltf.tag, 'count', ltf.count) order by ltf.count desc, ltf.tag asc)) from local_tag_facets ltf), json('[]'))
	)::varchar
	from header_summary h`
}

func runViewCaseMatchSQL(caseFilterSQL string, matchCTEs []string, matchPredicate string) string {
	sqlText := `with ` + runViewMatchRecordsCTEs + `
	exp_cases as materialized (
		select c.id,
		       c.source_case_id,
		       c.ordinal,
		       c.name,
		       c.input,
		       c.target,
		       c.metadata
		from (
			select received_order, unnest(cases) as c
			from run_records
		) raw_cases
		` + caseFilterSQL + `
		qualify row_number() over(partition by c.id order by received_order desc) = 1
	),
	` + runViewMatchSupportCTEs
	if len(matchCTEs) > 0 {
		sqlText += ",\n\t" + strings.Join(matchCTEs, ",\n\t")
	}
	return sqlText + `
	select c.id::varchar
	from exp_header e
	cross join exp_cases c
	where (` + matchPredicate + `)`
}

func findMatchingRunViewCaseIDs(ctx context.Context, db *sql.DB, canonical string, searchTree *search.QueryNode) ([]string, int, error) {
	if err := checkRunExists(ctx, db, canonical); err != nil {
		return nil, 0, err
	}
	allCaseIDs, err := queryExperimentIDs(ctx, db, `select c.id::varchar
		from (
			select received_order, unnest(cases) as c
			from eval_records
			where id = $1::uuid
		) raw_cases
		qualify row_number() over(partition by c.id order by received_order desc) = 1`, []any{canonical})
	if err != nil {
		return nil, 0, err
	}
	if len(allCaseIDs) == 0 {
		return nil, 0, nil
	}

	opts1 := searchindex.EvalCaseMatchOptions{
		RunIDParam:     "$1::uuid",
		Params:         []search.NamedParam{{Name: "run_id", Value: canonical}},
		GradesTable:    "exp_all_grades",
		CasesTable:     "exp_cases",
		ResultsTable:   "exp_match_results",
		StepVerifyMode: searchindex.StepVerifyScalarOnly,
	}
	ctes1, pred1, args1, err := searchindex.BuildEvalCaseMatchSQL(searchTree, evalSearchResolver(), opts1)
	if err != nil {
		if errors.Is(err, search.ErrInvalidQuery) {
			return nil, 0, fmt.Errorf("%w: %w", ErrInvalidEvalQuery, err)
		}
		return nil, 0, err
	}
	matched, err := queryExperimentIDs(ctx, db, runViewCaseMatchSQL("", ctes1, pred1), args1)
	if err != nil {
		return nil, 0, err
	}
	unmatched := unmatchedExperimentIDs(allCaseIDs, matched)
	if len(unmatched) == 0 {
		return matched, len(allCaseIDs), nil
	}

	if searchindex.CanUseSplitCaseStepVerify(searchTree) {
		opts2 := searchindex.EvalCaseMatchOptions{
			RunIDParam:     "$1::uuid",
			Params:         []search.NamedParam{{Name: "run_id", Value: canonical}, {Name: "case_ids", Value: unmatched}},
			StepVerifyMode: searchindex.StepVerifyPayloadOnly,
		}
		_, pred2, args2, err := searchindex.BuildEvalCaseMatchSQL(searchTree, evalSearchResolver(), opts2)
		if err != nil {
			if errors.Is(err, search.ErrInvalidQuery) {
				return nil, 0, fmt.Errorf("%w: %w", ErrInvalidEvalQuery, err)
			}
			return nil, 0, err
		}
		if pred2 != "false" {
			payloadSQL := `select distinct s.case_id::varchar
				from eval_step_rows s
				join eval_step_payloads st
				  on st.experiment_id = s.experiment_id and st.step_id = s.id
				where s.experiment_id = $1::uuid
				  and s.case_id in (select id from uuid_list($2))
				  and (` + pred2 + `)`
			payloadMatched, pErr := queryExperimentIDs(ctx, db, payloadSQL, args2)
			if pErr != nil {
				return nil, 0, pErr
			}
			matched = append(matched, payloadMatched...)
			unmatched = unmatchedExperimentIDs(unmatched, payloadMatched)
		}
		if len(unmatched) == 0 || !searchindex.QueryHasMultiWordText(searchTree) {
			return matched, len(allCaseIDs), nil
		}
	}

	opts3 := searchindex.EvalCaseMatchOptions{
		RunIDParam:     "$1::uuid",
		Params:         []search.NamedParam{{Name: "run_id", Value: canonical}, {Name: "case_ids", Value: unmatched}},
		GradesTable:    "exp_all_grades",
		CasesTable:     "exp_cases",
		ResultsTable:   "exp_match_results",
		StepVerifyMode: searchindex.StepVerifyFull,
	}
	ctes3, pred3, args3, err := searchindex.BuildEvalCaseMatchSQL(searchTree, evalSearchResolver(), opts3)
	if err != nil {
		if errors.Is(err, search.ErrInvalidQuery) {
			return nil, 0, fmt.Errorf("%w: %w", ErrInvalidEvalQuery, err)
		}
		return nil, 0, err
	}
	splitMatched, sErr := queryExperimentIDs(ctx, db, runViewCaseMatchSQL("where c.id in (select id from uuid_list($2))", ctes3, pred3), args3)
	if sErr != nil {
		return nil, 0, sErr
	}
	return append(matched, splitMatched...), len(allCaseIDs), nil
}

func findMatchingCaseIDsForRun(ctx context.Context, db *sql.DB, canonical string, searchTree *search.QueryNode) ([]string, error) {
	if searchTree == nil {
		return nil, nil
	}
	if searchindex.CanUseScalarCasePreVerify(searchTree) {
		matched, _, err := findMatchingRunViewCaseIDs(ctx, db, canonical, searchTree)
		return matched, err
	}
	baseParams := []search.NamedParam{{Name: "run_id", Value: canonical}}
	ctes, predSQL, args, err := searchindex.BuildEvalCaseMatchSQL(searchTree, evalSearchResolver(), searchindex.EvalCaseMatchOptions{
		RunIDParam:   "$1::uuid",
		Params:       baseParams,
		GradesTable:  "exp_all_grades",
		CasesTable:   "exp_cases",
		ResultsTable: "exp_match_results",
	})
	if err != nil {
		if errors.Is(err, search.ErrInvalidQuery) {
			return nil, fmt.Errorf("%w: %w", ErrInvalidEvalQuery, err)
		}
		return nil, err
	}
	return queryExperimentIDs(ctx, db, runViewCaseMatchSQL("", ctes, predSQL), args)
}

type runViewQueryPlan struct {
	matchCTEs          []string
	matchPredicate     string
	literalMatchedExpr string
	args               []any
}

func prepareRunViewPlan(ctx context.Context, db *sql.DB, canonical string, criteria any, checkExists bool) (runViewQueryPlan, error) {
	baseParams := []search.NamedParam{{Name: "run_id", Value: canonical}}
	if criteria == nil {
		if checkExists {
			if err := checkRunExists(ctx, db, canonical); err != nil {
				return runViewQueryPlan{}, err
			}
		}
		return runViewQueryPlan{literalMatchedExpr: "true", args: search.Arguments(baseParams)}, nil
	}

	searchTree, err := search.ParseQueryTree(criteria)
	if err != nil {
		return runViewQueryPlan{}, fmt.Errorf("%w: %w", ErrInvalidEvalQuery, err)
	}
	ctes, predSQL, args, err := searchindex.BuildEvalCaseMatchSQL(searchTree, evalSearchResolver(), searchindex.EvalCaseMatchOptions{
		RunIDParam:   "$1::uuid",
		Params:       baseParams,
		GradesTable:  "exp_all_grades",
		CasesTable:   "exp_cases",
		ResultsTable: "exp_match_results",
	})
	if err != nil {
		if errors.Is(err, search.ErrInvalidQuery) {
			return runViewQueryPlan{}, fmt.Errorf("%w: %w", ErrInvalidEvalQuery, err)
		}
		return runViewQueryPlan{}, err
	}

	if searchindex.CanUseScalarCasePreVerify(searchTree) {
		matched, totalCases, fErr := findMatchingRunViewCaseIDs(ctx, db, canonical, searchTree)
		if fErr != nil {
			return runViewQueryPlan{}, fErr
		}
		switch {
		case totalCases == 0 || len(matched) == 0:
			return runViewQueryPlan{literalMatchedExpr: "false", args: search.Arguments(baseParams)}, nil
		case len(matched) == totalCases:
			return runViewQueryPlan{literalMatchedExpr: "true", args: search.Arguments(baseParams)}, nil
		default:
			return runViewQueryPlan{
				literalMatchedExpr: "c.id in (select id from uuid_list($2))",
				args:               []any{canonical, matched},
			}, nil
		}
	}

	if checkExists {
		if err := checkRunExists(ctx, db, canonical); err != nil {
			return runViewQueryPlan{}, err
		}
	}
	return runViewQueryPlan{matchCTEs: ctes, matchPredicate: predSQL, args: args}, nil
}

// GetRunViewArrow streams the lightweight middle-tree view for one Evals run as Arrow IPC.
func GetRunViewArrow(ctx context.Context, db *sql.DB, runID string, criteria any) (*arrowread.Result, error) {
	canonical, err := normalizeCanonicalUUID(runID, ErrInvalidRunID)
	if err != nil {
		return nil, err
	}
	plan, err := prepareRunViewPlan(ctx, db, canonical, criteria, true)
	if err != nil {
		return nil, err
	}
	result, err := arrowread.Read(ctx, db, buildRunViewSQL(true, plan.matchCTEs, plan.matchPredicate, plan.literalMatchedExpr), plan.args...)
	if err != nil {
		return nil, err
	}
	if result.NumRows() == 0 {
		result.Close()
		return nil, ErrRunNotFound
	}
	return result, nil
}

// GetRunViewJSON returns the lightweight middle-tree view for one Evals run as JSON bytes.
func GetRunViewJSON(ctx context.Context, db *sql.DB, runID string, criteria any) (json.RawMessage, error) {
	canonical, err := normalizeCanonicalUUID(runID, ErrInvalidRunID)
	if err != nil {
		return nil, err
	}
	plan, err := prepareRunViewPlan(ctx, db, canonical, criteria, false)
	if err != nil {
		return nil, err
	}
	var raw []byte
	err = db.QueryRowContext(ctx, buildRunViewSQL(false, plan.matchCTEs, plan.matchPredicate, plan.literalMatchedExpr), plan.args...).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrRunNotFound
	}
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, ErrRunNotFound
	}
	return json.RawMessage(raw), nil
}

func resolveCaseForRuns(ctx context.Context, db *sql.DB, runIDs []string, caseSelector string) ([]string, string, sql.NullString, error) {
	if len(runIDs) == 0 {
		return nil, "", sql.NullString{}, fmt.Errorf("%w: runIDs cannot be empty", ErrInvalidRunID)
	}
	canonicalRuns := make([]string, 0, len(runIDs))
	seenRuns := make(map[string]bool, len(runIDs))
	for _, raw := range runIDs {
		canon, err := normalizeCanonicalUUID(raw, ErrInvalidRunID)
		if err != nil {
			return nil, "", sql.NullString{}, err
		}
		if !seenRuns[canon] {
			seenRuns[canon] = true
			canonicalRuns = append(canonicalRuns, canon)
		}
	}

	sel := strings.TrimSpace(caseSelector)
	if sel == "" {
		return nil, "", sql.NullString{}, ErrInvalidCaseID
	}

	var existingCount int
	if err := db.QueryRowContext(ctx, `select count(*) from eval_experiments where id in (select id from uuid_list($1))`, canonicalRuns).Scan(&existingCount); err != nil {
		return nil, "", sql.NullString{}, err
	}
	if existingCount != len(canonicalRuns) {
		return nil, "", sql.NullString{}, ErrRunNotFound
	}

	latestCasesCTE := `with requested_runs as (
		select u.raw_id::uuid as id, u.ord
		from unnest($1::varchar[]) with ordinality as u(raw_id, ord)
	),
	latest_cases as (
		select rr.ord as run_ord,
		       raw_c.c.id as id,
		       raw_c.c.source_case_id as source_case_id,
		       raw_c.c.name as name
		from (
			select id as experiment_id, received_order, unnest(cases) as c
			from eval_records
			where id in (select id from requested_runs)
		) raw_c
		join requested_runs rr on rr.id = raw_c.experiment_id
		qualify row_number() over(partition by raw_c.experiment_id, raw_c.c.id order by raw_c.received_order desc) = 1
	)`

	if parsedUUID, err := normalizeCanonicalUUID(sel, ErrInvalidCaseID); err == nil {
		var (
			matchedID     string
			matchedSource sql.NullString
		)
		qErr := db.QueryRowContext(ctx, latestCasesCTE+`
		select id::varchar, nullif(trim(source_case_id), '')
		from latest_cases
		where id = $2::uuid
		order by run_ord asc
		limit 1`, canonicalRuns, parsedUUID).Scan(&matchedID, &matchedSource)
		if errors.Is(qErr, sql.ErrNoRows) {
			return nil, "", sql.NullString{}, ErrCaseNotFound
		}
		if qErr != nil {
			return nil, "", sql.NullString{}, qErr
		}
		return canonicalRuns, matchedID, matchedSource, nil
	}

	rows, err := db.QueryContext(ctx, latestCasesCTE+`
	select id::varchar,
	       nullif(trim(source_case_id), ''),
	       coalesce(nullif(trim(source_case_id), ''), id::varchar) as canonical_key
	from latest_cases
	where trim(coalesce(source_case_id, '')) = $2
	   or trim(coalesce(name, '')) = $2
	order by run_ord asc, id::varchar asc`, canonicalRuns, sel)
	if err != nil {
		return nil, "", sql.NullString{}, err
	}
	defer rows.Close()

	var (
		firstID           string
		firstSourceCaseID sql.NullString
		distinctKeys      []string
		seenKeys          = map[string]bool{}
	)
	for rows.Next() {
		var (
			cid          string
			sourceCaseID sql.NullString
			canonKey     string
		)
		if sErr := rows.Scan(&cid, &sourceCaseID, &canonKey); sErr != nil {
			return nil, "", sql.NullString{}, sErr
		}
		if !seenKeys[canonKey] {
			seenKeys[canonKey] = true
			distinctKeys = append(distinctKeys, canonKey)
			if len(distinctKeys) == 1 {
				firstID = cid
				firstSourceCaseID = sourceCaseID
			}
		}
	}
	if rErr := rows.Err(); rErr != nil {
		return nil, "", sql.NullString{}, rErr
	}
	if len(distinctKeys) == 0 {
		return nil, "", sql.NullString{}, ErrCaseNotFound
	}
	if len(distinctKeys) > 1 {
		return nil, "", sql.NullString{}, fmt.Errorf("%w: %q matched %s", ErrAmbiguousCase, sel, strings.Join(distinctKeys, ", "))
	}
	return canonicalRuns, firstID, firstSourceCaseID, nil
}

func buildGetCaseSQL(arrow bool) string {
	sqlText := `with recursive requested_runs as materialized (
		select u.raw_id::uuid as id, u.ord
		from unnest($1::varchar[]) with ordinality as u(raw_id, ord)
	),
	latest_exps as materialized (
		select rr.ord as run_ord,
		       er.* exclude(record_id, received_order, cases, results, grades)
		from requested_runs rr
		join eval_records er on er.id = rr.id
		qualify row_number() over(partition by er.id order by er.received_order desc) = 1
	),
	latest_result_records as materialized (
		select experiment_id, record_id, received_order, r.id as result_id
		from (
			select id as experiment_id, record_id, received_order, unnest(results) as r
			from eval_records
			where id in (select id from requested_runs)
		) raw_r
		qualify row_number() over(partition by r.id order by received_order desc) = 1
	),
	latest_run_cases as materialized (
		select rr.ord as run_ord,
		       raw_c.experiment_id,
		       raw_c.c.id,
		       raw_c.c.source_case_id,
		       raw_c.c.ordinal,
		       raw_c.c.name,
		       raw_c.c.input,
		       raw_c.c.target,
		       raw_c.c.metadata
		from (
			select id as experiment_id, received_order, unnest(cases) as c
			from eval_records
			where id in (select id from requested_runs)
		) raw_c
		join requested_runs rr on rr.id = raw_c.experiment_id
		qualify row_number() over(partition by raw_c.experiment_id, raw_c.c.id order by raw_c.received_order desc) = 1
	),
	matching_cases as materialized (
		select *
		from latest_run_cases
		where id = $2::uuid
		   or ($3::varchar is not null and nullif(trim(source_case_id), '') = $3::varchar)
		qualify row_number() over(partition by experiment_id order by case when id = $2::uuid then 0 else 1 end, ordinal asc nulls last, id::varchar asc) = 1
	),
	primary_case as (
		select mc.id,
		       mc.source_case_id,
		       mc.ordinal,
		       mc.name,
		       mc.input,
		       mc.target,
		       mc.metadata,
		       coalesce(nullif(trim(mc.source_case_id), ''), mc.id::varchar) as compare_key,
		       trim(le.evaluation) as evaluation
		from matching_cases mc
		join latest_exps le on le.id = mc.experiment_id
		order by mc.run_ord asc
		limit 1
	),
	case_results as materialized (
		select mc.run_ord,
		       raw_r.experiment_id,
		       raw_r.r.id,
		       raw_r.r.case_id,
		       raw_r.r.source_result_id,
		       raw_r.r.repeat_index,
		       raw_r.r.ordinal,
		       raw_r.r.status,
		       raw_r.r.error_message,
		       ` + fmt.Sprintf(isResultErrorSQL, "raw_r.r", "raw_r.r", "raw_r.r") + ` as is_error,
		       raw_r.r.output,
		       raw_r.r.observed_timestamp,
		       raw_r.r.start_time,
		       raw_r.r.end_time,
		       raw_r.r.duration,
		       raw_r.r.input_tokens,
		       raw_r.r.output_tokens,
		       ` + optionalTokenFromExtrasSQL("raw_r.r.extras", "cache_tokens", "cached_tokens", "cache_read_tokens") + ` as cache_tokens,
		       ` + optionalTokenFromExtrasSQL("raw_r.r.extras", "reasoning_tokens") + ` as reasoning_tokens,
		       case
		           when raw_r.r.total_tokens is not null then raw_r.r.total_tokens::hugeint
		           when raw_r.r.input_tokens is not null or raw_r.r.output_tokens is not null
		               then coalesce(raw_r.r.input_tokens::hugeint, 0::hugeint) + coalesce(raw_r.r.output_tokens::hugeint, 0::hugeint)
		           else null::hugeint
		       end as effective_total_tokens,
		       raw_r.r.cost,
		       nullif(trim(raw_r.r.cost_currency), '') as cost_currency,
		       trace_id_wire(raw_r.r.trace_id) as trace_id,
		       case when raw_r.r.span_id is null then null else span_id_wire(raw_r.r.span_id) end as span_id,
		       raw_r.r.extras
		from (
			select id as experiment_id, received_order, unnest(results) as r
			from eval_records
			where id in (select id from requested_runs)
		) raw_r
		join matching_cases mc
		  on mc.experiment_id = raw_r.experiment_id and mc.id = raw_r.r.case_id
		qualify row_number() over(partition by raw_r.r.id order by raw_r.received_order desc) = 1
	),
	case_grades as materialized (
		select cr.run_ord,
		       g_rows.experiment_id,
		       win.received_order,
		       g_rows.ord as grade_ord,
		       g_rows.g.id,
		       g_rows.g.result_id,
		       g_rows.g.case_id,
		       g_rows.g.source_grade_id,
		       coalesce(nullif(trim(g_rows.g.name), ''), nullif(trim(g_rows.g.grader), ''), 'score') as metric_name,
		       g_rows.g.name as raw_name,
		       g_rows.g.grader,
		       g_rows.g.passed,
		       g_rows.g.score,
		       g_rows.g.explanation,
		       trace_id_wire(g_rows.g.trace_id) as trace_id,
		       case when g_rows.g.span_id is null then null else span_id_wire(g_rows.g.span_id) end as span_id,
		       g_rows.g.observed_timestamp,
		       g_rows.g.extras
		from (
			select id as experiment_id, record_id, unnest(grades) as g, generate_subscripts(grades, 1) as ord
			from eval_records
			where id in (select id from requested_runs)
		) g_rows
		join latest_result_records win
		  on win.record_id = g_rows.record_id and win.result_id = g_rows.g.result_id
		join case_results cr on cr.id = g_rows.g.result_id
	),
	case_steps as materialized (
		select cr.run_ord,
		       st.experiment_id,
		       st.step_order,
		       st.id,
		       st.result_id,
		       st.case_id,
		       st.source_step_id,
		       st.ordinal,
		       st.parent_step_id,
		       st.turn_step_id,
		       st.kind,
		       st.name,
		       st.status,
		       st.error_message,
		       ` + fmt.Sprintf(isStepErrorSQL, "st", "st", "st") + ` as has_error,
		       ` + evalStepErrorPatternKeySQL("st") + ` as error_pattern_key,
		       st.observed_timestamp,
		       st.start_time,
		       st.end_time,
		       st.duration,
		       st.input_tokens,
		       st.output_tokens,
		       st.cache_tokens,
		       st.reasoning_tokens,
		       case
		           when st.total_tokens is not null then st.total_tokens::hugeint
		           when st.input_tokens is not null or st.output_tokens is not null
		               then coalesce(st.input_tokens::hugeint, 0::hugeint) + coalesce(st.output_tokens::hugeint, 0::hugeint)
		           else null::hugeint
		       end as effective_total_tokens,
		       st.cost,
		       nullif(trim(st.cost_currency), '') as cost_currency,
		       trace_id_wire(st.trace_id) as trace_id,
		       case when st.span_id is null then null else span_id_wire(st.span_id) end as span_id,
		       case
		           when p.input is not null and variant_type(p.input) <> 'VARIANT_NULL'
		               then native_body_preview(p.input)
		           else null::varchar
		       end as input_preview,
		       case when lower(coalesce(st.kind, '')) = 'tool' then 1::bigint else 0::bigint end as tool_call_count
		from eval_step_rows st
		join case_results cr
		  on cr.experiment_id = st.experiment_id and cr.id = st.result_id
		left join eval_step_payloads p
		  on lower(coalesce(st.kind, '')) = 'tool'
		 and p.experiment_id = st.experiment_id
		 and p.step_id = st.id
		where st.experiment_id in (select id from requested_runs)
	),
	` + stepTreeFlatteningCTEsSQL("case_steps") + `,
	flattened_case_steps as materialized (
		select st.*,
		       w.resolved_parent_step_id,
		       w.resolved_turn_step_id,
		       w.depth::uinteger as depth,
		       cc.child_count::bigint as child_count,
		       w.sort_path
		from case_steps st
		join walked_steps w
		  on w.experiment_id = st.experiment_id
		 and w.result_id = st.result_id
		 and w.id = st.id
		join step_child_counts cc
		  on cc.experiment_id = st.experiment_id
		 and cc.result_id = st.result_id
		 and cc.id = st.id
	),
	` + stepRollupsFromResolvedCTEsSQL("resolved_steps") + `,
	run_case_rollups as (
		select cr.experiment_id,
		       coalesce(bool_or(cr.is_error), false) as has_error,
		       coalesce(sum(coalesce(sr.tool_call_count, 0)), 0)::bigint as tool_call_count,
		       coalesce(bool_or(coalesce(sr.has_tool_error, false)), false) as has_tool_error
		from case_results cr
		left join step_rollups_by_result sr on sr.result_id = cr.id
		group by cr.experiment_id
	)`

	if arrow {
		return sqlText + `
		select struct_pack(
			id := pc.id::varchar,
			sourceCaseID := pc.source_case_id,
			ordinal := pc.ordinal,
			name := pc.name,
			input := pc.input,
			target := pc.target,
			metadata := pc.metadata,
			compareKey := pc.compare_key,
			localTags := coalesce((
				select list(t.tag order by t.tag asc)
				from eval_tags t
				where t.scope_kind = 'case'
				  and t.evaluation = pc.evaluation
				  and t.scope_key = pc.compare_key
			), []::varchar[]),
			localNote := (
				select n.note
				from eval_notes n
				where n.scope_kind = 'case'
				  and n.evaluation = pc.evaluation
				  and n.scope_key = pc.compare_key
				limit 1
			)
		) as "case",
		(select coalesce(list(struct_pack(
			runID := le.id::varchar,
			evaluation := le.evaluation,
			name := le.name,
			source := le.source,
			sourceEvalID := le.source_eval_id,
			sourcePath := le.source_path,
			model := le.model,
			agent := le.agent,
			promptVariant := le.prompt_variant,
			observedTimestamp := le.observed_timestamp,
			startTime := le.start_time,
			endTime := le.end_time,
			duration := le.duration,
			costCurrency := nullif(trim(le.cost_currency), ''),
			traceId := trace_id_wire(le.trace_id),
			spanId := case when le.span_id is null then null else span_id_wire(le.span_id) end,
			config := le.config,
			metadata := le.metadata,
			caseFound := (mc.id is not null),
			caseID := mc.id::varchar,
			caseOrdinal := mc.ordinal,
			caseName := mc.name,
			hasError := coalesce(rcr.has_error, false),
			toolCallCount := coalesce(rcr.tool_call_count, 0)::bigint,
			hasToolError := coalesce(rcr.has_tool_error, false)
		) order by le.run_ord asc), [])
			from latest_exps le
			left join matching_cases mc on mc.experiment_id = le.id
			left join run_case_rollups rcr on rcr.experiment_id = le.id) as runs,
		(select coalesce(list(struct_pack(
			runID := cr.experiment_id::varchar,
			id := cr.id::varchar,
			caseID := cr.case_id::varchar,
			sourceResultID := cr.source_result_id,
			repeatIndex := cr.repeat_index,
			ordinal := cr.ordinal,
			status := cr.status,
			hasError := cr.is_error,
			errorMessage := cr.error_message,
			observedTimestamp := cr.observed_timestamp,
			startTime := cr.start_time,
			endTime := cr.end_time,
			duration := cr.duration,
			inputTokens := cr.input_tokens,
			outputTokens := cr.output_tokens,
			cacheTokens := cr.cache_tokens,
			reasoningTokens := cr.reasoning_tokens,
			totalTokens := cr.effective_total_tokens,
			cost := cr.cost,
			costCurrency := cr.cost_currency,
			traceId := cr.trace_id,
			spanId := cr.span_id,
			output := cr.output,
			extras := cr.extras,
			toolCallCount := coalesce(sr.tool_call_count, 0)::bigint,
			hasToolError := coalesce(sr.has_tool_error, false),
			turnCount := coalesce(sr.turn_count, 0)::bigint,
			turnMask := coalesce(sr.turn_mask, '')
		) order by cr.run_ord asc, cr.repeat_index asc nulls first, cr.ordinal asc nulls last, cr.id::varchar asc), [])
			from case_results cr
			left join step_rollups_by_result sr on sr.result_id = cr.id) as results,
		(select coalesce(list(struct_pack(
			runID := g.experiment_id::varchar,
			id := g.id::varchar,
			resultID := g.result_id::varchar,
			caseID := g.case_id::varchar,
			sourceGradeID := g.source_grade_id,
			name := g.metric_name,
			rawName := g.raw_name,
			grader := g.grader,
			passed := g.passed,
			score := g.score,
			explanation := g.explanation,
			traceId := g.trace_id,
			spanId := g.span_id,
			observedTimestamp := g.observed_timestamp,
			extras := g.extras
		) order by g.run_ord asc, g.received_order asc, g.grade_ord asc), [])
			from case_grades g) as grades,
		(select coalesce(list(struct_pack(
			runID := st.experiment_id::varchar,
			id := st.id::varchar,
			resultID := st.result_id::varchar,
			caseID := st.case_id::varchar,
			sourceStepID := st.source_step_id,
			ordinal := st.ordinal,
			parentStepID := st.resolved_parent_step_id,
			turnStepID := st.resolved_turn_step_id,
			depth := st.depth::uinteger,
			childCount := st.child_count::bigint,
			kind := st.kind,
			name := st.name,
			status := st.status,
			errorMessage := st.error_message,
			hasError := st.has_error,
			errorPatternKey := st.error_pattern_key,
			inputPreview := st.input_preview,
			observedTimestamp := st.observed_timestamp,
			startTime := st.start_time,
			endTime := st.end_time,
			duration := st.duration,
			inputTokens := st.input_tokens,
			outputTokens := st.output_tokens,
			cacheTokens := st.cache_tokens,
			reasoningTokens := st.reasoning_tokens,
			totalTokens := st.effective_total_tokens,
			cost := st.cost,
			costCurrency := st.cost_currency,
			traceId := st.trace_id,
			spanId := st.span_id,
			toolCallCount := st.tool_call_count
		) order by st.run_ord asc, st.result_id::varchar asc, st.sort_path asc), [])
			from flattened_case_steps st) as steps
		from primary_case pc`
	}

	return sqlText + `
	select json_object(
		'case', json_object(
			'id', pc.id::varchar,
			'sourceCaseID', pc.source_case_id,
			'ordinal', pc.ordinal,
			'name', pc.name,
			'input', case when pc.input is null then null else otel_value_json(pc.input) end,
			'target', case when pc.target is null then null else otel_value_json(pc.target) end,
			'metadata', case when pc.metadata is null then null else otel_value_json(pc.metadata) end,
			'compareKey', pc.compare_key,
			'localTags', coalesce((
				select to_json(list(t.tag order by t.tag asc))
				from eval_tags t
				where t.scope_kind = 'case'
				  and t.evaluation = pc.evaluation
				  and t.scope_key = pc.compare_key
			), json('[]')),
			'localNote', (
				select n.note
				from eval_notes n
				where n.scope_kind = 'case'
				  and n.evaluation = pc.evaluation
				  and n.scope_key = pc.compare_key
				limit 1
			)
		),
		'runs', coalesce((select to_json(list(json_object(
			'runID', le.id::varchar,
			'evaluation', le.evaluation,
			'name', le.name,
			'source', le.source,
			'sourceEvalID', le.source_eval_id,
			'sourcePath', le.source_path,
			'model', le.model,
			'agent', le.agent,
			'promptVariant', le.prompt_variant,
			'observedTimestamp', le.observed_timestamp::varchar,
			'startTime', le.start_time::varchar,
			'endTime', le.end_time::varchar,
			'duration', le.duration::varchar,
			'costCurrency', nullif(trim(le.cost_currency), ''),
			'traceId', trace_id_wire(le.trace_id),
			'spanId', case when le.span_id is null then null else span_id_wire(le.span_id) end,
			'config', case when le.config is null then null else otel_value_json(le.config) end,
			'metadata', case when le.metadata is null then null else otel_value_json(le.metadata) end,
			'caseFound', (mc.id is not null),
			'caseID', mc.id::varchar,
			'caseOrdinal', mc.ordinal,
			'caseName', mc.name,
			'hasError', coalesce(rcr.has_error, false),
			'toolCallCount', coalesce(rcr.tool_call_count, 0)::bigint,
			'hasToolError', coalesce(rcr.has_tool_error, false)
		) order by le.run_ord asc))
			from latest_exps le
			left join matching_cases mc on mc.experiment_id = le.id
			left join run_case_rollups rcr on rcr.experiment_id = le.id), json('[]')),
		'results', coalesce((select to_json(list(json_object(
			'runID', cr.experiment_id::varchar,
			'id', cr.id::varchar,
			'caseID', cr.case_id::varchar,
			'sourceResultID', cr.source_result_id,
			'repeatIndex', cr.repeat_index,
			'ordinal', cr.ordinal,
			'status', cr.status,
			'hasError', cr.is_error,
			'errorMessage', cr.error_message,
			'observedTimestamp', cr.observed_timestamp::varchar,
			'startTime', cr.start_time::varchar,
			'endTime', cr.end_time::varchar,
			'duration', cr.duration::varchar,
			'inputTokens', cr.input_tokens::varchar,
			'outputTokens', cr.output_tokens::varchar,
			'cacheTokens', cr.cache_tokens::varchar,
			'reasoningTokens', cr.reasoning_tokens::varchar,
			'totalTokens', cr.effective_total_tokens::varchar,
			'cost', double_wire_json(cr.cost),
			'costCurrency', cr.cost_currency,
			'traceId', cr.trace_id,
			'spanId', cr.span_id,
			'output', case when cr.output is null then null else otel_value_json(cr.output) end,
			'extras', case when cr.extras is null then null else otel_value_json(cr.extras) end,
			'toolCallCount', coalesce(sr.tool_call_count, 0)::bigint,
			'hasToolError', coalesce(sr.has_tool_error, false),
			'turnCount', coalesce(sr.turn_count, 0)::bigint,
			'turnMask', coalesce(sr.turn_mask, '')
		) order by cr.run_ord asc, cr.repeat_index asc nulls first, cr.ordinal asc nulls last, cr.id::varchar asc))
			from case_results cr
			left join step_rollups_by_result sr on sr.result_id = cr.id), json('[]')),
		'grades', coalesce((select to_json(list(json_object(
			'runID', g.experiment_id::varchar,
			'id', g.id::varchar,
			'resultID', g.result_id::varchar,
			'caseID', g.case_id::varchar,
			'sourceGradeID', g.source_grade_id,
			'name', g.metric_name,
			'rawName', g.raw_name,
			'grader', g.grader,
			'passed', g.passed,
			'score', double_wire_json(g.score),
			'explanation', g.explanation,
			'traceId', g.trace_id,
			'spanId', g.span_id,
			'observedTimestamp', g.observed_timestamp::varchar,
			'extras', case when g.extras is null then null else otel_value_json(g.extras) end
		) order by g.run_ord asc, g.received_order asc, g.grade_ord asc))
			from case_grades g), json('[]')),
		'steps', coalesce((select to_json(list(json_object(
			'runID', st.experiment_id::varchar,
			'id', st.id::varchar,
			'resultID', st.result_id::varchar,
			'caseID', st.case_id::varchar,
			'sourceStepID', st.source_step_id,
			'ordinal', st.ordinal,
			'parentStepID', st.resolved_parent_step_id,
			'turnStepID', st.resolved_turn_step_id,
			'depth', st.depth,
			'childCount', st.child_count,
			'kind', st.kind,
			'name', st.name,
			'status', st.status,
			'errorMessage', st.error_message,
			'hasError', st.has_error,
			'errorPatternKey', st.error_pattern_key,
			'inputPreview', st.input_preview,
			'observedTimestamp', st.observed_timestamp::varchar,
			'startTime', st.start_time::varchar,
			'endTime', st.end_time::varchar,
			'duration', st.duration::varchar,
			'inputTokens', st.input_tokens::varchar,
			'outputTokens', st.output_tokens::varchar,
			'cacheTokens', st.cache_tokens::varchar,
			'reasoningTokens', st.reasoning_tokens::varchar,
			'totalTokens', st.effective_total_tokens::varchar,
			'cost', double_wire_json(st.cost),
			'costCurrency', st.cost_currency,
			'traceId', st.trace_id,
			'spanId', st.span_id,
			'toolCallCount', st.tool_call_count
		) order by st.run_ord asc, st.result_id::varchar asc, st.sort_path asc))
			from flattened_case_steps st), json('[]'))
	)::varchar
	from primary_case pc`
}

// GetCaseArrow streams one full resolved Test case across one or more Evals runs as Arrow IPC.
func GetCaseArrow(ctx context.Context, db *sql.DB, runIDs []string, caseSelector string) (*arrowread.Result, error) {
	canonicalRuns, caseID, sourceCaseID, err := resolveCaseForRuns(ctx, db, runIDs, caseSelector)
	if err != nil {
		return nil, err
	}
	res, err := arrowread.Read(ctx, db, buildGetCaseSQL(true), canonicalRuns, caseID, sourceCaseID)
	if err != nil {
		return nil, err
	}
	if res.NumRows() == 0 {
		res.Close()
		return nil, ErrCaseNotFound
	}
	return res, nil
}

// GetCaseJSON returns one full resolved Test case across one or more Evals runs as JSON bytes.
func GetCaseJSON(ctx context.Context, db *sql.DB, runIDs []string, caseSelector string) (json.RawMessage, error) {
	canonicalRuns, caseID, sourceCaseID, err := resolveCaseForRuns(ctx, db, runIDs, caseSelector)
	if err != nil {
		return nil, err
	}
	var raw []byte
	err = db.QueryRowContext(ctx, buildGetCaseSQL(false), canonicalRuns, caseID, sourceCaseID).Scan(&raw)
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

func stepMatchCTE() string {
	return `matching_steps as materialized (
		select s.experiment_id,
		       s.result_id,
		       s.case_id,
		       s.id,
		       s.ordinal,
		       s.kind,
		       s.name,
		       s.status,
		       s.error_message,
		       s.duration
		from eval_step_rows s
		where s.id = $1::uuid
		order by s.experiment_id::varchar asc, s.step_order asc
	),
	latest_experiments as (
		select id, evaluation, name, model
		from eval_records
		where id in (select distinct experiment_id from matching_steps)
		qualify row_number() over(partition by id order by received_order desc) = 1
	),
	joined as (
		select ms.experiment_id::varchar as run_id,
		       le.evaluation,
		       le.name as run_name,
		       le.model,
		       ms.case_id::varchar as case_id,
		       ms.result_id::varchar as result_id,
		       ms.id::varchar as step_id,
		       ms.ordinal,
		       ms.kind,
		       ms.name,
		       ms.status,
		       ms.error_message,
		       ms.duration
		from matching_steps ms
		join latest_experiments le on le.id = ms.experiment_id
	)`
}

// GetStepSummaries returns bounded summary rows matching one stepID across runs and total match count.
func GetStepSummaries(ctx context.Context, db queryRower, stepID string, limit int64) (json.RawMessage, int64, error) {
	canonicalStep, err := normalizeCanonicalUUID(stepID, ErrInvalidStepID)
	if err != nil {
		return nil, 0, err
	}
	if limit < 1 {
		return nil, 0, ErrInvalidEvalLimit
	}
	q := `with ` + stepMatchCTE() + `,
	bounded as (
		select * from joined order by run_id asc limit $2
	)
	select coalesce((select to_json(list(json_object(
		'runID', run_id,
		'evaluation', evaluation,
		'runName', run_name,
		'model', model,
		'caseID', case_id,
		'resultID', result_id,
		'stepID', step_id,
		'ordinal', ordinal,
		'kind', kind,
		'name', name,
		'status', status,
		'errorMessage', error_message,
		'duration', duration::varchar
	) order by run_id asc)) from bounded), json('[]'))::varchar,
	(select count(*) from joined)`
	var raw []byte
	var matchCount int64
	if err := db.QueryRowContext(ctx, q, canonicalStep, limit).Scan(&raw, &matchCount); err != nil {
		return nil, 0, err
	}
	if len(raw) == 0 {
		raw = []byte("[]")
	}
	return json.RawMessage(raw), matchCount, nil
}

func stepResolutionCTEsSQL(sourceCTE, prefix string) string {
	idLookup := prefix + "step_id_lookup"
	srcLookup := prefix + "step_source_lookup"
	baseResolved := prefix + "base_resolved_steps"
	turnAcyclicWalk := prefix + "turn_acyclic_walk"
	turnCycleCandidates := prefix + "turn_cycle_candidates"
	turnCycleWalk := prefix + "turn_cycle_walk"
	turnCycleRoots := prefix + "turn_cycle_roots"
	resolved := prefix + "resolved_steps"
	return idLookup + ` as materialized (
		select distinct experiment_id, result_id, id
		from ` + sourceCTE + `
	),
	` + srcLookup + ` as materialized (
		select experiment_id,
		       result_id,
		       trim(source_step_id) as source_key,
		       id
		from ` + sourceCTE + `
		where nullif(trim(source_step_id), '') is not null
		qualify row_number() over (
			partition by experiment_id, result_id, trim(source_step_id)
			order by step_order asc, ordinal asc nulls last, id asc
		) = 1
	),
	` + baseResolved + ` as materialized (
		select s.*,
		       row_number() over (
		           partition by s.experiment_id, s.result_id
		           order by s.step_order asc, s.ordinal asc nulls last, s.id asc
		       )::bigint as turn_order_rank,
		       case
		           when nullif(trim(s.parent_step_id), '') is null then null::uuid
		           when by_id.id is not null and by_id.id <> s.id then by_id.id
		           when by_id.id is null and by_src.id is not null and by_src.id <> s.id then by_src.id
		           else null::uuid
		       end as effective_parent_id,
		       case
		           when nullif(trim(s.parent_step_id), '') is null then null::varchar
		           when by_id.id = s.id then null::varchar
		           when by_id.id is null and by_src.id = s.id then null::varchar
		           when by_id.id is not null then by_id.id::varchar
		           when by_src.id is not null then by_src.id::varchar
		           else trim(s.parent_step_id)
		       end as resolved_parent_step_id,
		       case
		           when nullif(trim(s.turn_step_id), '') is null then null::uuid
		           when turn_by_id.id is not null and turn_by_id.id <> s.id then turn_by_id.id
		           when turn_by_id.id is null and turn_by_src.id is not null and turn_by_src.id <> s.id then turn_by_src.id
		           else null::uuid
		       end as raw_effective_turn_id,
		       case
		           when nullif(trim(s.turn_step_id), '') is null then null::varchar
		           when turn_by_id.id = s.id then null::varchar
		           when turn_by_id.id is null and turn_by_src.id = s.id then null::varchar
		           when turn_by_id.id is not null then turn_by_id.id::varchar
		           when turn_by_src.id is not null then turn_by_src.id::varchar
		           else trim(s.turn_step_id)
		       end as raw_resolved_turn_step_id
		from ` + sourceCTE + ` s
		left join ` + idLookup + ` by_id
		  on by_id.experiment_id = s.experiment_id
		 and by_id.result_id = s.result_id
		 and by_id.id = try_cast(nullif(trim(s.parent_step_id), '') as uuid)
		left join ` + srcLookup + ` by_src
		  on by_src.experiment_id = s.experiment_id
		 and by_src.result_id = s.result_id
		 and by_src.source_key = trim(s.parent_step_id)
		 and by_id.id is null
		left join ` + idLookup + ` turn_by_id
		  on turn_by_id.experiment_id = s.experiment_id
		 and turn_by_id.result_id = s.result_id
		 and turn_by_id.id = try_cast(nullif(trim(s.turn_step_id), '') as uuid)
		left join ` + srcLookup + ` turn_by_src
		  on turn_by_src.experiment_id = s.experiment_id
		 and turn_by_src.result_id = s.result_id
		 and turn_by_src.source_key = trim(s.turn_step_id)
		 and turn_by_id.id is null
	),
	` + turnAcyclicWalk + ` as (
		select s.experiment_id,
		       s.result_id,
		       s.id,
		       array[s.id] as visited
		from ` + baseResolved + ` s
		where s.raw_effective_turn_id is null

		union all

		select s.experiment_id,
		       s.result_id,
		       s.id,
		       list_append(w.visited, s.id) as visited
		from ` + baseResolved + ` s
		join ` + turnAcyclicWalk + ` w
		  on s.experiment_id = w.experiment_id
		 and s.result_id = w.result_id
		 and s.raw_effective_turn_id = w.id
		where not list_contains(w.visited, s.id)
	),
	` + turnCycleCandidates + ` as materialized (
		select s.experiment_id,
		       s.result_id,
		       s.id,
		       s.raw_effective_turn_id,
		       s.turn_order_rank
		from ` + baseResolved + ` s
		where not exists (
			select 1
			from ` + turnAcyclicWalk + ` w
			where w.experiment_id = s.experiment_id
			  and w.result_id = s.result_id
			  and w.id = s.id
		)
	),
	` + turnCycleWalk + ` as (
		select c.experiment_id,
		       c.result_id,
		       c.id as start_id,
		       c.turn_order_rank as start_rank,
		       c.raw_effective_turn_id as next_id,
		       c.turn_order_rank as min_rank,
		       array[c.id] as visited,
		       false as closed_cycle
		from ` + turnCycleCandidates + ` c

		union all

		select w.experiment_id,
		       w.result_id,
		       w.start_id,
		       w.start_rank,
		       case
		           when nxt.id = w.start_id then null::uuid
		           else nxt.raw_effective_turn_id
		       end as next_id,
		       least(w.min_rank, nxt.turn_order_rank) as min_rank,
		       list_append(w.visited, nxt.id) as visited,
		       (nxt.id = w.start_id) as closed_cycle
		from ` + turnCycleWalk + ` w
		join ` + turnCycleCandidates + ` nxt
		  on nxt.experiment_id = w.experiment_id
		 and nxt.result_id = w.result_id
		 and nxt.id = w.next_id
		where not w.closed_cycle
		  and w.next_id is not null
		  and (nxt.id = w.start_id or not list_contains(w.visited, nxt.id))
	),
	` + turnCycleRoots + ` as materialized (
		select experiment_id,
		       result_id,
		       start_id as id
		from ` + turnCycleWalk + `
		where closed_cycle
		  and start_rank = min_rank
	),
	` + resolved + ` as materialized (
		select s.* exclude(turn_order_rank, raw_effective_turn_id, raw_resolved_turn_step_id),
		       case
		           when cr.id is not null then null::uuid
		           else s.raw_effective_turn_id
		       end as effective_turn_id,
		       case
		           when cr.id is not null then null::varchar
		           else s.raw_resolved_turn_step_id
		       end as resolved_turn_step_id
		from ` + baseResolved + ` s
		left join ` + turnCycleRoots + ` cr
		  on cr.experiment_id = s.experiment_id
		 and cr.result_id = s.result_id
		 and cr.id = s.id
	)`
}

func stepRollupsFromResolvedCTEsSQL(resolvedCTE string) string {
	return `direct_containment_parents as materialized (
		select distinct experiment_id,
		       result_id,
		       effective_parent_id as step_id
		from ` + resolvedCTE + `
		where effective_parent_id is not null
	),
	turn_step_roots as (
		select r.experiment_id,
		       r.result_id,
		       r.id as root_id,
		       r.id as step_id,
		       0::uinteger as hop_depth,
		       array[r.id] as visited
		from ` + resolvedCTE + ` r
		where r.effective_turn_id is null

		union all

		select c.experiment_id,
		       c.result_id,
		       w.root_id,
		       c.id as step_id,
		       (w.hop_depth + 1)::uinteger as hop_depth,
		       list_append(w.visited, c.id) as visited
		from ` + resolvedCTE + ` c
		join turn_step_roots w
		  on c.experiment_id = w.experiment_id
		 and c.result_id = w.result_id
		 and c.effective_turn_id = w.step_id
		where not list_contains(w.visited, c.id)
	),
	turn_attached_agg as materialized (
		select r.experiment_id,
		       r.result_id,
		       tsr.root_id,
		       count(*) filter (where lower(coalesce(r.kind, '')) = 'tool')::bigint as attached_tool_count,
		       coalesce(bool_or(r.has_error), false) as has_attached_error,
		       coalesce(bool_or(dcp.step_id is not null), false) as has_attached_containment
		from turn_step_roots tsr
		join ` + resolvedCTE + ` r
		  on r.experiment_id = tsr.experiment_id
		 and r.result_id = tsr.result_id
		 and r.id = tsr.step_id
		left join direct_containment_parents dcp
		  on dcp.experiment_id = r.experiment_id
		 and dcp.result_id = r.result_id
		 and dcp.step_id = r.id
		where tsr.hop_depth > 0::uinteger
		group by r.experiment_id, r.result_id, tsr.root_id
	),
	turn_roots_classified as materialized (
		select r.experiment_id,
		       r.result_id,
		       r.step_order,
		       r.ordinal,
		       r.id,
		       case
		           when r.has_error or coalesce(att.has_attached_error, false) then 'E'
		           when root_dcp.step_id is not null or coalesce(att.has_attached_containment, false) then 's'
		           when lower(coalesce(r.kind, '')) = 'model' and coalesce(att.attached_tool_count, 0) >= 2 then 'm'
		           when lower(coalesce(r.kind, '')) = 'model' and coalesce(att.attached_tool_count, 0) = 1 then 't'
		           when lower(coalesce(r.kind, '')) = 'model' then 'a'
		           else 'o'
		       end as turn_char
		from ` + resolvedCTE + ` r
		left join direct_containment_parents root_dcp
		  on root_dcp.experiment_id = r.experiment_id
		 and root_dcp.result_id = r.result_id
		 and root_dcp.step_id = r.id
		left join turn_attached_agg att
		  on att.experiment_id = r.experiment_id
		 and att.result_id = r.result_id
		 and att.root_id = r.id
		where r.effective_turn_id is null
	),
	turn_rollups_by_result as materialized (
		select experiment_id,
		       result_id,
		       count(*)::bigint as turn_count,
		       coalesce(string_agg(turn_char, '' order by step_order asc, ordinal asc nulls last, id asc), '') as turn_mask
		from turn_roots_classified
		group by experiment_id, result_id
	),
	step_rollups_by_result as materialized (
		select s.result_id,
		       count(*)::bigint as step_count,
		       count(*) filter (where lower(coalesce(s.kind, '')) = 'tool')::bigint as tool_call_count,
		       coalesce(bool_or(lower(coalesce(s.kind, '')) = 'tool' and s.has_error), false) as has_tool_error,
		       coalesce(max(tr.turn_count), 0)::bigint as turn_count,
		       coalesce(max(tr.turn_mask), '') as turn_mask
		from ` + resolvedCTE + ` s
		left join turn_rollups_by_result tr
		  on tr.experiment_id = s.experiment_id
		 and tr.result_id = s.result_id
		group by s.result_id
	)`
}

func stepTreeFlatteningCTEsSQL(sourceCTE string) string {
	return stepResolutionCTEsSQL(sourceCTE, "") + `,
	ranked_steps as materialized (
		select r.*,
		       row_number() over (
		           partition by r.experiment_id, r.result_id, r.effective_parent_id
		           order by r.step_order asc, r.ordinal asc nulls last, r.id asc
		       )::bigint as sibling_rank,
		       row_number() over (
		           partition by r.experiment_id, r.result_id
		           order by r.step_order asc, r.ordinal asc nulls last, r.id asc
		       )::bigint as root_rank
		from resolved_steps r
	),
	steps_tree as (
		select r.experiment_id,
		       r.result_id,
		       r.id,
		       r.effective_parent_id,
		       r.resolved_parent_step_id,
		       r.resolved_turn_step_id,
		       0::uinteger as depth,
		       array[0::bigint, r.root_rank] as sort_path,
		       array[r.id] as visited
		from ranked_steps r
		where r.effective_parent_id is null

		union all

		select r.experiment_id,
		       r.result_id,
		       r.id,
		       r.effective_parent_id,
		       r.resolved_parent_step_id,
		       r.resolved_turn_step_id,
		       (st.depth + 1)::uinteger as depth,
		       st.sort_path || array[r.sibling_rank] as sort_path,
		       list_append(st.visited, r.id) as visited
		from ranked_steps r
		join steps_tree st
		  on r.experiment_id = st.experiment_id
		 and r.result_id = st.result_id
		 and r.effective_parent_id = st.id
		where st.depth < 64::uinteger
		  and not list_contains(st.visited, r.id)
	),
	salvage_seed as materialized (
		select r.*,
		       row_number() over (
		           partition by r.experiment_id, r.result_id
		           order by r.step_order asc, r.ordinal asc nulls last, r.id asc
		       )::bigint as entry_rank
		from ranked_steps r
		where not exists (
			select 1
			from steps_tree st
			where st.experiment_id = r.experiment_id
			  and st.result_id = r.result_id
			  and st.id = r.id
		)
	),
	salvage_walk as (
		select sd.experiment_id,
		       sd.result_id,
		       sd.id,
		       sd.effective_parent_id,
		       sd.resolved_parent_step_id,
		       sd.resolved_turn_step_id,
		       sd.entry_rank,
		       0::uinteger as depth,
		       []::bigint[] as relative_path,
		       array[sd.id] as visited
		from salvage_seed sd

		union all

		select r.experiment_id,
		       r.result_id,
		       r.id,
		       r.effective_parent_id,
		       r.resolved_parent_step_id,
		       r.resolved_turn_step_id,
		       sw.entry_rank,
		       (sw.depth + 1)::uinteger as depth,
		       sw.relative_path || array[r.sibling_rank] as relative_path,
		       list_append(sw.visited, r.id) as visited
		from salvage_seed r
		join salvage_walk sw
		  on r.experiment_id = sw.experiment_id
		 and r.result_id = sw.result_id
		 and r.effective_parent_id = sw.id
		where sw.depth < 64::uinteger
		  and not list_contains(sw.visited, r.id)
	),
	salvaged_steps as materialized (
		select experiment_id,
		       result_id,
		       id,
		       effective_parent_id,
		       resolved_parent_step_id,
		       resolved_turn_step_id,
		       depth,
		       array[1::bigint, entry_rank] || relative_path as sort_path
		from salvage_walk
		qualify row_number() over (
			partition by experiment_id, result_id, id
			order by entry_rank asc, depth asc
		) = 1
	),
	walked_steps as materialized (
		select experiment_id,
		       result_id,
		       id,
		       effective_parent_id,
		       resolved_parent_step_id,
		       resolved_turn_step_id,
		       depth,
		       sort_path
		from steps_tree

		union all

		select experiment_id,
		       result_id,
		       id,
		       effective_parent_id,
		       resolved_parent_step_id,
		       resolved_turn_step_id,
		       depth,
		       sort_path
		from salvaged_steps
	),
	step_child_counts as materialized (
		select p.experiment_id,
		       p.result_id,
		       p.id,
		       count(c.id)::bigint as child_count
		from walked_steps p
		left join walked_steps c
		  on c.experiment_id = p.experiment_id
		 and c.result_id = p.result_id
		 and c.effective_parent_id = p.id
		 and c.depth > 0::uinteger
		 and len(c.sort_path) = len(p.sort_path) + 1
		 and c.sort_path[1:len(p.sort_path)] = p.sort_path
		group by p.experiment_id, p.result_id, p.id
	)`
}

func buildGetStepSQL(arrow bool) string {
	sqlText := `with raw_step as materialized (
		select s.experiment_id,
		       s.id,
		       s.case_id,
		       s.result_id,
		       s.source_step_id,
		       s.ordinal,
		       s.parent_step_id,
		       s.turn_step_id,
		       s.kind,
		       s.name,
		       s.status,
		       s.error_message,
		       ` + fmt.Sprintf(isStepErrorSQL, "s", "s", "s") + ` as has_error,
		       s.observed_timestamp,
		       s.start_time,
		       s.end_time,
		       s.duration,
		       s.input_tokens,
		       s.output_tokens,
		       s.cache_tokens,
		       s.reasoning_tokens,
		       case
		           when s.total_tokens is not null then s.total_tokens::hugeint
		           when s.input_tokens is not null or s.output_tokens is not null
		               then coalesce(s.input_tokens::hugeint, 0::hugeint) + coalesce(s.output_tokens::hugeint, 0::hugeint)
		           else null::hugeint
		       end as effective_total_tokens,
		       s.cost,
		       nullif(trim(s.cost_currency), '') as cost_currency,
		       trace_id_wire(s.trace_id) as trace_id,
		       case when s.span_id is null then null else span_id_wire(s.span_id) end as span_id,
		       p.input,
		       p.output,
		       p.extras
		from eval_step_rows s
		left join eval_step_payloads p
		  on p.experiment_id = s.experiment_id and p.step_id = s.id
		where s.experiment_id = $1::uuid and s.id = $2::uuid
		order by s.step_order asc
		limit 1
	),
	selected_step as (
		select rs.* exclude(parent_step_id, turn_step_id),
		       case
		           when nullif(trim(rs.parent_step_id), '') is null then null::varchar
		           when by_id.id = rs.id then null::varchar
		           when by_id.id is null and by_src.id = rs.id then null::varchar
		           when by_id.id is not null then by_id.id::varchar
		           when by_src.id is not null then by_src.id::varchar
		           else trim(rs.parent_step_id)
		       end as parent_step_id,
		       case
		           when nullif(trim(rs.turn_step_id), '') is null then null::varchar
		           when turn_by_id.id = rs.id then null::varchar
		           when turn_by_id.id is null and turn_by_src.id = rs.id then null::varchar
		           when turn_by_id.id is not null then turn_by_id.id::varchar
		           when turn_by_src.id is not null then turn_by_src.id::varchar
		           else trim(rs.turn_step_id)
		       end as turn_step_id
		from raw_step rs
		left join lateral (
			select distinct sib.id
			from eval_step_rows sib
			where sib.experiment_id = rs.experiment_id
			  and sib.result_id = rs.result_id
			  and sib.id = try_cast(nullif(trim(rs.parent_step_id), '') as uuid)
		) by_id on true
		left join lateral (
			select sib.id
			from eval_step_rows sib
			where sib.experiment_id = rs.experiment_id
			  and sib.result_id = rs.result_id
			  and nullif(trim(sib.source_step_id), '') = trim(rs.parent_step_id)
			order by sib.step_order asc, sib.ordinal asc nulls last, sib.id asc
			limit 1
		) by_src on by_id.id is null
		left join lateral (
			select distinct sib.id
			from eval_step_rows sib
			where sib.experiment_id = rs.experiment_id
			  and sib.result_id = rs.result_id
			  and sib.id = try_cast(nullif(trim(rs.turn_step_id), '') as uuid)
		) turn_by_id on true
		left join lateral (
			select sib.id
			from eval_step_rows sib
			where sib.experiment_id = rs.experiment_id
			  and sib.result_id = rs.result_id
			  and nullif(trim(sib.source_step_id), '') = trim(rs.turn_step_id)
			order by sib.step_order asc, sib.ordinal asc nulls last, sib.id asc
			limit 1
		) turn_by_src on turn_by_id.id is null
	)`
	if arrow {
		return sqlText + `
		select id::varchar as id,
		       experiment_id::varchar as runID,
		       case_id::varchar as caseID,
		       result_id::varchar as resultID,
		       source_step_id as sourceStepID,
		       ordinal as ordinal,
		       parent_step_id as parentStepID,
		       turn_step_id as turnStepID,
		       kind as kind,
		       name as name,
		       status as status,
		       error_message as errorMessage,
		       has_error as hasError,
		       observed_timestamp as observedTimestamp,
		       start_time as startTime,
		       end_time as endTime,
		       duration as duration,
		       input_tokens as inputTokens,
		       output_tokens as outputTokens,
		       cache_tokens as cacheTokens,
		       reasoning_tokens as reasoningTokens,
		       effective_total_tokens as totalTokens,
		       cost as cost,
		       cost_currency as costCurrency,
		       trace_id as traceId,
		       span_id as spanId,
		       input as input,
		       output as output,
		       extras as extras
		from selected_step`
	}
	return sqlText + `
	select json_object(
		'id', id::varchar,
		'runID', experiment_id::varchar,
		'caseID', case_id::varchar,
		'resultID', result_id::varchar,
		'sourceStepID', source_step_id,
		'ordinal', ordinal,
		'parentStepID', parent_step_id,
		'turnStepID', turn_step_id,
		'kind', kind,
		'name', name,
		'status', status,
		'errorMessage', error_message,
		'hasError', has_error,
		'observedTimestamp', observed_timestamp::varchar,
		'startTime', start_time::varchar,
		'endTime', end_time::varchar,
		'duration', duration::varchar,
		'inputTokens', input_tokens::varchar,
		'outputTokens', output_tokens::varchar,
		'cacheTokens', cache_tokens::varchar,
		'reasoningTokens', reasoning_tokens::varchar,
		'totalTokens', effective_total_tokens::varchar,
		'cost', double_wire_json(cost),
		'costCurrency', cost_currency,
		'traceId', trace_id,
		'spanId', span_id,
		'input', case when input is null then null else otel_value_json(input) end,
		'output', case when output is null then null else otel_value_json(output) end,
		'extras', case when extras is null then null else otel_value_json(extras) end
	)::varchar
	from selected_step`
}

// GetStepJSON returns one full stored Step JSON object for (runID, stepID), or nil when missing.
func GetStepJSON(ctx context.Context, db queryRower, runID, stepID string) (json.RawMessage, error) {
	canonRun, err := normalizeCanonicalUUID(runID, ErrInvalidRunID)
	if err != nil {
		return nil, err
	}
	canonStep, err := normalizeCanonicalUUID(stepID, ErrInvalidStepID)
	if err != nil {
		return nil, err
	}
	var raw []byte
	err = db.QueryRowContext(ctx, buildGetStepSQL(false), canonRun, canonStep).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, nil
	}
	return json.RawMessage(raw), nil
}

// GetStepArrow streams one full stored Step row as Arrow IPC.
// When runID is nil, it resolves unambiguously or returns ErrStepNotFound / ErrAmbiguousStep.
func GetStepArrow(ctx context.Context, db *sql.DB, stepID string, runID *string) (*arrowread.Result, error) {
	canonStep, err := normalizeCanonicalUUID(stepID, ErrInvalidStepID)
	if err != nil {
		return nil, err
	}
	var targetRun string
	if runID != nil {
		targetRun, err = normalizeCanonicalUUID(*runID, ErrInvalidRunID)
		if err != nil {
			return nil, err
		}
	} else {
		var matchCount int64
		var singleRunID sql.NullString
		qErr := db.QueryRowContext(ctx, `select count(distinct experiment_id), min(experiment_id::varchar) from eval_step_rows where id = $1::uuid`, canonStep).Scan(&matchCount, &singleRunID)
		if qErr != nil {
			return nil, qErr
		}
		if matchCount == 0 || !singleRunID.Valid {
			return nil, ErrStepNotFound
		}
		if matchCount > 1 {
			return nil, ErrAmbiguousStep
		}
		targetRun = singleRunID.String
	}

	res, err := arrowread.Read(ctx, db, buildGetStepSQL(true), targetRun, canonStep)
	if err != nil {
		return nil, err
	}
	if res.NumRows() == 0 {
		res.Close()
		return nil, ErrStepNotFound
	}
	return res, nil
}
