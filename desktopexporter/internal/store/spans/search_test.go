package spans_test

import (
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/search"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/spans"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/storetest"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/timerange"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/ptrace"
)

func TestSpanMembershipExecutionAndExistentialSemantics(t *testing.T) {
	t.Parallel()
	s, ctx := storetest.New(t)
	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		_, ingestErr := spans.IngestReport(ctx, conn, redactiontest.SealTraces(t, createTestTracePdata()))
		return ingestErr
	}))
	const traceID = "00000000000000000000000000000099"

	getTraceView := func(name, operator, value string) json.RawMessage {
		t.Helper()
		query := &search.QueryNode{Type: "condition", Query: &search.Query{
			Field:         &search.FieldDefinition{Name: name, SearchScope: "field"},
			FieldOperator: operator,
			Value:         value,
		}}
		var raw json.RawMessage
		require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
			var err error
			raw, err = spans.GetTraceView(ctx, db, traceID, query)
			return err
		}))
		return raw
	}
	matchedNames := func(raw json.RawMessage) []string {
		t.Helper()
		var trace struct {
			Spans []struct {
				Matched  bool `json:"matched"`
				SpanData struct {
					Name string `json:"name"`
				} `json:"spanData"`
			} `json:"spans"`
		}
		require.NoError(t, json.Unmarshal(raw, &trace))
		var names []string
		for _, span := range trace.Spans {
			if span.Matched {
				names = append(names, span.SpanData.Name)
			}
		}
		return names
	}

	t.Run("duration list", func(t *testing.T) {
		raw := getTraceView("duration", "IN", `["1s"]`)
		assert.Equal(t, []string{"root-operation"}, matchedNames(raw))
	})

	t.Run("nullable NOT IN excludes SQL null", func(t *testing.T) {
		raw := getTraceView("parentSpanId", "NOT IN", `["not-a-span"]`)
		assert.Len(t, matchedNames(raw), 8, "the root has a SQL-null parent and must not match")
	})

	t.Run("multi-event NOT IN stays existential", func(t *testing.T) {
		raw := getTraceView("event.name", "NOT IN", `["root-event-1"]`)
		assert.ElementsMatch(t, []string{"root-operation", "child-operation"}, matchedNames(raw), "another event on the same span satisfies NOT IN")
	})

	t.Run("wire ID list malformed value matches nothing", func(t *testing.T) {
		raw := getTraceView("spanId", "IN", `["not-a-span"]`)
		assert.Empty(t, matchedNames(raw))
	})

	t.Run("received numeric enum lists", func(t *testing.T) {
		assert.Equal(t, []string{"root-operation"}, matchedNames(getTraceView("kindCode", "IN", `["2"]`)))
		assert.Equal(t, []string{
			"child-operation",
			"great-grandchild-operation",
			"orphaned-grandchild-operation",
		}, matchedNames(getTraceView("statusCodeValue", "IN", `["2"]`)))
	})

	t.Run("all mapper modes execute with NOT IN", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			value string
		}{
			{"name", `["absent"]`},
			{"flags", `["99"]`},
			{"duration", `["99ns"]`},
			{"spanId", `["ffffffffffffffff"]`},
		} {
			assert.NotEmpty(t, getTraceView(tc.name, "NOT IN", tc.value), tc.name)
		}
	})
}

func TestNativeRootKeepsSpanIDsTraceLocal(t *testing.T) {
	s, ctx := storetest.New(t)
	data := ptrace.NewTraces()
	items := data.ResourceSpans().AppendEmpty().ScopeSpans().AppendEmpty().Spans()
	for i, name := range []string{"alpha", "beta"} {
		span := items.AppendEmpty()
		span.SetTraceID(pcommon.TraceID{byte(i + 1)})
		span.SetSpanID(pcommon.SpanID{255, 255, 255, 255, 255, 255, 255, 255})
		span.SetName(name)
	}
	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		_, ingestErr := spans.IngestReport(ctx, conn, redactiontest.SealTraces(t, data))
		return ingestErr
	}))
	for i, name := range []string{"alpha", "beta"} {
		sqlText, args, err := spans.MatchingRowsSQL(&search.QueryNode{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: name}}, timerange.TimeRange{})
		require.NoError(t, err)
		require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
			rows, err := db.QueryContext(ctx, "select trace_id::varchar from ("+sqlText+")", args...)
			if err != nil {
				return err
			}
			defer rows.Close()
			var found []string
			for rows.Next() {
				var id string
				if err := rows.Scan(&id); err != nil {
					return err
				}
				found = append(found, strings.ReplaceAll(id, "-", ""))
			}
			require.Equal(t, []string{pcommon.TraceID{byte(i + 1)}.String()}, found)
			return rows.Err()
		}))
	}
}

func TestSearchSummaryAndViewAgree(t *testing.T) {
	s, ctx := storetest.New(t)
	data := ptrace.NewTraces()
	ss := data.ResourceSpans().AppendEmpty().ScopeSpans().AppendEmpty().Spans()
	for i := range 3 {
		sp := ss.AppendEmpty()
		sp.SetTraceID(pcommon.TraceID{1})
		sp.SetSpanID(pcommon.SpanID{byte(i + 1)})
		sp.SetName("needle")
		sp.SetStartTimestamp(pcommon.Timestamp(100 + i))
		sp.SetEndTimestamp(pcommon.Timestamp(110 + i))
		if i == 2 {
			// Leave the third span without events or links.
			continue
		}
		ev0 := sp.Events().AppendEmpty()
		ev0.SetName("ev-first")
		ev0.Attributes().PutStr("a", "one")
		lk0 := sp.Links().AppendEmpty()
		lk0.SetTraceID(pcommon.TraceID{9})
		lk0.Attributes().PutStr("kind", "primary")
		if i == 0 {
			ev1 := sp.Events().AppendEmpty()
			ev1.SetName("ev-second")
			ev1.Attributes().PutStr("b", "two")
			lk1 := sp.Links().AppendEmpty()
			lk1.SetTraceID(pcommon.TraceID{10})
			lk1.Attributes().PutStr("extra", "second")
		} else {
			ev0.Attributes().PutStr("b", "two")
			lk0.Attributes().PutStr("extra", "second")
		}
	}
	require.NoError(t, s.WithConn(func(c driver.Conn) error {
		_, ingestErr := spans.IngestReport(ctx, c, redactiontest.SealTraces(t, data))
		return ingestErr
	}))
	text := search.QueryNode{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: "needle"}}
	child := func(key, value string) search.QueryNode {
		return search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Owner: "event", Path: []any{"attributes", key}, Type: "string"}, FieldOperator: "=", Value: value}}
	}
	eventName := func(value string) search.QueryNode {
		return search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Name: "event.name", SearchScope: "field"}, FieldOperator: "=", Value: value}}
	}
	linkAttr := func(key, value string) search.QueryNode {
		return search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Owner: "link", Path: []any{"attributes", key}, Type: "string"}, FieldOperator: "=", Value: value}}
	}
	linkTrace := func(traceID pcommon.TraceID) search.QueryNode {
		return search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Name: "link.traceId", SearchScope: "field"}, FieldOperator: "=", Value: traceID.String()}}
	}
	spanName := search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Name: "name", SearchScope: "field"}, FieldOperator: "=", Value: "needle"}}
	for _, tc := range []struct {
		name    string
		query   search.QueryNode
		matched []string
	}{
		{"text", text, []string{ss.At(0).SpanID().String(), ss.At(1).SpanID().String(), ss.At(2).SpanID().String()}},
		{"single event field", eventName("ev-first"), []string{ss.At(0).SpanID().String(), ss.At(1).SpanID().String()}},
		{"single event attr", child("a", "one"), []string{ss.At(0).SpanID().String(), ss.At(1).SpanID().String()}},
		{"single link field", linkTrace(pcommon.TraceID{9}), []string{ss.At(0).SpanID().String(), ss.At(1).SpanID().String()}},
		{"span plus single event", search.QueryNode{Type: "group", Group: &search.QueryGroup{LogicalOperator: "AND", Children: []search.QueryNode{spanName, eventName("ev-second")}}}, []string{ss.At(0).SpanID().String()}},
		{"two event attrs same event", search.QueryNode{Type: "group", Group: &search.QueryGroup{LogicalOperator: "AND", Children: []search.QueryNode{child("a", "one"), child("b", "two")}}}, []string{ss.At(1).SpanID().String()}},
		{"event name plus attr same event", search.QueryNode{Type: "group", Group: &search.QueryGroup{LogicalOperator: "AND", Children: []search.QueryNode{eventName("ev-first"), child("b", "two")}}}, []string{ss.At(1).SpanID().String()}},
		{"two link attrs same link", search.QueryNode{Type: "group", Group: &search.QueryGroup{LogicalOperator: "AND", Children: []search.QueryNode{linkAttr("kind", "primary"), linkAttr("extra", "second")}}}, []string{ss.At(1).SpanID().String()}},
		{"one child", search.QueryNode{Type: "group", Group: &search.QueryGroup{LogicalOperator: "AND", Children: []search.QueryNode{text, child("a", "one"), child("b", "two")}}}, []string{ss.At(1).SpanID().String()}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
				raw, err := spans.SearchTraceSummaries(ctx, db, timerange.TimeRange{}, &tc.query)
				require.NoError(t, err)
				var summaries []struct{ MatchedSpans []struct{ SpanID string } }
				require.NoError(t, json.Unmarshal(raw, &summaries))
				require.Len(t, summaries, 1)
				var summaryIDs []string
				for _, span := range summaries[0].MatchedSpans {
					summaryIDs = append(summaryIDs, span.SpanID)
				}
				require.ElementsMatch(t, tc.matched, summaryIDs)
				raw, err = spans.GetTraceView(ctx, db, ss.At(0).TraceID().String(), &tc.query)
				require.NoError(t, err)
				var view struct {
					Spans []struct {
						Matched  bool
						SpanData struct{ SpanID string }
					}
				}
				require.NoError(t, json.Unmarshal(raw, &view))
				require.Len(t, view.Spans, 3)
				var viewIDs []string
				for _, span := range view.Spans {
					if span.Matched {
						viewIDs = append(viewIDs, span.SpanData.SpanID)
					}
				}
				require.ElementsMatch(t, tc.matched, viewIDs)
				result, err := spans.WaterfallArrow(ctx, db, ss.At(0).TraceID().String(), &tc.query)
				require.NoError(t, err)
				result.Close()
				return nil
			}))
		})
	}
}

