package spans

import (
	"context"
	"database/sql/driver"
	"fmt"
	"maps"
	"unicode/utf8"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/ingest"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/nested"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/searchindex"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/util"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction"
	"github.com/duckdb/duckdb-go/v2"
	"github.com/google/uuid"
	"go.opentelemetry.io/collector/pdata/ptrace"
)

type preparedEvent struct {
	id         uuid.UUID
	event      ptrace.SpanEvent
	attributes []byte
}

type preparedLink struct {
	id         uuid.UUID
	link       ptrace.SpanLink
	attributes []byte
}

type preparedSpan struct {
	ordinal     int
	key         spanKey
	resourceIdx int
	scopeIdx    int
	span        ptrace.Span
	attributes  []byte
	events      []preparedEvent
	links       []preparedLink
}

type entryRange struct {
	start int
	end   int
}

// PreparedBatch holds pre-validated, pre-encoded spans and their search index
// batch built outside Store.WithConn and DuckDB transactions.
type PreparedBatch struct {
	sealed      bool
	consumed    bool
	allKeys     []spanKey
	resources   []ingest.PreparedResource
	scopes      []ingest.PreparedScope
	spans       []preparedSpan
	preRejected map[int]error
	catalogue   searchindex.Batch
}

// Prepare validates, encodes, deduplicates within-batch contenders, and builds
// the searchindex batch for sealed traces without touching DuckDB.
func Prepare(ctx context.Context, sealed redaction.RedactedTraces) (*PreparedBatch, error) {
	traces, err := sealed.Traces()
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	totalSpans := traces.SpanCount()
	batch := &PreparedBatch{
		sealed:  true,
		allKeys: make([]spanKey, 0, totalSpans),
		spans:   make([]preparedSpan, 0, totalSpans),
	}
	if totalSpans == 0 {
		return batch, nil
	}

	seenKeys := make(map[spanKey]struct{}, totalSpans)
	preRejected := make(map[int]error)
	var (
		entriesBuf []searchindex.Entry
		objBuf     []searchindex.Entry
		evRanges   []entryRange
		lkRanges   []entryRange
	)

	rejectOrdinal := func(ordinal int, key spanKey, reason error) {
		if key.span == 0 {
			preRejected[ordinal] = ErrInvalidSpanID
			return
		}
		preRejected[ordinal] = reason
	}

	for _, resourceSpan := range traces.ResourceSpans().All() {
		res, resErr := ingest.EncodeResource(resourceSpan.Resource(), resourceSpan.SchemaUrl())
		if resErr != nil {
			for _, scopeSpan := range resourceSpan.ScopeSpans().All() {
				for _, span := range scopeSpan.Spans().All() {
					key := spanKey{
						trace: duckdb.UUID(span.TraceID()),
						span:  util.SpanIDUint64(span.SpanID()),
					}
					ordinal := len(batch.allKeys)
					batch.allKeys = append(batch.allKeys, key)
					rejectOrdinal(ordinal, key, resErr)
				}
			}
			continue
		}
		resIdx := -1

		for _, scopeSpan := range resourceSpan.ScopeSpans().All() {
			scope, scopeErr := ingest.EncodeScope(scopeSpan.Scope(), scopeSpan.SchemaUrl())
			if scopeErr != nil {
				for _, span := range scopeSpan.Spans().All() {
					key := spanKey{
						trace: duckdb.UUID(span.TraceID()),
						span:  util.SpanIDUint64(span.SpanID()),
					}
					ordinal := len(batch.allKeys)
					batch.allKeys = append(batch.allKeys, key)
					rejectOrdinal(ordinal, key, scopeErr)
				}
				continue
			}
			scopeIdx := -1

			for _, span := range scopeSpan.Spans().All() {
				if err := ctx.Err(); err != nil {
					return nil, err
				}

				key := spanKey{
					trace: duckdb.UUID(span.TraceID()),
					span:  util.SpanIDUint64(span.SpanID()),
				}
				ordinal := len(batch.allKeys)
				batch.allKeys = append(batch.allKeys, key)

				if key.span == 0 {
					preRejected[ordinal] = ErrInvalidSpanID
					continue
				}
				if _, dup := seenKeys[key]; dup {
					preRejected[ordinal] = ErrSpanAlreadyStored
					continue
				}
				if err := validateSpanStrings(span); err != nil {
					preRejected[ordinal] = err
					continue
				}

				spanAttrs, out, err := ingest.EncodeAttributes("attributes", span.Attributes(), entriesBuf[:0])
				if err != nil {
					preRejected[ordinal] = err
					clear(entriesBuf)
					entriesBuf = entriesBuf[:0]
					continue
				}
				entriesBuf = out
				spanEnd := len(entriesBuf)

				var (
					events  []preparedEvent
					links   []preparedLink
					spanErr error
				)
				evRanges = evRanges[:0]
				if n := span.Events().Len(); n > 0 {
					events = make([]preparedEvent, 0, n)
					for _, ev := range span.Events().All() {
						if !utf8.ValidString(ev.Name()) {
							spanErr = fmt.Errorf("%w in event name", ingest.ErrInvalidUTF8)
							break
						}
						evStart := len(entriesBuf)
						evAttrs, nextOut, evErr := ingest.EncodeAttributes("attributes", ev.Attributes(), entriesBuf)
						if evErr != nil {
							spanErr = evErr
							break
						}
						entriesBuf = nextOut
						evRanges = append(evRanges, entryRange{start: evStart, end: len(entriesBuf)})
						events = append(events, preparedEvent{
							id:         uuid.New(),
							event:      ev,
							attributes: evAttrs,
						})
					}
				}

				if spanErr == nil {
					lkRanges = lkRanges[:0]
					if n := span.Links().Len(); n > 0 {
						links = make([]preparedLink, 0, n)
						for _, lk := range span.Links().All() {
							if !utf8.ValidString(lk.TraceState().AsRaw()) {
								spanErr = fmt.Errorf("%w in link trace state", ingest.ErrInvalidUTF8)
								break
							}
							lkStart := len(entriesBuf)
							lkAttrs, nextOut, lkErr := ingest.EncodeAttributes("attributes", lk.Attributes(), entriesBuf)
							if lkErr != nil {
								spanErr = lkErr
								break
							}
							entriesBuf = nextOut
							lkRanges = append(lkRanges, entryRange{start: lkStart, end: len(entriesBuf)})
							links = append(links, preparedLink{
								id:         uuid.New(),
								link:       lk,
								attributes: lkAttrs,
							})
						}
					}
				}

				if spanErr != nil {
					preRejected[ordinal] = spanErr
					clear(entriesBuf)
					entriesBuf = entriesBuf[:0]
					continue
				}

				if resIdx < 0 {
					resIdx = len(batch.resources)
					batch.resources = append(batch.resources, res)
				}
				if scopeIdx < 0 {
					scopeIdx = len(batch.scopes)
					batch.scopes = append(batch.scopes, scope)
				}

				seenKeys[key] = struct{}{}
				ps := preparedSpan{
					ordinal:     ordinal,
					key:         key,
					resourceIdx: resIdx,
					scopeIdx:    scopeIdx,
					span:        span,
					attributes:  spanAttrs,
					events:      events,
					links:       links,
				}
				batch.spans = append(batch.spans, ps)

				objBuf = addSpanToCatalogue(
					&batch.catalogue,
					res.SearchContext,
					scope.SearchContext,
					ps,
					entriesBuf[:spanEnd],
					evRanges,
					lkRanges,
					entriesBuf,
					objBuf,
				)
				clear(entriesBuf)
				entriesBuf = entriesBuf[:0]
			}
		}
	}

	if len(preRejected) > 0 {
		batch.preRejected = preRejected
	}
	return batch, nil
}

