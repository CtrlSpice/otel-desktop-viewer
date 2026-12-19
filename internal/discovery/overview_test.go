package discovery

import (
	"database/sql"
	"encoding/json"
	"testing"

	_ "github.com/duckdb/duckdb-go/v2"
	"github.com/stretchr/testify/require"
)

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
