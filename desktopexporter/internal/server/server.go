package server

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/server/apidoc"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/server/rpc"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/telemetry"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction"
	"github.com/rs/cors"
	"go.uber.org/zap"
)

const (
	shutdownGracePeriod = 100 * time.Millisecond
	defaultShutdownWait = 5 * time.Second
)

// Host holds the domain capabilities shared across transport handlers.
type Host struct {
	store        *store.Store
	databases    DatabaseManager
	storageID    string
	settings     SettingsManager
	redactor     func() *redaction.Redactor
	version      string
	otlpHTTPPort int
	otlpGRPCPort int
	rpcHandler   *rpc.Handler
	logger       *zap.Logger
	tel          *telemetry.Telemetry
}

// HTTPServer owns HTTP transport lifecycle, routing, and security middleware.
type HTTPServer struct {
	host       *Host
	server     http.Server
	mcpHandler http.Handler
	frontend   http.Handler

	serveDone   chan struct{}
	listenAddr  string
	stopped     bool
	startMu     sync.Mutex
	cancelBase  context.CancelFunc
	streamDone  chan struct{}
	stopStreams sync.Once
}

// Server is kept as an alias for HTTPServer for existing callers.
type Server = HTTPServer

type Option func(*Host)

// WithOTLPGRPCPort supplies the receiver port advertised by the setup guide.
func WithOTLPGRPCPort(port int) Option {
	return func(h *Host) { h.otlpGRPCPort = port }
}

// WithDatabaseManager attaches a managed session controller to the host.
func WithDatabaseManager(manager DatabaseManager) Option {
	return func(h *Host) { h.databases = manager }
}

// WithStorageID attaches an opaque SHA-256 storage identifier to /api/databases responses.
func WithStorageID(id string) Option {
	return func(h *Host) { h.storageID = strings.TrimSpace(id) }
}

// WithSettingsManager attaches a persistent startup settings controller to the host.
func WithSettingsManager(manager SettingsManager) Option {
	return func(h *Host) { h.settings = manager }
}

// WithRedactorProvider supplies the active Redactor shared with OTLP ingestion.
func WithRedactorProvider(fn func() *redaction.Redactor) Option {
	return func(h *Host) { h.redactor = fn }
}

// WithVersion sets the viewer build version reported by transport endpoints such as /mcp.
func WithVersion(version string) Option {
	return func(h *Host) { h.version = strings.TrimSpace(version) }
}

func (h *Host) activeRedactor() (*redaction.Redactor, error) {
	if h.redactor != nil {
		if r := h.redactor(); r != nil {
			return r, nil
		}
	}
	return redaction.Default()
}

// NewHost builds the domain host shared by HTTP, Arrow, RPC, and MCP transports.
func NewHost(otlpHTTPPort int, store *store.Store, logger *zap.Logger, tel *telemetry.Telemetry, options ...Option) *Host {
	if tel == nil {
		tel = telemetry.Disabled()
	}
	if logger == nil {
		logger = zap.NewNop()
	}
	h := &Host{
		store:        store,
		otlpHTTPPort: otlpHTTPPort,
		rpcHandler:   rpc.NewHandler(store, logger),
		logger:       logger,
		tel:          tel,
	}
	h.rpcHandler.SetDiscoverDocument(apidoc.OpenRPCDocument)
	for _, option := range options {
		option(h)
	}
	h.rpcHandler.SetRedactorProvider(h.redactor)
	return h
}

