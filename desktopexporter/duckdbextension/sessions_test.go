package duckdbextension

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/server"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/logs"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/settings"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/component/componenttest"
	"go.opentelemetry.io/collector/extension/extensiontest"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

func startManagedExtension(t *testing.T, managedDir string) *DuckDBExtension {
	t.Helper()
	ctx := context.Background()
	factory := NewFactory()
	cfg := factory.CreateDefaultConfig().(*Config)
	cfg.Endpoint = "127.0.0.1:0"
	cfg.ManagedDir = managedDir
	cfg.DbMaxSize = "0"

	comp, err := factory.Create(ctx, extensiontest.NewNopSettings(Type), cfg)
	require.NoError(t, err)
	ext := comp.(*DuckDBExtension)
	require.NoError(t, ext.Start(ctx, componenttest.NewNopHost()))
	return ext
}

func ingestTestLog(t *testing.T, s *store.Store, body string) {
	t.Helper()
	batch := plog.NewLogs()
	rec := batch.ResourceLogs().AppendEmpty().ScopeLogs().AppendEmpty().LogRecords().AppendEmpty()
	rec.Body().SetStr(body)
	sealed := redactiontest.SealLogs(t, batch)
	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		_, err := logs.IngestReport(context.Background(), conn, sealed)
		return err
	}))
}

