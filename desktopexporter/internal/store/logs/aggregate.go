package logs

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/queries"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/search"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/timerange"
)

const (
	maxLogAggregateGroupBy = 5
	defaultLogAggLimit     = int64(100)
	maxLogAggregateLimit   = int64(1000)
)

// AggregateOptions configures grouped log counting.
type AggregateOptions struct {
	GroupBy []string
	StepNs  *int64
	Limit   int64
}

type aggregateLogsParams struct {
	CTEs             string
	From             string
	Where            string
	StepParam        string
	ExtractedSelects []string
	TypeSelects      []string
	GroupExprs       []string
	GroupLabelParams []string
	LimitProbeParam  string
	LimitParam       string
}

type rawLogAggregate struct {
	Total     int64           `json:"total"`
	Truncated bool            `json:"truncated"`
	Groups    json.RawMessage `json:"groups"`
}

type logAggregateResponse struct {
	Total     int64           `json:"total"`
	GroupBy   []string        `json:"groupBy"`
	StepNs    *string         `json:"stepNs"`
	Truncated bool            `json:"truncated"`
	Groups    json.RawMessage `json:"groups"`
}

func buildAggregateQuery(
	timeRange timerange.TimeRange,
	criteria any,
	opts AggregateOptions,
) (sqlQuery string, args []any, groupBy []string, stepStr *string, err error) {
	if len(opts.GroupBy) > maxLogAggregateGroupBy {
		return "", nil, nil, nil, fmt.Errorf("Aggregate: at most %d groupBy keys supported: %w", maxLogAggregateGroupBy, ErrInvalidLogQuery)
	}
	groupBy = make([]string, 0, len(opts.GroupBy))
	seen := make(map[string]bool, len(opts.GroupBy))
	for _, rawKey := range opts.GroupBy {
		key := strings.TrimSpace(rawKey)
		if key == "" {
			return "", nil, nil, nil, fmt.Errorf("Aggregate: groupBy keys cannot be empty: %w", ErrInvalidLogQuery)
		}
		if !seen[key] {
			seen[key] = true
			groupBy = append(groupBy, key)
		}
	}
	if opts.StepNs != nil && *opts.StepNs <= 0 {
		return "", nil, nil, nil, fmt.Errorf("Aggregate: stepNs must be positive: %w", ErrInvalidLogQuery)
	}
	limit := opts.Limit
	if limit == 0 {
		limit = defaultLogAggLimit
	}
	if limit < 1 || limit > maxLogAggregateLimit {
		return "", nil, nil, nil, fmt.Errorf("Aggregate: limit must be 1..%d: %w", maxLogAggregateLimit, ErrInvalidLogLimit)
	}

	var searchTree *search.QueryNode
	if criteria != nil {
		searchTree, err = search.ParseQueryTree(criteria)
		if err != nil {
			return "", nil, nil, nil, fmt.Errorf("Aggregate: %w: %w", ErrInvalidLogQuery, err)
		}
	}

	cteSQL, whereClause, args, err := buildLogSQL(searchTree, timeRange)
	if err != nil {
		return "", nil, nil, nil, fmt.Errorf("Aggregate: %w: %w", ErrInvalidLogQuery, err)
	}

	bind := func(val any) string {
		args = append(args, val)
		return fmt.Sprintf("$%d", len(args))
	}

	stepParam := ""
	if opts.StepNs != nil {
		s := strconv.FormatInt(*opts.StepNs, 10)
		stepStr = &s
		stepParam = bind(uint64(*opts.StepNs))
	}

	hasAttr := false
	for _, key := range groupBy {
		switch key {
		case "service", "service.name", "severity", "event", "event.name", "traceId", "trace_id", "spanId", "span_id":
		default:
			hasAttr = true
		}
	}

	var extractedSelects []string
	var typeSelects []string
	groupExprs := make([]string, len(groupBy))
	groupLabelParams := make([]string, len(groupBy))
	addBuiltin := func(i int, expr string) {
		if hasAttr {
			bCol := fmt.Sprintf("b_%d", i)
			extractedSelects = append(extractedSelects, fmt.Sprintf("%s as %s", expr, bCol))
			typeSelects = append(typeSelects, bCol)
			groupExprs[i] = bCol
			return
		}
		groupExprs[i] = expr
	}

	for i, key := range groupBy {
		keyParam := bind(key)
		groupLabelParams[i] = keyParam
		switch key {
		case "service", "service.name":
			addBuiltin(i, "coalesce(l.service_name, '')")
		case "severity":
			addBuiltin(i, "case when l.severity_text <> '' then l.severity_text when l.severity_number >= 21 then 'FATAL' when l.severity_number >= 17 then 'ERROR' when l.severity_number >= 13 then 'WARN' when l.severity_number >= 9 then 'INFO' when l.severity_number >= 5 then 'DEBUG' when l.severity_number >= 1 then 'TRACE' else 'UNSPECIFIED' end")
		case "event", "event.name":
			addBuiltin(i, "coalesce(l.event_name, '')")
		case "traceId", "trace_id":
			addBuiltin(i, "coalesce(trace_id_wire(l.trace_id), '(absent)')")
		case "spanId", "span_id":
			addBuiltin(i, "coalesce(nullif(span_id_wire(l.span_id), ''), '(absent)')")
		default:
			aCol := fmt.Sprintf("a_%d", i)
			rCol := fmt.Sprintf("r_%d", i)
			atCol := fmt.Sprintf("at_%d", i)
			rtCol := fmt.Sprintf("rt_%d", i)
			extractedSelects = append(extractedSelects,
				fmt.Sprintf("l.attributes[%s] as %s", keyParam, aCol),
				fmt.Sprintf("l.resource.attributes[%s] as %s", keyParam, rCol),
			)
			typeSelects = append(typeSelects,
				aCol,
				rCol,
				fmt.Sprintf("variant_typeof(%s) as %s", aCol, atCol),
				fmt.Sprintf("variant_typeof(%s) as %s", rCol, rtCol),
			)
			groupExprs[i] = fmt.Sprintf(
				`coalesce(
					case
						when %s is not null and %s <> 'VARIANT_NULL' then
							case
								when %s = 'VARCHAR' or starts_with(%s, 'INT') or starts_with(%s, 'BOOL') then %s::varchar
								else otel_value_text(%s)
							end
					end,
					case
						when %s is not null and %s <> 'VARIANT_NULL' then
							case
								when %s = 'VARCHAR' or starts_with(%s, 'INT') or starts_with(%s, 'BOOL') then %s::varchar
								else otel_value_text(%s)
							end
					end,
					'(absent)'
				)`,
				aCol, atCol, atCol, atCol, atCol, aCol, aCol,
				rCol, rtCol, rtCol, rtCol, rtCol, rCol, rCol,
			)
		}
	}

	limitProbeParam := bind(limit + 1)
	limitParam := bind(limit)

	sqlQuery, err = queries.Render(queries.AggregateLogs, aggregateLogsParams{
		CTEs:             cteSQL,
		From:             logSearchFrom,
		Where:            whereClause,
		StepParam:        stepParam,
		ExtractedSelects: extractedSelects,
		TypeSelects:      typeSelects,
		GroupExprs:       groupExprs,
		GroupLabelParams: groupLabelParams,
		LimitProbeParam:  limitProbeParam,
		LimitParam:       limitParam,
	})
	if err != nil {
		return "", nil, nil, nil, fmt.Errorf("Aggregate: %w: %w", ErrLogsStoreInternal, err)
	}
	return sqlQuery, args, groupBy, stepStr, nil
}

