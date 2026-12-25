package evals

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/search"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/searchindex"
	"github.com/google/uuid"
)

// ErrRunNotFound reports that no stored Run matches the requested ID.
var (
	ErrRunNotFound      = errors.New("evaluation run not found")
	ErrInvalidEvalQuery = errors.New("invalid evaluation search query")
	ErrInvalidEvalLimit = errors.New("invalid evaluation search limit")
	ErrCaseNotFound     = errors.New("evaluation case not found")
	ErrInvalidCaseID    = errors.New("invalid evaluation case ID")
	ErrAmbiguousCase    = errors.New("evaluation case identifier matches multiple cases")
	ErrStepNotFound     = errors.New("evaluation step not found")
	ErrInvalidStepID    = errors.New("invalid evaluation step ID")
	ErrAmbiguousStep    = errors.New("evaluation step identifier matches multiple runs")
)

// PrimaryMetric summarizes the first recorded grader metric across a Run.
type PrimaryMetric struct {
	Name      string   `json:"name"`
	MeanScore *float64 `json:"meanScore"`
}

// GradeDetail describes one recorded Grade attached to a Run header or Result.
type GradeDetail struct {
	ID                string          `json:"id"`
	SourceGradeID     *string         `json:"sourceGradeID,omitempty"`
	Name              string          `json:"name"`
	RawName           *string         `json:"rawName,omitempty"`
	Grader            *string         `json:"grader,omitempty"`
	Passed            *bool           `json:"passed"`
	Score             *float64        `json:"score"`
	Explanation       *string         `json:"explanation,omitempty"`
	TraceID           *string         `json:"traceId,omitempty"`
	SpanID            *string         `json:"spanId,omitempty"`
	ObservedTimestamp *string         `json:"observedTimestamp,omitempty"`
	Extras            json.RawMessage `json:"extras,omitempty"`
}

// StepDetail describes one recorded model turn, tool call, or observation on a Result.
type StepDetail struct {
	ID                string          `json:"id"`
	SourceStepID      *string         `json:"sourceStepID,omitempty"`
	ParentStepID      *string         `json:"parentStepID,omitempty"`
	TurnStepID        *string         `json:"turnStepID,omitempty"`
	Depth             int             `json:"depth"`
	ChildCount        int             `json:"childCount"`
	Ordinal           *uint64         `json:"ordinal"`
	Kind              *string         `json:"kind"`
	Name              *string         `json:"name"`
	Status            *string         `json:"status,omitempty"`
	ErrorMessage      *string         `json:"errorMessage,omitempty"`
	HasError          bool            `json:"hasError"`
	Input             json.RawMessage `json:"input,omitempty"`
	Output            json.RawMessage `json:"output,omitempty"`
	ObservedTimestamp *string         `json:"observedTimestamp,omitempty"`
	StartTime         *string         `json:"startTime"`
	EndTime           *string         `json:"endTime"`
	Duration          *string         `json:"duration"`
	InputTokens       *string         `json:"inputTokens"`
	OutputTokens      *string         `json:"outputTokens"`
	TotalTokens       *string         `json:"totalTokens"`
	Cost              *float64        `json:"cost"`
	CostCurrency      *string         `json:"costCurrency"`
	TraceID           *string         `json:"traceId,omitempty"`
	SpanID            *string         `json:"spanId,omitempty"`
	Extras            json.RawMessage `json:"extras,omitempty"`
}

// ResultDetail describes one execution (or repeat) of a Test case inside a Run.
type ResultDetail struct {
	ID                string          `json:"id"`
	CaseID            string          `json:"caseID"`
	SourceResultID    *string         `json:"sourceResultID,omitempty"`
	RepeatIndex       *uint64         `json:"repeatIndex"`
	Ordinal           *uint64         `json:"ordinal"`
	Status            *string         `json:"status"`
	ErrorMessage      *string         `json:"errorMessage,omitempty"`
	HasError          bool            `json:"hasError"`
	Output            json.RawMessage `json:"output,omitempty"`
	ObservedTimestamp *string         `json:"observedTimestamp"`
	StartTime         *string         `json:"startTime"`
	EndTime           *string         `json:"endTime"`
	Duration          *string         `json:"duration"`
	InputTokens       *string         `json:"inputTokens"`
	OutputTokens      *string         `json:"outputTokens"`
	TotalTokens       *string         `json:"totalTokens"`
	Cost              *float64        `json:"cost"`
	CostCurrency      *string         `json:"costCurrency"`
	TraceID           *string         `json:"traceId,omitempty"`
	SpanID            *string         `json:"spanId,omitempty"`
	Extras            json.RawMessage `json:"extras,omitempty"`
	ToolCallCount     int             `json:"toolCallCount"`
	HasToolError      bool            `json:"hasToolError"`
	Grades            []GradeDetail   `json:"grades"`
	Steps             []StepDetail    `json:"steps"`
}

// CaseDetail describes one Test case and its ordered executions in a Run.
type CaseDetail struct {
	ID            string          `json:"id"`
	SourceCaseID  *string         `json:"sourceCaseID"`
	Ordinal       *uint64         `json:"ordinal"`
	Name          *string         `json:"name"`
	Input         json.RawMessage `json:"input,omitempty"`
	Target        json.RawMessage `json:"target,omitempty"`
	Metadata      json.RawMessage `json:"metadata,omitempty"`
	HasError      bool            `json:"hasError"`
	ToolCallCount int             `json:"toolCallCount"`
	HasToolError  bool            `json:"hasToolError"`
	Results       []ResultDetail  `json:"results"`
}

// RunSummary describes one Run card in the Evals left drawer.
type RunSummary struct {
	ID                  string         `json:"id"`
	Dataset             string         `json:"dataset"`
	Name                string         `json:"name"`
	Source              string         `json:"source"`
	SourceEvalID        *string        `json:"sourceEvalID"`
	Model               *string        `json:"model"`
	Agent               *string        `json:"agent"`
	PromptVariant       *string        `json:"promptVariant"`
	ReasoningEffort     *string        `json:"reasoningEffort"`
	ObservedTimestamp   string         `json:"observedTimestamp"`
	StartTime           *string        `json:"startTime"`
	EndTime             *string        `json:"endTime"`
	Duration            *string        `json:"duration"`
	StoredDuration      *string        `json:"storedDuration"`
	ComputedDuration    *string        `json:"computedDuration"`
	DurationSource      string         `json:"durationSource"`
	InputTokens         *string        `json:"inputTokens"`
	OutputTokens        *string        `json:"outputTokens"`
	TotalTokens         *string        `json:"totalTokens"`
	Cost                *float64       `json:"cost"`
	StoredCost          *float64       `json:"storedCost"`
	ComputedCost        *float64       `json:"computedCost"`
	CostSource          string         `json:"costSource"`
	CostCurrency        *string        `json:"costCurrency"`
	SummaryGrades       []GradeDetail  `json:"summaryGrades"`
	CaseCount           int            `json:"caseCount"`
	ResultCount         int            `json:"resultCount"`
	RepeatCount         *int           `json:"repeatCount"`
	MinRepeats          *int           `json:"minRepeats"`
	MaxRepeats          *int           `json:"maxRepeats"`
	RepeatScope         string         `json:"repeatScope"`
	PassedCount         int            `json:"passedCount"`
	FailedCount         int            `json:"failedCount"`
	ErrorCount          int            `json:"errorCount"`
	GradedCaseCount     int            `json:"gradedCaseCount"`
	UngradedCaseCount   int            `json:"ungradedCaseCount"`
	UnrunCaseCount      int            `json:"unrunCaseCount"`
	GradedResultCount   int            `json:"gradedResultCount"`
	UngradedResultCount int            `json:"ungradedResultCount"`
	ErrorResultCount    int            `json:"errorResultCount"`
	HasPassRule         bool           `json:"hasPassRule"`
	HasError            bool           `json:"hasError"`
	PassRate            *float64       `json:"passRate"`
	PassAt1             *float64       `json:"passAt1"`
	PassPowK            *float64       `json:"passPowK"`
	PassAtK             *float64       `json:"passAtK"`
	ToolCallCount       int            `json:"toolCallCount"`
	HasToolError        bool           `json:"hasToolError"`
	PrimaryMetric       *PrimaryMetric `json:"primaryMetric"`
}

