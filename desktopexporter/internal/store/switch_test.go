package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/logs"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.uber.org/zap"
)

func insertNamedLog(t *testing.T, s *Store, body string) {
	t.Helper()
	batch := plog.NewLogs()
	rec := batch.ResourceLogs().AppendEmpty().ScopeLogs().AppendEmpty().LogRecords().AppendEmpty()
	rec.Body().SetStr(body)
	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		_, ingestErr := logs.IngestReport(context.Background(), conn, redactiontest.SealLogs(t, batch))
		return ingestErr
	}))
}

func logBodies(t *testing.T, s *Store) []string {
	t.Helper()
	var bodies []string
	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		rows, err := db.QueryContext(context.Background(), `select body::varchar from logs order by body::varchar`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var b string
			if err := rows.Scan(&b); err != nil {
				return err
			}
			bodies = append(bodies, b)
		}
		return rows.Err()
	}))
	return bodies
}

func TestStoreCreateAndOpenDatabaseSwitchesCleanly(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	firstPath := filepath.Join(dir, "current.duckdb")
	secondPath := filepath.Join(dir, "incident.duckdb")

	s, err := NewStore(ctx, firstPath, zap.NewNop())
	require.NoError(t, err)
	defer s.Close()

	insertNamedLog(t, s, "first-session-log")
	revBefore, chBefore, closed := s.CommitSnapshot()
	require.False(t, closed)

	var remembered string
	require.NoError(t, s.CreateDatabase(ctx, secondPath, func() error {
		remembered = secondPath
		return nil
	}))
	assert.Equal(t, secondPath, remembered)
	assert.Equal(t, secondPath, s.DBPath())
	assert.Empty(t, logBodies(t, s), "new database starts empty")

	// Switching away checkpointed the first file so no stale WAL remains.
	_, walErr := os.Stat(firstPath + ".wal")
	assert.True(t, errors.Is(walErr, os.ErrNotExist), "switched-away database should be checkpointed")

	// Live-update observer woke up and advanced monotonically.
	select {
	case <-chBefore:
	default:
		t.Fatal("expected CommitSnapshot channel to wake on database switch")
	}
	revAfterCreate, _, closed := s.CommitSnapshot()
	require.False(t, closed)
	assert.Greater(t, revAfterCreate, revBefore)

	insertNamedLog(t, s, "second-session-log")
	assert.Equal(t, []string{"second-session-log"}, logBodies(t, s))

	// Switch back to the first session and confirm its telemetry survived.
	require.NoError(t, s.OpenDatabase(ctx, firstPath, func() error {
		remembered = firstPath
		return nil
	}))
	assert.Equal(t, firstPath, remembered)
	assert.Equal(t, []string{"first-session-log"}, logBodies(t, s))

	// Switch back to the second session and confirm its telemetry survived too.
	require.NoError(t, s.OpenDatabase(ctx, secondPath, nil))
	assert.Equal(t, []string{"second-session-log"}, logBodies(t, s))
}

