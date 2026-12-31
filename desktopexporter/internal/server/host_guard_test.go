package server

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/storetest"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/hostguard"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestParseHostHeaderAndValidPort(t *testing.T) {
	t.Run("valid ports", func(t *testing.T) {
		for _, port := range []string{"1", "80", "443", "8000", "65535"} {
			assert.True(t, hostguard.IsValidPort(port), "port=%q", port)
		}
	})

	t.Run("invalid ports", func(t *testing.T) {
		for _, port := range []string{
			"",
			"0",
			"08000",
			"00080",
			"+8000",
			"-1",
			"65536",
			"99999",
			"100000",
			"abc",
			"80 ",
			" 80",
			"80\t",
		} {
			assert.False(t, hostguard.IsValidPort(port), "port=%q", port)
		}
	})

	t.Run("valid host headers", func(t *testing.T) {
		for _, tc := range []struct {
			raw      string
			wantHost string
			wantPort string
		}{
			{"localhost", "localhost", ""},
			{"localhost:8000", "localhost", "8000"},
			{"LOCALHOST:8000", "localhost", "8000"},
			{"LocalHost", "localhost", ""},
			{"127.0.0.1", "127.0.0.1", ""},
			{"127.0.0.1:1", "127.0.0.1", "1"},
			{"127.0.0.1:65535", "127.0.0.1", "65535"},
			{"[::1]", "::1", ""},
			{"[::1]:8000", "::1", "8000"},
			{"[0:0:0:0:0:0:0:1]:8000", "::1", "8000"},
			{"[FD00::1]:8000", "fd00::1", "8000"},
			{"[fd00:0:0:0:0:0:0:1]", "fd00::1", ""},
			{"192.168.1.50:8000", "192.168.1.50", "8000"},
			{"dev-box.local:8000", "dev-box.local", "8000"},
		} {
			gotHost, gotPort, ok := hostguard.ParseHostPort(tc.raw)
			assert.True(t, ok, "raw=%q", tc.raw)
			assert.Equal(t, tc.wantHost, gotHost, "raw=%q", tc.raw)
			assert.Equal(t, tc.wantPort, gotPort, "raw=%q", tc.raw)
		}
	})

	t.Run("invalid host headers", func(t *testing.T) {
		for _, raw := range []string{
			"",
			" ",
			" localhost:8000",
			"localhost:8000 ",
			"localhost\t:8000",
			"localhost:8000\r\n",
			"local host:8000",
			"localhost\x00:8000",
			"localhost.",
			"localhost.:8000",
			".localhost:8000",
			"127.0.0.1.",
			"127.0.0.1.:8000",
			"local..host:8000",
			".",
			"..",
			"user@localhost:8000",
			"user:pass@localhost:8000",
			"localhost@evil.example:8000",
			"evil.example@localhost:8000",
			"localhost/mcp",
			"localhost\\mcp",
			"localhost?a=1",
			"localhost#frag",
			"localhost:8000,evil.example:8000",
			"localhost:8000;evil.example:8000",
			"http://localhost:8000",
			"localhost:",
			"localhost:0",
			"localhost:08000",
			"localhost:+8000",
			"localhost:-1",
			"localhost:65536",
			"localhost:99999",
			"localhost:abc",
			"localhost:80:80",
			"::1",
			"::1:8000",
			"[]",
			"[]:8000",
			"[::1",
			"::1]",
			"[::1]:",
			"[::1]:0",
			"[::1]:08000",
			"[::1]:+8000",
			"[::1]:65536",
			"[::1]foo",
			"[::1][::1]",
			"[localhost]",
			"[localhost]:8000",
			"[127.0.0.1]",
			"[127.0.0.1]:8000",
			"[::ffff:127.0.0.1]:8000",
			"[::1%lo0]:8000",
			"[::1%25lo0]:8000",
			"0.0.0.0",
			"0.0.0.0:8000",
			"[::]",
			"[::]:8000",
			"[0:0:0:0:0:0:0:0]:8000",
			"0",
			"0:8000",
			"0.0",
			"0.0:8000",
			"0x0",
			"0x0:8000",
			"0000.0.0.0",
			"0000.0.0.0:8000",
			"127.1",
			"127.1:8000",
			"0177.0.0.1",
			"0177.0.0.1:8000",
			"0x7f000001",
			"0x7f000001:8000",
			"2130706433",
			"2130706433:8000",
			"0x7f.0.0.1",
			"0x7f.0.0.1:8000",
			"l\xc3\xb6calhost:8000",
		} {
			gotHost, gotPort, ok := hostguard.ParseHostPort(raw)
			assert.False(t, ok, "expected rejection for raw=%q (got %q:%q)", raw, gotHost, gotPort)
		}
	})
}

func TestParseBindHost(t *testing.T) {
	t.Run("valid explicit bind hosts", func(t *testing.T) {
		for _, tc := range []struct {
			bindAddr string
			want     string
		}{
			{"127.0.0.1:8000", "127.0.0.1"},
			{"127.0.0.1:0", "127.0.0.1"},
			{"localhost:8000", "localhost"},
			{"[::1]:8000", "::1"},
			{"192.168.1.50:8000", "192.168.1.50"},
			{"192.168.1.50:0", "192.168.1.50"},
			{"[fd00::1]:8000", "fd00::1"},
			{"[FD00:0:0:0:0:0:0:1]:8000", "fd00::1"},
			{"Dev-Box.Local:8000", "dev-box.local"},
		} {
			got, ok := hostguard.ParseExplicitBindHost(tc.bindAddr)
			assert.True(t, ok, "bindAddr=%q", tc.bindAddr)
			assert.Equal(t, tc.want, got, "bindAddr=%q", tc.bindAddr)
		}
	})

	t.Run("rejected wildcard and non-canonical bind hosts", func(t *testing.T) {
		for _, bindAddr := range []string{
			"",
			":8000",
			"0.0.0.0:8000",
			"[::]:8000",
			"[0:0:0:0:0:0:0:0]:8000",
			"0:8000",
			"0.0:8000",
			"0x0:8000",
			"0000.0.0.0:8000",
			"127.1:8000",
			"0177.0.0.1:8000",
			"0x7f000001:8000",
			"2130706433:8000",
			"dev-box.local.:8000",
			"[::ffff:127.0.0.1]:8000",
			"[fe80::1%en0]:8000",
			"[192.168.1.50]:8000",
			"192.168.1.50",
		} {
			got, ok := hostguard.ParseExplicitBindHost(bindAddr)
			assert.False(t, ok, "expected rejection for bindAddr=%q (got %q)", bindAddr, got)
		}
	})
}