// RunDetail describes a single Run header together with its ordered Test cases,
// executions, grades, and chronological model/tool/observation steps.
type RunDetail struct {
	RunSummary
	TraceID          *string         `json:"traceId,omitempty"`
	SpanID           *string         `json:"spanId,omitempty"`
	Config           json.RawMessage `json:"config,omitempty"`
	Metadata         json.RawMessage `json:"metadata,omitempty"`
	Graders          []string        `json:"graders"`
	ComparableRunIDs []string        `json:"comparableRunIDs"`
	Cases            []CaseDetail    `json:"cases"`
}

// ListRunsOptions configures filtering and search for ListRuns.
type ListRunsOptions struct {
	Datasets []string
	Search   string
	Query    *search.QueryNode
	Limit    int
}

func evalSearchResolver() search.FieldMapper {
	return search.Resolver("experiment", map[string]search.ValueOwner{
		"experiment": {
			Documents: map[string]string{
				"config":   "e.config",
				"metadata": "e.metadata",
			},
		},
		"case": {
			Documents: map[string]string{
				"input":    "c.input",
				"target":   "c.target",
				"metadata": "c.metadata",
			},
			Correlation: "eval_cases c where c.experiment_id = e.id",
		},
		"result": {
			Documents: map[string]string{
				"output": "r.output",
				"extras": "r.extras",
			},
			Correlation: "eval_results r where r.experiment_id = e.id",
		},
		"grade": {
			Documents: map[string]string{
				"extras": "g.extras",
			},
			Correlation: "eval_grades g where g.experiment_id = e.id",
		},
		"step": {
			Documents: map[string]string{
				"input":  "st.input",
				"output": "st.output",
				"extras": "st.extras",
			},
			Correlation: "eval_steps st where st.experiment_id = e.id",
		},
	}, func(f *search.FieldDefinition) (search.ResolvedExpression, error) {
		switch f.Name {
		case "dataset", "evaluation":
			return search.Text("e.evaluation"), nil
		case "name":
			return search.Text("e.name"), nil
		case "source":
			return search.Text("e.source"), nil
		case "sourceEvalID", "source_eval_id":
			return search.Text("e.source_eval_id"), nil
		case "sourcePath", "source_path":
			return search.Text("e.source_path"), nil
		case "model":
			return search.Text("e.model"), nil
		case "agent":
			return search.Text("e.agent"), nil
		case "promptVariant", "prompt_variant":
			return search.Text("e.prompt_variant"), nil
		case "costCurrency", "cost_currency":
			return search.Text("e.cost_currency"), nil
		case "cost", "totalCost", "total_cost":
			return search.ResolvedExpression{SQL: "e.cost", OperandMode: search.AttributeDoubleOperand}, nil
		case "inputTokens", "input_tokens":
			return search.NativeInteger("e.input_tokens"), nil
		case "outputTokens", "output_tokens":
			return search.NativeInteger("e.output_tokens"), nil
		case "totalTokens", "total_tokens":
			return search.NativeInteger("e.total_tokens"), nil
		case "duration":
			return search.Duration("e.duration"), nil
		case "startTime", "start_time":
			return search.Timestamp("e.start_time"), nil
		case "endTime", "end_time":
			return search.Timestamp("e.end_time"), nil
		case "observedTimestamp", "observed_timestamp":
			return search.Timestamp("e.observed_timestamp"), nil
		case "case.name":
			return search.Text("c.name"), nil
		case "case.sourceCaseID", "case.source_case_id":
			return search.Text("c.source_case_id"), nil
		case "case.ordinal":
			return search.NativeInteger("c.ordinal"), nil
		case "result.status":
			return search.Text("r.status"), nil
		case "result.errorMessage", "result.error_message":
			return search.Text("r.error_message"), nil
		case "result.duration":
			return search.Duration("r.duration"), nil
		case "result.repeatIndex", "result.repeat_index":
			return search.NativeInteger("r.repeat_index"), nil
		case "result.ordinal":
			return search.NativeInteger("r.ordinal"), nil
		case "result.inputTokens", "result.input_tokens":
			return search.NativeInteger("r.input_tokens"), nil
		case "result.outputTokens", "result.output_tokens":
			return search.NativeInteger("r.output_tokens"), nil
		case "result.totalTokens", "result.total_tokens":
			return search.NativeInteger("r.total_tokens"), nil
		case "result.cost":
			return search.ResolvedExpression{SQL: "r.cost", OperandMode: search.AttributeDoubleOperand}, nil
		case "grade.name":
			return search.Text("g.name"), nil
		case "grade.grader":
			return search.Text("g.grader"), nil
		case "grade.explanation":
			return search.Text("g.explanation"), nil
		case "grade.passed":
			return search.Boolean("g.passed"), nil
		case "grade.score":
			return search.ResolvedExpression{SQL: "g.score", OperandMode: search.AttributeDoubleOperand}, nil
		case "step.kind":
			return search.Text("st.kind"), nil
		case "step.name":
			return search.Text("st.name"), nil
		case "step.status":
			return search.Text("st.status"), nil
		case "step.errorMessage", "step.error_message":
			return search.Text("st.error_message"), nil
		case "step.hasError", "step.has_error":
			return search.Boolean(fmt.Sprintf(isStepErrorSQL, "st", "st", "st")), nil
		case "step.errorPattern", "step.error_pattern":
			return search.Text(evalStepErrorCanonicalPatternSQL("st")), nil
		case "step.ordinal":
			return search.NativeInteger("st.ordinal"), nil
		case "step.duration":
			return search.Duration("st.duration"), nil
		case "step.inputTokens", "step.input_tokens":
			return search.NativeInteger("st.input_tokens"), nil
		case "step.outputTokens", "step.output_tokens":
			return search.NativeInteger("st.output_tokens"), nil
		case "step.totalTokens", "step.total_tokens":
			return search.NativeInteger("st.total_tokens"), nil
		case "step.cost":
			return search.ResolvedExpression{SQL: "st.cost", OperandMode: search.AttributeDoubleOperand}, nil
		default:
			return search.ResolvedExpression{}, fmt.Errorf("unknown evaluation field %q: %w", f.Name, search.ErrInvalidQuery)
		}
	}, search.RejectUnindexedText)
}

func combineSearchQuery(opts ListRunsOptions) *search.QueryNode {
	trimmed := strings.TrimSpace(opts.Search)
	var textNode *search.QueryNode
	if trimmed != "" {
		textNode = &search.QueryNode{
			Type:  "text",
			Query: &search.Query{FieldOperator: "CONTAINS", Value: trimmed},
		}
	}
	if opts.Query == nil {
		return textNode
	}
	if textNode == nil {
		return opts.Query
	}
	return &search.QueryNode{
		Type: "group",
		Group: &search.QueryGroup{
			LogicalOperator: "AND",
			Children:        []search.QueryNode{*opts.Query, *textNode},
		},
	}
}

type runRollupQueryOpts struct {
	singleRunID         string
	matchedIDs          []string
	datasets            []string
	limit               int
	includeDetailHeader bool
}

