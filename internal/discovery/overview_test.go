package discovery

import (
	"database/sql"
	"encoding/json"
	"testing"

	_ "github.com/duckdb/duckdb-go/v2"
	"github.com/stretchr/testify/require"
)

type tracesOverviewJSON struct {
	StartTime     *string                    `json:"startTime"`
	EndTime       *string                    `json:"endTime"`
	BucketWidthNs *string                    `json:"bucketWidthNs"`
	YMinNs        *string                    `json:"yMinNs"`
	YMaxNs        *string                    `json:"yMaxNs"`
	Buckets       []tracesOverviewBucketJSON `json:"buckets"`
}

type tracesOverviewBucketJSON struct {
	BucketStart      string  `json:"bucketStart"`
	ServiceIdentity  string  `json:"serviceIdentity"`
	ServiceName      string  `json:"serviceName"`
	ServiceNamespace string  `json:"serviceNamespace"`
	TraceCount       int64   `json:"traceCount"`
	ErrorCount       int64   `json:"errorCount"`
	MedianDurationNs *string `json:"medianDurationNs"`
	MaxDurationNs    *string `json:"maxDurationNs"`
}

func TestTracesOverviewQuery(t *testing.T) {
	t.Parallel()
	db, err := sql.Open("duckdb", "")
	require.NoError(t, err)
	defer db.Close()

	_, err = db.Exec(`
		create or replace macro bucket_width_ns(span_ns, target_buckets) as (
			case
				when target_buckets is null or target_buckets <= 0 or span_ns <= 0 then null
				else 1000000000::bigint
			end
		);
		create table search_services (
			ref varchar primary key,
			name varchar not null,
			namespace varchar not null
		);
		create table search_service_resources (
			resource_id uuid primary key,
			service_ref varchar not null
		);
		create table spans (
			trace_id uuid,
			span_id ubigint,
			parent_span_id ubigint,
			start_time ubigint,
			end_time ubigint,
			status_code integer,
			resource struct(id uuid)
		);
		insert into search_services values
			('svc-api', 'api', 'prod'),
			('svc-worker', 'worker', '');
		insert into search_service_resources values
			('10000000-0000-0000-0000-000000000001', 'svc-api'),
			('10000000-0000-0000-0000-000000000002', 'svc-worker');
		insert into spans values
			('00000000-0000-0000-0000-000000000001', 1, null, 1700000000000000000, 1700000000010000000, 1, {'id': '10000000-0000-0000-0000-000000000001'::uuid}),
			('00000000-0000-0000-0000-000000000001', 2, 1,    1700000000002000000, 1700000000030000000, 2, {'id': '10000000-0000-0000-0000-000000000002'::uuid}),
			('00000000-0000-0000-0000-000000000002', 3, null, 1700000000100000000, 1700000000110000000, 1, {'id': '10000000-0000-0000-0000-000000000001'::uuid}),
			('00000000-0000-0000-0000-000000000003', 4, 99,   1700000000200000000, 1700000000250000000, 1, {'id': '10000000-0000-0000-0000-000000000002'::uuid});
	`)
	require.NoError(t, err)

	var b Builder
	statement := "with " + b.TracesOverview(TracesOverviewQuery{TargetBuckets: 10})
	var raw string
	require.NoError(t, db.QueryRow(statement, b.Args()...).Scan(&raw))

	var out tracesOverviewJSON
	require.NoError(t, json.Unmarshal([]byte(raw), &out))
	require.NotNil(t, out.StartTime)
	require.NotNil(t, out.EndTime)
	require.NotNil(t, out.BucketWidthNs)
	require.Equal(t, "0", *out.YMinNs)
	require.Equal(t, "50000000", *out.YMaxNs)
	require.Len(t, out.Buckets, 2)

	worker := out.Buckets[0]
	api := out.Buckets[1]
	require.Equal(t, "worker", worker.ServiceName)
	require.Equal(t, "", worker.ServiceNamespace)
	require.Equal(t, int64(1), worker.TraceCount)
	require.Equal(t, int64(0), worker.ErrorCount)
	require.Equal(t, "50000000", *worker.MedianDurationNs)
	require.Equal(t, "50000000", *worker.MaxDurationNs)

	require.Equal(t, "api", api.ServiceName)
	require.Equal(t, "prod", api.ServiceNamespace)
	require.Equal(t, int64(2), api.TraceCount)
	require.Equal(t, int64(1), api.ErrorCount)
	require.Equal(t, "20000000", *api.MedianDurationNs)
	require.Equal(t, "30000000", *api.MaxDurationNs)

	// Inverted window returns null bounds and empty buckets.
	start := "1700000005000000000"
	end := "1700000000000000000"
	var invBuilder Builder
	invStmt := "with " + invBuilder.TracesOverview(TracesOverviewQuery{StartTime: &start, EndTime: &end, TargetBuckets: 10})
	var invRaw string
	require.NoError(t, db.QueryRow(invStmt, invBuilder.Args()...).Scan(&invRaw))
	var inv tracesOverviewJSON
	require.NoError(t, json.Unmarshal([]byte(invRaw), &inv))
	require.Nil(t, inv.StartTime)
	require.Nil(t, inv.EndTime)
	require.Nil(t, inv.BucketWidthNs)
	require.Nil(t, inv.YMinNs)
	require.Nil(t, inv.YMaxNs)
	require.Empty(t, inv.Buckets)
}

