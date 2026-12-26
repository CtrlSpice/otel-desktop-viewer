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
			"span":     {Documents: map[string]string{"attributes": "s.attributes"}},
			"resource": {Documents: map[string]string{"attributes": "s.resource.attributes"}},
			"scope":    {Documents: map[string]string{"attributes": "s.scope.attributes"}},
			"event":    {Documents: map[string]string{"attributes": "e.attributes"}, Correlation: "unnest(s.events) as u(e)"},
			"link":     {Documents: map[string]string{"attributes": "l.attributes"}, Correlation: "unnest(s.links) as u(l)"},
		}, func(f *search.FieldDefinition) (search.ResolvedExpression, error) {
			if strings.HasPrefix(f.Name, "event.") {
				return search.Text("e." + strings.TrimPrefix(f.Name, "event.")), nil
			}
			if strings.HasPrefix(f.Name, "link.") {
				return search.Text("l." + strings.TrimPrefix(f.Name, "link.")), nil
			}
			return search.Text("s." + f.Name), nil
		}, search.RejectUnindexedText)
	case "experiment":
		return search.Resolver("experiment", map[string]search.ValueOwner{
			"experiment": {Documents: map[string]string{"config": "e.config", "metadata": "e.metadata"}},
			"case":       {Documents: map[string]string{"input": "c.input", "target": "c.target", "metadata": "c.metadata"}, Correlation: "eval_cases c where c.experiment_id = e.id"},
			"result":     {Documents: map[string]string{"output": "r.output", "extras": "r.extras"}, Correlation: "eval_results r where r.experiment_id = e.id"},
			"grade":      {Documents: map[string]string{"extras": "g.extras"}, Correlation: "eval_grades g where g.experiment_id = e.id"},
			"step":       {Documents: map[string]string{"input": "st.input", "output": "st.output", "extras": "st.extras"}, Correlation: "eval_steps st where st.experiment_id = e.id"},
		}, func(f *search.FieldDefinition) (search.ResolvedExpression, error) {
			if f.Name == "status" {
				return search.Text("r.status"), nil
			}
			return search.Text("e." + f.Name), nil
		}, search.RejectUnindexedText)
	default:
		return search.Resolver("log", map[string]search.ValueOwner{
			"log":      {Documents: map[string]string{"attributes": "l.attributes"}},
			"resource": {Documents: map[string]string{"attributes": "l.resource.attributes"}},
			"scope":    {Documents: map[string]string{"attributes": "l.scope.attributes"}},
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
	t.Run("datapoint attribute routes via search_postings without scanning metric_points", func(t *testing.T) {
		node := &search.QueryNode{Type: "condition", Query: &search.Query{
			Field:         &search.FieldDefinition{Name: "http.method", SearchScope: "attribute", AttributeScope: "datapoint", Type: "string"},
			FieldOperator: "=",
			Value:         "GET",
		}}
		cte, where, args, err := BuildSearchSQL(
			node,
			testMapper("metric"),
			"exists (select 1 from metric_points d where d.metric_id = s.id)",
			nil,
			"metric",
			"try_cast(search_record.root_key as uuid)=s.id",
		)
		require.NoError(t, err)
		require.Contains(t, cte, "from search_postings sp")
		require.Contains(t, cte, "from search_paths where")
		require.Contains(t, cte, "from search_values v")
		require.NotContains(t, cte, "metric_points")
		require.NotContains(t, cte, "metric:datapoint:")
		require.Contains(t, where, "s.id in(select root_uuid from search_candidates)")
		require.NotEmpty(t, args)
	})
	t.Run("unscoped single attribute routes via context and postings without metric_points", func(t *testing.T) {
		node := &search.QueryNode{Type: "condition", Query: &search.Query{
			Field:         &search.FieldDefinition{Path: []any{"attributes", "service.name"}, Type: "string"},
			FieldOperator: "=",
			Value:         "checkout",
		}}
		cte, where, args, err := BuildSearchSQL(
			node,
			testMapper("metric"),
			"exists (select 1 from metric_points d where d.metric_id = s.id)",
			nil,
			"metric",
			"try_cast(search_record.root_key as uuid)=s.id",
		)
		require.NoError(t, err)
		require.Contains(t, cte, "from search_postings sp")
		require.NotContains(t, cte, "metric_points")
		require.Contains(t, where, "s.resource_id in")
		require.Contains(t, where, "s.scope_id in")
		require.NotEmpty(t, args)
	})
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
				cte, where, args, err := BuildSearchSQLWithOptions(
					node,
					testMapper(signal),
					"time_ok",
					[]search.NamedParam{{Name: "t0", Value: "1"}},
					signal,
					"search_record.root_key = s.id::varchar",
					nil,
					SearchOptions{TraceLevelEligibility: signal == "span" && op == "CONTAINS"},
				)
				require.NoError(t, err)
				require.NotContains(t, cte, "search_owners")
				require.NotContains(t, cte, "search_scope_refs")
				require.NotContains(t, cte, "search_scope as materialized")
				require.Contains(t, where, "and time_ok")
				if signal == "span" && op == "NOT CONTAINS" {
					require.Contains(t, cte, "search_tok_raw_0 as materialized")
					require.Equal(t, []any{"1", "checkout", `[["checkout"]]`}, args)
				} else {
					require.Contains(t, cte, "search_postings_hits as materialized")
					require.Equal(t, []any{"1", "checkout"}, args)
				}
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

	t.Run("metric identity fields plus one non-attribute condition bypass search_owners", func(t *testing.T) {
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
						Field:         &search.FieldDefinition{Name: "scope.name", SearchScope: "field"},
						FieldOperator: "=",
						Value:         "otelhttp",
					}},
					{Type: "condition", Query: &search.Query{
						Field:         &search.FieldDefinition{Name: "description", SearchScope: "field"},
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

	t.Run("metric context attribute plus datapoint attribute avoid full-table scan and metric:datapoint concat", func(t *testing.T) {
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
		require.Contains(t, cte, "from search_postings sp")
		require.NotContains(t, cte, "search_scope_refs")
		require.NotContains(t, cte, "metric:datapoint:")
		require.NotContains(t, cte, "metric_points")
		require.Contains(t, where, "s.resource_id in")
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
		require.Contains(t, cte, "search_candidates as materialized (select distinct try_cast(root_key as uuid) as root_uuid from search_owners o where o.signal='metric' and o.id in(select id from search_matched_ids))")
		require.Contains(t, where, "and time_ok")
	})

	t.Run("multi-word text on span and log skips search_scope_refs and search_owners", func(t *testing.T) {
		node := &search.QueryNode{
			Type:  "text",
			Query: &search.Query{FieldOperator: "CONTAINS", Value: "checkout failed"},
		}
		for _, signal := range []string{"span", "log", "metric"} {
			cte, _, args, err := BuildSearchSQL(node, testMapper(signal), "", nil, signal, "search_record.root_key = s.id::varchar")
			require.NoError(t, err)
			require.NotContains(t, cte, "search_owners")
			require.NotContains(t, cte, "search_scope_refs")
			require.NotContains(t, cte, "unnest(")
			if signal == "log" {
				require.Equal(t, []any{"checkout", "failed"}, args)
			} else {
				require.Equal(t, []any{"checkout", "failed", `[["checkout"],["failed"]]`}, args)
			}
		}
	})

	t.Run("experiment multi-word text skips search_owners via root-grain prefilter and verify", func(t *testing.T) {
		node := &search.QueryNode{
			Type:  "text",
			Query: &search.Query{FieldOperator: "CONTAINS", Value: "alpha beta"},
		}
		cte, where, args, err := BuildSearchSQL(node, nil, "", nil, "experiment", "search_record.root_key = e.id::varchar")
		require.NoError(t, err)
		require.NotContains(t, cte, "search_owners")
		require.Contains(t, cte, "tp.signal in (5::utinyint)")
		require.Contains(t, where, "otel_token_mask(")
		require.Equal(t, []any{"alpha", "beta", `[["alpha"],["beta"]]`}, args)
	})
}

func TestSpanChildSearchModes(t *testing.T) {
	t.Parallel()
	eventName := search.QueryNode{Type: "condition", Query: &search.Query{
		Field:         &search.FieldDefinition{Name: "event.name", SearchScope: "field"},
		FieldOperator: "=",
		Value:         "exception",
	}}
	eventAttr := search.QueryNode{Type: "condition", Query: &search.Query{
		Field:         &search.FieldDefinition{Name: "exception.type", SearchScope: "attribute", AttributeScope: "event", Type: "string"},
		FieldOperator: "=",
		Value:         "boom",
	}}
	linkTrace := search.QueryNode{Type: "condition", Query: &search.Query{
		Field:         &search.FieldDefinition{Name: "link.traceId", SearchScope: "field"},
		FieldOperator: "=",
		Value:         "00000000000000000000000000000001",
	}}
	spanName := search.QueryNode{Type: "condition", Query: &search.Query{
		Field:         &search.FieldDefinition{Name: "name", SearchScope: "field"},
		FieldOperator: "=",
		Value:         "GET",
	}}

	for _, tc := range []struct {
		name       string
		node       *search.QueryNode
		wantUnnest string
		wantGlobal bool
	}{
		{name: "single event field", node: &eventName, wantUnnest: "list_filter(s.events, lambda e:"},
		{name: "single event attribute", node: &eventAttr, wantUnnest: "list_filter(s.events, lambda e:"},
		{name: "single link field", node: &linkTrace, wantUnnest: "list_filter(s.links, lambda l:"},
		{
			name:       "span field plus single event condition",
			node:       &search.QueryNode{Type: "group", Group: &search.QueryGroup{LogicalOperator: "AND", Children: []search.QueryNode{spanName, eventName}}},
			wantUnnest: "list_filter(s.events, lambda e:",
		},
		{
			name:       "two event conditions keep search_owners correlation",
			node:       &search.QueryNode{Type: "group", Group: &search.QueryGroup{LogicalOperator: "AND", Children: []search.QueryNode{eventName, eventAttr}}},
			wantGlobal: true,
		},
		{
			name:       "event and link conditions keep search_owners correlation",
			node:       &search.QueryNode{Type: "group", Group: &search.QueryGroup{LogicalOperator: "AND", Children: []search.QueryNode{eventName, linkTrace}}},
			wantGlobal: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cte, where, _, err := BuildSearchSQL(tc.node, testMapper("span"), "time_ok", nil, "span", "span_scope")
			require.NoError(t, err)
			if tc.wantGlobal {
				require.Contains(t, cte, "search_owners")
				require.Contains(t, where, "and time_ok")
				return
			}
			require.Empty(t, cte)
			require.NotContains(t, where, "search_owners")
			require.NotContains(t, where, "events e where")
			require.NotContains(t, where, "links l where")
			require.Contains(t, where, tc.wantUnnest)
			require.Contains(t, where, "and time_ok")
		})
	}
}

func TestFreeTextUsesTokenTrigramPrefilterAndSignalPostings(t *testing.T) {
	t.Parallel()
	single := &search.QueryNode{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: "checkout"}}
	cte, where, args, err := BuildSearchSQLWithOptions(single, testMapper("span"), "time_ok", nil, "span", stdSpanScope, nil, SearchOptions{TraceLevelEligibility: true})
	require.NoError(t, err)
	require.Contains(t, cte, "contains(token, $1)")
	require.NotContains(t, cte, "lower(")
	require.Contains(t, cte, "(sig0 &")
	require.Contains(t, cte, "tp.signal in (0::utinyint,1::utinyint,2::utinyint)")
	require.NotContains(t, cte, "search_owners")
	require.Contains(t, where, "s.trace_id in (select root_id from search_postings_hits where signal = 2::utinyint)")
	require.Contains(t, where, "and time_ok")
	require.Equal(t, []any{"checkout"}, args)

	multi := &search.QueryNode{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: "checkout GET"}}
	mCTE, mWhere, mArgs, err := BuildSearchSQL(multi, testMapper("metric"), "time_ok", nil, "metric", stdMetricScope)
	require.NoError(t, err)
	require.Contains(t, mCTE, "contains(token, $1)")
	require.Contains(t, mCTE, "contains(token, $2)")
	require.NotContains(t, mCTE, "lower(")
	require.Contains(t, mCTE, "tp.signal in (0::utinyint,1::utinyint,4::utinyint)")
	require.NotContains(t, mCTE, "search_owners")
	require.Contains(t, mWhere, "otel_token_mask($3")
	require.Contains(t, mWhere, "and time_ok")
	require.Equal(t, []any{"checkout", "get", `[["checkout"],["get"]]`}, mArgs)
}