func TestIsAllowedHost(t *testing.T) {
	tests := []struct {
		name     string
		bindAddr string
		allowed  []string
		denied   []string
	}{
		{
			name:     "loopback ipv4 bind",
			bindAddr: "127.0.0.1:8000",
			allowed: []string{
				"localhost",
				"localhost:8000",
				"LOCALHOST:8000",
				"otel.localhost",
				"otel.localhost:8000",
				"dev.otel.localhost:8000",
				"sub.localhost:8000",
				"127.0.0.1",
				"127.0.0.1:8000",
				"127.0.0.1:9000",
				"[::1]",
				"[::1]:8000",
				"[0:0:0:0:0:0:0:1]:8000",
			},
			denied: []string{
				"",
				"0.0.0.0",
				"0.0.0.0:8000",
				"[::]",
				"[::]:8000",
				"evil.example",
				"evil.example:8000",
				"localhost.evil.example:8000",
				"-sub.localhost:8000",
				"sub-.localhost:8000",
				"sub_x.localhost:8000",
				"192.168.1.50:8000",
				"127.0.0.1.evil.example:8000",
				"127.0.0.2:8000",
				"127.1:8000",
				"0177.0.0.1:8000",
				"0x7f000001",
				"0x7f000001:8000",
				"2130706433",
				"2130706433:8000",
				"0:8000",
				"0.0:8000",
				"0x0:8000",
				"0000.0.0.0:8000",
				"localhost.:8000",
				" localhost:8000",
				"user@localhost:8000",
				"localhost:0",
				"localhost:65536",
			},
		},
		{
			// Threat-model invariant: DNS rebinding sends a domain name in Host,
			// never a raw IP literal. Wildcard binds allow direct non-unspecified
			// IP literals for Kubernetes httpGet probes and LAN/Tailscale Docker
			// access while continuing to block unspecified addresses and all
			// unconfigured domain names.
			name:     "docker ipv4 wildcard bind",
			bindAddr: "0.0.0.0:8000",
			allowed: []string{
				"localhost",
				"localhost:8000",
				"localhost:8001",
				"otel.localhost:8000",
				"127.0.0.1:8000",
				"[::1]:8000",
				"10.244.0.15:8000",
				"192.168.1.50:8000",
				"100.64.1.2:8000",
				"[fd00::1]:8000",
			},
			denied: []string{
				"0.0.0.0",
				"0.0.0.0:8000",
				"[::]:8000",
				"[::ffff:0.0.0.0]:8000",
				"[::ffff:192.168.1.50]:8000",
				"0:8000",
				"0x0:8000",
				"127.1:8000",
				"0x7f000001:8000",
				"evil.example:8000",
				"otel.internal:8000",
			},
		},
		{
			name:     "ipv6 wildcard bind",
			bindAddr: "[::]:8000",
			allowed: []string{
				"localhost:8000",
				"otel.localhost:8000",
				"127.0.0.1:8000",
				"[::1]:8000",
				"10.244.0.15:8000",
				"[fd00::1]:8000",
			},
			denied: []string{
				"[::]",
				"[::]:8000",
				"[0:0:0:0:0:0:0:0]:8000",
				"[::ffff:0.0.0.0]:8000",
				"0.0.0.0:8000",
				"evil.example:8000",
			},
		},
		{
			name:     "empty host wildcard bind",
			bindAddr: ":8000",
			allowed: []string{
				"localhost:8000",
				"otel.localhost:8000",
				"127.0.0.1:8000",
				"[::1]:8000",
				"10.244.0.15:8000",
				"[fd00::1]:8000",
			},
			denied: []string{
				":8000",
				"0.0.0.0:8000",
				"[::]:8000",
				"evil.example:8000",
			},
		},
		{
			name:     "explicit LAN IPv4 bind",
			bindAddr: "192.168.1.50:8000",
			allowed: []string{
				"192.168.1.50",
				"192.168.1.50:8000",
				"192.168.1.50:9000",
				"localhost:8000",
				"127.0.0.1:8000",
				"[::1]:8000",
			},
			denied: []string{
				"192.168.1.51:8000",
				"192.168.1.50.:8000",
				"0.0.0.0:8000",
				"evil.example:8000",
			},
		},
		{
			name:     "explicit IPv6 bind",
			bindAddr: "[fd00::1]:8000",
			allowed: []string{
				"[fd00::1]",
				"[fd00::1]:8000",
				"[FD00::1]:8000",
				"[fd00:0:0:0:0:0:0:1]:8000",
				"localhost:8000",
				"[::1]:8000",
			},
			denied: []string{
				"[fd00::2]:8000",
				"fd00::1",
				"[::]:8000",
				"evil.example:8000",
			},
		},
		{
			name:     "explicit hostname bind",
			bindAddr: "Dev-Box.Local:8000",
			allowed: []string{
				"dev-box.local",
				"dev-box.local:8000",
				"DEV-BOX.LOCAL:8000",
				"localhost:8000",
			},
			denied: []string{
				"dev-box.local.:8000",
				"sub.dev-box.local:8000",
				"evil.example:8000",
			},
		},
		{
			name:     "shorthand unspecified 0 bind allows loopback only",
			bindAddr: "0:8000",
			allowed: []string{
				"localhost:8000",
				"127.0.0.1:8000",
				"[::1]:8000",
			},
			denied: []string{
				"0",
				"0:8000",
				"0.0.0.0:8000",
				"evil.example:8000",
			},
		},
		{
			name:     "shorthand unspecified 0.0 bind allows loopback only",
			bindAddr: "0.0:8000",
			allowed: []string{
				"localhost:8000",
				"127.0.0.1:8000",
				"[::1]:8000",
			},
			denied: []string{
				"0.0",
				"0.0:8000",
				"0.0.0.0:8000",
				"evil.example:8000",
			},
		},
		{
			name:     "shorthand unspecified 0x0 bind allows loopback only",
			bindAddr: "0x0:8000",
			allowed: []string{
				"localhost:8000",
				"127.0.0.1:8000",
				"[::1]:8000",
			},
			denied: []string{
				"0x0",
				"0x0:8000",
				"0.0.0.0:8000",
				"evil.example:8000",
			},
		},
		{
			name:     "leading-zero unspecified 0000.0.0.0 bind allows loopback only",
			bindAddr: "0000.0.0.0:8000",
			allowed: []string{
				"localhost:8000",
				"127.0.0.1:8000",
				"[::1]:8000",
			},
			denied: []string{
				"0000.0.0.0",
				"0000.0.0.0:8000",
				"0.0.0.0:8000",
				"evil.example:8000",
			},
		},
		{
			name:     "empty or malformed bindAddr still allows loopback only",
			bindAddr: "",
			allowed: []string{
				"localhost:8000",
				"127.0.0.1:8000",
				"[::1]:8000",
			},
			denied: []string{
				"evil.example:8000",
				"192.168.1.50:8000",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			matcher := hostguard.NewHostMatcher(tc.bindAddr, hostguard.AllowedHosts{})
			for _, host := range tc.allowed {
				assert.True(t, matcher.AllowHost(host), "bind=%q host=%q", tc.bindAddr, host)
			}
			for _, host := range tc.denied {
				assert.False(t, matcher.AllowHost(host), "bind=%q host=%q", tc.bindAddr, host)
			}
		})
	}
}