func buildRunRollupPlan(opts runRollupQueryOpts) (string, []any) {
	var args []any
	bind := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args))
	}

	idWhere := "true"
	expRevExpr := "row_number() over (partition by er.id order by er.received_order desc) as exp_rev"
	stepSourceSQL := `from eval_step_rows s
    join target_experiments te on te.id = s.experiment_id`
	if opts.singleRunID != "" {
		idParam := bind(opts.singleRunID)
		idWhere = "er.id = " + idParam + "::uuid"
		expRevExpr = "row_number() over (order by er.received_order desc) as exp_rev"
		stepSourceSQL = `from eval_step_rows s
    where s.experiment_id = ` + idParam + `::uuid`
	} else if len(opts.matchedIDs) > 0 {
		idWhere = "er.id in (select id from uuid_list(" + bind(opts.matchedIDs) + "))"
	}

	latestEvalCol := ""
	datasetWhereClause := ""
	if len(opts.datasets) > 0 {
		latestEvalCol = `
               first_value(er.evaluation) over (partition by er.id order by er.received_order desc) as latest_evaluation,`
		datasetWhereClause = `
    where latest_evaluation = any(` + bind(opts.datasets) + `::varchar[])`
	}

	limitClause := ""
	if opts.limit > 0 {
		limitClause = ` limit ` + bind(opts.limit)
	}

	detailRecordCols := ""
	detailRankedCols := ""
	detailTargetCols := ""
	detailAssembledCols := ""
	detailSelectCols := ""
	var excludeCols []string
	if opts.includeDetailHeader {
		detailRecordCols = `
           trace_id,
           span_id,`
		detailRankedCols = `
               er.trace_id,
               er.span_id,`
		detailTargetCols = `
           tr.trace_id,
           tr.span_id,`
		detailAssembledCols = `,
           te.trace_id,
           te.span_id,
           te.config,
           te.metadata`
		detailSelectCols = `,
       trace_id_wire(trace_id),
       case when span_id is null then null else span_id_wire(span_id) end,
       case when config is null then null else otel_value_json(config)::varchar end,
       case when metadata is null then null else otel_value_json(metadata)::varchar end`
	} else {
		excludeCols = []string{"config", "metadata"}
	}

	targetExpInnerSQL := `select tr.id,
           tr.evaluation,
           tr.name,
           tr.source,
           tr.source_eval_id,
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
           tr.cost_currency,` + detailTargetCols + `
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
           cost_currency,` + detailRecordCols + `
           case when exp_rev = 1 then summary_grades else null end as summary_grades,
           cases,
           results,
           grades
    from (
        select er.id,
               er.record_id,
               er.received_order,
               ` + expRevExpr + `,` + latestEvalCol + `
               er.evaluation,
               er.name,
               er.source,
               er.source_eval_id,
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
               er.cost_currency,` + detailRankedCols + `
               er.summary_grades,
               list_transform(er.cases, lambda c: struct_pack(id := c.id)) as cases,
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
    ` + wrapWithReasoningEffortSQL(targetExpInnerSQL, excludeCols...) + `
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
           raw_c.c.id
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
           ((r.error_message is not null and trim(r.error_message) <> '') or
            lower(coalesce(r.status, '')) in ('error', 'errored', 'crashed', 'timeout')) as is_error,
           case
               when rpg.passed is not null then rpg.passed
               when lower(coalesce(r.status, '')) in ('pass', 'passed') then true
               when lower(coalesce(r.status, '')) in ('fail', 'failed') then false
               else null
           end as effective_passed,
           rpg.score as primary_score,
           r.start_time,
           r.end_time,
           r.duration,
           r.input_tokens,
           r.output_tokens,
           case
               when r.total_tokens is not null then r.total_tokens::hugeint
               when r.input_tokens is not null or r.output_tokens is not null
                   then coalesce(r.input_tokens::hugeint, 0::hugeint) + coalesce(r.output_tokens::hugeint, 0::hugeint)
               else null::hugeint
           end as effective_total_tokens,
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
               lower(coalesce(s.kind, '')) = 'tool' and
               ((s.error_message is not null and trim(s.error_message) <> '') or
                lower(coalesce(s.status, '')) in ('error', 'errored', 'fail', 'failed'))
           ), false) as has_tool_error
    ` + stepSourceSQL + `
    group by s.experiment_id
),
assembled as (
    select te.id,
           te.evaluation,
           te.name,
           te.source,
           te.source_eval_id,
           te.model,
           te.agent,
           te.prompt_variant,
           te.reasoning_effort,
           te.observed_timestamp,
           coalesce(te.start_time, rt.min_start_time) as start_time,
           coalesce(te.end_time, rt.max_end_time) as end_time,
           coalesce(te.start_time, rt.min_start_time, te.observed_timestamp) as effective_time,
           case
               when te.duration is not null then te.duration::hugeint
               else rt.sum_duration
           end as duration,
           te.duration::hugeint as stored_duration,
           rt.sum_duration as computed_duration,
           case
               when te.duration is not null then 'stored'
               when rt.sum_duration is not null then 'computed'
               else 'none'
           end as duration_source,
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
           case
               when te.cost is not null then 'stored'
               when coalesce(rt.currency_count, 0) <= 1 and rt.sum_cost is not null then 'computed'
               else 'none'
           end as cost_source,
           coalesce(nullif(trim(te.cost_currency), ''), rt.single_currency) as cost_currency,
           coalesce(ct.case_count, 0)::bigint as case_count,
           coalesce(rt.result_count, 0)::bigint as result_count,
           case
               when coalesce(ct.case_count, 0) > 0 and coalesce(ct.unrun_cases, 0) = 0 and ct.min_repeats = ct.max_repeats and ct.min_repeats > 1
                   then ct.min_repeats
               else null
           end as repeat_count,
           ct.min_repeats as min_repeats,
           ct.max_repeats as max_repeats,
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
           coalesce(st.tool_call_count, 0)::bigint as tool_call_count,
           coalesce(st.has_tool_error, false) as has_tool_error,
           coalesce(prg.metric_name, psg.metric_name) as primary_metric_name,
           case
               when prg.metric_name is not null then ct.mean_primary_score
               else psg.first_score
           end as primary_metric_mean,
           psg.first_passed as summary_first_passed` + detailAssembledCols + `
    from target_experiments te
    left join result_totals rt on rt.experiment_id = te.id
    left join case_totals ct on ct.experiment_id = te.id
    left join primary_result_grader prg on prg.experiment_id = te.id
    left join primary_summary_grader psg on psg.experiment_id = te.id
    left join step_totals st on st.experiment_id = te.id
)
select id::varchar,
       evaluation,
       name,
       source,
       source_eval_id,
       model,
       agent,
       prompt_variant,
       reasoning_effort,
       observed_timestamp::varchar,
       start_time::varchar,
       end_time::varchar,
       duration::varchar,
       stored_duration::varchar,
       computed_duration::varchar,
       duration_source,
       input_tokens::varchar,
       output_tokens::varchar,
       total_tokens::varchar,
       total_cost,
       stored_cost,
       computed_cost,
       cost_source,
       cost_currency,
       case_count,
       result_count,
       repeat_count,
       min_repeats,
       max_repeats,
       case
           when case_count = 0 and has_pass_rule then 'summary'
           when case_count = 0 or result_count = 0 then 'none'
           when unrun_case_count > 0 and coalesce(max_repeats, 0) > 1 then 'partial'
           when min_repeats = 1 and max_repeats = 1 then 'single'
           when min_repeats = max_repeats and min_repeats > 1 then 'uniform'
           when min_repeats <> max_repeats then 'partial'
           else 'none'
       end as repeat_scope,
       passed_count,
       failed_count,
       error_count,
       graded_case_count,
       ungraded_case_count,
       unrun_case_count,
       graded_result_count,
       ungraded_result_count,
       error_result_count,
       has_pass_rule,
       has_error,
       case
           when has_pass_rule and case_count > 0 then passed_count::double / case_count::double
           when has_pass_rule and case_count = 0 then case when summary_first_passed is true then 1.0::double else 0.0::double end
           else null::double
       end as pass_rate,
       case
           when has_pass_rule and graded_case_count > 0 then pass_at_1_mean
           when has_pass_rule and case_count = 0 then case when summary_first_passed is true then 1.0::double else 0.0::double end
           else null::double
       end as pass_at_1,
       case
           when has_pass_rule and graded_case_count > 0 then passed_count::double / graded_case_count::double
           when has_pass_rule and case_count = 0 then case when summary_first_passed is true then 1.0::double else 0.0::double end
           else null::double
       end as pass_pow_k,
       case
           when has_pass_rule and graded_case_count > 0 then passed_any_cases::double / graded_case_count::double
           when has_pass_rule and case_count = 0 then case when summary_first_passed is true then 1.0::double else 0.0::double end
           else null::double
       end as pass_at_k,
       tool_call_count,
       has_tool_error,
       primary_metric_name,
       primary_metric_mean` + detailSelectCols + `
from assembled
order by effective_time desc,
         observed_timestamp desc,
         id::varchar asc` + limitClause

	return sqlText, args
}