// IngestPrepared writes a PreparedBatch on conn after one storedSpans probe.
// The caller must hold any required lock on conn.
func IngestPrepared(ctx context.Context, conn driver.Conn, prepared *PreparedBatch) (_ ingest.Rejected, err error) {
	if prepared == nil || !prepared.sealed {
		return ingest.Rejected{}, redaction.ErrUnsealedPayload
	}
	if prepared.consumed {
		return ingest.Rejected{}, fmt.Errorf("IngestPrepared: %w: prepared batch already consumed", ErrSpansStoreInternal)
	}
	prepared.consumed = true

	defer func() { err = ingest.InterruptedContextError(ctx, err) }()
	if err := ctx.Err(); err != nil {
		return ingest.Rejected{}, err
	}

	var rejectedMap map[int]error
	if len(prepared.preRejected) > 0 {
		rejectedMap = maps.Clone(prepared.preRejected)
	}

	if len(prepared.spans) > 0 {
		probeKeys := make([]spanKey, len(prepared.spans))
		for i, ps := range prepared.spans {
			probeKeys[i] = ps.key
		}
		stored, probeErr := storedSpans(ctx, conn, probeKeys)
		if probeErr != nil {
			return ingest.Rejected{}, probeErr
		}

		var (
			accepted  []preparedSpan
			catalogue *searchindex.Batch
		)
		if len(stored) == 0 {
			accepted = prepared.spans
			catalogue = &prepared.catalogue
		} else {
			accepted = make([]preparedSpan, 0, len(prepared.spans))
			for _, ps := range prepared.spans {
				if _, exists := stored[ps.key]; exists {
					if rejectedMap == nil {
						rejectedMap = make(map[int]error)
					}
					rejectedMap[ps.ordinal] = ErrSpanAlreadyStored
					continue
				}
				accepted = append(accepted, ps)
			}
			if len(accepted) > 0 {
				var filteredCatalogue searchindex.Batch
				if catErr := rebuildCatalogue(ctx, &filteredCatalogue, prepared.resources, prepared.scopes, accepted); catErr != nil {
					return ingest.Rejected{}, catErr
				}
				catalogue = &filteredCatalogue
			}
		}

		if len(accepted) > 0 {
			txErr := ingest.InTransaction(ctx, conn, func() error {
				a := nested.NewSpanAppender(ctx, conn)
				defer a.Discard()

				lastResIdx, lastScopeIdx := -1, -1
				for _, ps := range accepted {
					if err := ctx.Err(); err != nil {
						return err
					}
					res := &prepared.resources[ps.resourceIdx]
					scope := &prepared.scopes[ps.scopeIdx]
					if ps.resourceIdx != lastResIdx || ps.scopeIdx != lastScopeIdx {
						a.SetContext(res.AppenderMap(), scope.AppenderMap())
						lastResIdx = ps.resourceIdx
						lastScopeIdx = ps.scopeIdx
					}
					if err := a.AppendSpan(ps.span, ps.attributes, res.ServiceName); err != nil {
						return fmt.Errorf("Ingest: %w: %w", ErrSpansStoreInternal, err)
					}
					for evOrd, ev := range ps.events {
						if err := a.AppendEvent(ev.event, ev.id, ps.key.trace, ps.key.span, evOrd, ev.attributes); err != nil {
							return fmt.Errorf("Ingest: %w: %w", ErrSpansStoreInternal, err)
						}
					}
					for lkOrd, lk := range ps.links {
						if err := a.AppendLink(lk.link, lk.id, ps.key.trace, ps.key.span, lkOrd, lk.attributes); err != nil {
							return fmt.Errorf("Ingest: %w: %w", ErrSpansStoreInternal, err)
						}
					}
				}
				if err := a.Close(); err != nil {
					return fmt.Errorf("Ingest: %w: %w", ErrSpansStoreInternal, err)
				}
				return catalogue.Write(ctx, conn)
			})
			if txErr != nil {
				return ingest.Rejected{}, txErr
			}
		}
	}

	rejected := ingest.NewRejected(rejectedMap)
	// Recorded after the appends commit, never inside them: a rejection
	// describes a batch that succeeded, and rolling it back with a failed
	// attempt would lose the only trace that anything was refused.
	if err := recordSpanRejections(ctx, conn, rejected, prepared.allKeys); err != nil {
		// The telemetry landed. Failing the batch because we could not write
		// a note about it would turn a report into an outage.
		return rejected, nil
	}
	return rejected, nil
}

