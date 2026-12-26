package logs

import (
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/search"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/timerange"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStaticLogFieldsResolveToScalarOperandModes(t *testing.T) {
	fields := map[string]search.OperandMode{
		"resource.droppedAttributesCount": search.NativeSignedIntegerOperand,
		"scope.name":                      search.TextOperand,
		"scope.version":                   search.TextOperand,
		"scope.droppedAttributesCount":    search.NativeSignedIntegerOperand,
		"timestamp":                       search.TimestampOperand,
		"observedTimestamp":               search.TimestampOperand,
		"traceId":                         search.WireIDOperand,
		"spanId":                          search.WireIDOperand,
		"severityText":                    search.TextOperand,
		"severityNumber":                  search.NativeSignedIntegerOperand,
		"body":                            search.TextOperand,
		"droppedAttributesCount":          search.NativeSignedIntegerOperand,
		"flags":                           search.NativeSignedIntegerOperand,
		"eventName":                       search.TextOperand,
	}

	for name, wantMode := range fields {
		t.Run(name, func(t *testing.T) {
			resolved, err := mapLogFieldExpression(&search.FieldDefinition{Name: name, SearchScope: "field"})
			require.NoError(t, err)
			assert.NotEmpty(t, resolved.SQL)
			assert.Equal(t, wantMode, resolved.OperandMode)
		})
	}
}

func TestNumericLogAttributeOwnersUseTypedDatabaseDecoders(t *testing.T) {
	for _, scope := range []string{"resource", "scope", "log"} {
		t.Run(scope, func(t *testing.T) {
			params := []search.NamedParam{}
			resolved, err := logFieldMapper()(
				&search.FieldDefinition{Name: "number", SearchScope: "attribute", AttributeScope: scope, Type: "float64"},
				&search.Query{FieldOperator: ">", Value: "2"},
				&params,
			)
			require.NoError(t, err)
			require.Len(t, resolved, 1)
			assert.Equal(t, search.AttributeDoubleOperand, resolved[0].OperandMode)
			predicate, err := search.BuildOperatorCondition(resolved[0], &search.Query{FieldOperator: ">", Value: "2"}, &params)
			require.NoError(t, err)
			assert.Contains(t, predicate, "attributes[$1] as double)")
			assert.Contains(t, predicate, "attributes[$1]) = $2")
		})
	}
}

func TestLogTimePredicateShapes(t *testing.T) {
	start, end := uint64(10), uint64(20)
	for _, tc := range []struct {
		name      string
		timeRange timerange.TimeRange
		wantWhere string
		wantArgs  []any
	}{
		{"unbounded", timerange.TimeRange{}, "true", []any{}},
		{"end only", timerange.TimeRange{End: &end}, "((l.timestamp > 0 and l.timestamp <= $1::ubigint) or ((l.timestamp is null or l.timestamp = 0) and l.observed_timestamp <= $1::ubigint))", []any{"20"}},
		{"start only", timerange.TimeRange{Start: &start}, "greatest(l.timestamp, l.observed_timestamp) >= $1::ubigint and ((l.timestamp > 0 and l.timestamp >= $1::ubigint) or ((l.timestamp is null or l.timestamp = 0) and l.observed_timestamp >= $1::ubigint))", []any{"10"}},
		{"bounded", timerange.TimeRange{Start: &start, End: &end}, "greatest(l.timestamp, l.observed_timestamp) >= $1::ubigint and ((l.timestamp > 0 and l.timestamp >= $1::ubigint and l.timestamp <= $2::ubigint) or ((l.timestamp is null or l.timestamp = 0) and l.observed_timestamp >= $1::ubigint and l.observed_timestamp <= $2::ubigint))", []any{"10", "20"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, where, args, err := buildLogSQL(nil, tc.timeRange)
			require.NoError(t, err)
			require.Equal(t, tc.wantWhere, where)
			require.Equal(t, tc.wantArgs, args)
		})
	}
}

func TestGetTraceLogSummariesSQLBindsTraceID(t *testing.T) {
	t.Parallel()
	hostile := `00000000-0000-0000-0000-000000000099' or true --`

	query, args, err := getTraceLogSummariesSQL(hostile)
	require.NoError(t, err)
	require.Equal(t, []any{hostile}, args)
	require.NotContains(t, query, hostile)
	require.Contains(t, query, "where l.trace_id = ?::uuid")
	require.NotContains(t, query, " limit ")
	require.NotContains(t, query, "attrs_json")
}

func TestLogServiceIdentityRegexpSQL(t *testing.T) {
	t.Parallel()
	for _, fieldName := range []string{"serviceIdentity", "resource.serviceIdentity"} {
		for _, op := range []string{"REGEXP", "NOT REGEXP"} {
			node := &search.QueryNode{
				ID:   "n1",
				Type: "condition",
				Query: &search.Query{
					Field:         &search.FieldDefinition{Name: fieldName, SearchScope: "field"},
					FieldOperator: op,
					Value:         "abc.*",
				},
			}
			_, where, args, err := buildLogSQL(node, timerange.TimeRange{})
			require.NoError(t, err)
			wantMatch := "regexp_full_match(sr.service_ref, $1)"
			if op == "NOT REGEXP" {
				wantMatch = "not " + wantMatch
			}
			require.Contains(t, where, "l.resource.id in (select sr.resource_id from search_service_resources sr where "+wantMatch+")")
			require.Equal(t, []any{"abc.*"}, args)
		}
	}
}

func TestLegacyLogSearchFieldsAreRejected(t *testing.T) {
	t.Parallel()
	for _, fieldName := range []string{"traceID", "spanID", "trace_id", "span_id"} {
		t.Run(fieldName, func(t *testing.T) {
			_, err := mapLogFieldExpression(&search.FieldDefinition{Name: fieldName, SearchScope: "field"})
			require.ErrorIs(t, err, ErrInvalidLogQuery)
		})
	}
}

func TestLogSummaryOrderByBodyUsesNativePreview(t *testing.T) {
	t.Parallel()
	for _, dir := range []string{"asc", "desc"} {
		orderBy, err := logSummaryOrderBy(&search.Sort{Field: "body", Direction: dir})
		require.NoError(t, err)
		require.Equal(t, "coalesce(native_body_preview(l.body), '') "+dir+", l.id asc", orderBy)
	}

	limit := int64(50)
	selectedID := "00000000-0000-0000-0000-000000000001"
	opts := search.ResultOptions{Limit: &limit, Sort: &search.Sort{Field: "body", Direction: "asc"}}
	for _, tc := range []struct {
		name       string
		page       *PageOptions
		selectedID *string
	}{
		{name: "summaries"},
		{name: "page", page: &PageOptions{Size: 50, Offset: 0}},
		{name: "error_navigation", selectedID: &selectedID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q, err := logResultsSQL(timerange.TimeRange{}, nil, opts, tc.page, tc.selectedID, false)
			require.NoError(t, err)
			require.Contains(t, q.sql, "order by coalesce(native_body_preview(l.body), '') asc, l.id asc")
			require.NotContains(t, q.sql, "otel_value_json")
			require.NotContains(t, q.sql, "coalesce(body_preview(")
		})
	}
}