func TestQuotedMultiWordFreeTextUsesSameOwnerSinglePass(t *testing.T) {
	t.Parallel()
	quoted := &search.QueryNode{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: `"payment retry"`}}
	cte, where, args, err := BuildSearchSQL(quoted, nil, "", nil, "experiment", "search_record.root_key = e.id::varchar")
	require.NoError(t, err)
	require.Contains(t, cte, "tp1.signal = tp0.signal and tp1.root_id = tp0.root_id")
	require.NotContains(t, cte, "search_scope_refs")
	require.NotContains(t, cte, "search_owners")
	require.Contains(t, where, "otel_token_mask($3")
	require.Equal(t, []any{"payment", "retry", `[["payment","retry"]]`}, args)

	unquoted := &search.QueryNode{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: "payment retry"}}
	uCTE, uWhere, uArgs, err := BuildSearchSQL(unquoted, nil, "", nil, "experiment", "search_record.root_key = e.id::varchar")
	require.NoError(t, err)
	require.NotContains(t, uCTE, "search_owners")
	require.NotContains(t, uCTE, "search_scope_refs")
	require.Contains(t, uWhere, "otel_token_mask($3")
	require.Equal(t, []any{"payment", "retry", `[["payment"],["retry"]]`}, uArgs)
}

func TestShortFreeTextUsesExactTokenMatchSQL(t *testing.T) {
	t.Parallel()
	short := &search.QueryNode{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: "db"}}
	cte, _, args, err := BuildSearchSQL(short, testMapper("log"), "", nil, "log", stdLogScope)
	require.NoError(t, err)
	require.Contains(t, cte, "token_len = 2 and token_hash =")
	require.Contains(t, cte, "token = $1")
	require.NotContains(t, cte, "lower(")
	require.NotContains(t, cte, "sig0")
	require.Equal(t, []any{"db"}, args)
}