func TestSelectedTraceView(t *testing.T) {
	s, ctx := storetest.New(t)
	traceID := "000000000000000000000000000000a1"
	tr := ptrace.NewTraces()
	rs := tr.ResourceSpans().AppendEmpty()
	rs.Resource().Attributes().PutStr("service.name", "agent")
	ss := rs.ScopeSpans().AppendEmpty()
	for index, parent := range []uint64{0, 1, 2, 1, 3, 99, 8, 7} {
		id := uint64(index + 1)
		sp := ss.Spans().AppendEmpty()
		sp.SetTraceID(storetest.MustDecodeTraceID(traceID))
		sp.SetSpanID(storetest.MustDecodeSpanID(fmt.Sprintf("%016x", id)))
		if parent != 0 {
			sp.SetParentSpanID(storetest.MustDecodeSpanID(fmt.Sprintf("%016x", parent)))
		}
		sp.SetName(fmt.Sprintf("span-%d", id))
		sp.SetStartTimestamp(pcommon.Timestamp(1700000000000000001 + id))
		sp.SetEndTimestamp(pcommon.Timestamp(1700000000000000101 + id))
		sp.Attributes().PutStr("payload", fmt.Sprintf("payload-%d", id))
		sp.Events().AppendEmpty().SetName(fmt.Sprintf("event-%d", id))
	}
	_, err := ingestReport(t, s, tr)
	require.NoError(t, err)
	_, err = ingestReport(t, s, traceReusingSpanIDs("000000000000000000000000000000b2", "other-trace"))
	require.NoError(t, err)
	for _, selection := range [][]uint64{{1, 3, 5, 6, 7, 8, 123}, {3, 5}, {123}} {
		t.Run(fmt.Sprint(selection), func(t *testing.T) {
			raw, err := storetest.Read(s, func(db *sql.DB) (json.RawMessage, error) {
				return spans.GetTraceView(ctx, db, traceID, nil, selection...)
			})
			require.NoError(t, err)
			var got struct {
				TraceStart string `json:"traceStart"`
				Unplaced   int    `json:"unplacedSpanCount"`
				Spans      []struct {
					Depth int `json:"depth"`
					Span  struct {
						Name     string `json:"name"`
						Parent   string `json:"parentSpanId"`
						Duration string `json:"dur"`
					} `json:"spanData"`
				} `json:"spans"`
			}
			require.NoError(t, json.Unmarshal(raw, &got))
			require.Zero(t, got.Unplaced)
			require.NotContains(t, string(raw), "other-trace")
			require.NotContains(t, string(raw), "payload-2")
			require.NotContains(t, string(raw), "event-4")
			if len(selection) == 1 {
				require.Empty(t, got.Spans)
				require.Equal(t, "0", got.TraceStart)
				return
			}
			if len(selection) == 2 {
				require.Len(t, got.Spans, 2)
				require.Equal(t, []int{0, 1}, []int{got.Spans[0].Depth, got.Spans[1].Depth})
				require.Equal(t, "1700000000000000004", got.TraceStart)
			} else {
				require.Len(t, got.Spans, 6)
				require.Equal(t, []int{0, 1, 2, 0, 0, 1}, []int{got.Spans[0].Depth, got.Spans[1].Depth, got.Spans[2].Depth, got.Spans[3].Depth, got.Spans[4].Depth, got.Spans[5].Depth})
			}
			for _, node := range got.Spans {
				require.Equal(t, "100", node.Span.Duration)
				if node.Span.Name == "span-3" {
					require.Equal(t, "0000000000000002", node.Span.Parent)
				}
			}
		})
	}
}

// namedSpans builds one trace holding each name count-many times, so
// frequency ordering has something to order.
func namedSpans(names map[string]int) ptrace.Traces {
	tr := ptrace.NewTraces()
	rs := tr.ResourceSpans().AppendEmpty()
	rs.Resource().Attributes().PutStr("service.name", "names")
	ss := rs.ScopeSpans().AppendEmpty()
	ss.Scope().SetName("sc")
	traceID := storetest.MustDecodeTraceID("000000000000000000000000000000dd")
	i := 0
	for name, count := range names {
		for range count {
			i++
			sp := ss.Spans().AppendEmpty()
			sp.SetTraceID(traceID)
			sp.SetSpanID(storetest.MustDecodeSpanID(fmt.Sprintf("%016x", i)))
			sp.SetName(name)
			sp.SetStartTimestamp(pcommon.Timestamp(1000))
			sp.SetEndTimestamp(pcommon.Timestamp(2000))
		}
	}
	return tr
}

func spanNames(t *testing.T, s *store.Store, term string, limit int64) []string {
	t.Helper()
	raw, err := storetest.Read(s, func(db *sql.DB) (json.RawMessage, error) {
		return spans.GetFieldValueCompletions(t.Context(), db, "name", term, limit)
	})
	require.NoError(t, err)
	var out []string
	require.NoError(t, json.Unmarshal(raw, &out))
	return out
}

func TestGetSpanNames(t *testing.T) {
	t.Parallel()
	s, ctx := storetest.New(t)
	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		_, ingestErr := spans.IngestReport(ctx, conn, redactiontest.SealTraces(t, namedSpans(map[string]int{
			"checkout/pay":    5,
			"checkout/verify": 3,
			"db/select 100%":  2,
			"auth/login":      1,
		})))
		return ingestErr
	}))

	// Most frequent first; ties broken by name.
	assert.Equal(t,
		[]string{"checkout/pay", "checkout/verify", "db/select 100%", "auth/login"},
		spanNames(t, s, "", 10))

	// Substring match, case-insensitive.
	assert.Equal(t,
		[]string{"checkout/pay", "checkout/verify"},
		spanNames(t, s, "CHECK", 10))

	// A literal % in the term matches itself, not everything.
	assert.Equal(t, []string{"db/select 100%"}, spanNames(t, s, "100%", 10))
	assert.Empty(t, spanNames(t, s, "%zzz%", 10))

	// The limit is a limit.
	assert.Len(t, spanNames(t, s, "", 2), 2)

	// No match is an empty array, not null.
	assert.NotNil(t, spanNames(t, s, "no-such-name", 10))
}

// A field outside the allowlist is an error, not an empty list: the allowlist
// is the security boundary, and a typo should be loud.
func TestGetFieldValueCompletionsRefusesUnknownField(t *testing.T) {
	t.Parallel()
	s, ctx := storetest.New(t)
	_, err := storetest.Read(s, func(db *sql.DB) (json.RawMessage, error) {
		return spans.GetFieldValueCompletions(ctx, db, "statusMessage", "", 10)
	})
	require.ErrorIs(t, err, spans.ErrInvalidTraceQuery)
}