// IngestReport ingests sealed trace spans into the spans, events and links
// tables, reporting the spans it could not write. A non-empty Rejected is not a
// failure: the batch landed without them. The caller must hold any required
// lock on the connection.
func IngestReport(ctx context.Context, conn driver.Conn, sealed redaction.RedactedTraces) (ingest.Rejected, error) {
	prepared, err := Prepare(ctx, sealed)
	if err != nil {
		return ingest.Rejected{}, err
	}
	return IngestPrepared(ctx, conn, prepared)
}

func validateSpanStrings(span ptrace.Span) error {
	if !utf8.ValidString(span.Name()) {
		return fmt.Errorf("%w in span name", ingest.ErrInvalidUTF8)
	}
	if !utf8.ValidString(span.Status().Message()) {
		return fmt.Errorf("%w in span status message", ingest.ErrInvalidUTF8)
	}
	if !utf8.ValidString(span.TraceState().AsRaw()) {
		return fmt.Errorf("%w in span trace state", ingest.ErrInvalidUTF8)
	}
	return nil
}

func rebuildCatalogue(
	ctx context.Context,
	catalogue *searchindex.Batch,
	resources []ingest.PreparedResource,
	scopes []ingest.PreparedScope,
	accepted []preparedSpan,
) error {
	var (
		entriesBuf []searchindex.Entry
		objBuf     []searchindex.Entry
		evRanges   []entryRange
		lkRanges   []entryRange
	)
	for _, ps := range accepted {
		if err := ctx.Err(); err != nil {
			return err
		}
		_, out, err := ingest.EncodeAttributes("attributes", ps.span.Attributes(), entriesBuf[:0])
		if err != nil {
			return err
		}
		entriesBuf = out
		spanEnd := len(entriesBuf)

		evRanges = evRanges[:0]
		for _, ev := range ps.events {
			evStart := len(entriesBuf)
			_, nextOut, err := ingest.EncodeAttributes("attributes", ev.event.Attributes(), entriesBuf)
			if err != nil {
				return err
			}
			entriesBuf = nextOut
			evRanges = append(evRanges, entryRange{start: evStart, end: len(entriesBuf)})
		}

		lkRanges = lkRanges[:0]
		for _, lk := range ps.links {
			lkStart := len(entriesBuf)
			_, nextOut, err := ingest.EncodeAttributes("attributes", lk.link.Attributes(), entriesBuf)
			if err != nil {
				return err
			}
			entriesBuf = nextOut
			lkRanges = append(lkRanges, entryRange{start: lkStart, end: len(entriesBuf)})
		}

		objBuf = addSpanToCatalogue(
			catalogue,
			resources[ps.resourceIdx].SearchContext,
			scopes[ps.scopeIdx].SearchContext,
			ps,
			entriesBuf[:spanEnd],
			evRanges,
			lkRanges,
			entriesBuf,
			objBuf,
		)
		clear(entriesBuf)
		entriesBuf = entriesBuf[:0]
	}
	return nil
}

