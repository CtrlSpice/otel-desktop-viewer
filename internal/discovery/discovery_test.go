package discovery

import (
	"testing"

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