func queryExperimentIDs(ctx context.Context, db *sql.DB, query string, args []any) ([]string, error) {
	idRows, qErr := db.QueryContext(ctx, query, args...)
	if qErr != nil {
		return nil, qErr
	}
	var ids []string
	for idRows.Next() {
		var id string
		if sErr := idRows.Scan(&id); sErr != nil {
			_ = idRows.Close()
			return nil, sErr
		}
		ids = append(ids, id)
	}
	if rErr := idRows.Err(); rErr != nil {
		_ = idRows.Close()
		return nil, rErr
	}
	if cErr := idRows.Close(); cErr != nil {
		return nil, cErr
	}
	return ids, nil
}

var errEvalQueryBuild = errors.New("eval search query build")

const maxExperimentVerifyBatch = 64

func verifyExperimentBatch(
	ctx context.Context,
	db *sql.DB,
	queryNode *search.QueryNode,
	ids []string,
	mode searchindex.StepVerifyMode,
) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	// Payload scans and correlated AND/NOT queries evaluate one experiment at a time
	// so DuckDB pushes limit 1 onto single-run tables instead of DelimJoining across runs.
	if mode == searchindex.StepVerifyPayloadOnly || mode == searchindex.StepVerifyFull || !searchindex.CanUseSplitExperimentStepVerify(queryNode) {
		var matched []string
		for _, eid := range ids {
			cte, where, searchArgs, buildErr := searchindex.BuildSearchSQLWithOptions(
				queryNode,
				evalSearchResolver(),
				"e.id = try_cast($1 as uuid)",
				[]search.NamedParam{{Name: "exp_id", Value: eid}},
				"experiment",
				"search_record.root_key = e.id::varchar",
				nil,
				searchindex.SearchOptions{
					TargetExperimentExpr: "try_cast($1 as uuid)",
					StepVerifyMode:       mode,
				},
			)
			if buildErr != nil {
				return nil, fmt.Errorf("%w: %w", errEvalQueryBuild, buildErr)
			}
			hit, err := queryExperimentIDs(ctx, db, cte+` select e.id::varchar from eval_experiments e where `+where, searchArgs)
			if err != nil {
				return nil, err
			}
			matched = append(matched, hit...)
		}
		return matched, nil
	}

	var matched []string
	for start := 0; start < len(ids); start += maxExperimentVerifyBatch {
		end := min(start+maxExperimentVerifyBatch, len(ids))
		batch := ids[start:end]
		cte, where, searchArgs, buildErr := searchindex.BuildSearchSQLWithOptions(
			queryNode,
			evalSearchResolver(),
			"e.id in (select id from uuid_list($1))",
			[]search.NamedParam{{Name: "exp_ids", Value: batch}},
			"experiment",
			"search_record.root_key = e.id::varchar",
			nil,
			searchindex.SearchOptions{
				TargetExperimentListExpr: "(select id from uuid_list($1))",
				StepVerifyMode:           mode,
			},
		)
		if buildErr != nil {
			return nil, fmt.Errorf("%w: %w", errEvalQueryBuild, buildErr)
		}
		hits, err := queryExperimentIDs(ctx, db, cte+` select e.id::varchar from eval_experiments e where `+where, searchArgs)
		if err != nil {
			return nil, err
		}
		matched = append(matched, hits...)
	}
	return matched, nil
}

func unmatchedExperimentIDs(candidates, confirmed []string) []string {
	if len(confirmed) == 0 {
		return candidates
	}
	seen := make(map[string]struct{}, len(confirmed))
	for _, id := range confirmed {
		seen[id] = struct{}{}
	}
	remaining := make([]string, 0, len(candidates))
	for _, id := range candidates {
		if _, ok := seen[id]; !ok {
			remaining = append(remaining, id)
		}
	}
	return remaining
}

func findMatchingExperimentIDs(ctx context.Context, db *sql.DB, queryNode *search.QueryNode) ([]string, error) {
	if !searchindex.NeedsExperimentVerify(queryNode) {
		cte, where, searchArgs, buildErr := searchindex.BuildSearchSQL(
			queryNode,
			evalSearchResolver(),
			"true",
			nil,
			"experiment",
			"search_record.root_key = e.id::varchar",
		)
		if buildErr != nil {
			return nil, fmt.Errorf("%w: %w", errEvalQueryBuild, buildErr)
		}
		return queryExperimentIDs(ctx, db, cte+` select e.id::varchar from eval_experiments e where `+where, searchArgs)
	}

	pfCTE, pfWhere, pfArgs, pfErr := searchindex.BuildSearchSQLWithOptions(
		queryNode,
		evalSearchResolver(),
		"true",
		nil,
		"experiment",
		"search_record.root_key = e.id::varchar",
		nil,
		searchindex.SearchOptions{RootPrefilterOnly: true},
	)
	if pfErr != nil {
		return nil, fmt.Errorf("%w: %w", errEvalQueryBuild, pfErr)
	}
	cands, err := queryExperimentIDs(ctx, db, pfCTE+` select e.id::varchar from eval_experiments e where `+pfWhere, pfArgs)
	if err != nil || len(cands) == 0 {
		return cands, err
	}

	if !searchindex.CanUseSplitExperimentStepVerify(queryNode) {
		if searchindex.CanUseScalarExperimentPreVerify(queryNode) {
			matched, err := verifyExperimentBatch(ctx, db, queryNode, cands, searchindex.StepVerifyScalarOnly)
			if err != nil {
				return nil, err
			}
			unmatched := unmatchedExperimentIDs(cands, matched)
			if len(unmatched) == 0 {
				return matched, nil
			}
			fullMatched, err := verifyExperimentBatch(ctx, db, queryNode, unmatched, searchindex.StepVerifyFull)
			if err != nil {
				return nil, err
			}
			return append(matched, fullMatched...), nil
		}
		return verifyExperimentBatch(ctx, db, queryNode, cands, searchindex.StepVerifyFull)
	}

	// Pass 1 checks experiments, grades, cases, results, and eval_step_rows without touching eval_step_payloads.
	matched, err := verifyExperimentBatch(ctx, db, queryNode, cands, searchindex.StepVerifyScalarOnly)
	if err != nil {
		return nil, err
	}
	unmatched := unmatchedExperimentIDs(cands, matched)
	if len(unmatched) == 0 {
		return matched, nil
	}

	// Pass 2 checks only eval_step_payloads directly without joining eval_step_rows.
	payloadMatched, err := verifyExperimentBatch(ctx, db, queryNode, unmatched, searchindex.StepVerifyPayloadOnly)
	if err != nil {
		return nil, err
	}
	matched = append(matched, payloadMatched...)
	unmatched = unmatchedExperimentIDs(unmatched, payloadMatched)
	if len(unmatched) == 0 || !searchindex.QueryHasMultiWordText(queryNode) {
		return matched, nil
	}

	// Pass 3 handles phrases split between scalar step columns and variant payload columns.
	splitMatched, err := verifyExperimentBatch(ctx, db, queryNode, unmatched, searchindex.StepVerifyFull)
	if err != nil {
		return nil, err
	}
	return append(matched, splitMatched...), nil
}

// SearchRuns is an alias for ListRuns supporting structured and text search.
func SearchRuns(ctx context.Context, st *store.Store, opts ListRunsOptions) ([]RunSummary, error) {
	return ListRuns(ctx, st, opts)
}