func TestAttributeDefinitionsStayWithinRequestedTrace(t *testing.T) {
	t.Parallel()
	s, ctx := storetest.New(t)
	data := ptrace.NewTraces()
	traceIDs := []pcommon.TraceID{{1}, {2}}
	type definition struct {
		Name  string `json:"name"`
		Scope string `json:"attributeScope"`
		Type  string `json:"type"`
	}
	expected := make([][]definition, len(traceIDs))
	var all []definition
	for i, traceID := range traceIDs {
		label := []string{"first", "second"}[i]
		rm := data.ResourceSpans().AppendEmpty()
		sm := rm.ScopeSpans().AppendEmpty()
		span := sm.Spans().AppendEmpty()
		span.SetTraceID(traceID)
		span.SetSpanID(pcommon.SpanID{1})
		event := span.Events().AppendEmpty()
		link := span.Links().AppendEmpty()
		link.SetTraceID(traceIDs[1-i])
		link.SetSpanID(pcommon.SpanID{1})
		for _, owner := range []struct {
			scope string
			attrs pcommon.Map
		}{
			{"resource", rm.Resource().Attributes()},
			{"scope", sm.Scope().Attributes()},
			{"span", span.Attributes()},
			{"event", event.Attributes()},
			{"link", link.Attributes()},
		} {
			key := owner.scope + "." + label
			owner.attrs.PutStr(key, "value")
			owner.attrs.PutStr("shared", "same")
			only := definition{key, owner.scope, "string"}
			shared := definition{"shared", owner.scope, "string"}
			expected[i] = append(expected[i], only, shared)
			all = append(all, only)
			if i == 0 {
				all = append(all, shared)
			}
		}
	}
	// A retained trace without attributes must also return an empty list.
	emptyTraceID := pcommon.TraceID{3}
	empty := data.ResourceSpans().AppendEmpty().ScopeSpans().AppendEmpty().Spans().AppendEmpty()
	empty.SetTraceID(emptyTraceID)
	empty.SetSpanID(pcommon.SpanID{1})
	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		_, ingestErr := spans.IngestReport(ctx, conn, redactiontest.SealTraces(t, data))
		return ingestErr
	}))

	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		for i, id := range traceIDs {
			raw, err := spans.GetTraceAttributeDefinitionsByTraceID(ctx, db, id.String())
			require.NoError(t, err)
			var got []definition
			require.NoError(t, json.Unmarshal(raw, &got))
			assert.ElementsMatch(t, expected[i], got)
		}
		for _, id := range []pcommon.TraceID{emptyTraceID, {4}} {
			raw, err := spans.GetTraceAttributeDefinitionsByTraceID(ctx, db, id.String())
			require.NoError(t, err)
			assert.JSONEq(t, "[]", string(raw))
		}
		raw, err := spans.GetTraceAttributeDefinitions(ctx, db)
		require.NoError(t, err)
		var got []definition
		require.NoError(t, json.Unmarshal(raw, &got))
		assert.ElementsMatch(t, all, got)
		return nil
	}))
}

type linkSummarySpan struct {
	Name        string `json:"name"`
	ServiceName string `json:"serviceName"`
}

type projectedLink struct {
	TraceID string `json:"traceId"`
	SpanID  string `json:"spanId"`
	Flags   uint32 `json:"flags"`
	Summary struct {
		Target *linkSummarySpan `json:"target"`
	} `json:"summary"`
}

func TestSpanLinkSummaries(t *testing.T) {
	for _, cycle := range []bool{false, true} {
		name := "ordinary trace"
		if cycle {
			name = "salvaged trace"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, ctx := storetest.New(t)
			const ownerTrace = "000000000000000000000000000000a1"
			const targetTrace = "000000000000000000000000000000b2"
			const wrongTrace = "000000000000000000000000000000c3"
			const missingTrace = "000000000000000000000000000000d4"
			const ownerID = "0000000000000001"
			const siblingID = "0000000000000002"
			const targetID = "ffffffffffffffff"

			addSpan := func(data ptrace.Traces, traceID, spanID, name, service string) ptrace.Span {
				rs := data.ResourceSpans().AppendEmpty()
				if service != "" {
					rs.Resource().Attributes().PutStr("service.name", service)
				}
				span := rs.ScopeSpans().AppendEmpty().Spans().AppendEmpty()
				span.SetTraceID(storetest.MustDecodeTraceID(traceID))
				span.SetSpanID(storetest.MustDecodeSpanID(spanID))
				span.SetName(name)
				span.SetStartTimestamp(pcommon.Timestamp(1_700_000_000_000_000_000))
				span.SetEndTimestamp(pcommon.Timestamp(1_700_000_000_001_000_000))
				return span
			}
			addLink := func(owner ptrace.Span, traceID, spanID string) {
				link := owner.Links().AppendEmpty()
				if traceID != "" {
					link.SetTraceID(storetest.MustDecodeTraceID(traceID))
				}
				if spanID != "" {
					link.SetSpanID(storetest.MustDecodeSpanID(spanID))
				}
				link.SetFlags(257)
				link.Attributes().PutStr("relationship", "follows_from")
			}
			data := ptrace.NewTraces()
			owner := addSpan(data, ownerTrace, ownerID, "publish", "checkout")
			if cycle {
				owner.SetParentSpanID(owner.SpanID())
			}
			sibling := addSpan(data, ownerTrace, siblingID, "local work", "")
			addSpan(data, wrongTrace, targetID, "wrong span", "wrong service")
			addLink(owner, targetTrace, targetID)
			addLink(owner, targetTrace, targetID) // Repeated links must not merge.
			addLink(owner, ownerTrace, siblingID)
			addLink(owner, missingTrace, targetID)
			addLink(owner, targetTrace, "")
			addLink(owner, "", targetID)
			addLink(sibling, missingTrace, targetID)
			_, err := ingestReport(t, s, data)
			require.NoError(t, err)

			readLinks := func(view bool) []projectedLink {
				t.Helper()
				raw, err := storetest.Read(s, func(db *sql.DB) (json.RawMessage, error) {
					if view {
						return spans.GetTraceView(ctx, db, ownerTrace, nil)
					}
					return spans.GetSpan(ctx, db, ownerTrace, 1)
				})
				require.NoError(t, err)
				var span struct {
					Links []projectedLink `json:"links"`
				}
				if view {
					var trace struct {
						Spans []struct {
							SpanData struct {
								SpanID string          `json:"spanId"`
								Links  []projectedLink `json:"links"`
							} `json:"spanData"`
						} `json:"spans"`
					}
					require.NoError(t, json.Unmarshal(raw, &trace))
					for _, node := range trace.Spans {
						if node.SpanData.SpanID == ownerID {
							span.Links = node.SpanData.Links
						}
					}
				} else {
					require.NoError(t, json.Unmarshal(raw, &span))
				}
				require.Len(t, span.Links, 6)
				return span.Links
			}
			check := func(targetPresent bool) {
				t.Helper()
				for _, view := range []bool{true, false} {
					var found, local, missing int
					for _, link := range readLinks(view) {
						require.Equal(t, uint32(257), link.Flags)
						switch {
						case link.TraceID == targetTrace && link.SpanID == targetID:
							found++
							if targetPresent {
								require.Equal(t, &linkSummarySpan{"consume", "worker"}, link.Summary.Target)
							} else {
								require.Nil(t, link.Summary.Target)
							}
						case link.TraceID == ownerTrace && link.SpanID == siblingID:
							local++
							require.Equal(t, &linkSummarySpan{"local work", ""}, link.Summary.Target)
						default:
							missing++
							// A missing trace or either missing ID must not borrow another target.
							require.Nil(t, link.Summary.Target)
						}
					}
					require.Equal(t, 2, found)
					require.Equal(t, 1, local)
					require.Equal(t, 3, missing)
				}
			}
			check(false)
			require.Equal(t, 6, storetest.CountRows(t, s, ctx, "select count(*) from span_link_summaries(?::uuid, ?::ubigint)", ownerTrace, 1))
			require.Equal(t, 7, storetest.CountRows(t, s, ctx, "select count(*) from span_link_summaries(?::uuid)", ownerTrace))
			export := func() json.RawMessage {
				t.Helper()
				raw, err := storetest.Read(s, func(db *sql.DB) (json.RawMessage, error) {
					return spans.GetTraceOTLP(ctx, db, ownerTrace)
				})
				require.NoError(t, err)
				require.NotContains(t, string(raw), "summary")
				return raw
			}
			before := export()
			late := ptrace.NewTraces()
			addSpan(late, targetTrace, targetID, "consume", "worker")
			_, err = ingestReport(t, s, late)
			require.NoError(t, err)
			check(true)
			require.JSONEq(t, string(before), string(export()))
			require.NoError(t, s.WithDBWrite(func(db *sql.DB) error {
				_, err := db.ExecContext(ctx, "delete from spans where trace_id = ?::uuid", targetTrace)
				return err
			}))
			check(false)
			require.JSONEq(t, string(before), string(export()))
		})
	}
}

