package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/collector"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/settings"
	"github.com/CtrlSpice/otel-desktop-viewer/skills"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/otelcol"
)

func TestCommandHelpSnapshotsGolden(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
	}{
		{name: "root", args: []string{"--help"}},
		{name: "query", args: []string{"query", "--help"}},
		{name: "traces", args: []string{"traces", "--help"}},
		{name: "trace", args: []string{"trace", "--help"}},
		{name: "logs", args: []string{"logs", "--help"}},
		{name: "metrics", args: []string{"metrics", "--help"}},
		{name: "metric", args: []string{"metric", "--help"}},
		{name: "skills", args: []string{"skills", "--help"}},
		{name: "services", args: []string{"services", "--help"}},
		{name: "attributes", args: []string{"attributes", "--help"}},
		{name: "attributes_keys", args: []string{"attributes", "keys", "--help"}},
		{name: "attributes_values", args: []string{"attributes", "values", "--help"}},
		{name: "export_trace", args: []string{"export", "trace", "--help"}},
		{name: "import", args: []string{"import", "--help"}},
		{name: "settings", args: []string{"settings", "--help"}},
		{name: "stats", args: []string{"stats", "--help"}},
		{name: "mcp", args: []string{"mcp", "--help"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			started := false
			opts := cliOptions{
				client:   offlineHTTPClient(t),
				mergeErr: true,
				runViewer: func(context.Context, otelcol.CollectorSettings) error {
					started = true
					return nil
				},
			}
			if tc.name == "root" {
				opts.defaultDBMaxMemory = settings.FallbackDBMaxMemory
			}
			out, _, err := execCLI(t, opts, tc.args...)
			require.NoError(t, err)
			assertGolden(t, "help_"+tc.name, out)
			assert.False(t, started)
		})
	}
}

func TestRootHelpDisplaysHostMemoryDefault(t *testing.T) {
	cmd := newCommand(testCollectorSettings())
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"--help"})
	require.NoError(t, cmd.Execute())
	assert.Contains(t, out.String(), "defaults to "+settings.DefaultDBMaxMemory()+", 25% of host RAM from 1GB to 8GB")
}

func TestSkillsCommandPrintsBundledGuide(t *testing.T) {
	expected, err := os.ReadFile("../../skills/otel-desktop-viewer/SKILL.md")
	require.NoError(t, err)

	out, _, err := execCLI(t, cliOptions{client: offlineHTTPClient(t), mergeErr: true}, "skills")
	require.NoError(t, err)
	assert.Equal(t, string(expected), out)
	assert.Equal(t, skills.Guide(), out)
	assert.Contains(t, out, "otel-desktop-viewer evals\n")
	for _, view := range []string{"eval_experiments", "eval_cases", "eval_results", "eval_grades", "eval_steps"} {
		assert.Contains(t, out, view)
	}
}

func TestHiddenHelpCommandRemainsCallable(t *testing.T) {
	out, _, err := execCLI(t, cliOptions{client: offlineHTTPClient(t), mergeErr: true}, "help", "query")
	require.NoError(t, err)
	assertGolden(t, "help_query", out)
}

func TestUsageErrorsAndRuntimeErrorsHaveDistinctOutput(t *testing.T) {
	noopViewer := func(context.Context, otelcol.CollectorSettings) error { return nil }
	noopOpen := func(string) error { return nil }

	for _, args := range [][]string{{"unknown"}, {"--not-a-flag"}, {"query"}, {"traces", "unexpected"}} {
		out, _, err := execCLI(t, cliOptions{
			client:    offlineHTTPClient(t),
			runViewer: noopViewer,
			openURL:   noopOpen,
			mergeErr:  true,
		}, args...)
		require.Error(t, err)
		assert.NotContains(t, out, "USAGE")
		assert.NotContains(t, err.Error(), ";")
		assert.NotContains(t, err.Error(), "\u2014")
	}

	runtimeFailure := errors.New("database unavailable")
	out, _, err := execCLI(t, cliOptions{
		client:    offlineHTTPClient(t),
		runViewer: func(context.Context, otelcol.CollectorSettings) error { return runtimeFailure },
		openURL:   noopOpen,
		mergeErr:  true,
	}, "--open-browser=false")
	require.ErrorIs(t, err, runtimeFailure)
	assert.Empty(t, out, "the process boundary owns the single error print")
	assert.NotContains(t, err.Error(), "collector server run finished")
	assert.NotContains(t, err.Error(), "--help")
}