func TestIsLoopbackOriginEdgeCases(t *testing.T) {
	for _, allowed := range []string{
		"http://localhost",
		"http://localhost:5173",
		"http://otel.localhost",
		"http://dev.otel.localhost:5173",
		"http://127.0.0.1",
		"http://127.0.0.1:3001",
		"http://[::1]",
		"http://[::1]:3001",
		"http://[0:0:0:0:0:0:0:1]:3001",
	} {
		assert.True(t, hostguard.IsLoopbackOrigin(allowed), allowed)
	}

	for _, blocked := range []string{
		"",
		"null",
		"https://localhost:5173",
		"https://otel.localhost:5173",
		"http://evil.example",
		"http://localhost.evil.example:5173",
		"http://-bad.localhost:5173",
		"http://bad_sub.localhost:5173",
		"http://[localhost]:5173",
		"http://[127.0.0.1]:5173",
		"http://localhost.:5173",
		"http://localhost:",
		"http://localhost:0",
		"http://localhost:08000",
		"http://localhost:+8000",
		"http://localhost:65536",
		"http://localhost:5173?",
		"http://localhost:5173#",
		"http://localhost:5173#frag",
		"http://localhost:5173/path",
		"http://user@localhost:5173",
		"http://local%68ost:5173",
		"http://0x7f000001:5173",
		"http://2130706433:5173",
		"http://127.1:5173",
		"http://0177.0.0.1:5173",
		"http://0.0.0.0:5173",
		"http://[::]:5173",
	} {
		assert.False(t, hostguard.IsLoopbackOrigin(blocked), blocked)
	}
}

func TestIsSameOrigin(t *testing.T) {
	t.Run("matching canonical host and port", func(t *testing.T) {
		for _, tc := range []struct {
			origin      string
			requestHost string
		}{
			{"http://192.168.1.50:8000", "192.168.1.50:8000"},
			{"https://192.168.1.50", "192.168.1.50"},
			{"http://dev-box.local:8000", "DEV-BOX.LOCAL:8000"},
			{"https://DEV-BOX.LOCAL", "dev-box.local"},
			{"http://[fd00::1]:8000", "[fd00:0:0:0:0:0:0:1]:8000"},
			{"http://[fd00:0:0:0:0:0:0:1]:8000", "[fd00::1]:8000"},
			{"https://[FD00::1]", "[fd00:0:0:0:0:0:0:1]"},
		} {
			assert.True(t, hostguard.IsSameOrigin(tc.origin, tc.requestHost), "origin=%q host=%q", tc.origin, tc.requestHost)
		}
	})

	t.Run("mismatched or malformed origins", func(t *testing.T) {
		for _, tc := range []struct {
			origin      string
			requestHost string
		}{
			{"http://192.168.1.50:8000#", "192.168.1.50:8000"},
			{"http://192.168.1.50:8000#frag", "192.168.1.50:8000"},
			{"http://192.168.1.50:8000?", "192.168.1.50:8000"},
			{"http://192.168.1.50:8000/path", "192.168.1.50:8000"},
			{"http://[fd00::1]:8000", "[fd00:0:0:0:0:0:0:1]:9000"},
			{"http://[fd00::1]", "[fd00:0:0:0:0:0:0:1]:8000"},
			{"http://[fd00::1]:8000", "[fd00:0:0:0:0:0:0:1]"},
			{"http://192.168.1.50", "192.168.1.50:80"},
			{"http://192.168.1.50:80", "192.168.1.50"},
			{"https://dev-box.local", "dev-box.local:443"},
			{"https://dev-box.local:443", "dev-box.local"},
			{"http://[fd00::1]:8000", "[fd00::2]:8000"},
			{"http://0.0.0.0:8000", "0.0.0.0:8000"},
			{"http://[::]:8000", "[::]:8000"},
			{"http://192.168.1.50:8000", ""},
			{"ftp://192.168.1.50:8000", "192.168.1.50:8000"},
			{"http://dev%2dbox.local:8000", "dev-box.local:8000"},
		} {
			assert.False(t, hostguard.IsSameOrigin(tc.origin, tc.requestHost), "origin=%q host=%q", tc.origin, tc.requestHost)
		}
	})
}