func TestUnscopedLogConditionsRouteViaAttributeCatalogueAndFieldsStayNative(t *testing.T) {
	t.Parallel()
	unscopedA := search.QueryNode{Type: "condition", Query: &search.Query{
		Field:         &search.FieldDefinition{Path: []any{"attributes", "http.method"}, Type: "string"},
		FieldOperator: "=",
		Value:         "GET",
	}}
	unscopedB := search.QueryNode{Type: "condition", Query: &search.Query{
		Field:         &search.FieldDefinition{Path: []any{"attributes", "service.name"}, Type: "string"},
		FieldOperator: "=",
		Value:         "checkout",
	}}

	logGroup := &search.QueryNode{Type: "group", Group: &search.QueryGroup{
		LogicalOperator: "AND",
		Children:        []search.QueryNode{unscopedA, unscopedB},
	}}
	logCTE, logWhere, _, err := BuildSearchSQL(logGroup, testMapper("log"), "time_ok", nil, "log", stdLogScope)
	require.NoError(t, err)
	require.Contains(t, logCTE, "from search_postings sp")
	require.NotContains(t, logCTE, "search_scope_refs")
	require.Contains(t, logWhere, "l.resource.id in")
	require.Contains(t, logWhere, "and time_ok")

	logField := &search.QueryNode{Type: "condition", Query: &search.Query{
		Field:         &search.FieldDefinition{Name: "serviceName", SearchScope: "field"},
		FieldOperator: "=",
		Value:         "checkout",
	}}
	fieldCTE, fieldWhere, _, err := BuildSearchSQL(logField, testMapper("log"), "time_ok", nil, "log", stdLogScope)
	require.NoError(t, err)
	require.Empty(t, fieldCTE)
	require.NotContains(t, fieldWhere, "search_owners")
}