// TestStartupFailureIsNotAnsweredWithUsage verifies both bad flags and startup
// failures stay compact instead of dumping full usage text.
func TestStartupFailureIsNotAnsweredWithUsage(t *testing.T) {
	set := collector.Settings("test")

	t.Run("a bad flag prints a compact help pointer instead of usage", func(t *testing.T) {
		cmd := newCommand(set)
		cmd.SetArgs([]string{"--nonsense-flag"})
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		err := cmd.Execute()
		require.Error(t, err)
		assert.NotContains(t, out.String(), "USAGE")
		assert.Contains(t, err.Error(), "--help")
	})

	t.Run("usage silencing is armed for startup failures", func(t *testing.T) {
		settingsPath := filepath.Join(t.TempDir(), "settings", "settings.json")
		cmd := newRootCommand(set, http.DefaultClient, time.Now, runCollector, openViewerURLNoop, settingsPath)
		require.True(t, cmd.SilenceUsage)
		require.True(t, cmd.SilenceErrors,
			"the process boundary prints returned errors once")

		// Enter RunE with a config that cannot start.
		cmd.SetArgs([]string{"--open-browser=false", "--db", filepath.Join(t.TempDir(), "no", "such", "dir", "x.db")})
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		_ = cmd.Execute()

		assert.True(t, cmd.SilenceUsage)
		assert.True(t, cmd.SilenceErrors)
		assert.NotContains(t, out.String(), "USAGE",
			"a startup failure must not be answered with the flag listing")
	})
}

func openViewerURLNoop(string) error { return nil }

func TestViewerStartupUsesParsedFlagsAndBrowserContext(t *testing.T) {
	boolVal := func(v bool) *bool { return &v }
	settingsPath := filepath.Join(t.TempDir(), "settings", "settings.json")

	var defaults otelcol.CollectorSettings
	_, _, err := execCLI(t, cliOptions{
		settingsPath: settingsPath,
		runViewer: func(_ context.Context, set otelcol.CollectorSettings) error {
			defaults = set
			return nil
		},
	}, "--open-browser=false")
	require.NoError(t, err)
	expectedDefaults := collector.ConfigOptions{
		Host:               "localhost",
		HTTPPort:           4318,
		GRPCPort:           4317,
		BrowserPort:        8000,
		DBMaxSize:          settings.DefaultDBMaxSize,
		DBMaxMemory:        settings.DefaultDBMaxMemory(),
		OpenBrowser:        boolVal(false),
		SettingsFile:       settingsPath,
		BlockedKeyPatterns: []string{},
		BlockedValues:      []string{},
		SettingSources: settings.Sources{
			Host:                  settings.SourceDefault,
			HTTPPort:              settings.SourceDefault,
			GRPCPort:              settings.SourceDefault,
			BrowserPort:           settings.SourceDefault,
			OpenBrowser:           settings.SourceFlag,
			DBMaxSize:             settings.SourceDefault,
			DBMaxMemory:           settings.SourceDefault,
			SelfTelemetryEndpoint: settings.SourceDefault,
			BlockedKeyPatterns:    settings.SourceDefault,
			BlockedValues:         settings.SourceDefault,
		},
	}
	assert.Equal(t, collector.URIs(expectedDefaults), defaults.ConfigProviderSettings.ResolverSettings.URIs)

	for _, badDB := range []string{"", "   ", ":memory:", ":MEMORY:"} {
		t.Run("rejects invalid --db "+badDB, func(t *testing.T) {
			_, _, err := execCLI(t, cliOptions{
				runViewer: func(context.Context, otelcol.CollectorSettings) error {
					t.Fatalf("--db %q should have failed before starting the viewer", badDB)
					return nil
				},
				openURL: func(string) error {
					t.Fatalf("--db %q opened a browser", badDB)
					return nil
				},
			}, "--open-browser=false", "--db", badDB)
			require.Error(t, err)
		})
	}

	for _, badAllowed := range []string{"", "   ", "*", ".", "a,,b", "http://otel.internal", "otel.internal:8000", "0.0.0.0", "::"} {
		t.Run("rejects invalid --allowed-host "+badAllowed, func(t *testing.T) {
			_, _, err := execCLI(t, cliOptions{
				runViewer: func(context.Context, otelcol.CollectorSettings) error {
					t.Fatalf("--allowed-host %q should have failed before starting the viewer", badAllowed)
					return nil
				},
				openURL: func(string) error {
					t.Fatalf("--allowed-host %q opened a browser", badAllowed)
					return nil
				},
			}, "--open-browser=false", "--allowed-host", badAllowed)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "--allowed-host")
		})
	}

	var received otelcol.CollectorSettings
	opened := make(chan string, 1)
	_, _, err = execCLI(t, cliOptions{
		settingsPath: settingsPath,
		runViewer: func(_ context.Context, set otelcol.CollectorSettings) error {
			received = set
			return nil
		},
		openURL: func(url string) error {
			opened <- url
			return nil
		},
	}, "--host", "0.0.0.0", "--allowed-host", "otel.internal,.ts.net", "--allowed-host", "192.168.1.50", "--http", "14318", "--grpc", "14317", "--browser-port", "18000", "--db", "viewer.duckdb", "--db-max-size", "3GB", "--db-max-memory", "1GB", "--self-telemetry-endpoint", "http://localhost:4327", "--redact-key-pattern", "(?i)^customer_id$", "--redact-value-pattern", `\bacme_[0-9]{1,4}$`)
	require.NoError(t, err)
	expected := collector.ConfigOptions{
		Host:                   "0.0.0.0",
		AllowedHosts:           []string{"otel.internal,.ts.net", "192.168.1.50"},
		HTTPPort:               14318,
		GRPCPort:               14317,
		BrowserPort:            18000,
		DB:                     "viewer.duckdb",
		DBMaxSize:              "3GB",
		DBMaxMemory:            "1GB",
		OpenBrowser:            boolVal(true),
		SettingsFile:           settingsPath,
		SelfTelemetryEndpoint:  "http://localhost:4327",
		BlockedKeyPatterns:     []string{"(?i)^customer_id$"},
		BlockedValues:          []string{`\bacme_[0-9]{1,4}$`},
		FlagBlockedKeyPatterns: []string{"(?i)^customer_id$"},
		FlagBlockedValues:      []string{`\bacme_[0-9]{1,4}$`},
		SettingSources: settings.Sources{
			Host:                  settings.SourceFlag,
			HTTPPort:              settings.SourceFlag,
			GRPCPort:              settings.SourceFlag,
			BrowserPort:           settings.SourceFlag,
			OpenBrowser:           settings.SourceDefault,
			DBMaxSize:             settings.SourceFlag,
			DBMaxMemory:           settings.SourceFlag,
			SelfTelemetryEndpoint: settings.SourceFlag,
			BlockedKeyPatterns:    settings.SourceFlag,
			BlockedValues:         settings.SourceFlag,
		},
	}
	assert.Equal(t, collector.URIs(expected), received.ConfigProviderSettings.ResolverSettings.URIs)
	assert.Equal(t, "env", received.ConfigProviderSettings.ResolverSettings.DefaultScheme)
	select {
	case url := <-opened:
		assert.Equal(t, "http://localhost:18000/", url)
	case <-time.After(time.Second):
		t.Fatal("viewer browser URL was not opened")
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	openViewerAfterDelay(ctx, "localhost", 8000, func(string) error {
		t.Fatal("cancelled browser launch opened a URL")
		return nil
	})

	ipv6Opened := make(chan string, 1)
	_, _, err = execCLI(t, cliOptions{
		settingsPath: settingsPath,
		runViewer: func(_ context.Context, _ otelcol.CollectorSettings) error {
			return nil
		},
		openURL: func(url string) error {
			ipv6Opened <- url
			return nil
		},
	}, "--host", "::1")
	require.NoError(t, err)
	select {
	case url := <-ipv6Opened:
		assert.Equal(t, "http://[::1]:8000/", url)
	case <-time.After(time.Second):
		t.Fatal("IPv6 viewer browser URL was not opened")
	}
}