func TestSearchTraceSummariesWithLimitAndEventTimePruning(t *testing.T) {
	t.Parallel()
	s, ctx := storetest.New(t)
	data := ptrace.NewTraces()
	ss := data.ResourceSpans().AppendEmpty().ScopeSpans().AppendEmpty().Spans()
	for i := byte(1); i <= 5; i++ {
		sp := ss.AppendEmpty()
		sp.SetTraceID(pcommon.TraceID{15: i})
		sp.SetSpanID(pcommon.SpanID{7: 1})
		sp.SetName("op")
		sp.SetStartTimestamp(pcommon.Timestamp(uint64(i) * 1000))
		sp.SetEndTimestamp(pcommon.Timestamp(uint64(i)*1000 + 100))
		sp.Events().AppendEmpty().SetName("ev-hit")
	}
	require.NoError(t, s.WithConn(func(c driver.Conn) error {
		_, ingestErr := spans.IngestReport(ctx, c, redactiontest.SealTraces(t, data))
		return ingestErr
	}))

	query := &search.QueryNode{Type: "condition", Query: &search.Query{
		Field:         &search.FieldDefinition{Name: "event.name", SearchScope: "field"},
		FieldOperator: "=",
		Value:         "ev-hit",
	}}
	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		raw, err := spans.SearchTraceSummariesWithLimit(ctx, db, store.BoundedTimeRange(1000, 5000), query, 2)
		require.NoError(t, err)
		var got []struct {
			TraceID      string `json:"traceId"`
			MatchedSpans []struct {
				SpanID string `json:"spanId"`
			} `json:"matchedSpans"`
		}
		require.NoError(t, json.Unmarshal(raw, &got))
		require.Len(t, got, 2)
		require.Equal(t, "00000000000000000000000000000005", got[0].TraceID)
		require.Equal(t, "00000000000000000000000000000004", got[1].TraceID)
		require.Len(t, got[0].MatchedSpans, 1)
		require.Len(t, got[1].MatchedSpans, 1)

		limit := int64(2)
		arrowResult, err := spans.SearchArrow(ctx, db, store.BoundedTimeRange(1000, 5000), query, search.ResultOptions{Limit: &limit})
		require.NoError(t, err)
		defer arrowResult.Close()
		require.Equal(t, int64(2), arrowResult.NumRows())
		return nil
	}))
}

func TestCombinedTraceSearchSemanticsWithFactoredPredicates(t *testing.T) {
	t.Parallel()
	s, ctx := storetest.New(t)
	tr := ptrace.NewTraces()

	add := func(traceByte byte, spanByte byte, svc, ns, opName, spanAttr, evName, evAttr string) {
		rs := tr.ResourceSpans().AppendEmpty()
		rs.Resource().Attributes().PutStr("service.name", svc)
		if ns != "" {
			rs.Resource().Attributes().PutStr("service.namespace", ns)
		}
		sp := rs.ScopeSpans().AppendEmpty().Spans().AppendEmpty()
		sp.SetTraceID(pcommon.TraceID{15: traceByte})
		sp.SetSpanID(pcommon.SpanID{7: spanByte})
		sp.SetName(opName)
		sp.SetStartTimestamp(pcommon.Timestamp(1000 + uint64(traceByte)))
		sp.SetEndTimestamp(pcommon.Timestamp(1100 + uint64(traceByte)))
		if spanAttr != "" {
			sp.Attributes().PutStr("tag", spanAttr)
		}
		if evName != "" || evAttr != "" {
			ev := sp.Events().AppendEmpty()
			ev.SetName(evName)
			if evAttr != "" {
				ev.Attributes().PutStr("tag", evAttr)
			}
		}
	}

	// Trace 1: frontend ns=prod, span has internal name.
	add(1, 1, "frontend", "prod", "internal-op", "hit", "", "")
	// Trace 2: frontend ns=staging, span has internal name.
	add(2, 1, "frontend", "staging", "internal-op", "hit", "", "")
	// Trace 3: frontend ns=prod, unrelated span name and child event lacking tag, another event with tag (tests sibling isolation).
	rs3 := tr.ResourceSpans().AppendEmpty()
	rs3.Resource().Attributes().PutStr("service.name", "frontend")
	rs3.Resource().Attributes().PutStr("service.namespace", "prod")
	sp3 := rs3.ScopeSpans().AppendEmpty().Spans().AppendEmpty()
	sp3.SetTraceID(pcommon.TraceID{15: 3})
	sp3.SetSpanID(pcommon.SpanID{7: 1})
	sp3.SetName("other-op")
	sp3.SetStartTimestamp(1003)
	sp3.SetEndTimestamp(1103)
	ev3a := sp3.Events().AppendEmpty()
	ev3a.SetName("needle-event")
	ev3b := sp3.Events().AppendEmpty()
	ev3b.SetName("tagged-event")
	ev3b.Attributes().PutStr("tag", "isolated")
	// Trace 4: frontend ns=prod, span has same event carrying both tag=isolated and needle-event.
	add(4, 1, "frontend", "prod", "other-op", "", "needle-event", "isolated")

	require.NoError(t, s.WithConn(func(c driver.Conn) error {
		_, ingestErr := spans.IngestReport(ctx, c, redactiontest.SealTraces(t, tr))
		return ingestErr
	}))

	var prodRef string
	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		return db.QueryRowContext(ctx, `select ref from search_services where name = 'frontend' and namespace = 'prod'`).Scan(&prodRef)
	}))

	searchTraceIDs := func(node *search.QueryNode) []string {
		t.Helper()
		var raw json.RawMessage
		require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
			var err error
			raw, err = spans.SearchTraceSummaries(ctx, db, store.BoundedTimeRange(0, 5000), node)
			return err
		}))
		var out []struct {
			TraceID string `json:"traceId"`
		}
		require.NoError(t, json.Unmarshal(raw, &out))
		ids := make([]string, len(out))
		for i, row := range out {
			ids[i] = row.TraceID
		}
		return ids
	}

	svcProd := search.QueryNode{Type: "condition", Query: &search.Query{
		Field:         &search.FieldDefinition{Name: "serviceIdentity", SearchScope: "field"},
		FieldOperator: "=",
		Value:         prodRef,
	}}
	textInternal := search.QueryNode{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: "internal"}}
	spanAttrHit := search.QueryNode{Type: "condition", Query: &search.Query{
		Field:         &search.FieldDefinition{Name: "tag", SearchScope: "attribute", AttributeScope: "span", Type: "string"},
		FieldOperator: "=",
		Value:         "hit",
	}}
	unscopedIsolated := search.QueryNode{Type: "condition", Query: &search.Query{
		Field:         &search.FieldDefinition{Path: []any{"attributes", "tag"}, Type: "string"},
		FieldOperator: "=",
		Value:         "isolated",
	}}
	textNeedle := search.QueryNode{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: "needle"}}

	// Trace 1 matches prodRef AND "internal", while trace 2 has staging ref and is excluded.
	require.Equal(t, []string{"00000000000000000000000000000001"},
		searchTraceIDs(&search.QueryNode{Type: "group", Group: &search.QueryGroup{LogicalOperator: "AND", Children: []search.QueryNode{svcProd, textInternal}}}))

	// Span attribute AND text matches trace 1 and trace 2.
	require.Equal(t, []string{"00000000000000000000000000000002", "00000000000000000000000000000001"},
		searchTraceIDs(&search.QueryNode{Type: "group", Group: &search.QueryGroup{LogicalOperator: "AND", Children: []search.QueryNode{spanAttrHit, textInternal}}}))

	// Unscoped attribute AND text must not pool separate sibling events (trace 3 excluded, trace 4 matched).
	require.Equal(t, []string{"00000000000000000000000000000004"},
		searchTraceIDs(&search.QueryNode{Type: "group", Group: &search.QueryGroup{LogicalOperator: "AND", Children: []search.QueryNode{unscopedIsolated, textNeedle}}}))
}