func TestSharedScopeDeduplicatesCrossSignalTokens(t *testing.T) {
	t.Parallel()
	tree := &search.QueryNode{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: "checkout GET"}}
	shared := NewSharedScope([]SharedSignalQuery{
		{Signal: "span", Node: tree},
		{Signal: "log", Node: tree},
		{Signal: "metric", Node: tree},
	})
	require.NotNil(t, shared)
	require.Equal(t, []any{"checkout", "get"}, shared.Args())
	require.Contains(t, shared.CTEs(), "search_shared_toks_0")
	require.Contains(t, shared.CTEs(), "search_shared_toks_1")
	require.Equal(t, 2, strings.Count(shared.CTEs(), "from search_tokens"))

	spanCTE, _, spanArgs, err := BuildSearchSQLWithScope(tree, testMapper("span"), "s.start_time >= $1", []search.NamedParam{{Name: "t0", Value: "10"}}, "span", stdSpanScope, shared)
	require.NoError(t, err)
	require.NotContains(t, spanCTE, "from search_tokens")
	require.NotContains(t, spanCTE, "from search_token_postings")
	require.Equal(t, []any{"10", `[["checkout"],["get"]]`}, spanArgs)

	logCTE, _, logArgs, err := BuildSearchSQLWithScope(tree, testMapper("log"), "l.timestamp >= $1", []search.NamedParam{{Name: "t0", Value: "10"}}, "log", stdLogScope, shared)
	require.NoError(t, err)
	require.NotContains(t, logCTE, "from search_tokens")
	require.NotContains(t, logCTE, "from search_token_postings")
	require.Equal(t, []any{"10"}, logArgs)
}

func TestOrWithBlankTextDoesNotDropIndexedBranch(t *testing.T) {
	t.Parallel()
	node := &search.QueryNode{
		Type: "group",
		Group: &search.QueryGroup{
			LogicalOperator: "OR",
			Children: []search.QueryNode{
				{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: "   "}},
				{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: "checkout GET"}},
			},
		},
	}
	cte, _, args, err := BuildSearchSQL(node, testMapper("span"), "time_ok", nil, "span", stdSpanScope)
	require.NoError(t, err)
	require.NotContains(t, cte, "select 0::bigint as id where false")
	require.Contains(t, cte, "search_tok_raw_0")
	require.Contains(t, cte, "search_tok_raw_1")
	require.Equal(t, []any{"checkout", "get", `[["checkout"],["get"]]`}, args)
}

func TestMixedRootAndTextQueriesFactorRootPredicatesOutOfSearchOwners(t *testing.T) {
	t.Parallel()
	rootField := search.QueryNode{Type: "condition", Query: &search.Query{
		Field:         &search.FieldDefinition{Name: "service_name", SearchScope: "field"},
		FieldOperator: "=",
		Value:         "frontend",
	}}
	textHit := search.QueryNode{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: "internal"}}
	notTextHit := search.QueryNode{Type: "text", Query: &search.Query{FieldOperator: "NOT CONTAINS", Value: "healthcheck"}}
	unscopedAttr := search.QueryNode{Type: "condition", Query: &search.Query{
		Field:         &search.FieldDefinition{Path: []any{"attributes", "http.method"}, Type: "string"},
		FieldOperator: "=",
		Value:         "GET",
	}}

	t.Run("AND factors root predicate outside search_owners and UDF verify", func(t *testing.T) {
		node := &search.QueryNode{Type: "group", Group: &search.QueryGroup{LogicalOperator: "AND", Children: []search.QueryNode{rootField, textHit}}}
		cte, where, args, err := BuildSearchSQL(node, testMapper("span"), "time_ok", nil, "span", stdSpanScope)
		require.NoError(t, err)
		require.NotContains(t, cte, "search_owners")
		require.NotContains(t, cte, "search_child_chains")
		require.Contains(t, cte, "search_tok_raw_0 as materialized")
		require.Contains(t, where, "s.service_name = $1")
		require.Contains(t, where, "otel_token_mask($3")
		require.Equal(t, []any{"frontend", "internal", `[["internal"]]`}, args)
	})

	t.Run("OR evaluates root predicate once and avoids search_owners", func(t *testing.T) {
		node := &search.QueryNode{Type: "group", Group: &search.QueryGroup{LogicalOperator: "OR", Children: []search.QueryNode{rootField, textHit}}}
		cte, where, args, err := BuildSearchSQL(node, testMapper("span"), "time_ok", nil, "span", stdSpanScope)
		require.NoError(t, err)
		require.NotContains(t, cte, "search_owners")
		require.Equal(t, 1, strings.Count(where, "s.service_name = $1"))
		require.Contains(t, where, "otel_token_mask($3")
		require.Equal(t, []any{"frontend", "internal", `[["internal"]]`}, args)
	})

	t.Run("NOT CONTAINS with root predicate uses root-grain short-circuit without search_owners", func(t *testing.T) {
		node := &search.QueryNode{Type: "group", Group: &search.QueryGroup{LogicalOperator: "AND", Children: []search.QueryNode{rootField, notTextHit}}}
		cte, where, args, err := BuildSearchSQL(node, testMapper("span"), "time_ok", nil, "span", stdSpanScope)
		require.NoError(t, err)
		require.NotContains(t, cte, "search_owners")
		require.Contains(t, cte, "search_tok_raw_0 as materialized")
		require.Contains(t, where, "s.trace_id not in (select root_id from search_tok_raw_0 where signal = 2::utinyint)")
		require.Equal(t, []any{"frontend", "healthcheck", `[["healthcheck"]]`}, args)
	})

	t.Run("unscoped attribute AND text distributes cleanly without fallback scan", func(t *testing.T) {
		node := &search.QueryNode{Type: "group", Group: &search.QueryGroup{LogicalOperator: "AND", Children: []search.QueryNode{unscopedAttr, textHit}}}
		cte, where, _, err := BuildSearchSQL(node, testMapper("span"), "time_ok", nil, "span", stdSpanScope)
		require.NoError(t, err)
		require.NotContains(t, cte, "from search_owners where signal='span' and parent_ref is null")
		require.Contains(t, cte, "search_tok_raw_0")
		require.Contains(t, cte, "search_raw_0")
		require.NotContains(t, where, "exists(select 1 from search_active_cands")
	})
}