func readTestLogBodies(t *testing.T, s *store.Store) []string {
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

func TestManagedSessionsPersistAcrossTwoLaunchesAndSwitches(t *testing.T) {
	ctx := context.Background()
	managedDir := filepath.Join(t.TempDir(), "app-data")

	// Launch 1: creates current.duckdb automatically, ingests telemetry,
	// creates a second named session, ingests separate telemetry, then stops.
	ext1 := startManagedExtension(t, managedDir)
	list, err := ext1.Databases().ListDatabases(ctx)
	require.NoError(t, err)
	assert.True(t, list.Managed)
	assert.Equal(t, "current.duckdb", list.Active)
	require.Len(t, list.Databases, 1)
	assert.True(t, list.Databases[0].Active)

	ingestTestLog(t, ext1.Store(), "first-launch-current")

	// Create a new session without needing to type ".duckdb".
	list, err = ext1.Databases().NewDatabase(ctx, "checkout-incident")
	require.NoError(t, err)
	assert.Equal(t, "checkout-incident.duckdb", list.Active)
	require.Len(t, list.Databases, 2)
	assert.Empty(t, readTestLogBodies(t, ext1.Store()))

	ingestTestLog(t, ext1.Store(), "incident-evidence")
	require.NoError(t, ext1.Shutdown(ctx))

	// Launch 2: automatically reopens the last active session ("checkout-incident.duckdb")
	// and preserves both sessions cleanly.
	ext2 := startManagedExtension(t, managedDir)
	defer func() { require.NoError(t, ext2.Shutdown(ctx)) }()

	list, err = ext2.Databases().ListDatabases(ctx)
	require.NoError(t, err)
	assert.Equal(t, "checkout-incident.duckdb", list.Active)
	assert.Equal(t, []string{"incident-evidence"}, readTestLogBodies(t, ext2.Store()))

	// Switch back to current.duckdb and verify its data survived.
	list, err = ext2.Databases().OpenDatabase(ctx, "current.duckdb")
	require.NoError(t, err)
	assert.Equal(t, "current.duckdb", list.Active)
	assert.Equal(t, []string{"first-launch-current"}, readTestLogBodies(t, ext2.Store()))
}

func TestManagedSessionsRejectInvalidNamesAndMissingSelection(t *testing.T) {
	ctx := context.Background()
	managedDir := filepath.Join(t.TempDir(), "app-data")

	ext := startManagedExtension(t, managedDir)
	for _, bad := range []string{
		"",
		"   ",
		"../escape.duckdb",
		"sub/dir.duckdb",
		".hidden.duckdb",
		"a?b=1.duckdb",
		".duckdb",
		"cpu-100%",
		"cpu-100%.duckdb",
		"line\nbreak.duckdb",
		"tab\tname.duckdb",
		"cr\rname.duckdb",
		"del\x7fname.duckdb",
		"null\x00byte.duckdb",
		"colon:name.duckdb",
		"star*name.duckdb",
		`quote"name.duckdb`,
		"lt<name.duckdb",
		"gt>name.duckdb",
		"pipe|name.duckdb",
		"trailing-dot..duckdb",
		"trailing-space .duckdb",
		strings.Repeat("a", 194) + ".duckdb",
	} {
		_, err := ext.Databases().NewDatabase(ctx, bad)
		require.ErrorIs(t, err, server.ErrInvalidDatabaseName, "expected invalid name for %q", bad)
	}
	for _, bad := range []string{"../escape.duckdb", "cpu-100%.duckdb", "a\nb.duckdb", "a:b.duckdb", "foo..duckdb"} {
		_, err := ext.Databases().OpenDatabase(ctx, bad)
		require.ErrorIs(t, err, server.ErrInvalidDatabaseName, "expected invalid name on open for %q", bad)
	}

	_, err := ext.Databases().NewDatabase(ctx, "current")
	require.ErrorIs(t, err, store.ErrDatabaseAlreadyExists)

	// Case-insensitive collision must also return ErrDatabaseAlreadyExists.
	_, err = ext.Databases().NewDatabase(ctx, "CURRENT")
	require.ErrorIs(t, err, store.ErrDatabaseAlreadyExists)
	_, err = ext.Databases().NewDatabase(ctx, "Current.duckdb")
	require.ErrorIs(t, err, store.ErrDatabaseAlreadyExists)

	// Opening with different casing resolves to the canonical on-disk filename
	// and keeps Active synchronized across GET /api/databases and settings/active-database.
	list, err := ext.Databases().OpenDatabase(ctx, "CURRENT.duckdb")
	require.NoError(t, err)
	assert.Equal(t, "current.duckdb", list.Active)
	require.Len(t, list.Databases, 1)
	assert.True(t, list.Databases[0].Active)
	assert.Equal(t, "current.duckdb", list.Databases[0].Name)
	selectedBytes, err := os.ReadFile(filepath.Join(managedDir, settingsFolder, activeFile))
	require.NoError(t, err)
	assert.Equal(t, "current.duckdb", string(selectedBytes))

	_, err = ext.Databases().OpenDatabase(ctx, "nonexistent.duckdb")
	require.ErrorIs(t, err, store.ErrDatabaseNotFound)
	require.NoError(t, ext.Shutdown(ctx))

	// If the remembered file disappears externally, refuse to silently create
	// an empty file so the user notices immediately.
	require.NoError(t, os.Remove(filepath.Join(managedDir, "current.duckdb")))

	factory := NewFactory()
	cfg := factory.CreateDefaultConfig().(*Config)
	cfg.Endpoint = "127.0.0.1:0"
	cfg.ManagedDir = managedDir
	cfg.DbMaxSize = "0"
	comp, err := factory.Create(ctx, extensiontest.NewNopSettings(Type), cfg)
	require.NoError(t, err)
	err = comp.Start(ctx, componenttest.NewNopHost())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "missing")
}

func TestManagedSessionsCorruptSelectionRemediation(t *testing.T) {
	ctx := context.Background()
	managedDir := filepath.Join(t.TempDir(), "app-data")
	settingsDir, err := ensureManagedDirs(managedDir)
	require.NoError(t, err)

	// Empty (e.g. post-crash 0-byte) active-database gives an actionable hint.
	selectionPath := filepath.Join(settingsDir, activeFile)
	require.NoError(t, os.WriteFile(selectionPath, nil, 0600))

	factory := NewFactory()
	cfg := factory.CreateDefaultConfig().(*Config)
	cfg.Endpoint = "127.0.0.1:0"
	cfg.ManagedDir = managedDir
	cfg.DbMaxSize = "0"
	comp, err := factory.Create(ctx, extensiontest.NewNopSettings(Type), cfg)
	require.NoError(t, err)
	err = comp.Start(ctx, componenttest.NewNopHost())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "empty or corrupted")
	assert.Contains(t, err.Error(), selectionPath)
	assert.Contains(t, err.Error(), defaultSessionName)
}

