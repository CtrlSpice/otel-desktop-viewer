package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/logs"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/metrics"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/search"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/spans"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/ptrace"
	"go.uber.org/zap"
)

func TestNativeTypedSearchAgreesWithUntypedComparison(t *testing.T) {
	ctx := context.Background()
	s, err := NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	defer s.Close()
	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		_, ingestErr := spans.IngestReport(ctx, conn, redactiontest.SealTraces(t, integrityTraces(1)))
		return ingestErr
	}))
	count := func(typ, value string) int {
		query := map[string]any{"type": "condition", "query": map[string]any{
			"field": map[string]any{"name": "http.method", "type": typ,
				"searchScope": "attribute", "attributeScope": "span"},
			"fieldOperator": "=", "value": value,
		}}
		var out []map[string]any
		require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
			raw, err := spans.SearchTraceSummaries(ctx, db, BoundedTimeRange(0, 1<<62), query)
			if err != nil {
				return err
			}
			return json.Unmarshal(raw, &out)
		}))
		return len(out)
	}
	assert.Equal(t, count("", "GET"), count("string", "GET"))
	assert.Positive(t, count("string", "GET"))
	assert.Zero(t, count("string", "POST"))
	assert.Zero(t, count("", "POST"))
}

func TestInlineSearchDistinguishesEmptyAndAbsent(t *testing.T) {
	ctx := t.Context()
	s, err := NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	defer s.Close()
	data := plog.NewLogs()
	records := data.ResourceLogs().AppendEmpty().ScopeLogs().AppendEmpty().LogRecords()
	records.AppendEmpty().Attributes().PutEmpty("value")
	records.AppendEmpty().Attributes().PutStr("value", "null")
	records.AppendEmpty()
	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		_, ingestErr := logs.IngestReport(ctx, conn, redactiontest.SealLogs(t, data))
		return ingestErr
	}))
	for _, tc := range []struct {
		kind, key, operator, value string
		want                       int
	}{
		{"empty", "value", "=", "null", 1},
		{"string", "value", "=", "null", 1},
		{"empty", "missing", "=", "null", 0},
		{"empty", "value", "IS NOT NULL", "", 1},
	} {
		t.Run(tc.kind+"/"+tc.key+"/"+tc.operator, func(t *testing.T) {
			criteria := map[string]any{"type": "condition", "query": map[string]any{
				"field":         map[string]any{"name": tc.key, "type": tc.kind, "searchScope": "attribute", "attributeScope": "log"},
				"fieldOperator": tc.operator, "value": tc.value,
			}}
			var result []map[string]any
			require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
				raw, err := logs.Search(ctx, db, TimeRange{}, criteria)
				if err != nil {
					return err
				}
				return json.Unmarshal(raw, &result)
			}))
			require.Len(t, result, tc.want)
		})
	}
}

func TestMembershipExcludesSQLNull(t *testing.T) {
	ctx := context.Background()
	s, err := NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	defer s.Close()
	for _, operator := range []string{"IN", "NOT IN"} {
		t.Run(operator, func(t *testing.T) {
			params := []search.NamedParam{}
			condition, err := search.BuildOperatorCondition(search.Text("candidate"), &search.Query{
				FieldOperator: operator, Value: `["blocked"]`,
			}, &params)
			require.NoError(t, err)
			require.Len(t, params, 1)
			var count int
			require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
				return db.QueryRowContext(ctx, `select count(*) from (values (null::varchar), ('blocked'), ('allowed')) t(candidate)
				where `+condition, params[0].Value).Scan(&count)
			}))
			assert.Equal(t, 1, count)
		})
	}
}