// NewHTTPServer constructs the HTTP server around an initialized Host.
func NewHTTPServer(endpoint string, host *Host) (*HTTPServer, error) {
	if host == nil {
		return nil, errors.New("server host is required")
	}
	if _, _, err := net.SplitHostPort(endpoint); err != nil {
		return nil, fmt.Errorf("invalid viewer endpoint: %w", err)
	}
	baseCtx, cancelBase := context.WithCancel(context.Background())
	s := &HTTPServer{
		host: host,
		server: http.Server{
			Addr:        endpoint,
			BaseContext: func(net.Listener) context.Context { return baseCtx },

			// ReadHeaderTimeout and IdleTimeout are pure hygiene: they bound a
			// client that opens a connection and dribbles (or never sends)
			// headers, and reap idle keep-alives. Neither can affect a
			// legitimate request.
			ReadHeaderTimeout: 10 * time.Second,
			ReadTimeout:       30 * time.Second,
			IdleTimeout:       120 * time.Second,

			// Deliberately no WriteTimeout. Go measures it from the end of
			// header read through the end of the response write, so it caps
			// *handler execution* too -- and a getTraceView over a large trace
			// is unbounded by design. A WriteTimeout here would abort exactly
			// the slow queries a trace viewer exists to serve, and would do it
			// by killing the connection with a partial body. Query cost is
			// bounded by cancellation instead: the client aborts, and the
			// context tears the DuckDB query down.
		},
		mcpHandler: newMCPHandler(host.rpcHandler, host.version),
		cancelBase: cancelBase,
		streamDone: make(chan struct{}),
	}
	if err := s.initHandler(); err != nil {
		cancelBase()
		return nil, fmt.Errorf("could not initialize desktop exporter server: %w", err)
	}
	return s, nil
}

func NewServer(endpoint string, otlpHTTPPort int, store *store.Store, logger *zap.Logger, tel *telemetry.Telemetry, options ...Option) (*Server, error) {
	host := NewHost(otlpHTTPPort, store, logger, tel, options...)
	return NewHTTPServer(endpoint, host)
}

// Start binds the listen address synchronously, then serves HTTP on a
// background goroutine. Bind failures (e.g. port in use) return immediately.
func (s *HTTPServer) Start() error {
	s.startMu.Lock()
	defer s.startMu.Unlock()

	if s.stopped {
		return http.ErrServerClosed
	}
	if s.serveDone != nil {
		return errors.New("server already started")
	}

	ln, err := net.Listen("tcp", s.server.Addr)
	if err != nil {
		return err
	}

	done := make(chan struct{})
	s.serveDone = done
	s.listenAddr = ln.Addr().String()
	go func() {
		defer close(done)
		err := s.server.Serve(ln)
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.host.logger.Error("HTTP server failed", zap.Error(err))
		}
	}()
	return nil
}

// ListenAddr returns the bound TCP address after Start succeeds.
func (s *HTTPServer) ListenAddr() string {
	s.startMu.Lock()
	defer s.startMu.Unlock()
	return s.listenAddr
}

// Shutdown drains in-flight requests within a bounded window, cancels base
// request contexts for long-running handlers, and waits for Serve to exit.
func (s *HTTPServer) Shutdown(ctx context.Context) error {
	defer s.cancelBase()
	s.stopStreams.Do(func() { close(s.streamDone) })
	s.startMu.Lock()
	s.stopped = true
	done := s.serveDone
	s.startMu.Unlock()

	if done == nil {
		return nil
	}

	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultShutdownWait)
		defer cancel()
	}

	graceTimer := time.AfterFunc(shutdownGracePeriod, s.cancelBase)
	defer graceTimer.Stop()

	err := s.server.Shutdown(ctx)
	if err != nil {
		s.cancelBase()
		_ = s.server.Close()
	}
	<-done
	return err
}