func TestManagedSessionsRelativeManagedDirAndSubsecondSort(t *testing.T) {
	ctx := context.Background()
	parent := t.TempDir()
	origWD, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(parent))
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	ext := startManagedExtension(t, "relative-sessions")
	defer func() { require.NoError(t, ext.Shutdown(ctx)) }()

	// Switching must work even when ManagedDir was configured as a relative path.
	_, err = ext.Databases().NewDatabase(ctx, "alpha")
	require.NoError(t, err)
	_, err = ext.Databases().NewDatabase(ctx, "zeta")
	require.NoError(t, err)
	_, err = ext.Databases().OpenDatabase(ctx, "current.duckdb")
	require.NoError(t, err)

	// Give alpha and zeta timestamps within the same second, with zeta strictly newer.
	base := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	alphaPath := filepath.Join(parent, "relative-sessions", "alpha.duckdb")
	zetaPath := filepath.Join(parent, "relative-sessions", "zeta.duckdb")
	require.NoError(t, os.Chtimes(alphaPath, base.Add(100*time.Millisecond), base.Add(100*time.Millisecond)))
	require.NoError(t, os.Chtimes(zetaPath, base.Add(900*time.Millisecond), base.Add(900*time.Millisecond)))

	list, err := ext.Databases().ListDatabases(ctx)
	require.NoError(t, err)
	require.Len(t, list.Databases, 3)
	assert.Equal(t, "current.duckdb", list.Databases[0].Name, "active database sorts first")
	// On filesystems with sub-second mtime resolution, zeta precedes alpha despite
	// having the same RFC3339 whole-second string.
	alphaInfo, err := os.Stat(alphaPath)
	require.NoError(t, err)
	zetaInfo, err := os.Stat(zetaPath)
	require.NoError(t, err)
	if zetaInfo.ModTime().After(alphaInfo.ModTime()) {
		assert.Equal(t, "zeta.duckdb", list.Databases[1].Name)
		assert.Equal(t, "alpha.duckdb", list.Databases[2].Name)
	}
}

func TestExternalDBModeIsIndependentOfManagedSessions(t *testing.T) {
	ctx := context.Background()
	externalPath := filepath.Join(t.TempDir(), "external.duckdb")

	factory := NewFactory()
	cfg := factory.CreateDefaultConfig().(*Config)
	cfg.Endpoint = "127.0.0.1:0"
	cfg.Db = externalPath
	cfg.DbMaxSize = "0"

	comp, err := factory.Create(ctx, extensiontest.NewNopSettings(Type), cfg)
	require.NoError(t, err)
	ext := comp.(*DuckDBExtension)
	require.NoError(t, ext.Start(ctx, componenttest.NewNopHost()))
	defer func() { require.NoError(t, ext.Shutdown(ctx)) }()

	list, err := ext.Databases().ListDatabases(ctx)
	require.NoError(t, err)
	assert.False(t, list.Managed)
	assert.Equal(t, "external.duckdb", list.Active)
	assert.Empty(t, list.Databases)

	_, err = ext.Databases().NewDatabase(ctx, "other")
	require.ErrorIs(t, err, store.ErrDatabaseSwitchUnsupported)
}

func TestConfigRejectsBothDbAndManagedDir(t *testing.T) {
	cfg := Config{Endpoint: "localhost:8000", Db: "/tmp/a.duckdb", ManagedDir: "/tmp/managed"}
	err := cfg.Validate()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "cannot both be configured")
}

func TestBuildSettingsManagerIsolation(t *testing.T) {
	ctx := context.Background()
	managedDir := filepath.Join(t.TempDir(), "app-data")
	ext := startManagedExtension(t, managedDir)
	defer func() { require.NoError(t, ext.Shutdown(ctx)) }()

	mgr, err := buildSettingsManager(ext.cfg, managedDir)
	require.NoError(t, err)
	require.NotNil(t, mgr)
	snap, err := mgr.Get(ctx)
	require.NoError(t, err)
	assert.Equal(t, "127.0.0.1", snap.Effective.Host)
	assert.Equal(t, "0", snap.Effective.DBMaxSize)
	assert.Equal(t, settings.DefaultDBMaxMemory(), snap.Effective.DBMaxMemory)
	assert.Equal(t, settings.DefaultDBMaxMemoryBytes(), ext.Store().MemoryCap())

	port := 8081
	snap, err = mgr.Update(ctx, settings.FileValues{BrowserPort: &port})
	require.NoError(t, err)
	assert.Contains(t, snap.RestartRequiredFields, "browserPort")

	// External DB mode without an explicit settings_file does not touch host user settings.
	externalCfg := &Config{Endpoint: "127.0.0.1:0", Db: filepath.Join(t.TempDir(), "external.duckdb")}
	externalMgr, err := buildSettingsManager(externalCfg, "")
	require.NoError(t, err)
	assert.Nil(t, externalMgr)
}

