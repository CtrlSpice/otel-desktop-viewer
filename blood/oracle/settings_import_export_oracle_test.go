//go:build blood_oracle

package oracle

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/settings"
)

type settingsEvalInput struct {
	Kind          string               `json:"kind"`
	Input         string               `json:"input,omitempty"`
	FormatBytes   int64                `json:"formatBytes,omitempty"`
	TotalRam      uint64               `json:"totalRam,omitempty"`
	Saved         *settings.FileValues `json:"saved,omitempty"`
	Flags         *settings.FileValues `json:"flags,omitempty"`
	NextSaved     *settings.FileValues `json:"nextSaved,omitempty"`
	Scope         string               `json:"scope,omitempty"`
	CanonicalPath string               `json:"canonicalPath,omitempty"`
}

type settingsEvalOutput struct {
	ParseSizeOk     bool               `json:"parseSizeOk"`
	ParseSizeBytes  int64              `json:"parseSizeBytes"`
	ParseMemOk      bool               `json:"parseMemOk"`
	ParseMemBytes   int64              `json:"parseMemBytes"`
	Formatted       string             `json:"formatted"`
	MemBytes        int64              `json:"memBytes"`
	MemText         string             `json:"memText"`
	Ok              bool               `json:"ok"`
	InvalidSettings bool               `json:"invalidSettings"`
	Error           string             `json:"error"`
	Snapshot        *settings.Snapshot `json:"snapshot"`
	StorageId       string             `json:"storageId"`
}

func optStrPtr(s string) *string        { return &s }
func optIntPtr(v int) *int              { return &v }
func optBoolPtr(v bool) *bool           { return &v }
func optSlicePtr(v ...string) *[]string { cp := append([]string(nil), v...); return &cp }

func toGoOverrides(fv *settings.FileValues) settings.Overrides {
	if fv == nil {
		return settings.Overrides{}
	}
	return settings.Overrides{
		Host:                  fv.Host,
		HTTPPort:              fv.HTTPPort,
		GRPCPort:              fv.GRPCPort,
		BrowserPort:           fv.BrowserPort,
		OpenBrowser:           fv.OpenBrowser,
		DBMaxSize:             fv.DBMaxSize,
		DBMaxMemory:           fv.DBMaxMemory,
		SelfTelemetryEndpoint: fv.SelfTelemetryEndpoint,
		BlockedKeyPatterns:    fv.BlockedKeyPatterns,
		BlockedValues:         fv.BlockedValues,
	}
}

func runBloodSettingsEval(ctx context.Context, bloodBin string, cases []settingsEvalInput) ([]settingsEvalOutput, error) {
	payload, err := json.Marshal(cases)
	if err != nil {
		return nil, fmt.Errorf("marshal settings-eval cases: %w", err)
	}
	cmd := exec.CommandContext(ctx, bloodBin, "settings-eval")
	cmd.Stdin = bytes.NewReader(payload)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("otel-blood-ingest settings-eval failed: %w\nstderr: %s", err, stderr.String())
	}
	var results []settingsEvalOutput
	if err := json.Unmarshal(stdout.Bytes(), &results); err != nil {
		return nil, fmt.Errorf("unmarshal settings-eval output: %w\nstdout: %s", err, stdout.String())
	}
	return results, nil
}

