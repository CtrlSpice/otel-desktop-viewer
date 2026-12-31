// Package duckdbextension owns the shared telemetry store and the viewer that
// serves it: the DuckDB database, the frontend HTTP server, and the retention
// loop that keeps the store under its size cap.
//
// The collector starts extensions before pipelines and stops them afterward,
// keeping the store alive until queued writes drain. Signal exporters share it
// through host.GetExtensions().
//
// The exporter finds this extension by interface, not by type name: anything in
// the extensions map exposing `Store() *store.Store` and `Redactor() *redaction.Redactor`
// qualifies.
package duckdbextension

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/extension/extensioncapabilities"
	"go.uber.org/zap"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/server"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/telemetry"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/hostguard"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/settings"
)

const (
	// retentionInterval is how often the retention loop checks the store size.
	retentionInterval = 30 * time.Second

	// defaultMaxSizeOnDisk is the default store size cap applied when
	// db_max_size is unset.
	defaultMaxSizeOnDisk = 2 << 30 // 2 GB

	// defaultShutdownTimeout bounds Shutdown when the caller passes a context
	// without a deadline, such as Collector SIGINT and SIGTERM handling.
	defaultShutdownTimeout = 10 * time.Second
)

// DuckDBExtension is the running component. The store and server exist only
// between Start and Shutdown; construction is deliberately IO-free so factory
// creation cannot fail on a bad db path -- that surfaces at Start, where the
// collector reports component startup errors coherently.
type DuckDBExtension struct {
	cfg     *Config
	logger  *zap.Logger
	tel     *telemetry.Telemetry
	version string

	store     *store.Store
	server    *server.Server
	databases server.DatabaseManager
	redactor  atomic.Pointer[redaction.Redactor]

	retentionCancel context.CancelFunc
	retentionDone   chan struct{}
}

var (
	_ extensioncapabilities.PipelineWatcher = (*DuckDBExtension)(nil)
	_ redaction.Provider                    = (*DuckDBExtension)(nil)
)

func newDuckDBExtension(cfg *Config, set component.TelemetrySettings, version string) (*DuckDBExtension, error) {
	tel, err := telemetry.New(set, cfg.SelfTelemetry(), false)
	if err != nil {
		return nil, err
	}
	return &DuckDBExtension{
		cfg:     cfg,
		logger:  set.Logger,
		tel:     tel,
		version: strings.TrimSpace(version),
	}, nil
}

// Store exposes the shared store to pipeline components. It is the lookup
// surface the desktop exporter asserts against; only valid between Start and
// Shutdown, which the collector's component ordering guarantees for pipeline
// callers.
func (e *DuckDBExtension) Store() *store.Store {
	return e.store
}

// Databases exposes the active session manager while the extension is running.
func (e *DuckDBExtension) Databases() server.DatabaseManager {
	return e.databases
}

// Redactor exposes the active secret redactor to the desktop exporter and file imports.
func (e *DuckDBExtension) Redactor() *redaction.Redactor {
	return e.redactor.Load()
}

