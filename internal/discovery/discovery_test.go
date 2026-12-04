package discovery

import (
	"database/sql"
	"strings"
	"testing"

	_ "github.com/duckdb/duckdb-go/v2"
	"github.com/stretchr/testify/require"
)

func TestMetricOwnerRecordsPreGroupBeforeVariantDecode(t *testing.T) {
	t.Parallel()
	for _, owner := range []string{"datapoint", "metadata", "resource", "scope"} {
		for _, weighted := range []bool{false, true} {
			t.Run(owner, func(t *testing.T) {
				var b Builder
				var (
					sql string
					err error
				)
				if weighted {
					sql, err = b.ValueRecordsFrom("metrics", owner, Query{})
				} else {
					sql, err = b.KeyRecordsFrom("metrics", owner, Query{})
				}
				require.NoError(t, err)
				switch owner {
				case "datapoint":
					require.Contains(t, sql, "group by d.series_id")
					require.NotContains(t, sql, "metric_records")
				case "metadata":
					require.Contains(t, sql, "group by d.metric_id")
					require.NotContains(t, sql, "metric_records")
				case "resource":
					require.Contains(t, sql, "group by d.record_id")
					require.Contains(t, sql, "group by r.resource_id")
				case "scope":
					require.Contains(t, sql, "group by d.record_id")
					require.Contains(t, sql, "group by r.scope_id")
				}
			})
		}
	}

	var b Builder
	exemplarSQL, err := b.ValueRecordsFrom("metrics", "exemplar", Query{})
	require.NoError(t, err)
	require.Contains(t, exemplarSQL, "from exemplars e join metric_points d")
}

func TestAttributeLocationRecordsPreserveMultiOwnerDeduplication(t *testing.T) {
	t.Parallel()
	var keysBuilder Builder
	keysSQL, err := keysBuilder.AttributeKeyRecords(Query{}, "metrics", "")
	require.NoError(t, err)
	require.Contains(t, keysSQL, "group by d.series_id")

	var multiOwnerValues Builder
	multiSQL, err := multiOwnerValues.AttributeRecords(Query{}, "metrics", "")
	require.NoError(t, err)
	require.NotContains(t, multiSQL, "group by d.series_id", "multi-owner value counts must retain datapoint IDs for cross-owner deduplication")

	var singleOwnerValues Builder
	singleSQL, err := singleOwnerValues.AttributeRecords(Query{}, "metrics", "datapoint")
	require.NoError(t, err)
	require.Contains(t, singleSQL, "group by d.series_id")
}

func TestScopedAttributeDiscoveryAvoidsRedundantOuterPredicates(t *testing.T) {
	t.Parallel()
	start, end, service := "100", "200", "checkout"
	query := Query{StartTime: &start, EndTime: &end, ServiceName: &service}
	loc := Location{Signal: "metrics", OwnerType: "datapoint"}

	var kb Builder
	keyRecords, err := kb.KeyRecordsFrom("metrics", "datapoint", query)
	require.NoError(t, err)
	require.NotContains(t, keyRecords, "min(d.timestamp)")
	require.Equal(t, 1, strings.Count(keyRecords, "metric_records"))
	keySQL := kb.Keys(query, loc, keyRecords)
	require.Len(t, kb.Args(), 5, "start, end, serviceName, signal, and ownerType should each bind once")
	require.NotContains(t, keySQL, "s.time_ns")

	var vb Builder
	valRecords, err := vb.ValueRecordsFrom("metrics", "metadata", query)
	require.NoError(t, err)
	require.NotContains(t, valRecords, "min(d.timestamp)")
	require.Equal(t, 1, strings.Count(valRecords, "metric_records"))
	valSQL := vb.Values(query, Location{Signal: "metrics", OwnerType: "metadata"}, valRecords, "rev")
	require.Len(t, vb.Args(), 6, "start, end, serviceName, signal, ownerType, and key should each bind once")
	require.NotContains(t, valSQL, "s.time_ns")

	var sb Builder
	servicesSQL := sb.Services(query)
	require.NotContains(t, servicesSQL, "select resource, service_name")
}

func TestLogTimeConditionNullHandling(t *testing.T) {
	t.Parallel()
	db, err := sql.Open("duckdb", "")
	require.NoError(t, err)
	defer db.Close()

	_, err = db.Exec(`
		create table test_logs (
			name varchar,
			timestamp ubigint,
			observed_timestamp ubigint
		);
		insert into test_logs values
			('null-ts-in-window', null, 250),
			('zero-ts-in-window', 0, 250),
			('in-window-null-obs', 250, null),
			('both-null', null, null);
	`)
	require.NoError(t, err)

	start, end := "200", "300"
	var b Builder
	pred := b.logTimeCondition("l", Query{StartTime: &start, EndTime: &end})
	require.Contains(t, pred, "greatest(l.timestamp, l.observed_timestamp) >= ")
	require.NotContains(t, pred, "coalesce(")

	rows, err := db.Query("select l.name from test_logs l where "+pred+" order by l.name", b.Args()...)
	require.NoError(t, err)
	defer rows.Close()

	var got []string
	for rows.Next() {
		var name string
		require.NoError(t, rows.Scan(&name))
		got = append(got, name)
	}
	require.NoError(t, rows.Err())
	require.Equal(t, []string{"in-window-null-obs", "null-ts-in-window", "zero-ts-in-window"}, got)
}
