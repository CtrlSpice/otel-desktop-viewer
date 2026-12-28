package discovery

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestConnectionRecordsEliminatesCorrelatedSubquery(t *testing.T) {
	t.Parallel()
	identity := strings.Repeat("a", 64)
	target := strings.Repeat("b", 64)
	start, end := "100", "200"

	for _, tc := range []struct {
		name  string
		query Query
		build func(*Builder, Query) string
	}{
		{
			name:  "connectionRecords/unbounded",
			query: Query{ServiceIdentity: &identity},
			build: func(b *Builder, q Query) string { return b.connectionRecords(q) },
		},
		{
			name:  "connectionRecords/bounded-custom-source",
			query: Query{ServiceIdentity: &identity, StartTime: &start, EndTime: &end, Sources: Sources{Spans: "home_spans"}},
			build: func(b *Builder, q Query) string { return b.connectionRecords(q) },
		},
		{
			name:  "ServiceConnections/json",
			query: Query{ServiceIdentity: &identity, StartTime: &start, EndTime: &end, Sources: Sources{Spans: "home_spans"}},
			build: func(b *Builder, q Query) string { return b.ServiceConnections(q) },
		},
		{
			name:  "ServiceConnections/native",
			query: Query{ServiceIdentity: &identity, Native: true, Sources: Sources{Spans: "home_spans"}},
			build: func(b *Builder, q Query) string { return b.ServiceConnections(q) },
		},
		{
			name:  "ServiceConnectionSpans/json",
			query: Query{ServiceIdentity: &identity, StartTime: &start, EndTime: &end},
			build: func(b *Builder, q Query) string { return b.ServiceConnectionSpans(q, target) },
		},
		{
			name:  "ServiceConnectionSpans/native",
			query: Query{ServiceIdentity: &identity, Native: true, Sources: Sources{Spans: "home_spans"}},
			build: func(b *Builder, q Query) string { return b.ServiceConnectionSpans(q, target) },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var b Builder
			stmt := tc.build(&b, tc.query)
			require.NotContains(t, stmt, "select sr.service_ref from search_service_resources")
			require.NotContains(t, stmt, "select s.*")
			require.NotContains(t, stmt, "select *, start_time as time_ns")
			require.Contains(t, stmt, "join search_service_resources sr on sr.resource_id = s.resource.id")
			require.Contains(t, stmt, "select s.trace_id, s.span_id, s.parent_span_id, s.start_time, s.end_time,")
			require.Contains(t, stmt, "s.name, s.status_code, sr.service_ref as identity")
			if tc.query.StartTime != nil {
				require.Contains(t, stmt, "where s.start_time >= ")
			} else {
				require.NotContains(t, stmt, "where true")
			}
			for _, upper := range []string{"SELECT ", "FROM ", "JOIN ", "WHERE ", "WITH ", "GROUP BY ", "ORDER BY "} {
				require.NotContains(t, stmt, upper, "SQL keywords must stay lowercase")
			}
		})
	}
}

func TestQueryUnfiltered(t *testing.T) {
	t.Parallel()
	empty := ""
	require.True(t, (Query{}).Unfiltered())
	require.True(t, (Query{Native: true}).Unfiltered())

	for _, tc := range []struct {
		name  string
		query Query
	}{
		{name: "StartTime", query: Query{StartTime: &empty}},
		{name: "EndTime", query: Query{EndTime: &empty}},
		{name: "Service", query: Query{Service: "api"}},
		{name: "ServiceName", query: Query{ServiceName: &empty}},
		{name: "Namespace", query: Query{Namespace: &empty}},
		{name: "ServiceIdentity", query: Query{ServiceIdentity: &empty}},
		{name: "Sources.Spans", query: Query{Sources: Sources{Spans: "home_spans"}}},
		{name: "Sources.Logs", query: Query{Sources: Sources{Logs: "home_logs"}}},
		{name: "Sources.Metrics", query: Query{Sources: Sources{Metrics: "home_metrics"}}},
		{name: "Sources.MetricResources", query: Query{Sources: Sources{MetricResources: "home_metric_resources"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.False(t, tc.query.Unfiltered())
		})
	}
}

func TestCatalogueKeysValidationAndShape(t *testing.T) {
	t.Parallel()
	start := "100"
	var filteredBuilder Builder
	_, err := filteredBuilder.CatalogueKeys(Query{StartTime: &start}, Location{Signal: "traces", OwnerType: "span"})
	require.Error(t, err)

	for _, tc := range []struct {
		signal, ownerType string
	}{
		{"unknown", "span"},
		{"traces", "log"},
		{"logs", "span"},
		{"metrics", "span"},
	} {
		var cb, rb Builder
		_, cErr := cb.CatalogueKeys(Query{}, Location{Signal: tc.signal, OwnerType: tc.ownerType})
		_, rErr := rb.RecordsFrom(tc.signal, tc.ownerType, Query{})
		require.Error(t, cErr)
		require.Equal(t, rErr.Error(), cErr.Error())
	}

	allPairs := []struct {
		signal, ownerType, pathOwner, pathRoot string
		needsLiveRefs                          bool
	}{
		{"traces", "span", "span", "attributes", false},
		{"traces", "event", "event", "attributes", false},
		{"traces", "link", "link", "attributes", false},
		{"traces", "resource", "resource", "attributes", true},
		{"traces", "scope", "scope", "attributes", true},
		{"logs", "log", "log", "attributes", false},
		{"logs", "resource", "resource", "attributes", true},
		{"logs", "scope", "scope", "attributes", true},
		{"metrics", "datapoint", "datapoint", "attributes", false},
		{"metrics", "exemplar", "exemplar", "attributes", false},
		{"metrics", "metadata", "metric", "metadata", true},
		{"metrics", "resource", "resource", "attributes", true},
		{"metrics", "scope", "scope", "attributes", true},
	}
	for _, pair := range allPairs {
		t.Run(pair.signal+"/"+pair.ownerType, func(t *testing.T) {
			var b Builder
			stmt, err := b.CatalogueKeys(Query{}, Location{Signal: pair.signal, OwnerType: pair.ownerType})
			require.NoError(t, err)
			require.Contains(t, stmt, "p.is_attribute and p.owner = '"+pair.pathOwner+"'")
			require.Contains(t, stmt, "json_array_length(p.path) = 2")
			require.Contains(t, stmt, "json_extract_string(p.path, '$[0]') = '"+pair.pathRoot+"'")
			if pair.needsLiveRefs {
				require.Contains(t, stmt, "live_refs as materialized")
				require.Contains(t, stmt, "live_owners as materialized")
			} else {
				require.Contains(t, stmt, "p.id in (select l.path_id from search_postings l)")
			}
			for _, upper := range []string{"SELECT ", "FROM ", "JOIN ", "WHERE ", "WITH ", "GROUP BY ", "ORDER BY "} {
				require.NotContains(t, stmt, upper, "SQL keywords must stay lowercase")
			}
			require.Equal(t, []any{pair.signal, pair.ownerType}, b.Args())
		})
	}
}