func TestExtensionAppliesAndPreservesDbMaxMemory(t *testing.T) {
	ctx := context.Background()
	managedDir := filepath.Join(t.TempDir(), "app-data")

	factory := NewFactory()
	cfg := factory.CreateDefaultConfig().(*Config)
	cfg.Endpoint = "127.0.0.1:0"
	cfg.ManagedDir = managedDir
	cfg.DbMaxSize = "0"
	cfg.DbMaxMemory = "256MB"

	comp, err := factory.Create(ctx, extensiontest.NewNopSettings(Type), cfg)
	require.NoError(t, err)
	ext := comp.(*DuckDBExtension)
	require.NoError(t, ext.Start(ctx, componenttest.NewNopHost()))
	defer func() { require.NoError(t, ext.Shutdown(ctx)) }()

	readLimit := func() string {
		var limit string
		require.NoError(t, ext.Store().WithDBRead(func(db *sql.DB) error {
			return db.QueryRowContext(ctx, "select current_setting('memory_limit')::varchar").Scan(&limit)
		}))
		return limit
	}

	assert.Equal(t, int64(256<<20), ext.Store().MemoryCap())
	assert.Equal(t, "256.0 MiB", readLimit())

	_, err = ext.Databases().NewDatabase(ctx, "incident")
	require.NoError(t, err)
	assert.Equal(t, "256.0 MiB", readLimit())
}

func TestManagedSessionsHealCorruptedSelectionOnSwitchAndCreate(t *testing.T) {
	ctx := context.Background()
	managedDir := filepath.Join(t.TempDir(), "app-data")

	ext := startManagedExtension(t, managedDir)
	_, err := ext.Databases().NewDatabase(ctx, "incident")
	require.NoError(t, err)

	selectionPath := filepath.Join(managedDir, settingsFolder, activeFile)

	// Empty 0-byte selection file while running heals on OpenDatabase.
	require.NoError(t, os.WriteFile(selectionPath, nil, 0o600))
	list, err := ext.Databases().OpenDatabase(ctx, "current.duckdb")
	require.NoError(t, err)
	assert.Equal(t, "current.duckdb", list.Active)

	selected, err := readSelection(filepath.Join(managedDir, settingsFolder))
	require.NoError(t, err)
	assert.Equal(t, "current.duckdb", selected)

	// Garbage selection file while running heals even when writeSelection writes the same active name or NewDatabase runs.
	require.NoError(t, os.WriteFile(selectionPath, []byte("not-a-valid-session\n"), 0o600))
	require.NoError(t, writeSelection(managedDir, "current.duckdb"))
	selected, err = readSelection(filepath.Join(managedDir, settingsFolder))
	require.NoError(t, err)
	assert.Equal(t, "current.duckdb", selected)

	require.NoError(t, os.WriteFile(selectionPath, []byte("corrupt"), 0o600))
	list, err = ext.Databases().NewDatabase(ctx, "recovered")
	require.NoError(t, err)
	assert.Equal(t, "recovered.duckdb", list.Active)
	require.NoError(t, ext.Shutdown(ctx))

	// Restarting after healing succeeds cleanly on recovered.duckdb.
	restarted := startManagedExtension(t, managedDir)
	defer func() { require.NoError(t, restarted.Shutdown(ctx)) }()
	list, err = restarted.Databases().ListDatabases(ctx)
	require.NoError(t, err)
	assert.Equal(t, "recovered.duckdb", list.Active)
}

