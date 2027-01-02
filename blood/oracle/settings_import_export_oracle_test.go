//go:build blood_oracle

package oracle

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/settings"
	"github.com/klauspost/compress/zstd"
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

type bloodImportFileSummary struct {
	File             string   `json:"file"`
	AcceptedRequests uint64   `json:"acceptedRequests"`
	TracesAccepted   uint64   `json:"tracesAccepted"`
	LogsAccepted     uint64   `json:"logsAccepted"`
	MetricsAccepted  uint64   `json:"metricsAccepted"`
	RejectedRecords  uint64   `json:"rejectedRecords"`
	Issues           []string `json:"issues"`
}

type bloodImportReport struct {
	Files                 []bloodImportFileSummary `json:"files"`
	TotalAcceptedRequests uint64                   `json:"totalAcceptedRequests"`
	TracesAccepted        uint64                   `json:"tracesAccepted"`
	LogsAccepted          uint64                   `json:"logsAccepted"`
	MetricsAccepted       uint64                   `json:"metricsAccepted"`
	RejectedRecords       uint64                   `json:"rejectedRecords"`
}

func optStrPtr(s string) *string        { return &s }
func optIntPtr(v int) *int              { return &v }
func optSlicePtr(v ...string) *[]string { cp := append([]string(nil), v...); return &cp }

func toGoOverrides(fv *settings.FileValues) settings.Overrides {
	if fv == nil {
		return settings.Overrides{}
	}
	return settings.Overrides{
		Host:                  fv.Host,
		HTTPPort:              fv.HTTPPort,
		GRPCPort:              fv.GRPCPort,
		DBMaxSize:             fv.DBMaxSize,
		DBMaxMemory:           fv.DBMaxMemory,
		SelfTelemetryEndpoint: fv.SelfTelemetryEndpoint,
		BlockedKeyPatterns:    fv.BlockedKeyPatterns,
		BlockedValues:         fv.BlockedValues,
	}
}

func resolveOracleHarnessBin(repoRoot string) (string, error) {
	harnessBin := strings.TrimSpace(os.Getenv("ORACLE_HARNESS_BIN"))
	if harnessBin == "" {
		harnessBin = filepath.Join(repoRoot, "blood", "bin", "otel-blood-oracle-harness")
	}
	if _, err := os.Stat(harnessBin); err != nil {
		return "", fmt.Errorf("oracle harness binary not found at %s (run `make -C blood build-oracle-harness`): %w", harnessBin, err)
	}
	return harnessBin, nil
}

