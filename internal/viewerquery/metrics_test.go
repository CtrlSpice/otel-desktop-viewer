package viewerquery

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMetricHelpers(t *testing.T) {
	assert.True(t, IsHistogramMetricType("Histogram"))
	assert.True(t, IsHistogramMetricType("ExponentialHistogram"))
	assert.False(t, IsHistogramMetricType("Sum"))

	assert.Equal(t, int64(1), ComputeStepBuckets(0, 10))
	assert.Equal(t, int64(3), ComputeStepBuckets(25, 10))
	assert.Equal(t, int64(1000), ComputeStepBuckets(2_000_000, 10))

	series := []MetricSeriesEntry{
		{SeriesRef: "s1", Attrs: map[string]string{"status": "200"}},
		{SeriesRef: "s2", Attrs: map[string]string{"status": "500"}},
		{SeriesRef: "s3", Attrs: map[string]string{"status": ""}},
	}
	res := map[string]string{"service.name": "api"}
	filtered := FilterMetricSeries(series, res, nil, []WhereSpec{{Key: "status", Value: "200"}})
	require.Len(t, filtered, 1)
	assert.Equal(t, "s1", filtered[0].SeriesRef)

	groups, count, err := GroupMetricSeries(series, []string{"status"}, true, MaxMetricGroupByGroups)
	require.NoError(t, err)
	assert.Equal(t, 3, count)
	assert.Equal(t, "status=(absent)", groups[0].Label)

	assert.Equal(t, map[string]string{"datapoint.status": "500", "env": "prod"}, MetricWhereMap([]WhereSpec{
		{Scope: "datapoint", Key: "status", Value: "500"},
		{Key: "env", Value: "prod"},
	}))
	assert.True(t, HasServiceGroupByKey([]string{"service.name", "status"}))
	assert.True(t, HasServiceGroupByKey([]string{"service_name", "status"}))
	assert.True(t, HasServiceGroupByKey([]string{"resource.service.name"}))
	assert.False(t, HasServiceGroupByKey([]string{"status"}))

	normKeys, err := NormalizeMetricGroupByKeys([]string{" service_name ", "service.name", "serviceName", "resource.service.name", "resource.service_name", "status"}, 5)
	require.NoError(t, err)
	assert.Equal(t, []string{"service", "status"}, normKeys)

	resGroups, _, err := GroupMetricSeriesWithResource(series[:1], map[string]string{"service.name": "api"}, []string{"service", "status"}, true, MaxMetricGroupByGroups)
	require.NoError(t, err)
	require.Len(t, resGroups, 1)
	assert.Equal(t, "service=api, status=200", resGroups[0].Label)

	dpSvcSeries := []MetricSeriesEntry{{SeriesRef: "s4", Attrs: map[string]string{"service.name": "upstream"}}}
	dpSvcGroups, _, err := GroupMetricSeriesWithResource(dpSvcSeries, map[string]string{"service": "api"}, []string{"service"}, true, MaxMetricGroupByGroups)
	require.NoError(t, err)
	require.Len(t, dpSvcGroups, 1)
	assert.Equal(t, "service=upstream", dpSvcGroups[0].Label)
	_, err = NormalizeMetricGroupByKeys([]string{""}, 5)
	assert.Error(t, err)
	_, err = NormalizeMetricGroupByKeys([]string{"a", "b", "c", "d", "e", "f"}, 5)
	assert.Error(t, err)

	assert.Equal(t, 10.0, LookupQuantileValue(map[string]any{"0.95": 10.0}, 0.95))
	assert.Equal(t, 1.0, LookupQuantileValue(map[string]any{"1.0": 1.0}, 1))
	assert.Nil(t, LookupQuantileValue(map[string]any{"0.5": 2.0}, 0.99))
}