func TestViewerStartupAppliesSavedSettingsAndRejectsCorruptFile(t *testing.T) {
	strVal := func(v string) *string { return &v }
	intVal := func(v int) *int { return &v }
	boolVal := func(v bool) *bool { return &v }

	settingsPath := filepath.Join(t.TempDir(), "settings", "settings.json")
	require.NoError(t, settings.SaveFile(settingsPath, settings.FileValues{
		Host:        strVal("127.0.0.1"),
		BrowserPort: intVal(9001),
		OpenBrowser: boolVal(false),
		DBMaxSize:   strVal("512MB"),
		DBMaxMemory: strVal("768MB"),
	}))

	// Saved file overrides defaults and suppresses browser launch without flags, while CLI flags still win.
	var received otelcol.CollectorSettings
	_, _, err := execCLI(t, cliOptions{
		settingsPath: settingsPath,
		runViewer: func(_ context.Context, set otelcol.CollectorSettings) error {
			received = set
			return nil
		},
	}, "--browser-port", "9090")
	require.NoError(t, err)
	expected := collector.ConfigOptions{
		Host:               "127.0.0.1",
		HTTPPort:           4318,
		GRPCPort:           4317,
		BrowserPort:        9090,
		DBMaxSize:          "512MB",
		DBMaxMemory:        "768MB",
		OpenBrowser:        boolVal(false),
		SettingsFile:       settingsPath,
		BlockedKeyPatterns: []string{},
		BlockedValues:      []string{},
		SettingSources: settings.Sources{
			Host:                  settings.SourceFile,
			HTTPPort:              settings.SourceDefault,
			GRPCPort:              settings.SourceDefault,
			BrowserPort:           settings.SourceFlag,
			OpenBrowser:           settings.SourceFile,
			DBMaxSize:             settings.SourceFile,
			DBMaxMemory:           settings.SourceFile,
			SelfTelemetryEndpoint: settings.SourceDefault,
			BlockedKeyPatterns:    settings.SourceDefault,
			BlockedValues:         settings.SourceDefault,
		},
	}
	assert.Equal(t, collector.URIs(expected), received.ConfigProviderSettings.ResolverSettings.URIs)

	// Corrupt settings.json fails startup without printing usage.
	corruptPath := filepath.Join(t.TempDir(), "settings", "settings.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(corruptPath), 0o700))
	require.NoError(t, os.WriteFile(corruptPath, []byte(`{corrupt`), 0o600))
	out, _, err := execCLI(t, cliOptions{
		settingsPath: corruptPath,
		mergeErr:     true,
		runViewer: func(context.Context, otelcol.CollectorSettings) error {
			t.Fatal("viewer must not start with corrupt settings.json")
			return nil
		},
	})
	require.Error(t, err)
	assert.Empty(t, out)

	// --db-max-memory 0 fails startup because memory limit requires at least 128MB.
	_, _, err = execCLI(t, cliOptions{
		settingsPath: filepath.Join(t.TempDir(), "settings", "settings.json"),
		mergeErr:     true,
		runViewer: func(context.Context, otelcol.CollectorSettings) error {
			t.Fatal("viewer must not start with zero db-max-memory")
			return nil
		},
	}, "--db-max-memory", "0")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "128MB")
}

