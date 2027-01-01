//go:build blood_oracle

package oracle

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

var uuidRegexp = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)

type rawHTTPResp struct {
	Status int
	Header http.Header
	Body   string
}

// doRawHostRequest sends an HTTP request to connectAddr while explicitly overriding the Host header
// (plus optional Origin, Sec-Fetch-Site, Access-Control-Request-*, Content-Type headers) so we can
// verify DNS-rebinding and CORS behavior over live TCP sockets on both Go and Blood servers.
func doRawHostRequest(
	ctx context.Context,
	connectBase string,
	method string,
	path string,
	hostHeader string,
	extraHeaders map[string]string,
	body string,
) (rawHTTPResp, error) {
	url := strings.TrimRight(connectBase, "/") + path
	var bodyReader io.Reader
	if body != "" {
		bodyReader = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, bodyReader)
	if err != nil {
		return rawHTTPResp{}, err
	}
	req.Host = hostHeader
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	client := &http.Client{
		Transport: &http.Transport{DisableKeepAlives: true},
		Timeout:   15 * time.Second,
	}
	resp, err := client.Do(req)
	if err != nil {
		return rawHTTPResp{}, err
	}
	defer resp.Body.Close()
	rawBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return rawHTTPResp{}, err
	}
	return rawHTTPResp{
		Status: resp.StatusCode,
		Header: resp.Header.Clone(),
		Body:   string(rawBody),
	}, nil
}

type jsonRPCEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func extractJSONRPCBody(contentType string, raw []byte) ([]byte, error) {
	if strings.Contains(strings.ToLower(contentType), "text/event-stream") {
		sc := bufio.NewScanner(bytes.NewReader(raw))
		sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
		var lastData []byte
		for sc.Scan() {
			line := sc.Text()
			if strings.HasPrefix(line, "data:") {
				payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
				if payload != "" {
					lastData = []byte(payload)
				}
			}
		}
		if len(lastData) == 0 {
			return nil, fmt.Errorf("no SSE data event found in %q", string(raw))
		}
		return lastData, nil
	}
	return raw, nil
}

type mcpHTTPClient struct {
	baseURL   string
	sessionID string
	client    *http.Client
	nextID    int
}

func newMCPHTTPClient(baseURL string) *mcpHTTPClient {
	return &mcpHTTPClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		client:  &http.Client{Timeout: 30 * time.Second},
	}
}

