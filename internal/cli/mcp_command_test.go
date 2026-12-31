package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/mcpserver"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/settings"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMCPCommandHelp(t *testing.T) {
	cmd := newMCPCommand(http.DefaultClient, "0.10.0")
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"--help"})
	require.NoError(t, cmd.Execute())
	assert.Contains(t, out.String(), "--allowed-host")
	assert.Contains(t, out.String(), "--endpoint")
	assert.Contains(t, out.String(), "--db")
	assert.Contains(t, out.String(), "--browser-port")
	assert.Contains(t, out.String(), "stdio")
	assert.NotContains(t, out.String(), `(default "http://localhost:8000")`)
}

func TestMCPCommandRejectsEmptyEndpoint(t *testing.T) {
	cmd := newMCPCommand(http.DefaultClient, "0.10.0")
	cmd.SetArgs([]string{"--endpoint", ""})
	err := cmd.Execute()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "URL cannot be empty")
}

func TestMCPCommandRejectsInvalidAllowedHost(t *testing.T) {
	for _, bad := range []string{"", "*", "http://otel.internal", "otel.internal:8000", "a,,b"} {
		t.Run(bad, func(t *testing.T) {
			cmd := newMCPCommand(http.DefaultClient, "0.10.0")
			cmd.SetArgs([]string{"--allowed-host", bad})
			err := cmd.Execute()
			require.Error(t, err)
			assert.Contains(t, err.Error(), "--allowed-host")
		})
	}
}

func TestRunMCPStdioViaHTTPProxy(t *testing.T) {
	traceID := "00000000000000000000000000000002"
	viewer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/data/getTraceView":
			w.Header().Set("Content-Type", "application/vnd.apache.arrow.stream")
			w.Header().Set("X-Arrow-Rows", "1")
			_, _ = w.Write([]byte("proxied-arrow-bytes"))
		case "/rpc":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"trace":{"traceId":"` + traceID + `","spanCount":2,"logCount":0,"durationNs":"150000000"},"spans":[]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer viewer.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	errCh := make(chan error, 1)
	go func() {
		errCh <- runMCPStdio(ctx, viewer.Client(), viewer.URL, "0.10.0", serverTransport)
	}()

	client := mcp.NewClient(&mcp.Implementation{Name: "cli-test", Version: "0.0.1"}, &mcp.ClientOptions{
		Capabilities: &mcp.ClientCapabilities{
			Extensions: map[string]any{
				"io.modelcontextprotocol/ui": map[string]any{
					"mimeTypes": []string{"text/html;profile=mcp-app"},
				},
			},
		},
	})
	session, err := client.Connect(ctx, clientTransport, nil)
	require.NoError(t, err)

	res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: mcpserver.ToolDraw,
		Arguments: map[string]any{
			"version": 1,
			"title":   "Docker proxy test",
			"blocks": []any{
				map[string]any{
					"kind": "trace_waterfall",
					"ref":  map[string]any{"traceId": traceID},
				},
			},
		},
	})
	require.NoError(t, err)
	assert.False(t, res.IsError)

	rawSC, err := json.Marshal(res.StructuredContent)
	require.NoError(t, err)
	var resolved mcpserver.ResolvedIllustration
	require.NoError(t, json.Unmarshal(rawSC, &resolved))
	require.Len(t, resolved.Blocks, 1)
	assert.Equal(t, mcpserver.StatusOK, resolved.Blocks[0].Status)
	assert.Equal(t, int64(2), resolved.Blocks[0].TraceWaterfall.SpanCount)

	require.NoError(t, session.Close())
	cancel()
	<-errCh
}