func TestLogsOverviewMapsAllSeverityBandsAndFiltersWindow(t *testing.T) {
	t.Parallel()
	start := "1700000000000000000"
	end := "1700000060000000000"
	var b Builder
	sql := b.LogsOverview(LogsOverviewQuery{
		StartTime:     &start,
		EndTime:       &end,
		TargetBuckets: 24,
		LogsSource:    "filtered_logs",
	})

	require.Contains(t, sql, "from filtered_logs lg")
	require.Contains(t, sql, "when lg.severity_number >= 21 then 'FATAL'")
	require.Contains(t, sql, "when lg.severity_number between 17 and 20 then 'ERROR'")
	require.Contains(t, sql, "when lg.severity_number between 13 and 16 then 'WARN'")
	require.Contains(t, sql, "when lg.severity_number between 9 and 12 then 'INFO'")
	require.Contains(t, sql, "when lg.severity_number between 5 and 8 then 'DEBUG'")
	require.Contains(t, sql, "else 'TRACE'")
	require.Contains(t, sql, "ol.ts >= ow.start_ns and ol.ts <= ow.end_ns")
	require.Contains(t, sql, "group by 1, 2, 3")
	require.Contains(t, sql, "ol.severity_category in ('ERROR', 'FATAL')")
	require.Contains(t, sql, "'severityCategory', b.severity_category")
	require.Contains(t, sql, "'logCount', b.log_count")
	require.Contains(t, sql, "'errorCount', b.error_count")
}

