package logs

import (
	"context"
	"database/sql/driver"
	"fmt"
	"strconv"
	"unicode/utf8"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/arrowingest"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/ingest"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/searchindex"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction"
	"github.com/google/uuid"
	"go.opentelemetry.io/collector/pdata/plog"
)

type preparedLog struct {
	resourceIdx int
	scopeIdx    int
	id          uuid.UUID
	record      plog.LogRecord
	body        []byte
	attributes  []byte
}

// PreparedBatch holds a sealed, pre-encoded log batch ready to write inside a
// single transaction without re-encoding or holding the store connection lock
// during preparation.
type PreparedBatch struct {
	sealed      bool
	consumed    bool
	resources   []ingest.PreparedResource
	scopes      []ingest.PreparedScope
	records     []preparedLog
	catalogue   searchindex.Batch
	preRejected map[int]error
}

// Prepare validates, encodes, and builds the searchindex catalogue for a sealed
// log batch without requiring a DuckDB connection.
func Prepare(ctx context.Context, sealed redaction.RedactedLogs) (*PreparedBatch, error) {
	logs, err := sealed.Logs()
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	resourceLogs := logs.ResourceLogs()
	prepared := &PreparedBatch{
		resources: make([]ingest.PreparedResource, 0, resourceLogs.Len()),
		scopes:    make([]ingest.PreparedScope, 0, resourceLogs.Len()),
		records:   make([]preparedLog, 0, logs.LogRecordCount()),
	}

	var (
		ordinal     int
		preRejected map[int]error
		entriesBuf  []searchindex.Entry
	)
	reject := func(ord int, reason error) {
		if preRejected == nil {
			preRejected = make(map[int]error)
		}
		preRejected[ord] = reason
	}

	for _, rl := range resourceLogs.All() {
		res, resErr := ingest.EncodeResource(rl.Resource(), rl.SchemaUrl())
		if resErr != nil {
			for _, sl := range rl.ScopeLogs().All() {
				for range sl.LogRecords().Len() {
					reject(ordinal, resErr)
					ordinal++
				}
			}
			continue
		}
		prepared.resources = append(prepared.resources, res)
		resourceIdx := len(prepared.resources) - 1

		for _, sl := range rl.ScopeLogs().All() {
			scope, scopeErr := ingest.EncodeScope(sl.Scope(), sl.SchemaUrl())
			if scopeErr != nil {
				for range sl.LogRecords().Len() {
					reject(ordinal, scopeErr)
					ordinal++
				}
				continue
			}
			prepared.scopes = append(prepared.scopes, scope)
			scopeIdx := len(prepared.scopes) - 1

			for _, log := range sl.LogRecords().All() {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				ord := ordinal
				ordinal++

				if !utf8.ValidString(log.SeverityText()) || !utf8.ValidString(log.EventName()) {
					reject(ord, ingest.ErrInvalidUTF8)
					continue
				}

				body, bodyEntries, err := ingest.EncodeValue("body", log.Body(), entriesBuf[:0])
				if err != nil {
					reject(ord, fmt.Errorf("Ingest: %w: %w", ErrLogsStoreInternal, err))
					continue
				}
				attributes, entries, err := ingest.EncodeAttributes("attributes", log.Attributes(), bodyEntries)
				if err != nil {
					clear(bodyEntries)
					entriesBuf = bodyEntries[:0]
					reject(ord, err)
					continue
				}

				id := uuid.New()
				idStr := id.String()
				prepared.records = append(prepared.records, preparedLog{
					resourceIdx: resourceIdx,
					scopeIdx:    scopeIdx,
					id:          id,
					record:      log,
					body:        body,
					attributes:  attributes,
				})

				resRef, scopeRef := prepared.catalogue.RegisterContexts(res.SearchContext, scope.SearchContext)
				o := searchindex.Object{
					Ref:         "log:log:" + idStr,
					Signal:      "log",
					Owner:       "log",
					RootKey:     idStr,
					RecordKey:   idStr,
					ResourceRef: resRef,
					ScopeRef:    scopeRef,
					Entries:     entries,
				}
				if !log.TraceID().IsEmpty() {
					o.AddStringField("traceId", log.TraceID().String())
				}
				if !log.SpanID().IsEmpty() {
					o.AddStringField("spanId", log.SpanID().String())
				}
				o.AddStringField("severityText", log.SeverityText())
				o.AddStringField("severityNumber", strconv.FormatInt(int64(log.SeverityNumber()), 10))
				o.AddStringField("eventName", log.EventName())
				prepared.catalogue.Add(o)
				clear(o.Entries)
				entriesBuf = o.Entries[:0]
			}
		}
	}

	prepared.preRejected = preRejected
	prepared.sealed = true
	return prepared, nil
}