func TestCatalogueAttributeAndServiceIdentityEquivalenceWithNative(t *testing.T) {
	t.Parallel()
	s, ctx := storetest.New(t)
	const richTraceID = "000000000000000000000000000000a1"
	const otherTraceID = "000000000000000000000000000000a2"

	tr := ptrace.NewTraces()
	addSpan := func(traceHex, spanHex, svcName, svcNs string, setup func(rs ptrace.ResourceSpans, ss ptrace.ScopeSpans, sp ptrace.Span)) {
		rs := tr.ResourceSpans().AppendEmpty()
		if svcName != "" {
			rs.Resource().Attributes().PutStr("service.name", svcName)
		}
		if svcNs != "" {
			rs.Resource().Attributes().PutStr("service.namespace", svcNs)
		}
		ss := rs.ScopeSpans().AppendEmpty()
		sp := ss.Spans().AppendEmpty()
		sp.SetTraceID(storetest.MustDecodeTraceID(traceHex))
		sp.SetSpanID(storetest.MustDecodeSpanID(spanHex))
		sp.SetName("op-" + spanHex)
		sp.SetStartTimestamp(1000)
		sp.SetEndTimestamp(2000)
		setup(rs, ss, sp)
	}

	// Span 1 in richTrace: strings, ints, doubles (-0, NaN, finite), bools, empty, arrays, maps, nested array/map, resource/scope/event attrs.
	addSpan(richTraceID, "0000000000000001", "frontend", "prod", func(rs ptrace.ResourceSpans, ss ptrace.ScopeSpans, sp ptrace.Span) {
		rs.Resource().Attributes().PutStr("env", "production")
		ss.Scope().Attributes().PutInt("scope.ver", 2)
		sp.Attributes().PutStr("http.method", "GET")
		sp.Attributes().PutInt("retry.count", 3)
		sp.Attributes().PutDouble("ratio", -0.0)
		sp.Attributes().PutBool("ok", true)
		sp.Attributes().PutEmpty("empty.val")
		arr := sp.Attributes().PutEmptySlice("tags")
		arr.AppendEmpty().SetStr("edge")
		arr.AppendEmpty().SetStr("canary")
		nested := sp.Attributes().PutEmptySlice("nested")
		item := nested.AppendEmpty().SetEmptyMap()
		item.PutStr("k", "needle")
		ev := sp.Events().AppendEmpty()
		ev.SetName("evt")
		ev.Attributes().PutStr("ev.kind", "timeout")
	})

	// Span 2 in richTrace: different values, missing env on resource, NaN/Inf.
	addSpan(richTraceID, "0000000000000002", "frontend", "staging", func(rs ptrace.ResourceSpans, ss ptrace.ScopeSpans, sp ptrace.Span) {
		sp.Attributes().PutStr("http.method", "POST")
		sp.Attributes().PutInt("retry.count", 10)
		sp.Attributes().PutDouble("ratio", 1.5)
		sp.Attributes().PutBool("ok", false)
		sp.Attributes().PutEmptyMap("meta").PutStr("zone", "us-east")
	})

	var zero float64
	posInf := 1.0 / zero
	nanVal := zero / zero
	tr.ResourceSpans().At(0).ScopeSpans().At(0).Spans().At(0).Attributes().PutDouble("weird", posInf)
	tr.ResourceSpans().At(1).ScopeSpans().At(0).Spans().At(0).Attributes().PutDouble("weird", nanVal)

	// Span 3 in richTrace: lacks all tested optional attributes.
	addSpan(richTraceID, "0000000000000003", "backend", "prod", func(rs ptrace.ResourceSpans, ss ptrace.ScopeSpans, sp ptrace.Span) {
		rs.Resource().Attributes().PutStr("env", "staging")
	})

	// Trace 2: distinct service namespace/resource missing env for multi-trace checks.
	addSpan(otherTraceID, "0000000000000004", "backend", "prod", func(rs ptrace.ResourceSpans, ss ptrace.ScopeSpans, sp ptrace.Span) {
		sp.Attributes().PutStr("http.method", "DELETE")
	})

	require.NoError(t, s.WithConn(func(c driver.Conn) error {
		_, ingestErr := spans.IngestReport(ctx, c, redactiontest.SealTraces(t, tr))
		return ingestErr
	}))

	var frontendProdRef, frontendStagingRef string
	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		if err := db.QueryRowContext(ctx, `select ref from search_services where name='frontend' and namespace='prod'`).Scan(&frontendProdRef); err != nil {
			return err
		}
		return db.QueryRowContext(ctx, `select ref from search_services where name='frontend' and namespace='staging'`).Scan(&frontendStagingRef)
	}))

	// Compare catalogue-routed SearchTraceSummaries against native GetTraceView span-by-span.
	queries := []struct {
		name  string
		query search.QueryNode
	}{
		{"string =", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Name: "http.method", SearchScope: "attribute", AttributeScope: "span", Type: "string"}, FieldOperator: "=", Value: "GET"}}},
		{"string !=", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Name: "http.method", SearchScope: "attribute", AttributeScope: "span", Type: "string"}, FieldOperator: "!=", Value: "GET"}}},
		{"string CONTAINS", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Name: "http.method", SearchScope: "attribute", AttributeScope: "span", Type: "string"}, FieldOperator: "CONTAINS", Value: "OS"}}},
		{"string NOT CONTAINS", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Name: "http.method", SearchScope: "attribute", AttributeScope: "span", Type: "string"}, FieldOperator: "NOT CONTAINS", Value: "GET"}}},
		{"string IN", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Name: "http.method", SearchScope: "attribute", AttributeScope: "span", Type: "string"}, FieldOperator: "IN", Value: `["GET","DELETE"]`}}},
		{"string NOT IN", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Name: "http.method", SearchScope: "attribute", AttributeScope: "span", Type: "string"}, FieldOperator: "NOT IN", Value: `["GET","DELETE"]`}}},
		{"missing key", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Name: "does.not.exist", SearchScope: "attribute", AttributeScope: "span", Type: "string"}, FieldOperator: "=", Value: "x"}}},
		{"span IS NULL", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Name: "http.method", SearchScope: "attribute", AttributeScope: "span", Type: "string"}, FieldOperator: "IS NULL", Value: ""}}},
		{"span IS NOT NULL", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Name: "http.method", SearchScope: "attribute", AttributeScope: "span", Type: "string"}, FieldOperator: "IS NOT NULL", Value: ""}}},
		{"resource IS NULL", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Name: "env", SearchScope: "attribute", AttributeScope: "resource", Type: "string"}, FieldOperator: "IS NULL", Value: ""}}},
		{"resource IS NOT NULL", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Name: "env", SearchScope: "attribute", AttributeScope: "resource", Type: "string"}, FieldOperator: "IS NOT NULL", Value: ""}}},
		{"resource !=", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Name: "env", SearchScope: "attribute", AttributeScope: "resource", Type: "string"}, FieldOperator: "!=", Value: "staging"}}},
		{"int64 >", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Name: "retry.count", SearchScope: "attribute", AttributeScope: "span", Type: "int64"}, FieldOperator: ">", Value: "5"}}},
		{"double -0 equals 0", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Name: "ratio", SearchScope: "attribute", AttributeScope: "span", Type: "float64"}, FieldOperator: "=", Value: "0"}}},
		{"double NaN hex bits", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Name: "weird", SearchScope: "attribute", AttributeScope: "span", Type: "float64"}, FieldOperator: "=", Value: "0x7ff8000000000000"}}},
		{"double Inf hex bits", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Name: "weird", SearchScope: "attribute", AttributeScope: "span", Type: "float64"}, FieldOperator: "=", Value: "0x7ff0000000000000"}}},
		{"double <", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Name: "ratio", SearchScope: "attribute", AttributeScope: "span", Type: "float64"}, FieldOperator: "<", Value: "1.0"}}},
		{"double IN", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Name: "ratio", SearchScope: "attribute", AttributeScope: "span", Type: "float64"}, FieldOperator: "IN", Value: `["0","1.5"]`}}},
		{"untyped NOT CONTAINS on double", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Owner: "span", Path: []any{"attributes", "ratio"}, Type: ""}, FieldOperator: "NOT CONTAINS", Value: "1.5"}}},
		{"bool =", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Name: "ok", SearchScope: "attribute", AttributeScope: "span", Type: "boolean"}, FieldOperator: "=", Value: "true"}}},
		{"empty IS NOT NULL", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Name: "empty.val", SearchScope: "attribute", AttributeScope: "span", Type: "empty"}, FieldOperator: "IS NOT NULL", Value: ""}}},
		{"array CONTAINS", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Owner: "span", Path: []any{"attributes", "tags"}, Type: "string[]"}, FieldOperator: "CONTAINS", Value: "canary"}}},
		{"array NOT CONTAINS", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Owner: "span", Path: []any{"attributes", "tags"}, Type: "string[]"}, FieldOperator: "NOT CONTAINS", Value: "canary"}}},
		{"nested array index+map path", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Owner: "span", Path: []any{"attributes", "nested", 0, "k"}, Type: "string"}, FieldOperator: "=", Value: "needle"}}},
		{"untyped bool/str/map/double", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Owner: "span", Path: []any{"attributes", "ok"}, Type: ""}, FieldOperator: "=", Value: "true"}}},
		{"untyped CONTAINS on double", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Owner: "span", Path: []any{"attributes", "ratio"}, Type: ""}, FieldOperator: "CONTAINS", Value: "1.5"}}},
		{"untyped map !=", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Owner: "span", Path: []any{"attributes", "meta"}, Type: ""}, FieldOperator: "!=", Value: "other"}}},
		{"unscoped IS NULL false", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Path: []any{"attributes", "env"}, Type: "string"}, FieldOperator: "IS NULL", Value: ""}}},
		{"unscoped mixed =", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Path: []any{"attributes", "ev.kind"}, Type: "string"}, FieldOperator: "=", Value: "timeout"}}},
		{"scope int =", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Owner: "scope", Path: []any{"attributes", "scope.ver"}, Type: "int64"}, FieldOperator: "=", Value: "2"}}},
		{"serviceIdentity =", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Name: "serviceIdentity", SearchScope: "field"}, FieldOperator: "=", Value: frontendProdRef}}},
		{"serviceIdentity !=", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Name: "serviceIdentity", SearchScope: "field"}, FieldOperator: "!=", Value: frontendStagingRef}}},
		{"serviceIdentity REGEXP", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Name: "serviceIdentity", SearchScope: "field"}, FieldOperator: "REGEXP", Value: frontendProdRef[:16] + ".*"}}},
		{"serviceIdentity NOT REGEXP", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Name: "serviceIdentity", SearchScope: "field"}, FieldOperator: "NOT REGEXP", Value: frontendStagingRef[:16] + ".*"}}},
		{"serviceIdentity REGEXP partial", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Name: "serviceIdentity", SearchScope: "field"}, FieldOperator: "REGEXP", Value: frontendProdRef[:16]}}},
		{"serviceIdentity NOT REGEXP partial", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Name: "serviceIdentity", SearchScope: "field"}, FieldOperator: "NOT REGEXP", Value: frontendProdRef[:16]}}},
		{"resource.serviceIdentity REGEXP", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Name: "resource.serviceIdentity", SearchScope: "field"}, FieldOperator: "REGEXP", Value: frontendProdRef[:16] + ".*"}}},
		{"resource.serviceIdentity NOT REGEXP", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Name: "resource.serviceIdentity", SearchScope: "field"}, FieldOperator: "NOT REGEXP", Value: frontendStagingRef[:16] + ".*"}}},
		{"serviceIdentity IS NULL", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Name: "serviceIdentity", SearchScope: "field"}, FieldOperator: "IS NULL", Value: ""}}},
		{"serviceIdentity IS NOT NULL", search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Name: "serviceIdentity", SearchScope: "field"}, FieldOperator: "IS NOT NULL", Value: ""}}},
	}

	// Verify exact trace and span matches for serviceIdentity REGEXP / NOT REGEXP.
	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		check := func(name string, op, pattern string, wantSpans []string) {
			q := search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Name: name, SearchScope: "field"}, FieldOperator: op, Value: pattern}}
			raw, err := spans.SearchTraceSummaries(ctx, db, store.BoundedTimeRange(0, 5000), &q)
			require.NoError(t, err)
			var summaries []struct {
				MatchedSpans []struct {
					SpanID string `json:"spanId"`
				} `json:"matchedSpans"`
			}
			require.NoError(t, json.Unmarshal(raw, &summaries))
			var got []string
			for _, tr := range summaries {
				for _, sp := range tr.MatchedSpans {
					got = append(got, sp.SpanID)
				}
			}
			require.ElementsMatch(t, wantSpans, got, "%s %s", name, op)
		}
		for _, fieldName := range []string{"serviceIdentity", "resource.serviceIdentity"} {
			check(fieldName, "REGEXP", frontendProdRef[:16]+".*", []string{"0000000000000001"})
			check(fieldName, "NOT REGEXP", frontendStagingRef[:16]+".*", []string{"0000000000000001", "0000000000000003", "0000000000000004"})
			check(fieldName, "REGEXP", frontendProdRef[:16], nil)
			check(fieldName, "NOT REGEXP", frontendProdRef[:16], []string{"0000000000000001", "0000000000000002", "0000000000000003", "0000000000000004"})
		}
		return nil
	}))

	for _, tc := range queries {
		t.Run(tc.name, func(t *testing.T) {
			require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
				sumRaw, err := spans.SearchTraceSummaries(ctx, db, store.BoundedTimeRange(0, 5000), &tc.query)
				require.NoError(t, err)
				var summaries []struct {
					TraceID      string `json:"traceId"`
					MatchedSpans []struct {
						SpanID string `json:"spanId"`
					} `json:"matchedSpans"`
				}
				require.NoError(t, json.Unmarshal(sumRaw, &summaries))
				summarySpans := map[string][]string{}
				for _, trSummary := range summaries {
					for _, sp := range trSummary.MatchedSpans {
						summarySpans[trSummary.TraceID] = append(summarySpans[trSummary.TraceID], sp.SpanID)
					}
				}

				for _, traceID := range []string{richTraceID, otherTraceID} {
					viewRaw, err := spans.GetTraceView(ctx, db, traceID, &tc.query)
					require.NoError(t, err)
					var view struct {
						Spans []struct {
							Matched  bool `json:"matched"`
							SpanData struct {
								SpanID string `json:"spanId"`
							} `json:"spanData"`
						} `json:"spans"`
					}
					require.NoError(t, json.Unmarshal(viewRaw, &view))
					var nativeIDs []string
					for _, sp := range view.Spans {
						if sp.Matched {
							nativeIDs = append(nativeIDs, sp.SpanData.SpanID)
						}
					}
					require.ElementsMatch(t, nativeIDs, summarySpans[traceID], "trace %s mismatch", traceID)
				}
				return nil
			}))
		})
	}
}