func TestManagedSessionsConcurrentListAndSwitch(t *testing.T) {
	ctx := context.Background()
	managedDir := filepath.Join(t.TempDir(), "app-data")
	ext := startManagedExtension(t, managedDir)
	defer func() { require.NoError(t, ext.Shutdown(ctx)) }()

	stop := make(chan struct{})
	var readers sync.WaitGroup
	for range 4 {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				list, err := ext.Databases().ListDatabases(ctx)
				if !assert.NoError(t, err) {
					return
				}
				assert.True(t, list.Managed)
				assert.NotEmpty(t, list.Active)
				activeCount := 0
				for _, entry := range list.Databases {
					if entry.Active {
						activeCount++
						assert.Equal(t, list.Active, entry.Name)
					}
				}
				assert.Equal(t, 1, activeCount)
			}
		}()
	}

	for i := range 6 {
		name := fmt.Sprintf("session-%d", i)
		_, err := ext.Databases().NewDatabase(ctx, name)
		require.NoError(t, err)
		_, err = ext.Databases().OpenDatabase(ctx, "current.duckdb")
		require.NoError(t, err)
	}
	close(stop)
	readers.Wait()

	finalList, err := ext.Databases().ListDatabases(ctx)
	require.NoError(t, err)
	assert.Len(t, finalList.Databases, 7)
}

type blockingDBManager struct {
	entered chan struct{}
	done    chan error
}

func (b *blockingDBManager) ListDatabases(ctx context.Context) (server.DatabaseList, error) {
	close(b.entered)
	<-ctx.Done()
	b.done <- ctx.Err()
	return server.DatabaseList{}, ctx.Err()
}

func (b *blockingDBManager) OpenDatabase(ctx context.Context, _ string) (server.DatabaseList, error) {
	return server.DatabaseList{}, ctx.Err()
}

func (b *blockingDBManager) NewDatabase(ctx context.Context, _ string) (server.DatabaseList, error) {
	return server.DatabaseList{}, ctx.Err()
}

func TestExtensionShutdownBoundsBlockingHTTPHandler(t *testing.T) {
	ctx := context.Background()
	ext := startManagedExtension(t, filepath.Join(t.TempDir(), "app-data"))

	blocker := &blockingDBManager{
		entered: make(chan struct{}),
		done:    make(chan error, 1),
	}
	// Attach a blocking manager via a fresh server bound to 127.0.0.1:0 on the extension.
	require.NoError(t, ext.server.Shutdown(ctx))
	srv, err := server.NewServer("127.0.0.1:0", 0, ext.store, ext.logger, ext.tel, server.WithDatabaseManager(blocker))
	require.NoError(t, err)
	require.NoError(t, srv.Start())
	ext.server = srv

	reqErrCh := make(chan error, 1)
	go func() {
		resp, reqErr := http.Get("http://" + srv.ListenAddr() + "/api/databases")
		if reqErr == nil {
			_ = resp.Body.Close()
		}
		reqErrCh <- reqErr
	}()

	select {
	case <-blocker.entered:
	case reqErr := <-reqErrCh:
		require.NoError(t, reqErr)
		t.Fatal("request completed without entering blocking handler")
	}

	shutdownDone := make(chan error, 1)
	go func() {
		// Unbounded context mirrors Collector SIGINT and SIGTERM shutdown.
		shutdownDone <- ext.Shutdown(context.Background())
	}()

	select {
	case err := <-shutdownDone:
		require.NoError(t, err)
	case <-time.After(3 * time.Second):
		t.Fatal("extension Shutdown hung on blocking HTTP handler")
	}

	require.ErrorIs(t, <-blocker.done, context.Canceled)
	require.NoError(t, <-reqErrCh)
}

type storeReadHoldingDBManager struct {
	store      *store.Store
	readLocked chan struct{}
	done       chan error
}

func (m *storeReadHoldingDBManager) ListDatabases(ctx context.Context) (server.DatabaseList, error) {
	err := m.store.WithDBRead(func(_ *sql.DB) error {
		close(m.readLocked)
		<-ctx.Done()
		return ctx.Err()
	})
	m.done <- err
	return server.DatabaseList{}, err
}

