package duckdbextension

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/component/componenttest"
	"go.opentelemetry.io/collector/extension/extensiontest"
)

func TestDuckDBExtensionWiresAllowedHostsToHTTPServer(t *testing.T) {
	ctx := context.Background()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := ln.Addr().String()
	require.NoError(t, ln.Close())

	factory := NewFactory()
	cfg := factory.CreateDefaultConfig().(*Config)
	cfg.Endpoint = addr
	cfg.Db = filepath.Join(t.TempDir(), "allowed-hosts.duckdb")
	cfg.DbMaxSize = "0"
	cfg.AllowedHosts = []string{"otel.internal, .ts.net"}
	require.NoError(t, cfg.Validate())

	ext, err := factory.Create(ctx, extensiontest.NewNopSettings(Type), cfg)
	require.NoError(t, err)
	require.NoError(t, ext.Start(ctx, componenttest.NewNopHost()))
	t.Cleanup(func() { require.NoError(t, ext.Shutdown(context.Background())) })

	client := &http.Client{}
	rpcBody := `{"jsonrpc":"2.0","id":1,"method":"getStats","params":[]}`

	t.Run("allows configured exact Host and suffix Host", func(t *testing.T) {
		for _, host := range []string{"otel.internal", "viewer.tail123.ts.net:443"} {
			req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/api/databases", nil)
			require.NoError(t, reqErr)
			req.Host = host
			resp, doErr := client.Do(req)
			require.NoError(t, doErr)
			resp.Body.Close()
			assert.Equal(t, http.StatusOK, resp.StatusCode, "host=%s", host)
		}
	})

	t.Run("allows TLS reverse-proxy Origin matching configured AllowedHosts", func(t *testing.T) {
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+addr+"/rpc", strings.NewReader(rpcBody))
		require.NoError(t, reqErr)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "https://viewer.tail123.ts.net")
		resp, doErr := client.Do(req)
		require.NoError(t, doErr)
		resp.Body.Close()
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, "https://viewer.tail123.ts.net", resp.Header.Get("Access-Control-Allow-Origin"))
	})

	t.Run("rejects unconfigured Host", func(t *testing.T) {
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/api/databases", nil)
		require.NoError(t, reqErr)
		req.Host = "evil.example:8000"
		resp, doErr := client.Do(req)
		require.NoError(t, doErr)
		resp.Body.Close()
		assert.Equal(t, http.StatusForbidden, resp.StatusCode)
		assert.Equal(t, "nosniff", resp.Header.Get("X-Content-Type-Options"))
	})
}

func TestDuckDBExtensionStartRejectsInvalidAllowedHostsBeforeStoreInit(t *testing.T) {
	ctx := context.Background()
	managedDir := t.TempDir()

	factory := NewFactory()
	cfg := factory.CreateDefaultConfig().(*Config)
	cfg.Endpoint = "127.0.0.1:0"
	cfg.ManagedDir = managedDir
	cfg.AllowedHosts = []string{"http://bad.example"}

	ext, err := newDuckDBExtension(cfg, extensiontest.NewNopSettings(Type).TelemetrySettings, "")
	require.NoError(t, err)

	err = ext.Start(ctx, componenttest.NewNopHost())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "schemes are not allowed")

	entries, readErr := os.ReadDir(managedDir)
	require.NoError(t, readErr)
	assert.Empty(t, entries, "invalid AllowedHosts must fail before creating a store or mutating managed selection")
}