func TestSpanAttributesCombinedWithEventAndUnicodeSearch(t *testing.T) {
	t.Parallel()
	s, ctx := storetest.New(t)
	tr := ptrace.NewTraces()
	rs := tr.ResourceSpans().AppendEmpty()
	rs.Resource().Attributes().PutStr("service.name", "api")
	ss := rs.ScopeSpans().AppendEmpty()

	spMatch := ss.Spans().AppendEmpty()
	spMatch.SetTraceID(pcommon.TraceID([16]byte{0x11, 1}))
	spMatch.SetSpanID(pcommon.SpanID([8]byte{0, 0, 0, 0, 0, 0, 0, 1}))
	spMatch.SetName("span-match")
	spMatch.SetStartTimestamp(1000)
	spMatch.SetEndTimestamp(2000)
	spMatch.Attributes().PutStr("http.method", "GET")
	spMatch.Attributes().PutStr("locale.note", "CAFÉ spécial")
	spMatch.Events().AppendEmpty().SetName("exception")

	spMissMethod := ss.Spans().AppendEmpty()
	spMissMethod.SetTraceID(pcommon.TraceID([16]byte{0x22, 2}))
	spMissMethod.SetSpanID(pcommon.SpanID([8]byte{0, 0, 0, 0, 0, 0, 0, 2}))
	spMissMethod.SetName("span-post-exception")
	spMissMethod.SetStartTimestamp(1000)
	spMissMethod.SetEndTimestamp(2000)
	spMissMethod.Attributes().PutStr("http.method", "POST")
	spMissMethod.Events().AppendEmpty().SetName("exception")

	spMissEvent := ss.Spans().AppendEmpty()
	spMissEvent.SetTraceID(pcommon.TraceID([16]byte{0x33, 3}))
	spMissEvent.SetSpanID(pcommon.SpanID([8]byte{0, 0, 0, 0, 0, 0, 0, 3}))
	spMissEvent.SetName("span-get-ok")
	spMissEvent.SetStartTimestamp(1000)
	spMissEvent.SetEndTimestamp(2000)
	spMissEvent.Attributes().PutStr("http.method", "GET")
	spMissEvent.Events().AppendEmpty().SetName("ok")

	require.NoError(t, s.WithConn(func(c driver.Conn) error {
		_, ingestErr := spans.IngestReport(ctx, c, redactiontest.SealTraces(t, tr))
		return ingestErr
	}))

	combined := search.QueryNode{
		Type: "group",
		Group: &search.QueryGroup{
			LogicalOperator: "AND",
			Children: []search.QueryNode{
				{Type: "condition", Query: &search.Query{
					Field:         &search.FieldDefinition{Name: "http.method", SearchScope: "attribute", AttributeScope: "span", Type: "string"},
					FieldOperator: "=",
					Value:         "GET",
				}},
				{Type: "condition", Query: &search.Query{
					Field:         &search.FieldDefinition{Name: "event.name", SearchScope: "field", Type: "string"},
					FieldOperator: "=",
					Value:         "exception",
				}},
			},
		},
	}

	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		raw, err := spans.SearchTraceSummaries(ctx, db, store.BoundedTimeRange(0, 5000), &combined)
		require.NoError(t, err)
		var out []struct {
			TraceID string `json:"traceId"`
		}
		require.NoError(t, json.Unmarshal(raw, &out))
		require.Len(t, out, 1)
		require.Equal(t, "11010000000000000000000000000000", out[0].TraceID)

		cafeQuery := search.QueryNode{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: "CAFÉ"}}
		cafeRaw, err := spans.SearchTraceSummaries(ctx, db, store.BoundedTimeRange(0, 5000), &cafeQuery)
		require.NoError(t, err)
		out = nil
		require.NoError(t, json.Unmarshal(cafeRaw, &out))
		require.Len(t, out, 1)
		require.Equal(t, "11010000000000000000000000000000", out[0].TraceID)

		// Empty and legacy uppercase ID field names must fail cleanly with ErrInvalidTraceQuery.
		for _, badName := range []string{"", "traceID", "spanID", "parentSpanID", "link.traceID", "link.spanID"} {
			badField := search.QueryNode{Type: "condition", Query: &search.Query{
				Field:         &search.FieldDefinition{Name: badName, SearchScope: "field", Type: "string"},
				FieldOperator: "=",
				Value:         "x",
			}}
			_, err = spans.SearchTraceSummaries(ctx, db, store.BoundedTimeRange(0, 5000), &badField)
			require.ErrorIs(t, err, spans.ErrInvalidTraceQuery, "field %q", badName)
		}

		// Invalid regular expression must fail cleanly with search.ErrInvalidQuery.
		badRegex := search.QueryNode{Type: "condition", Query: &search.Query{
			Field:         &search.FieldDefinition{Name: "name", SearchScope: "field", Type: "string"},
			FieldOperator: "REGEXP",
			Value:         "[unclosed",
		}}
		_, err = spans.SearchTraceSummaries(ctx, db, store.BoundedTimeRange(0, 5000), &badRegex)
		require.ErrorIs(t, err, search.ErrInvalidQuery)

		// LIKE metacharacters in CONTAINS must match literally rather than acting as wildcards.
		pctMiss := search.QueryNode{Type: "condition", Query: &search.Query{
			Field:         &search.FieldDefinition{Name: "name", SearchScope: "field", Type: "string"},
			FieldOperator: "CONTAINS",
			Value:         "span%match",
		}}
		pctRaw, err := spans.SearchTraceSummaries(ctx, db, store.BoundedTimeRange(0, 5000), &pctMiss)
		require.NoError(t, err)
		require.JSONEq(t, "[]", string(pctRaw))
		return nil
	}))
}