func (s *HTTPServer) initHandler() error {
	mux := http.NewServeMux()

	mux.HandleFunc("POST /rpc", s.serveRPC)
	mux.HandleFunc("POST /api/data/{method}", s.serveArrow)
	mux.HandleFunc("GET /api/changes", s.serveChanges)
	mux.HandleFunc("GET /api/import-config", s.serveImportConfig)
	mux.HandleFunc("GET /api/databases", s.serveListDatabases)
	mux.HandleFunc("POST /api/databases", s.serveNewDatabase)
	mux.HandleFunc("PUT /api/databases/active", s.serveOpenDatabase)
	mux.HandleFunc("GET /api/settings", s.serveGetSettings)
	mux.HandleFunc("PUT /api/settings", s.servePutSettings)
	mux.HandleFunc("POST /api/import-target/{signal}", s.serveImportTarget)
	if err := apidoc.RegisterOpenRPC(mux); err != nil {
		return err
	}
	if err := apidoc.RegisterOpenAPI(mux); err != nil {
		return err
	}
	mux.Handle("GET /llms.txt", apidoc.LLMsTextHandler())
	mux.HandleFunc("/mcp", s.serveMCP)
	mux.HandleFunc("GET /export/{signal}/{id}", s.serveExport)

	// Single-page app: serve a static asset when one exists at the request path,
	// otherwise fall back to index.html so client-side routes (/traces,
	// /traces/{id}, /metrics, /logs, /evals) resolve on hard load, refresh, and shared links.
	fsys, err := frontendFS()
	if err != nil {
		return err
	}
	s.frontend = frontendHandler(fsys, s.host.logger)
	mux.HandleFunc("/", s.serveFrontend)
	s.registerEvals(mux)

	// CORS restricted to loopback origins (e.g. the local Vite dev server).
	c := cors.New(cors.Options{
		AllowOriginFunc: isLoopbackOrigin,
		AllowedMethods:  []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders:  []string{"*"},
		ExposedHeaders:  []string{"X-Arrow-Rows"},
	})
	s.server.Handler = c.Handler(s.originGuard(mux))
	return nil
}

// originGuard enforces default-deny Host/Origin checks on /mcp and Origin
// checks on all non-GET/HEAD requests reaching the router (after rs/cors
// handles loopback preflight OPTIONS requests).
func (s *HTTPServer) originGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cleanPath := path.Clean(r.URL.Path)
		if cleanPath == "/mcp" {
			if !isAllowedMCPHost(r.Host, s.server.Addr) {
				w.Header().Set("Cache-Control", "no-store")
				http.Error(w, "Forbidden: disallowed Host header for MCP request", http.StatusForbidden)
				return
			}
			if !isAllowedOrigin(r) {
				w.Header().Set("Cache-Control", "no-store")
				http.Error(w, "Forbidden: cross-origin MCP request", http.StatusForbidden)
				return
			}
		} else if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if !isAllowedOrigin(r) {
				w.Header().Set("Cache-Control", "no-store")
				if cleanPath == "/api/evals/import" {
					writeEvalImportError(w, http.StatusForbidden, "Cross-origin request blocked")
					return
				}
				http.Error(w, "Forbidden: cross-origin request", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// isLoopbackOrigin reports whether origin is an HTTP loopback origin
// (http://localhost, http://127.0.0.1, or http://[::1], with an optional port).
func isLoopbackOrigin(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	if !strings.EqualFold(u.Scheme, "http") {
		return false
	}
	if u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return false
	}
	if u.Host == "" || strings.HasSuffix(u.Host, ":") {
		return false
	}
	if port := u.Port(); port != "" {
		p, err := strconv.Atoi(port)
		if err != nil || p < 1 || p > 65535 {
			return false
		}
	}
	switch strings.ToLower(u.Hostname()) {
	case "localhost", "127.0.0.1", "::1":
		return true
	default:
		return false
	}
}

func (s *HTTPServer) serveArrow(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	s.host.rpcHandler.ServeArrow(w, r)
}

// isAllowedOrigin blocks cross-origin browser requests from non-loopback
// origins (including simple text/plain POSTs that bypass CORS preflight).
// Non-browser clients that omit Origin and Sec-Fetch-Site are allowed, as are
// same-origin browser requests.
func isAllowedOrigin(r *http.Request) bool {
	if origin := r.Header.Get("Origin"); origin != "" {
		if isLoopbackOrigin(origin) {
			return true
		}
		return isSameOrigin(origin, r.Host)
	}
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")), "cross-site") {
		return false
	}
	return true
}

func isSameOrigin(origin, requestHost string) bool {
	if requestHost == "" {
		return false
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	if !strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https") {
		return false
	}
	if u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return false
	}
	return strings.EqualFold(u.Host, requestHost)
}