func TestMCPAutostartAttachesAndIsolates(t *testing.T) {
	t.Run("attaches to existing viewer on configured port without db flag", func(t *testing.T) {
		appData := t.TempDir()
		require.NoError(t, os.Chmod(appData, 0o700))
		t.Setenv(settings.AppDataDirEnv, appData)

		fakeViewer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/api/databases":
				_, _ = w.Write([]byte(`{"managed":false,"active":"demo.duckdb","databases":[]}`))
			case "/api/import-config":
				_, _ = w.Write([]byte(`{"otlpHttpPort":4318}`))
			default:
				http.NotFound(w, r)
			}
		}))
		defer fakeViewer.Close()

		parsed, err := url.Parse(fakeViewer.URL)
		require.NoError(t, err)
		port, err := strconv.Atoi(parsed.Port())
		require.NoError(t, err)
		host := parsed.Hostname()

		used := map[int]bool{port: true}
		httpPort, err := pickFreeTCPPort(host, used)
		require.NoError(t, err)
		used[httpPort] = true
		grpcPort, err := pickFreeTCPPort(host, used)
		require.NoError(t, err)

		require.NoError(t, settings.SaveFile(settings.FilePath(appData), settings.FileValues{
			Host:        &host,
			BrowserPort: &port,
			HTTPPort:    &httpPort,
			GRPCPort:    &grpcPort,
		}))

		target, err := ensureMCPViewer(context.Background(), mcpAutostartOptions{
			SettingsPath:   settings.FilePath(appData),
			ExecutablePath: "/nonexistent/should-not-spawn",
			StartupTimeout: time.Second,
		})
		require.NoError(t, err)
		assert.Equal(t, viewerEndpointURL(host, port), target)
	})

	t.Run("cold autostart spawns detached viewer, reuses same PID, and isolates separate db", func(t *testing.T) {
		if testing.Short() {
			t.Skip("skipping subprocess autostart test in -short mode")
		}
		binDir := t.TempDir()
		binPath := filepath.Join(binDir, "otel-desktop-viewer")
		if runtime.GOOS == "windows" {
			binPath += ".exe"
		}
		buildCmd := exec.Command("go", "build", "-o", binPath, "../..")
		out, err := buildCmd.CombinedOutput()
		require.NoError(t, err, "go build failed: %s", string(out))

		appData := t.TempDir()
		require.NoError(t, os.Chmod(appData, 0o700))
		t.Setenv(settings.AppDataDirEnv, appData)

		host := "127.0.0.1"
		used := map[int]bool{}
		browserPort, err := pickFreeTCPPort(host, used)
		require.NoError(t, err)
		used[browserPort] = true
		httpPort, err := pickFreeTCPPort(host, used)
		require.NoError(t, err)
		used[httpPort] = true
		grpcPort, err := pickFreeTCPPort(host, used)
		require.NoError(t, err)

		require.NoError(t, settings.SaveFile(settings.FilePath(appData), settings.FileValues{
			Host:        &host,
			BrowserPort: &browserPort,
			HTTPPort:    &httpPort,
			GRPCPort:    &grpcPort,
		}))

		dbA := filepath.Join(t.TempDir(), "a.duckdb")
		dbB := filepath.Join(t.TempDir(), "b.duckdb")
		idA, err := settings.StorageID(appData, dbA)
		require.NoError(t, err)
		idB, err := settings.StorageID(appData, dbB)
		require.NoError(t, err)

		killRecorded := func(storageID string) {
			recPath := filepath.Join(appData, settings.SettingsDirName, "mcp-autostart-"+storageID[:32]+".json")
			if rec, ok := readMCPAutostartRecord(recPath); ok && rec.PID > 0 {
				if proc, perr := os.FindProcess(rec.PID); perr == nil {
					_ = proc.Kill()
					_, _ = proc.Wait()
				}
			}
		}
		t.Cleanup(func() {
			killRecorded(idA)
			killRecorded(idB)
		})

		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()

		// 1. Cold start for DB A.
		urlA1, err := ensureMCPViewer(ctx, mcpAutostartOptions{
			DB:             dbA,
			DBSet:          true,
			SettingsPath:   settings.FilePath(appData),
			ExecutablePath: binPath,
		})
		require.NoError(t, err)
		recA1, ok := readMCPAutostartRecord(filepath.Join(appData, settings.SettingsDirName, "mcp-autostart-"+idA[:32]+".json"))
		require.True(t, ok)
		assert.Equal(t, idA, recA1.StorageID)
		assert.Equal(t, urlA1, recA1.URL)
		assert.Greater(t, recA1.PID, 0)

		// 2. Second request for DB A reuses the same PID and URL.
		urlA2, err := ensureMCPViewer(ctx, mcpAutostartOptions{
			DB:             dbA,
			DBSet:          true,
			SettingsPath:   settings.FilePath(appData),
			ExecutablePath: binPath,
		})
		require.NoError(t, err)
		assert.Equal(t, urlA1, urlA2)
		recA2, ok := readMCPAutostartRecord(filepath.Join(appData, settings.SettingsDirName, "mcp-autostart-"+idA[:32]+".json"))
		require.True(t, ok)
		assert.Equal(t, recA1.PID, recA2.PID)

		// 3. Separate DB B spawns an isolated viewer on a different port.
		urlB, err := ensureMCPViewer(ctx, mcpAutostartOptions{
			DB:             dbB,
			DBSet:          true,
			SettingsPath:   settings.FilePath(appData),
			ExecutablePath: binPath,
		})
		require.NoError(t, err)
		assert.NotEqual(t, urlA1, urlB)
		recB, ok := readMCPAutostartRecord(filepath.Join(appData, settings.SettingsDirName, "mcp-autostart-"+idB[:32]+".json"))
		require.True(t, ok)
		assert.Equal(t, idB, recB.StorageID)
		assert.NotEqual(t, recA1.PID, recB.PID)

		// 4. Verify real MCP stdio transport against the spawned viewer emits only valid JSON-RPC.
		client := mcp.NewClient(&mcp.Implementation{Name: "autostart-test", Version: "0.0.1"}, nil)
		transport := &mcp.CommandTransport{
			Command: exec.Command(binPath, "mcp", "--db", dbA),
		}
		transport.Command.Env = buildChildEnv(appData)
		session, err := client.Connect(ctx, transport, nil)
		require.NoError(t, err)
		defer session.Close()

		res, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      mcpserver.ToolDiscover,
			Arguments: map[string]any{},
		})
		require.NoError(t, err)
		assert.False(t, res.IsError)
	})
}