func TestHostGuardBlocksDNSRebindingAcrossAllRoutesAndMethods(t *testing.T) {
	str, _ := storetest.New(t)
	settingsMgr := settings.NewManager(settings.FilePath(t.TempDir()), settings.Defaults(), settings.DefaultSources(), settings.FileValues{})
	s, err := NewServer("127.0.0.1:8000", 4318, str, zap.NewNop(), nil, WithSettingsManager(settingsMgr))
	require.NoError(t, err)

	routes := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/", ""},
		{http.MethodGet, "/traces", ""},
		{http.MethodGet, "/openapi.json", ""},
		{http.MethodGet, "/openrpc.json", ""},
		{http.MethodGet, "/llms.txt", ""},
		{http.MethodGet, "/api/import-config", ""},
		{http.MethodGet, "/api/databases", ""},
		{http.MethodGet, "/api/settings", ""},
		{http.MethodGet, "/api/changes", ""},
		{http.MethodGet, "/export/traces/00000000000000000000000000000001", ""},
		{http.MethodHead, "/", ""},
		{http.MethodHead, "/llms.txt", ""},
		{http.MethodHead, "/openapi.json", ""},
		{http.MethodHead, "/export/traces/00000000000000000000000000000001", ""},
		{http.MethodPost, "/rpc", `{"jsonrpc":"2.0","id":1,"method":"getStats","params":[]}`},
		{http.MethodPost, "/api/data/searchTraceSummaries", `[null, null]`},
		{http.MethodPost, "/api/databases", `{"name":"rebound"}`},
		{http.MethodPut, "/api/databases/active", `{"name":"rebound"}`},
		{http.MethodPut, "/api/settings", `{"browserPort":8001}`},
		{http.MethodPost, "/api/evals/import", `{}`},
		{http.MethodPost, "//api//evals//import", `{}`},
		{http.MethodPost, "/api/import-target/traces", `{}`},
		{http.MethodGet, "/mcp", ""},
		{http.MethodPost, "/mcp", `{}`},
		{http.MethodDelete, "/mcp", ""},
		{http.MethodOptions, "/rpc", ""},
		{http.MethodOptions, "/api/databases", ""},
		{http.MethodOptions, "/api/databases/active", ""},
		{http.MethodOptions, "/api/settings", ""},
		{http.MethodOptions, "/api/evals/import", ""},
		{http.MethodOptions, "/mcp", ""},
	}

	attackHosts := []struct {
		name    string
		host    string
		headers map[string]string
	}{
		{
			name: "dns-rebinding-same-origin",
			host: "evil.example:8000",
			headers: map[string]string{
				"Origin":         "http://evil.example:8000",
				"Sec-Fetch-Site": "same-origin",
			},
		},
		{
			name: "empty-host",
			host: "",
		},
		{
			name: "localhost-subdomain",
			host: "localhost.evil.example:8000",
		},
		{
			name: "trailing-dot",
			host: "localhost.:8000",
		},
	}

	for _, rt := range routes {
		for _, attack := range attackHosts {
			t.Run(rt.method+"_"+rt.path+"_"+attack.name, func(t *testing.T) {
				req := httptest.NewRequest(rt.method, "http://127.0.0.1:8000"+rt.path, strings.NewReader(rt.body))
				req.Host = attack.host
				if rt.body != "" {
					req.Header.Set("Content-Type", "application/json")
				}
				if rt.method == http.MethodOptions {
					req.Header.Set("Access-Control-Request-Method", http.MethodPost)
				}
				for k, v := range attack.headers {
					req.Header.Set(k, v)
				}

				w := httptest.NewRecorder()
				s.server.Handler.ServeHTTP(w, req)

				assert.Equal(t, http.StatusForbidden, w.Code)
				assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
				assert.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
				assert.Empty(t, w.Header().Get("Access-Control-Allow-Origin"))
				assert.Empty(t, w.Header().Get("Access-Control-Allow-Methods"))
				if path.Clean(rt.path) == "/api/evals/import" {
					assert.Contains(t, w.Header().Get("Content-Type"), "application/json")
					var body map[string]string
					require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
					assert.Equal(t, "Disallowed Host header", body["message"])
				} else {
					assert.Contains(t, w.Header().Get("Content-Type"), "text/plain")
					assert.Contains(t, w.Body.String(), "disallowed Host header")
					assert.Contains(t, w.Body.String(), "--allowed-host")
					if attack.host != "" {
						assert.NotContains(t, w.Body.String(), attack.host)
					}
				}
			})
		}
	}
}

