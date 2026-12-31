package server

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path"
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

	// Enforce Host-header DNS-rebinding protection before CORS and routing so
	// even OPTIONS preflights with spoofed Host headers are rejected without
	// emitting CORS headers. CORS stays restricted to loopback origins (e.g.
	// the local Vite dev server).
	c := cors.New(cors.Options{
		AllowOriginFunc: isLoopbackOrigin,
		AllowedMethods:  []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders:  []string{"*"},
		ExposedHeaders:  []string{"X-Arrow-Rows"},
	})
	bindHost, _ := parseBindHost(s.server.Addr)
	s.server.Handler = hostGuard(bindHost, c.Handler(originGuard(mux)))
	return nil
}

// hostGuard enforces default-deny Host validation on every route and HTTP
// method (including GET, HEAD, and OPTIONS preflights) to block DNS-rebinding
// attacks before CORS headers or route handlers run.
func hostGuard(bindHost string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isAllowedHost(r.Host, bindHost) {
			w.Header().Set("Cache-Control", "no-store")
			if path.Clean(r.URL.Path) == "/api/evals/import" {
				writeEvalImportError(w, http.StatusForbidden, "Disallowed Host header")
				return
			}
			http.Error(w, "Forbidden: disallowed Host header", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// originGuard enforces default-deny Origin checks on /mcp and on all
// non-GET/HEAD requests reaching the router (after hostGuard validates Host
// and rs/cors handles loopback preflight OPTIONS requests).
func originGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cleanPath := path.Clean(r.URL.Path)
		if cleanPath == "/mcp" {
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

// isAllowedHost allows loopback Host headers (localhost, 127.0.0.1, [::1]) and
// a pre-parsed non-wildcard bind host (empty when bound to a wildcard or
// unparseable address) to prevent DNS-rebinding attacks across all routes.
func isAllowedHost(rawHost, bindHost string) bool {
	host, _, ok := parseHostPort(rawHost)
	if !ok {
		return false
	}
	if isLoopbackHost(host) {
		return true
	}
	return bindHost != "" && host == bindHost
}

func isLoopbackHost(host string) bool {
	switch host {
	case "localhost", "127.0.0.1", "::1":
		return true
	default:
		return false
	}
}

func parseBindHost(bindAddr string) (string, bool) {
	if bindAddr == "" {
		return "", false
	}
	bindHost, _, err := net.SplitHostPort(bindAddr)
	if err != nil {
		return "", false
	}
	bracketed := strings.HasPrefix(bindAddr, "[")
	return normalizeHost(bindHost, bracketed)
}

func parseHostPort(rawHost string) (host, port string, ok bool) {
	if rawHost == "" {
		return "", "", false
	}
	for i := 0; i < len(rawHost); i++ {
		c := rawHost[i]
		if c <= 0x20 || c >= 0x7f {
			return "", "", false
		}
	}
	if strings.ContainsAny(rawHost, `/\@?#%,;`) {
		return "", "", false
	}

	bracketed := strings.HasPrefix(rawHost, "[")
	switch {
	case bracketed && strings.HasSuffix(rawHost, "]"):
		host = rawHost[1 : len(rawHost)-1]
	case bracketed || strings.Contains(rawHost, ":"):
		var err error
		host, port, err = net.SplitHostPort(rawHost)
		if err != nil || !isValidPort(port) {
			return "", "", false
		}
	default:
		host = rawHost
	}

	canonical, ok := normalizeHost(host, bracketed)
	if !ok {
		return "", "", false
	}
	return canonical, port, true
}

// normalizeHost validates and canonicalizes a bare host (without brackets or
// port). Bracketed hosts must be canonical non-unspecified IPv6 literals;
// unbracketed hosts must be canonical non-unspecified IPv4 literals or ASCII
// DNS hostnames that do not end in a numeric/hex IPv4 shorthand label.
func normalizeHost(host string, bracketed bool) (string, bool) {
	if host == "" {
		return "", false
	}
	if bracketed {
		addr, err := netip.ParseAddr(host)
		if err != nil || !addr.Is6() || addr.Is4In6() || addr.Zone() != "" || addr.IsUnspecified() {
			return "", false
		}
		return addr.String(), true
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		if !addr.Is4() || addr.IsUnspecified() {
			return "", false
		}
		return addr.String(), true
	}
	if strings.HasPrefix(host, ".") || strings.HasSuffix(host, ".") || strings.Contains(host, "..") {
		return "", false
	}
	for i := 0; i < len(host); i++ {
		c := host[i]
		isLower := c >= 'a' && c <= 'z'
		isUpper := c >= 'A' && c <= 'Z'
		isDigit := c >= '0' && c <= '9'
		if !isLower && !isUpper && !isDigit && c != '-' && c != '.' && c != '_' {
			return "", false
		}
	}
	lower := strings.ToLower(host)
	lastLabel := lower[strings.LastIndexByte(lower, '.')+1:]
	if isNumericOrHexLabel(lastLabel) {
		return "", false
	}
	return lower, true
}

func isNumericOrHexLabel(label string) bool {
	if label == "" {
		return false
	}
	if strings.HasPrefix(label, "0x") {
		for i := 2; i < len(label); i++ {
			c := label[i]
			if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
				return false
			}
		}
		return true
	}
	for i := 0; i < len(label); i++ {
		if label[i] < '0' || label[i] > '9' {
			return false
		}
	}
	return true
}

func isValidPort(port string) bool {
	if len(port) == 0 || len(port) > 5 || port[0] < '1' || port[0] > '9' {
		return false
	}
	var n int
	for i := 0; i < len(port); i++ {
		c := port[i]
		if c < '0' || c > '9' {
			return false
		}
		n = n*10 + int(c-'0')
	}
	return n <= 65535
}

func parseOrigin(origin string) (scheme, host, port string, ok bool) {
	if origin == "" || strings.ContainsAny(origin, "#%") {
		return "", "", "", false
	}
	u, err := url.Parse(origin)
	if err != nil {
		return "", "", "", false
	}
	scheme = strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", "", "", false
	}
	if u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
		return "", "", "", false
	}
	host, port, ok = parseHostPort(u.Host)
	if !ok {
		return "", "", "", false
	}
	return scheme, host, port, true
}

// isLoopbackOrigin reports whether origin is an HTTP loopback origin
// (http://localhost, http://127.0.0.1, or http://[::1], with an optional port).
func isLoopbackOrigin(origin string) bool {
	scheme, host, _, ok := parseOrigin(origin)
	return ok && scheme == "http" && isLoopbackHost(host)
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
	_, originHost, originPort, ok := parseOrigin(origin)
	if !ok {
		return false
	}
	reqHost, reqPort, ok := parseHostPort(requestHost)
	if !ok {
		return false
	}
	return originHost == reqHost && originPort == reqPort
}