func runBloodSettingsEval(ctx context.Context, harnessBin string, cases []settingsEvalInput) ([]settingsEvalOutput, error) {
	payload, err := json.Marshal(cases)
	if err != nil {
		return nil, fmt.Errorf("marshal settings-eval cases: %w", err)
	}
	cmd := exec.CommandContext(ctx, harnessBin, "settings-eval")
	cmd.Stdin = bytes.NewReader(payload)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("otel-blood-oracle-harness settings-eval failed: %w\nstderr: %s", err, stderr.String())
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
	harnessBin, err := resolveOracleHarnessBin(repoRoot)
	if err != nil {
		t.Fatalf("resolve oracle harness: %v", err)
	}

	// Verify production binary does NOT expose test-only `settings-eval` or web-era flags.
	if _, _, err := runBloodCLI(ctx, bloodBin, nil, "settings-eval"); err == nil {
		t.Fatalf("production binary must not accept test-only settings-eval subcommand")
	}
	for _, obsoleteArgs := range [][]string{
		{"settings", "set", "--browser-port", "8090"},
		{"settings", "set", "--open-browser=false"},
		{"settings", "set", "--no-open-browser"},
	} {
		if _, _, err := runBloodCLI(ctx, bloodBin, nil, obsoleteArgs...); err == nil {
			t.Fatalf("expected obsolete web-era flag %v to be rejected", obsoleteArgs)
		}
	}

	// 1. Batch pure differential parity: size parsing/formatting (including i64 boundaries),
	// RAM defaults, Resolve, RestartRequired, and out-of-range i64 port guards.
	var cases []settingsEvalInput

	sizeInputs := []struct {
		raw string
		fmt int64
	}{
		{"", 0},
		{"   \t\n", -1},
		{"0", 1},
		{"-0", 0},
		{"-0MB", 0},
		{"0B", 1 << 20},
		{"0MB", 512 << 20},
		{"0GB", 1 << 30},
		{"1B", 1536 << 20},
		{"64MB", 2 << 30},
		{"127MB", 4 << 30},
		{"128MB", 8 << 30},
		{"134217727", 24 << 30},
		{"134217728", math.MaxInt64},
		{"512MB", math.MaxInt64 - 1},
		{" 2 gb ", 1025 << 20},
		{"4KB", 4096},
		{"1TB", 1 << 40},
		{"0000001GB", 1 << 30},
		{"0000000000000000000000000000000", 0},
		{"9223372036854775807", math.MaxInt64},
		{"9223372036854775808", 0},
		{"-9223372036854775808", math.MinInt64},
		{"-9223372036854775809", 0},
		{"8388607TB", 8388607 * (1 << 40)},
		{"8388608TB", 0},
		{"8589934591GB", 8589934591 * (1 << 30)},
		{"8589934592GB", 0},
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
				HTTPPort:              optIntPtr(4418),
				GRPCPort:              optIntPtr(4417),
				DBMaxSize:             optStrPtr("0"),
				DBMaxMemory:           optStrPtr("512MB"),
				SelfTelemetryEndpoint: optStrPtr(" HTTP://localhost:4327/ "),
				BlockedKeyPatterns:    optSlicePtr("  (?i)^customer_id$  ", "(?i)^customer_id$"),
				BlockedValues:         optSlicePtr("/Users/moya"),
			},
			flags: settings.FileValues{
				HTTPPort:      optIntPtr(4518),
				DBMaxSize:     optStrPtr("512MB"),
				DBMaxMemory:   optStrPtr("1GB"),
				BlockedValues: optSlicePtr(`\bacme_[0-9]+`),
			},
			nextSaved: &settings.FileValues{
				Host:     optStrPtr("0.0.0.0"),
				HTTPPort: optIntPtr(4519),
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
		{name: "bad_port_collision", saved: settings.FileValues{GRPCPort: optIntPtr(4318)}},
		{name: "bad_port_zero", saved: settings.FileValues{HTTPPort: optIntPtr(0)}},
		{name: "bad_port_overflow_i32_wrap", saved: settings.FileValues{HTTPPort: optIntPtr((1 << 32) + 4318)}},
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

	bloodOut, err := runBloodSettingsEval(ctx, harnessBin, cases)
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
		// Align stripped web-era fields (BrowserPort/OpenBrowser) which exist only in Go's legacy struct.
		wantEff := goRes.Effective
		wantEff.BrowserPort = got.Snapshot.Effective.BrowserPort
		wantEff.OpenBrowser = got.Snapshot.Effective.OpenBrowser
		wantSrc := goRes.Sources
		wantSrc.BrowserPort = got.Snapshot.Sources.BrowserPort
		wantSrc.OpenBrowser = got.Snapshot.Sources.OpenBrowser
		if !reflect.DeepEqual(got.Snapshot.Effective, wantEff) {
			t.Errorf("Resolve(%s) Effective mismatch:\n  blood: %+v\n  go:    %+v", rc.name, got.Snapshot.Effective, wantEff)
		}
		if !reflect.DeepEqual(got.Snapshot.Saved, goRes.Saved) {
			t.Errorf("Resolve(%s) Saved mismatch:\n  blood: %+v\n  go:    %+v", rc.name, got.Snapshot.Saved, goRes.Saved)
		}
		if !reflect.DeepEqual(got.Snapshot.Sources, wantSrc) {
			t.Errorf("Resolve(%s) Sources mismatch:\n  blood: %+v\n  go:    %+v", rc.name, got.Snapshot.Sources, wantSrc)
		}
		if !reflect.DeepEqual(gotRestart, wantRestart) {
			t.Errorf("Resolve(%s) RestartRequiredFields mismatch: blood=%v go=%v", rc.name, gotRestart, wantRestart)
		}
	}

	// 2. Live CLI settings.json persistence, 0700 nested ancestors, Go<->Blood bidirectional round-trips,
	// CLI flag validation, and StorageID parity (including missing/.. and symlinked ancestors).
	tmpDir := t.TempDir()
	nestedAppDir := filepath.Join(tmpDir, "nested-parent", "app-data")
	settingsPath := settings.FilePath(nestedAppDir)

	// Blood CLI writes settings.json -> Go settings.LoadFile reads identical overrides + 0700 ancestors/leaf & 0600 file.
	stdout, stderr, err := runBloodCLI(ctx, bloodBin, nil,
		"settings", "set",
		"--settings-file", settingsPath,
		"--host", "127.0.0.1",
		"--http", "4418",
		"--grpc", "4417",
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
	if bloodSnap.Effective.Host != "127.0.0.1" || bloodSnap.Effective.HTTPPort != 4418 || bloodSnap.Effective.GRPCPort != 4417 {
		t.Fatalf("unexpected blood effective settings: %+v", bloodSnap.Effective)
	}
	if bloodSnap.Effective.SelfTelemetryEndpoint != "http://localhost:4327" {
		t.Fatalf("expected normalized endpoint, got %q", bloodSnap.Effective.SelfTelemetryEndpoint)
	}

	if runtime.GOOS != "windows" {
		for _, d := range []string{
			filepath.Join(tmpDir, "nested-parent"),
			nestedAppDir,
			filepath.Dir(settingsPath),
		} {
			dirInfo, err := os.Stat(d)
			if err != nil || dirInfo.Mode().Perm() != 0o700 {
				t.Fatalf("expected created settings ancestor %s mode 0700, got %v (err=%v)", d, dirInfo.Mode().Perm(), err)
			}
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

	// Go-written -> Blood-read settings.json cross-compatibility!
	goWrittenPath := settings.FilePath(filepath.Join(tmpDir, "go-written-app"))
	goValues := settings.FileValues{
		Host:                  optStrPtr("0.0.0.0"),
		HTTPPort:              optIntPtr(4418),
		GRPCPort:              optIntPtr(4417),
		DBMaxSize:             optStrPtr("1GB"),
		DBMaxMemory:           optStrPtr("512MB"),
		SelfTelemetryEndpoint: optStrPtr("https://collector.example:4318"),
		BlockedKeyPatterns:    optSlicePtr("(?i)^ssn$", "(?i)^tax_id$"),
		BlockedValues:         optSlicePtr("secret-prefix-[0-9]+"),
	}
	if err := settings.SaveFile(goWrittenPath, goValues); err != nil {
		t.Fatalf("Go settings.SaveFile failed: %v", err)
	}
	bloodReadOut, bloodReadErr, err := runBloodCLI(ctx, bloodBin, nil, "settings", "get", "--settings-file", goWrittenPath, "--json")
	if err != nil {
		t.Fatalf("Blood settings get failed on Go-written settings.json: %v\nstderr: %s", err, bloodReadErr)
	}
	var bloodFromGoSnap settings.Snapshot
	if err := json.Unmarshal([]byte(bloodReadOut), &bloodFromGoSnap); err != nil {
		t.Fatalf("unmarshal blood snapshot from Go-written file: %v\nstdout: %s", err, bloodReadOut)
	}
	goResolvedRef, err := settings.Resolve(goValues, settings.Overrides{})
	if err != nil {
		t.Fatalf("Go Resolve reference: %v", err)
	}
	if !reflect.DeepEqual(bloodFromGoSnap.Saved, goResolvedRef.Saved) {
		t.Fatalf("Blood-read Saved vs Go-written Saved mismatch:\n  blood: %+v\n  go:    %+v", bloodFromGoSnap.Saved, goResolvedRef.Saved)
	}
	wantEffFromGo := goResolvedRef.Effective
	wantEffFromGo.BrowserPort = bloodFromGoSnap.Effective.BrowserPort
	wantEffFromGo.OpenBrowser = bloodFromGoSnap.Effective.OpenBrowser
	if !reflect.DeepEqual(bloodFromGoSnap.Effective, wantEffFromGo) {
		t.Fatalf("Blood-read Effective vs Go-written Effective mismatch:\n  blood: %+v\n  go:    %+v", bloodFromGoSnap.Effective, wantEffFromGo)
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

	// Reject conflicting set/reset/field flags alongside --storage-id.
	for _, badArgs := range [][]string{
		{"settings", "set", "--storage-id", "--host", "127.0.0.1"},
		{"settings", "reset", "--storage-id"},
		{"settings", "--storage-id", "--http", "4418"},
		{"settings", "--storage-id", "--settings-file", settingsPath},
	} {
		if _, _, err := runBloodCLI(ctx, bloodBin, nil, badArgs...); err == nil {
			t.Fatalf("expected %v to fail as conflicting --storage-id flags", badArgs)
		}
	}

	// StorageID CLI parity across managed dir, pinned DB file, missing/.. lexical folding,
	// symlinked ancestors, and default app-data env resolution (no non-Go OTEL_DESKTOP_CONFIG_DIR).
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

	// Symlinked ancestor + non-existent `missing/..` traversal folded lexically BEFORE symlink resolution!
	realTargetDir := filepath.Join(tmpDir, "real-storage-parent")
	if err := os.MkdirAll(realTargetDir, 0o700); err != nil {
		t.Fatalf("mkdir real-storage-parent: %v", err)
	}
	symParentDir := filepath.Join(tmpDir, "sym-storage-parent")
	if err := os.Symlink(realTargetDir, symParentDir); err != nil {
		t.Fatalf("symlink storage parent: %v", err)
	}
	// Construct literal `symParentDir/missing/../capture.duckdb` without filepath.Join cleaning `..`.
	missingDotDotDB := symParentDir + string(os.PathSeparator) + "missing" + string(os.PathSeparator) + ".." + string(os.PathSeparator) + "capture.duckdb"
	goDotDotID, err := settings.StorageID("", missingDotDotDB)
	if err != nil {
		t.Fatalf("Go StorageID(missing/..): %v", err)
	}
	blDotDotID, blErr, err := runBloodCLI(ctx, bloodBin, nil, "settings", "--storage-id", "--db", missingDotDotDB)
	if err != nil {
		t.Fatalf("Blood settings --storage-id missing/.. failed: %v\nstderr: %s", err, blErr)
	}
	if strings.TrimSpace(blDotDotID) != goDotDotID {
		t.Fatalf("StorageID(sym/missing/../capture.duckdb) mismatch: blood=%q go=%q", strings.TrimSpace(blDotDotID), goDotDotID)
	}

	// Verify OTEL_DESKTOP_CONFIG_DIR is NOT used (exact Go paths.go parity).
	appDataEnvDir := filepath.Join(tmpDir, "env-app-data")
	cfgEnvDir := filepath.Join(tmpDir, "ignored-config-dir")
	blEnvID, blErr, err := runBloodCLI(ctx, bloodBin, []string{
		"OTEL_DESKTOP_APP_DATA_DIR=" + appDataEnvDir,
		"OTEL_DESKTOP_CONFIG_DIR=" + cfgEnvDir,
	}, "settings", "--storage-id")
	if err != nil {
		t.Fatalf("Blood settings --storage-id with env failed: %v\nstderr: %s", err, blErr)
	}
	goEnvID, err := settings.StorageID(appDataEnvDir, "")
	if err != nil {
		t.Fatalf("Go StorageID(appDataEnvDir): %v", err)
	}
	if strings.TrimSpace(blEnvID) != goEnvID {
		t.Fatalf("StorageID(OTEL_DESKTOP_APP_DATA_DIR) mismatch: blood=%q go=%q", strings.TrimSpace(blEnvID), goEnvID)
	}

	t.Logf("[PASS] Go internal/settings vs Blood pkg/settings differential parity verified (%d eval cases + bidirectional file/0700/StorageID round-trips)", len(cases))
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

	// 2. Import the exact same 4 files directly via Blood `import` with default 20 MiB request budget
	// (matching Go `importRequestBytes`) and `--` end-of-options for exact row-for-row parity!
	bloodDB := filepath.Join(tmpDir, "import_blood.duckdb")
	impStdout, impStderr, err := runBloodCLI(ctx, bloodBin, nil,
		"import",
		"--db", bloodDB,
		"--ddl-dir", ddlDir,
		"--redact-key-pattern", "(?i)^customer_badge$",
		"--redact-value-pattern", "/Users/alice",
		"--",
		traceJSON, logJSON, metricJSON, mixedJSONL,
	)
	if err != nil {
		t.Fatalf("blood import failed: %v\nstdout: %s\nstderr: %s", err, impStdout, impStderr)
	}

	// 2b. Also import the same 4 files with `--max-request-bytes 8192` to verify oversized
	// resource/scope/record/dataPoints splitting ingests identical logical telemetry without loss!
	bloodSplitDB := filepath.Join(tmpDir, "import_blood_split.duckdb")
	splitStdout, splitStderr, err := runBloodCLI(ctx, bloodBin, nil,
		"import",
		"--db", bloodSplitDB,
		"--ddl-dir", ddlDir,
		"--max-request-bytes", "8192",
		"--redact-key-pattern", "(?i)^customer_badge$",
		"--redact-value-pattern", "/Users/alice",
		"--",
		traceJSON, logJSON, metricJSON, mixedJSONL,
	)
	if err != nil {
		t.Fatalf("blood split import failed: %v\nstdout: %s\nstderr: %s", err, splitStdout, splitStderr)
	}
	var splitRep bloodImportReport
	if err := json.Unmarshal([]byte(splitStdout), &splitRep); err != nil {
		t.Fatalf("unmarshal blood split import report: %v\nstdout: %s", err, splitStdout)
	}
	if splitRep.TotalAcceptedRequests <= 10 {
		t.Fatalf("expected --max-request-bytes 8192 to split payloads into >10 requests, got %d", splitRep.TotalAcceptedRequests)
	}
	splitSrv, err := startViewerServer(ctx, goBin, bloodSplitDB)
	if err != nil {
		t.Fatalf("start go viewer on bloodSplitDB: %v", err)
	}
	defer splitSrv.stop()
	splitCounts, err := splitSrv.querySQL(ctx, `select (select count(*) from spans)::varchar, (select count(*) from logs)::varchar, (select count(*) from metric_points)::varchar, (select count(*) from exemplars)::varchar`, 10)
	if err != nil {
		t.Fatalf("query bloodSplitDB counts: %v", err)
	}
	if len(splitCounts.Rows) != 1 || fmt.Sprint(splitCounts.Rows[0][0]) != "49" || fmt.Sprint(splitCounts.Rows[0][1]) != "41" || fmt.Sprint(splitCounts.Rows[0][2]) != "97" || fmt.Sprint(splitCounts.Rows[0][3]) != "1" {
		t.Fatalf("unexpected split-import counts: got %v, want [49 41 97 1]", splitCounts.Rows)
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

	// 4. Partial-batch decode failure must preserve accepted counts, continue remaining batches,
	// return non-zero exit code, AND store accepted records in DuckDB!
	partialFile := filepath.Join(tmpDir, "partial_decode.jsonl")
	partialBadLogs := `{"resourceLogs":[{"scopeLogs":"invalid-not-an-array"}]}`
	partialBody := jsonlTrace + "\n" + partialBadLogs + "\n" + jsonlMetric + "\n"
	if err := os.WriteFile(partialFile, []byte(partialBody), 0o600); err != nil {
		t.Fatalf("write partial_decode.jsonl: %v", err)
	}
	partialDB := filepath.Join(tmpDir, "partial_blood.duckdb")
	partOut, partErr, err := runBloodCLI(ctx, bloodBin, nil,
		"import", "--db", partialDB, "--ddl-dir", ddlDir, partialFile,
	)
	if err == nil {
		t.Fatalf("expected non-zero exit code on partial-batch decode failure, stdout=%s", partOut)
	}
	var partRep bloodImportReport
	if uerr := json.Unmarshal([]byte(partOut), &partRep); uerr != nil {
		t.Fatalf("unmarshal partial import report: %v\nstdout: %s\nstderr: %s", uerr, partOut, partErr)
	}
	if partRep.TotalAcceptedRequests != 2 || partRep.TracesAccepted != 1 || partRep.LogsAccepted != 0 || partRep.MetricsAccepted != 1 {
		t.Fatalf("expected partial decode to preserve accepted counts (reqs=2, traces=1, logs=0, metrics=1), got %+v", partRep)
	}
	if len(partRep.Files) != 1 || len(partRep.Files[0].Issues) != 1 || !strings.HasPrefix(partRep.Files[0].Issues[0], "logs: ") {
		t.Fatalf("expected 1 logs issue in partial report, got %+v", partRep.Files)
	}
	partSrv, err := startViewerServer(ctx, goBin, partialDB)
	if err != nil {
		t.Fatalf("open partialDB in Go viewer: %v", err)
	}
	defer partSrv.stop()
	partCounts, err := partSrv.querySQL(ctx, `select (select count(*) from spans)::varchar, (select count(*) from logs)::varchar, (select count(*) from metric_points)::varchar`, 10)
	if err != nil {
		t.Fatalf("query partialDB counts: %v", err)
	}
	if len(partCounts.Rows) != 1 || fmt.Sprint(partCounts.Rows[0][0]) != "1" || fmt.Sprint(partCounts.Rows[0][1]) != "0" || fmt.Sprint(partCounts.Rows[0][2]) != "1" {
		t.Fatalf("expected stored partialDB counts [1 0 1], got %v", partCounts.Rows)
	}

	// 5. Gzip-compressed OTLP JSONL file imports cleanly via pkg/decompress + pkg/safe_fs!
	gzPath := filepath.Join(tmpDir, "mixed.jsonl.gz")
	var gzBuf bytes.Buffer
	gzw := gzip.NewWriter(&gzBuf)
	if _, err := gzw.Write([]byte(jsonlBody)); err != nil {
		t.Fatalf("gzip write: %v", err)
	}
	if err := gzw.Close(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}
	if err := os.WriteFile(gzPath, gzBuf.Bytes(), 0o600); err != nil {
		t.Fatalf("write mixed.jsonl.gz: %v", err)
	}
	gzDB := filepath.Join(tmpDir, "import_gz_blood.duckdb")
	gzOut, gzErr, err := runBloodCLI(ctx, bloodBin, nil, "import", "--db", gzDB, "--ddl-dir", ddlDir, gzPath)
	if err != nil {
		t.Fatalf("blood gzip import failed: %v\nstdout: %s\nstderr: %s", err, gzOut, gzErr)
	}
	var gzRep bloodImportReport
	if err := json.Unmarshal([]byte(gzOut), &gzRep); err != nil {
		t.Fatalf("unmarshal gzip import report: %v\nstdout: %s", err, gzOut)
	}
	if gzRep.TracesAccepted != 1 || gzRep.LogsAccepted != 1 || gzRep.MetricsAccepted != 1 {
		t.Fatalf("unexpected gzip import counts: %+v", gzRep)
	}

	// 6. Zstd-compressed OTLP JSONL file imports cleanly via pkg/decompress + pkg/safe_fs!
	zstPath := filepath.Join(tmpDir, "mixed.jsonl.zst")
	zstEnc, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatalf("zstd new writer: %v", err)
	}
	zstData := zstEnc.EncodeAll([]byte(jsonlBody), nil)
	_ = zstEnc.Close()
	if err := os.WriteFile(zstPath, zstData, 0o600); err != nil {
		t.Fatalf("write mixed.jsonl.zst: %v", err)
	}
	zstDB := filepath.Join(tmpDir, "import_zst_blood.duckdb")
	zstOut, zstErr, err := runBloodCLI(ctx, bloodBin, nil, "import", "--db", zstDB, "--ddl-dir", ddlDir, zstPath)
	if err != nil {
		t.Fatalf("blood zstd import failed: %v\nstdout: %s\nstderr: %s", err, zstOut, zstErr)
	}
	var zstRep bloodImportReport
	if err := json.Unmarshal([]byte(zstOut), &zstRep); err != nil {
		t.Fatalf("unmarshal zstd import report: %v\nstdout: %s", err, zstOut)
	}
	if zstRep.TracesAccepted != 1 || zstRep.LogsAccepted != 1 || zstRep.MetricsAccepted != 1 {
		t.Fatalf("unexpected zstd import counts: %+v", zstRep)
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

	// 1. Test `--sample` startup flag + custom `--policy` overlay on `otel-blood-ingest serve`!
	customPolicyPath := filepath.Join(tmpDir, "custom_policy.yaml")
	customPolicyYAML := "processors:\n  redaction:\n    blocked_key_patterns:\n      - '(?i)^payment\\.provider$'\n    blocked_values:\n      - 'order-ok-001'\n"
	if err := os.WriteFile(customPolicyPath, []byte(customPolicyYAML), 0o600); err != nil {
		t.Fatalf("write custom policy: %v", err)
	}

	serveDB := filepath.Join(tmpDir, "serve_sample.duckdb")
	serveCmd := exec.CommandContext(ctx, bloodBin,
		"serve",
		"--db", serveDB,
		"--listen", "127.0.0.1:0",
		"--ddl-dir", ddlDir,
		"--policy", customPolicyPath,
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

	// Verify exact parsed counts via Blood `query` CLI (JSON output by default: spans=10, logs=8, metric_points=10, exemplars=3)!
	qOut, qErr, err := runBloodCLI(ctx, bloodBin, nil,
		"query", "--db", serveDB, "--ddl-dir", ddlDir,
		"select (select count(*) from spans)::bigint as spans, (select count(*) from logs)::bigint as logs, (select count(*) from metric_points)::bigint as points, (select count(*) from exemplars)::bigint as exemplars",
	)
	if err != nil {
		t.Fatalf("blood query on --sample DB failed: %v\nstderr: %s", err, qErr)
	}
	var qRes struct {
		Rows [][]any `json:"rows"`
	}
	if err := json.Unmarshal([]byte(qOut), &qRes); err != nil || len(qRes.Rows) != 1 || len(qRes.Rows[0]) != 4 {
		t.Fatalf("expected 1x4 JSON row from blood query --json, got err=%v raw=%s", err, qOut)
	}
	parseCellInt := func(v any) int64 {
		switch x := v.(type) {
		case float64:
			return int64(x)
		case string:
			n, perr := strconv.ParseInt(x, 10, 64)
			if perr != nil {
				t.Fatalf("parse count cell %q: %v", x, perr)
			}
			return n
		default:
			t.Fatalf("unexpected cell type %T (%v)", v, v)
			return 0
		}
	}
	gotSpans := parseCellInt(qRes.Rows[0][0])
	gotLogs := parseCellInt(qRes.Rows[0][1])
	gotPoints := parseCellInt(qRes.Rows[0][2])
	gotExemplars := parseCellInt(qRes.Rows[0][3])
	if gotSpans != 10 || gotLogs != 8 || gotPoints != 10 || gotExemplars != 3 {
		t.Fatalf("unexpected exact --sample counts: spans=%d logs=%d points=%d exemplars=%d (want 10, 8, 10, 3)",
			gotSpans, gotLogs, gotPoints, gotExemplars)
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

	// 2. Test `export` snapshot CLI: clean standalone .duckdb, 0600 perms, security guards,
	// `--` end-of-options, stale `.wal` cleanup on `--force`, and Go viewer parity!
	snapPath := filepath.Join(tmpDir, "exported_snapshot.duckdb")

	// Reject path traversal & self-export (avoid filepath.Join which cleans "..").
	traversalDest := tmpDir + string(os.PathSeparator) + ".." + string(os.PathSeparator) + "escape.duckdb"
	if _, _, err := runBloodCLI(ctx, bloodBin, nil, "export", "--db", serveDB, "--ddl-dir", ddlDir, "--output", traversalDest); err == nil {
		t.Fatalf("expected export to reject '..' traversal")
	}
	if _, _, err := runBloodCLI(ctx, bloodBin, nil, "export", "--db", serveDB, "--ddl-dir", ddlDir, "--output", serveDB, "--force"); err == nil {
		t.Fatalf("expected export to reject exporting onto active DB path")
	}

	// Export clean snapshot using `--` end-of-options before positional destination path.
	expOut, expErr, err := runBloodCLI(ctx, bloodBin, nil, "export", "--db", serveDB, "--ddl-dir", ddlDir, "--", snapPath)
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

	// Reject overwrite without --force; with --force remove stale .wal sidecar before swapping snapshot in!
	if _, _, err := runBloodCLI(ctx, bloodBin, nil, "export", "--db", serveDB, "--ddl-dir", ddlDir, "--output", snapPath); err == nil {
		t.Fatalf("expected export without --force to reject existing destination")
	}
	staleWAL := snapPath + ".wal"
	if err := os.WriteFile(staleWAL, []byte("corrupt-stale-wal-bytes"), 0o600); err != nil {
		t.Fatalf("write stale .wal: %v", err)
	}
	if _, expErr, err := runBloodCLI(ctx, bloodBin, nil, "export", "--db", serveDB, "--ddl-dir", ddlDir, "--output", snapPath, "--force"); err != nil {
		t.Fatalf("expected export with --force to succeed and clean stale .wal: %v\nstderr: %s", err, expErr)
	}
	if _, err := os.Lstat(staleWAL); !os.IsNotExist(err) {
		t.Fatalf("expected stale .wal %s to be removed by export --force (lstat err=%v)", staleWAL, err)
	}

	// Reject symlink destination even with --force.
	symDest := filepath.Join(tmpDir, "sym_dest.duckdb")
	if err := os.Symlink(snapPath, symDest); err == nil {
		if _, _, err := runBloodCLI(ctx, bloodBin, nil, "export", "--db", serveDB, "--ddl-dir", ddlDir, "--output", symDest, "--force"); err == nil {
			t.Fatalf("expected export to reject symlink destination even with --force")
		}
	}

	// Open BOTH source DB and exported standalone snapshot in unmodified Go `otel-desktop-viewer`
	// and verify 100% identical tables, schemas, rows, AND custom --policy redaction on --sample!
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

	// Verify custom --policy overlay redacted `payment.provider` ("stripe-sandbox") and `order-ok-001`!
	samplePolicyLeak, err := snapSrv.querySQL(ctx, `
		select count(*)::varchar from (
			select 1 from spans where otel_value_json(attributes)::varchar ilike '%stripe-sandbox%' or otel_value_json(attributes)::varchar ilike '%order-ok-001%'
			union all
			select 1 from logs where otel_value_json(body)::varchar ilike '%order-ok-001%' or otel_value_json(attributes)::varchar ilike '%order-ok-001%'
			union all
			select 1 from metric_series where otel_value_json(attributes)::varchar ilike '%stripe-sandbox%'
			union all
			select 1 from exemplars where otel_value_json(attributes)::varchar ilike '%order-ok-001%'
		)
	`, 10)
	if err != nil {
		t.Fatalf("sample custom policy redaction check failed: %v", err)
	}
	if len(samplePolicyLeak.Rows) != 1 || fmt.Sprint(samplePolicyLeak.Rows[0][0]) != "0" {
		t.Fatalf("custom --policy failed to redact --sample telemetry: %v", samplePolicyLeak.Rows)
	}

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
