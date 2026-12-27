package logs_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/ingest"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/logs"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/search"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/storetest"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/duckdb/duckdb-go/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
)

func TestLogTimestampsRoundTripAndSearchAcrossUint64Range(t *testing.T) {
	t.Parallel()
	s, ctx := storetest.New(t)
	values := []uint64{0, 1<<63 - 1, 1 << 63, ^uint64(0)}

	data := plog.NewLogs()
	logsSlice := data.ResourceLogs().AppendEmpty().ScopeLogs().AppendEmpty().LogRecords()
	for i, timestamp := range values {
		record := logsSlice.AppendEmpty()
		record.SetTimestamp(pcommon.Timestamp(timestamp))
		record.SetObservedTimestamp(pcommon.Timestamp(timestamp))
		record.Body().SetStr(fmt.Sprintf("boundary-%d", i))
	}
	fallback := logsSlice.AppendEmpty()
	fallback.SetTimestamp(0)
	fallback.SetObservedTimestamp(pcommon.Timestamp(^uint64(0)))
	fallback.Body().SetStr("fallback")

	sealed := redactiontest.SealLogs(t, data)
	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		_, err := logs.IngestReport(ctx, conn, sealed)
		return err
	}))
	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		rows, err := db.QueryContext(ctx, `select timestamp, observed_timestamp from logs order by timestamp, observed_timestamp`)
		if err != nil {
			return err
		}
		defer rows.Close()
		got := make(map[[2]uint64]bool)
		for rows.Next() {
			var timestamp, observed uint64
			require.NoError(t, rows.Scan(&timestamp, &observed))
			got[[2]uint64{timestamp, observed}] = true
		}
		require.NoError(t, rows.Err())
		for _, want := range values {
			require.True(t, got[[2]uint64{want, want}])
		}
		require.True(t, got[[2]uint64{0, ^uint64(0)}])
		return nil
	}))

	query := &search.QueryNode{Type: "condition", Query: &search.Query{
		Field:         &search.FieldDefinition{Name: "timestamp", SearchScope: "field"},
		FieldOperator: "=",
		Value:         "18446744073709551615",
	}}
	searchLogSummaries := func(query *search.QueryNode) []logSummaryJSON {
		raw, err := storetest.Read(s, func(db *sql.DB) (json.RawMessage, error) {
			if query == nil {
				return logs.Search(ctx, db, store.BoundedTimeRange(uint64(0), ^uint64(0)), nil)
			}
			return logs.Search(ctx, db, store.BoundedTimeRange(uint64(0), ^uint64(0)), query)
		})
		require.NoError(t, err)
		var got []logSummaryJSON
		require.NoError(t, json.Unmarshal(raw, &got))
		return got
	}
	require.Len(t, searchLogSummaries(query), 1)
	query = &search.QueryNode{Type: "condition", Query: &search.Query{
		Field:         &search.FieldDefinition{Name: "timestamp", SearchScope: "field"},
		FieldOperator: "IN",
		Value:         `["9223372036854775808","18446744073709551615"]`,
	}}
	require.Len(t, searchLogSummaries(query), 2)

	all := searchLogSummaries(nil)
	require.Equal(t, "18446744073709551615", all[0].Timestamp)
	require.Equal(t, "18446744073709551615", all[1].Timestamp)
}

func TestArrowPreservesReceivedFloatBitsAcrossSharedContexts(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "float-bits.duckdb")
	s, err := store.NewStore(ctx, path, nil)
	require.NoError(t, err)
	defer func() { _ = s.Close() }()
	data := plog.NewLogs()
	bits := []uint64{0x7ff8000000000042, 0xfff8000000000013, 0x8000000000000000}
	for i, bit := range bits {
		r := data.ResourceLogs().AppendEmpty()
		r.Resource().Attributes().PutDouble("bits", math.Float64frombits(bit))
		sc := r.ScopeLogs().AppendEmpty()
		sc.Scope().Attributes().PutDouble("bits", math.Float64frombits(bit))
		log := sc.LogRecords().AppendEmpty()
		log.SetTimestamp(pcommon.Timestamp(i + 1))
		log.Body().SetDouble(math.Float64frombits(bit))
		log.Attributes().PutDouble("bits", math.Float64frombits(bit))
	}
	sealed := redactiontest.SealLogs(t, data)
	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		_, err := logs.IngestReport(ctx, conn, sealed)
		return err
	}))
	verify := func() {
		require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
			for i, bit := range bits {
				var body, attr, resource, scope float64
				err := db.QueryRow(`select body::double,attributes['bits']::double,resource.attributes['bits']::double,scope.attributes['bits']::double from logs where timestamp=?`, i+1).Scan(&body, &attr, &resource, &scope)
				if err != nil {
					return err
				}
				for _, value := range []float64{body, attr, resource, scope} {
					require.Equal(t, bit, math.Float64bits(value))
				}
			}
			return nil
		}))
	}
	verify()
	require.NoError(t, s.Close())
	s, err = store.NewStore(ctx, path, nil)
	require.NoError(t, err)
	verify()
}

