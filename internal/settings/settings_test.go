package settings

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func strPtr(v string) *string { return &v }
func intPtr(v int) *int       { return &v }
func boolPtr(v bool) *bool    { return &v }

func TestResolvePrecedenceAndSpecialValues(t *testing.T) {
	resolved, err := Resolve(FileValues{}, Overrides{})
	require.NoError(t, err)
	assert.Equal(t, Defaults(), resolved.Effective)
	assert.Equal(t, DefaultSources(), resolved.Sources)

	saved := FileValues{
		Host:                  strPtr(" 127.0.0.1 "),
		BrowserPort:           intPtr(9000),
		OpenBrowser:           boolPtr(false),
		DBMaxSize:             strPtr("0"),
		DBMaxMemory:           strPtr("512MB"),
		SelfTelemetryEndpoint: strPtr(" http://localhost:4327 "),
	}
	flags := Overrides{
		BrowserPort: intPtr(9090),
		DBMaxSize:   strPtr("512MB"),
		DBMaxMemory: strPtr("1GB"),
	}
	resolved, err = Resolve(saved, flags)
	require.NoError(t, err)
	assert.Equal(t, Values{
		Host:                  "127.0.0.1",
		HTTPPort:              4318,
		GRPCPort:              4317,
		BrowserPort:           9090,
		OpenBrowser:           false,
		DBMaxSize:             "512MB",
		DBMaxMemory:           "1GB",
		SelfTelemetryEndpoint: "http://localhost:4327",
		BlockedKeyPatterns:    []string{},
		BlockedValues:         []string{},
	}, resolved.Effective)
	assert.Equal(t, Sources{
		Host:                  SourceFile,
		HTTPPort:              SourceDefault,
		GRPCPort:              SourceDefault,
		BrowserPort:           SourceFlag,
		OpenBrowser:           SourceFile,
		DBMaxSize:             SourceFlag,
		DBMaxMemory:           SourceFlag,
		SelfTelemetryEndpoint: SourceFile,
		BlockedKeyPatterns:    SourceDefault,
		BlockedValues:         SourceDefault,
	}, resolved.Sources)

	// Empty --db-max-size CLI flag resolves to the default 2GB cap.
	emptyFlag := Overrides{DBMaxSize: strPtr("")}
	resolved, err = Resolve(FileValues{DBMaxSize: strPtr("512MB")}, emptyFlag)
	require.NoError(t, err)
	assert.Equal(t, DefaultDBMaxSize, resolved.Effective.DBMaxSize)
	assert.Equal(t, SourceFlag, resolved.Sources.DBMaxSize)

	// Empty --db-max-memory CLI flag resolves to the default limit.
	emptyMemFlag := Overrides{DBMaxMemory: strPtr("")}
	resolved, err = Resolve(FileValues{DBMaxMemory: strPtr("512MB")}, emptyMemFlag)
	require.NoError(t, err)
	assert.Equal(t, DefaultDBMaxMemory(), resolved.Effective.DBMaxMemory)
	assert.Equal(t, SourceFlag, resolved.Sources.DBMaxMemory)

	// Minimum dbMaxMemory (128MB) and larger values succeed.
	for _, mem := range []string{"128MB", "4GB"} {
		r, err := Resolve(FileValues{DBMaxMemory: strPtr(mem)}, Overrides{})
		require.NoError(t, err, mem)
		assert.Equal(t, mem, r.Effective.DBMaxMemory)
		assert.Equal(t, SourceFile, r.Sources.DBMaxMemory)
	}

	// Empty selfTelemetryEndpoint in file overrides default as SourceFile.
	resolved, err = Resolve(FileValues{SelfTelemetryEndpoint: strPtr("")}, Overrides{})
	require.NoError(t, err)
	assert.Equal(t, "", resolved.Effective.SelfTelemetryEndpoint)
	assert.Equal(t, SourceFile, resolved.Sources.SelfTelemetryEndpoint)

	// Valid unbracketed IPv6 host and valid selfTelemetryEndpoint formats succeed,
	// normalizing uppercase schemes and bare root slashes while keeping bare host:port clean.
	for _, tc := range []struct {
		host         string
		endpoint     string
		wantEndpoint string
	}{
		{host: "::1", endpoint: "http://localhost:4327", wantEndpoint: "http://localhost:4327"},
		{host: "localhost", endpoint: "HTTP://localhost:4327/", wantEndpoint: "http://localhost:4327"},
		{host: "::", endpoint: "https://[::1]:4327", wantEndpoint: "https://[::1]:4327"},
		{host: "localhost", endpoint: "HTTPS://otel.example.com:4317/", wantEndpoint: "https://otel.example.com:4317"},
		{host: "127.0.0.1", endpoint: "collector.example:4317", wantEndpoint: "collector.example:4317"},
		{host: "127.0.0.1", endpoint: "[::1]:4327", wantEndpoint: "[::1]:4327"},
	} {
		r, err := Resolve(FileValues{Host: strPtr(tc.host), SelfTelemetryEndpoint: strPtr(tc.endpoint)}, Overrides{})
		require.NoError(t, err, "%+v", tc)
		assert.Equal(t, tc.host, r.Effective.Host)
		assert.Equal(t, tc.wantEndpoint, r.Effective.SelfTelemetryEndpoint)
		require.NotNil(t, r.Saved.SelfTelemetryEndpoint)
		assert.Equal(t, tc.wantEndpoint, *r.Saved.SelfTelemetryEndpoint)
	}
}