// IngestPrepared writes a pre-staged log batch in a single transaction and
// reports any records rejected during preparation. Each PreparedBatch can be
// consumed at most once. The caller must hold any required lock on conn.
func IngestPrepared(ctx context.Context, conn driver.Conn, prepared *PreparedBatch) (_ ingest.Rejected, err error) {
	if prepared == nil || !prepared.sealed {
		return ingest.Rejected{}, redaction.ErrUnsealedPayload
	}
	if prepared.consumed {
		return ingest.Rejected{}, fmt.Errorf("IngestPrepared: %w: prepared batch already consumed", ErrLogsStoreInternal)
	}
	prepared.consumed = true
	defer func() { err = ingest.InterruptedContextError(ctx, err) }()

	if err := ctx.Err(); err != nil {
		return ingest.Rejected{}, err
	}

	rejected := ingest.NewRejected(prepared.preRejected)
	if len(prepared.records) == 0 {
		return rejected, nil
	}

	txErr := ingest.InTransaction(ctx, conn, func() error {
		tables := []string{"logs"}
		appenders, err := arrowingest.NewAppenders(ctx, conn, tables)
		if err != nil {
			return fmt.Errorf("Ingest: %w: %w", ErrLogsStoreInternal, err)
		}
		logsAppender := appenders["logs"]
		defer logsAppender.Discard()

		lastResIdx, lastScopeIdx := -1, -1
		for _, rec := range prepared.records {
			if err := ctx.Err(); err != nil {
				return err
			}
			res := &prepared.resources[rec.resourceIdx]
			if rec.resourceIdx != lastResIdx || rec.scopeIdx != lastScopeIdx {
				scope := &prepared.scopes[rec.scopeIdx]
				logsAppender.SetContext(res.AppenderMap(), scope.AppenderMap())
				lastResIdx, lastScopeIdx = rec.resourceIdx, rec.scopeIdx
			}
			if err := logsAppender.AppendLog(rec.record, rec.id, rec.body, rec.attributes, res.ServiceName); err != nil {
				return fmt.Errorf("Ingest: %w: %w", ErrLogsStoreInternal, err)
			}
		}

		if closeErr := arrowingest.CloseAppenders(appenders, tables); closeErr != nil {
			return fmt.Errorf("Ingest: %w: %w", ErrLogsStoreInternal, closeErr)
		}
		if indexErr := prepared.catalogue.Write(ctx, conn); indexErr != nil {
			return fmt.Errorf("%w: %w", ingest.ErrIngestInternal, indexErr)
		}
		return nil
	})
	if txErr != nil {
		return ingest.Rejected{}, txErr
	}
	return rejected, nil
}

// IngestReport ingests a sealed batch and reports the records it could not
// write. A non-empty Rejected is not a failure: the batch landed, minus those
// rows. The caller must hold any required lock on the connection.
func IngestReport(ctx context.Context, conn driver.Conn, sealed redaction.RedactedLogs) (ingest.Rejected, error) {
	prepared, err := Prepare(ctx, sealed)
	if err != nil {
		return ingest.Rejected{}, err
	}
	return IngestPrepared(ctx, conn, prepared)
}
