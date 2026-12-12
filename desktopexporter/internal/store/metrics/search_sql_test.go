package metrics

import (
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/search"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/timerange"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStaticMetricFieldsResolveOrAreDeliberatelyExcluded(t *testing.T) {
	fields := map[string]search.OperandMode{
		"resource.droppedAttributesCount": search.NativeSignedIntegerOperand,
		"scope.name":                      search.TextOperand,
		"scope.version":                   search.TextOperand,
		"scope.droppedAttributesCount":    search.NativeSignedIntegerOperand,
		"name":                            search.TextOperand,
		"description":                     search.TextOperand,
		"unit":                            search.TextOperand,
		"type":                            search.TextOperand,
	}

	for name, wantMode := range fields {
		t.Run(name, func(t *testing.T) {
			resolved, err := mapMetricFieldExpression(&search.FieldDefinition{Name: name, SearchScope: "field"})
			require.NoError(t, err)
			assert.NotEmpty(t, resolved.SQL)
			assert.Equal(t, wantMode, resolved.OperandMode)
		})
	}

	resolved, err := mapMetricFieldExpression(&search.FieldDefinition{Name: "received", SearchScope: "field"})
	assert.ErrorIs(t, err, ErrInvalidMetricQuery)
	assert.Empty(t, resolved.SQL)
}

func TestNumericMetricAttributeOwnersUseTypedDatabaseDecoders(t *testing.T) {
	for _, scope := range []string{"resource", "metric", "scope", "datapoint", "exemplar", "metadata"} {
		t.Run(scope, func(t *testing.T) {
			params := []search.NamedParam{}
			resolved, err := metricFieldMapper()(
				&search.FieldDefinition{Name: "number", SearchScope: "attribute", AttributeScope: scope, Type: "int64"},
				&search.Query{FieldOperator: ">", Value: "2"},
				&params,
			)
			require.NoError(t, err)
			require.Len(t, resolved, 1)
			assert.Equal(t, search.AttributeSignedIntegerOperand, resolved[0].OperandMode)
			predicate, err := search.BuildOperatorCondition(resolved[0], &search.Query{FieldOperator: ">", Value: "2"}, &params)
			require.NoError(t, err)
			assert.Contains(t, predicate, "[$1] as bigint)")
			assert.Contains(t, predicate, "[$1]) = $2")
		})
	}
}

func TestMetricSummaryTimePredicateShapes(t *testing.T) {
	start, end := uint64(10), uint64(20)
	for _, tc := range []struct {
		name        string
		timeRange   timerange.TimeRange
		wantWhere   string
		wantDPWhere string
		wantArgs    []any
	}{
		{"unbounded", timerange.TimeRange{}, "true", "", []any{}},
		{"end only", timerange.TimeRange{End: &end}, "true", "where d.timestamp <= $1::ubigint", []any{"20"}},
		{"start only", timerange.TimeRange{Start: &start}, "true", "where d.timestamp >= $1::ubigint", []any{"10"}},
		{"bounded", timerange.TimeRange{Start: &start, End: &end}, "true", "where d.timestamp >= $1::ubigint and d.timestamp <= $2::ubigint", []any{"10", "20"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, where, args, err := buildMetricSQL(nil, tc.timeRange)
			require.NoError(t, err)
			require.Equal(t, tc.wantWhere, where)
			require.Equal(t, tc.wantDPWhere, metricDatapointWhere(tc.timeRange))
			require.Equal(t, tc.wantArgs, args)
		})
	}
}

func TestSearchSummariesSQLSingleServiceIdentitySkipsSearchOwners(t *testing.T) {
	t.Parallel()
	start, end := uint64(100), uint64(200)
	criteria := map[string]any{
		"type": "group",
		"group": map[string]any{
			"logicalOperator": "AND",
			"children": []any{
				map[string]any{
					"type": "condition",
					"query": map[string]any{
						"field":         map[string]any{"name": "serviceIdentity", "searchScope": "field"},
						"fieldOperator": "=",
						"value":         "checkout",
					},
				},
			},
		},
	}
	query, args, err := searchSummariesSQL(timerange.TimeRange{Start: &start, End: &end}, criteria, search.ResultOptions{})
	require.NoError(t, err)
	require.NotContains(t, query, "search_owners")
	require.NotContains(t, query, "search_scope")
	require.Contains(t, query, "exists(select 1 from metric_records mr where mr.id=s.id")
	require.Equal(t, []any{"100", "200", "checkout"}, args)

	for _, op := range []string{"REGEXP", "NOT REGEXP"} {
		for _, fieldName := range []string{"serviceIdentity", "resource.serviceIdentity"} {
			criteria["group"].(map[string]any)["children"] = []any{
				map[string]any{
					"type": "condition",
					"query": map[string]any{
						"field":         map[string]any{"name": fieldName, "searchScope": "field"},
						"fieldOperator": op,
						"value":         "abc.*",
					},
				},
			}
			sqlText, sqlArgs, sErr := searchSummariesSQL(timerange.TimeRange{Start: &start, End: &end}, criteria, search.ResultOptions{})
			require.NoError(t, sErr)
			wantMatch := "regexp_full_match(sr.service_ref, $3)"
			if op == "NOT REGEXP" {
				wantMatch = "not " + wantMatch
			}
			require.Contains(t, sqlText, "mr.resource_id in (select sr.resource_id from search_service_resources sr where "+wantMatch+")")
			require.Equal(t, []any{"100", "200", "abc.*"}, sqlArgs)
		}
	}
}