func (e *DuckDBExtension) Start(ctx context.Context, _ component.Host) error {
	var (
		dbPath         string
		managedDir     string
		activeFilename string
		isManaged      = e.cfg.Db == ""
	)
	if isManaged {
		managedDir = e.cfg.ManagedDir
		if managedDir == "" {
			var err error
			managedDir, err = DefaultAppDataDir()
			if err != nil {
				return err
			}
		} else {
			var err error
			managedDir, err = filepath.Abs(managedDir)
			if err != nil {
				return fmt.Errorf("resolve managed_dir %q: %w", e.cfg.ManagedDir, err)
			}
			managedDir = filepath.Clean(managedDir)
			if strings.Contains(managedDir, "?") {
				return fmt.Errorf("invalid managed_dir %q: query parameters ('?') are not supported", managedDir)
			}
			if strings.Contains(managedDir, "%") {
				return fmt.Errorf("invalid managed_dir %q: percent ('%%') characters are not supported", managedDir)
			}
		}
		var err error
		dbPath, activeFilename, err = resolveManagedStartupPath(managedDir)
		if err != nil {
			return err
		}
	} else {
		dbPath = e.cfg.Db
		activeFilename = filepath.Base(dbPath)
	}

	memBytes, err := parseDBMaxMemory(e.cfg.DbMaxMemory)
	if err != nil {
		return err
	}
	if memBytes < 0 {
		memBytes = settings.DefaultDBMaxMemoryBytes()
	}

	str, err := store.NewStore(ctx, dbPath, e.logger, store.WithMemoryCap(memBytes))
	if err != nil {
		return err
	}

	// Persist the startup selection before binding the HTTP server so no
	// incoming openDatabase/newDatabase RPC can race with startup's write.
	if isManaged {
		if err := writeSelection(managedDir, activeFilename); err != nil {
			_ = str.Close()
			return err
		}
	}

	var dbMgr server.DatabaseManager
	if isManaged {
		dbMgr = newManagedSessionManager(managedDir, str)
	} else {
		dbMgr = staticDatabaseManager{active: activeFilename}
	}

	initialRedactor, err := redaction.WithCustomRules(e.cfg.BlockedKeyPatterns, e.cfg.BlockedValues)
	if err != nil {
		_ = str.Close()
		return err
	}
	e.redactor.Store(initialRedactor)

	settingsMgr, err := buildSettingsManager(e.cfg, managedDir, settings.WithRedactionApplier(func(keys, values []string) error {
		next, err := redaction.WithCustomRules(keys, values)
		if err != nil {
			return err
		}
		e.redactor.Store(next)
		return nil
	}))
	if err != nil {
		_ = str.Close()
		return err
	}

	var storageID string
	if isManaged {
		storageID, err = settings.StorageID(managedDir, "")
	} else {
		storageID, err = settings.StorageID("", dbPath)
	}
	if err != nil {
		_ = str.Close()
		return err
	}

	allowedHosts, err := hostguard.ParseAllowedHosts(e.cfg.AllowedHosts)
	if err != nil {
		_ = str.Close()
		return err
	}

	serverOpts := []server.Option{
		server.WithOTLPGRPCPort(e.cfg.OTLPGRPCPort),
		server.WithDatabaseManager(dbMgr),
		server.WithStorageID(storageID),
		server.WithRedactorProvider(e.Redactor),
		server.WithVersion(e.version),
		server.WithAllowedHosts(allowedHosts),
	}
	if settingsMgr != nil {
		serverOpts = append(serverOpts, server.WithSettingsManager(settingsMgr))
	}

	srv, err := server.NewServer(
		e.cfg.Endpoint,
		e.cfg.OTLPHTTPPort,
		str,
		e.logger,
		e.tel,
		serverOpts...,
	)
	if err != nil {
		str.Close()
		return err
	}

	// Config is already validated, so the only parse outcomes are a size,
	// 0 (disabled), or -1 (unset: apply the default).
	maxBytes, err := parseByteSize(e.cfg.DbMaxSize)
	if err != nil {
		str.Close()
		return err
	}
	if maxBytes < 0 {
		maxBytes = defaultMaxSizeOnDisk
	}
	// The cap lives on the store so getStats can report it alongside usage.
	str.SetRetentionCap(maxBytes)

	if err := srv.Start(); err != nil {
		str.Close()
		return err
	}

	e.store = str
	e.server = srv
	e.databases = dbMgr

	if str.RetentionCap() > 0 {
		// The loop gets its own context rather than the startup ctx, which
		// the collector cancels once Start returns.
		retentionCtx, cancel := context.WithCancel(context.Background())
		e.retentionCancel = cancel
		e.retentionDone = make(chan struct{})
		go e.runRetentionLoop(retentionCtx, str, e.retentionDone)
	}
	return nil
}