func TestHotSpot3ContextGuardsAndMetricRecordsRouting(t *testing.T) {
	t.Parallel()
	single := &search.QueryNode{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: "postgresql"}}
	for _, signal := range []string{"span", "log", "metric"} {
		t.Run(signal+"_single_text_guards_ctx", func(t *testing.T) {
			cte, where, _, err := BuildSearchSQLWithOptions(single, testMapper(signal), "time_ok", nil, signal, "search_record.root_key = s.id::varchar", nil, SearchOptions{TraceLevelEligibility: signal == "span"})
			require.NoError(t, err)
			require.NotContains(t, cte, "search_owners")
			require.Contains(t, where, "exists(select 1 from search_postings_hits where signal = 0::utinyint)")
			require.Contains(t, where, "exists(select 1 from search_postings_hits where signal = 1::utinyint)")
		})
	}

	multiMetric := &search.QueryNode{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: "postgresql latency"}}
	mCTE, mWhere, _, err := BuildSearchSQL(multiMetric, testMapper("metric"), "time_ok", nil, "metric", stdMetricScope)
	require.NoError(t, err)
	require.NotContains(t, mCTE, "search_owners")
	require.Contains(t, mWhere, "from metric_records mr")
	require.NotContains(t, mCTE, "o.resource_ref")
	require.NotContains(t, mCTE, "o.scope_ref")
}