func (c *mcpHTTPClient) call(ctx context.Context, method string, params any) (jsonRPCEnvelope, int, error) {
	c.nextID++
	reqObj := map[string]any{
		"jsonrpc": "2.0",
		"id":      c.nextID,
		"method":  method,
	}
	if params != nil {
		reqObj["params"] = params
	}
	rawReq, err := json.Marshal(reqObj)
	if err != nil {
		return jsonRPCEnvelope{}, 0, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/mcp", bytes.NewReader(rawReq))
	if err != nil {
		return jsonRPCEnvelope{}, 0, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json, text/event-stream")
	if c.sessionID != "" {
		httpReq.Header.Set("Mcp-Session-Id", c.sessionID)
	}
	resp, err := c.client.Do(httpReq)
	if err != nil {
		return jsonRPCEnvelope{}, 0, err
	}
	defer resp.Body.Close()
	if sid := resp.Header.Get("Mcp-Session-Id"); sid != "" && c.sessionID == "" {
		c.sessionID = sid
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return jsonRPCEnvelope{}, resp.StatusCode, err
	}
	payload, err := extractJSONRPCBody(resp.Header.Get("Content-Type"), body)
	if err != nil {
		return jsonRPCEnvelope{}, resp.StatusCode, fmt.Errorf("HTTP %d: %w", resp.StatusCode, err)
	}
	var env jsonRPCEnvelope
	if err := json.Unmarshal(payload, &env); err != nil {
		return jsonRPCEnvelope{}, resp.StatusCode, fmt.Errorf("HTTP %d unmarshal %q: %w", resp.StatusCode, string(payload), err)
	}
	return env, resp.StatusCode, nil
}

func (c *mcpHTTPClient) notifyInitialized(ctx context.Context) error {
	rawReq := []byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/mcp", bytes.NewReader(rawReq))
	if err != nil {
		return err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json, text/event-stream")
	if c.sessionID != "" {
		httpReq.Header.Set("Mcp-Session-Id", c.sessionID)
	}
	resp, err := c.client.Do(httpReq)
	if err != nil {
		return err
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted && resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("notifications/initialized returned HTTP %d", resp.StatusCode)
	}
	return nil
}

func startGoViewer(
	ctx context.Context,
	goBin string,
	dbPath string,
	host string,
	allowedHosts []string,
) (browserBase string, otlpBase string, browserPort int, cleanup func(), err error) {
	ports, err := getFreePorts(3)
	if err != nil {
		return "", "", 0, nil, err
	}
	httpPort, grpcPort, bPort := ports[0], ports[1], ports[2]
	args := []string{
		"--host", host,
		"--http", fmt.Sprintf("%d", httpPort),
		"--grpc", fmt.Sprintf("%d", grpcPort),
		"--browser-port", fmt.Sprintf("%d", bPort),
		"--open-browser=false",
		"--db", dbPath,
		"--db-max-size", "0",
	}
	for _, ah := range allowedHosts {
		args = append(args, "--allowed-host", ah)
	}
	cmd := exec.CommandContext(ctx, goBin, args...)
	var outBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &outBuf
	if err := cmd.Start(); err != nil {
		return "", "", 0, nil, fmt.Errorf("start go viewer: %w", err)
	}
	bBase := fmt.Sprintf("http://127.0.0.1:%d", bPort)
	hBase := fmt.Sprintf("http://127.0.0.1:%d", httpPort)
	if err := waitForGoRPC(ctx, bBase, 30*time.Second); err != nil {
		_ = stopGracefully(cmd)
		return "", "", 0, nil, fmt.Errorf("go viewer failed to start: %w\noutput:\n%s", err, outBuf.String())
	}
	return bBase, hBase, bPort, func() { _ = stopGracefully(cmd) }, nil
}

func startBloodServer(
	ctx context.Context,
	bloodBin string,
	dbPath string,
	ddlDir string,
	listen string,
	allowedHosts []string,
) (connectBase string, port int, cleanup func(), err error) {
	args := []string{
		"--db", dbPath,
		"--listen", listen,
		"--ddl-dir", ddlDir,
	}
	for _, ah := range allowedHosts {
		args = append(args, "--allowed-host", ah)
	}
	cmd := exec.CommandContext(ctx, bloodBin, args...)
	listenURL, stopFn, err := startBloodProcess(cmd)
	if err != nil {
		return "", 0, nil, err
	}
	// When bound to 0.0.0.0:<port>, connect via 127.0.0.1:<port> locally.
	var p int
	if idx := strings.LastIndexByte(listenURL, ':'); idx >= 0 {
		_, _ = fmt.Sscanf(listenURL[idx+1:], "%d", &p)
	}
	cBase := fmt.Sprintf("http://127.0.0.1:%d", p)
	if err := waitForHTTP(ctx, cBase+"/healthz", 15*time.Second); err != nil {
		stopFn()
		return "", 0, nil, fmt.Errorf("blood healthz failed at %s: %w", cBase, err)
	}
	return cBase, p, stopFn, nil
}

func TestLiveHTTPAndMCPEdgeParity(t *testing.T) {
	repoRoot, err := findRepoRoot()
	if err != nil {
		t.Fatalf("find repo root: %v", err)
	}
	goBin, bloodBin, err := resolveBinaries(repoRoot)
	if err != nil {
		t.Fatalf("resolve binaries: %v", err)
	}
	ddlDir := filepath.Join(repoRoot, "desktopexporter", "internal", "store", "queries", "ddl")

	t.Run("CLI_Invalid_AllowedHost_Fails_Fast", func(t *testing.T) {
		tmpDir := t.TempDir()
		badPatterns := []string{"http://bad.example", "*.ts.net", "otel.internal:8000", "0.0.0.0", ""}
		for _, bad := range badPatterns {
			goCmd := exec.Command(goBin, "--open-browser=false", "--db", filepath.Join(tmpDir, "go.duckdb"), "--allowed-host", bad)
			goOut, goErr := goCmd.CombinedOutput()
			if goErr == nil {
				t.Fatalf("Go viewer unexpectedly accepted invalid --allowed-host %q", bad)
			}
			if !strings.Contains(string(goOut), "--allowed-host") {
				t.Fatalf("Go viewer error for %q missing --allowed-host: %s", bad, string(goOut))
			}

			blCmd := exec.Command(bloodBin, "--db", filepath.Join(tmpDir, "blood.duckdb"), "--listen", "127.0.0.1:0", "--ddl-dir", ddlDir, "--allowed-host", bad)
			blOut, blErr := blCmd.CombinedOutput()
			if blErr == nil {
				t.Fatalf("Blood server unexpectedly accepted invalid --allowed-host %q", bad)
			}
			if !strings.Contains(string(blOut), "--allowed-host") {
				t.Fatalf("Blood server error for %q missing --allowed-host: %s", bad, string(blOut))
			}
		}
	})

	t.Run("HTTP_HostGuard_Loopback_And_Wildcard_Parity", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		tmpDir := t.TempDir()

		// 1. Loopback bind (127.0.0.1): Go vs Blood parity across Host, Origin, Sec-Fetch-Site, OPTIONS preflight.
		goLoopBase, _, goLoopPort, stopGoLoop, err := startGoViewer(ctx, goBin, filepath.Join(tmpDir, "go-loop.duckdb"), "127.0.0.1", nil)
		if err != nil {
			t.Fatalf("startGoViewer loopback: %v", err)
		}
		defer stopGoLoop()

		blLoopBase, blLoopPort, stopBlLoop, err := startBloodServer(ctx, bloodBin, filepath.Join(tmpDir, "bl-loop.duckdb"), ddlDir, "127.0.0.1:0", nil)
		if err != nil {
			t.Fatalf("startBloodServer loopback: %v", err)
		}
		defer stopBlLoop()

		type guardCase struct {
			name         string
			method       string
			goPath       string
			blPath       string
			hostFmt      string // %d replaced with bound port
			headers      map[string]string
			goBody       string
			blBody       string
			wantStatus   int
			wantACAO     string
			wantNoACAO   bool
			wantNosniff  bool
			wantNoStore  bool
			wantVaryOrig bool
			wantBodySub  string
		}

		goRPCBody := `{"jsonrpc":"2.0","id":1,"method":"getStats","params":[]}`
		mcpInitBody := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"oracle","version":"1.0"}}}`

		loopCases := []guardCase{
			{
				name:   "evil Host DNS rebinding on /mcp rejected before CORS",
				method: http.MethodPost, goPath: "/mcp", blPath: "/mcp", hostFmt: "evil.example:%d",
				headers: map[string]string{"Origin": "http://localhost:8000", "Content-Type": "application/json"},
				goBody:  mcpInitBody, blBody: mcpInitBody,
				wantStatus: 403, wantNoACAO: true, wantNosniff: true, wantNoStore: true,
				wantBodySub: "Forbidden: disallowed Host header",
			},
			{
				name:   "localhost.evil.example suffix spoof rejected",
				method: http.MethodGet, goPath: "/mcp", blPath: "/mcp", hostFmt: "localhost.evil.example:%d",
				wantStatus: 403, wantNoACAO: true, wantNosniff: true, wantNoStore: true,
				wantBodySub: "Forbidden: disallowed Host header",
			},
			{
				name:   "evil Host on unknown route rejected with 403 not 404",
				method: http.MethodGet, goPath: "/definitely-missing", blPath: "/definitely-missing", hostFmt: "evil.example:%d",
				wantStatus: 403, wantNoACAO: true, wantNosniff: true, wantNoStore: true,
			},
			{
				name:   "evil Origin on POST /mcp rejected with 403",
				method: http.MethodPost, goPath: "/mcp", blPath: "/mcp", hostFmt: "localhost:%d",
				headers: map[string]string{"Origin": "https://evil.example", "Content-Type": "application/json"},
				goBody:  mcpInitBody, blBody: mcpInitBody,
				wantStatus: 403, wantNoACAO: true, wantNosniff: true, wantNoStore: true, wantVaryOrig: true,
				wantBodySub: "Forbidden: cross-origin MCP request",
			},
			{
				name:   "Sec-Fetch-Site cross-site on POST /mcp rejected with 403",
				method: http.MethodPost, goPath: "/mcp", blPath: "/mcp", hostFmt: "127.0.0.1:%d",
				headers: map[string]string{"Sec-Fetch-Site": "cross-site", "Content-Type": "application/json"},
				goBody:  mcpInitBody, blBody: mcpInitBody,
				wantStatus: 403, wantNoACAO: true, wantNosniff: true, wantNoStore: true, wantVaryOrig: true,
				wantBodySub: "Forbidden: cross-origin MCP request",
			},
			{
				name:   "OPTIONS preflight with allowed *.localhost origin gets 204 + ACAO",
				method: http.MethodOptions, goPath: "/mcp", blPath: "/mcp", hostFmt: "otel.localhost:%d",
				headers: map[string]string{
					"Origin":                        "http://otel.localhost:8000",
					"Access-Control-Request-Method": "POST",
				},
				wantStatus: 204, wantACAO: "http://otel.localhost:8000", wantVaryOrig: true,
			},
			{
				name:   "OPTIONS preflight with evil origin gets 204 without ACAO",
				method: http.MethodOptions, goPath: "/mcp", blPath: "/mcp", hostFmt: "localhost:%d",
				headers: map[string]string{
					"Origin":                        "https://evil.example",
					"Access-Control-Request-Method": "POST",
				},
				wantStatus: 204, wantNoACAO: true, wantVaryOrig: true,
			},
			{
				name:   "OPTIONS preflight with evil Host rejected with 403 before CORS",
				method: http.MethodOptions, goPath: "/mcp", blPath: "/mcp", hostFmt: "evil.example:%d",
				headers: map[string]string{
					"Origin":                        "http://localhost:8000",
					"Access-Control-Request-Method": "POST",
				},
				wantStatus: 403, wantNoACAO: true, wantNosniff: true, wantNoStore: true,
			},
			{
				name:   "allowed *.localhost Host succeeds with ACAO and Vary",
				method: http.MethodPost, goPath: "/rpc", blPath: "/mcp", hostFmt: "otel.localhost:%d",
				headers: map[string]string{
					"Origin":       "http://localhost:3000",
					"Content-Type": "application/json",
					"Accept":       "application/json, text/event-stream",
				},
				goBody: goRPCBody, blBody: mcpInitBody,
				wantStatus: 200, wantACAO: "http://localhost:3000", wantVaryOrig: true,
			},
			{
				name:   "allowed localhost initialize POST /mcp returns 200 with ACAO and Vary",
				method: http.MethodPost, goPath: "/mcp", blPath: "/mcp", hostFmt: "localhost:%d",
				headers: map[string]string{
					"Origin":       "http://localhost:3000",
					"Content-Type": "application/json",
					"Accept":       "application/json, text/event-stream",
				},
				goBody: mcpInitBody, blBody: mcpInitBody,
				wantStatus: 200, wantACAO: "http://localhost:3000", wantVaryOrig: true,
			},
		}

		checkPair := func(t *testing.T, cases []guardCase, goBase string, goPort int, blBase string, blPort int) {
			t.Helper()
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					goHost := tc.hostFmt
					blHost := tc.hostFmt
					if strings.Contains(tc.hostFmt, "%d") {
						goHost = fmt.Sprintf(tc.hostFmt, goPort)
						blHost = fmt.Sprintf(tc.hostFmt, blPort)
					}
					goResp, err := doRawHostRequest(ctx, goBase, tc.method, tc.goPath, goHost, tc.headers, tc.goBody)
					if err != nil {
						t.Fatalf("Go request failed: %v", err)
					}
					blResp, err := doRawHostRequest(ctx, blBase, tc.method, tc.blPath, blHost, tc.headers, tc.blBody)
					if err != nil {
						t.Fatalf("Blood request failed: %v", err)
					}
					if goResp.Status != tc.wantStatus || blResp.Status != tc.wantStatus {
						t.Fatalf("status mismatch: want=%d go=%d (body=%q) blood=%d (body=%q)",
							tc.wantStatus, goResp.Status, goResp.Body, blResp.Status, blResp.Body)
					}
					for label, resp := range map[string]rawHTTPResp{"go": goResp, "blood": blResp} {
						if tc.wantACAO != "" && resp.Header.Get("Access-Control-Allow-Origin") != tc.wantACAO {
							t.Fatalf("%s ACAO mismatch: got %q want %q", label, resp.Header.Get("Access-Control-Allow-Origin"), tc.wantACAO)
						}
						if tc.wantNoACAO && resp.Header.Get("Access-Control-Allow-Origin") != "" {
							t.Fatalf("%s unexpectedly emitted ACAO=%q", label, resp.Header.Get("Access-Control-Allow-Origin"))
						}
						if tc.wantNosniff && resp.Header.Get("X-Content-Type-Options") != "nosniff" {
							t.Fatalf("%s missing X-Content-Type-Options: nosniff (got %q)", label, resp.Header.Get("X-Content-Type-Options"))
						}
						if tc.wantNoStore && resp.Header.Get("Cache-Control") != "no-store" {
							t.Fatalf("%s missing Cache-Control: no-store (got %q)", label, resp.Header.Get("Cache-Control"))
						}
						if tc.wantVaryOrig && !strings.Contains(strings.ToLower(strings.Join(resp.Header.Values("Vary"), ",")), "origin") {
							t.Fatalf("%s missing Vary: Origin (got %v)", label, resp.Header.Values("Vary"))
						}
						if tc.wantBodySub != "" && !strings.Contains(resp.Body, tc.wantBodySub) {
							t.Fatalf("%s body %q missing %q", label, resp.Body, tc.wantBodySub)
						}
						if strings.Contains(strings.ToLower(resp.Header.Get("Access-Control-Expose-Headers")), "mcp-session-id") {
							t.Fatalf("%s must never expose Mcp-Session-Id via CORS", label)
						}
					}
				})
			}
		}

		checkPair(t, loopCases, goLoopBase, goLoopPort, blLoopBase, blLoopPort)

		// 2. Wildcard bind (0.0.0.0) + repeatable & comma-separated --allowed-host on both Go and Blood!
		allowedArgs := []string{"otel.internal,.ts.net", "192.168.1.50"}
		goWildBase, _, goWildPort, stopGoWild, err := startGoViewer(ctx, goBin, filepath.Join(tmpDir, "go-wild.duckdb"), "0.0.0.0", allowedArgs)
		if err != nil {
			t.Fatalf("startGoViewer wildcard: %v", err)
		}
		defer stopGoWild()

		blWildBase, blWildPort, stopBlWild, err := startBloodServer(ctx, bloodBin, filepath.Join(tmpDir, "bl-wild.duckdb"), ddlDir, "0.0.0.0:0", allowedArgs)
		if err != nil {
			t.Fatalf("startBloodServer wildcard: %v", err)
		}
		defer stopBlWild()

		wildCases := []guardCase{
			{
				name:   "wildcard bind allows direct non-unspecified IP literal Host",
				method: http.MethodPost, goPath: "/rpc", blPath: "/mcp", hostFmt: "10.244.0.15:%d",
				headers: map[string]string{
					"Content-Type": "application/json",
					"Accept":       "application/json, text/event-stream",
				},
				goBody: goRPCBody, blBody: mcpInitBody,
				wantStatus: 200, wantVaryOrig: true,
			},
			{
				name:   "wildcard bind rejects unspecified 0.0.0.0 Host",
				method: http.MethodPost, goPath: "/rpc", blPath: "/mcp", hostFmt: "0.0.0.0:%d",
				headers: map[string]string{"Content-Type": "application/json"},
				goBody:  `{}`, blBody: `{}`,
				wantStatus: 403, wantNoACAO: true, wantNosniff: true, wantNoStore: true,
			},
			{
				name:   "allowed-host exact + TLS reverse-proxy Origin allowed with ACAO",
				method: http.MethodPost, goPath: "/rpc", blPath: "/mcp", hostFmt: "otel.internal",
				headers: map[string]string{
					"Origin":       "https://otel.internal",
					"Content-Type": "application/json",
					"Accept":       "application/json, text/event-stream",
				},
				goBody: goRPCBody, blBody: mcpInitBody,
				wantStatus: 200, wantACAO: "https://otel.internal", wantVaryOrig: true,
			},
			{
				name:   "allowed-host suffix .ts.net preflight allowed",
				method: http.MethodOptions, goPath: "/mcp", blPath: "/mcp", hostFmt: "viewer.tail123.ts.net:%d",
				headers: map[string]string{
					"Origin":                        "https://viewer.tail123.ts.net",
					"Access-Control-Request-Method": "POST",
				},
				wantStatus: 204, wantACAO: "https://viewer.tail123.ts.net", wantVaryOrig: true,
			},
			{
				name:   "allowed-host repeatable IP entry 192.168.1.50 allowed",
				method: http.MethodPost, goPath: "/rpc", blPath: "/mcp", hostFmt: "192.168.1.50:%d",
				headers: map[string]string{
					"Origin":       "http://192.168.1.50:8000",
					"Content-Type": "application/json",
					"Accept":       "application/json, text/event-stream",
				},
				goBody: goRPCBody, blBody: mcpInitBody,
				wantStatus: 200, wantACAO: "http://192.168.1.50:8000", wantVaryOrig: true,
			},
			{
				name:   "unlisted domain still rejected under wildcard + allowed-host",
				method: http.MethodPost, goPath: "/rpc", blPath: "/mcp", hostFmt: "evil.internal:%d",
				headers: map[string]string{"Content-Type": "application/json"},
				goBody:  `{}`, blBody: `{}`,
				wantStatus: 403, wantNoACAO: true, wantNosniff: true, wantNoStore: true,
			},
		}
		checkPair(t, wildCases, goWildBase, goWildPort, blWildBase, blWildPort)
	})

	t.Run("MCP_Tools_Resources_DrawTelemetry_And_Stdio_Parity", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		tmpDir := t.TempDir()

		goDB := filepath.Join(tmpDir, "go-mcp.duckdb")
		blDB := filepath.Join(tmpDir, "bl-mcp.duckdb")

		goBase, goOTLP, _, stopGo, err := startGoViewer(ctx, goBin, goDB, "127.0.0.1", nil)
		if err != nil {
			t.Fatalf("startGoViewer: %v", err)
		}
		defer stopGo()

		blBase, _, stopBl, err := startBloodServer(ctx, bloodBin, blDB, ddlDir, "127.0.0.1:0", nil)
		if err != nil {
			t.Fatalf("startBloodServer: %v", err)
		}
		defer stopBl()

		// Seed identical OTLP trace, log, and metric payloads into both live servers.
		traceID := "0102030405060708090a0b0c0d0e0f10"
		nowNs := uint64(time.Now().UnixNano())
		startNs := nowNs - 200_000_000
		seedReqs := []otlpRequest{
			{
				Signal: "traces", Name: "seed-trace", ContentType: "application/json",
				Body: []byte(fmt.Sprintf(`{"resourceSpans":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout-api"}}]},"scopeSpans":[{"spans":[{"traceId":"%s","spanId":"1111111111111111","name":"POST /checkout","kind":2,"startTimeUnixNano":"%d","endTimeUnixNano":"%d","status":{"code":1}},{"traceId":"%s","spanId":"2222222222222222","parentSpanId":"1111111111111111","name":"db.query","kind":3,"startTimeUnixNano":"%d","endTimeUnixNano":"%d","status":{"code":2,"message":"timeout"}}]}]}]}`,
					traceID, startNs, nowNs, traceID, startNs+20_000_000, nowNs-30_000_000)),
			},
			{
				Signal: "logs", Name: "seed-log", ContentType: "application/json",
				Body: []byte(fmt.Sprintf(`{"resourceLogs":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout-api"}}]},"scopeLogs":[{"logRecords":[{"timeUnixNano":"%d","severityNumber":17,"severityText":"ERROR","body":{"stringValue":"payment timeout"},"traceId":"%s","spanId":"2222222222222222"}]}]}]}`,
					startNs+50_000_000, traceID)),
			},
			{
				Signal: "metrics", Name: "seed-metric", ContentType: "application/json",
				Body: []byte(fmt.Sprintf(`{"resourceMetrics":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout-api"}}]},"scopeMetrics":[{"metrics":[{"name":"http.checkout.duration","unit":"ms","histogram":{"aggregationTemporality":1,"dataPoints":[{"timeUnixNano":"%d","count":"5","sum":250,"bucketCounts":["1","3","1"],"explicitBounds":[50,100]}]}}]}]}]}`,
					nowNs)),
			},
		}
		httpClient := newPooledHTTPClient(2)
		defer httpClient.CloseIdleConnections()
		if err := sendOTLPRequests(ctx, httpClient, goOTLP, "go", seedReqs, 1); err != nil {
			t.Fatalf("seed go OTLP: %v", err)
		}
		if err := sendOTLPRequests(ctx, httpClient, blBase, "blood", seedReqs, 1); err != nil {
			t.Fatalf("seed blood OTLP: %v", err)
		}

		// 1. Headless clients on both Go and Blood hide draw_telemetry and UI-only resources.
		headlessInit := map[string]any{
			"protocolVersion": "2025-03-26",
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]any{"name": "headless-oracle", "version": "1.0"},
		}
		for label, base := range map[string]string{"go": goBase, "blood": blBase} {
			mc := newMCPHTTPClient(base)
			env, st, err := mc.call(ctx, "initialize", headlessInit)
			if err != nil || st != 200 || env.Error != nil {
				t.Fatalf("%s headless initialize failed: status=%d err=%v rpcErr=%v", label, st, err, env.Error)
			}
			if err := mc.notifyInitialized(ctx); err != nil {
				t.Fatalf("%s headless initialized notif failed: %v", label, err)
			}
			toolsEnv, _, err := mc.call(ctx, "tools/list", map[string]any{})
			if err != nil || toolsEnv.Error != nil {
				t.Fatalf("%s headless tools/list failed: %v / %v", label, err, toolsEnv.Error)
			}
			var tList struct {
				Tools []struct {
					Name string `json:"name"`
				} `json:"tools"`
			}
			if err := json.Unmarshal(toolsEnv.Result, &tList); err != nil {
				t.Fatalf("%s unmarshal tools/list: %v", label, err)
			}
			for _, tool := range tList.Tools {
				if tool.Name == "draw_telemetry" {
					t.Fatalf("%s headless tools/list unexpectedly exposed draw_telemetry", label)
				}
			}

			resEnv, _, err := mc.call(ctx, "resources/list", map[string]any{})
			if err != nil || resEnv.Error != nil {
				t.Fatalf("%s headless resources/list failed: %v / %v", label, err, resEnv.Error)
			}
			var rList struct {
				Resources []struct {
					URI string `json:"uri"`
				} `json:"resources"`
			}
			if err := json.Unmarshal(resEnv.Result, &rList); err != nil {
				t.Fatalf("%s unmarshal resources/list: %v", label, err)
			}
			if len(rList.Resources) != 1 || rList.Resources[0].URI != "otel://guide" {
				t.Fatalf("%s headless resources/list mismatch: got %+v, want only otel://guide", label, rList.Resources)
			}

			// Headless draw_telemetry rejected with isError=true.
			drawEnv, _, err := mc.call(ctx, "tools/call", map[string]any{"name": "draw_telemetry", "arguments": map[string]any{}})
			if err != nil || drawEnv.Error != nil {
				t.Fatalf("%s headless draw_telemetry rpc error: %v / %v", label, err, drawEnv.Error)
			}
			var callRes struct {
				IsError bool `json:"isError"`
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
			}
			if err := json.Unmarshal(drawEnv.Result, &callRes); err != nil {
				t.Fatalf("%s unmarshal headless draw_telemetry: %v", label, err)
			}
			if !callRes.IsError || len(callRes.Content) == 0 || !strings.Contains(callRes.Content[0].Text, "io.modelcontextprotocol/ui") {
				t.Fatalf("%s headless draw_telemetry did not fail with UI requirement: %+v", label, callRes)
			}

			// Headless read of ui://otel-desktop-viewer/canvas.html returns JSON-RPC error mentioning io.modelcontextprotocol/ui.
			readUIEnv, _, err := mc.call(ctx, "resources/read", map[string]any{"uri": "ui://otel-desktop-viewer/canvas.html"})
			if err != nil {
				t.Fatalf("%s headless resources/read transport err: %v", label, err)
			}
			if readUIEnv.Error == nil || !strings.Contains(readUIEnv.Error.Message, "io.modelcontextprotocol/ui") {
				t.Fatalf("%s headless resources/read canvas.html expected UI error, got %+v", label, readUIEnv)
			}
		}

		// 2. UI-capable sessions on Go and Blood: compare tools/list draw_telemetry schema & _meta,
		// resources/list, resources/read (exact byte-for-byte mcp-app.html), and draw_telemetry valid/invalid payloads!
		uiInit := map[string]any{
			"protocolVersion": "2025-03-26",
			"capabilities": map[string]any{
				"extensions": map[string]any{
					"io.modelcontextprotocol/ui": map[string]any{
						"mimeTypes": []string{"text/html;profile=mcp-app"},
					},
				},
			},
			"clientInfo": map[string]any{"name": "ui-oracle", "version": "1.0"},
		}

		goMC := newMCPHTTPClient(goBase)
		blMC := newMCPHTTPClient(blBase)
		for label, mc := range map[string]*mcpHTTPClient{"go": goMC, "blood": blMC} {
			env, st, err := mc.call(ctx, "initialize", uiInit)
			if err != nil || st != 200 || env.Error != nil {
				t.Fatalf("%s UI initialize failed: status=%d err=%v rpcErr=%v", label, st, err, env.Error)
			}
			if err := mc.notifyInitialized(ctx); err != nil {
				t.Fatalf("%s UI initialized notif failed: %v", label, err)
			}
		}

		// Compare draw_telemetry tool descriptor (inputSchema, annotations, _meta.ui.resourceUri).
		extractDrawTool := func(t *testing.T, label string, mc *mcpHTTPClient) map[string]any {
			t.Helper()
			env, _, err := mc.call(ctx, "tools/list", map[string]any{})
			if err != nil || env.Error != nil {
				t.Fatalf("%s UI tools/list failed: %v / %v", label, err, env.Error)
			}
			var parsed struct {
				Tools []map[string]any `json:"tools"`
			}
			if err := json.Unmarshal(env.Result, &parsed); err != nil {
				t.Fatalf("%s unmarshal UI tools/list: %v", label, err)
			}
			for _, tool := range parsed.Tools {
				if tool["name"] == "draw_telemetry" {
					return tool
				}
			}
			t.Fatalf("%s UI tools/list missing draw_telemetry", label)
			return nil
		}
		goDrawTool := extractDrawTool(t, "go", goMC)
		blDrawTool := extractDrawTool(t, "blood", blMC)
		if !reflect.DeepEqual(goDrawTool["inputSchema"], blDrawTool["inputSchema"]) {
			t.Fatalf("draw_telemetry inputSchema drift:\ngo:    %#v\nblood: %#v", goDrawTool["inputSchema"], blDrawTool["inputSchema"])
		}
		if !reflect.DeepEqual(goDrawTool["_meta"], blDrawTool["_meta"]) {
			t.Fatalf("draw_telemetry _meta drift:\ngo:    %#v\nblood: %#v", goDrawTool["_meta"], blDrawTool["_meta"])
		}
		if !reflect.DeepEqual(goDrawTool["annotations"], blDrawTool["annotations"]) {
			t.Fatalf("draw_telemetry annotations drift:\ngo:    %#v\nblood: %#v", goDrawTool["annotations"], blDrawTool["annotations"])
		}

		// Compare resources/list and byte-for-byte resources/read across all 3 URIs!
		readResList := func(t *testing.T, label string, mc *mcpHTTPClient) map[string]map[string]any {
			t.Helper()
			env, _, err := mc.call(ctx, "resources/list", map[string]any{})
			if err != nil || env.Error != nil {
				t.Fatalf("%s UI resources/list failed: %v / %v", label, err, env.Error)
			}
			var parsed struct {
				Resources []map[string]any `json:"resources"`
			}
			if err := json.Unmarshal(env.Result, &parsed); err != nil {
				t.Fatalf("%s unmarshal resources/list: %v", label, err)
			}
			byURI := make(map[string]map[string]any, len(parsed.Resources))
			for _, r := range parsed.Resources {
				byURI[fmt.Sprint(r["uri"])] = r
			}
			return byURI
		}
		goResList := readResList(t, "go", goMC)
		blResList := readResList(t, "blood", blMC)
		if !reflect.DeepEqual(goResList, blResList) {
			t.Fatalf("resources/list drift:\ngo:    %#v\nblood: %#v", goResList, blResList)
		}

		readResContent := func(t *testing.T, label string, mc *mcpHTTPClient, uri string) (string, string) {
			t.Helper()
			env, _, err := mc.call(ctx, "resources/read", map[string]any{"uri": uri})
			if err != nil || env.Error != nil {
				t.Fatalf("%s resources/read %s failed: %v / %v", label, uri, err, env.Error)
			}
			var parsed struct {
				Contents []struct {
					URI      string `json:"uri"`
					MIMEType string `json:"mimeType"`
					Text     string `json:"text"`
				} `json:"contents"`
			}
			if err := json.Unmarshal(env.Result, &parsed); err != nil || len(parsed.Contents) != 1 {
				t.Fatalf("%s unmarshal resources/read %s: %v", label, uri, err)
			}
			return parsed.Contents[0].MIMEType, parsed.Contents[0].Text
		}
		var expectedAppHTML string
		for _, uri := range []string{"ui://otel-desktop-viewer/canvas.html", "otel://guide", "otel://ir-guide"} {
			goMime, goText := readResContent(t, "go", goMC, uri)
			blMime, blText := readResContent(t, "blood", blMC, uri)
			if goMime != blMime {
				t.Fatalf("resources/read %s mimeType mismatch: go=%q blood=%q", uri, goMime, blMime)
			}
			if goText != blText {
				t.Fatalf("resources/read %s content mismatch: go=%d bytes blood=%d bytes", uri, len(goText), len(blText))
			}
			if uri == "ui://otel-desktop-viewer/canvas.html" {
				expectedAppHTML = goText
			}
		}

		// Wait until Go's OTel Collector batch processors flush spans, logs, and metrics, then return the metric UUID.
		lookupMetricUUID := func(t *testing.T, label string, mc *mcpHTTPClient) string {
			t.Helper()
			deadline := time.Now().Add(5 * time.Second)
			var lastTxt string
			sql := "select (select count(*) from spans)::varchar || ':' || (select count(*) from logs)::varchar || ':' || coalesce((select id::varchar from metrics where name = 'http.checkout.duration' limit 1), '')"
			for {
				env, _, err := mc.call(ctx, "tools/call", map[string]any{
					"name":      "query_telemetry",
					"arguments": map[string]any{"sql": sql},
				})
				if err != nil || env.Error != nil {
					t.Fatalf("%s query_telemetry failed: %v / %v", label, err, env.Error)
				}
				var callRes struct {
					Content []struct {
						Text string `json:"text"`
					} `json:"content"`
				}
				if err := json.Unmarshal(env.Result, &callRes); err != nil || len(callRes.Content) == 0 {
					t.Fatalf("%s unmarshal query_telemetry: %v", label, err)
				}
				lastTxt = callRes.Content[0].Text
				if strings.Contains(lastTxt, "2:1:") {
					if match := uuidRegexp.FindString(lastTxt); match != "" {
						return match
					}
				}
				if time.Now().After(deadline) {
					t.Fatalf("%s timed out waiting for seeded spans/logs/metric in query_telemetry output: %s", label, lastTxt)
				}
				time.Sleep(50 * time.Millisecond)
			}
		}
		goMetricID := lookupMetricUUID(t, "go", goMC)
		blMetricID := lookupMetricUUID(t, "blood", blMC)

		// Compare valid multi-block draw_telemetry response between Go and Blood!
		makeValidSpec := func(metricID string) map[string]any {
			return map[string]any{
				"version": 1,
				"title":   "Checkout investigation",
				"mode":    "tabs",
				"blocks": []any{
					map[string]any{
						"kind":  "trace_waterfall",
						"title": "Checkout trace",
						"note":  "DB timeout in child span",
						"ref":   map[string]any{"traceId": traceID, "includeLogs": true},
						"overlay": map[string]any{
							"focusSpanId":      "1111111111111111",
							"highlightSpanIds": []string{"2222222222222222"},
							"fields":           []string{"db.system"},
						},
					},
					map[string]any{
						"kind":  "metric_chart",
						"title": "Checkout latency",
						"ref":   map[string]any{"metricRef": metricID},
						"overlay": map[string]any{
							"view": "heatmap",
						},
					},
					map[string]any{
						"kind":  "overview_bubble",
						"title": "Home overview",
						"ref":   map[string]any{"signal": "home"},
					},
					map[string]any{
						"kind":  "service_map",
						"title": "Service topology",
						"ref":   map[string]any{},
					},
					map[string]any{
						"kind":  "trace_waterfall",
						"title": "Missing trace",
						"ref":   map[string]any{"traceId": "00000000000000000000000000000099"},
					},
				},
			}
		}

		type drawParsed struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			StructuredContent struct {
				Version int    `json:"version"`
				Title   string `json:"title"`
				Mode    string `json:"mode"`
				Blocks  []struct {
					ID             string `json:"id"`
					Kind           string `json:"kind"`
					Status         string `json:"status"`
					Summary        string `json:"summary"`
					TraceWaterfall *struct {
						TraceID    string `json:"traceId"`
						SpanCount  int64  `json:"spanCount"`
						LogCount   int64  `json:"logCount"`
						DurationNs string `json:"durationNs"`
					} `json:"traceWaterfall"`
					MetricChart *struct {
						Name                   string `json:"name"`
						Unit                   string `json:"unit"`
						MetricType             string `json:"metricType"`
						AggregationTemporality string `json:"aggregationTemporality"`
						ServiceName            string `json:"serviceName"`
						SeriesCount            int    `json:"seriesCount"`
						DatapointCount         int64  `json:"datapointCount"`
					} `json:"metricChart"`
					ServiceMap *struct {
						TotalServices int `json:"totalServices"`
					} `json:"serviceMap"`
				} `json:"blocks"`
			} `json:"structuredContent"`
		}

		callDraw := func(t *testing.T, label string, mc *mcpHTTPClient, spec map[string]any) drawParsed {
			t.Helper()
			env, _, err := mc.call(ctx, "tools/call", map[string]any{"name": "draw_telemetry", "arguments": spec})
			if err != nil || env.Error != nil {
				t.Fatalf("%s draw_telemetry rpc failed: %v / %v", label, err, env.Error)
			}
			var out drawParsed
			if err := json.Unmarshal(env.Result, &out); err != nil {
				t.Fatalf("%s unmarshal draw_telemetry: %v (raw=%s)", label, err, string(env.Result))
			}
			return out
		}

		goDraw := callDraw(t, "go", goMC, makeValidSpec(goMetricID))
		blDraw := callDraw(t, "blood", blMC, makeValidSpec(blMetricID))
		if goDraw.IsError || blDraw.IsError {
			t.Fatalf("valid draw_telemetry failed: go=%+v blood=%+v", goDraw, blDraw)
		}
		if goDraw.StructuredContent.Version != blDraw.StructuredContent.Version ||
			goDraw.StructuredContent.Title != blDraw.StructuredContent.Title ||
			goDraw.StructuredContent.Mode != blDraw.StructuredContent.Mode ||
			len(goDraw.StructuredContent.Blocks) != len(blDraw.StructuredContent.Blocks) {
			t.Fatalf("draw_telemetry envelope mismatch:\ngo:    %+v\nblood: %+v", goDraw.StructuredContent, blDraw.StructuredContent)
		}
		for i := range goDraw.StructuredContent.Blocks {
			gb := goDraw.StructuredContent.Blocks[i]
			bb := blDraw.StructuredContent.Blocks[i]
			if gb.ID != bb.ID || gb.Kind != bb.Kind || gb.Status != bb.Status {
				t.Fatalf("block[%d] metadata mismatch: go=(%s,%s,%s) blood=(%s,%s,%s)", i, gb.ID, gb.Kind, gb.Status, bb.ID, bb.Kind, bb.Status)
			}
			// For trace_waterfall, metric_chart, service_map, and empty blocks, summaries match Go identically!
			if gb.Kind != "overview_bubble" && gb.Summary != bb.Summary {
				t.Fatalf("block[%d] (%s) summary mismatch:\ngo:    %q\nblood: %q", i, gb.Kind, gb.Summary, bb.Summary)
			}
		}
		if !reflect.DeepEqual(goDraw.StructuredContent.Blocks[0].TraceWaterfall, blDraw.StructuredContent.Blocks[0].TraceWaterfall) {
			t.Fatalf("traceWaterfall data drift:\ngo:    %+v\nblood: %+v", goDraw.StructuredContent.Blocks[0].TraceWaterfall, blDraw.StructuredContent.Blocks[0].TraceWaterfall)
		}
		if !reflect.DeepEqual(goDraw.StructuredContent.Blocks[1].MetricChart, blDraw.StructuredContent.Blocks[1].MetricChart) {
			t.Fatalf("metricChart data drift:\ngo:    %+v\nblood: %+v", goDraw.StructuredContent.Blocks[1].MetricChart, blDraw.StructuredContent.Blocks[1].MetricChart)
		}
		if goDraw.StructuredContent.Blocks[3].ServiceMap == nil || blDraw.StructuredContent.Blocks[3].ServiceMap == nil ||
			goDraw.StructuredContent.Blocks[3].ServiceMap.TotalServices != blDraw.StructuredContent.Blocks[3].ServiceMap.TotalServices {
			t.Fatalf("serviceMap totalServices drift: go=%+v blood=%+v", goDraw.StructuredContent.Blocks[3].ServiceMap, blDraw.StructuredContent.Blocks[3].ServiceMap)
		}

		// Compare invalid draw_telemetry payloads between live Go and live Blood!
		invalidSpecs := []struct {
			name     string
			args     map[string]any
			wantHint string
		}{
			{"unknown top-level key", map[string]any{"version": 1, "title": "Bad", "padding": "8px", "blocks": []any{}}, `Allowed block kinds: "trace_waterfall"`},
			{"unsupported version", map[string]any{"version": 2, "title": "Bad", "blocks": []any{}}, `set "version": 1`},
			{"invalid mode", map[string]any{"version": 1, "title": "Bad", "mode": "grid", "blocks": []any{}}, `use "stack" or "tabs"`},
			{"unknown kind", map[string]any{"version": 1, "title": "Bad", "blocks": []any{map[string]any{"kind": "pie_chart", "ref": map[string]any{}}}}, `allowed kinds: "trace_waterfall"`},
			{"bad traceId", map[string]any{"version": 1, "title": "Bad", "blocks": []any{map[string]any{"kind": "trace_waterfall", "ref": map[string]any{"traceId": "short"}}}}, `trace_waterfall expects ref:`},
			{"too many overlay fields", map[string]any{"version": 1, "title": "Bad", "blocks": []any{map[string]any{"kind": "trace_waterfall", "ref": map[string]any{"traceId": traceID}, "overlay": map[string]any{"fields": []string{"a", "b", "c", "d", "e", "f", "g"}}}}}, `at most 6 span or attribute keys`},
			{"bad metricRef", map[string]any{"version": 1, "title": "Bad", "blocks": []any{map[string]any{"kind": "metric_chart", "ref": map[string]any{"metricRef": "not-uuid"}}}}, `discover_telemetry`},
			{"inverted timestamps", map[string]any{"version": 1, "title": "Bad", "blocks": []any{map[string]any{"kind": "metric_chart", "ref": map[string]any{"metricRef": goMetricID, "startTime": "2026-10-02T09:00:00Z", "endTime": "2026-10-02T08:00:00Z"}}}}, `metric_chart expects ref:`},
			{"negative activeStepIndex", map[string]any{"version": 1, "title": "Bad", "blocks": []any{map[string]any{"kind": "eval_step_chart", "ref": map[string]any{"runIds": []string{"33333333-3333-3333-3333-333333333331"}, "caseId": "c1"}, "overlay": map[string]any{"activeStepIndex": -1}}}}, `eval_step_chart expects ref:`},
		}
		for _, tc := range invalidSpecs {
			t.Run("invalid_"+tc.name, func(t *testing.T) {
				goBad := callDraw(t, "go", goMC, tc.args)
				blBad := callDraw(t, "blood", blMC, tc.args)
				if !goBad.IsError || !blBad.IsError {
					t.Fatalf("expected isError=true on both Go (%v) and Blood (%v)", goBad.IsError, blBad.IsError)
				}
				if len(goBad.Content) == 0 || !strings.Contains(goBad.Content[0].Text, tc.wantHint) {
					t.Fatalf("Go error missing hint %q: %+v", tc.wantHint, goBad.Content)
				}
				if len(blBad.Content) == 0 || !strings.Contains(blBad.Content[0].Text, tc.wantHint) {
					t.Fatalf("Blood error missing hint %q: %+v", tc.wantHint, blBad.Content)
				}
			})
		}

		// 3. Also verify Blood `mcp` stdio subcommand serves resources/list, resources/read (exact mcp-app.html), and draw_telemetry!
		stopBl()
		stdioCmd := exec.CommandContext(ctx, bloodBin, "mcp", "--db", blDB, "--ddl-dir", ddlDir)
		stdinLines := strings.Join([]string{
			`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{"extensions":{"io.modelcontextprotocol/ui":{"mimeTypes":["text/html;profile=mcp-app"]}}}}}`,
			`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
			`{"jsonrpc":"2.0","id":2,"method":"resources/list"}`,
			`{"jsonrpc":"2.0","id":3,"method":"resources/read","params":{"uri":"ui://otel-desktop-viewer/canvas.html"}}`,
			fmt.Sprintf(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"draw_telemetry","arguments":{"version":1,"title":"Stdio test","blocks":[{"kind":"trace_waterfall","ref":{"traceId":"%s"}}]}}}`, traceID),
		}, "\n") + "\n"
		stdioCmd.Stdin = strings.NewReader(stdinLines)
		var stdioOut, stdioErr bytes.Buffer
		stdioCmd.Stdout = &stdioOut
		stdioCmd.Stderr = &stdioErr
		if err := stdioCmd.Run(); err != nil {
			t.Fatalf("blood mcp stdio failed: %v\nstderr:\n%s", err, stdioErr.String())
		}
		outLines := strings.Split(strings.TrimSpace(stdioOut.String()), "\n")
		if len(outLines) != 4 {
			t.Fatalf("expected 4 stdio JSON-RPC responses, got %d (stderr=%s)", len(outLines), stdioErr.String())
		}
		var stdioAppEnv jsonRPCEnvelope
		if err := json.Unmarshal([]byte(outLines[2]), &stdioAppEnv); err != nil || stdioAppEnv.Error != nil {
			t.Fatalf("stdio resources/read failed: %v / %v", err, stdioAppEnv.Error)
		}
		var stdioAppRes struct {
			Contents []struct {
				MIMEType string `json:"mimeType"`
				Text     string `json:"text"`
			} `json:"contents"`
		}
		if err := json.Unmarshal(stdioAppEnv.Result, &stdioAppRes); err != nil || len(stdioAppRes.Contents) != 1 {
			t.Fatalf("stdio unmarshal resources/read: %v", err)
		}
		if stdioAppRes.Contents[0].MIMEType != "text/html;profile=mcp-app" || stdioAppRes.Contents[0].Text != expectedAppHTML {
			t.Fatalf("stdio resources/read canvas.html mismatch: mime=%q len=%d wantLen=%d",
				stdioAppRes.Contents[0].MIMEType, len(stdioAppRes.Contents[0].Text), len(expectedAppHTML))
		}
		var stdioDrawEnv jsonRPCEnvelope
		if err := json.Unmarshal([]byte(outLines[3]), &stdioDrawEnv); err != nil || stdioDrawEnv.Error != nil {
			t.Fatalf("stdio draw_telemetry failed: %v / %v", err, stdioDrawEnv.Error)
		}
		if !strings.Contains(string(stdioDrawEnv.Result), "Trace 01020304, 2 spans") {
			t.Fatalf("stdio draw_telemetry missing expected summary: %s", string(stdioDrawEnv.Result))
		}
	})
}

// Keep unused os import check satisfied if needed.
var _ = os.Stat