// Ready logs the connectable viewer URL once all collector pipelines and OTLP
// receivers have started. Desktop shells and scripts watch for this log entry
// before loading the UI.
func (e *DuckDBExtension) Ready() error {
	if e.server == nil {
		return nil
	}
	boundAddr := strings.TrimSpace(e.server.ListenAddr())
	if boundAddr == "" {
		return nil
	}
	readyURL := viewerReadyURL(e.cfg.Endpoint, boundAddr)
	if readyURL == "" {
		return nil
	}
	openBrowser := settings.Defaults().OpenBrowser
	if e.cfg.OpenBrowser != nil {
		openBrowser = *e.cfg.OpenBrowser
	}
	e.logger.Info(
		"Viewer ready",
		zap.String("url", readyURL),
		zap.Int("otlp_http_port", e.cfg.OTLPHTTPPort),
		zap.Int("otlp_grpc_port", e.cfg.OTLPGRPCPort),
		zap.Bool("open_browser", openBrowser),
	)
	return nil
}

// NotReady satisfies extensioncapabilities.PipelineWatcher.
func (e *DuckDBExtension) NotReady() error {
	return nil
}

func viewerReadyURL(configuredEndpoint, boundAddr string) string {
	cfgHost, cfgPort, cfgErr := net.SplitHostPort(strings.TrimSpace(configuredEndpoint))
	boundHost, boundPort, boundErr := net.SplitHostPort(strings.TrimSpace(boundAddr))

	host := strings.TrimSpace(cfgHost)
	if cfgErr != nil || host == "" {
		host = strings.TrimSpace(boundHost)
	}
	if host == "" {
		host = "127.0.0.1"
	} else if addr, err := netip.ParseAddr(host); err == nil && addr.IsUnspecified() {
		if addr.Is6() {
			host = "::1"
		} else {
			host = "127.0.0.1"
		}
	}

	port := strings.TrimSpace(boundPort)
	if boundErr != nil || port == "" {
		port = strings.TrimSpace(cfgPort)
	}
	if port == "" {
		return ""
	}
	return "http://" + net.JoinHostPort(host, port)
}

func (e *DuckDBExtension) Shutdown(ctx context.Context) error {
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultShutdownTimeout)
		defer cancel()
	}

	// Signal the retention loop to stop before shutting down the HTTP server.
	// Wait for retentionDone only after srv.Shutdown cancels any slow HTTP
	// reader holding store.mu.RLock(), so an in-flight retention pass waiting
	// on store.mu.Lock() can unblock instead of exhausting the deadline.
	var retentionDone chan struct{}
	if e.retentionCancel != nil {
		e.retentionCancel()
		e.retentionCancel = nil
		retentionDone = e.retentionDone
		e.retentionDone = nil
	}

	// Shut down the HTTP server and wait for the serve goroutine to exit.
	var serverErr error
	if e.server != nil {
		srv := e.server
		e.server = nil
		serverErr = srv.Shutdown(ctx)
	}

	if retentionDone != nil {
		select {
		case <-retentionDone:
		case <-ctx.Done():
			e.logger.Warn("retention loop did not finish before shutdown deadline",
				zap.Error(ctx.Err()))
		}
	}

	// Close the store after stopping the HTTP server and retention loop. The
	// collector shuts extensions down after every pipeline component, so
	// exporter queues have already drained. Bound Close by ctx so a stalled
	// lock holder cannot hang process exit indefinitely.
	if e.store != nil {
		store := e.store
		e.store = nil

		closed := make(chan error, 1)
		go func() { closed <- store.Close() }()

		select {
		case err := <-closed:
			return errors.Join(serverErr, err)
		case <-ctx.Done():
			e.logger.Warn("store close did not finish before shutdown deadline because a long-running query is still holding the lock",
				zap.Error(ctx.Err()))
			return serverErr
		}
	}
	return serverErr
}

