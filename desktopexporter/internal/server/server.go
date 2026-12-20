package server

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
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

type Server struct {
	server         http.Server
	store          *store.Store
	databases      DatabaseManager
	storageID      string
	settings       SettingsManager
	redactor       func() *redaction.Redactor
	otlpHTTPPort   int
	otlpGRPCPort   int
	jsonrpcHandler *rpc.Handler
	logger         *zap.Logger
	tel            *telemetry.Telemetry

	serveDone   chan struct{}
	listenAddr  string
	stopped     bool
	startMu     sync.Mutex
	cancelBase  context.CancelFunc
	streamDone  chan struct{}
	stopStreams sync.Once
}

type Option func(*Server)

// WithOTLPGRPCPort supplies the receiver port advertised by the setup guide.
func WithOTLPGRPCPort(port int) Option {
	return func(s *Server) { s.otlpGRPCPort = port }
}

// WithDatabaseManager attaches a managed session controller to the server.
func WithDatabaseManager(manager DatabaseManager) Option {
	return func(s *Server) { s.databases = manager }
}

// WithStorageID attaches an opaque SHA-256 storage identifier to /api/databases responses.
func WithStorageID(id string) Option {
	return func(s *Server) { s.storageID = strings.TrimSpace(id) }
}

// WithSettingsManager attaches a persistent startup settings controller to the server.
func WithSettingsManager(manager SettingsManager) Option {
	return func(s *Server) { s.settings = manager }
}

// WithRedactorProvider supplies the active Redactor shared with OTLP ingestion.
func WithRedactorProvider(fn func() *redaction.Redactor) Option {
	return func(s *Server) { s.redactor = fn }
}

func (s *Server) activeRedactor() (*redaction.Redactor, error) {
	if s.redactor != nil {
		if r := s.redactor(); r != nil {
			return r, nil
		}
	}
	return redaction.Default()
}

func NewServer(endpoint string, otlpHTTPPort int, store *store.Store, logger *zap.Logger, tel *telemetry.Telemetry, options ...Option) (*Server, error) {
	if tel == nil {
		tel = telemetry.Disabled()
	}
	baseCtx, cancelBase := context.WithCancel(context.Background())
	s := Server{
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
		otlpHTTPPort:   otlpHTTPPort,
		jsonrpcHandler: rpc.NewHandler(store, logger),
		store:          store,
		logger:         logger,
		tel:            tel,
		cancelBase:     cancelBase,
		streamDone:     make(chan struct{}),
	}
	s.jsonrpcHandler.SetDiscoverDocument(apidoc.OpenRPCDocument)
	if _, _, err := net.SplitHostPort(endpoint); err != nil {
		return nil, fmt.Errorf("invalid viewer endpoint: %w", err)
	}

	for _, option := range options {
		option(&s)
	}
	s.jsonrpcHandler.SetRedactorProvider(s.redactor)
	if err := s.initHandler(); err != nil {
		return nil, fmt.Errorf("could not initialize desktop exporter server: %w", err)
	}

	return &s, nil
}

// Start binds the listen address synchronously, then serves HTTP on a
// background goroutine. Bind failures (e.g. port in use) return immediately.
func (s *Server) Start() error {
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
			s.logger.Error("HTTP server failed", zap.Error(err))
		}
	}()
	return nil
}

// ListenAddr returns the bound TCP address after Start succeeds.
func (s *Server) ListenAddr() string {
	s.startMu.Lock()
	defer s.startMu.Unlock()
	return s.listenAddr
}

// Shutdown drains in-flight requests within a bounded window, cancels base
// request contexts for long-running handlers, and waits for Serve to exit.
func (s *Server) Shutdown(ctx context.Context) error {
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

func (s *Server) initHandler() error {
	mux := http.NewServeMux()

	mux.HandleFunc("POST /rpc", s.rpcHandler)
	mux.HandleFunc("POST /api/data/{method}", s.arrowHandler)
	mux.HandleFunc("GET /api/changes", s.changesHandler)
	mux.HandleFunc("GET /api/import-config", s.importConfigHandler)
	mux.HandleFunc("GET /api/databases", s.listDatabasesHandler)
	mux.HandleFunc("POST /api/databases", s.newDatabaseHandler)
	mux.HandleFunc("PUT /api/databases/active", s.openDatabaseHandler)
	mux.HandleFunc("GET /api/settings", s.getSettingsHandler)
	mux.HandleFunc("PUT /api/settings", s.putSettingsHandler)
	mux.HandleFunc("POST /api/import-target/{signal}", s.importTargetHandler)
	if err := apidoc.RegisterOpenRPC(mux); err != nil {
		return err
	}
	if err := apidoc.RegisterOpenAPI(mux); err != nil {
		return err
	}
	mux.Handle("GET /llms.txt", apidoc.LLMsTextHandler())
	mux.Handle("/mcp", s.mcpHandler())
	mux.HandleFunc("GET /export/{signal}/{id}", s.exportHandler)

	// Single-page app: serve a static asset when one exists at the request path,
	// otherwise fall back to index.html so client-side routes (/traces,
	// /traces/{id}, /metrics, /logs) resolve on hard load, refresh, and shared links.
	fsys, err := staticFS()
	if err != nil {
		return err
	}
	spa := spaHandler(fsys, s.logger)
	mux.Handle("/", spa)
	s.registerEvals(mux, spa)

	// CORS restricted to loopback origins (e.g. the local Vite dev server).
	c := cors.New(cors.Options{
		AllowOriginFunc: isLoopbackOrigin,
		AllowedMethods:  []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders:  []string{"*"},
		ExposedHeaders:  []string{"X-Arrow-Rows", "Mcp-Session-Id"},
	})
	s.server.Handler = c.Handler(mux)
	return nil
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

func (s *Server) arrowHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !isAllowedRPCOrigin(r) {
		http.Error(w, "Forbidden: cross-origin Arrow request", http.StatusForbidden)
		return
	}
	s.jsonrpcHandler.ServeArrow(w, r)
}

// isAllowedRPCOrigin blocks cross-origin browser requests to /rpc and /api routes from
// non-loopback origins (including simple text/plain POSTs that bypass CORS
// preflight). Non-browser clients that omit Origin and Sec-Fetch-Site are
// allowed, as are same-origin browser requests.
func isAllowedRPCOrigin(r *http.Request) bool {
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
