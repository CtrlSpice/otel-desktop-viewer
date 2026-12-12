package stats

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/features"
)

var ErrStatsInternal = errors.New("stats store internal error")

// GetTraceSpanCount returns the total number of spans for a given trace.
func GetTraceSpanCount(ctx context.Context, db *sql.DB, traceID string) (int64, error) {
	var count int64
	err := db.QueryRowContext(ctx, `select count(*) from spans where trace_id = ?`, traceID).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("GetTraceSpanCount: %w: %w", ErrStatsInternal, err)
	}
	return count, nil
}

// GetStats returns aggregate counts across all telemetry signals as a single
// JSON object built entirely by DuckDB. sizeBytes and maxSizeBytes describe
// current storage usage and the retention cap (0 = retention disabled); they
// are measured by the caller because size lives outside the SQL schema.
func GetStats(ctx context.Context, db *sql.DB, sizeBytes int64, maxSizeBytes int64) (json.RawMessage, error) {
	query := `
		select cast(json_object(
			'storage', json_object(
				'sizeBytes',    ?::bigint,
				'maxSizeBytes', ?::bigint
			),
			'traces', (select json_object(
				'traceCount',   count(distinct trace_id),
				'spanCount',    count(*),
				-- Counted off the denormalized column rather than resolved
				-- through resource_id: same value by construction (both are
				-- written from the same service.name attribute at ingest), and
				-- this is a single column scan instead of a join plus an array
				-- unnest. The empty string is the "no service.name" marker, so
				-- it is excluded rather than counted as a service.
				'serviceCount', (select count(distinct service_name) from spans where service_name <> ''),
				'errorCount',   count(*) filter (where status_code = 2),
				'lastReceived', cast(max(start_time) as varchar)
			) from spans),
			'logs', (select json_object(
				'logCount',     count(*),
				'errorCount',   count(*) filter (where severity_number >= 17),
				'lastReceived', cast(max(coalesce(nullif(timestamp, 0), observed_timestamp)) as varchar)
			) from logs),
			'metrics', (select json_object(
				-- metric_records includes Metrics with no datapoints.
				'metricCount',    (select count(distinct id) from metric_records),
				'dataPointCount', count(*),
				-- lastReceived = latest datapoint timestamp observed
				-- (source recency), not collector wall-clock arrival.
				-- Mirrors traces/logs which also use source timestamps.
				'lastReceived',   cast(max(timestamp) as varchar)
			) from metric_points),` + evalsStatsSQLFragment() + `
			-- Telemetry the store would not write. Empty in the ordinary case,
			-- so the home page shows the section only when there is something
			-- to say. Ordered by recency.
			'rejections', coalesce((select to_json(list(json_object(
				'signal',      signal,
				'kind',        kind,
				'occurrences', occurrences,
				'samples',     list_transform(samples, lambda s: struct_pack("traceId" := s."traceID", "spanId" := s."spanID")),
				'firstSeen',   cast(first_seen as varchar),
				'lastSeen',    cast(last_seen as varchar)
			) order by last_seen desc)) from ingest_rejections where (? or signal <> 'evals')), json('[]'))
		) as varchar) as stats
	`

	var raw []byte
	if err := db.QueryRowContext(ctx, query, sizeBytes, maxSizeBytes, features.EvalsBuilt).Scan(&raw); err != nil {
		return nil, fmt.Errorf("GetStats: %w: %w", ErrStatsInternal, err)
	}
	// The projection is a json_object of scalar subqueries over aggregates,
	// which always yields one non-null row -- a nil scan means the query
	// itself misbehaved. Surfacing "{}" here would violate the wire contract
	// (frontend wire-types.ts declares all three signal blocks required).
	if raw == nil {
		return nil, fmt.Errorf("GetStats: %w: query returned no row", ErrStatsInternal)
	}
	return json.RawMessage(raw), nil
}
