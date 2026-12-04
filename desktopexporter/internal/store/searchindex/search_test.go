package searchindex

import (
	"fmt"
	"strings"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/search"
	"github.com/stretchr/testify/require"
)

func testMapper(signal string) search.FieldMapper {
	switch signal {
	case "metric":
		return search.Resolver("metric", map[string]search.ValueOwner{
			"metric":    {Documents: map[string]string{"metadata": "mr.metadata"}, Correlation: "metric_records mr where mr.id=s.id"},
			"resource":  {Documents: map[string]string{"attributes": "mr.resource.attributes"}, Correlation: "metric_records mr where mr.id=s.id"},
			"scope":     {Documents: map[string]string{"attributes": "mr.scope.attributes"}, Correlation: "metric_records mr where mr.id=s.id"},
			"datapoint": {Documents: map[string]string{"attributes": "d.attributes"}, Correlation: "metric_points d where d.metric_id = s.id"},
			"exemplar":  {Documents: map[string]string{"attributes": "e.attributes"}, Correlation: "exemplars e where e.metric_id = s.id"},
		}, func(f *search.FieldDefinition) (search.ResolvedExpression, error) {
			return search.Text("mr." + f.Name), nil
		}, search.RejectUnindexedText)
	case "span":
		return search.Resolver("span", map[string]search.ValueOwner{
			"span":  {Documents: map[string]string{"attributes": "s.attributes"}},
			"event": {Documents: map[string]string{"attributes": "e.attributes"}, Correlation: "events e where e.trace_id = s.trace_id and e.span_id = s.span_id"},
		}, func(f *search.FieldDefinition) (search.ResolvedExpression, error) {
			if strings.HasPrefix(f.Name, "event.") {
				return search.Text("e." + strings.TrimPrefix(f.Name, "event.")), nil
			}
			return search.Text("s." + f.Name), nil
		}, search.RejectUnindexedText)
	default:
		return search.Resolver("log", map[string]search.ValueOwner{
			"log": {Documents: map[string]string{"attributes": "l.attributes"}},
		}, func(f *search.FieldDefinition) (search.ResolvedExpression, error) {
			return search.Text("l." + f.Name), nil
		}, search.RejectUnindexedText)
	}
}

func TestSingleConditionMetricQueriesBypassCatalogueCTEs(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		node *search.QueryNode
	}{
		{
			name: "serviceIdentity field",
			node: &search.QueryNode{Type: "condition", Query: &search.Query{
				Field:         &search.FieldDefinition{Name: "serviceIdentity", SearchScope: "field"},
				FieldOperator: "=",
				Value:         "checkout",
			}},
		},
		{
			name: "wrapped in group",
			node: &search.QueryNode{Type: "group", Group: &search.QueryGroup{
				LogicalOperator: "AND",
				Children: []search.QueryNode{{Type: "condition", Query: &search.Query{
					Field:         &search.FieldDefinition{Name: "name", SearchScope: "field"},
					FieldOperator: "=",
					Value:         "http.server.duration",
				}}},
			}},
		},
		{
			name: "datapoint attribute",
			node: &search.QueryNode{Type: "condition", Query: &search.Query{
				Field:         &search.FieldDefinition{Name: "http.method", SearchScope: "attribute", AttributeScope: "datapoint", Type: "string"},
				FieldOperator: "=",
				Value:         "GET",
			}},
		},
		{
			name: "unscoped single attribute",
			node: &search.QueryNode{Type: "condition", Query: &search.Query{
				Field:         &search.FieldDefinition{Path: []any{"attributes", "service.name"}, Type: "string"},
				FieldOperator: "=",
				Value:         "checkout",
			}},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cte, where, args, err := BuildSearchSQL(
				tc.node,
				testMapper("metric"),
				"exists (select 1 from metric_points d where d.metric_id = s.id)",
				nil,
				"metric",
				"try_cast(search_record.root_key as uuid)=s.id",
			)
			require.NoError(t, err)
			require.Empty(t, cte, "single-condition metric search must not emit search_owners CTEs")
			require.NotContains(t, where, "search_owners")
			require.NotEmpty(t, args)
		})
	}
}

func TestSingleTokenUntargetedTextResolvesDistinctRootKeys(t *testing.T) {
	t.Parallel()
	for _, signal := range []string{"metric", "span", "log", "experiment"} {
		for _, op := range []string{"CONTAINS", "NOT CONTAINS"} {
			t.Run(fmt.Sprintf("%s_%s", signal, op), func(t *testing.T) {
				node := &search.QueryNode{
					Type: "group",
					Group: &search.QueryGroup{
						LogicalOperator: "AND",
						Children: []search.QueryNode{{
							Type:  "text",
							Query: &search.Query{FieldOperator: op, Value: "checkout"},
						}},
					},
				}
				cte, where, args, err := BuildSearchSQL(
					node,
					testMapper(signal),
					"time_ok",
					[]search.NamedParam{{Name: "t0", Value: "1"}},
					signal,
					"search_record.root_key = s.id::varchar",
				)
				require.NoError(t, err)
				require.Contains(t, cte, "search_matched_roots as materialized")
				require.NotContains(t, cte, "search_scope_refs")
				require.NotContains(t, cte, "search_scope as materialized")
				require.Contains(t, where, "and time_ok")
				require.Equal(t, []any{"1", "checkout"}, args)
			})
		}
	}
}