// runRetentionLoop enforces the store size cap every retentionInterval until
// ctx is cancelled. It closes done on exit so Shutdown can wait for the last
// enforcement pass to finish before closing the store underneath it.
func (e *DuckDBExtension) runRetentionLoop(ctx context.Context, s *store.Store, done chan<- struct{}) {
	defer close(done)

	ticker := time.NewTicker(retentionInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			e.enforceRetention(ctx, s)
		}
	}
}

// enforceRetention runs one retention pass inside a span that carries the store
// size on either side of it, so how much a pass actually reclaims is visible.
//
// The measurements are best-effort: a failed SizeBytes reports 0 for that side
// and the pass runs (or is reported) anyway. Instrumentation must never break
// the thing it measures, and a pass that pruned successfully is not a failure
// just because we could not size the result.
func (e *DuckDBExtension) enforceRetention(ctx context.Context, s *store.Store) {
	spanCtx, endRetention := e.tel.Retention(ctx)

	before := e.storeSizeBytes(spanCtx, s)
	err := s.EnforceRetention(spanCtx, s.RetentionCap())
	after := e.storeSizeBytes(spanCtx, s)

	endRetention(before, after, err)

	if err != nil {
		e.logger.Error("retention enforcement failed", zap.Error(err))
	}
}

// storeSizeBytes measures the store for the retention span, reporting 0 when
// the measurement itself fails.
func (e *DuckDBExtension) storeSizeBytes(ctx context.Context, s *store.Store) int64 {
	size, err := s.SizeBytes(ctx)
	if err != nil {
		e.logger.Debug("could not measure store size for retention span", zap.Error(err))
		return 0
	}
	return size
}

func buildSettingsManager(cfg *Config, managedDir string, opts ...settings.ManagerOption) (*settings.Manager, error) {
	settingsPath := strings.TrimSpace(cfg.SettingsFile)
	if settingsPath == "" {
		if managedDir == "" {
			return nil, nil
		}
		settingsPath = settings.FilePath(managedDir)
	}

	running := settings.Defaults()
	running.Host, running.BrowserPort = settings.SplitEndpoint(cfg.Endpoint, running.Host, running.BrowserPort)
	if cfg.OTLPHTTPPort > 0 {
		running.HTTPPort = cfg.OTLPHTTPPort
	}
	if cfg.OTLPGRPCPort > 0 {
		running.GRPCPort = cfg.OTLPGRPCPort
	}
	if cfg.OpenBrowser != nil {
		running.OpenBrowser = *cfg.OpenBrowser
	}
	if trimmedSize := strings.TrimSpace(cfg.DbMaxSize); trimmedSize != "" {
		running.DBMaxSize = trimmedSize
	}
	if trimmedMemory := strings.TrimSpace(cfg.DbMaxMemory); trimmedMemory != "" {
		running.DBMaxMemory = trimmedMemory
	}
	running.SelfTelemetryEndpoint = settings.NormalizeEndpoint(cfg.SelfTelemetryEndpoint)
	running.BlockedKeyPatterns = append([]string(nil), cfg.BlockedKeyPatterns...)
	running.BlockedValues = append([]string(nil), cfg.BlockedValues...)

	startupSaved, err := settings.LoadFile(settingsPath)
	if err != nil {
		return nil, err
	}
	sources := settings.SourcesFromMap(cfg.SettingSources)
	allOpts := make([]settings.ManagerOption, 0, len(opts)+1)
	if len(cfg.FlagBlockedKeyPatterns) > 0 || len(cfg.FlagBlockedValues) > 0 {
		allOpts = append(allOpts, settings.WithFlagRedactionPatterns(cfg.FlagBlockedKeyPatterns, cfg.FlagBlockedValues))
	}
	allOpts = append(allOpts, opts...)
	return settings.NewManager(settingsPath, running, sources, startupSaved, allOpts...), nil
}
