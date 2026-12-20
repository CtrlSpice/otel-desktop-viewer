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
	CTEs       string
	From       string
	Where      string
	HasStep    bool
	GroupExprs []string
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

// Aggregate counts matching logs grouped by built-in fields or attribute keys,
// with optional fixed-width time bucketing.
func Aggregate(
	ctx context.Context,
	db *sql.DB,
	timeRange timerange.TimeRange,
	criteria any,
	opts AggregateOptions,
) (json.RawMessage, error) {
	if len(opts.GroupBy) > maxLogAggregateGroupBy {
		return nil, fmt.Errorf("Aggregate: at most %d groupBy keys supported: %w", maxLogAggregateGroupBy, ErrInvalidLogQuery)
	}
	groupBy := make([]string, 0, len(opts.GroupBy))
	seen := make(map[string]bool, len(opts.GroupBy))
	for _, rawKey := range opts.GroupBy {
		key := strings.TrimSpace(rawKey)
		if key == "" {
			return nil, fmt.Errorf("Aggregate: groupBy keys cannot be empty: %w", ErrInvalidLogQuery)
		}
		if !seen[key] {
			seen[key] = true
			groupBy = append(groupBy, key)
		}
	}
	if opts.StepNs != nil && *opts.StepNs <= 0 {
		return nil, fmt.Errorf("Aggregate: stepNs must be positive: %w", ErrInvalidLogQuery)
	}
	limit := opts.Limit
	if limit == 0 {
		limit = defaultLogAggLimit
	}
	if limit < 1 || limit > maxLogAggregateLimit {
		return nil, fmt.Errorf("Aggregate: limit must be 1..%d: %w", maxLogAggregateLimit, ErrInvalidLogLimit)
	}

	var searchTree *search.QueryNode
	if criteria != nil {
		var err error
		searchTree, err = search.ParseQueryTree(criteria)
		if err != nil {
			return nil, fmt.Errorf("Aggregate: %w: %w", ErrInvalidLogQuery, err)
		}
	}

	cteSQL, whereClause, args, err := buildLogSQL(searchTree, timeRange)
	if err != nil {
		return nil, fmt.Errorf("Aggregate: %w: %w", ErrInvalidLogQuery, err)
	}

	var stepStr *string
	if opts.StepNs != nil {
		s := strconv.FormatInt(*opts.StepNs, 10)
		stepStr = &s
		args = append(args, uint64(*opts.StepNs), uint64(*opts.StepNs))
	}

	groupExprs := make([]string, len(groupBy))
	for i, key := range groupBy {
		switch key {
		case "service", "service.name":
			groupExprs[i] = "coalesce(l.service_name, '')"
		case "severity":
			groupExprs[i] = "case when l.severity_text <> '' then l.severity_text when l.severity_number >= 21 then 'FATAL' when l.severity_number >= 17 then 'ERROR' when l.severity_number >= 13 then 'WARN' when l.severity_number >= 9 then 'INFO' when l.severity_number >= 5 then 'DEBUG' when l.severity_number >= 1 then 'TRACE' else 'UNSPECIFIED' end"
		case "event", "event.name":
			groupExprs[i] = "coalesce(l.event_name, '')"
		case "traceId", "trace_id":
			groupExprs[i] = "coalesce(replace(l.trace_id::varchar, '-', ''), '(absent)')"
		case "spanId", "span_id":
			groupExprs[i] = "coalesce(nullif(span_id_wire(l.span_id), ''), '(absent)')"
		default:
			groupExprs[i] = "coalesce(case when l.attributes[?] is not null and variant_typeof(l.attributes[?]) <> 'VARIANT_NULL' then otel_value_text(l.attributes[?]) end, case when l.resource.attributes[?] is not null and variant_typeof(l.resource.attributes[?]) <> 'VARIANT_NULL' then otel_value_text(l.resource.attributes[?]) end, '(absent)')"
			args = append(args, key, key, key, key, key, key)
		}
	}

	args = append(args, limit+1, limit)
	for _, key := range groupBy {
		args = append(args, key)
	}

	sqlQuery, err := queries.Render(queries.AggregateLogs, aggregateLogsParams{
		CTEs:       cteSQL,
		From:       logSearchFrom,
		Where:      whereClause,
		HasStep:    opts.StepNs != nil,
		GroupExprs: groupExprs,
	})
	if err != nil {
		return nil, fmt.Errorf("Aggregate: %w: %w", ErrLogsStoreInternal, err)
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