// ListRuns returns Run summaries ordered newest-first, with optional dataset and search filtering.
func ListRuns(ctx context.Context, st *store.Store, opts ListRunsOptions) ([]RunSummary, error) {
	queryNode := combineSearchQuery(opts)
	cleanedDatasets := make([]string, 0, len(opts.Datasets))
	for _, ds := range opts.Datasets {
		if trimmed := strings.TrimSpace(ds); trimmed != "" {
			cleanedDatasets = append(cleanedDatasets, trimmed)
		}
	}

	var runs []RunSummary
	err := st.WithDBRead(func(db *sql.DB) error {
		var matchedIDs []string
		if queryNode != nil {
			var findErr error
			matchedIDs, findErr = findMatchingExperimentIDs(ctx, db, queryNode)
			if findErr != nil {
				return findErr
			}
			if len(matchedIDs) == 0 {
				runs = []RunSummary{}
				return nil
			}
		}

		sqlQuery, args := buildRunRollupPlan(runRollupQueryOpts{
			matchedIDs: matchedIDs,
			datasets:   cleanedDatasets,
			limit:      opts.Limit,
		})

		rows, err := db.QueryContext(ctx, sqlQuery, args...)
		if err != nil {
			return err
		}
		runList := []RunSummary{}
		runIndexByID := map[string]int{}
		var runIDs []string
		for rows.Next() {
			item, sErr := scanRunSummary(rows)
			if sErr != nil {
				_ = rows.Close()
				return sErr
			}
			runIndexByID[item.ID] = len(runList)
			runIDs = append(runIDs, item.ID)
			runList = append(runList, item)
		}
		if rErr := rows.Err(); rErr != nil {
			_ = rows.Close()
			return rErr
		}
		if cErr := rows.Close(); cErr != nil {
			return cErr
		}

		if len(runIDs) > 0 {
			sgByExp, sgErr := loadSummaryGradesByExperiments(ctx, db, runIDs)
			if sgErr != nil {
				return sgErr
			}
			for expID, grades := range sgByExp {
				if idx, ok := runIndexByID[expID]; ok {
					runList[idx].SummaryGrades = grades
				}
			}
		}
		runs = runList
		return nil
	})
	return runs, err
}

func loadSummaryGradesByExperiments(ctx context.Context, db *sql.DB, expIDs []string) (map[string][]GradeDetail, error) {
	rows, err := db.QueryContext(ctx, `select
		sg.experiment_id::varchar,
		sg.g.id::varchar,
		sg.g.source_grade_id,
		sg.g.name,
		sg.g.grader,
		sg.g.passed,
		sg.g.score,
		sg.g.explanation,
		trace_id_wire(sg.g.trace_id),
		case when sg.g.span_id is null then null else span_id_wire(sg.g.span_id) end,
		sg.g.observed_timestamp::varchar,
		case when sg.g.extras is null then null else otel_value_json(sg.g.extras)::varchar end
	from (
		select id as experiment_id,
		       unnest(summary_grades) as g,
		       generate_subscripts(summary_grades, 1) as ord
		from (
			select id, summary_grades
			from eval_records
			where id in (select id from uuid_list($1))
			qualify row_number() over(partition by id order by received_order desc) = 1
		) latest_e
	) sg
	order by sg.experiment_id::varchar asc, sg.ord asc`, expIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string][]GradeDetail{}
	for rows.Next() {
		var (
			expID string
			gd    GradeDetail
		)
		if sErr := scanGradeDetail(rows, &expID, &gd); sErr != nil {
			return nil, sErr
		}
		out[expID] = append(out[expID], gd)
	}
	if rErr := rows.Err(); rErr != nil {
		return nil, rErr
	}
	return out, nil
}