func TestSpanAndMultiWordNotContainsExecution(t *testing.T) {
	t.Parallel()
	s, ctx := storetest.New(t)
	tr := ptrace.NewTraces()
	rs := tr.ResourceSpans().AppendEmpty()
	rs.Resource().Attributes().PutStr("service.name", "api")
	ss := rs.ScopeSpans().AppendEmpty()

	spBoth := ss.Spans().AppendEmpty()
	spBoth.SetTraceID(pcommon.TraceID([16]byte{0x44, 1}))
	spBoth.SetSpanID(pcommon.SpanID([8]byte{0, 0, 0, 0, 0, 0, 0, 1}))
	spBoth.SetName("span-has-both")
	spBoth.Status().SetCode(ptrace.StatusCodeOk)
	spBoth.SetStartTimestamp(1000)
	spBoth.SetEndTimestamp(2000)
	spBoth.Attributes().PutStr("note", "alpha and beta together")

	spAlphaOnly := ss.Spans().AppendEmpty()
	spAlphaOnly.SetTraceID(pcommon.TraceID([16]byte{0x55, 2}))
	spAlphaOnly.SetSpanID(pcommon.SpanID([8]byte{0, 0, 0, 0, 0, 0, 0, 2}))
	spAlphaOnly.SetName("span-alpha-only")
	spAlphaOnly.Status().SetCode(ptrace.StatusCodeOk)
	spAlphaOnly.SetStartTimestamp(1000)
	spAlphaOnly.SetEndTimestamp(2000)
	spAlphaOnly.Attributes().PutStr("note", "only alpha present")

	require.NoError(t, s.WithConn(func(c driver.Conn) error {
		_, ingestErr := spans.IngestReport(ctx, c, redactiontest.SealTraces(t, tr))
		return ingestErr
	}))

	q := search.QueryNode{
		Type: "group",
		Group: &search.QueryGroup{
			LogicalOperator: "AND",
			Children: []search.QueryNode{
				{
					Type: "condition",
					Query: &search.Query{
						Field:         &search.FieldDefinition{Name: "statusCode", SearchScope: "field", Type: "string"},
						FieldOperator: "=",
						Value:         "Ok",
					},
				},
				{Type: "text", Query: &search.Query{FieldOperator: "NOT CONTAINS", Value: "alpha beta"}},
			},
		},
	}

	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		raw, err := spans.SearchTraceSummaries(ctx, db, store.BoundedTimeRange(0, 5000), &q)
		require.NoError(t, err)
		var out []struct {
			TraceID string `json:"traceId"`
		}
		require.NoError(t, json.Unmarshal(raw, &out))
		require.Len(t, out, 1)
		require.Equal(t, "55020000000000000000000000000000", out[0].TraceID)
		return nil
	}))
}

func TestSearchTracesHardeningLikeRegexpBooleanAndTimestampNegativeZero(t *testing.T) {
	t.Parallel()
	s, ctx := storetest.New(t)
	data := ptrace.NewTraces()
	ss := data.ResourceSpans().AppendEmpty().ScopeSpans().AppendEmpty().Spans()

	literal := ss.AppendEmpty()
	literal.SetTraceID(pcommon.TraceID{15: 1})
	literal.SetSpanID(pcommon.SpanID{7: 1})
	literal.SetName(`100%_a\b`)
	literal.SetStartTimestamp(0)
	literal.SetEndTimestamp(10)
	literal.Attributes().PutBool("flag", true)
	literal.Attributes().PutEmptySlice("flags").AppendEmpty().SetBool(true)

	wildcard := ss.AppendEmpty()
	wildcard.SetTraceID(pcommon.TraceID{15: 2})
	wildcard.SetSpanID(pcommon.SpanID{7: 2})
	wildcard.SetName(`100X1a\b`)
	wildcard.SetStartTimestamp(100)
	wildcard.SetEndTimestamp(110)
	wildcard.Attributes().PutBool("flag", false)
	wildcard.Attributes().PutEmptySlice("flags").AppendEmpty().SetBool(false)

	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		_, ingestErr := spans.IngestReport(ctx, conn, redactiontest.SealTraces(t, data))
		return ingestErr
	}))

	run := func(query *search.QueryNode) ([]string, error) {
		var ids []string
		err := s.WithDBRead(func(db *sql.DB) error {
			raw, err := spans.SearchTraceSummariesWithLimit(ctx, db, store.TimeRange{}, query, 10)
			if err != nil {
				return err
			}
			var got []struct {
				TraceID string `json:"traceId"`
			}
			if err := json.Unmarshal(raw, &got); err != nil {
				return err
			}
			for _, item := range got {
				ids = append(ids, item.TraceID)
			}
			return nil
		})
		return ids, err
	}

	for _, tc := range []struct {
		op   string
		want []string
	}{
		{"CONTAINS", []string{"00000000000000000000000000000001"}},
		{"NOT CONTAINS", []string{"00000000000000000000000000000002"}},
		{"^", []string{"00000000000000000000000000000001"}},
		{"$", []string{"00000000000000000000000000000001"}},
	} {
		got, err := run(&search.QueryNode{Type: "condition", Query: &search.Query{
			Field:         &search.FieldDefinition{Name: "name", SearchScope: "field"},
			FieldOperator: tc.op,
			Value:         `100%_a\b`,
		}})
		require.NoError(t, err, tc.op)
		assert.Equal(t, tc.want, got, tc.op)
	}

	_, err := run(&search.QueryNode{Type: "condition", Query: &search.Query{
		Field:         &search.FieldDefinition{Name: "name", SearchScope: "field"},
		FieldOperator: "REGEXP",
		Value:         "[unclosed",
	}})
	require.ErrorIs(t, err, search.ErrInvalidQuery)

	for _, val := range []string{"TRUE", "True"} {
		got, err := run(&search.QueryNode{Type: "condition", Query: &search.Query{
			Field:         &search.FieldDefinition{Owner: "span", Path: []any{"attributes", "flag"}, Type: "boolean"},
			FieldOperator: "=",
			Value:         val,
		}})
		require.NoError(t, err, val)
		assert.Equal(t, []string{"00000000000000000000000000000001"}, got)

		gotArr, err := run(&search.QueryNode{Type: "condition", Query: &search.Query{
			Field:         &search.FieldDefinition{Owner: "span", Path: []any{"attributes", "flags"}, Type: "boolean[]"},
			FieldOperator: "CONTAINS",
			Value:         val,
		}})
		require.NoError(t, err, val)
		assert.Equal(t, []string{"00000000000000000000000000000001"}, gotArr)
	}

	for _, tc := range []struct {
		op  string
		val string
	}{
		{"=", "-0"},
		{"IN", `["-0"]`},
	} {
		got, err := run(&search.QueryNode{Type: "condition", Query: &search.Query{
			Field:         &search.FieldDefinition{Name: "startTime", SearchScope: "field"},
			FieldOperator: tc.op,
			Value:         tc.val,
		}})
		require.NoError(t, err, tc.op)
		assert.Equal(t, []string{"00000000000000000000000000000001"}, got, tc.op)
	}
}

