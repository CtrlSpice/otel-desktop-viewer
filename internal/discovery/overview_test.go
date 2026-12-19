package discovery

import (
	"testing"

	"github.com/stretchr/testify/require"
)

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