func TestRemovedTelemetryFlagIsRejected(t *testing.T) {
	_, _, err := execCLI(t, cliOptions{openURL: func(string) error { return nil }}, "--telemetry")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown flag: --telemetry")
}

func TestRootExposesOnlyViewerCommandsAndFlags(t *testing.T) {
	cmd := newCommand(testCollectorSettings())
	var names []string
	for _, child := range cmd.Commands() {
		if !child.Hidden {
			names = append(names, child.Name())
		}
	}
	wantNames := []string{"attributes", "eval", "evals", "export", "import", "log", "logs", "mcp", "metric", "metrics", "query", "services", "settings", "skills", "span", "stats", "trace", "traces"}
	assert.Equal(t, wantNames, names)
	for _, forbidden := range []string{"config", "set", "feature-gates"} {
		assert.Nil(t, cmd.Flags().Lookup(forbidden))
	}
	for _, forbidden := range []string{"components", "featuregate", "validate", "print-config", "completion", "run", "serve"} {
		_, _, err := execCLI(t, cliOptions{client: offlineHTTPClient(t)}, forbidden)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "unknown command")
	}
}

func TestViewerReceivesCommandCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, err := execCLI(t, cliOptions{
		ctx: ctx,
		runViewer: func(runContext context.Context, _ otelcol.CollectorSettings) error {
			return runContext.Err()
		},
		openURL: func(string) error { return nil },
	}, "--open-browser=false")
	require.ErrorIs(t, err, context.Canceled)
}

func TestViewerCancelsOnStdinEOFWhenWatchEnvSet(t *testing.T) {
	t.Run("cancels when OTEL_DESKTOP_WATCH_STDIN=1 and stdin closes", func(t *testing.T) {
		t.Setenv("OTEL_DESKTOP_WATCH_STDIN", "1")
		pr, pw := io.Pipe()
		t.Cleanup(func() {
			_ = pw.Close()
			_ = pr.Close()
		})

		started := make(chan struct{})
		done := make(chan error, 1)
		go func() {
			_, _, err := execCLI(t, cliOptions{
				stdin: pr,
				runViewer: func(runContext context.Context, _ otelcol.CollectorSettings) error {
					close(started)
					select {
					case <-runContext.Done():
						return runContext.Err()
					case <-time.After(2 * time.Second):
						return errors.New("timed out waiting for stdin EOF cancellation")
					}
				},
				openURL: openViewerURLNoop,
			}, "--open-browser=false")
			done <- err
		}()

		<-started
		require.NoError(t, pw.Close())
		require.ErrorIs(t, <-done, context.Canceled)
	})

	t.Run("ignores stdin EOF when OTEL_DESKTOP_WATCH_STDIN is unset", func(t *testing.T) {
		t.Setenv("OTEL_DESKTOP_WATCH_STDIN", "")
		pr, pw := io.Pipe()
		t.Cleanup(func() {
			_ = pw.Close()
			_ = pr.Close()
		})

		started := make(chan struct{})
		done := make(chan error, 1)
		go func() {
			_, _, err := execCLI(t, cliOptions{
				stdin: pr,
				runViewer: func(runContext context.Context, _ otelcol.CollectorSettings) error {
					close(started)
					select {
					case <-runContext.Done():
						return runContext.Err()
					case <-time.After(100 * time.Millisecond):
						return nil
					}
				},
				openURL: openViewerURLNoop,
			}, "--open-browser=false")
			done <- err
		}()

		<-started
		require.NoError(t, pw.Close())
		require.NoError(t, <-done)
	})
}

