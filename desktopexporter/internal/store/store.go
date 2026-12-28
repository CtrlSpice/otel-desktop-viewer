package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/arrowbridge"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/commitbridge"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/schema"
	"github.com/duckdb/duckdb-go/v2"
	"go.uber.org/zap"
)

// maxPoolConns caps the *sql.DB pool. Reads run concurrently under the store's
// read lock, so several DuckDB connections can be live at once; without a cap
// a burst of JSON-RPC calls opens one per in-flight request, and each is a real
// DuckDB connection with real memory cost.
const maxPoolConns = 4

// Sentinel errors for use with errors.Is.
var (
	ErrStoreConnectionClosed     = errors.New("store connection is closed")
	ErrStoreInitFailed           = errors.New("store initialization failed")
	ErrDatabaseSwitchUnsupported = errors.New("database switching requires a file-backed store")
	ErrDatabaseNotFound          = errors.New("database not found")
	ErrDatabaseAlreadyExists     = errors.New("database already exists")
)

type databaseHandles struct {
	db           *sql.DB
	conn         driver.Conn
	dbPath       string // empty means in-memory mode
	commits      *commitbridge.Observer
	schemaCompat SchemaCompatibility
}

func (h *databaseHandles) closeDB() error {
	var connErr, dbErr error
	if h.conn != nil {
		connErr = h.conn.Close()
		h.conn = nil
	}
	if h.db != nil {
		dbErr = h.db.Close()
		h.db = nil
	}
	return errors.Join(connErr, dbErr)
}

func (h *databaseHandles) closeAll() error {
	err := h.closeDB()
	if h.commits != nil {
		h.commits.Close()
		h.commits = nil
	}
	return err
}

type Store struct {
	databaseHandles

	// revisionBase keeps CommitSnapshot monotonically increasing across
	// database switches so live-update streams always observe a change.
	revisionBase uint64
	closed       bool
	inMemory     bool

	// switchMu serializes Close and database switches. Lock order is
	// switchMu -> mu; ingest uses ingestMu -> mu.
	switchMu sync.Mutex

	// mu protects databaseHandles, revisionBase, and closed. Queries and
	// ingest hold it for reading so they may overlap. Pool mutations,
	// switches, and Close hold it for writing and exclude ingest; otherwise a
	// sweep could delete histogram bounds before ingest writes their
	// datapoints. Store locking methods are not reentrant.
	mu sync.RWMutex

	// ingestMu serializes appender use on the dedicated ingest connection.
	ingestMu sync.Mutex

	// retentionCapBytes is the store size cap enforced by EnforceRetention
	// and reported by getStats. 0 means retention is disabled. Set once via
	// SetRetentionCap before the store is shared; read without locking.
	retentionCapBytes int64

	// memoryCapBytes caps DuckDB's working memory in bytes. Non-positive values
	// leave the memory cap unset on internal unit-test stores.
	memoryCapBytes int64

	// logger is never nil: NewStore substitutes a no-op when given one, so
	// call sites need no guard.
	logger *zap.Logger
}

// StoreOption configures optional Store behaviour at construction time.
type StoreOption func(*storeConfig)

type storeConfig struct {
	memoryCapBytes int64
}

// WithMemoryCap sets DuckDB's memory_limit in bytes. Non-positive values leave
// the memory limit unset on the underlying DuckDB connection.
func WithMemoryCap(bytes int64) StoreOption {
	return func(cfg *storeConfig) {
		if bytes < 0 {
			bytes = 0
		}
		cfg.memoryCapBytes = bytes
	}
}

// SetRetentionCap sets the store size cap in bytes. Call before the store is
// shared across goroutines.
func (s *Store) SetRetentionCap(bytes int64) {
	s.retentionCapBytes = bytes
}

// RetentionCap returns the store size cap in bytes; 0 means disabled.
func (s *Store) RetentionCap() int64 {
	return s.retentionCapBytes
}