func TestStoreSwitchRollsBackOnErrors(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	firstPath := filepath.Join(dir, "current.duckdb")

	s, err := NewStore(ctx, firstPath, zap.NewNop())
	require.NoError(t, err)
	defer s.Close()
	insertNamedLog(t, s, "keep-me")

	t.Run("create refuses existing file", func(t *testing.T) {
		err := s.CreateDatabase(ctx, firstPath, nil)
		require.ErrorIs(t, err, ErrDatabaseAlreadyExists)
		assert.Equal(t, []string{"keep-me"}, logBodies(t, s))
	})

	t.Run("open refuses missing file", func(t *testing.T) {
		err := s.OpenDatabase(ctx, filepath.Join(dir, "missing.duckdb"), nil)
		require.ErrorIs(t, err, ErrDatabaseNotFound)
		assert.Equal(t, []string{"keep-me"}, logBodies(t, s))
	})

	t.Run("open rolls back on corrupt file", func(t *testing.T) {
		corrupt := filepath.Join(dir, "corrupt.duckdb")
		require.NoError(t, os.WriteFile(corrupt, []byte("not a duckdb file"), 0600))

		err := s.OpenDatabase(ctx, corrupt, nil)
		require.Error(t, err)
		assert.Equal(t, firstPath, s.DBPath())
		assert.Equal(t, []string{"keep-me"}, logBodies(t, s))
	})

	t.Run("create rolls back and deletes destination when callback fails", func(t *testing.T) {
		target := filepath.Join(dir, "aborted.duckdb")
		sentinel := errors.New("persist selection failed")

		err := s.CreateDatabase(ctx, target, func() error { return sentinel })
		require.ErrorIs(t, err, sentinel)
		assert.Equal(t, firstPath, s.DBPath())
		assert.Equal(t, []string{"keep-me"}, logBodies(t, s))
		_, statErr := os.Stat(target)
		assert.True(t, errors.Is(statErr, os.ErrNotExist), "aborted destination should be cleaned up")
	})

	t.Run("create rejects pre-existing wal or tmp without removing them", func(t *testing.T) {
		for _, suffix := range []string{".wal", ".tmp"} {
			target := filepath.Join(dir, "orphan-"+suffix[1:]+".duckdb")
			sidecar := target + suffix
			require.NoError(t, os.WriteFile(sidecar, []byte("preexisting"), 0600))

			err := s.CreateDatabase(ctx, target, nil)
			require.ErrorIs(t, err, ErrDatabaseAlreadyExists)
			assert.Equal(t, firstPath, s.DBPath())
			data, readErr := os.ReadFile(sidecar)
			require.NoError(t, readErr, "pre-existing %s must not be deleted", suffix)
			assert.Equal(t, "preexisting", string(data))
		}
	})

	t.Run("create does not unlink file created during checkpoint", func(t *testing.T) {
		target := filepath.Join(dir, "raced-checkpoint.duckdb")
		beforeCreateOpenHook = func() {
			_ = os.WriteFile(target, []byte("external-owner"), 0600)
		}
		t.Cleanup(func() { beforeCreateOpenHook = nil })

		err := s.CreateDatabase(ctx, target, nil)
		require.ErrorIs(t, err, ErrDatabaseAlreadyExists)
		assert.Equal(t, firstPath, s.DBPath())
		data, readErr := os.ReadFile(target)
		require.NoError(t, readErr, "externally created file must not be unlinked")
		assert.Equal(t, "external-owner", string(data))
	})

	t.Run("create does not unlink corrupt or locked file created right before connector", func(t *testing.T) {
		target := filepath.Join(dir, "raced-connector.duckdb")
		beforeCreateConnectorHook = func() {
			_ = os.WriteFile(target, []byte("not-our-duckdb-file"), 0600)
		}
		t.Cleanup(func() { beforeCreateConnectorHook = nil })

		err := s.CreateDatabase(ctx, target, nil)
		require.Error(t, err)
		assert.Equal(t, firstPath, s.DBPath())
		data, readErr := os.ReadFile(target)
		require.NoError(t, readErr, "file not created by openDatabaseHandles must not be unlinked")
		assert.Equal(t, "not-our-duckdb-file", string(data))
	})

	t.Run("create does not adopt or delete valid competing duckdb capture raced before publish", func(t *testing.T) {
		createValidCompetingCapture := func(path, body string) {
			t.Helper()
			competing, err := NewStore(ctx, path, zap.NewNop())
			require.NoError(t, err)
			insertNamedLog(t, competing, body)
			require.NoError(t, competing.Close())
		}

		// S1: onActivated succeeds -> must still reject with ErrDatabaseAlreadyExists and leave competing rows intact.
		targetAdopt := filepath.Join(dir, "raced-valid-adopt.duckdb")
		beforeCreateConnectorHook = func() {
			createValidCompetingCapture(targetAdopt, "competing-capture-s1")
		}
		t.Cleanup(func() { beforeCreateConnectorHook = nil })

		err := s.CreateDatabase(ctx, targetAdopt, func() error {
			t.Fatal("onActivated must not run when competing capture already exists")
			return nil
		})
		require.ErrorIs(t, err, ErrDatabaseAlreadyExists)
		assert.Equal(t, firstPath, s.DBPath())

		reopened, openErr := NewStore(ctx, targetAdopt, zap.NewNop())
		require.NoError(t, openErr)
		assert.Equal(t, []string{"competing-capture-s1"}, logBodies(t, reopened))
		require.NoError(t, reopened.Close())

		// S2: onActivated returns an error -> must still reject with ErrDatabaseAlreadyExists and leave competing file intact.
		targetDelete := filepath.Join(dir, "raced-valid-delete.duckdb")
		beforeCreateConnectorHook = func() {
			createValidCompetingCapture(targetDelete, "competing-capture-s2")
		}

		err = s.CreateDatabase(ctx, targetDelete, func() error {
			return errors.New("persist selection failed")
		})
		require.ErrorIs(t, err, ErrDatabaseAlreadyExists)
		assert.Equal(t, firstPath, s.DBPath())

		reopened2, openErr2 := NewStore(ctx, targetDelete, zap.NewNop())
		require.NoError(t, openErr2)
		assert.Equal(t, []string{"competing-capture-s2"}, logBodies(t, reopened2))
		require.NoError(t, reopened2.Close())

		matches, globErr := filepath.Glob(filepath.Join(dir, ".create-*"))
		require.NoError(t, globErr)
		assert.Empty(t, matches, "staging directories should be cleaned up")
	})
}

func TestStoreSchemaCompatibilityConcurrentWithSwitches(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	firstPath := filepath.Join(dir, "first.duckdb")
	secondPath := filepath.Join(dir, "second.duckdb")

	s, err := NewStore(ctx, firstPath, zap.NewNop())
	require.NoError(t, err)
	defer s.Close()
	require.NoError(t, s.CreateDatabase(ctx, secondPath, nil))

	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				_ = s.SchemaCompatibility()
			}
		}
	}()

	for i := 0; i < 6; i++ {
		target := firstPath
		if i%2 == 1 {
			target = secondPath
		}
		require.NoError(t, s.OpenDatabase(ctx, target, nil))
	}
	close(stop)
	wg.Wait()
	assert.Equal(t, SchemaOK, s.SchemaCompatibility())
}