func TestViewerWatchStdinSuppressesExternalBrowserLaunch(t *testing.T) {
	boolVal := func(v bool) *bool { return &v }
	defaultSources := func(openBrowserSource settings.Source) settings.Sources {
		return settings.Sources{
			Host:                  settings.SourceDefault,
			HTTPPort:              settings.SourceDefault,
			GRPCPort:              settings.SourceDefault,
			BrowserPort:           settings.SourceDefault,
			OpenBrowser:           openBrowserSource,
			DBMaxSize:             settings.SourceDefault,
			DBMaxMemory:           settings.SourceDefault,
			SelfTelemetryEndpoint: settings.SourceDefault,
			BlockedKeyPatterns:    settings.SourceDefault,
			BlockedValues:         settings.SourceDefault,
		}
	}

	cases := []struct {
		name        string
		watchEnv    string
		savedOpen   *bool
		args        []string
		wantOpen    bool
		wantSource  settings.Source
		wantBrowser bool
	}{
		{
			name:        "watch stdin skips launch with default openBrowser",
			watchEnv:    "1",
			wantOpen:    true,
			wantSource:  settings.SourceDefault,
			wantBrowser: false,
		},
		{
			name:        "watch stdin skips launch with explicit --open-browser=true",
			watchEnv:    "1",
			args:        []string{"--open-browser=true"},
			wantOpen:    true,
			wantSource:  settings.SourceFlag,
			wantBrowser: false,
		},
		{
			name:        "watch stdin preserves saved openBrowser true",
			watchEnv:    "1",
			savedOpen:   boolVal(true),
			wantOpen:    true,
			wantSource:  settings.SourceFile,
			wantBrowser: false,
		},
		{
			name:        "watch stdin preserves saved openBrowser false",
			watchEnv:    "1",
			savedOpen:   boolVal(false),
			wantOpen:    false,
			wantSource:  settings.SourceFile,
			wantBrowser: false,
		},
		{
			name:        "watch stdin preserves --open-browser=false",
			watchEnv:    "1",
			args:        []string{"--open-browser=false"},
			wantOpen:    false,
			wantSource:  settings.SourceFlag,
			wantBrowser: false,
		},
		{
			name:        "unset watch stdin launches browser when openBrowser resolves true",
			watchEnv:    "",
			wantOpen:    true,
			wantSource:  settings.SourceDefault,
			wantBrowser: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("OTEL_DESKTOP_WATCH_STDIN", tc.watchEnv)
			settingsPath := filepath.Join(t.TempDir(), "settings", "settings.json")
			if tc.savedOpen != nil {
				require.NoError(t, settings.SaveFile(settingsPath, settings.FileValues{
					OpenBrowser: tc.savedOpen,
				}))
			}

			pr, pw := io.Pipe()
			t.Cleanup(func() {
				_ = pw.Close()
				_ = pr.Close()
			})

			opened := make(chan string, 1)
			var received otelcol.CollectorSettings
			_, _, err := execCLI(t, cliOptions{
				settingsPath: settingsPath,
				stdin:        pr,
				runViewer: func(runContext context.Context, set otelcol.CollectorSettings) error {
					received = set
					if !tc.wantBrowser {
						select {
						case url := <-opened:
							t.Fatalf("expected external browser launch to be suppressed, got %q", url)
						case <-runContext.Done():
							return runContext.Err()
						case <-time.After(450 * time.Millisecond):
						}
					}
					return nil
				},
				openURL: func(url string) error {
					opened <- url
					return nil
				},
			}, tc.args...)
			require.NoError(t, err)

			expected := collector.ConfigOptions{
				Host:               "localhost",
				HTTPPort:           4318,
				GRPCPort:           4317,
				BrowserPort:        8000,
				DBMaxSize:          settings.DefaultDBMaxSize,
				DBMaxMemory:        settings.DefaultDBMaxMemory(),
				OpenBrowser:        boolVal(tc.wantOpen),
				SettingsFile:       settingsPath,
				BlockedKeyPatterns: []string{},
				BlockedValues:      []string{},
				SettingSources:     defaultSources(tc.wantSource),
			}
			assert.Equal(t, collector.URIs(expected), received.ConfigProviderSettings.ResolverSettings.URIs)

			if tc.wantBrowser {
				select {
				case url := <-opened:
					assert.Equal(t, "http://localhost:8000/", url)
				case <-time.After(time.Second):
					t.Fatal("viewer browser URL was not opened")
				}
			} else {
				select {
				case url := <-opened:
					t.Fatalf("expected external browser launch to be suppressed, got %q", url)
				default:
				}
			}
		})
	}
}