func TestIngestReport_BeginFaultDoesNotBlameValidRows(t *testing.T) {
	t.Parallel()
	s, ctx := storetest.New(t)

	batch := plog.NewLogs()
	recs := batch.ResourceLogs().AppendEmpty().ScopeLogs().AppendEmpty().LogRecords()
	recs.AppendEmpty().Body().SetStr("log-one")
	recs.AppendEmpty().Body().SetStr("log-two")

	sealed := redactiontest.SealLogs(t, batch)
	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		exec := conn.(driver.ExecerContext)
		_, beginErr := exec.ExecContext(ctx, "begin transaction", nil)
		require.NoError(t, beginErr)
		defer func() {
			_, _ = exec.ExecContext(ctx, "rollback", nil)
		}()

		rep, ingestErr := logs.IngestReport(ctx, conn, sealed)
		require.Error(t, ingestErr)
		require.ErrorIs(t, ingestErr, ingest.ErrIngestInternal)
		assert.Zero(t, rep.Count(), "transaction begin fault must not blame valid rows")
		return nil
	}))

	assert.Zero(t, storetest.CountRows(t, s, ctx, "select count(*) from logs"))
}

type failingCommitLogConn struct {
	*duckdb.Conn
	commitErr error
}

func (c failingCommitLogConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if query == "commit" {
		return nil, c.commitErr
	}
	return c.Conn.ExecContext(ctx, query, args)
}

func TestIngestReport_CommitFaultDoesNotBlameValidRows(t *testing.T) {
	t.Parallel()
	s, ctx := storetest.New(t)

	batch := plog.NewLogs()
	recs := batch.ResourceLogs().AppendEmpty().ScopeLogs().AppendEmpty().LogRecords()
	recs.AppendEmpty().Body().SetStr("log-one")
	recs.AppendEmpty().Body().SetStr("log-two")

	sealed := redactiontest.SealLogs(t, batch)
	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		dconn, ok := conn.(*duckdb.Conn)
		require.True(t, ok)
		wrapped := failingCommitLogConn{
			Conn:      dconn,
			commitErr: driver.ErrBadConn,
		}
		rep, ingestErr := logs.IngestReport(ctx, wrapped, sealed)
		require.Error(t, ingestErr)
		require.ErrorIs(t, ingestErr, ingest.ErrIngestInternal)
		require.ErrorIs(t, ingestErr, driver.ErrBadConn)
		assert.Zero(t, rep.Count(), "transaction commit fault must not blame valid rows")
		return nil
	}))

	assert.Zero(t, storetest.CountRows(t, s, ctx, "select count(*) from logs"))
}

func TestIngestReportRejectsUnsealedLogs(t *testing.T) {
	t.Parallel()
	s, ctx := storetest.New(t)

	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()
	repCanceled, err := logs.IngestReport(canceledCtx, nil, redaction.RedactedLogs{})
	require.ErrorIs(t, err, redaction.ErrUnsealedPayload)
	assert.Zero(t, repCanceled.Count())

	var rep ingest.Rejected
	err = s.WithConn(func(conn driver.Conn) error {
		var iErr error
		rep, iErr = logs.IngestReport(ctx, conn, redaction.RedactedLogs{})
		return iErr
	})
	require.ErrorIs(t, err, redaction.ErrUnsealedPayload)
	assert.Zero(t, rep.Count())
	assert.Zero(t, storetest.CountRows(t, s, ctx, "select count(*) from logs"))
}

func TestIngestPreparedRejectsUnsealedAndDoubleConsume(t *testing.T) {
	t.Parallel()
	s, ctx := storetest.New(t)

	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		repNil, err := logs.IngestPrepared(ctx, conn, nil)
		require.ErrorIs(t, err, redaction.ErrUnsealedPayload)
		assert.Zero(t, repNil.Count())

		repZero, err := logs.IngestPrepared(ctx, conn, &logs.PreparedBatch{})
		require.ErrorIs(t, err, redaction.ErrUnsealedPayload)
		assert.Zero(t, repZero.Count())
		return nil
	}))

	batch := plog.NewLogs()
	batch.ResourceLogs().AppendEmpty().ScopeLogs().AppendEmpty().LogRecords().AppendEmpty().Body().SetStr("once")
	prepared, err := logs.Prepare(ctx, redactiontest.SealLogs(t, batch))
	require.NoError(t, err)

	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		rep, ingestErr := logs.IngestPrepared(ctx, conn, prepared)
		require.NoError(t, ingestErr)
		assert.Zero(t, rep.Count())

		repAgain, againErr := logs.IngestPrepared(ctx, conn, prepared)
		require.ErrorIs(t, againErr, logs.ErrLogsStoreInternal)
		assert.Zero(t, repAgain.Count())
		return nil
	}))

	assert.Equal(t, 1, storetest.CountRows(t, s, ctx, "select count(*) from logs"))
}