func TestCombineGroupNegatedMultiWordAndCaseOnlyMaskJoins(t *testing.T) {
	t.Parallel()

	andNegQuery := &search.QueryNode{
		Type: "group",
		Group: &search.QueryGroup{
			LogicalOperator: "AND",
			Children: []search.QueryNode{
				{
					Type: "condition",
					Query: &search.Query{
						Field:         &search.FieldDefinition{Name: "name", SearchScope: "field"},
						FieldOperator: "=",
						Value:         "ok",
					},
				},
				{
					Type:  "text",
					Query: &search.Query{FieldOperator: "NOT CONTAINS", Value: "alpha beta"},
				},
			},
		},
	}

	for _, tc := range []struct {
		signal string
		scope  string
		want   string
	}{
		{signal: "span", scope: stdSpanScope, want: "not ("},
		{signal: "log", scope: "search_record.root_key = l.id::varchar", want: "not ("},
		{signal: "metric", scope: stdMetricScope, want: "not exists (select 1 from metric_records mr"},
		{signal: "experiment", scope: "search_record.root_key = e.id::varchar", want: "not ("},
	} {
		t.Run("and_not_contains_"+tc.signal, func(t *testing.T) {
			_, where, _, err := BuildSearchSQL(andNegQuery, testMapper(tc.signal), "", nil, tc.signal, tc.scope)
			require.NoError(t, err)
			require.Contains(t, where, tc.want)
		})
	}

	unscopedNegOr := &search.QueryNode{
		Type: "group",
		Group: &search.QueryGroup{
			LogicalOperator: "OR",
			Children: []search.QueryNode{
				{
					Type: "condition",
					Query: &search.Query{
						Field:         &search.FieldDefinition{SearchScope: "field", Owner: "", Path: []any{"input", "x"}, Type: "string"},
						FieldOperator: "=",
						Value:         "1",
					},
				},
				{
					Type:  "text",
					Query: &search.Query{FieldOperator: "NOT CONTAINS", Value: "foo"},
				},
			},
		},
	}
	_, caseWhere, _, err := BuildEvalCaseMatchSQL(unscopedNegOr, testMapper("experiment"), EvalCaseMatchOptions{
		RunIDParam:   "$1::uuid",
		CasesTable:   "exp_cases",
		ResultsTable: "exp_results",
		GradesTable:  "exp_grades",
	})
	require.NoError(t, err)
	require.NotContains(t, caseWhere, "left join search_eval_res_masks_")
	require.NotContains(t, caseWhere, "left join search_eval_res_grade_masks_")

	complexNegAnd := &search.QueryNode{
		Type: "group",
		Group: &search.QueryGroup{
			LogicalOperator: "AND",
			Children: []search.QueryNode{
				{
					Type: "group",
					Group: &search.QueryGroup{
						LogicalOperator: "OR",
						Children: []search.QueryNode{
							{Type: "text", Query: &search.Query{FieldOperator: "NOT CONTAINS", Value: `"foo bar"`}},
							{
								Type: "condition",
								Query: &search.Query{
									Field:         &search.FieldDefinition{SearchScope: "field", Owner: "", Path: []any{"metadata", "k"}, Type: "string"},
									FieldOperator: "=",
									Value:         "v",
								},
							},
						},
					},
				},
				{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: "baz"}},
			},
		},
	}
	_, complexCaseWhere, _, err := BuildEvalCaseMatchSQL(complexNegAnd, testMapper("experiment"), EvalCaseMatchOptions{
		RunIDParam:   "$1::uuid",
		CasesTable:   "exp_cases",
		ResultsTable: "exp_results",
		GradesTable:  "exp_grades",
	})
	require.NoError(t, err)
	require.NotContains(t, complexCaseWhere, "cross join exp_header e left join search_eval_res_masks_")
	require.NotContains(t, complexCaseWhere, "cross join exp_header e left join search_eval_res_grade_masks_")

	_, expWhere, _, err := BuildSearchSQL(complexNegAnd, testMapper("experiment"), "", nil, "experiment", "search_record.root_key = e.id::varchar")
	require.NoError(t, err)
	require.NotContains(t, expWhere, "from eval_cases c left join search_eval_res_masks_")
	require.NotContains(t, expWhere, "from eval_cases c left join search_eval_res_grade_masks_")
}

func TestScalarStepQueriesUseEvalStepRowsWithoutPayloadJoin(t *testing.T) {
	t.Parallel()
	stepMapper := search.Resolver("experiment", map[string]search.ValueOwner{
		"experiment": {Documents: map[string]string{"config": "e.config", "metadata": "e.metadata"}},
		"case":       {Documents: map[string]string{"input": "c.input", "target": "c.target", "metadata": "c.metadata"}, Correlation: "eval_cases c where c.experiment_id = e.id"},
		"result":     {Documents: map[string]string{"output": "r.output", "extras": "r.extras"}, Correlation: "eval_results r where r.experiment_id = e.id"},
		"grade":      {Documents: map[string]string{"extras": "g.extras"}, Correlation: "eval_grades g where g.experiment_id = e.id"},
		"step":       {Documents: map[string]string{"input": "st.input", "output": "st.output", "extras": "st.extras"}, Correlation: "eval_steps st where st.experiment_id = e.id"},
	}, func(f *search.FieldDefinition) (search.ResolvedExpression, error) {
		switch f.Name {
		case "step.name":
			return search.Text("st.name"), nil
		case "step.hasError":
			return search.Boolean("((st.error_message is not null and trim(st.error_message) <> '') or lower(coalesce(st.status, '')) in ('error', 'errored', 'fail', 'failed'))"), nil
		case "step.errorPattern":
			return search.Text("case when st.error_message is not null then st.error_message else null::varchar end"), nil
		default:
			return search.Text("e." + f.Name), nil
		}
	}, search.RejectUnindexedText)

	scalarCases := []struct {
		name string
		node *search.QueryNode
	}{
		{
			name: "step.name",
			node: &search.QueryNode{Type: "condition", Query: &search.Query{
				Field:         &search.FieldDefinition{Name: "step.name", SearchScope: "field", Type: "string"},
				FieldOperator: "=",
				Value:         "grafana_query_prometheus",
			}},
		},
		{
			name: "step.hasError",
			node: &search.QueryNode{Type: "condition", Query: &search.Query{
				Field:         &search.FieldDefinition{Name: "step.hasError", SearchScope: "field", Type: "boolean"},
				FieldOperator: "=",
				Value:         "true",
			}},
		},
		{
			name: "step.errorPattern",
			node: &search.QueryNode{Type: "condition", Query: &search.Query{
				Field:         &search.FieldDefinition{Name: "step.errorPattern", SearchScope: "field", Type: "string"},
				FieldOperator: "CONTAINS",
				Value:         "timeout",
			}},
		},
	}

	for _, tc := range scalarCases {
		t.Run(tc.name, func(t *testing.T) {
			require.False(t, QueryStepNeedsPayload(tc.node))

			cte, _, _, err := BuildSearchSQL(tc.node, stepMapper, "", nil, "experiment", "search_record.root_key = e.id::varchar")
			require.NoError(t, err)
			require.Contains(t, cte, "eval_step_rows st")
			require.NotContains(t, cte, "eval_steps")
			require.NotContains(t, cte, "eval_step_payloads")

			_, caseWhere, _, err := BuildEvalCaseMatchSQL(tc.node, stepMapper, EvalCaseMatchOptions{
				RunIDParam:   "$1::uuid",
				CasesTable:   "exp_cases",
				ResultsTable: "exp_results",
				GradesTable:  "exp_grades",
			})
			require.NoError(t, err)
			require.Contains(t, caseWhere, "eval_step_rows st")
			require.NotContains(t, caseWhere, "eval_steps")
			require.NotContains(t, caseWhere, "eval_step_payloads")
		})
	}

	payloadNode := &search.QueryNode{Type: "condition", Query: &search.Query{
		Field:         &search.FieldDefinition{Owner: "step", Path: []any{"input", "prompt"}, SearchScope: "field", Type: "string"},
		FieldOperator: "CONTAINS",
		Value:         "latency",
	}}
	require.True(t, QueryStepNeedsPayload(payloadNode))
	cte, _, _, err := BuildSearchSQL(payloadNode, stepMapper, "", nil, "experiment", "search_record.root_key = e.id::varchar")
	require.NoError(t, err)
	require.Contains(t, cte, "eval_steps st")
}