func TestPrunedAndFoldedQueriesExecuteWithoutParamMismatch(t *testing.T) {
	t.Parallel()
	s, ctx := storetest.New(t)

	const base uint64 = 1_700_000_000_000_000_000
	const minute uint64 = 60_000_000_000

	td := ptrace.NewTraces()
	rs := td.ResourceSpans().AppendEmpty()
	rs.Resource().Attributes().PutStr("service.name", "checkout")
	ss := rs.ScopeSpans().AppendEmpty()

	// Trace 1: Error span with event.name='a', link.traceState='b', no "timeout".
	sp1 := ss.Spans().AppendEmpty()
	sp1.SetTraceID(pcommon.TraceID{15: 1})
	sp1.SetSpanID(pcommon.SpanID{7: 1})
	sp1.SetName("error-with-event-and-link")
	sp1.SetStartTimestamp(pcommon.Timestamp(base + minute))
	sp1.SetEndTimestamp(pcommon.Timestamp(base + minute + 1_000_000))
	sp1.Status().SetCode(ptrace.StatusCodeError)
	ev1 := sp1.Events().AppendEmpty()
	ev1.SetName("a")
	lk1 := sp1.Links().AppendEmpty()
	lk1.SetTraceID(pcommon.TraceID{15: 9})
	lk1.SetSpanID(pcommon.SpanID{7: 9})
	lk1.TraceState().FromRaw("b")

	// Trace 2: Ok span containing "timeout".
	sp2 := ss.Spans().AppendEmpty()
	sp2.SetTraceID(pcommon.TraceID{15: 2})
	sp2.SetSpanID(pcommon.SpanID{7: 2})
	sp2.SetName("ok-timeout")
	sp2.SetStartTimestamp(pcommon.Timestamp(base + 2*minute))
	sp2.SetEndTimestamp(pcommon.Timestamp(base + 2*minute + 1_000_000))
	sp2.Status().SetCode(ptrace.StatusCodeOk)
	sp2.Attributes().PutStr("detail", "gateway timeout")

	// Trace 3: Ok span with neither "timeout" nor Error.
	sp3 := ss.Spans().AppendEmpty()
	sp3.SetTraceID(pcommon.TraceID{15: 3})
	sp3.SetSpanID(pcommon.SpanID{7: 3})
	sp3.SetName("ok-plain")
	sp3.SetStartTimestamp(pcommon.Timestamp(base + 2*minute))
	sp3.SetEndTimestamp(pcommon.Timestamp(base + 2*minute + 1_000_000))
	sp3.Status().SetCode(ptrace.StatusCodeOk)

	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		_, err := spans.IngestReport(ctx, conn, redactiontest.SealTraces(t, td))
		return err
	}))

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
	grp := func(op string, children ...search.QueryNode) *search.QueryNode {
		return &search.QueryNode{Type: "group", Group: &search.QueryGroup{
			LogicalOperator: op,
			Children:        children,
		}}
	}

	const (
		t1 = "00000000000000000000000000000001"
		t2 = "00000000000000000000000000000002"
		t3 = "00000000000000000000000000000003"
	)

	cases := []struct {
		name      string
		node      *search.QueryNode
		wantIDs   []string
		wantNames []string
	}{
		{
			name:      "and_not_text_event_and_link_pruned",
			node:      grp("AND", text("NOT CONTAINS", "timeout"), cond("event.name", "=", "a"), cond("link.traceState", "=", "b")),
			wantIDs:   nil,
			wantNames: nil,
		},
		{
			name: "or_pruned_event_link_not_text_and_status_eq",
			node: grp("OR",
				*grp("AND", cond("event.name", "=", "a"), cond("link.traceState", "=", "b"), text("NOT CONTAINS", "timeout")),
				cond("statusCode", "=", "Error"),
			),
			wantIDs:   []string{t1},
			wantNames: []string{"error-with-event-and-link"},
		},
		{
			name: "or_pruned_event_link_pos_text_and_status_neq",
			node: grp("OR",
				*grp("AND", cond("event.name", "=", "a"), cond("link.traceState", "=", "b"), text("CONTAINS", "timeout")),
				cond("statusCode", "!=", "Error"),
			),
			wantIDs:   []string{t2, t3},
			wantNames: []string{"ok-timeout", "ok-plain"},
		},
		{
			name: "or_folded_false_and_group_and_text",
			node: grp("OR",
				*grp("AND", cond("statusCode", "=", "Error"), text("CONTAINS", "   ")),
				text("CONTAINS", "timeout"),
			),
			wantIDs:   []string{t2},
			wantNames: []string{"ok-timeout"},
		},
		{
			name: "and_folded_true_or_group_and_text",
			node: grp("AND",
				*grp("OR", cond("statusCode", "=", "Error"), text("NOT CONTAINS", "   ")),
				text("CONTAINS", "timeout"),
			),
			wantIDs:   []string{t2},
			wantNames: []string{"ok-timeout"},
		},
	}

	start := base
	end := base + 3*minute
	ranges := []struct {
		label string
		tr    timerange.TimeRange
	}{
		{"unbounded", timerange.TimeRange{}},
		{"windowed", timerange.TimeRange{Start: &start, End: &end}},
	}

	for _, tc := range cases {
		for _, r := range ranges {
			t.Run(tc.name+"/"+r.label, func(t *testing.T) {
				require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
					// 1. Exercise BuildSearchSQL via SearchTraceSummaries.
					raw, err := spans.SearchTraceSummaries(ctx, db, r.tr, tc.node)
					require.NoError(t, err)
					var summaries []struct {
						TraceID string `json:"traceID"`
					}
					require.NoError(t, json.Unmarshal(raw, &summaries))
					var gotIDs []string
					for _, item := range summaries {
						gotIDs = append(gotIDs, item.TraceID)
					}
					require.ElementsMatch(t, tc.wantIDs, gotIDs)

					// 2. Exercise BuildSpanMatchingSQL via MatchingColumnsSQLWithScope.
					stmt, args, err := spans.MatchingColumnsSQLWithScope(tc.node, r.tr, nil, "s.name")
					require.NoError(t, err)
					rows, err := db.QueryContext(ctx, stmt, args...)
					require.NoError(t, err)
					defer rows.Close()
					var gotNames []string
					for rows.Next() {
						var name string
						require.NoError(t, rows.Scan(&name))
						gotNames = append(gotNames, name)
					}
					require.NoError(t, rows.Err())
					require.ElementsMatch(t, tc.wantNames, gotNames)
					return nil
				}))
			})
		}
	}
}
