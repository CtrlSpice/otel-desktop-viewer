package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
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
			recPath := filepath.Join(appData, settings.SettingsDirName, "mcp-autostart-"+storageID[:16]+".json")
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
		recA1, ok := readMCPAutostartRecord(filepath.Join(appData, settings.SettingsDirName, "mcp-autostart-"+idA[:16]+".json"))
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
		recA2, ok := readMCPAutostartRecord(filepath.Join(appData, settings.SettingsDirName, "mcp-autostart-"+idA[:16]+".json"))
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
		recB, ok := readMCPAutostartRecord(filepath.Join(appData, settings.SettingsDirName, "mcp-autostart-"+idB[:16]+".json"))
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