func TestStoreSwitchUnsupportedInMemory(t *testing.T) {
	ctx := context.Background()
	s, err := NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	defer s.Close()

	err = s.CreateDatabase(ctx, filepath.Join(t.TempDir(), "x.duckdb"), nil)
	require.ErrorIs(t, err, ErrDatabaseSwitchUnsupported)
}

func readMemoryLimitSetting(t *testing.T, s *Store) string {
	t.Helper()
	var limit string
	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		return db.QueryRowContext(context.Background(), "select current_setting('memory_limit')::varchar").Scan(&limit)
	}))
	return limit
}

func TestStoreMemoryCapAndSwitchPreservation(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	firstPath := filepath.Join(dir, "first.duckdb")
	secondPath := filepath.Join(dir, "second.duckdb")

	const capBytes = 256 << 20 // 256 MiB
	s, err := NewStore(ctx, firstPath, zap.NewNop(), WithMemoryCap(capBytes))
	require.NoError(t, err)
	defer s.Close()

	assert.Equal(t, int64(capBytes), s.MemoryCap())
	assert.Equal(t, "256.0 MiB", readMemoryLimitSetting(t, s))

	require.NoError(t, s.CreateDatabase(ctx, secondPath, nil))
	assert.Equal(t, "256.0 MiB", readMemoryLimitSetting(t, s))

	require.NoError(t, s.OpenDatabase(ctx, firstPath, nil))
	assert.Equal(t, "256.0 MiB", readMemoryLimitSetting(t, s))

	corruptPath := filepath.Join(dir, "corrupt.duckdb")
	require.NoError(t, os.WriteFile(corruptPath, []byte("not-a-duckdb"), 0o600))
	require.Error(t, s.OpenDatabase(ctx, corruptPath, nil))
	assert.Equal(t, firstPath, s.DBPath())
	assert.Equal(t, "256.0 MiB", readMemoryLimitSetting(t, s))

	// Omitting a positive cap leaves memory_limit unset for internal test stores.
	defaultStore, err := NewStore(ctx, "", zap.NewNop(), WithMemoryCap(0))
	require.NoError(t, err)
	defer defaultStore.Close()
	assert.Equal(t, int64(0), defaultStore.MemoryCap())
	defaultLimit := readMemoryLimitSetting(t, defaultStore)
	assert.NotEmpty(t, defaultLimit)
	assert.NotEqual(t, "256.0 MiB", defaultLimit)

	// Paths containing '#' fall back to initConn without DSN query parsing and still apply memory_limit.
	hashPath := filepath.Join(dir, "session#1.duckdb")
	hashStore, err := NewStore(ctx, hashPath, zap.NewNop(), WithMemoryCap(capBytes))
	require.NoError(t, err)
	assert.Equal(t, "256.0 MiB", readMemoryLimitSetting(t, hashStore))
	insertNamedLog(t, hashStore, "hash-path-log")
	require.NoError(t, hashStore.Close())

	reopenedHashStore, err := NewStore(ctx, hashPath, zap.NewNop(), WithMemoryCap(capBytes))
	require.NoError(t, err)
	defer reopenedHashStore.Close()
	assert.Equal(t, "256.0 MiB", readMemoryLimitSetting(t, reopenedHashStore))
	assert.Equal(t, []string{"hash-path-log"}, logBodies(t, reopenedHashStore))
}

func TestOpenDatabaseHardLinkedAliasUpdatesPathAndPersistedSelection(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	primary := filepath.Join(dir, "primary.duckdb")
	alias := filepath.Join(dir, "alias.duckdb")

	s, err := NewStore(ctx, primary, zap.NewNop())
	require.NoError(t, err)
	defer s.Close()

	insertNamedLog(t, s, "shared-log")
	require.NoError(t, s.WithDBWrite(func(db *sql.DB) error {
		_, execErr := db.ExecContext(ctx, "checkpoint")
		return execErr
	}))
	require.NoError(t, os.Link(primary, alias))

	activated := ""
	require.NoError(t, s.OpenDatabase(ctx, alias, func() error {
		activated = filepath.Base(alias)
		return nil
	}))
	assert.Equal(t, "alias.duckdb", activated)
	assert.Equal(t, alias, s.DBPath())
	assert.Equal(t, []string{"shared-log"}, logBodies(t, s))

	require.NoError(t, s.OpenDatabase(ctx, primary, func() error {
		activated = filepath.Base(primary)
		return nil
	}))
	assert.Equal(t, "primary.duckdb", activated)
	assert.Equal(t, primary, s.DBPath())
	assert.Equal(t, []string{"shared-log"}, logBodies(t, s))
}