func TestSubcommandDefaultEndpointFromSavedSettings(t *testing.T) {
	strVal := func(v string) *string { return &v }
	intVal := func(v int) *int { return &v }

	importFile := filepath.Join(t.TempDir(), "traces.json")
	require.NoError(t, os.WriteFile(importFile, []byte(`{"resourceSpans":[{"scopeSpans":[{"spans":[{"traceId":"0123456789abcdef0123456789abcdef","spanId":"0123456789abcdef","name":"op","startTimeUnixNano":"1","endTimeUnixNano":"2"}]}]}]}`), 0o600))

	captureClient := func(seen *[]string) *http.Client {
		return &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			*seen = append(*seen, r.URL.Scheme+"://"+r.URL.Host+r.URL.Path)
			var body string
			switch {
			case strings.HasPrefix(r.URL.Path, "/export/"):
				body = `{"resourceSpans":[]}`
			case r.URL.Path == "/api/import-config":
				body = `{"otlpHttpPort":4318}`
			case r.URL.Path == "/api/settings":
				body = `{"effective":{"host":"localhost","httpPort":4318,"grpcPort":4317,"browserPort":8000,"openBrowser":true,"dbMaxSize":"2GB","dbMaxMemory":"2GB","selfTelemetryEndpoint":"","blockedKeyPatterns":[],"blockedValues":[]},"saved":{},"defaults":{"host":"localhost","httpPort":4318,"grpcPort":4317,"browserPort":8000,"openBrowser":true,"dbMaxSize":"2GB","dbMaxMemory":"2GB","selfTelemetryEndpoint":"","blockedKeyPatterns":[],"blockedValues":[]},"sources":{"host":"default","httpPort":"default","grpcPort":"default","browserPort":"default","openBrowser":"default","dbMaxSize":"default","dbMaxMemory":"default","selfTelemetryEndpoint":"default","blockedKeyPatterns":"default","blockedValues":"default"},"restartRequired":false,"restartRequiredFields":[]}`
			case strings.HasPrefix(r.URL.Path, "/v1/"):
				body = `{}`
			default:
				var req rpcRequestEnvelope
				_ = decodeExactJSONFromReader(r.Body, &req)
				switch req.Method {
				case "query":
					body = `{"jsonrpc":"2.0","id":1,"result":{"columns":[],"rows":[],"truncated":false}}`
				case "discoverTelemetry":
					body = `{"jsonrpc":"2.0","id":1,"result":{"rows":[],"truncated":false}}`
				case "getTraceOverview":
					body = `{"jsonrpc":"2.0","id":1,"result":{"trace":{"traceId":"0123456789abcdef0123456789abcdef","spanCount":0,"logCount":0,"startTime":"0","durationNs":"0"},"spans":[],"logs":[]}}`
				case "getSpan":
					body = `{"jsonrpc":"2.0","id":1,"result":{"status":"notFound","spanId":"000000000000002a"}}`
				case "getEvalRunView":
					body = `{"jsonrpc":"2.0","id":1,"result":{"run":{"id":"018f0000-0000-7000-8000-000000000001","evaluation":"ev","name":"nm","source":"src","observedTimestamp":"1","caseCount":0,"resultCount":0,"passedCount":0,"failedCount":0,"errorCount":0,"hasPassRule":false,"hasError":false,"toolCallCount":0,"hasToolError":false,"summaryGrades":[]},"comparableRunIDs":[],"graders":[],"cases":[],"results":[],"grades":[],"steps":[]}}`
				case "getStats":
					body = `{"jsonrpc":"2.0","id":1,"result":{"storage":{"sizeBytes":0,"maxSizeBytes":0},"traces":{"traceCount":0,"spanCount":0,"serviceCount":0,"errorCount":0,"lastReceived":null},"logs":{"logCount":0,"errorCount":0,"lastReceived":null},"metrics":{"metricCount":0,"dataPointCount":0,"lastReceived":null},"rejections":[]}}`
				default:
					body = `{"jsonrpc":"2.0","id":1,"result":[]}`
				}
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Status:     "200 OK",
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(body)),
			}, nil
		})}
	}

	subcommands := [][]string{
		{"query", "select 1"},
		{"traces"},
		{"logs"},
		{"metrics"},
		{"services"},
		{"services", "connections", strings.Repeat("0", 64)},
		{"attributes", "keys"},
		{"attributes", "values", "http.method"},
		{"trace", "0123456789abcdef0123456789abcdef"},
		{"span", "000000000000002a"},
		{"log", "018f0000-0000-7000-8000-000000000001", "--json"},
		{"metric", "018f0000-0000-7000-8000-000000000001", "--json"},
		{"export", "trace", "0123456789abcdef0123456789abcdef"},
		{"import", importFile},
		{"settings"},
		{"stats"},
		{"evals"},
		{"eval", "018f0000-0000-7000-8000-000000000001"},
	}

	t.Run("saved host and browserPort apply when --endpoint is omitted", func(t *testing.T) {
		settingsPath := filepath.Join(t.TempDir(), "settings", "settings.json")
		require.NoError(t, settings.SaveFile(settingsPath, settings.FileValues{
			Host:        strVal("127.0.0.1"),
			BrowserPort: intVal(9005),
		}))
		for _, args := range subcommands {
			var seen []string
			_, _, err := execCLI(t, cliOptions{
				settingsPath: settingsPath,
				client:       captureClient(&seen),
			}, args...)
			require.NoError(t, err, "args=%v", args)
			require.NotEmpty(t, seen, "args=%v", args)
			assert.True(t, strings.HasPrefix(seen[0], "http://127.0.0.1:9005/"), "args=%v got=%s", args, seen[0])
		}
	})

	t.Run("explicit --endpoint overrides saved settings", func(t *testing.T) {
		settingsPath := filepath.Join(t.TempDir(), "settings", "settings.json")
		require.NoError(t, settings.SaveFile(settingsPath, settings.FileValues{
			Host:        strVal("127.0.0.1"),
			BrowserPort: intVal(9005),
		}))
		for _, baseArgs := range subcommands {
			var seen []string
			args := append(append([]string(nil), baseArgs...), "--endpoint", "http://127.0.0.1:9999")
			_, _, err := execCLI(t, cliOptions{
				settingsPath: settingsPath,
				client:       captureClient(&seen),
			}, args...)
			require.NoError(t, err, "args=%v", args)
			require.NotEmpty(t, seen, "args=%v", args)
			assert.True(t, strings.HasPrefix(seen[0], "http://127.0.0.1:9999/"), "args=%v got=%s", args, seen[0])
		}
	})

	t.Run("wildcard and IPv6 hosts map to connectable URLs", func(t *testing.T) {
		for _, tc := range []struct {
			host string
			port int
			want string
		}{
			{host: "0.0.0.0", port: 9010, want: "http://localhost:9010/rpc"},
			{host: "::", port: 9011, want: "http://localhost:9011/rpc"},
			{host: "::0", port: 9013, want: "http://localhost:9013/rpc"},
			{host: "0:0:0:0:0:0:0:0", port: 9014, want: "http://localhost:9014/rpc"},
			{host: "::1", port: 9012, want: "http://[::1]:9012/rpc"},
		} {
			settingsPath := filepath.Join(t.TempDir(), "settings", "settings.json")
			require.NoError(t, settings.SaveFile(settingsPath, settings.FileValues{
				Host:        strVal(tc.host),
				BrowserPort: intVal(tc.port),
			}))
			var seen []string
			_, _, err := execCLI(t, cliOptions{
				settingsPath: settingsPath,
				client:       captureClient(&seen),
			}, "query", "select 1")
			require.NoError(t, err)
			require.Equal(t, []string{tc.want}, seen)
		}
	})

	t.Run("missing or corrupt settings.json falls back to http://localhost:8000", func(t *testing.T) {
		missingPath := filepath.Join(t.TempDir(), "settings", "settings.json")
		var seenMissing []string
		_, _, err := execCLI(t, cliOptions{
			settingsPath: missingPath,
			client:       captureClient(&seenMissing),
		}, "query", "select 1")
		require.NoError(t, err)
		require.Equal(t, []string{"http://localhost:8000/rpc"}, seenMissing)

		corruptPath := filepath.Join(t.TempDir(), "settings", "settings.json")
		require.NoError(t, os.MkdirAll(filepath.Dir(corruptPath), 0o700))
		require.NoError(t, os.WriteFile(corruptPath, []byte(`{corrupt`), 0o600))
		var seenCorrupt []string
		_, _, err = execCLI(t, cliOptions{
			settingsPath: corruptPath,
			client:       captureClient(&seenCorrupt),
		}, "query", "select 1")
		require.NoError(t, err)
		require.Equal(t, []string{"http://localhost:8000/rpc"}, seenCorrupt)
	})
}