func (m *storeReadHoldingDBManager) OpenDatabase(ctx context.Context, _ string) (server.DatabaseList, error) {
	return server.DatabaseList{}, ctx.Err()
}

func (m *storeReadHoldingDBManager) NewDatabase(ctx context.Context, _ string) (server.DatabaseList, error) {
	return server.DatabaseList{}, ctx.Err()
}

func TestExtensionShutdownUnblocksRetentionWaitingOnHTTPStoreReader(t *testing.T) {
	ctx := context.Background()
	factory := NewFactory()
	cfg := factory.CreateDefaultConfig().(*Config)
	cfg.Endpoint = "127.0.0.1:0"
	cfg.ManagedDir = filepath.Join(t.TempDir(), "app-data")
	cfg.DbMaxSize = "1B"

	comp, err := factory.Create(ctx, extensiontest.NewNopSettings(Type), cfg)
	require.NoError(t, err)
	ext := comp.(*DuckDBExtension)
	require.NoError(t, ext.Start(ctx, componenttest.NewNopHost()))

	// Stop the idle 30s ticker goroutine first so we can drive an active
	// retention pass deterministically through ext.retentionCancel / retentionDone.
	require.NotNil(t, ext.retentionCancel)
	ext.retentionCancel()
	<-ext.retentionDone

	reader := &storeReadHoldingDBManager{
		store:      ext.store,
		readLocked: make(chan struct{}),
		done:       make(chan error, 1),
	}
	require.NoError(t, ext.server.Shutdown(ctx))
	srv, err := server.NewServer("127.0.0.1:0", 0, ext.store, ext.logger, ext.tel, server.WithDatabaseManager(reader))
	require.NoError(t, err)
	require.NoError(t, srv.Start())
	ext.server = srv

	reqErrCh := make(chan error, 1)
	go func() {
		resp, reqErr := http.Get("http://" + srv.ListenAddr() + "/api/databases")
		if reqErr == nil {
			_ = resp.Body.Close()
		}
		reqErrCh <- reqErr
	}()

	select {
	case <-reader.readLocked:
	case reqErr := <-reqErrCh:
		require.NoError(t, reqErr)
		t.Fatal("request completed before holding store read lock")
	}

	retentionCtx, cancel := context.WithCancel(context.Background())
	retentionDone := make(chan struct{})
	retentionEntered := make(chan struct{})
	ext.retentionCancel = cancel
	ext.retentionDone = retentionDone
	s := ext.store
	go func() {
		defer close(retentionDone)
		close(retentionEntered)
		ext.enforceRetention(retentionCtx, s)
	}()
	<-retentionEntered
	// Give enforceRetention a brief moment to block on s.WithDBWrite behind the HTTP reader.
	time.Sleep(25 * time.Millisecond)

	shutdownDone := make(chan error, 1)
	go func() {
		shutdownDone <- ext.Shutdown(context.Background())
	}()

	select {
	case err := <-shutdownDone:
		require.NoError(t, err)
	case <-time.After(3 * time.Second):
		t.Fatal("extension Shutdown hung when HTTP reader held store read lock during retention")
	}

	require.ErrorIs(t, <-reader.done, context.Canceled)
	require.NoError(t, <-reqErrCh)
}