func runBloodCLI(ctx context.Context, bloodBin string, env []string, args ...string) (string, string, error) {
	cmd := exec.CommandContext(ctx, bloodBin, args...)
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

func TestSettingsDifferentialParity(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	repoRoot, err := findRepoRoot()
	if err != nil {
		t.Fatalf("find repo root: %v", err)
	}
	_, bloodBin, err := resolveBinaries(repoRoot)
	if err != nil {
		t.Fatalf("resolve binaries: %v", err)
	}

	// 1. Batch pure differential parity: size parsing/formatting, RAM defaults, Resolve, RestartRequired, StorageID.
	var cases []settingsEvalInput

	sizeInputs := []struct {
		raw string
		fmt int64
	}{
		{"", 0},
		{"   \t\n", -1},
		{"0", 1},
		{"0B", 1 << 20},
		{"0MB", 512 << 20},
		{"0GB", 1 << 30},
		{"1B", 1536 << 20},
		{"64MB", 2 << 30},
		{"127MB", 4 << 30},
		{"128MB", 8 << 30},
		{"134217727", 24 << 30},
		{"134217728", math.MaxInt64},
		{"512MB", 0},
		{" 2 gb ", 1025 << 20},
		{"4KB", 4096},
		{"1TB", 1 << 40},
		{"0000001GB", 1 << 30},
		{"+2GB", 0},
		{"-1GB", 0},
		{"huge", 0},
		{"99999999TB", 0},
	}
	for _, s := range sizeInputs {
		cases = append(cases, settingsEvalInput{Kind: "size", Input: s.raw, FormatBytes: s.fmt})
	}

	ramTable := []uint64{
		0, 1, 512 << 20, 2 << 30, 4 << 30, (4 << 30) + 1, (4 << 30) + (2 << 20),
		6 << 30, 8 << 30, 12 << 30, 16 << 30, (16 << 30) - (128 << 20),
		18 << 30, 24 << 30, (32 << 30) - 1, 32 << 30, 64 << 30, math.MaxUint64, 10_000_000_000,
	}
	for _, ram := range ramTable {
		cases = append(cases, settingsEvalInput{Kind: "ram", TotalRam: ram})
	}

	// Host RAM for deterministic Resolve parity matches live Go host RAM (settings.Defaults() uses detected host RAM).
	liveRAMBytes := uint64(settings.DefaultDBMaxMemoryBytes()) * 4
	resolveCases := []struct {
		name      string
		saved     settings.FileValues
		flags     settings.FileValues
		nextSaved *settings.FileValues
	}{
		{name: "defaults"},
		{
			name: "precedence_and_normalization",
			saved: settings.FileValues{
				Host:                  optStrPtr(" 127.0.0.1 "),
				BrowserPort:           optIntPtr(9000),
				OpenBrowser:           optBoolPtr(false),
				DBMaxSize:             optStrPtr("0"),
				DBMaxMemory:           optStrPtr("512MB"),
				SelfTelemetryEndpoint: optStrPtr(" HTTP://localhost:4327/ "),
				BlockedKeyPatterns:    optSlicePtr("  (?i)^customer_id$  ", "(?i)^customer_id$"),
				BlockedValues:         optSlicePtr("/Users/moya"),
			},
			flags: settings.FileValues{
				BrowserPort:   optIntPtr(9090),
				DBMaxSize:     optStrPtr("512MB"),
				DBMaxMemory:   optStrPtr("1GB"),
				BlockedValues: optSlicePtr(`\bacme_[0-9]+`),
			},
			nextSaved: &settings.FileValues{
				Host:        optStrPtr("0.0.0.0"),
				BrowserPort: optIntPtr(9091),
			},
		},
		{
			name:      "empty_flags_restore_defaults",
			saved:     settings.FileValues{DBMaxSize: optStrPtr("512MB"), DBMaxMemory: optStrPtr("512MB")},
			flags:     settings.FileValues{DBMaxSize: optStrPtr(""), DBMaxMemory: optStrPtr("")},
			nextSaved: &settings.FileValues{DBMaxSize: optStrPtr("2048MB")},
		},
		{
			name:  "ipv6_and_https_endpoint",
			saved: settings.FileValues{Host: optStrPtr("::1"), SelfTelemetryEndpoint: optStrPtr("HTTPS://[::1]:4327/")},
		},
		{name: "bad_host_blank", saved: settings.FileValues{Host: optStrPtr("   ")}},
		{name: "bad_host_bracketed", saved: settings.FileValues{Host: optStrPtr("[::1]")}},
		{name: "bad_host_zone", saved: settings.FileValues{Host: optStrPtr("fe80::1%en0")}},
		{name: "bad_port_collision", saved: settings.FileValues{BrowserPort: optIntPtr(4318)}},
		{name: "bad_port_zero", saved: settings.FileValues{HTTPPort: optIntPtr(0)}},
		{name: "bad_memory_below_min", saved: settings.FileValues{DBMaxMemory: optStrPtr("64MB")}},
		{name: "bad_endpoint_path", saved: settings.FileValues{SelfTelemetryEndpoint: optStrPtr("http://localhost:4327/v1/traces")}},
		{name: "bad_endpoint_scheme", saved: settings.FileValues{SelfTelemetryEndpoint: optStrPtr("ftp://localhost:4327")}},
		{name: "bad_endpoint_backslash", saved: settings.FileValues{SelfTelemetryEndpoint: optStrPtr(`http://localhost\`)}},
		{name: "bad_regex_empty_match", saved: settings.FileValues{BlockedKeyPatterns: optSlicePtr(".*")}},
		{name: "bad_regex_syntax", saved: settings.FileValues{BlockedValues: optSlicePtr("(unclosed")}},
	}
	for _, rc := range resolveCases {
		sv := rc.saved
		fl := rc.flags
		ns := rc.nextSaved
		if ns == nil {
			ns = &sv
		}
		cases = append(cases, settingsEvalInput{
			Kind:      "resolve",
			TotalRam:  liveRAMBytes,
			Saved:     &sv,
			Flags:     &fl,
			NextSaved: ns,
		})
	}

	bloodOut, err := runBloodSettingsEval(ctx, bloodBin, cases)
	if err != nil {
		t.Fatalf("runBloodSettingsEval: %v", err)
	}
	if len(bloodOut) != len(cases) {
		t.Fatalf("settings-eval result length mismatch: got %d want %d", len(bloodOut), len(cases))
	}

	idx := 0
	for _, s := range sizeInputs {
		got := bloodOut[idx]
		idx++
		goSz, goSzErr := settings.ParseByteSize(s.raw)
		if got.ParseSizeOk != (goSzErr == nil) || (goSzErr == nil && got.ParseSizeBytes != goSz) {
			t.Errorf("ParseByteSize(%q): blood=(ok=%v,%d) go=(ok=%v,%d)", s.raw, got.ParseSizeOk, got.ParseSizeBytes, goSzErr == nil, goSz)
		}
		goMem, goMemErr := settings.ParseDBMaxMemory(s.raw)
		if got.ParseMemOk != (goMemErr == nil) || (goMemErr == nil && got.ParseMemBytes != goMem) {
			t.Errorf("ParseDBMaxMemory(%q): blood=(ok=%v,%d) go=(ok=%v,%d)", s.raw, got.ParseMemOk, got.ParseMemBytes, goMemErr == nil, goMem)
		}
		goFmt := settings.FormatByteLimit(s.fmt)
		if got.Formatted != goFmt {
			t.Errorf("FormatByteLimit(%d): blood=%q go=%q", s.fmt, got.Formatted, goFmt)
		}
	}

	for _, ram := range ramTable {
		got := bloodOut[idx]
		idx++
		wantBytes := settings.DefaultDBMaxMemoryBytesForRAM(ram)
		wantText := settings.DefaultDBMaxMemoryForRAM(ram)
		if got.MemBytes != wantBytes || got.MemText != wantText {
			t.Errorf("DefaultDBMaxMemoryForRAM(%d): blood=(%d,%q) go=(%d,%q)", ram, got.MemBytes, got.MemText, wantBytes, wantText)
		}
	}

	for _, rc := range resolveCases {
		got := bloodOut[idx]
		idx++
		goRes, goErr := settings.Resolve(rc.saved, toGoOverrides(&rc.flags))
		if goErr != nil {
			if got.Ok || !got.InvalidSettings {
				t.Errorf("Resolve(%s): expected invalid settings error, blood=%+v (goErr=%v)", rc.name, got, goErr)
			}
			continue
		}
		if !got.Ok || got.Snapshot == nil {
			t.Errorf("Resolve(%s): unexpected blood error: %+v", rc.name, got)
			continue
		}
		nextSaved := rc.saved
		if rc.nextSaved != nil {
			nextSaved = *rc.nextSaved
		}
		wantRestart := settings.RestartRequiredFields(goRes.Effective, goRes.Sources, goRes.Saved, nextSaved)
		if wantRestart == nil {
			wantRestart = []string{}
		}
		gotRestart := got.Snapshot.RestartRequiredFields
		if gotRestart == nil {
			gotRestart = []string{}
		}
		// Compare Effective, Saved, Sources, and RestartRequiredFields verbatim.
		if !reflect.DeepEqual(got.Snapshot.Effective, goRes.Effective) {
			t.Errorf("Resolve(%s) Effective mismatch:\n  blood: %+v\n  go:    %+v", rc.name, got.Snapshot.Effective, goRes.Effective)
		}
		if !reflect.DeepEqual(got.Snapshot.Saved, goRes.Saved) {
			t.Errorf("Resolve(%s) Saved mismatch:\n  blood: %+v\n  go:    %+v", rc.name, got.Snapshot.Saved, goRes.Saved)
		}
		if !reflect.DeepEqual(got.Snapshot.Sources, goRes.Sources) {
			t.Errorf("Resolve(%s) Sources mismatch:\n  blood: %+v\n  go:    %+v", rc.name, got.Snapshot.Sources, goRes.Sources)
		}
		if !reflect.DeepEqual(gotRestart, wantRestart) {
			t.Errorf("Resolve(%s) RestartRequiredFields mismatch: blood=%v go=%v", rc.name, gotRestart, wantRestart)
		}
	}

	// 2. Live CLI settings.json persistence, permissions, Go<->Blood cross-read/write, and StorageID parity.
	tmpDir := t.TempDir()
	settingsPath := settings.FilePath(tmpDir)

	// Blood CLI writes settings.json -> Go settings.LoadFile reads identical overrides + 0700/0600 perms.
	stdout, stderr, err := runBloodCLI(ctx, bloodBin, nil,
		"settings", "set",
		"--settings-file", settingsPath,
		"--host", "127.0.0.1",
		"--browser-port", "8090",
		"--open-browser=false",
		"--db-max-size", "512MB",
		"--db-max-memory", "1GB",
		"--self-telemetry-endpoint", "HTTP://localhost:4327/",
		"--redact-key-pattern", "(?i)^customer_id$",
		"--redact-value-pattern", "/Users/moya",
		"--json",
	)
	if err != nil {
		t.Fatalf("blood settings set failed: %v\nstderr: %s", err, stderr)
	}
	var bloodSnap settings.Snapshot
	if err := json.Unmarshal([]byte(stdout), &bloodSnap); err != nil {
		t.Fatalf("unmarshal blood settings snapshot: %v\nstdout: %s", err, stdout)
	}
	if bloodSnap.Effective.Host != "127.0.0.1" || bloodSnap.Effective.BrowserPort != 8090 || bloodSnap.Effective.OpenBrowser {
		t.Fatalf("unexpected blood effective settings: %+v", bloodSnap.Effective)
	}
	if bloodSnap.Effective.SelfTelemetryEndpoint != "http://localhost:4327" {
		t.Fatalf("expected normalized endpoint, got %q", bloodSnap.Effective.SelfTelemetryEndpoint)
	}

	if runtime.GOOS != "windows" {
		dirInfo, err := os.Stat(filepath.Dir(settingsPath))
		if err != nil || dirInfo.Mode().Perm() != 0o700 {
			t.Fatalf("expected settings dir mode 0700, got %v (err=%v)", dirInfo.Mode().Perm(), err)
		}
		fileInfo, err := os.Stat(settingsPath)
		if err != nil || fileInfo.Mode().Perm() != 0o600 {
			t.Fatalf("expected settings.json mode 0600, got %v (err=%v)", fileInfo.Mode().Perm(), err)
		}
	}

	goLoaded, err := settings.LoadFile(settingsPath)
	if err != nil {
		t.Fatalf("Go settings.LoadFile failed on Blood-written settings.json: %v", err)
	}
	if !reflect.DeepEqual(goLoaded, bloodSnap.Saved) {
		t.Fatalf("Go LoadFile vs Blood Saved mismatch:\n  go:    %+v\n  blood: %+v", goLoaded, bloodSnap.Saved)
	}

	// Blood settings reset clears saved overrides back to {}.
	resetOut, resetErr, err := runBloodCLI(ctx, bloodBin, nil, "settings", "reset", "--settings-file", settingsPath, "--json")
	if err != nil {
		t.Fatalf("blood settings reset failed: %v\nstderr: %s", err, resetErr)
	}
	var resetSnap settings.Snapshot
	if err := json.Unmarshal([]byte(resetOut), &resetSnap); err != nil {
		t.Fatalf("unmarshal reset snapshot: %v", err)
	}
	if resetSnap.Saved != (settings.FileValues{}) {
		t.Fatalf("expected empty saved values after reset, got %+v", resetSnap.Saved)
	}
	goAfterReset, err := settings.LoadFile(settingsPath)
	if err != nil || !reflect.DeepEqual(goAfterReset, settings.FileValues{}) {
		t.Fatalf("Go LoadFile after Blood reset failed: %+v (err=%v)", goAfterReset, err)
	}

	// StorageID CLI parity across managed dir and pinned DB file.
	managedDir := filepath.Join(tmpDir, "managed-sessions")
	if err := os.MkdirAll(managedDir, 0o700); err != nil {
		t.Fatalf("mkdir managed: %v", err)
	}
	goManagedID, err := settings.StorageID(managedDir, "")
	if err != nil {
		t.Fatalf("Go StorageID managed: %v", err)
	}
	blManagedID, blErr, err := runBloodCLI(ctx, bloodBin, nil, "settings", "--storage-id", "--app-data-dir", managedDir)
	if err != nil {
		t.Fatalf("Blood settings --storage-id managed failed: %v\nstderr: %s", err, blErr)
	}
	if strings.TrimSpace(blManagedID) != goManagedID {
		t.Fatalf("StorageID(managed) mismatch: blood=%q go=%q", strings.TrimSpace(blManagedID), goManagedID)
	}

	dbTarget := filepath.Join(tmpDir, "capture.duckdb")
	goDBID, err := settings.StorageID("", dbTarget)
	if err != nil {
		t.Fatalf("Go StorageID db: %v", err)
	}
	blDBID, blErr, err := runBloodCLI(ctx, bloodBin, nil, "settings", "--storage-id", "--db", dbTarget)
	if err != nil {
		t.Fatalf("Blood settings --storage-id db failed: %v\nstderr: %s", err, blErr)
	}
	if strings.TrimSpace(blDBID) != goDBID {
		t.Fatalf("StorageID(db) mismatch: blood=%q go=%q", strings.TrimSpace(blDBID), goDBID)
	}

	t.Logf("[PASS] Go internal/settings vs Blood pkg/settings differential parity verified (%d eval cases + CLI file/StorageID round-trips)", len(cases))
}

func TestOTLPFileImportDifferentialParity(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	repoRoot, err := findRepoRoot()
	if err != nil {
		t.Fatalf("find repo root: %v", err)
	}
	goBin, bloodBin, err := resolveBinaries(repoRoot)
	if err != nil {
		t.Fatalf("resolve binaries: %v", err)
	}
	ddlDir := filepath.Join(repoRoot, "desktopexporter", "internal", "store", "queries", "ddl")
	tmpDir := t.TempDir()

	// Build a multi-line OTLP JSONL file combining traces, logs, and metrics + secrets
	// alongside the standard testdata/otlp/small JSON files.
	smallDir := filepath.Join(repoRoot, "testdata", "otlp", "small")
	traceJSON := filepath.Join(smallDir, "traces.json")
	logJSON := filepath.Join(smallDir, "logs.json")
	metricJSON := filepath.Join(smallDir, "metrics.json")

	jsonlTrace := `{"resourceSpans":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"jsonl-edge"}}]},"scopeSpans":[{"scope":{"name":"jsonl.test","version":"1.0"},"spans":[{"traceId":"11111111111111111111111111111111","spanId":"2222222222222222","name":"POST /secret","kind":2,"startTimeUnixNano":"1791360100000000000","endTimeUnixNano":"1791360100050000000","attributes":[{"key":"api_key","value":{"stringValue":"sk_live_secret_value"}},{"key":"customer_badge","value":{"stringValue":"badge-99421"}},{"key":"safe.note","value":{"stringValue":"hello world"}}],"status":{"code":1}}]}]}]}`
	jsonlLog := `{"resourceLogs":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"jsonl-edge"}}]},"scopeLogs":[{"scope":{"name":"jsonl.test","version":"1.0"},"logRecords":[{"timeUnixNano":"1791360100025000000","observedTimeUnixNano":"1791360100026000000","traceId":"11111111111111111111111111111111","spanId":"2222222222222222","severityNumber":9,"severityText":"INFO","body":{"stringValue":"auth Bearer my_super_secret_token and /Users/alice/private"},"attributes":[{"key":"customer_badge","value":{"stringValue":"badge-99421"}}]}]}]}]}`
	jsonlMetric := `{"resourceMetrics":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"jsonl-edge"}}]},"scopeMetrics":[{"scope":{"name":"jsonl.test","version":"1.0"},"metrics":[{"name":"jsonl.requests","unit":"1","sum":{"aggregationTemporality":2,"isMonotonic":true,"dataPoints":[{"startTimeUnixNano":"1791360000000000000","timeUnixNano":"1791360100050000000","asInt":"7","attributes":[{"key":"customer_badge","value":{"stringValue":"badge-99421"}}]}]}}]}]}]}`

	mixedJSONL := filepath.Join(tmpDir, "mixed.jsonl")
	jsonlBody := "\xef\xbb\xbf" + jsonlTrace + "\n" + jsonlLog + "\n" + jsonlMetric + "\n"
	if err := os.WriteFile(mixedJSONL, []byte(jsonlBody), 0o600); err != nil {
		t.Fatalf("write mixed.jsonl: %v", err)
	}

	// 1. Ingest the exact same 4 files (small traces/logs/metrics + mixed.jsonl) into Go viewer with custom redaction rules.
	goDB := filepath.Join(tmpDir, "import_go.duckdb")
	ports, err := getFreePorts(3)
	if err != nil {
		t.Fatalf("getFreePorts: %v", err)
	}
	goCmd := exec.CommandContext(ctx, goBin,
		"--host", "127.0.0.1",
		"--http", fmt.Sprintf("%d", ports[0]),
		"--grpc", fmt.Sprintf("%d", ports[1]),
		"--browser-port", fmt.Sprintf("%d", ports[2]),
		"--open-browser=false",
		"--db", goDB,
		"--db-max-size", "0",
		"--redact-key-pattern", "(?i)^customer_badge$",
		"--redact-value-pattern", "/Users/alice",
	)
	var goOut bytes.Buffer
	goCmd.Stdout = &goOut
	goCmd.Stderr = &goOut
	if err := goCmd.Start(); err != nil {
		t.Fatalf("start go viewer: %v", err)
	}
	goEndpoint := fmt.Sprintf("http://127.0.0.1:%d", ports[2])
	if err := waitForGoRPC(ctx, goEndpoint, 30*time.Second); err != nil {
		_ = stopGracefully(goCmd)
		t.Fatalf("waitForGoRPC: %v\noutput:\n%s", err, goOut.String())
	}
	goImpCmd := exec.CommandContext(ctx, goBin, "import", "--endpoint", goEndpoint, traceJSON, logJSON, metricJSON, mixedJSONL)
	if out, err := goImpCmd.CombinedOutput(); err != nil {
		_ = stopGracefully(goCmd)
		t.Fatalf("go import failed: %v\n%s", err, string(out))
	}
	_ = stopGracefully(goCmd)

	// 2. Import the exact same 4 files directly via Blood `otel-blood-ingest import` with matching custom redaction rules!
	bloodDB := filepath.Join(tmpDir, "import_blood.duckdb")
	impStdout, impStderr, err := runBloodCLI(ctx, bloodBin, nil,
		"import",
		"--db", bloodDB,
		"--ddl-dir", ddlDir,
		"--redact-key-pattern", "(?i)^customer_badge$",
		"--redact-value-pattern", "/Users/alice",
		traceJSON, logJSON, metricJSON, mixedJSONL,
	)
	if err != nil {
		t.Fatalf("blood import failed: %v\nstdout: %s\nstderr: %s", err, impStdout, impStderr)
	}

	// 3. Compare Go vs Blood DuckDB databases row-for-row via unmodified Go viewer!
	goSrv, err := startViewerServer(ctx, goBin, goDB)
	if err != nil {
		t.Fatalf("start go viewer on goDB: %v", err)
	}
	defer goSrv.stop()

	bloodSrv, err := startViewerServer(ctx, goBin, bloodDB)
	if err != nil {
		t.Fatalf("start go viewer on bloodDB: %v", err)
	}
	defer bloodSrv.stop()

	dbChecks, err := compareDatabases(ctx, goSrv, bloodSrv)
	if err != nil {
		t.Fatalf("compareDatabases: %v", err)
	}
	cliChecks, err := compareCLICommands(ctx, goSrv, bloodSrv)
	if err != nil {
		t.Fatalf("compareCLICommands: %v", err)
	}
	for _, chk := range append(dbChecks, cliChecks...) {
		if !chk.Pass {
			t.Errorf("[FAIL] %s: %s", chk.Name, chk.Detail)
		} else {
			t.Logf("[PASS] %s (go=%d, blood=%d)", chk.Name, chk.GoRows, chk.BlRows)
		}
	}

	// Verify zero unredacted secret leakage in Blood's DuckDB!
	leakCheck, err := bloodSrv.querySQL(ctx, `
		select count(*)::varchar from (
			select 1 from spans where otel_value_json(attributes)::varchar ilike '%sk_live_secret%' or otel_value_json(attributes)::varchar ilike '%badge-99421%'
			union all
			select 1 from logs where otel_value_json(body)::varchar ilike '%my_super_secret_token%' or otel_value_json(body)::varchar ilike '%/Users/alice%' or otel_value_json(attributes)::varchar ilike '%badge-99421%'
			union all
			select 1 from metric_series where otel_value_json(attributes)::varchar ilike '%badge-99421%'
		)
	`, 10)
	if err != nil {
		t.Fatalf("secret leak query failed: %v", err)
	}
	if len(leakCheck.Rows) != 1 || fmt.Sprint(leakCheck.Rows[0][0]) != "0" {
		t.Fatalf("unredacted secret found in imported Blood DB: %v", leakCheck.Rows)
	}
}

func TestExportSnapshotAndSampleTelemetryOracle(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	repoRoot, err := findRepoRoot()
	if err != nil {
		t.Fatalf("find repo root: %v", err)
	}
	goBin, bloodBin, err := resolveBinaries(repoRoot)
	if err != nil {
		t.Fatalf("resolve binaries: %v", err)
	}
	ddlDir := filepath.Join(repoRoot, "desktopexporter", "internal", "store", "queries", "ddl")
	tmpDir := t.TempDir()

	// 1. Test `--sample` startup flag on `otel-blood-ingest serve`!
	serveDB := filepath.Join(tmpDir, "serve_sample.duckdb")
	serveCmd := exec.CommandContext(ctx, bloodBin,
		"serve",
		"--db", serveDB,
		"--listen", "127.0.0.1:0",
		"--ddl-dir", ddlDir,
		"--sample",
	)
	baseURL, cleanup, err := startBloodProcess(serveCmd)
	if err != nil {
		t.Fatalf("start blood serve --sample: %v", err)
	}
	if err := waitForHTTP(ctx, baseURL+"/healthz", 15*time.Second); err != nil {
		cleanup()
		t.Fatalf("blood --sample healthz: %v", err)
	}
	cleanup()

	// Verify `--sample` telemetry is queryable via Blood `query` CLI!
	qOut, qErr, err := runBloodCLI(ctx, bloodBin, nil,
		"query", "--db", serveDB, "--ddl-dir", ddlDir,
		"select (select count(*) from spans)::bigint as spans, (select count(*) from logs)::bigint as logs, (select count(*) from metric_points)::bigint as points, (select count(*) from exemplars)::bigint as exemplars",
	)
	if err != nil {
		t.Fatalf("blood query on --sample DB failed: %v\nstderr: %s", err, qErr)
	}
	if !strings.Contains(qOut, "10") || !strings.Contains(qOut, "8") {
		t.Fatalf("unexpected --sample query counts output: %s", qOut)
	}

	// Verify `--sample` telemetry is queryable via Blood `mcp` stdio!
	mcpCmd := exec.CommandContext(ctx, bloodBin, "mcp", "--db", serveDB, "--ddl-dir", ddlDir)
	mcpIn, err := mcpCmd.StdinPipe()
	if err != nil {
		t.Fatalf("mcp stdin pipe: %v", err)
	}
	mcpOut, err := mcpCmd.StdoutPipe()
	if err != nil {
		t.Fatalf("mcp stdout pipe: %v", err)
	}
	if err := mcpCmd.Start(); err != nil {
		t.Fatalf("start blood mcp: %v", err)
	}
	_, _ = fmt.Fprintln(mcpIn, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"oracle","version":"1.0"}}}`)
	_, _ = fmt.Fprintln(mcpIn, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"discover_telemetry","arguments":{"kind":"overview"}}}`)
	_ = mcpIn.Close()
	scanner := bufio.NewScanner(mcpOut)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	sawDiscover := false
	for scanner.Scan() {
		line := scanner.Text()
		if strings.Contains(line, `"id":2`) && strings.Contains(line, "api-gateway") && strings.Contains(line, "payment-service") {
			sawDiscover = true
		}
	}
	_ = mcpCmd.Wait()
	if !sawDiscover {
		t.Fatalf("expected MCP discover_telemetry on --sample DB to return seeded services")
	}

	// 2. Test `export` snapshot CLI: clean standalone .duckdb, 0600 perms, security guards, Go viewer parity!
	snapPath := filepath.Join(tmpDir, "exported_snapshot.duckdb")

	// Reject path traversal & self-export (avoid filepath.Join which cleans "..").
	traversalDest := tmpDir + string(os.PathSeparator) + ".." + string(os.PathSeparator) + "escape.duckdb"
	if _, _, err := runBloodCLI(ctx, bloodBin, nil, "export", "--db", serveDB, "--ddl-dir", ddlDir, "--output", traversalDest); err == nil {
		t.Fatalf("expected export to reject '..' traversal")
	}
	if _, _, err := runBloodCLI(ctx, bloodBin, nil, "export", "--db", serveDB, "--ddl-dir", ddlDir, "--output", serveDB, "--force"); err == nil {
		t.Fatalf("expected export to reject exporting onto active DB path")
	}

	// Export clean snapshot.
	expOut, expErr, err := runBloodCLI(ctx, bloodBin, nil, "export", "--db", serveDB, "--ddl-dir", ddlDir, "--output", snapPath)
	if err != nil {
		t.Fatalf("blood export failed: %v\nstderr: %s", err, expErr)
	}
	if !strings.Contains(expOut, `"bytesWritten"`) {
		t.Fatalf("unexpected export output: %s", expOut)
	}
	if runtime.GOOS != "windows" {
		st, err := os.Stat(snapPath)
		if err != nil || st.Mode().Perm() != 0o600 {
			t.Fatalf("expected exported snapshot mode 0600, got %v (err=%v)", st.Mode().Perm(), err)
		}
	}

	// Reject overwrite without --force; allow with --force; reject symlink even with --force.
	if _, _, err := runBloodCLI(ctx, bloodBin, nil, "export", "--db", serveDB, "--ddl-dir", ddlDir, "--output", snapPath); err == nil {
		t.Fatalf("expected export without --force to reject existing destination")
	}
	if _, expErr, err := runBloodCLI(ctx, bloodBin, nil, "export", "--db", serveDB, "--ddl-dir", ddlDir, "--output", snapPath, "--force"); err != nil {
		t.Fatalf("expected export with --force to succeed: %v\nstderr: %s", err, expErr)
	}
	symDest := filepath.Join(tmpDir, "sym_dest.duckdb")
	if err := os.Symlink(snapPath, symDest); err == nil {
		if _, _, err := runBloodCLI(ctx, bloodBin, nil, "export", "--db", serveDB, "--ddl-dir", ddlDir, "--output", symDest, "--force"); err == nil {
			t.Fatalf("expected export to reject symlink destination even with --force")
		}
	}

	// Open BOTH source DB and exported standalone snapshot in unmodified Go `otel-desktop-viewer`
	// and verify 100% identical tables, schemas, and rows!
	srcSrv, err := startViewerServer(ctx, goBin, serveDB)
	if err != nil {
		t.Fatalf("open source sample DB in Go viewer: %v", err)
	}
	defer srcSrv.stop()

	snapSrv, err := startViewerServer(ctx, goBin, snapPath)
	if err != nil {
		t.Fatalf("open exported snapshot DB in Go viewer: %v", err)
	}
	defer snapSrv.stop()

	checks, err := compareDatabases(ctx, srcSrv, snapSrv)
	if err != nil {
		t.Fatalf("compareDatabases(source vs snapshot): %v", err)
	}
	for _, chk := range checks {
		if !chk.Pass {
			t.Errorf("[FAIL] snapshot %s: %s", chk.Name, chk.Detail)
		} else {
			t.Logf("[PASS] snapshot %s (src=%d, snap=%d)", chk.Name, chk.GoRows, chk.BlRows)
		}
	}
}