func TestResolveValidationErrors(t *testing.T) {
	cases := []struct {
		name  string
		saved FileValues
		flags Overrides
	}{
		{name: "blank host", saved: FileValues{Host: strPtr("   ")}},
		{name: "host with spaces", saved: FileValues{Host: strPtr("local host")}},
		{name: "host with slash", saved: FileValues{Host: strPtr("localhost/path")}},
		{name: "host with query char", saved: FileValues{Host: strPtr("localhost?a=1")}},
		{name: "host with percent", saved: FileValues{Host: strPtr("100%host")}},
		{name: "bracketed ipv6 host", saved: FileValues{Host: strPtr("[::1]")}},
		{name: "bracketed wildcard host", saved: FileValues{Host: strPtr("[::]")}},
		{name: "host with port", saved: FileValues{Host: strPtr("localhost:8000")}},
		{name: "host with userinfo", saved: FileValues{Host: strPtr("user@localhost")}},
		{name: "host with angle bracket", saved: FileValues{Host: strPtr("bad<host")}},
		{name: "port zero", saved: FileValues{HTTPPort: intPtr(0)}},
		{name: "port too high", saved: FileValues{BrowserPort: intPtr(65536)}},
		{name: "saved port collides with default", saved: FileValues{BrowserPort: intPtr(4318)}},
		{name: "flag port collides with saved port", saved: FileValues{HTTPPort: intPtr(9000)}, flags: Overrides{GRPCPort: intPtr(9000)}},
		{name: "blank dbMaxSize in file", saved: FileValues{DBMaxSize: strPtr("")}},
		{name: "invalid dbMaxSize", saved: FileValues{DBMaxSize: strPtr("huge")}},
		{name: "plus sign dbMaxSize", saved: FileValues{DBMaxSize: strPtr("+2GB")}},
		{name: "overflow dbMaxSize", saved: FileValues{DBMaxSize: strPtr("99999999TB")}},
		{name: "blank dbMaxMemory in file", saved: FileValues{DBMaxMemory: strPtr("")}},
		{name: "zero dbMaxMemory in file", saved: FileValues{DBMaxMemory: strPtr("0")}},
		{name: "zero dbMaxMemory flag", flags: Overrides{DBMaxMemory: strPtr("0MB")}},
		{name: "invalid dbMaxMemory", saved: FileValues{DBMaxMemory: strPtr("huge")}},
		{name: "plus sign dbMaxMemory", saved: FileValues{DBMaxMemory: strPtr("+2GB")}},
		{name: "overflow dbMaxMemory", saved: FileValues{DBMaxMemory: strPtr("99999999TB")}},
		{name: "below minimum dbMaxMemory 64MB", saved: FileValues{DBMaxMemory: strPtr("64MB")}},
		{name: "below minimum dbMaxMemory 1B", saved: FileValues{DBMaxMemory: strPtr("1B")}},
		{name: "below minimum dbMaxMemory flag", flags: Overrides{DBMaxMemory: strPtr("127MB")}},
		{name: "endpoint with newline", saved: FileValues{SelfTelemetryEndpoint: strPtr("http://local\nhost:4327")}},
		{name: "endpoint with space", saved: FileValues{SelfTelemetryEndpoint: strPtr("http://localhost:4327 /bad")}},
		{name: "endpoint malformed url", saved: FileValues{SelfTelemetryEndpoint: strPtr("http://[::1")}},
		{name: "endpoint unsupported scheme", saved: FileValues{SelfTelemetryEndpoint: strPtr("ftp://localhost:4327")}},
		{name: "endpoint missing port", saved: FileValues{SelfTelemetryEndpoint: strPtr("not-an-endpoint")}},
		{name: "endpoint url path traces", saved: FileValues{SelfTelemetryEndpoint: strPtr("http://localhost:4327/v1/traces")}},
		{name: "endpoint url path metrics", saved: FileValues{SelfTelemetryEndpoint: strPtr("https://otel.example.com:4317/v1/metrics")}},
		{name: "endpoint double trailing slash", saved: FileValues{SelfTelemetryEndpoint: strPtr("http://localhost:4327//")}},
		{name: "endpoint empty query", saved: FileValues{SelfTelemetryEndpoint: strPtr("http://localhost:4327?")}},
		{name: "endpoint empty fragment", saved: FileValues{SelfTelemetryEndpoint: strPtr("http://localhost:4327#")}},
		{name: "endpoint percent encoded space", saved: FileValues{SelfTelemetryEndpoint: strPtr("http://localhost%20:4327")}},
		{name: "endpoint percent encoded newline", saved: FileValues{SelfTelemetryEndpoint: strPtr("http://localhost%0a:4327")}},
		{name: "endpoint empty port colon", saved: FileValues{SelfTelemetryEndpoint: strPtr("http://localhost:")}},
		{name: "endpoint bare plus port", saved: FileValues{SelfTelemetryEndpoint: strPtr("localhost:+4317")}},
		{name: "endpoint url plus port", saved: FileValues{SelfTelemetryEndpoint: strPtr("http://localhost:+4317")}},
		{name: "endpoint bare bracketed hostname", saved: FileValues{SelfTelemetryEndpoint: strPtr("[localhost]:4317")}},
		{name: "endpoint bare bracketed ipv4", saved: FileValues{SelfTelemetryEndpoint: strPtr("[127.0.0.1]:4317")}},
		{name: "endpoint url bracketed hostname", saved: FileValues{SelfTelemetryEndpoint: strPtr("http://[localhost]:4317")}},
		{name: "endpoint url bracketed ipv4", saved: FileValues{SelfTelemetryEndpoint: strPtr("http://[127.0.0.1]:4317")}},
		{name: "endpoint bare invalid host char", saved: FileValues{SelfTelemetryEndpoint: strPtr("bad<host:4317")}},
		{name: "endpoint url trailing backslash", saved: FileValues{SelfTelemetryEndpoint: strPtr(`http://localhost\`)}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Resolve(tc.saved, tc.flags)
			require.ErrorIs(t, err, ErrInvalidSettings)
		})
	}
}

func TestRestartRequiredFields(t *testing.T) {
	defaults := Defaults()
	noSources := DefaultSources()

	assert.Empty(t, RestartRequiredFields(defaults, noSources, FileValues{}, FileValues{}))

	// Equivalent byte size units do not require restart.
	equivMemory := fmt.Sprintf("%dMB", DefaultDBMaxMemoryBytes()>>20)
	assert.Empty(t, RestartRequiredFields(defaults, noSources, FileValues{}, FileValues{DBMaxSize: strPtr("2048MB"), DBMaxMemory: strPtr(equivMemory)}))

	// Modifying saved settings marks changed fields, and reverting clears them.
	edited := FileValues{Host: strPtr("0.0.0.0"), BrowserPort: intPtr(8080)}
	assert.Equal(t, []string{"host", "browserPort"}, RestartRequiredFields(defaults, noSources, FileValues{}, edited))
	assert.Empty(t, RestartRequiredFields(defaults, noSources, FileValues{}, FileValues{}))

	// Launching with a one-off CLI flag does not mark restartRequired until the saved field changes.
	resolved, err := Resolve(FileValues{}, Overrides{BrowserPort: intPtr(9090)})
	require.NoError(t, err)
	assert.Empty(t, RestartRequiredFields(resolved.Effective, resolved.Sources, FileValues{}, FileValues{}))
	assert.Empty(t, RestartRequiredFields(resolved.Effective, resolved.Sources, FileValues{}, FileValues{BrowserPort: intPtr(8000)}))
	assert.Empty(t, RestartRequiredFields(resolved.Effective, resolved.Sources, FileValues{BrowserPort: intPtr(8000)}, FileValues{}))
	assert.Equal(t, []string{"browserPort"}, RestartRequiredFields(resolved.Effective, resolved.Sources, FileValues{}, FileValues{BrowserPort: intPtr(9091)}))
	assert.Empty(t, RestartRequiredFields(resolved.Effective, resolved.Sources, FileValues{}, FileValues{BrowserPort: intPtr(9090)}))
}

func TestLoadAndSaveFile(t *testing.T) {
	dir := t.TempDir()
	path := FilePath(dir)

	// Missing file returns empty overrides without creating directories.
	loaded, err := LoadFile(path)
	require.NoError(t, err)
	assert.Equal(t, FileValues{}, loaded)

	toSave := FileValues{
		Host:        strPtr("127.0.0.1"),
		BrowserPort: intPtr(8090),
		OpenBrowser: boolPtr(false),
		DBMaxSize:   strPtr("512MB"),
		DBMaxMemory: strPtr("1GB"),
	}
	require.NoError(t, SaveFile(path, toSave))

	if runtime.GOOS != "windows" {
		dirInfo, err := os.Stat(filepath.Dir(path))
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o700), dirInfo.Mode().Perm())

		fileInfo, err := os.Stat(path)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), fileInfo.Mode().Perm())
	}

	reloaded, err := LoadFile(path)
	require.NoError(t, err)
	assert.Equal(t, toSave, reloaded)

	// Uppercase http(s) schemes are normalized on both SaveFile and LoadFile, while bare host:port stays bare.
	require.NoError(t, SaveFile(path, FileValues{SelfTelemetryEndpoint: strPtr("HTTP://localhost:4327/")}))
	rawSaved, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(rawSaved), `"http://localhost:4327"`)

	require.NoError(t, os.WriteFile(path, []byte(`{"selfTelemetryEndpoint":"HTTPS://otel.example.com:4317/"}`), 0o600))
	reloaded, err = LoadFile(path)
	require.NoError(t, err)
	require.NotNil(t, reloaded.SelfTelemetryEndpoint)
	assert.Equal(t, "https://otel.example.com:4317", *reloaded.SelfTelemetryEndpoint)

	require.NoError(t, SaveFile(path, FileValues{SelfTelemetryEndpoint: strPtr("localhost:4327")}))
	reloaded, err = LoadFile(path)
	require.NoError(t, err)
	require.NotNil(t, reloaded.SelfTelemetryEndpoint)
	assert.Equal(t, "localhost:4327", *reloaded.SelfTelemetryEndpoint)

	// Corrupt, unknown-field, trailing, non-object, symlink, and oversized inputs fail.
	badCases := []struct {
		name string
		body []byte
	}{
		{name: "invalid utf8", body: []byte{0xff, 0xfe}},
		{name: "array json", body: []byte(`[]`)},
		{name: "unknown field", body: []byte(`{"unknown":true}`)},
		{name: "trailing token", body: []byte(`{} 1`)},
		{name: "malformed json", body: []byte(`{`)},
		{name: "oversized", body: []byte(`{"host":"` + strings.Repeat("a", MaxSettingsFileBytes) + `"}`)},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			badDir := t.TempDir()
			badPath := FilePath(badDir)
			require.NoError(t, os.MkdirAll(filepath.Dir(badPath), 0o700))
			require.NoError(t, os.WriteFile(badPath, tc.body, 0o600))
			_, err := LoadFile(badPath)
			require.ErrorIs(t, err, ErrSettingsFile)
			assert.NotErrorIs(t, err, ErrInvalidSettings)
		})
	}

	_, err = LoadFile("")
	require.ErrorIs(t, err, ErrSettingsFile)
	require.ErrorIs(t, SaveFile("   ", FileValues{}), ErrSettingsFile)

	symlinkDir := t.TempDir()
	target := filepath.Join(symlinkDir, "real.json")
	require.NoError(t, os.WriteFile(target, []byte(`{}`), 0o600))
	link := filepath.Join(symlinkDir, SettingsFileName)
	if symlinkErr := os.Symlink(target, link); symlinkErr == nil {
		_, err := LoadFile(link)
		require.ErrorIs(t, err, ErrSettingsFile)
	}
}

func TestManagerLifecycle(t *testing.T) {
	ctx := context.Background()
	path := FilePath(t.TempDir())
	running := Defaults()
	mgr := NewManager(path, running, DefaultSources(), FileValues{})

	snap, err := mgr.Get(ctx)
	require.NoError(t, err)
	assert.Equal(t, running, snap.Effective)
	assert.Equal(t, Defaults(), snap.Defaults)
	assert.False(t, snap.RestartRequired)
	assert.Empty(t, snap.RestartRequiredFields)

	snap, err = mgr.Update(ctx, FileValues{BrowserPort: intPtr(8085), DBMaxSize: strPtr("4GB"), DBMaxMemory: strPtr("4GB")})
	require.NoError(t, err)
	assert.True(t, snap.RestartRequired)
	assert.Equal(t, []string{"browserPort", "dbMaxSize", "dbMaxMemory"}, snap.RestartRequiredFields)
	assert.Equal(t, running, snap.Effective)

	// Resetting back via nil clears restartRequired.
	snap, err = mgr.Update(ctx, FileValues{})
	require.NoError(t, err)
	assert.False(t, snap.RestartRequired)
	assert.Empty(t, snap.RestartRequiredFields)

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = mgr.Get(canceled)
	require.ErrorIs(t, err, context.Canceled)
	_, err = mgr.Update(canceled, FileValues{})
	require.ErrorIs(t, err, context.Canceled)
}

func slicePtr(v ...string) *[]string {
	cp := append([]string(nil), v...)
	return &cp
}

func TestCustomRedactionPatternsAndLiveManagerUpdate(t *testing.T) {
	ctx := context.Background()

	// Empty pattern slice in FileValues normalizes to nil and SourceDefault.
	emptySliceResolved, err := Resolve(FileValues{BlockedKeyPatterns: slicePtr()}, Overrides{})
	require.NoError(t, err)
	assert.Nil(t, emptySliceResolved.Saved.BlockedKeyPatterns)
	assert.Equal(t, SourceDefault, emptySliceResolved.Sources.BlockedKeyPatterns)
	assert.Equal(t, []string{}, emptySliceResolved.Effective.BlockedKeyPatterns)

	// Resolve trims, deduplicates, and adds CLI flag patterns onto saved rules.
	resolved, err := Resolve(
		FileValues{
			BlockedKeyPatterns: slicePtr("  (?i)^customer_id$  ", "(?i)^customer_id$"),
			BlockedValues:      slicePtr("/Users/moya"),
		},
		Overrides{
			BlockedValues: slicePtr(`\bacme_[0-9]+`),
		},
	)
	require.NoError(t, err)
	assert.Equal(t, []string{"(?i)^customer_id$"}, resolved.Effective.BlockedKeyPatterns)
	assert.Equal(t, []string{"/Users/moya", `\bacme_[0-9]+`}, resolved.Effective.BlockedValues)
	assert.Equal(t, SourceFile, resolved.Sources.BlockedKeyPatterns)
	assert.Equal(t, SourceFlag, resolved.Sources.BlockedValues)

	for _, bad := range []FileValues{
		{BlockedKeyPatterns: slicePtr("")},
		{BlockedKeyPatterns: slicePtr(".*")},
		{BlockedKeyPatterns: slicePtr(`\b`)},
		{BlockedValues: slicePtr("line1\nline2")},
		{BlockedValues: slicePtr("(unclosed")},
	} {
		_, err := Resolve(bad, Overrides{})
		require.ErrorIs(t, err, ErrInvalidSettings)
	}
	_, err = Resolve(FileValues{}, Overrides{BlockedKeyPatterns: slicePtr(".*")})
	require.ErrorIs(t, err, ErrInvalidSettings)

	// Live applier updates Effective immediately without marking restartRequired.
	path := FilePath(t.TempDir())
	var appliedKeys, appliedValues []string
	mgr := NewManager(
		path,
		Defaults(),
		DefaultSources(),
		FileValues{},
		WithRedactionApplier(func(keys, values []string) error {
			appliedKeys = append([]string(nil), keys...)
			appliedValues = append([]string(nil), values...)
			return nil
		}),
	)

	snap, err := mgr.Update(ctx, FileValues{
		BlockedKeyPatterns: slicePtr("(?i)^ssn$"),
		BlockedValues:      slicePtr("/Users/moya"),
	})
	require.NoError(t, err)
	assert.False(t, snap.RestartRequired)
	assert.Empty(t, snap.RestartRequiredFields)
	assert.Equal(t, []string{"(?i)^ssn$"}, snap.Effective.BlockedKeyPatterns)
	assert.Equal(t, []string{"/Users/moya"}, snap.Effective.BlockedValues)
	assert.Equal(t, SourceFile, snap.Sources.BlockedKeyPatterns)
	assert.Equal(t, SourceFile, snap.Sources.BlockedValues)
	assert.Equal(t, []string{"(?i)^ssn$"}, appliedKeys)
	assert.Equal(t, []string{"/Users/moya"}, appliedValues)

	// When launched with CLI redaction flags, live updates merge saved rules with active CLI flags immediately.
	flagRun := Defaults()
	flagRun.BlockedValues = []string{"initial_saved", "flag_secret_[0-9]+"}
	flagSources := DefaultSources()
	flagSources.BlockedValues = SourceFlag
	flagMgr := NewManager(
		FilePath(t.TempDir()),
		flagRun,
		flagSources,
		FileValues{BlockedValues: slicePtr("initial_saved")},
		WithFlagRedactionPatterns(nil, []string{"flag_secret_[0-9]+"}),
		WithRedactionApplier(func(keys, values []string) error {
			appliedKeys = append([]string(nil), keys...)
			appliedValues = append([]string(nil), values...)
			return nil
		}),
	)
	flagSnap, err := flagMgr.Update(ctx, FileValues{
		BlockedKeyPatterns: slicePtr("(?i)^badge$"),
		BlockedValues:      slicePtr("saved_secret_[0-9]+"),
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"(?i)^badge$"}, flagSnap.Effective.BlockedKeyPatterns)
	assert.Equal(t, []string{"saved_secret_[0-9]+", "flag_secret_[0-9]+"}, flagSnap.Effective.BlockedValues)
	assert.Equal(t, []string{"saved_secret_[0-9]+", "flag_secret_[0-9]+"}, appliedValues)
	assert.Equal(t, SourceFlag, flagSnap.Sources.BlockedValues)
	assert.False(t, flagSnap.RestartRequired)
	assert.Empty(t, flagSnap.RestartRequiredFields)
}

func TestParseDBMaxMemory(t *testing.T) {
	cases := []struct {
		input   string
		want    int64
		wantErr bool
	}{
		{input: "", want: -1},
		{input: "  ", want: -1},
		{input: "0", wantErr: true},
		{input: "0B", wantErr: true},
		{input: "0MB", wantErr: true},
		{input: "0GB", wantErr: true},
		{input: "128MB", want: MinDBMaxMemoryBytes},
		{input: "2GB", want: 2 << 30},
		{input: "1B", wantErr: true},
		{input: "64MB", wantErr: true},
		{input: "134217727", wantErr: true},
		{input: "134217728", want: MinDBMaxMemoryBytes},
		{input: "bad", wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.input, func(t *testing.T) {
			got, err := ParseDBMaxMemory(tc.input)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestDefaultDBMaxMemoryForRAM(t *testing.T) {
	const (
		mib = int64(1 << 20)
		gib = int64(1 << 30)
	)
	cases := []struct {
		name      string
		totalRAM  uint64
		wantBytes int64
		wantText  string
	}{
		{name: "unknown zero", totalRAM: 0, wantBytes: 2 * gib, wantText: "2GB"},
		{name: "tiny 1 byte", totalRAM: 1, wantBytes: 1 * gib, wantText: "1GB"},
		{name: "tiny 512 MiB", totalRAM: 512 << 20, wantBytes: 1 * gib, wantText: "1GB"},
		{name: "tiny 2 GiB host", totalRAM: 2 << 30, wantBytes: 1 * gib, wantText: "1GB"},
		{name: "4 GiB host", totalRAM: 4 << 30, wantBytes: 1 * gib, wantText: "1GB"},
		{name: "just above 4 GiB rounds to 1 GiB", totalRAM: (4 << 30) + 1, wantBytes: 1 * gib, wantText: "1GB"},
		{name: "half MiB boundary rounds up", totalRAM: (4 << 30) + (2 << 20), wantBytes: 1025 * mib, wantText: "1025MB"},
		{name: "6 GiB host", totalRAM: 6 << 30, wantBytes: 1536 * mib, wantText: "1536MB"},
		{name: "8 GiB host", totalRAM: 8 << 30, wantBytes: 2 * gib, wantText: "2GB"},
		{name: "12 GiB host", totalRAM: 12 << 30, wantBytes: 3 * gib, wantText: "3GB"},
		{name: "16 GiB host", totalRAM: 16 << 30, wantBytes: 4 * gib, wantText: "4GB"},
		{name: "16 GiB Linux MemTotal", totalRAM: (16 << 30) - (128 << 20), wantBytes: 4064 * mib, wantText: "4064MB"},
		{name: "18 GiB host", totalRAM: 18 << 30, wantBytes: 4608 * mib, wantText: "4608MB"},
		{name: "24 GiB host", totalRAM: 24 << 30, wantBytes: 6 * gib, wantText: "6GB"},
		{name: "just below 32 GiB", totalRAM: (32 << 30) - 1, wantBytes: 8 * gib, wantText: "8GB"},
		{name: "32 GiB host", totalRAM: 32 << 30, wantBytes: 8 * gib, wantText: "8GB"},
		{name: "64 GiB host", totalRAM: 64 << 30, wantBytes: 8 * gib, wantText: "8GB"},
		{name: "max uint64", totalRAM: math.MaxUint64, wantBytes: 8 * gib, wantText: "8GB"},
		{name: "non-binary 10GB", totalRAM: 10_000_000_000, wantBytes: 2384 * mib, wantText: "2384MB"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.wantBytes, DefaultDBMaxMemoryBytesForRAM(tc.totalRAM))
			assert.Equal(t, tc.wantText, DefaultDBMaxMemoryForRAM(tc.totalRAM))
			parsed, err := ParseDBMaxMemory(tc.wantText)
			require.NoError(t, err)
			assert.Equal(t, tc.wantBytes, parsed)
		})
	}
}

func TestDefaultDBMaxMemoryLiveHost(t *testing.T) {
	if runtime.GOOS == "darwin" || runtime.GOOS == "linux" || runtime.GOOS == "windows" {
		total, ok := queryHostMemoryBytes()
		require.True(t, ok)
		require.Positive(t, total)
	}

	gotBytes := DefaultDBMaxMemoryBytes()
	assert.GreaterOrEqual(t, gotBytes, int64(MinDefaultDBMaxMemoryBytes))
	assert.LessOrEqual(t, gotBytes, int64(MaxDefaultDBMaxMemoryBytes))

	parsed, err := ParseDBMaxMemory(DefaultDBMaxMemory())
	require.NoError(t, err)
	assert.Equal(t, gotBytes, parsed)
}

func TestFormatByteLimit(t *testing.T) {
	assert.Equal(t, "0", FormatByteLimit(0))
	assert.Equal(t, "1MB", FormatByteLimit(1))
	assert.Equal(t, "1GB", FormatByteLimit(1<<30))
	assert.Equal(t, "1536MB", FormatByteLimit(1536<<20))
	assert.Equal(t, "8GB", FormatByteLimit(8<<30))

	maxFormatted := FormatByteLimit(math.MaxInt64)
	assert.Equal(t, "8796093022207MB", maxFormatted)
	parsedMax, err := ParseByteSize(maxFormatted)
	require.NoError(t, err)
	assert.Greater(t, parsedMax, int64(0))
	assert.LessOrEqual(t, parsedMax, int64(math.MaxInt64))
}

func TestSaveFileEnforcesMaxSettingsFileBytesBeforeWrite(t *testing.T) {
	dir := t.TempDir()
	path := FilePath(dir)

	initial := FileValues{DBMaxMemory: strPtr("512MB")}
	require.NoError(t, SaveFile(path, initial))

	padded := strings.Repeat("0", MaxSettingsFileBytes) + "1GB"
	err := SaveFile(path, FileValues{DBMaxMemory: strPtr(padded)})
	require.ErrorIs(t, err, ErrSettingsFile)
	require.ErrorIs(t, err, ErrInvalidSettings)

	reloaded, loadErr := LoadFile(path)
	require.NoError(t, loadErr)
	assert.Equal(t, initial, reloaded, "oversized save must not corrupt or replace existing file")

	// A missing target path must not even create parent directories when encoded size exceeds the cap.
	freshPath := FilePath(t.TempDir())
	err = SaveFile(freshPath, FileValues{DBMaxMemory: strPtr(padded)})
	require.ErrorIs(t, err, ErrSettingsFile)
	_, statErr := os.Stat(filepath.Dir(freshPath))
	assert.ErrorIs(t, statErr, os.ErrNotExist)
}

func TestDefaultAppDataDirEnvOverride(t *testing.T) {
	customDir := filepath.Join(t.TempDir(), "custom-data")
	t.Setenv(AppDataDirEnv, customDir)
	got, err := DefaultAppDataDir()
	require.NoError(t, err)
	assert.Equal(t, filepath.Clean(customDir), got)

	t.Setenv(AppDataDirEnv, "relative/path")
	_, err = DefaultAppDataDir()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid application data directory")

	t.Setenv(AppDataDirEnv, filepath.Join(t.TempDir(), "bad?dir"))
	_, err = DefaultAppDataDir()
	require.Error(t, err)

	t.Setenv(AppDataDirEnv, filepath.Join(t.TempDir(), "bad%dir"))
	_, err = DefaultAppDataDir()
	require.Error(t, err)
}

func TestStorageID(t *testing.T) {
	base := t.TempDir()
	managedDir := filepath.Join(base, "managed")
	require.NoError(t, os.MkdirAll(managedDir, 0o700))

	linkDir := filepath.Join(base, "managed-link")
	require.NoError(t, os.Symlink(managedDir, linkDir))

	managedID, err := StorageID(managedDir, "")
	require.NoError(t, err)
	assert.Len(t, managedID, 64)

	linkID, err := StorageID(linkDir, "")
	require.NoError(t, err)
	assert.Equal(t, managedID, linkID, "symlinks to the same managed directory must match")

	dbA := filepath.Join(base, "a.duckdb")
	dbB := filepath.Join(base, "b.duckdb")
	idA, err := StorageID(managedDir, dbA)
	require.NoError(t, err)
	idB, err := StorageID(managedDir, dbB)
	require.NoError(t, err)
	assert.NotEqual(t, managedID, idA)
	assert.NotEqual(t, idA, idB)

	// Relative path to the same file produces the same ID.
	origWD, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(base))
	t.Cleanup(func() { _ = os.Chdir(origWD) })
	idARel, err := StorageID("", "a.duckdb")
	require.NoError(t, err)
	assert.Equal(t, idA, idARel)
}