type repeatByteReader struct {
	b         byte
	remaining int64
}

func (r *repeatByteReader) Read(p []byte) (int, error) {
	if r.remaining <= 0 {
		return 0, io.EOF
	}
	n := int64(len(p))
	if n > r.remaining {
		n = r.remaining
	}
	for i := int64(0); i < n; i++ {
		p[i] = r.b
	}
	r.remaining -= n
	return int(n), nil
}

func TestHTTPDataSourceHardeningAndNotFound(t *testing.T) {
	t.Run("does not follow redirects when given nil or default client", func(t *testing.T) {
		var targetHit bool
		target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			targetHit = true
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"ok":true}}`))
		}))
		defer target.Close()

		redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, target.URL+r.URL.Path, http.StatusFound)
		}))
		defer redirector.Close()

		for _, tc := range []struct {
			name   string
			client *http.Client
		}{
			{name: "nil client", client: nil},
			{name: "default client", client: http.DefaultClient},
		} {
			t.Run(tc.name, func(t *testing.T) {
				targetHit = false
				ds := mcpserver.NewHTTPDataSource(redirector.URL, tc.client)
				_, err := ds.CallRPC(context.Background(), "getStats", []any{})
				require.Error(t, err)
				assert.False(t, targetHit, "must not follow HTTP redirect")
				assert.Nil(t, http.DefaultClient.CheckRedirect, "must not mutate http.DefaultClient")
				assert.Zero(t, http.DefaultClient.Timeout, "must not mutate http.DefaultClient timeout")
			})
		}
	})

	t.Run("maps only genuine record-not-found RPC codes and Arrow 404 to ErrNotFound", func(t *testing.T) {
		notFoundCodes := []int{-32001, -32002, -32003, -32012, -32014, -32017, -32023}
		for _, code := range notFoundCodes {
			ds := mcpserver.NewHTTPDataSource("http://viewer.local", &http.Client{
				Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					body := `{"jsonrpc":"2.0","id":1,"error":{"code":` + strconv.Itoa(code) + `,"message":"missing"}}`
					return &http.Response{
						StatusCode: http.StatusOK,
						Status:     "200 OK",
						Header:     make(http.Header),
						Body:       io.NopCloser(strings.NewReader(body)),
					}, nil
				}),
			})
			_, err := ds.CallRPC(context.Background(), "getTrace", map[string]any{})
			require.Error(t, err, "code %d should fail", code)
			assert.True(t, errors.Is(err, mcpserver.ErrNotFound), "code %d should map to ErrNotFound, got %v", code, err)
		}

		// DuckDB/SQL error mentioning "not found" must NOT map to ErrNotFound.
		for _, tc := range []struct {
			name string
			code int
			msg  string
		}{
			{name: "invalid query with not found message", code: -32007, msg: "Binder Error: column foo not found in FROM clause"},
			{name: "method not found", code: -32601, msg: "Method not found"},
			{name: "internal error with not found message", code: -32603, msg: "table not found"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				ds := mcpserver.NewHTTPDataSource("http://viewer.local", &http.Client{
					Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
						body := `{"jsonrpc":"2.0","id":1,"error":{"code":` + strconv.Itoa(tc.code) + `,"message":"` + tc.msg + `"}}`
						return &http.Response{
							StatusCode: http.StatusOK,
							Status:     "200 OK",
							Header:     make(http.Header),
							Body:       io.NopCloser(strings.NewReader(body)),
						}, nil
					}),
				})
				_, err := ds.CallRPC(context.Background(), "query", map[string]any{"sql": "select 1"})
				require.Error(t, err)
				assert.False(t, errors.Is(err, mcpserver.ErrNotFound), "code %d must not map to ErrNotFound", tc.code)
				assert.Contains(t, err.Error(), strconv.Itoa(tc.code))
			})
		}

		// ReadArrow maps HTTP 404 to ErrNotFound.
		arrowDS := mcpserver.NewHTTPDataSource("http://viewer.local", &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusNotFound,
					Status:     "404 Not Found",
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader("missing")),
				}, nil
			}),
		})
		_, _, err := arrowDS.ReadArrow(context.Background(), "getTraceView", map[string]any{})
		require.Error(t, err)
		assert.True(t, errors.Is(err, mcpserver.ErrNotFound))
	})

	t.Run("rejects oversized RPC and Arrow responses", func(t *testing.T) {
		rpcDS := mcpserver.NewHTTPDataSource("http://viewer.local", &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK,
					Status:     "200 OK",
					Header:     make(http.Header),
					Body:       io.NopCloser(&repeatByteReader{b: 'a', remaining: (16 << 20) + 1}),
				}, nil
			}),
		})
		_, err := rpcDS.CallRPC(context.Background(), "query", map[string]any{})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "exceeds")

		arrowDS := mcpserver.NewHTTPDataSource("http://viewer.local", &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK,
					Status:     "200 OK",
					Header:     make(http.Header),
					Body:       io.NopCloser(&repeatByteReader{b: 'b', remaining: (64 << 20) + 1}),
				}, nil
			}),
		})
		_, _, err = arrowDS.ReadArrow(context.Background(), "getTraceView", map[string]any{})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "exceeds")
	})
}

func TestMCPAutostartHardening(t *testing.T) {
	t.Run("resolveMCPAppDataDir absolutizes relative settings path", func(t *testing.T) {
		rel := filepath.Join("my-app", settings.SettingsDirName, "settings.json")
		wantFile, err := filepath.Abs(rel)
		require.NoError(t, err)
		wantAppData := filepath.Dir(filepath.Dir(wantFile))

		gotAppData, gotFile, err := resolveMCPAppDataDir(rel)
		require.NoError(t, err)
		assert.Equal(t, wantAppData, gotAppData)
		assert.Equal(t, wantFile, gotFile)
		assert.True(t, filepath.IsAbs(gotAppData))
		assert.True(t, filepath.IsAbs(gotFile))
	})

	t.Run("probeClient does not follow redirects", func(t *testing.T) {
		appData := t.TempDir()
		require.NoError(t, os.Chmod(appData, 0o700))
		t.Setenv(settings.AppDataDirEnv, appData)

		var redirectTargetHit bool
		target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			redirectTargetHit = true
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/api/databases":
				_, _ = w.Write([]byte(`{"managed":false,"active":"demo.duckdb","databases":[]}`))
			case "/api/import-config":
				_, _ = w.Write([]byte(`{"otlpHttpPort":4318}`))
			default:
				http.NotFound(w, r)
			}
		}))
		defer target.Close()

		redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, target.URL+r.URL.Path, http.StatusFound)
		}))
		defer redirector.Close()

		parsed, err := url.Parse(redirector.URL)
		require.NoError(t, err)
		port, err := strconv.Atoi(parsed.Port())
		require.NoError(t, err)
		host := parsed.Hostname()

		used := map[int]bool{port: true}
		httpPort, err := pickFreeTCPPort(host, used)
		require.NoError(t, err)
		used[httpPort] = true
		grpcPort, err := pickFreeTCPPort(host, used)
		require.NoError(t, err)

		require.NoError(t, settings.SaveFile(settings.FilePath(appData), settings.FileValues{
			Host:        &host,
			BrowserPort: &port,
			HTTPPort:    &httpPort,
			GRPCPort:    &grpcPort,
		}))

		_, err = ensureMCPViewer(context.Background(), mcpAutostartOptions{
			SettingsPath:   settings.FilePath(appData),
			ExecutablePath: "/nonexistent/should-not-spawn",
			StartupTimeout: time.Second,
		})
		require.Error(t, err)
		assert.False(t, redirectTargetHit, "probeClient must not follow HTTP redirects")
	})

	t.Run("reserveViewerPorts holds distinct listeners open until close", func(t *testing.T) {
		ports, err := reserveViewerPorts("127.0.0.1", 0, 0, 0, false, false, false)
		require.NoError(t, err)
		defer ports.close()
		assert.NotEqual(t, ports.browserPort, ports.httpPort)
		assert.NotEqual(t, ports.browserPort, ports.grpcPort)
		assert.NotEqual(t, ports.httpPort, ports.grpcPort)
		assert.Len(t, ports.listeners, 3)
	})

	t.Run("retries spawn once when child exits immediately before ready", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("shell script helper test is Unix-only")
		}
		appData := t.TempDir()
		require.NoError(t, os.Chmod(appData, 0o700))
		t.Setenv(settings.AppDataDirEnv, appData)

		host := "127.0.0.1"
		used := map[int]bool{}
		browserPort, err := pickFreeTCPPort(host, used)
		require.NoError(t, err)
		used[browserPort] = true
		httpPort, err := pickFreeTCPPort(host, used)
		require.NoError(t, err)
		used[httpPort] = true
		grpcPort, err := pickFreeTCPPort(host, used)
		require.NoError(t, err)
		require.NoError(t, settings.SaveFile(settings.FilePath(appData), settings.FileValues{
			Host:        &host,
			BrowserPort: &browserPort,
			HTTPPort:    &httpPort,
			GRPCPort:    &grpcPort,
		}))

		attemptsFile := filepath.Join(t.TempDir(), "attempts.txt")
		scriptPath := filepath.Join(t.TempDir(), "fake-viewer.sh")
		script := "#!/bin/sh\necho attempt >> " + strconv.Quote(attemptsFile) + "\nexit 1\n"
		require.NoError(t, os.WriteFile(scriptPath, []byte(script), 0o700))

		_, err = ensureMCPViewer(context.Background(), mcpAutostartOptions{
			SettingsPath:   settings.FilePath(appData),
			ExecutablePath: scriptPath,
			StartupTimeout: 2 * time.Second,
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "exited before ready")

		rawAttempts, rerr := os.ReadFile(attemptsFile)
		require.NoError(t, rerr)
		lines := strings.Split(strings.TrimSpace(string(rawAttempts)), "\n")
		assert.Len(t, lines, 2, "expected one retry after immediate child exit")
	})

	t.Run("forwards repeatable --allowed-host flags to autostarted viewer", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("shell script helper test is Unix-only")
		}
		appData := t.TempDir()
		require.NoError(t, os.Chmod(appData, 0o700))
		t.Setenv(settings.AppDataDirEnv, appData)

		host := "127.0.0.1"
		used := map[int]bool{}
		browserPort, err := pickFreeTCPPort(host, used)
		require.NoError(t, err)
		used[browserPort] = true
		httpPort, err := pickFreeTCPPort(host, used)
		require.NoError(t, err)
		used[httpPort] = true
		grpcPort, err := pickFreeTCPPort(host, used)
		require.NoError(t, err)
		require.NoError(t, settings.SaveFile(settings.FilePath(appData), settings.FileValues{
			Host:        &host,
			BrowserPort: &browserPort,
			HTTPPort:    &httpPort,
			GRPCPort:    &grpcPort,
		}))

		argsFile := filepath.Join(t.TempDir(), "args.txt")
		scriptPath := filepath.Join(t.TempDir(), "record-args.sh")
		script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + strconv.Quote(argsFile) + "\nexit 1\n"
		require.NoError(t, os.WriteFile(scriptPath, []byte(script), 0o700))

		_, err = ensureMCPViewer(context.Background(), mcpAutostartOptions{
			AllowedHosts:   []string{"otel.internal", ".ts.net"},
			SettingsPath:   settings.FilePath(appData),
			ExecutablePath: scriptPath,
			StartupTimeout: 2 * time.Second,
		})
		require.Error(t, err)

		rawArgs, rerr := os.ReadFile(argsFile)
		require.NoError(t, rerr)
		gotArgs := strings.Split(strings.TrimSpace(string(rawArgs)), "\n")
		wantAllowedArgs := []string{"--allowed-host", "otel.internal", "--allowed-host", ".ts.net"}
		found := false
		for i := 0; i+len(wantAllowedArgs) <= len(gotArgs); i++ {
			if slices.Equal(gotArgs[i:i+len(wantAllowedArgs)], wantAllowedArgs) {
				found = true
				break
			}
		}
		assert.True(t, found, "expected contiguous %v in %v", wantAllowedArgs, gotArgs)
	})

	t.Run("rejects invalid AllowedHosts before spawning child", func(t *testing.T) {
		_, err := ensureMCPViewer(context.Background(), mcpAutostartOptions{
			AllowedHosts:   []string{"http://bad.example"},
			SettingsPath:   filepath.Join(t.TempDir(), settings.SettingsDirName, "settings.json"),
			ExecutablePath: "/nonexistent/should-not-spawn",
			StartupTimeout: time.Second,
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "--allowed-host")
	})
}

func TestRunMCPStdioUsesLocalTimezone(t *testing.T) {
	metricRef := "11111111-2222-3333-4444-555555555555"
	seriesRef := "aaaaaaaa-0000-0000-0000-000000000001"
	var gotOffset int64
	viewer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rpc":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"metricRef":"` + metricRef + `","name":"m","unit":"ms","metricType":"Sum","aggregationTemporalityCode":1,"resource":{"attributes":{"service.name":"svc"}},"series":[{"seriesRef":"` + seriesRef + `","datapointCount":1}]}}`))
		case "/api/data/getMetricView":
			var params struct {
				TZOffsetNs int64 `json:"tzOffsetNs"`
			}
			_ = json.NewDecoder(r.Body).Decode(&params)
			gotOffset = params.TZOffsetNs
			w.Header().Set("Content-Type", "application/vnd.apache.arrow.stream")
			w.Header().Set("X-Arrow-Rows", "1")
			_, _ = w.Write([]byte("metric-arrow"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer viewer.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	errCh := make(chan error, 1)
	go func() {
		errCh <- runMCPStdio(ctx, viewer.Client(), viewer.URL, "0.10.0", serverTransport)
	}()

	client := mcp.NewClient(&mcp.Implementation{Name: "cli-tz-test", Version: "0.0.1"}, &mcp.ClientOptions{
		Capabilities: &mcp.ClientCapabilities{
			Extensions: map[string]any{
				"io.modelcontextprotocol/ui": map[string]any{
					"mimeTypes": []string{"text/html;profile=mcp-app"},
				},
			},
		},
	})
	session, err := client.Connect(ctx, clientTransport, nil)
	require.NoError(t, err)

	_, err = session.CallTool(ctx, &mcp.CallToolParams{
		Name: mcpserver.ToolDraw,
		Arguments: map[string]any{
			"version": 1,
			"title":   "TZ check",
			"blocks": []any{
				map[string]any{
					"kind": "metric_chart",
					"ref":  map[string]any{"metricRef": metricRef},
				},
			},
		},
	})
	require.NoError(t, err)

	_, wantOffsetSec := time.Now().Zone()
	assert.Equal(t, int64(wantOffsetSec)*1_000_000_000, gotOffset)

	require.NoError(t, session.Close())
	cancel()
	<-errCh
}