func TestHostGuardPreflightOptionsBeforeCORS(t *testing.T) {
	str, _ := storetest.New(t)
	s, err := NewServer("127.0.0.1:8000", 0, str, zap.NewNop(), nil)
	require.NoError(t, err)

	for _, path := range []string{"/rpc", "/api/databases/active", "/api/evals/import", "/mcp"} {
		t.Run("spoofed Host blocked before CORS on "+path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodOptions, "http://evil.example:8000"+path, nil)
			req.Host = "evil.example:8000"
			req.Header.Set("Origin", "http://localhost:5173")
			req.Header.Set("Access-Control-Request-Method", http.MethodPost)
			req.Header.Set("Access-Control-Request-Headers", "Content-Type")

			w := httptest.NewRecorder()
			s.server.Handler.ServeHTTP(w, req)

			assert.Equal(t, http.StatusForbidden, w.Code)
			assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
			assert.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
			assert.Empty(t, w.Header().Get("Access-Control-Allow-Origin"))
			assert.Empty(t, w.Header().Get("Access-Control-Allow-Methods"))
		})
	}

	for _, host := range []string{"127.0.0.1:8000", "localhost:8000", "[::1]:8000"} {
		t.Run("legitimate loopback preflight allowed for "+host, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodOptions, "http://127.0.0.1:8000/rpc", nil)
			req.Host = host
			req.Header.Set("Origin", "http://localhost:5173")
			req.Header.Set("Access-Control-Request-Method", http.MethodPost)
			req.Header.Set("Access-Control-Request-Headers", "Content-Type")

			w := httptest.NewRecorder()
			s.server.Handler.ServeHTTP(w, req)

			assert.Equal(t, http.StatusNoContent, w.Code)
			assert.Equal(t, "http://localhost:5173", w.Header().Get("Access-Control-Allow-Origin"))
			assert.Contains(t, w.Header().Get("Access-Control-Allow-Methods"), "POST")
		})
	}
}