func TestDistributeExperimentGradeANDRespectsComboBoundAndIsolatesBranches(t *testing.T) {
	t.Parallel()
	gradeCond := func(val string) search.QueryNode {
		return search.QueryNode{Type: "condition", Query: &search.Query{
			Field:         &search.FieldDefinition{Name: "grade.name", SearchScope: "field", Type: "string"},
			FieldOperator: "=",
			Value:         val,
		}}
	}
	runCond := func(val string) search.QueryNode {
		return search.QueryNode{Type: "condition", Query: &search.Query{
			Field:         &search.FieldDefinition{Name: "name", SearchScope: "field", Type: "string"},
			FieldOperator: "=",
			Value:         val,
		}}
	}

	// Within maxCombos=8: 2x2=4 branches, each independently cloned with fixed children.
	within := &search.QueryNode{
		Type: "group",
		Group: &search.QueryGroup{
			LogicalOperator: "AND",
			Children: []search.QueryNode{
				runCond("fixed-run"),
				{Type: "group", Group: &search.QueryGroup{LogicalOperator: "OR", Children: []search.QueryNode{gradeCond("a"), runCond("b")}}},
				{Type: "group", Group: &search.QueryGroup{LogicalOperator: "OR", Children: []search.QueryNode{gradeCond("c"), runCond("d")}}},
			},
		},
	}
	expanded := distributeExperimentGradeAND(within)
	require.NotSame(t, within, expanded)
	require.Equal(t, "OR", expanded.Group.LogicalOperator)
	require.Len(t, expanded.Group.Children, 4)
	seen := make(map[string]bool, 4)
	for _, br := range expanded.Group.Children {
		require.Equal(t, "AND", br.Group.LogicalOperator)
		require.Len(t, br.Group.Children, 3)
		key := br.Group.Children[0].Query.Value + "|" + br.Group.Children[1].Query.Value + "|" + br.Group.Children[2].Query.Value
		seen[key] = true
	}
	require.True(t, seen["fixed-run|a|c"])
	require.True(t, seen["fixed-run|a|d"])
	require.True(t, seen["fixed-run|b|c"])
	require.True(t, seen["fixed-run|b|d"])

	// Exceeding maxCombos=8: 3x3=9 leaves the input node unexpanded.
	over := &search.QueryNode{
		Type: "group",
		Group: &search.QueryGroup{
			LogicalOperator: "AND",
			Children: []search.QueryNode{
				{Type: "group", Group: &search.QueryGroup{LogicalOperator: "OR", Children: []search.QueryNode{gradeCond("a"), runCond("b"), runCond("c")}}},
				{Type: "group", Group: &search.QueryGroup{LogicalOperator: "OR", Children: []search.QueryNode{gradeCond("d"), runCond("e"), runCond("f")}}},
			},
		},
	}
	require.Same(t, over, distributeExperimentGradeAND(over))
}

func TestCompactSQLParams(t *testing.T) {
	t.Parallel()

	t.Run("drops holes and leaves quoted strings comments and dollar quotes untouched", func(t *testing.T) {
		sql := `select '$1 it''s $2', "col$2", $$ $2 $$, $tag$ $2 $tag$, /* outer /* $2 */ $2 */ -- $2` + "\n" + `where a = $1 and b = $3 and c = $5`
		out, args := compactSQLParamString(sql, []any{"v1", "drop2", "v3", "drop4", "v5", "drop6"}, 0)
		wantSQL := `select '$1 it''s $2', "col$2", $$ $2 $$, $tag$ $2 $tag$, /* outer /* $2 */ $2 */ -- $2` + "\n" + `where a = $1 and b = $2 and c = $3`
		require.Equal(t, wantSQL, out)
		require.Equal(t, []any{"v1", "v3", "v5"}, args)
	})

	t.Run("preserves caller reserved prefix slots while compacting later holes", func(t *testing.T) {
		parts, args := compactSQLParams(
			[]string{"with cte as (select $4)", "where col = $6"},
			[]any{"t0", "t1", "drop3", "v4", "drop5", "v6"},
			2,
		)
		require.Equal(t, []string{"with cte as (select $3)", "where col = $4"}, parts)
		require.Equal(t, []any{"t0", "t1", "v4", "v6"}, args)
	})

	t.Run("returns nil args when nothing is referenced", func(t *testing.T) {
		out, args := compactSQLParamString("select 1 where false", []any{"unused1", "unused2"}, 0)
		require.Equal(t, "select 1 where false", out)
		require.Nil(t, args)
	})

	t.Run("dense queries remain untouched", func(t *testing.T) {
		inParts := []string{"with c as (select $1)", "where x = $2"}
		inArgs := []any{"a", "b"}
		parts, args := compactSQLParams(inParts, inArgs, 0)
		require.Equal(t, inParts, parts)
		require.Equal(t, inArgs, args)
	})
}