// Aggregate counts matching logs grouped by built-in fields or attribute keys,
// with optional fixed-width time bucketing.
func Aggregate(
	ctx context.Context,
	db *sql.DB,
	timeRange timerange.TimeRange,
	criteria any,
	opts AggregateOptions,
) (json.RawMessage, error) {
	sqlQuery, args, groupBy, stepStr, err := buildAggregateQuery(timeRange, criteria, opts)
	if err != nil {
		return nil, err
	}

	var raw []byte
	if err := db.QueryRowContext(ctx, sqlQuery, args...).Scan(&raw); err != nil {
		return nil, fmt.Errorf("Aggregate: %w: %w", ErrLogsStoreInternal, err)
	}

	var parsed rawLogAggregate
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("Aggregate: %w: %w", ErrLogsStoreInternal, err)
	}
	if len(parsed.Groups) == 0 {
		parsed.Groups = json.RawMessage("[]")
	}

	encoded, err := json.Marshal(logAggregateResponse{
		Total:     parsed.Total,
		GroupBy:   groupBy,
		StepNs:    stepStr,
		Truncated: parsed.Truncated,
		Groups:    parsed.Groups,
	})
	if err != nil {
		return nil, fmt.Errorf("Aggregate: %w: %w", ErrLogsStoreInternal, err)
	}
	return json.RawMessage(encoded), nil
}