func TestPrepareAndIngestPreparedIsolatesInvalidUTF8WithoutBisecting(t *testing.T) {
	t.Parallel()
	s, ctx := storetest.New(t)

	batch := plog.NewLogs()
	recs := batch.ResourceLogs().AppendEmpty().ScopeLogs().AppendEmpty().LogRecords()
	validFirst := recs.AppendEmpty()
	validFirst.Body().SetStr("valid-first")
	badSeverity := recs.AppendEmpty()
	badSeverity.SetSeverityText(string([]byte{0xff, 0xfe}))
	badSeverity.Body().SetStr("bad-severity")
	badEvent := recs.AppendEmpty()
	badEvent.SetEventName(string([]byte{0xc3, 0x28}))
	badEvent.Body().SetStr("bad-event")
	badBody := recs.AppendEmpty()
	badBody.Body().SetStr(string([]byte{0x80}))
	badAttr := recs.AppendEmpty()
	badAttr.Body().SetStr("bad-attr")
	badAttr.Attributes().PutStr("k", string([]byte{0xff}))
	validLast := recs.AppendEmpty()
	validLast.Body().SetStr("valid-last")

	prepared, err := logs.Prepare(ctx, redactiontest.SealLogs(t, batch))
	require.NoError(t, err)

	var rep ingest.Rejected
	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		var ingestErr error
		rep, ingestErr = logs.IngestPrepared(ctx, conn, prepared)
		return ingestErr
	}))

	require.Equal(t, 4, rep.Count())
	require.Equal(t, 1, rep.Items[0].Ordinal)
	require.ErrorIs(t, rep.Items[0].Reason, ingest.ErrInvalidUTF8)
	require.Equal(t, 2, rep.Items[1].Ordinal)
	require.ErrorIs(t, rep.Items[1].Reason, ingest.ErrInvalidUTF8)
	require.Equal(t, 3, rep.Items[2].Ordinal)
	require.ErrorIs(t, rep.Items[2].Reason, ingest.ErrInvalidUTF8)
	require.ErrorIs(t, rep.Items[2].Reason, logs.ErrLogsStoreInternal)
	require.Equal(t, 4, rep.Items[3].Ordinal)
	require.ErrorIs(t, rep.Items[3].Reason, ingest.ErrInvalidUTF8)
	assert.Equal(t, 2, storetest.CountRows(t, s, ctx, "select count(*) from logs"))
}

func TestPrepareRejectsInvalidResourceAndScopeOrdinals(t *testing.T) {
	t.Parallel()
	s, ctx := storetest.New(t)

	batch := plog.NewLogs()
	badRes := batch.ResourceLogs().AppendEmpty()
	badRes.SetSchemaUrl(string([]byte{0xff}))
	badRes.ScopeLogs().AppendEmpty().LogRecords().AppendEmpty().Body().SetStr("ord-0")
	badRes.ScopeLogs().AppendEmpty().LogRecords().AppendEmpty().Body().SetStr("ord-1")

	goodRes := batch.ResourceLogs().AppendEmpty()
	badScope := goodRes.ScopeLogs().AppendEmpty()
	badScope.Scope().SetName(string([]byte{0xfe}))
	badScope.LogRecords().AppendEmpty().Body().SetStr("ord-2")
	goodScope := goodRes.ScopeLogs().AppendEmpty()
	goodScope.LogRecords().AppendEmpty().Body().SetStr("ord-3")

	prepared, err := logs.Prepare(ctx, redactiontest.SealLogs(t, batch))
	require.NoError(t, err)

	var rep ingest.Rejected
	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		var ingestErr error
		rep, ingestErr = logs.IngestPrepared(ctx, conn, prepared)
		return ingestErr
	}))

	require.Equal(t, 3, rep.Count())
	assert.Equal(t, 0, rep.Items[0].Ordinal)
	assert.Equal(t, 1, rep.Items[1].Ordinal)
	assert.Equal(t, 2, rep.Items[2].Ordinal)
	for _, item := range rep.Items {
		require.ErrorIs(t, item.Reason, ingest.ErrInvalidUTF8)
	}
	assert.Equal(t, 1, storetest.CountRows(t, s, ctx, "select count(*) from logs"))
}