func addSpanToCatalogue(
	catalogue *searchindex.Batch,
	resCtx searchindex.ResourceContext,
	scopeCtx searchindex.ScopeContext,
	ps preparedSpan,
	spanEntries []searchindex.Entry,
	evRanges []entryRange,
	lkRanges []entryRange,
	entriesBuf []searchindex.Entry,
	objBuf []searchindex.Entry,
) []searchindex.Entry {
	resourceRef, scopeRef := catalogue.RegisterContexts(resCtx, scopeCtx)
	rootKey := fmt.Sprintf("%s:%016x", ps.span.TraceID().String(), ps.key.span)

	kind, status := ps.span.Kind().String(), ps.span.Status().Code().String()
	if int32(ps.span.Kind()) < 0 || int32(ps.span.Kind()) > 5 {
		kind = fmt.Sprintf("Unknown (%d)", ps.span.Kind())
	}
	if int32(ps.span.Status().Code()) < 0 || int32(ps.span.Status().Code()) > 2 {
		status = fmt.Sprintf("Unknown (%d)", ps.span.Status().Code())
	}

	objBuf = append(objBuf[:0], spanEntries...)
	parent := searchindex.Object{
		Ref:         "span:span:" + rootKey,
		Signal:      "span",
		Owner:       "span",
		RootKey:     rootKey,
		RecordKey:   rootKey,
		ResourceRef: resourceRef,
		ScopeRef:    scopeRef,
		Entries:     objBuf,
	}
	parent.AddStringField("kind", kind)
	parent.AddStringField("name", ps.span.Name())
	if pid := ps.span.ParentSpanID(); !pid.IsEmpty() {
		parent.AddStringField("parentSpanId", pid.String())
	}
	parent.AddStringField("spanId", ps.span.SpanID().String())
	parent.AddStringField("status", status)
	parent.AddStringField("statusMessage", ps.span.Status().Message())
	parent.AddStringField("traceId", ps.span.TraceID().String())
	parent.AddStringField("traceState", ps.span.TraceState().AsRaw())
	catalogue.Add(parent)
	objBuf = parent.Entries

	for i, ev := range ps.events {
		r := evRanges[i]
		objBuf = append(objBuf[:0], entriesBuf[r.start:r.end]...)
		evID := ev.id.String()
		child := searchindex.Object{
			Ref:       "span:event:" + evID,
			Signal:    "span",
			Owner:     "event",
			RootKey:   rootKey,
			RecordKey: evID,
			ParentRef: parent.Ref,
			Entries:   objBuf,
		}
		child.AddStringField("name", ev.event.Name())
		catalogue.Add(child)
		objBuf = child.Entries
	}

	for i, lk := range ps.links {
		r := lkRanges[i]
		objBuf = append(objBuf[:0], entriesBuf[r.start:r.end]...)
		lkID := lk.id.String()
		child := searchindex.Object{
			Ref:       "span:link:" + lkID,
			Signal:    "span",
			Owner:     "link",
			RootKey:   rootKey,
			RecordKey: lkID,
			ParentRef: parent.Ref,
			Entries:   objBuf,
		}
		if sid := lk.link.SpanID(); !sid.IsEmpty() {
			child.AddStringField("spanId", sid.String())
		}
		if tid := lk.link.TraceID(); !tid.IsEmpty() {
			child.AddStringField("traceId", tid.String())
		}
		child.AddStringField("traceState", lk.link.TraceState().AsRaw())
		catalogue.Add(child)
		objBuf = child.Entries
	}

	return objBuf
}