func decodeExactJSONFromReader(r io.Reader, target any) error {
	raw, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	return decodeExactJSON(raw, target)
}

func TestUnknownFlagRecoveryHints(t *testing.T) {
	client := offlineHTTPClient(t)
	for _, tc := range []struct {
		args     []string
		wantHint string
	}{
		{
			args:     []string{"logs", "--trace", "0123456789abcdef0123456789abcdef"},
			wantHint: "Hint: use --trace-id <traceId> on 'otel-desktop-viewer logs'",
		},
		{
			args:     []string{"logs", "--span", "0000000000000001"},
			wantHint: "Hint: use --span-id <spanId> on 'otel-desktop-viewer logs'",
		},
		{
			args:     []string{"span", "--trace", "0123456789abcdef0123456789abcdef", "0000000000000001"},
			wantHint: "Hint: pass the trace ID first as 'otel-desktop-viewer span <traceId> <spanId>'",
		},
		{
			args:     []string{"span", "--trace-id=0123456789abcdef0123456789abcdef", "0000000000000001"},
			wantHint: "Hint: pass the trace ID first as 'otel-desktop-viewer span <traceId> <spanId>'",
		},
		{
			args:     []string{"logs", "--search", "timeout"},
			wantHint: "Hint: use --body <text> to filter log bodies.",
		},
		{
			args:     []string{"traces", "--trace-id", "0123456789abcdef0123456789abcdef"},
			wantHint: "Hint: use 'otel-desktop-viewer trace <traceId>' to inspect one trace.",
		},
		{
			args:     []string{"trace", "0123456789abcdef0123456789abcdef", "--anchor", "latest"},
			wantHint: "Hint: 'otel-desktop-viewer trace <traceId>' inspects the entire trace without time flags.",
		},
		{
			args:     []string{"trace", "0123456789abcdef0123456789abcdef", "--all-time"},
			wantHint: "Hint: 'otel-desktop-viewer trace <traceId>' inspects the entire trace without time flags.",
		},
		{
			args:     []string{"query", "select 1", "--anchor", "latest"},
			wantHint: "Hint: 'otel-desktop-viewer query' does not accept time flags. Apply timestamp bounds in SQL",
		},
		{
			args:     []string{"query", "select 1", "--all-time"},
			wantHint: "Hint: 'otel-desktop-viewer query' does not accept time flags. Apply timestamp bounds in SQL",
		},
		{
			args:     []string{"logs", "--app", "user-service"},
			wantHint: "Hint: use --service <name> to filter by service.name",
		},
		{
			args:     []string{"traces", "--label", "env=prod"},
			wantHint: "Hint: use --where <key>=<value> to filter attributes",
		},
		{
			args:     []string{"metrics", "--label", "env=prod"},
			wantHint: "Hint: use --service <name> or --where <key>=<value> on 'otel-desktop-viewer metrics'",
		},
		{
			args:     []string{"metric", "http.requests", "--service-name", "checkout"},
			wantHint: "Hint: use --service <name> or --where service.name=<name> on 'otel-desktop-viewer metric <name>'",
		},
		{
			args:     []string{"evals", "--where", "model=test"},
			wantHint: "Hint: use --dataset <name> or --query <text> to filter evaluation runs.",
		},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			out, _, err := execCLI(t, cliOptions{client: client, mergeErr: true}, tc.args...)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "unknown flag:")
			assert.Contains(t, err.Error(), tc.wantHint)
			assert.NotContains(t, err.Error(), ";")
			assert.NotContains(t, err.Error(), "\u2014")
			assert.NotContains(t, out, "USAGE")
		})
	}

	_, _, err := execCLI(t, cliOptions{client: client}, "logs", "--unknown-flag-no-hint")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown flag: --unknown-flag-no-hint")
	assert.NotContains(t, err.Error(), "Hint:")
}

