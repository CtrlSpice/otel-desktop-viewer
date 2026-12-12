package ingest_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/ingest"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/storetest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestInTransaction_CancelDuringCommitDoesNotWedgeTheConnection verifies that
// commit closes the transaction after its work context is cancelled.
func TestInTransaction_CancelDuringCommitDoesNotWedgeTheConnection(t *testing.T) {
	t.Parallel()
	s, _ := storetest.New(t)

	err := s.WithConn(func(conn driver.Conn) error {
		ctx, cancel := context.WithCancel(context.Background())

		// Cancel after the work succeeds but before the deferred commit runs.
		txErr := ingest.InTransaction(ctx, conn, func() error {
			cancel()
			return nil
		})
		require.NoError(t, txErr, "a cancel after the work is done must not fail the commit")

		// A second transaction proves that the first one closed.
		return ingest.InTransaction(context.Background(), conn, func() error { return nil })
	})
	require.NoError(t, err, "the connection must still be usable")
}

// TestInTransaction_CancelledWorkStillClosesTheTransaction verifies that failed
// work rolls back after its context is cancelled.
func TestInTransaction_CancelledWorkStillClosesTheTransaction(t *testing.T) {
	t.Parallel()
	s, _ := storetest.New(t)

	sentinel := errors.New("work failed")

	err := s.WithConn(func(conn driver.Conn) error {
		ctx, cancel := context.WithCancel(context.Background())

		// Cancel while the transaction is open.
		txErr := ingest.InTransaction(ctx, conn, func() error {
			cancel()
			return sentinel
		})
		require.ErrorIs(t, txErr, sentinel)

		return ingest.InTransaction(context.Background(), conn, func() error { return nil })
	})
	require.NoError(t, err)
}

// TestInTransaction_RollbackDiscardsWrites verifies rollback visibility.
func TestInTransaction_RollbackDiscardsWrites(t *testing.T) {
	t.Parallel()
	s, ctx := storetest.New(t)

	sentinel := errors.New("boom")
	err := s.WithConn(func(conn driver.Conn) error {
		txErr := ingest.InTransaction(ctx, conn, func() error {
			exec := conn.(driver.ExecerContext)
			if _, e := exec.ExecContext(ctx,
				`insert into logs(id, body, attributes, resource, scope) values (uuid(), 'rolled back'::variant, '{}'::json::variant,
				struct_pack(id:=uuid(),attributes:='{}'::json::variant)::otel_resource,
				struct_pack(id:=uuid(),attributes:='{}'::json::variant)::otel_scope)`, nil); e != nil {
				return e
			}
			return sentinel
		})
		require.ErrorIs(t, txErr, sentinel)
		return nil
	})
	require.NoError(t, err)

	var n int
	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		return db.QueryRowContext(ctx, "select count(*) from logs").Scan(&n)
	}))
	assert.Zero(t, n, "a rolled-back write must leave nothing behind")
}

func TestInTransaction_PanicRollsBackAndPropagates(t *testing.T) {
	t.Parallel()
	s, ctx := storetest.New(t)

	var recovered any
	err := s.WithConn(func(conn driver.Conn) error {
		defer func() {
			recovered = recover()
		}()
		return ingest.InTransaction(ctx, conn, func() error {
			exec := conn.(driver.ExecerContext)
			if _, e := exec.ExecContext(ctx,
				`insert into logs(id, body, attributes, resource, scope) values (uuid(), 'panicked'::variant, '{}'::json::variant,
				struct_pack(id:=uuid(),attributes:='{}'::json::variant)::otel_resource,
				struct_pack(id:=uuid(),attributes:='{}'::json::variant)::otel_scope)`, nil); e != nil {
				return e
			}
			panic("boom")
		})
	})
	require.NoError(t, err)
	require.Equal(t, "boom", recovered)

	var n int
	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		return db.QueryRowContext(ctx, "select count(*) from logs").Scan(&n)
	}))
	assert.Zero(t, n, "a panicking transaction must roll back instead of committing")

	// Connection must remain usable with no open transaction left behind.
	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		return ingest.InTransaction(ctx, conn, func() error { return nil })
	}))
}

type failingCommitConn struct {
	driver.Conn
	exec      driver.ExecerContext
	commitErr error
}

func (c failingCommitConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if query == "commit" {
		return nil, c.commitErr
	}
	return c.exec.ExecContext(ctx, query, args)
}

func TestInTransaction_BeginAndCommitFaultsMarkNotRowFault(t *testing.T) {
	t.Parallel()
	s, ctx := storetest.New(t)

	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		exec := conn.(driver.ExecerContext)
		_, beginErr := exec.ExecContext(ctx, "begin transaction", nil)
		require.NoError(t, beginErr)
		defer func() {
			_, _ = exec.ExecContext(ctx, "rollback", nil)
		}()

		err := ingest.InTransaction(ctx, conn, func() error { return nil })
		require.ErrorIs(t, err, ingest.ErrIngestInternal)
		require.ErrorIs(t, err, ingest.ErrNotRowFault)
		return nil
	}))

	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		wrapped := failingCommitConn{
			Conn:      conn,
			exec:      conn.(driver.ExecerContext),
			commitErr: driver.ErrBadConn,
		}
		err := ingest.InTransaction(ctx, wrapped, func() error { return nil })
		require.ErrorIs(t, err, ingest.ErrIngestInternal)
		require.ErrorIs(t, err, ingest.ErrNotRowFault)
		require.ErrorIs(t, err, driver.ErrBadConn)
		return nil
	}))
}
