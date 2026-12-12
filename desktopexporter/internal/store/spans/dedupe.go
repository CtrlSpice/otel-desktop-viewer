package spans

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/ingest"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/util"
	"github.com/duckdb/duckdb-go/v2"
	"github.com/google/uuid"
)

// ErrSpanAlreadyStored is the reason a span was skipped because the store
// already holds it, or because an earlier span in the same batch claimed the
// same identity.
var ErrSpanAlreadyStored = errors.New("span already stored")

// errAlreadyCommitted marks an ordinal skipped in a retry pass because a prior
// pass already committed it. Kept private and never surfaced in Rejected.
var errAlreadyCommitted = errors.New("span already committed in earlier pass")

// spanKey identifies one span. A span id is only required to be unique within
// its trace, so the trace is part of the identity rather than context.
type spanKey struct {
	trace duckdb.UUID
	span  uint64
}

// spanDedupePlan tracks per-(traceID, spanID) contenders across bisection passes
// so a failing first contender lets a subsequent valid duplicate retry.
type spanDedupePlan struct {
	rejected      map[int]error
	committed     map[int]struct{}
	contenders    map[spanKey][]int
	contenderKeys []spanKey
}

func newSpanDedupePlan(ctx context.Context, conn driver.Conn, keys []spanKey) (*spanDedupePlan, error) {
	rejected := map[int]error{}
	contenders := make(map[spanKey][]int, len(keys))
	var contenderKeys []spanKey

	if len(keys) > 0 {
		stored, err := storedSpans(ctx, conn, keys)
		if err != nil {
			return nil, err
		}
		for ordinal, key := range keys {
			if key.span == 0 {
				rejected[ordinal] = ErrInvalidSpanID
				continue
			}
			if _, ok := stored[key]; ok {
				rejected[ordinal] = ErrSpanAlreadyStored
				continue
			}
			if _, exists := contenders[key]; !exists {
				contenderKeys = append(contenderKeys, key)
			}
			contenders[key] = append(contenders[key], ordinal)
		}
	}

	return &spanDedupePlan{
		rejected:      rejected,
		committed:     map[int]struct{}{},
		contenders:    contenders,
		contenderKeys: contenderKeys,
	}, nil
}

// nextRoundSkip returns the per-ordinal skip map and active head ordinals
// for the next bisection pass. Prior rejections, committed ordinals, and
// trailing contenders in each (traceID, spanID) queue are skipped.
func (p *spanDedupePlan) nextRoundSkip() (map[int]error, map[int]struct{}) {
	skip := make(map[int]error, len(p.rejected)+len(p.committed))
	maps.Copy(skip, p.rejected)
	for ord := range p.committed {
		skip[ord] = errAlreadyCommitted
	}
	activeOrdinals := make(map[int]struct{}, len(p.contenderKeys))
	for _, key := range p.contenderKeys {
		queue := p.contenders[key]
		activeOrdinals[queue[0]] = struct{}{}
		for _, deferred := range queue[1:] {
			skip[deferred] = ErrSpanAlreadyStored
		}
	}
	return skip, activeOrdinals
}

// applyRound updates contender state after one bisection pass. When writeErr is
// non-nil it records only active-head rejections, and when a pass commits it
// promotes the next contender for failed heads or retires succeeded keys.
func (p *spanDedupePlan) applyRound(roundRejected ingest.Rejected, activeOrdinals map[int]struct{}, writeErr error) {
	failedActive := map[int]error{}
	for _, item := range roundRejected.Items {
		if _, isActive := activeOrdinals[item.Ordinal]; isActive {
			failedActive[item.Ordinal] = item.Reason
		}
	}
	if writeErr != nil {
		maps.Copy(p.rejected, failedActive)
		return
	}

	nextKeys := p.contenderKeys[:0]
	for _, key := range p.contenderKeys {
		queue := p.contenders[key]
		head := queue[0]
		if reason, failed := failedActive[head]; failed {
			p.rejected[head] = reason
			rest := queue[1:]
			if len(rest) > 0 {
				p.contenders[key] = rest
				nextKeys = append(nextKeys, key)
			} else {
				delete(p.contenders, key)
			}
			continue
		}
		p.committed[head] = struct{}{}
		for _, dup := range queue[1:] {
			p.rejected[dup] = ErrSpanAlreadyStored
		}
		delete(p.contenders, key)
	}
	p.contenderKeys = nextKeys
}

func (p *spanDedupePlan) result() ingest.Rejected {
	ordinals := slices.Sorted(maps.Keys(p.rejected))
	items := make([]ingest.Rejection, 0, len(ordinals))
	for _, ord := range ordinals {
		items = append(items, ingest.Rejection{Ordinal: ord, Reason: p.rejected[ord]})
	}
	return ingest.Rejected{Items: items}
}