func TestPositionalParamsDenseOnPrunedAndFoldedQueries(t *testing.T) {
	t.Parallel()
	assertDense := func(t *testing.T, parts []string, args []any) {
		t.Helper()
		seen := make(map[int]bool, len(args))
		for _, stmt := range parts {
			for i := 0; i < len(stmt); {
				next, pos, ok := nextSQLParamToken(stmt, i)
				if ok {
					require.GreaterOrEqual(t, pos, 1, "invalid $0 placeholder in %s", stmt)
					require.LessOrEqual(t, pos, len(args), "out-of-range placeholder $%d for %d args in %s", pos, len(args), stmt)
					seen[pos] = true
				}
				i = next
			}
		}
		for k := 1; k <= len(args); k++ {
			require.True(t, seen[k], "unreferenced parameter $%d (value=%v) in parts=%v", k, args[k-1], parts)
		}
	}

	cond := func(name, op, val string) search.QueryNode {
		return search.QueryNode{Type: "condition", Query: &search.Query{
			Field:         &search.FieldDefinition{Name: name, SearchScope: "field"},
			FieldOperator: op,
			Value:         val,
		}}
	}
	text := func(op, val string) search.QueryNode {
		return search.QueryNode{Type: "text", Query: &search.Query{
			FieldOperator: op,
			Value:         val,
		}}
	}
	grp := func(op string, children ...search.QueryNode) search.QueryNode {
		return search.QueryNode{Type: "group", Group: &search.QueryGroup{
			LogicalOperator: op,
			Children:        children,
		}}
	}

	reproducers := []struct {
		name string
		node *search.QueryNode
	}{
		{
			name: "and_not_text_event_and_link_pruned",
			node: func() *search.QueryNode {
				n := grp("AND", text("NOT CONTAINS", "timeout"), cond("event.name", "=", "a"), cond("link.traceState", "=", "b"))
				return &n
			}(),
		},
		{
			name: "or_pruned_event_link_not_text_and_status_eq",
			node: func() *search.QueryNode {
				n := grp("OR", grp("AND", cond("event.name", "=", "a"), cond("link.traceState", "=", "b"), text("NOT CONTAINS", "timeout")), cond("statusCode", "=", "Error"))
				return &n
			}(),
		},
		{
			name: "or_pruned_event_link_pos_text_and_status_neq",
			node: func() *search.QueryNode {
				n := grp("OR", grp("AND", cond("event.name", "=", "a"), cond("link.traceState", "=", "b"), text("CONTAINS", "timeout")), cond("statusCode", "!=", "Error"))
				return &n
			}(),
		},
		{
			name: "or_folded_false_and_group_and_text",
			node: func() *search.QueryNode {
				n := grp("OR", grp("AND", cond("statusCode", "=", "Error"), text("CONTAINS", "   ")), text("CONTAINS", "timeout"))
				return &n
			}(),
		},
		{
			name: "and_folded_true_or_group_and_text",
			node: func() *search.QueryNode {
				n := grp("AND", grp("OR", cond("statusCode", "=", "Error"), text("NOT CONTAINS", "   ")), text("CONTAINS", "timeout"))
				return &n
			}(),
		},
	}

	timeCond := "s.start_time >= $1 and s.start_time <= $2"
	timeParams := []search.NamedParam{{Name: "t0", Value: uint64(100)}, {Name: "t1", Value: uint64(200)}}

	for _, tc := range reproducers {
		t.Run(tc.name, func(t *testing.T) {
			for _, windowed := range []bool{false, true} {
				tcCond := ""
				var tcParams []search.NamedParam
				if windowed {
					tcCond = timeCond
					tcParams = timeParams
				}

				cte, where, args, err := BuildSearchSQL(tc.node, testMapper("span"), tcCond, tcParams, "span", stdSpanScope)
				require.NoError(t, err)
				assertDense(t, []string{cte, where}, args)

				oCTE, oWhere, oArgs, err := BuildSearchSQLWithOptions(tc.node, testMapper("span"), tcCond, tcParams, "span", stdSpanScope, nil, SearchOptions{SkipAttributeCatalogue: true})
				require.NoError(t, err)
				assertDense(t, []string{oCTE, oWhere}, oArgs)

				stmt, mArgs, err := BuildSpanMatchingSQL(tc.node, testMapper("span"), tcCond, tcParams, stdSpanScope, nil, "s.span_id")
				require.NoError(t, err)
				assertDense(t, []string{stmt}, mArgs)
			}
		})
	}
}