func TestMetricsOverviewSQLAndBucketing(t *testing.T) {
	t.Parallel()
	db, err := sql.Open("duckdb", "")
	require.NoError(t, err)
	defer db.Close()

	_, err = db.Exec(`
		create macro bucket_width_ns(span_ns, target_buckets) as (
			case
				when span_ns <= 0 or target_buckets <= 0 then 1::bigint
				else ((span_ns + target_buckets - 1) // target_buckets)::bigint
			end
		);
		create table search_services (ref varchar, name varchar, namespace varchar);
		create table search_service_resources (resource_id varchar, service_ref varchar);
		create table metric_points (metric_id varchar, resource_id varchar, timestamp ubigint);
		insert into search_services values
			('svc-a', 'api', 'prod'),
			('svc-b', 'worker', 'prod');
		insert into search_service_resources values
			('res-a', 'svc-a'),
			('res-b', 'svc-b');
		insert into metric_points values
			('m1', 'res-a', 1700000000000000000),
			('m1', 'res-a', 1700000000000000500),
			('m2', 'res-a', 1700000000000000900),
			('m3', 'res-b', 1700000005000000000);
	`)
	require.NoError(t, err)

	start, end := "1700000000000000000", "1700000005000000000"
	var b Builder
	statement := "with " + b.MetricsOverview(MetricsOverviewQuery{
		StartTime:     &start,
		EndTime:       &end,
		TargetBuckets: 2,
	})
	require.Contains(t, statement, "om.ts >= ow.start_ns and om.ts <= ow.end_ns")
	require.Contains(t, statement, "count(distinct om.metric_id)")
	require.Contains(t, statement, "count(*)")
	require.Contains(t, statement, "from metric_points mp")

	var raw []byte
	require.NoError(t, db.QueryRow(statement, b.Args()...).Scan(&raw))

	var got struct {
		StartTime     *string `json:"startTime"`
		EndTime       *string `json:"endTime"`
		BucketWidthNs *string `json:"bucketWidthNs"`
		Buckets       []struct {
			BucketStart      string `json:"bucketStart"`
			ServiceIdentity  string `json:"serviceIdentity"`
			ServiceName      string `json:"serviceName"`
			ServiceNamespace string `json:"serviceNamespace"`
			MetricCount      int64  `json:"metricCount"`
			DatapointCount   int64  `json:"datapointCount"`
		} `json:"buckets"`
	}
	require.NoError(t, json.Unmarshal(raw, &got))
	require.NotNil(t, got.StartTime)
	require.NotNil(t, got.EndTime)
	require.NotNil(t, got.BucketWidthNs)
	require.Equal(t, start, *got.StartTime)
	require.Equal(t, end, *got.EndTime)
	require.Len(t, got.Buckets, 2)

	require.Equal(t, "svc-a", got.Buckets[0].ServiceIdentity)
	require.Equal(t, "api", got.Buckets[0].ServiceName)
	require.Equal(t, "prod", got.Buckets[0].ServiceNamespace)
	require.Equal(t, int64(2), got.Buckets[0].MetricCount)
	require.Equal(t, int64(3), got.Buckets[0].DatapointCount)

	require.Equal(t, "svc-b", got.Buckets[1].ServiceIdentity)
	require.Equal(t, int64(1), got.Buckets[1].MetricCount)
	require.Equal(t, int64(1), got.Buckets[1].DatapointCount)

	// Custom source relation and inverted window handling.
	_, err = db.Exec(`create table filtered_points as select * from metric_points where metric_id = 'm1'`)
	require.NoError(t, err)
	var custom Builder
	customStmt := "with " + custom.MetricsOverview(MetricsOverviewQuery{
		MetricPoints:  "filtered_points",
		TargetBuckets: 999,
	})
	require.Contains(t, customStmt, "from filtered_points mp")
	require.Contains(t, customStmt, "200::bigint")
	var customRaw []byte
	require.NoError(t, db.QueryRow(customStmt, custom.Args()...).Scan(&customRaw))
	require.NoError(t, json.Unmarshal(customRaw, &got))
	require.Len(t, got.Buckets, 2)
	require.Equal(t, int64(1), got.Buckets[0].MetricCount)
	require.Equal(t, int64(1), got.Buckets[0].DatapointCount)
	require.Equal(t, int64(1), got.Buckets[1].MetricCount)
	require.Equal(t, int64(1), got.Buckets[1].DatapointCount)

	var inverted Builder
	invStmt := "with " + inverted.MetricsOverview(MetricsOverviewQuery{
		StartTime:     &end,
		EndTime:       &start,
		TargetBuckets: 10,
	})
	var invRaw []byte
	require.NoError(t, db.QueryRow(invStmt, inverted.Args()...).Scan(&invRaw))
	require.NoError(t, json.Unmarshal(invRaw, &got))
	require.Nil(t, got.StartTime)
	require.Nil(t, got.EndTime)
	require.Nil(t, got.BucketWidthNs)
	require.Empty(t, got.Buckets)
}