// storedSpans returns which of keys the spans table already holds. Two bound
// arrays, so the statement text is the same whatever the batch holds, and
// (trace_id, span_id) is the primary key so each probe is an index lookup.
//
// Runs on conn rather than the pool: ingest already holds the store's locks,
// and reaching back through a locking Store method from inside WithConn would
// deadlock.
func storedSpans(ctx context.Context, conn driver.Conn, keys []spanKey) (map[spanKey]struct{}, error) {
	queryer, ok := conn.(driver.QueryerContext)
	if !ok {
		return nil, fmt.Errorf("storedSpans: %w: connection cannot query", ErrSpansStoreInternal)
	}

	traces := make([]string, len(keys))
	spanIDs := make([]uint64, len(keys))
	for i, k := range keys {
		traces[i] = k.trace.String()
		spanIDs[i] = k.span
	}

	// The two arrays are unnested together so they stay paired: a span id is
	// only looked for under the trace it arrived with.
	const q = `select s.trace_id::varchar, s.span_id
		from spans s
		join (select unnest(?::varchar[])::uuid as trace_id,
		             unnest(?::ubigint[]) as span_id) w
			on w.trace_id = s.trace_id and w.span_id = s.span_id`

	traceArg, err := prepareSpanArg(conn, traces)
	if err != nil {
		return nil, fmt.Errorf("storedSpans: %w: %w", ErrSpansStoreInternal, err)
	}
	spanArg, err := prepareSpanArg(conn, spanIDs)
	if err != nil {
		return nil, fmt.Errorf("storedSpans: %w: %w", ErrSpansStoreInternal, err)
	}

	rows, err := queryer.QueryContext(ctx, q, []driver.NamedValue{
		{Ordinal: 1, Value: traceArg},
		{Ordinal: 2, Value: spanArg},
	})
	if err != nil {
		return nil, fmt.Errorf("storedSpans: %w: %w", ErrSpansStoreInternal, err)
	}
	defer rows.Close()

	out := make(map[spanKey]struct{})
	dest := make([]driver.Value, 2)
	for {
		if err := rows.Next(dest); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, fmt.Errorf("storedSpans: %w: %w", ErrSpansStoreInternal, err)
		}
		traceText, ok1 := dest[0].(string)
		spanID, ok2 := dest[1].(uint64)
		if !ok1 || !ok2 {
			continue
		}
		trace, err := parseUUIDText(traceText)
		if err != nil {
			return nil, fmt.Errorf("storedSpans: %w: %w", ErrSpansStoreInternal, err)
		}
		out[spanKey{trace: trace, span: spanID}] = struct{}{}
	}
	return out, nil
}

func parseUUIDText(s string) (duckdb.UUID, error) {
	parsed, err := uuid.Parse(s)
	if err != nil {
		return duckdb.UUID{}, err
	}
	return duckdb.UUID(parsed), nil
}

// prepareSpanArg converts a Go value into something the duckdb driver will bind,
// matching the conversion metrics.Ingest already uses for its array arguments.
func prepareSpanArg(conn driver.Conn, v any) (driver.Value, error) {
	dconn, ok := conn.(*duckdb.Conn)
	if !ok {
		return driver.DefaultParameterConverter.ConvertValue(v)
	}
	nv := driver.NamedValue{Value: v}
	err := dconn.CheckNamedValue(&nv)
	if err == nil {
		return nv.Value, nil
	}
	if !errors.Is(err, driver.ErrSkip) {
		return nil, err
	}
	return driver.DefaultParameterConverter.ConvertValue(v)
}

// traceIDWire renders stored trace UUIDs the way OTLP and the UI do.
func traceIDWire(id duckdb.UUID) string {
	return strings.ReplaceAll(id.String(), "-", "")
}

// recordSpanRejections tallies what this batch was refused, one row per kind.
//
// The sample is the refused span's own id. For an already-stored rejection that
// row is in the store, so it is a working link rather than a copy of something
// we already have.
func recordSpanRejections(ctx context.Context, conn driver.Conn, r ingest.Rejected, keys []spanKey) error {
	if r.Count() == 0 {
		return nil
	}
	records := ingest.Tally("traces", r,
		func(reason error) string {
			if errors.Is(reason, ErrSpanAlreadyStored) {
				return ingest.KindAlreadyStored
			}
			return ingest.KindRefused
		},
		func(ordinal int) (string, string) {
			if ordinal < 0 || ordinal >= len(keys) {
				return "", ""
			}
			if keys[ordinal].span == 0 {
				return traceIDWire(keys[ordinal].trace), ""
			}
			// Wire form, matching trace_id_wire / span_id_wire: dash-less
			// hex, the low 16 for a span, which is what the routes expect.
			return traceIDWire(keys[ordinal].trace), util.SpanIDWire(keys[ordinal].span)
		})
	return ingest.RecordRejections(ctx, conn, records)
}