// MemoryCap returns DuckDB's configured memory limit in bytes, or 0 when
// WithMemoryCap was omitted or non-positive.
func (s *Store) MemoryCap() int64 {
	return s.memoryCapBytes
}

// DBPath returns the active database file path, or "" in in-memory mode.
func (s *Store) DBPath() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.dbPath
}

// NewStore creates a new store for the given database path.
// An empty dbPath will create a temporary in-memory database.
//
// logger may be nil, in which case nothing is logged.
func NewStore(ctx context.Context, dbPath string, logger *zap.Logger, opts ...StoreOption) (*Store, error) {
	if logger == nil {
		logger = zap.NewNop()
	}

	var cfg storeConfig
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	if dbPath != "" {
		dbPath = filepath.Clean(dbPath)
	}
	handles, err := openDatabaseHandles(ctx, dbPath, cfg.memoryCapBytes, logger)
	if err != nil {
		return nil, err
	}
	return &Store{
		databaseHandles: handles,
		inMemory:        dbPath == "",
		memoryCapBytes:  cfg.memoryCapBytes,
		logger:          logger,
	}, nil
}

func openDatabaseHandles(ctx context.Context, dbPath string, memoryCapBytes int64, logger *zap.Logger) (databaseHandles, error) {
	commits := commitbridge.New()
	initialized := false
	defer func() {
		if !initialized {
			commits.Close()
		}
	}()
	initConn := func(execer driver.ExecerContext) error {
		if memoryCapBytes > 0 {
			if _, err := execer.ExecContext(context.Background(), fmt.Sprintf("set memory_limit = '%dB'", memoryCapBytes), nil); err != nil {
				return err
			}
		}
		return commits.Init(execer)
	}
	dsn := dbPath
	if memoryCapBytes > 0 && dbPath != "" && !strings.ContainsAny(dbPath, "?#%") {
		dsn = fmt.Sprintf("%s?memory_limit=%dB", dbPath, memoryCapBytes)
	}
	connector, err := duckdb.NewConnector(dsn, initConn)
	if err != nil {
		return databaseHandles{}, fmt.Errorf("%w: %w", ErrStoreInitFailed, err)
	}

	conn, err := connector.Connect(ctx)
	if err != nil {
		_ = connector.Close()
		return databaseHandles{}, fmt.Errorf("%w: %w", ErrStoreInitFailed, err)
	}

	db := sql.OpenDB(connector)

	// Keep idle connections because queries hold no connection-local state.
	db.SetMaxOpenConns(maxPoolConns)
	db.SetMaxIdleConns(maxPoolConns)
	db.SetConnMaxIdleTime(5 * time.Minute)
	defer func() {
		if !initialized {
			_ = conn.Close()
			_ = db.Close()
		}
	}()
	if err := arrowbridge.Load(ctx, conn); err != nil {
		return databaseHandles{}, fmt.Errorf("%w while loading Arrow ingestion: %w", ErrStoreInitFailed, err)
	}
	schemaInitializationMu.Lock()
	defer schemaInitializationMu.Unlock()

	migrations, err := schema.Migrations()
	if err != nil {
		return databaseHandles{}, fmt.Errorf("%w while loading migrations: %w", ErrStoreInitFailed, err)
	}
	// Viewer captures are often smaller than DuckDB's default 30,000-row
	// shredding threshold. Make every row group eligible at checkpoint.
	if _, err := db.ExecContext(ctx, "set variant_minimum_shredding_size = 0"); err != nil {
		return databaseHandles{}, fmt.Errorf("%w while enabling small-row-group VARIANT shredding: %w", ErrStoreInitFailed, err)
	}
	schemaCompat, err := initializeSchema(ctx, db, dbPath, logger, schema.Version, migrations)
	if err != nil {
		return databaseHandles{}, err
	}
	var externalAccessEnabled bool
	if err := db.QueryRowContext(ctx, "select current_setting('enable_external_access')::boolean").Scan(&externalAccessEnabled); err != nil {
		return databaseHandles{}, fmt.Errorf("%w while checking DuckDB external access: %w", ErrStoreInitFailed, err)
	}
	if externalAccessEnabled {
		// Lock down external access after extension loading and migrations finish so
		// read-only SQL queries cannot read host files or fetch remote extensions.
		// Allowlist only the virtual Arrow COPY sink used by arrowbridge.Query.
		for _, stmt := range []string{
			"set allow_community_extensions = false",
			"set autoinstall_known_extensions = false",
			fmt.Sprintf("set allowed_paths = ['%s']", arrowbridge.OutputTarget),
			"set enable_external_access = false",
		} {
			if _, err := db.ExecContext(ctx, stmt); err != nil {
				return databaseHandles{}, fmt.Errorf("%w while locking down DuckDB external access: %w", ErrStoreInitFailed, err)
			}
		}
	}

	initialized = true
	return databaseHandles{
		db:           db,
		conn:         conn,
		commits:      commits,
		dbPath:       dbPath,
		schemaCompat: schemaCompat,
	}, nil
}