func TestHostGuardBindModesAndLegitimateAccess(t *testing.T) {
	str, _ := storetest.New(t)
	settingsMgr := settings.NewManager(settings.FilePath(t.TempDir()), settings.Defaults(), settings.DefaultSources(), settings.FileValues{})
	rpcBody := `{"jsonrpc":"2.0","id":1,"method":"getStats","params":[]}`
	mcpInitBody := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"test","version":"1.0"}}}`

	send := func(s *HTTPServer, method, path, host, body string, headers map[string]string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "http://127.0.0.1:8000"+path, strings.NewReader(body))
		req.Host = host
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if path == "/mcp" && method == http.MethodPost {
			req.Header.Set("Accept", "application/json, text/event-stream")
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		s.server.Handler.ServeHTTP(w, req)
		return w
	}

	t.Run("docker wildcard 0.0.0.0 bind", func(t *testing.T) {
		s, err := NewServer("0.0.0.0:8000", 0, str, zap.NewNop(), nil, WithSettingsManager(settingsMgr))
		require.NoError(t, err)

		for _, host := range []string{"localhost:8000", "localhost:8001", "otel.localhost:8000", "127.0.0.1:8000", "[::1]:8000", "10.244.0.15:8000", "192.168.1.50:8000", "[fd00::1]:8000"} {
			assert.Equal(t, http.StatusOK, send(s, http.MethodGet, "/", host, "", nil).Code, host)
			assert.Equal(t, http.StatusOK, send(s, http.MethodGet, "/api/databases", host, "", nil).Code, host)
			assert.Equal(t, http.StatusOK, send(s, http.MethodGet, "/api/settings", host, "", nil).Code, host)
			assert.Equal(t, http.StatusOK, send(s, http.MethodPost, "/rpc", host, rpcBody, map[string]string{"Origin": "http://" + host}).Code, host)
			assert.Equal(t, http.StatusOK, send(s, http.MethodPost, "/mcp", host, mcpInitBody, nil).Code, host)
		}

		// Cross-origin request from a LAN IP to localhost is still blocked unless explicitly configured in --allowed-host.
		assert.Equal(t, http.StatusForbidden, send(s, http.MethodPost, "/rpc", "127.0.0.1:8000", rpcBody, map[string]string{"Origin": "http://192.168.1.50:8000"}).Code)

		// Cross-origin requests targeting an allowed unicast IP are blocked and receive no CORS headers.
		evilRPC := send(s, http.MethodPost, "/rpc", "192.168.1.50:8000", rpcBody, map[string]string{"Origin": "https://evil.example"})
		assert.Equal(t, http.StatusForbidden, evilRPC.Code)
		assert.Empty(t, evilRPC.Header().Get("Access-Control-Allow-Origin"))

		evilMCPPost := send(s, http.MethodPost, "/mcp", "192.168.1.50:8000", mcpInitBody, map[string]string{"Origin": "https://evil.example"})
		assert.Equal(t, http.StatusForbidden, evilMCPPost.Code)
		assert.Empty(t, evilMCPPost.Header().Get("Access-Control-Allow-Origin"))

		evilMCPGet := send(s, http.MethodGet, "/mcp", "192.168.1.50:8000", "", map[string]string{"Origin": "https://evil.example"})
		assert.Equal(t, http.StatusForbidden, evilMCPGet.Code)
		assert.Empty(t, evilMCPGet.Header().Get("Access-Control-Allow-Origin"))

		evilOptions := send(s, http.MethodOptions, "/rpc", "192.168.1.50:8000", "", map[string]string{
			"Origin":                         "https://evil.example",
			"Access-Control-Request-Method":  http.MethodPost,
			"Access-Control-Request-Headers": "Content-Type",
		})
		assert.Empty(t, evilOptions.Header().Get("Access-Control-Allow-Origin"))

		// Same-origin requests to a wildcard-allowed unicast IP succeed without CORS allow headers.
		sameOriginOptions := send(s, http.MethodOptions, "/rpc", "192.168.1.50:8000", "", map[string]string{
			"Origin":                         "http://192.168.1.50:8000",
			"Access-Control-Request-Method":  http.MethodPost,
			"Access-Control-Request-Headers": "Content-Type",
		})
		assert.Empty(t, sameOriginOptions.Header().Get("Access-Control-Allow-Origin"))

		sameOriginRPC := send(s, http.MethodPost, "/rpc", "192.168.1.50:8000", rpcBody, map[string]string{"Origin": "http://192.168.1.50:8000"})
		assert.Equal(t, http.StatusOK, sameOriginRPC.Code)
		assert.Empty(t, sameOriginRPC.Header().Get("Access-Control-Allow-Origin"))

		for _, badHost := range []string{"0.0.0.0:8000", "[::]:8000", "evil.example:8000", "otel.internal:8000"} {
			assert.Equal(t, http.StatusForbidden, send(s, http.MethodGet, "/", badHost, "", nil).Code, badHost)
			assert.Equal(t, http.StatusForbidden, send(s, http.MethodGet, "/api/databases", badHost, "", nil).Code, badHost)
			assert.Equal(t, http.StatusForbidden, send(s, http.MethodPost, "/rpc", badHost, rpcBody, map[string]string{"Origin": "http://" + badHost}).Code, badHost)
			assert.Equal(t, http.StatusForbidden, send(s, http.MethodPost, "/mcp", badHost, mcpInitBody, nil).Code, badHost)
		}
	})

	t.Run("explicit LAN IP bind", func(t *testing.T) {
		s, err := NewServer("192.168.1.50:8000", 0, str, zap.NewNop(), nil, WithSettingsManager(settingsMgr))
		require.NoError(t, err)

		for _, host := range []string{"192.168.1.50:8000", "localhost:8000", "127.0.0.1:8000", "[::1]:8000"} {
			assert.Equal(t, http.StatusOK, send(s, http.MethodGet, "/", host, "", nil).Code, host)
			assert.Equal(t, http.StatusOK, send(s, http.MethodGet, "/api/databases", host, "", nil).Code, host)
			assert.Equal(t, http.StatusOK, send(s, http.MethodPost, "/rpc", host, rpcBody, map[string]string{"Origin": "http://" + host}).Code, host)
			assert.Equal(t, http.StatusOK, send(s, http.MethodPost, "/mcp", host, mcpInitBody, map[string]string{"Origin": "http://" + host}).Code, host)
		}

		// DNS rebinding against LAN bind is blocked on all routes.
		assert.Equal(t, http.StatusForbidden, send(s, http.MethodGet, "/", "evil.example:8000", "", nil).Code)
		assert.Equal(t, http.StatusForbidden, send(s, http.MethodPost, "/rpc", "evil.example:8000", rpcBody, map[string]string{"Origin": "http://evil.example:8000"}).Code)
		// Cross-origin mutation against explicit LAN bind is still blocked by originGuard.
		assert.Equal(t, http.StatusForbidden, send(s, http.MethodPost, "/rpc", "192.168.1.50:8000", rpcBody, map[string]string{"Origin": "http://evil.example"}).Code)
		assert.Equal(t, http.StatusForbidden, send(s, http.MethodPost, "/mcp", "192.168.1.50:8000", mcpInitBody, map[string]string{"Origin": "http://evil.example"}).Code)
	})

	t.Run("explicit IPv6 bind", func(t *testing.T) {
		s, err := NewServer("[fd00::1]:8000", 0, str, zap.NewNop(), nil)
		require.NoError(t, err)

		assert.Equal(t, http.StatusOK, send(s, http.MethodGet, "/", "[fd00::1]:8000", "", nil).Code)
		assert.Equal(t, http.StatusOK, send(s, http.MethodPost, "/rpc", "[fd00::1]:8000", rpcBody, map[string]string{"Origin": "http://[fd00::1]:8000"}).Code)
		assert.Equal(t, http.StatusOK, send(s, http.MethodPost, "/rpc", "[fd00::1]:8000", rpcBody, map[string]string{"Origin": "http://[fd00:0:0:0:0:0:0:1]:8000"}).Code)
		assert.Equal(t, http.StatusOK, send(s, http.MethodPost, "/rpc", "[fd00:0:0:0:0:0:0:1]:8000", rpcBody, map[string]string{"Origin": "http://[fd00::1]:8000"}).Code)
		assert.Equal(t, http.StatusOK, send(s, http.MethodPost, "/rpc", "[::1]:8000", rpcBody, map[string]string{"Origin": "http://[::1]:5173"}).Code)
		assert.Equal(t, http.StatusForbidden, send(s, http.MethodPost, "/rpc", "[fd00::1]:8000", rpcBody, map[string]string{"Origin": "http://[fd00::1]:8000#"}).Code)
		assert.Equal(t, http.StatusForbidden, send(s, http.MethodPost, "/rpc", "[fd00::1]:8000", rpcBody, map[string]string{"Origin": "http://[fd00::1]:9000"}).Code)
		assert.Equal(t, http.StatusForbidden, send(s, http.MethodGet, "/", "[fd00::2]:8000", "", nil).Code)
		assert.Equal(t, http.StatusForbidden, send(s, http.MethodGet, "/", "fd00::1", "", nil).Code)
	})

	t.Run("empty host wildcard :8000 bind", func(t *testing.T) {
		s, err := NewServer(":8000", 0, str, zap.NewNop(), nil, WithSettingsManager(settingsMgr))
		require.NoError(t, err)

		for _, host := range []string{"localhost:8000", "otel.localhost:8000", "127.0.0.1:8000", "[::1]:8000", "10.244.0.15:8000", "[fd00::1]:8000"} {
			assert.Equal(t, http.StatusOK, send(s, http.MethodGet, "/api/databases", host, "", nil).Code, host)
			assert.Equal(t, http.StatusOK, send(s, http.MethodPost, "/rpc", host, rpcBody, map[string]string{"Origin": "http://" + host}).Code, host)
		}
		for _, badHost := range []string{":8000", "0.0.0.0:8000", "[::]:8000", "evil.example:8000"} {
			assert.Equal(t, http.StatusForbidden, send(s, http.MethodGet, "/api/databases", badHost, "", nil).Code, badHost)
			assert.Equal(t, http.StatusForbidden, send(s, http.MethodPost, "/rpc", badHost, rpcBody, map[string]string{"Origin": "http://" + badHost}).Code, badHost)
		}
	})

	t.Run("ipv6 wildcard [::]:8000 bind", func(t *testing.T) {
		s, err := NewServer("[::]:8000", 0, str, zap.NewNop(), nil, WithSettingsManager(settingsMgr))
		require.NoError(t, err)

		for _, host := range []string{"localhost:8000", "otel.localhost:8000", "127.0.0.1:8000", "[::1]:8000", "10.244.0.15:8000", "[fd00::1]:8000"} {
			assert.Equal(t, http.StatusOK, send(s, http.MethodGet, "/api/databases", host, "", nil).Code, host)
			assert.Equal(t, http.StatusOK, send(s, http.MethodPost, "/rpc", host, rpcBody, map[string]string{"Origin": "http://" + host}).Code, host)
		}
		for _, badHost := range []string{"[::]:8000", "[0:0:0:0:0:0:0:0]:8000", "0.0.0.0:8000", "evil.example:8000"} {
			assert.Equal(t, http.StatusForbidden, send(s, http.MethodGet, "/api/databases", badHost, "", nil).Code, badHost)
			assert.Equal(t, http.StatusForbidden, send(s, http.MethodPost, "/rpc", badHost, rpcBody, map[string]string{"Origin": "http://" + badHost}).Code, badHost)
		}
	})

	t.Run("explicit hostname Dev-Box.Local:8000 bind", func(t *testing.T) {
		s, err := NewServer("Dev-Box.Local:8000", 0, str, zap.NewNop(), nil, WithSettingsManager(settingsMgr))
		require.NoError(t, err)

		for _, host := range []string{"dev-box.local:8000", "DEV-BOX.LOCAL:8000", "localhost:8000"} {
			assert.Equal(t, http.StatusOK, send(s, http.MethodGet, "/api/databases", host, "", nil).Code, host)
			assert.Equal(t, http.StatusOK, send(s, http.MethodPost, "/rpc", host, rpcBody, map[string]string{"Origin": "http://" + host}).Code, host)
			assert.Equal(t, http.StatusOK, send(s, http.MethodPost, "/mcp", host, mcpInitBody, map[string]string{"Origin": "http://" + host}).Code, host)
		}
		for _, badHost := range []string{"dev-box.local.:8000", "sub.dev-box.local:8000", "evil.example:8000"} {
			assert.Equal(t, http.StatusForbidden, send(s, http.MethodGet, "/api/databases", badHost, "", nil).Code, badHost)
		}
		assert.Equal(t, http.StatusForbidden, send(s, http.MethodPost, "/rpc", "dev-box.local:8000", rpcBody, map[string]string{"Origin": "http://dev-box.local:8000#"}).Code)
		assert.Equal(t, http.StatusForbidden, send(s, http.MethodPost, "/rpc", "dev-box.local:8000", rpcBody, map[string]string{"Origin": "http://evil.example"}).Code)
	})

	t.Run("shorthand unspecified bind hosts allow loopback only", func(t *testing.T) {
		for _, bindAddr := range []string{"0:8000", "0.0:8000", "0x0:8000", "0000.0.0.0:8000"} {
			s, err := NewServer(bindAddr, 0, str, zap.NewNop(), nil)
			require.NoError(t, err, bindAddr)

			assert.Equal(t, http.StatusOK, send(s, http.MethodGet, "/api/databases", "127.0.0.1:8000", "", nil).Code, bindAddr)
			assert.Equal(t, http.StatusForbidden, send(s, http.MethodGet, "/api/databases", bindAddr, "", nil).Code, bindAddr)
			assert.Equal(t, http.StatusForbidden, send(s, http.MethodGet, "/api/databases", "evil.example:8000", "", nil).Code, bindAddr)
		}
	})

	t.Run("configured --allowed-host supports exact, suffix, IP, and TLS reverse-proxy Origin/CORS", func(t *testing.T) {
		allowed, err := ParseAllowedHosts([]string{"otel.example.com", ".ts.net", "192.168.1.50", "[2001:db8::1]"})
		require.NoError(t, err)
		s, err := NewServer("127.0.0.1:8000", 0, str, zap.NewNop(), nil, WithSettingsManager(settingsMgr), WithAllowedHosts(allowed))
		require.NoError(t, err)

		// Direct Host access via configured patterns.
		for _, host := range []string{
			"otel.example.com",
			"otel.example.com:8443",
			"ts.net",
			"viewer.tail123.ts.net:443",
			"192.168.1.50:8000",
			"[2001:db8::1]:8000",
		} {
			assert.Equal(t, http.StatusOK, send(s, http.MethodGet, "/", host, "", nil).Code, host)
			assert.Equal(t, http.StatusOK, send(s, http.MethodPost, "/rpc", host, rpcBody, map[string]string{"Origin": "https://" + host}).Code, host)
			assert.Equal(t, http.StatusOK, send(s, http.MethodPost, "/mcp", host, mcpInitBody, map[string]string{"Origin": "https://" + host}).Code, host)
		}

		// TLS reverse proxy rewrites Host to 127.0.0.1:8000 while forwarding browser Origin: https://otel.example.com.
		for _, origin := range []string{
			"https://otel.example.com",
			"https://viewer.tail123.ts.net",
			"https://ts.net:8443",
			"https://192.168.1.50:8443",
			"https://[2001:db8::1]:8443",
		} {
			preflight := send(s, http.MethodOptions, "/rpc", "127.0.0.1:8000", "", map[string]string{
				"Origin":                         origin,
				"Access-Control-Request-Method":  http.MethodPost,
				"Access-Control-Request-Headers": "Content-Type",
			})
			assert.Equal(t, http.StatusNoContent, preflight.Code, origin)
			assert.Equal(t, origin, preflight.Header().Get("Access-Control-Allow-Origin"), origin)

			rpcResp := send(s, http.MethodPost, "/rpc", "127.0.0.1:8000", rpcBody, map[string]string{"Origin": origin})
			assert.Equal(t, http.StatusOK, rpcResp.Code, origin)
			assert.Equal(t, origin, rpcResp.Header().Get("Access-Control-Allow-Origin"), origin)

			mcpResp := send(s, http.MethodPost, "/mcp", "127.0.0.1:8000", mcpInitBody, map[string]string{"Origin": origin})
			assert.Equal(t, http.StatusOK, mcpResp.Code, origin)
		}

		// Unconfigured hosts and origins remain blocked.
		for _, badHost := range []string{"evil.example:8000", "evilts.net:8000", "192.168.1.51:8000"} {
			w := send(s, http.MethodGet, "/", badHost, "", nil)
			assert.Equal(t, http.StatusForbidden, w.Code, badHost)
			assert.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"), badHost)
		}
		for _, badOrigin := range []string{"https://evil.example", "https://evilts.net", "https://localhost:5173", "https://otel.example.com#"} {
			w := send(s, http.MethodPost, "/rpc", "127.0.0.1:8000", rpcBody, map[string]string{"Origin": badOrigin})
			assert.Equal(t, http.StatusForbidden, w.Code, badOrigin)
			assert.Empty(t, w.Header().Get("Access-Control-Allow-Origin"), badOrigin)
		}
	})
}

func TestHostGuardEndToEndOverTCP(t *testing.T) {
	str, _ := storetest.New(t)
	s, err := NewServer("127.0.0.1:0", 0, str, zap.NewNop(), nil)
	require.NoError(t, err)
	ts := httptest.NewServer(s.server.Handler)
	t.Cleanup(func() {
		ts.Close()
		_ = s.Shutdown(context.Background())
	})

	client := ts.Client()
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/", ""},
		{http.MethodHead, "/llms.txt", ""},
		{http.MethodGet, "/api/databases", ""},
		{http.MethodPost, "/rpc", `{"jsonrpc":"2.0","id":1,"method":"getStats","params":[]}`},
		{http.MethodPost, "/api/evals/import", `{}`},
		{http.MethodOptions, "/rpc", ""},
	} {
		t.Run("rejects spoofed Host over TCP "+tc.method+" "+tc.path, func(t *testing.T) {
			req, reqErr := http.NewRequest(tc.method, ts.URL+tc.path, strings.NewReader(tc.body))
			require.NoError(t, reqErr)
			req.Host = "evil.example:8000"
			req.Header.Set("Origin", "http://evil.example:8000")
			if tc.method == http.MethodOptions {
				req.Header.Set("Access-Control-Request-Method", http.MethodPost)
			}

			resp, doErr := client.Do(req)
			require.NoError(t, doErr)
			body, readErr := io.ReadAll(resp.Body)
			resp.Body.Close()
			require.NoError(t, readErr)

			assert.Equal(t, http.StatusForbidden, resp.StatusCode)
			assert.Equal(t, "no-store", resp.Header.Get("Cache-Control"))
			assert.Equal(t, "nosniff", resp.Header.Get("X-Content-Type-Options"))
			assert.Empty(t, resp.Header.Get("Access-Control-Allow-Origin"))
			if tc.method == http.MethodHead {
				assert.Empty(t, body)
			}
		})
	}

	sendRawHTTP := func(t *testing.T, rawReq string) *http.Response {
		t.Helper()
		conn, dialErr := net.Dial("tcp", ts.Listener.Addr().String())
		require.NoError(t, dialErr)
		t.Cleanup(func() { _ = conn.Close() })

		_, writeErr := io.WriteString(conn, rawReq)
		require.NoError(t, writeErr)

		resp, readErr := http.ReadResponse(bufio.NewReader(conn), nil)
		require.NoError(t, readErr)
		t.Cleanup(func() { _ = resp.Body.Close() })
		return resp
	}

	t.Run("rejects HTTP/1.1 absolute-form spoofed authority over TCP", func(t *testing.T) {
		resp := sendRawHTTP(t, "GET http://evil.example:8000/api/databases HTTP/1.1\r\nHost: 127.0.0.1:8000\r\nConnection: close\r\n\r\n")
		assert.Equal(t, http.StatusForbidden, resp.StatusCode)
		assert.Equal(t, "no-store", resp.Header.Get("Cache-Control"))
		assert.Equal(t, "nosniff", resp.Header.Get("X-Content-Type-Options"))
	})

	t.Run("rejects HTTP/1.1 duplicate Host headers over TCP", func(t *testing.T) {
		for _, rawReq := range []string{
			"GET /api/databases HTTP/1.1\r\nHost: 127.0.0.1:8000\r\nHost: evil.example:8000\r\nConnection: close\r\n\r\n",
			"GET /api/databases HTTP/1.1\r\nHost: evil.example:8000\r\nHost: 127.0.0.1:8000\r\nConnection: close\r\n\r\n",
		} {
			resp := sendRawHTTP(t, rawReq)
			assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
		}
	})

	// Legitimate TCP request to the server's loopback address succeeds.
	resp, err := client.Get(ts.URL + "/api/databases")
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
}
