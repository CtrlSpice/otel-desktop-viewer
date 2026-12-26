package store

import (
	"database/sql"
	"database/sql/driver"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/ingest"
	"github.com/stretchr/testify/require"
)

func TestCommitNotificationSurvivesPartialIngestFailure(t *testing.T) {
	s, ctx, teardown := setupStore(t)
	defer teardown()
	require.NoError(t, s.WithDBWrite(func(db *sql.DB) error {
		_, err := db.Exec("create table commit_records (id integer check (id > 0))")
		return err
	}))
	insertValues := func(values ...int64) error {
		return s.WithConn(func(conn driver.Conn) error {
			return ingest.InTransaction(ctx, conn, func() error {
				for _, value := range values {
					_, err := conn.(driver.ExecerContext).ExecContext(ctx, "insert into commit_records values (?)", []driver.NamedValue{{Ordinal: 1, Value: value}})
					if err != nil {
						return err
					}
				}
				return nil
			})
		})
	}

	before, changed, _ := s.CommitSnapshot()

	// 1. A rolled-back transaction hitting check (id > 0) does not notify.
	require.Error(t, insertValues(1, 2, -1))
	afterRollback, _, _ := s.CommitSnapshot()
	require.Equal(t, before, afterRollback, "rolled-back transaction must not notify")
	select {
	case <-changed:
		t.Fatal("rolled-back transaction woke subscribers")
	default:
	}

	// 2. A committed transaction advances CommitSnapshot by +1 and wakes subscribers.
	require.NoError(t, insertValues(1, 2))
	after, changedAfterCommit, _ := s.CommitSnapshot()
	require.Equal(t, before+1, after, "only the committed transaction should notify")
	select {
	case <-changed:
	default:
		t.Fatal("committed transaction did not wake subscribers")
	}

	// 3. A subsequent rolled-back transaction does not notify and leaves count == 2.
	require.Error(t, insertValues(-1))
	afterSecondRollback, _, _ := s.CommitSnapshot()
	require.Equal(t, before+1, afterSecondRollback, "subsequent rolled-back transaction must not notify")
	select {
	case <-changedAfterCommit:
		t.Fatal("subsequent rolled-back transaction woke subscribers")
	default:
	}

	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		var count int
		err := db.QueryRow("select count(*) from commit_records").Scan(&count)
		require.Equal(t, 2, count)
		return err
	}))
}