// Close closes the store and the underlying database connection.
// It acquires the mutex to avoid racing with WithConn.
// We explicitly set the connection to nil so that WithConn detects the
// closed state, because sql.DB.Close() has a graceful shutdown that can
// cause a ping to succeed briefly after close.
func (s *Store) Close() error {
	s.switchMu.Lock()
	defer s.switchMu.Unlock()

	s.mu.Lock()
	defer s.mu.Unlock()

	s.closed = true
	return s.databaseHandles.closeAll()
}

// CommitSnapshot reports writes committed by any store connection, including
// retention, database switches, and successful ingestion sub-batches. It
// performs no database work.
func (s *Store) CommitSnapshot() (uint64, <-chan struct{}, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed || s.commits == nil {
		return 0, nil, true
	}
	revision, changed, _ := s.commits.Snapshot()
	return s.revisionBase + revision, changed, false
}

// WithConn runs fn against the store's dedicated appender connection. Ingest
// uses this: DuckDB appenders are bound to the connection that created them, so
// ingest cannot run on the pool.
//
// Takes ingestMu to serialize against other ingest calls, then the *read* lock,
// which lets queries run while a batch is being appended while still excluding
// pool mutations and Close. See the note on mu.
//
// Lock order is ingestMu then mu, and nothing acquires them the other way
// round, so the pair cannot deadlock.
//
// No transaction here: ingest opens its own transaction after any pre-write
// probes, and DuckDB has no nested transactions. See ingest.InTransaction.
func (s *Store) WithConn(fn func(conn driver.Conn) error) error {
	s.ingestMu.Lock()
	defer s.ingestMu.Unlock()

	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.db == nil || s.conn == nil {
		return ErrStoreConnectionClosed
	}

	return fn(s.conn)
}

// WithDBRead runs fn against the connection pool under the read lock. Use it
// for SELECTs. Concurrent readers run in parallel, and run alongside ingest;
// they never overlap a pool mutation or Close.
func (s *Store) WithDBRead(fn func(db *sql.DB) error) error {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.db == nil {
		return ErrStoreConnectionClosed
	}

	return fn(s.db)
}

// WithDBWrite runs fn against the connection pool under the write lock. Use it
// for DELETE, checkpoint, and anything else that mutates. The write lock
// excludes ingest, which holds mu for reading, so a pool mutation still cannot
// race the appender writes ingest performs on a different connection.
func (s *Store) WithDBWrite(fn func(db *sql.DB) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.db == nil {
		return ErrStoreConnectionClosed
	}

	return fn(s.db)
}

// Store deliberately exposes no accessor for its *sql.DB. Handing out the pool
// would let a caller query after the lock released, which is the ordering bug
// WithDBRead and WithDBWrite exist to prevent. Callers that need the pool pass
// a closure to one of those instead.