func TestIsNullMatchesAbsentScopedAttributesAcrossSignals(t *testing.T) {
	ctx := t.Context()
	s, err := NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	defer s.Close()

	// Log 1: no attributes, scalar body. Log 2: missing is int64 (wrong type for string). Log 3: missing is string "present".
	ld := plog.NewLogs()
	logRecs := ld.ResourceLogs().AppendEmpty().ScopeLogs().AppendEmpty().LogRecords()
	l1 := logRecs.AppendEmpty()
	l1.SetTimestamp(10)
	l1.Body().SetStr("plain")
	l2 := logRecs.AppendEmpty()
	l2.SetTimestamp(10)
	l2.Attributes().PutInt("missing", 42)
	l3 := logRecs.AppendEmpty()
	l3.SetTimestamp(10)
	l3.Attributes().PutStr("missing", "present")
	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		_, ingestErr := logs.IngestReport(ctx, conn, redactiontest.SealLogs(t, ld))
		return ingestErr
	}))

	// Span 1: no attributes. Span 2: missing is string "present".
	td := ptrace.NewTraces()
	spanSlice := td.ResourceSpans().AppendEmpty().ScopeSpans().AppendEmpty().Spans()
	s1 := spanSlice.AppendEmpty()
	s1.SetTraceID([16]byte{15: 1})
	s1.SetSpanID([8]byte{7: 1})
	s1.SetStartTimestamp(10)
	s1.SetEndTimestamp(20)
	s2 := spanSlice.AppendEmpty()
	s2.SetTraceID([16]byte{15: 2})
	s2.SetSpanID([8]byte{7: 2})
	s2.SetStartTimestamp(10)
	s2.SetEndTimestamp(20)
	s2.Attributes().PutStr("missing", "present")
	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		_, ingestErr := spans.IngestReport(ctx, conn, redactiontest.SealTraces(t, td))
		return ingestErr
	}))

	// Metric 1: datapoint with no attributes. Metric 2: datapoint with missing = "present".
	md := pmetric.NewMetrics()
	metricSlice := md.ResourceMetrics().AppendEmpty().ScopeMetrics().AppendEmpty().Metrics()
	m1 := metricSlice.AppendEmpty()
	m1.SetName("metric.absent")
	dp1 := m1.SetEmptyGauge().DataPoints().AppendEmpty()
	dp1.SetTimestamp(10)
	dp1.SetDoubleValue(1)
	m2 := metricSlice.AppendEmpty()
	m2.SetName("metric.present")
	dp2 := m2.SetEmptyGauge().DataPoints().AppendEmpty()
	dp2.SetTimestamp(10)
	dp2.SetDoubleValue(2)
	dp2.Attributes().PutStr("missing", "present")
	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		_, ingestErr := metrics.IngestReport(ctx, conn, redactiontest.SealMetrics(t, md))
		return ingestErr
	}))

	queryFor := func(owner string, path []any, typ string) map[string]any {
		return map[string]any{
			"type": "condition",
			"query": map[string]any{
				"field": map[string]any{
					"owner": owner,
					"path":  path,
					"type":  typ,
				},
				"fieldOperator": "IS NULL",
				"value":         "",
			},
		}
	}

	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		check := func(name string, run func() (json.RawMessage, error), wantLen int) {
			t.Helper()
			raw, runErr := run()
			require.NoError(t, runErr, name)
			var out []map[string]any
			require.NoError(t, json.Unmarshal(raw, &out), name)
			assert.Len(t, out, wantLen, name)
		}

		check("log attributes missing::VARCHAR IS NULL", func() (json.RawMessage, error) {
			return logs.Search(ctx, db, BoundedTimeRange(0, 100), queryFor("log", []any{"attributes", "missing"}, "string"))
		}, 2)
		check("log attributes missing (untyped) IS NULL", func() (json.RawMessage, error) {
			return logs.Search(ctx, db, BoundedTimeRange(0, 100), queryFor("log", []any{"attributes", "missing"}, ""))
		}, 1)
		check("log nested missing on absent/scalar parent", func() (json.RawMessage, error) {
			return logs.Search(ctx, db, BoundedTimeRange(0, 100), queryFor("log", []any{"attributes", "missing", "child"}, "string"))
		}, 3)
		check("log body nested missing on scalar body", func() (json.RawMessage, error) {
			return logs.Search(ctx, db, BoundedTimeRange(0, 100), queryFor("log", []any{"body", "missing"}, "string"))
		}, 3)
		check("span attributes missing::VARCHAR IS NULL", func() (json.RawMessage, error) {
			return spans.SearchTraceSummaries(ctx, db, BoundedTimeRange(0, 100), queryFor("span", []any{"attributes", "missing"}, "string"))
		}, 1)
		check("datapoint attributes missing::VARCHAR IS NULL", func() (json.RawMessage, error) {
			return metrics.SearchSummaries(ctx, db, BoundedTimeRange(0, 100), queryFor("datapoint", []any{"attributes", "missing"}, "string"))
		}, 1)
		check("resource attributes missing::VARCHAR IS NULL", func() (json.RawMessage, error) {
			return logs.Search(ctx, db, BoundedTimeRange(0, 100), queryFor("resource", []any{"attributes", "missing"}, "string"))
		}, 3)
		check("log attributes missing::VARCHAR IS NOT NULL", func() (json.RawMessage, error) {
			q := queryFor("log", []any{"attributes", "missing"}, "string")
			q["query"].(map[string]any)["fieldOperator"] = "IS NOT NULL"
			return logs.Search(ctx, db, BoundedTimeRange(0, 100), q)
		}, 1)
		check("indexed text combined with log attributes missing::VARCHAR IS NULL", func() (json.RawMessage, error) {
			group := map[string]any{
				"type": "group",
				"group": map[string]any{
					"logicalOperator": "AND",
					"children": []any{
						map[string]any{
							"type":  "text",
							"query": map[string]any{"fieldOperator": "CONTAINS", "value": "plain"},
						},
						queryFor("log", []any{"attributes", "missing"}, "string"),
					},
				},
			}
			return logs.Search(ctx, db, BoundedTimeRange(0, 100), group)
		}, 1)
		return nil
	}))
}