func TestMultiConditionSearchAvoidsFullTableScopeUnnest(t *testing.T) {
	t.Parallel()
	t.Run("metric identity pair bypasses search_owners completely", func(t *testing.T) {
		node := &search.QueryNode{
			Type: "group",
			Group: &search.QueryGroup{
				LogicalOperator: "AND",
				Children: []search.QueryNode{
					{Type: "condition", Query: &search.Query{
						Field:         &search.FieldDefinition{Name: "serviceIdentity", SearchScope: "field"},
						FieldOperator: "=",
						Value:         "checkout",
					}},
					{Type: "condition", Query: &search.Query{
						Field:         &search.FieldDefinition{Name: "name", SearchScope: "field"},
						FieldOperator: "CONTAINS",
						Value:         "latency",
					}},
				},
			},
		}
		cte, where, _, err := BuildSearchSQL(node, testMapper("metric"), "time_ok", nil, "metric", "try_cast(search_record.root_key as uuid)=s.id")
		require.NoError(t, err)
		require.Empty(t, cte)
		require.NotContains(t, where, "search_owners")
		require.Contains(t, where, "and time_ok")
	})

	t.Run("metric identity fields plus one child condition bypass search_owners", func(t *testing.T) {
		node := &search.QueryNode{
			Type: "group",
			Group: &search.QueryGroup{
				LogicalOperator: "AND",
				Children: []search.QueryNode{
					{Type: "condition", Query: &search.Query{
						Field:         &search.FieldDefinition{Name: "service.name", SearchScope: "attribute", AttributeScope: "resource", Type: "string"},
						FieldOperator: "=",
						Value:         "checkout",
					}},
					{Type: "condition", Query: &search.Query{
						Field:         &search.FieldDefinition{Name: "scope.name", SearchScope: "field"},
						FieldOperator: "=",
						Value:         "otelhttp",
					}},
					{Type: "condition", Query: &search.Query{
						Field:         &search.FieldDefinition{Name: "http.method", SearchScope: "attribute", AttributeScope: "datapoint", Type: "string"},
						FieldOperator: "=",
						Value:         "GET",
					}},
				},
			},
		}
		cte, where, _, err := BuildSearchSQL(node, testMapper("metric"), "time_ok", nil, "metric", "try_cast(search_record.root_key as uuid)=s.id")
		require.NoError(t, err)
		require.Empty(t, cte)
		require.NotContains(t, where, "search_owners")
		require.Contains(t, where, "and time_ok")
	})

	t.Run("mutable metric descriptor pair uses indexed ref join and bounded candidates", func(t *testing.T) {
		node := &search.QueryNode{
			Type: "group",
			Group: &search.QueryGroup{
				LogicalOperator: "AND",
				Children: []search.QueryNode{
					{Type: "condition", Query: &search.Query{
						Field:         &search.FieldDefinition{Name: "description", SearchScope: "field"},
						FieldOperator: "=",
						Value:         "request latency",
					}},
					{Type: "condition", Query: &search.Query{
						Field:         &search.FieldDefinition{Name: "revision", SearchScope: "attribute", AttributeScope: "metadata", Type: "string"},
						FieldOperator: "=",
						Value:         "v2",
					}},
				},
			},
		}
		cte, where, _, err := BuildSearchSQL(node, testMapper("metric"), "time_ok", nil, "metric", "try_cast(search_record.root_key as uuid)=s.id")
		require.NoError(t, err)
		require.NotContains(t, cte, "search_scope_refs")
		require.NotContains(t, cte, "owner='datapoint'")
		require.NotContains(t, cte, "owner='exemplar'")
		require.Contains(t, cte, "matched.ref='metric:record:'||mr.record_id::varchar")
		require.Contains(t, cte, "search_candidates as (select id, root_key from search_owners where signal='metric' and id in(")
		require.Contains(t, where, "and time_ok")
	})

	t.Run("multi-word text on span and log skips search_scope_refs", func(t *testing.T) {
		node := &search.QueryNode{
			Type:  "text",
			Query: &search.Query{FieldOperator: "CONTAINS", Value: "checkout failed"},
		}
		for _, signal := range []string{"span", "log", "metric"} {
			cte, _, args, err := BuildSearchSQL(node, testMapper(signal), "", nil, signal, "search_record.root_key = s.id::varchar")
			require.NoError(t, err)
			require.NotContains(t, cte, "search_scope_refs")
			require.NotContains(t, cte, "unnest(")
			require.Equal(t, []any{"checkout", "failed"}, args)
		}
	})

	t.Run("experiment multi-word text isolates signal=experiment joins", func(t *testing.T) {
		node := &search.QueryNode{
			Type:  "text",
			Query: &search.Query{FieldOperator: "CONTAINS", Value: "alpha beta"},
		}
		cte, _, _, err := BuildSearchSQL(node, nil, "", nil, "experiment", "search_record.root_key = e.id::varchar")
		require.NoError(t, err)
		require.Contains(t, cte, "p.signal='experiment'")
		require.Contains(t, cte, "g.signal='experiment'")
		require.Contains(t, cte, "o.signal='experiment'")
	})
}