func loadSummaryGradesForRun(ctx context.Context, db *sql.DB, expID string) ([]GradeDetail, error) {
	rows, err := db.QueryContext(ctx, `select
		sg.experiment_id::varchar,
		sg.g.id::varchar,
		sg.g.source_grade_id,
		sg.g.name,
		sg.g.grader,
		sg.g.passed,
		sg.g.score,
		sg.g.explanation,
		trace_id_wire(sg.g.trace_id),
		case when sg.g.span_id is null then null else span_id_wire(sg.g.span_id) end,
		sg.g.observed_timestamp::varchar,
		case when sg.g.extras is null then null else otel_value_json(sg.g.extras)::varchar end
	from (
		select id as experiment_id,
		       unnest(summary_grades) as g,
		       generate_subscripts(summary_grades, 1) as ord
		from (
			select id, summary_grades
			from eval_records
			where id = $1::uuid
			qualify row_number() over(order by received_order desc) = 1
		) latest_e
	) sg
	order by sg.ord asc`, expID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	grades := []GradeDetail{}
	for rows.Next() {
		var (
			ownerID string
			gd      GradeDetail
		)
		if sErr := scanGradeDetail(rows, &ownerID, &gd); sErr != nil {
			return nil, sErr
		}
		grades = append(grades, gd)
	}
	if rErr := rows.Err(); rErr != nil {
		return nil, rErr
	}
	return grades, nil
}

// GetRun returns the full single-Run header plus ordered Test cases, executions,
// attached grades, and chronological steps.
func GetRun(ctx context.Context, st *store.Store, runID string) (*RunDetail, error) {
	parsed, err := uuid.Parse(runID)
	if err != nil {
		return nil, fmt.Errorf("%w %q: %w", ErrInvalidRunID, runID, err)
	}
	canonical := parsed.String()

	var detail *RunDetail
	err = st.WithDBRead(func(db *sql.DB) error {
		summary, traceID, spanID, config, metadata, found, listErr := queryRunHeaderByID(ctx, db, canonical)
		if listErr != nil {
			return listErr
		}
		if !found {
			return ErrRunNotFound
		}

		cases, caseIndexByID, cErr := loadCasesForRun(ctx, db, canonical)
		if cErr != nil {
			return cErr
		}

		resultsByCase, resultRefByID, rErr := loadResultsForRun(ctx, db, canonical)
		if rErr != nil {
			return rErr
		}

		graderOrder, gErr := attachGradesForRun(ctx, db, canonical, resultRefByID)
		if gErr != nil {
			return gErr
		}
		if len(graderOrder) == 0 && len(summary.SummaryGrades) > 0 {
			seen := map[string]bool{}
			for _, sg := range summary.SummaryGrades {
				if !seen[sg.Name] {
					seen[sg.Name] = true
					graderOrder = append(graderOrder, sg.Name)
				}
			}
		}

		if sErr := attachStepsForRun(ctx, db, canonical, resultRefByID); sErr != nil {
			return sErr
		}

		comparableIDs := []string{}
		if len(cases) > 0 {
			var compErr error
			comparableIDs, compErr = loadComparableRunIDs(ctx, db, canonical)
			if compErr != nil {
				return compErr
			}
		}

		for cid, resSlice := range resultsByCase {
			cIdx, ok := caseIndexByID[cid]
			if !ok {
				continue
			}
			cases[cIdx].Results = resSlice
			for _, r := range resSlice {
				if r.HasError {
					cases[cIdx].HasError = true
				}
				cases[cIdx].ToolCallCount += r.ToolCallCount
				if r.HasToolError {
					cases[cIdx].HasToolError = true
				}
			}
		}

		detail = &RunDetail{
			RunSummary:       summary,
			TraceID:          nullStringPtr(traceID),
			SpanID:           nullStringPtr(spanID),
			Config:           nullRawJSON(config),
			Metadata:         nullRawJSON(metadata),
			Graders:          graderOrder,
			ComparableRunIDs: comparableIDs,
			Cases:            cases,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return detail, nil
}

func scanRunSummaryWithExtra(rows *sql.Rows, extra ...any) (RunSummary, error) {
	var (
		item              RunSummary
		sourceEvalID      sql.NullString
		model             sql.NullString
		agent             sql.NullString
		promptVariant     sql.NullString
		reasoningEffort   sql.NullString
		startTime         sql.NullString
		endTime           sql.NullString
		duration          sql.NullString
		storedDuration    sql.NullString
		computedDuration  sql.NullString
		inputTokens       sql.NullString
		outputTokens      sql.NullString
		totalTokens       sql.NullString
		cost              sql.NullFloat64
		storedCost        sql.NullFloat64
		computedCost      sql.NullFloat64
		costCurrency      sql.NullString
		repeatCount       sql.NullInt64
		minRepeats        sql.NullInt64
		maxRepeats        sql.NullInt64
		passRate          sql.NullFloat64
		passAt1           sql.NullFloat64
		passPowK          sql.NullFloat64
		passAtK           sql.NullFloat64
		primaryMetricName sql.NullString
		primaryMeanScore  sql.NullFloat64
	)
	dests := []any{
		&item.ID,
		&item.Dataset,
		&item.Name,
		&item.Source,
		&sourceEvalID,
		&model,
		&agent,
		&promptVariant,
		&reasoningEffort,
		&item.ObservedTimestamp,
		&startTime,
		&endTime,
		&duration,
		&storedDuration,
		&computedDuration,
		&item.DurationSource,
		&inputTokens,
		&outputTokens,
		&totalTokens,
		&cost,
		&storedCost,
		&computedCost,
		&item.CostSource,
		&costCurrency,
		&item.CaseCount,
		&item.ResultCount,
		&repeatCount,
		&minRepeats,
		&maxRepeats,
		&item.RepeatScope,
		&item.PassedCount,
		&item.FailedCount,
		&item.ErrorCount,
		&item.GradedCaseCount,
		&item.UngradedCaseCount,
		&item.UnrunCaseCount,
		&item.GradedResultCount,
		&item.UngradedResultCount,
		&item.ErrorResultCount,
		&item.HasPassRule,
		&item.HasError,
		&passRate,
		&passAt1,
		&passPowK,
		&passAtK,
		&item.ToolCallCount,
		&item.HasToolError,
		&primaryMetricName,
		&primaryMeanScore,
	}
	dests = append(dests, extra...)
	if err := rows.Scan(dests...); err != nil {
		return RunSummary{}, err
	}
	item.SourceEvalID = nullStringPtr(sourceEvalID)
	item.Model = nullStringPtr(model)
	item.Agent = nullStringPtr(agent)
	item.PromptVariant = nullStringPtr(promptVariant)
	item.ReasoningEffort = nullStringPtr(reasoningEffort)
	item.StartTime = nullStringPtr(startTime)
	item.EndTime = nullStringPtr(endTime)
	item.Duration = nullStringPtr(duration)
	item.StoredDuration = nullStringPtr(storedDuration)
	item.ComputedDuration = nullStringPtr(computedDuration)
	item.InputTokens = nullStringPtr(inputTokens)
	item.OutputTokens = nullStringPtr(outputTokens)
	item.TotalTokens = nullStringPtr(totalTokens)
	item.Cost = nullFloatPtr(cost)
	item.StoredCost = nullFloatPtr(storedCost)
	item.ComputedCost = nullFloatPtr(computedCost)
	item.CostCurrency = nullStringPtr(costCurrency)
	item.RepeatCount = nullIntPtr(repeatCount)
	item.MinRepeats = nullIntPtr(minRepeats)
	item.MaxRepeats = nullIntPtr(maxRepeats)
	item.PassRate = nullFloatPtr(passRate)
	item.PassAt1 = nullFloatPtr(passAt1)
	item.PassPowK = nullFloatPtr(passPowK)
	item.PassAtK = nullFloatPtr(passAtK)
	if primaryMetricName.Valid && primaryMetricName.String != "" {
		item.PrimaryMetric = &PrimaryMetric{
			Name:      primaryMetricName.String,
			MeanScore: nullFloatPtr(primaryMeanScore),
		}
	}
	item.SummaryGrades = []GradeDetail{}
	return item, nil
}

func scanRunSummary(rows *sql.Rows) (RunSummary, error) {
	return scanRunSummaryWithExtra(rows)
}

func queryRunHeaderByID(ctx context.Context, db *sql.DB, canonicalID string) (RunSummary, sql.NullString, sql.NullString, sql.NullString, sql.NullString, bool, error) {
	sqlQuery, args := buildRunRollupPlan(runRollupQueryOpts{
		singleRunID:         canonicalID,
		includeDetailHeader: true,
	})
	rows, err := db.QueryContext(ctx, sqlQuery, args...)
	if err != nil {
		return RunSummary{}, sql.NullString{}, sql.NullString{}, sql.NullString{}, sql.NullString{}, false, err
	}
	var (
		summary  RunSummary
		traceID  sql.NullString
		spanID   sql.NullString
		config   sql.NullString
		metadata sql.NullString
		found    bool
	)
	if rows.Next() {
		var sErr error
		summary, sErr = scanRunSummaryWithExtra(rows, &traceID, &spanID, &config, &metadata)
		if sErr != nil {
			_ = rows.Close()
			return RunSummary{}, sql.NullString{}, sql.NullString{}, sql.NullString{}, sql.NullString{}, false, sErr
		}
		found = true
	}
	if rErr := rows.Err(); rErr != nil {
		_ = rows.Close()
		return RunSummary{}, sql.NullString{}, sql.NullString{}, sql.NullString{}, sql.NullString{}, false, rErr
	}
	if cErr := rows.Close(); cErr != nil {
		return RunSummary{}, sql.NullString{}, sql.NullString{}, sql.NullString{}, sql.NullString{}, false, cErr
	}
	if !found {
		return RunSummary{}, sql.NullString{}, sql.NullString{}, sql.NullString{}, sql.NullString{}, false, nil
	}
	sg, sgErr := loadSummaryGradesForRun(ctx, db, canonicalID)
	if sgErr != nil {
		return RunSummary{}, sql.NullString{}, sql.NullString{}, sql.NullString{}, sql.NullString{}, false, sgErr
	}
	summary.SummaryGrades = sg
	return summary, traceID, spanID, config, metadata, true, nil
}

func loadCasesForRun(ctx context.Context, db *sql.DB, expID string) ([]CaseDetail, map[string]int, error) {
	rows, err := db.QueryContext(ctx, `select
		c.id::varchar,
		c.source_case_id,
		c.ordinal,
		c.name,
		case when c.input is null then null else otel_value_json(c.input)::varchar end,
		case when c.target is null then null else otel_value_json(c.target)::varchar end,
		case when c.metadata is null then null else otel_value_json(c.metadata)::varchar end
	from (
		select received_order, unnest(cases) as c
		from eval_records
		where id = $1::uuid
	) raw_cases
	qualify row_number() over(partition by c.id order by received_order desc) = 1
	order by c.ordinal asc nulls last, c.source_case_id asc nulls last, c.id::varchar asc`, expID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	cases := []CaseDetail{}
	indexByID := map[string]int{}
	for rows.Next() {
		var (
			item         CaseDetail
			sourceCaseID sql.NullString
			ordinal      sql.NullInt64
			name         sql.NullString
			inputJSON    sql.NullString
			targetJSON   sql.NullString
			metaJSON     sql.NullString
		)
		if sErr := rows.Scan(
			&item.ID,
			&sourceCaseID,
			&ordinal,
			&name,
			&inputJSON,
			&targetJSON,
			&metaJSON,
		); sErr != nil {
			return nil, nil, sErr
		}
		item.SourceCaseID = nullStringPtr(sourceCaseID)
		item.Ordinal = nullUint64Ptr(ordinal)
		item.Name = nullStringPtr(name)
		item.Input = nullRawJSON(inputJSON)
		item.Target = nullRawJSON(targetJSON)
		item.Metadata = nullRawJSON(metaJSON)
		item.Results = []ResultDetail{}
		indexByID[item.ID] = len(cases)
		cases = append(cases, item)
	}
	if rErr := rows.Err(); rErr != nil {
		return nil, nil, rErr
	}
	return cases, indexByID, nil
}

func loadComparableRunIDs(ctx context.Context, db *sql.DB, expID string) ([]string, error) {
	rows, err := db.QueryContext(ctx, `with base_records as materialized (
		select er.received_order,
		       er.evaluation,
		       row_number() over (order by er.received_order desc) as exp_rev,
		       list_transform(er.cases, lambda c: struct_pack(
		           id := c.id,
		           source_case_id := c.source_case_id
		       )) as cases
		from eval_records er
		where er.id = $1::uuid
	),
	base_exp as (
		select evaluation
		from base_records
		where exp_rev = 1
	),
	base_cases as materialized (
		select raw_c.c.id as case_id,
		       nullif(trim(raw_c.c.source_case_id), '') as source_key
		from (
			select received_order, unnest(cases) as c
			from base_records
		) raw_c
		qualify row_number() over(partition by raw_c.c.id order by raw_c.received_order desc) = 1
	),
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
	)
	select id
	from (
		select oc.experiment_id::varchar as id
		from other_cases oc
		join (select distinct case_id from base_cases) bc
		  on bc.case_id = oc.case_id
		union
		select oc.experiment_id::varchar as id
		from other_cases oc
		join other_exps oe on oe.id = oc.experiment_id
		join (
			select distinct bc.source_key, be.evaluation
			from base_cases bc
			cross join base_exp be
			where bc.source_key is not null
		) bs
		  on bs.source_key = oc.source_key
		where bs.evaluation = oe.evaluation
		   or trim(bs.evaluation) = ''
		   or trim(oe.evaluation) = ''
	) matched_runs
	order by id asc`, expID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	ids := []string{}
	for rows.Next() {
		var id string
		if sErr := rows.Scan(&id); sErr != nil {
			return nil, sErr
		}
		ids = append(ids, id)
	}
	if rErr := rows.Err(); rErr != nil {
		return nil, rErr
	}
	return ids, nil
}

func loadResultsForRun(ctx context.Context, db *sql.DB, expID string) (map[string][]ResultDetail, map[string]*ResultDetail, error) {
	rows, err := db.QueryContext(ctx, `select
		r.id::varchar,
		r.case_id::varchar,
		r.source_result_id,
		r.repeat_index,
		r.ordinal,
		r.status,
		r.error_message,
		((r.error_message is not null and trim(r.error_message) <> '') or
		 lower(coalesce(r.status, '')) in ('error', 'errored', 'crashed', 'timeout')) as has_error,
		case when r.output is null then null else otel_value_json(r.output)::varchar end,
		r.observed_timestamp::varchar,
		r.start_time::varchar,
		r.end_time::varchar,
		r.duration::varchar,
		r.input_tokens::varchar,
		r.output_tokens::varchar,
		case
			when r.total_tokens is not null then r.total_tokens::varchar
			when r.input_tokens is not null or r.output_tokens is not null
				then (coalesce(r.input_tokens::hugeint, 0::hugeint) + coalesce(r.output_tokens::hugeint, 0::hugeint))::varchar
			else null
		end,
		r.cost,
		nullif(trim(r.cost_currency), ''),
		trace_id_wire(r.trace_id),
		case when r.span_id is null then null else span_id_wire(r.span_id) end,
		case when r.extras is null then null else otel_value_json(r.extras)::varchar end
	from (
		select received_order, unnest(results) as r
		from eval_records
		where id = $1::uuid
	) raw_results
	qualify row_number() over(partition by r.id order by received_order desc) = 1
	order by r.case_id::varchar asc, r.repeat_index asc nulls first, r.ordinal asc nulls last, r.id::varchar asc`, expID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	flat := map[string][]ResultDetail{}
	for rows.Next() {
		var (
			item           ResultDetail
			sourceResultID sql.NullString
			repeatIndex    sql.NullInt64
			ordinal        sql.NullInt64
			status         sql.NullString
			errorMessage   sql.NullString
			outputJSON     sql.NullString
			observedTS     sql.NullString
			startTime      sql.NullString
			endTime        sql.NullString
			duration       sql.NullString
			inTok          sql.NullString
			outTok         sql.NullString
			totTok         sql.NullString
			cost           sql.NullFloat64
			costCurrency   sql.NullString
			traceID        sql.NullString
			spanID         sql.NullString
			extrasJSON     sql.NullString
		)
		if sErr := rows.Scan(
			&item.ID,
			&item.CaseID,
			&sourceResultID,
			&repeatIndex,
			&ordinal,
			&status,
			&errorMessage,
			&item.HasError,
			&outputJSON,
			&observedTS,
			&startTime,
			&endTime,
			&duration,
			&inTok,
			&outTok,
			&totTok,
			&cost,
			&costCurrency,
			&traceID,
			&spanID,
			&extrasJSON,
		); sErr != nil {
			return nil, nil, sErr
		}
		item.SourceResultID = nullStringPtr(sourceResultID)
		item.RepeatIndex = nullUint64Ptr(repeatIndex)
		item.Ordinal = nullUint64Ptr(ordinal)
		item.Status = nullStringPtr(status)
		item.ErrorMessage = nullStringPtr(errorMessage)
		item.Output = nullRawJSON(outputJSON)
		item.ObservedTimestamp = nullStringPtr(observedTS)
		item.StartTime = nullStringPtr(startTime)
		item.EndTime = nullStringPtr(endTime)
		item.Duration = nullStringPtr(duration)
		item.InputTokens = nullStringPtr(inTok)
		item.OutputTokens = nullStringPtr(outTok)
		item.TotalTokens = nullStringPtr(totTok)
		item.Cost = nullFloatPtr(cost)
		item.CostCurrency = nullStringPtr(costCurrency)
		item.TraceID = nullStringPtr(traceID)
		item.SpanID = nullStringPtr(spanID)
		item.Extras = nullRawJSON(extrasJSON)
		item.Grades = []GradeDetail{}
		item.Steps = []StepDetail{}

		flat[item.CaseID] = append(flat[item.CaseID], item)
	}
	if rErr := rows.Err(); rErr != nil {
		return nil, nil, rErr
	}

	byID := map[string]*ResultDetail{}
	for cid := range flat {
		s := flat[cid]
		for idx := range s {
			byID[s[idx].ID] = &s[idx]
		}
	}
	return flat, byID, nil
}

func attachGradesForRun(ctx context.Context, db *sql.DB, expID string, byID map[string]*ResultDetail) ([]string, error) {
	rows, err := db.QueryContext(ctx, `with run_records as materialized (
		select record_id,
		       received_order,
		       list_transform(results, lambda r: r.id) as result_ids,
		       grades
		from eval_records
		where id = $1::uuid
	),
	latest_result_records as materialized (
		select record_id, received_order, result_id
		from (
			select record_id, received_order, unnest(result_ids) as result_id
			from run_records
		) raw_results
		qualify row_number() over(partition by result_id order by received_order desc) = 1
	)
	select g_rows.g.result_id::varchar,
	       g_rows.g.id::varchar,
	       g_rows.g.source_grade_id,
	       g_rows.g.name,
	       g_rows.g.grader,
	       g_rows.g.passed,
	       g_rows.g.score,
	       g_rows.g.explanation,
	       trace_id_wire(g_rows.g.trace_id),
	       case when g_rows.g.span_id is null then null else span_id_wire(g_rows.g.span_id) end,
	       g_rows.g.observed_timestamp::varchar,
	       case when g_rows.g.extras is null then null else otel_value_json(g_rows.g.extras)::varchar end
	from (
		select record_id,
		       unnest(grades) as g,
		       generate_subscripts(grades, 1) as ord
		from run_records
	) g_rows
	join latest_result_records win
	  on win.record_id = g_rows.record_id and win.result_id = g_rows.g.result_id
	order by win.received_order asc, g_rows.ord asc`, expID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	graders := []string{}
	seenGraders := map[string]bool{}
	for rows.Next() {
		var (
			resID string
			gd    GradeDetail
		)
		if sErr := scanGradeDetail(rows, &resID, &gd); sErr != nil {
			return nil, sErr
		}
		if !seenGraders[gd.Name] {
			seenGraders[gd.Name] = true
			graders = append(graders, gd.Name)
		}
		if target, ok := byID[resID]; ok {
			target.Grades = append(target.Grades, gd)
		}
	}
	if rErr := rows.Err(); rErr != nil {
		return nil, rErr
	}
	return graders, nil
}

func attachStepsForRun(ctx context.Context, db *sql.DB, expID string, byID map[string]*ResultDetail) error {
	query := `with recursive run_step_rows as materialized (
		select s.experiment_id,
		       s.result_id,
		       s.id,
		       s.source_step_id,
		       s.parent_step_id,
		       s.turn_step_id,
		       s.ordinal,
		       s.step_order,
		       s.kind,
		       s.name,
		       s.status,
		       s.error_message,
		       s.observed_timestamp,
		       s.start_time,
		       s.end_time,
		       s.duration,
		       s.input_tokens,
		       s.output_tokens,
		       s.total_tokens,
		       s.cost,
		       s.cost_currency,
		       s.trace_id,
		       s.span_id
		from eval_step_rows s
		where s.experiment_id = $1::uuid
	),
	` + stepTreeFlatteningCTEsSQL("run_step_rows") + `
	select s.result_id::varchar,
	       s.id::varchar,
	       s.source_step_id,
	       w.resolved_parent_step_id,
	       w.resolved_turn_step_id,
	       w.depth::uinteger,
	       cc.child_count::bigint,
	       s.ordinal,
	       s.kind,
	       s.name,
	       s.status,
	       s.error_message,
	       ((s.error_message is not null and trim(s.error_message) <> '') or
	        lower(coalesce(s.status, '')) in ('error', 'errored', 'fail', 'failed')) as has_error,
	       case when p.input is null then null else otel_value_json(p.input)::varchar end,
	       case when p.output is null then null else otel_value_json(p.output)::varchar end,
	       s.observed_timestamp::varchar,
	       s.start_time::varchar,
	       s.end_time::varchar,
	       s.duration::varchar,
	       s.input_tokens::varchar,
	       s.output_tokens::varchar,
	       case
	           when s.total_tokens is not null then s.total_tokens::varchar
	           when s.input_tokens is not null or s.output_tokens is not null
	               then (coalesce(s.input_tokens::hugeint, 0::hugeint) + coalesce(s.output_tokens::hugeint, 0::hugeint))::varchar
	           else null
	       end,
	       s.cost,
	       nullif(trim(s.cost_currency), ''),
	       trace_id_wire(s.trace_id),
	       case when s.span_id is null then null else span_id_wire(s.span_id) end,
	       case when p.extras is null then null else otel_value_json(p.extras)::varchar end
	from run_step_rows s
	join walked_steps w
	  on w.experiment_id = s.experiment_id
	 and w.result_id = s.result_id
	 and w.id = s.id
	join step_child_counts cc
	  on cc.experiment_id = s.experiment_id
	 and cc.result_id = s.result_id
	 and cc.id = s.id
	left join eval_step_payloads p
	  on p.experiment_id = s.experiment_id
	 and p.step_id = s.id
	order by s.result_id::varchar asc, w.sort_path asc`

	rows, err := db.QueryContext(ctx, query, expID)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var (
			resID        string
			st           StepDetail
			sourceStepID sql.NullString
			parentStepID sql.NullString
			turnStepID   sql.NullString
			ordinal      sql.NullInt64
			kind         sql.NullString
			name         sql.NullString
			status       sql.NullString
			errorMessage sql.NullString
			inputJSON    sql.NullString
			outputJSON   sql.NullString
			observedTS   sql.NullString
			startTime    sql.NullString
			endTime      sql.NullString
			duration     sql.NullString
			inTok        sql.NullString
			outTok       sql.NullString
			totTok       sql.NullString
			cost         sql.NullFloat64
			costCurrency sql.NullString
			traceID      sql.NullString
			spanID       sql.NullString
			extrasJSON   sql.NullString
		)
		if sErr := rows.Scan(
			&resID,
			&st.ID,
			&sourceStepID,
			&parentStepID,
			&turnStepID,
			&st.Depth,
			&st.ChildCount,
			&ordinal,
			&kind,
			&name,
			&status,
			&errorMessage,
			&st.HasError,
			&inputJSON,
			&outputJSON,
			&observedTS,
			&startTime,
			&endTime,
			&duration,
			&inTok,
			&outTok,
			&totTok,
			&cost,
			&costCurrency,
			&traceID,
			&spanID,
			&extrasJSON,
		); sErr != nil {
			return sErr
		}
		st.SourceStepID = nullStringPtr(sourceStepID)
		st.ParentStepID = nullStringPtr(parentStepID)
		st.TurnStepID = nullStringPtr(turnStepID)
		st.Ordinal = nullUint64Ptr(ordinal)
		st.Kind = nullStringPtr(kind)
		st.Name = nullStringPtr(name)
		st.Status = nullStringPtr(status)
		st.ErrorMessage = nullStringPtr(errorMessage)
		st.Input = nullRawJSON(inputJSON)
		st.Output = nullRawJSON(outputJSON)
		st.ObservedTimestamp = nullStringPtr(observedTS)
		st.StartTime = nullStringPtr(startTime)
		st.EndTime = nullStringPtr(endTime)
		st.Duration = nullStringPtr(duration)
		st.InputTokens = nullStringPtr(inTok)
		st.OutputTokens = nullStringPtr(outTok)
		st.TotalTokens = nullStringPtr(totTok)
		st.Cost = nullFloatPtr(cost)
		st.CostCurrency = nullStringPtr(costCurrency)
		st.TraceID = nullStringPtr(traceID)
		st.SpanID = nullStringPtr(spanID)
		st.Extras = nullRawJSON(extrasJSON)

		if target, ok := byID[resID]; ok {
			target.Steps = append(target.Steps, st)
			if st.Kind != nil && strings.EqualFold(strings.TrimSpace(*st.Kind), "tool") {
				target.ToolCallCount++
				if st.HasError {
					target.HasToolError = true
				}
			}
		}
	}
	return rows.Err()
}

func scanGradeDetail(rows *sql.Rows, ownerID *string, gd *GradeDetail) error {
	var (
		sourceGradeID sql.NullString
		rawName       sql.NullString
		grader        sql.NullString
		passed        sql.NullBool
		score         sql.NullFloat64
		explanation   sql.NullString
		traceID       sql.NullString
		spanID        sql.NullString
		observedTS    sql.NullString
		extrasJSON    sql.NullString
	)
	if err := rows.Scan(
		ownerID,
		&gd.ID,
		&sourceGradeID,
		&rawName,
		&grader,
		&passed,
		&score,
		&explanation,
		&traceID,
		&spanID,
		&observedTS,
		&extrasJSON,
	); err != nil {
		return err
	}
	gd.SourceGradeID = nullStringPtr(sourceGradeID)
	gd.RawName = nullStringPtr(rawName)
	gd.Grader = nullStringPtr(grader)
	metricName := ""
	if rawName.Valid {
		metricName = strings.TrimSpace(rawName.String)
	}
	if metricName == "" && grader.Valid {
		metricName = strings.TrimSpace(grader.String)
	}
	if metricName == "" {
		metricName = "score"
	}
	gd.Name = metricName
	if passed.Valid {
		v := passed.Bool
		gd.Passed = &v
	}
	gd.Score = nullFloatPtr(score)
	gd.Explanation = nullStringPtr(explanation)
	gd.TraceID = nullStringPtr(traceID)
	gd.SpanID = nullStringPtr(spanID)
	gd.ObservedTimestamp = nullStringPtr(observedTS)
	gd.Extras = nullRawJSON(extrasJSON)
	return nil
}

func nullStringPtr(v sql.NullString) *string {
	if !v.Valid {
		return nil
	}
	s := v.String
	return &s
}

func nullFloatPtr(v sql.NullFloat64) *float64 {
	if !v.Valid {
		return nil
	}
	f := v.Float64
	return &f
}

func nullIntPtr(v sql.NullInt64) *int {
	if !v.Valid {
		return nil
	}
	i := int(v.Int64)
	return &i
}

func nullUint64Ptr(v sql.NullInt64) *uint64 {
	if !v.Valid || v.Int64 < 0 {
		return nil
	}
	u := uint64(v.Int64)
	return &u
}

func nullRawJSON(v sql.NullString) json.RawMessage {
	if !v.Valid || v.String == "" {
		return nil
	}
	return json.RawMessage(v.String)
}