func TestExtensionReadyLogsBoundViewerURL(t *testing.T) {
	boolVal := func(v bool) *bool { return &v }
	for _, tc := range []struct {
		name            string
		openBrowser     *bool
		wantOpenBrowser bool
	}{
		{name: "defaults to true when unset", openBrowser: nil, wantOpenBrowser: true},
		{name: "logs true when explicitly true", openBrowser: boolVal(true), wantOpenBrowser: true},
		{name: "logs false when explicitly false", openBrowser: boolVal(false), wantOpenBrowser: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			factory := NewFactory()
			cfg := factory.CreateDefaultConfig().(*Config)
			cfg.Endpoint = "0.0.0.0:0"
			cfg.OTLPHTTPPort = 14318
			cfg.OTLPGRPCPort = 14317
			cfg.OpenBrowser = tc.openBrowser
			cfg.ManagedDir = filepath.Join(t.TempDir(), "app-data")
			cfg.DbMaxSize = "0"

			core, observed := observer.New(zap.InfoLevel)
			set := extensiontest.NewNopSettings(Type)
			set.Logger = zap.New(core)

			comp, err := factory.Create(ctx, set, cfg)
			require.NoError(t, err)
			ext := comp.(*DuckDBExtension)

			require.NoError(t, ext.Ready())
			assert.Empty(t, observed.FilterMessage("Viewer ready").All())

			require.NoError(t, ext.Start(ctx, componenttest.NewNopHost()))
			t.Cleanup(func() { require.NoError(t, ext.Shutdown(context.Background())) })

			require.NoError(t, ext.Ready())
			require.NoError(t, ext.NotReady())

			entries := observed.FilterMessage("Viewer ready").All()
			require.Len(t, entries, 1)
			fields := entries[0].ContextMap()
			_, boundPort, splitErr := net.SplitHostPort(ext.server.ListenAddr())
			require.NoError(t, splitErr)
			assert.Equal(t, "http://127.0.0.1:"+boundPort, fields["url"])
			assert.EqualValues(t, 14318, fields["otlp_http_port"])
			assert.EqualValues(t, 14317, fields["otlp_grpc_port"])
			assert.Equal(t, tc.wantOpenBrowser, fields["open_browser"])
		})
	}
}

func TestManagedSessionsHardLinkedAliasSyncsPersistedAndLiveActiveName(t *testing.T) {
	ctx := context.Background()
	managedDir := filepath.Join(t.TempDir(), "app-data")

	ext1 := startManagedExtension(t, managedDir)
	ingestTestLog(t, ext1.Store(), "before-alias-link")

	primary := filepath.Join(managedDir, "current.duckdb")
	alias := filepath.Join(managedDir, "alias.duckdb")
	require.NoError(t, os.Link(primary, alias))

	list, err := ext1.Databases().OpenDatabase(ctx, "alias.duckdb")
	require.NoError(t, err)
	assert.Equal(t, "alias.duckdb", list.Active)
	assert.Equal(t, alias, ext1.Store().DBPath())

	selected, readErr := os.ReadFile(filepath.Join(managedDir, settingsFolder, activeFile))
	require.NoError(t, readErr)
	assert.Equal(t, "alias.duckdb", strings.TrimSpace(string(selected)))

	ingestTestLog(t, ext1.Store(), "after-alias-link")
	require.NoError(t, ext1.Shutdown(ctx))

	ext2 := startManagedExtension(t, managedDir)
	defer func() { require.NoError(t, ext2.Shutdown(ctx)) }()
	list2, err := ext2.Databases().ListDatabases(ctx)
	require.NoError(t, err)
	assert.Equal(t, "alias.duckdb", list2.Active)
	assert.Equal(t, []string{"after-alias-link", "before-alias-link"}, readTestLogBodies(t, ext2.Store()))
}

func TestExtensionMCPReportsBuildVersion(t *testing.T) {
	ctx := context.Background()
	factory := NewFactory()
	cfg := factory.CreateDefaultConfig().(*Config)
	cfg.Endpoint = "127.0.0.1:0"
	cfg.ManagedDir = filepath.Join(t.TempDir(), "app-data")
	cfg.DbMaxSize = "0"

	set := extensiontest.NewNopSettings(Type)
	set.BuildInfo.Version = "0.11.0"

	comp, err := factory.Create(ctx, set, cfg)
	require.NoError(t, err)
	ext := comp.(*DuckDBExtension)
	require.NoError(t, ext.Start(ctx, componenttest.NewNopHost()))
	t.Cleanup(func() { require.NoError(t, ext.Shutdown(context.Background())) })

	client := mcp.NewClient(&mcp.Implementation{Name: "extension-version-test", Version: "0.0.1"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: "http://" + ext.server.ListenAddr() + "/mcp",
	}, nil)
	require.NoError(t, err)
	defer session.Close()

	initRes := session.InitializeResult()
	require.NotNil(t, initRes)
	require.NotNil(t, initRes.ServerInfo)
	assert.Equal(t, "otel-desktop-viewer", initRes.ServerInfo.Name)
	assert.Equal(t, "0.11.0", initRes.ServerInfo.Version)
}