func TestPersistentEndpointBeforeAndAfterSubcommands(t *testing.T) {
	captureClient := func(seen *[]string) *http.Client {
		return &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			*seen = append(*seen, r.URL.Scheme+"://"+r.URL.Host+r.URL.Path)
			body := `{"jsonrpc":"2.0","id":1,"result":{"columns":[],"rows":[],"truncated":false}}`
			if strings.HasPrefix(r.URL.Path, "/export/") {
				body = `{"resourceSpans":[]}`
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Status:     "200 OK",
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(body)),
			}, nil
		})}
	}

	connID := strings.Repeat("0", 64)
	traceID := "0123456789abcdef0123456789abcdef"
	const targetEndpoint = "http://127.0.0.1:9998"
	cases := [][]string{
		{"services", "--endpoint", targetEndpoint, "connections", connID},
		{"services", "connections", connID, "--endpoint", targetEndpoint},
		{"attributes", "--endpoint", targetEndpoint, "keys"},
		{"attributes", "keys", "--endpoint", targetEndpoint},
		{"attributes", "--endpoint", targetEndpoint, "values", "http.method"},
		{"attributes", "values", "http.method", "--endpoint", targetEndpoint},
		{"export", "--endpoint", targetEndpoint, "trace", traceID},
		{"export", "trace", traceID, "--endpoint", targetEndpoint},
	}

	for _, args := range cases {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			var seen []string
			_, _, err := execCLI(t, cliOptions{client: captureClient(&seen)}, args...)
			require.NoError(t, err)
			require.NotEmpty(t, seen)
			assert.True(t, strings.HasPrefix(seen[0], targetEndpoint+"/"), "got %s", seen[0])
		})
	}

	helpPaths := [][]string{
		{"services"}, {"services", "connections"},
		{"attributes"}, {"attributes", "keys"}, {"attributes", "values"},
		{"export"}, {"export", "trace"}, {"export", "log"}, {"export", "metric"},
	}
	for _, path := range helpPaths {
		t.Run("help/"+strings.Join(path, " "), func(t *testing.T) {
			out, _, err := execCLI(t, cliOptions{client: offlineHTTPClient(t), mergeErr: true}, append(append([]string(nil), path...), "--help")...)
			require.NoError(t, err)
			assert.Equal(t, 1, strings.Count(out, "--endpoint"), "expected single --endpoint line in:\n%s", out)
		})
	}
}
