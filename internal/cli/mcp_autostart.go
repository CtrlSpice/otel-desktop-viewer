package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/hostguard"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/settings"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/viewerquery"
	"github.com/spf13/cobra"
)

const (
	mcpProbeTimeout     = 750 * time.Millisecond
	mcpStartupTimeout   = 10 * time.Second
	mcpStartupPollEvery = 50 * time.Millisecond
	mcpLogTailMaxBytes  = 2048
	mcpMaxSpawnAttempts = 2
)

type mcpAutostartOptions struct {
	DB             string
	DBSet          bool
	Host           string
	HostSet        bool
	AllowedHosts   []string
	BrowserPort    int
	BrowserPortSet bool
	HTTPPort       int
	HTTPPortSet    bool
	GRPCPort       int
	GRPCPortSet    bool
	SettingsPath   string
	ExecutablePath string
	StartupTimeout time.Duration
}

type mcpAutostartRecord struct {
	URL       string `json:"url"`
	StorageID string `json:"storageId"`
	PID       int    `json:"pid"`
}

func mcpAutostartOptionsFromCommand(cmd *cobra.Command, db, host string, allowedHosts []string, browserPort, httpPort, grpcPort int) mcpAutostartOptions {
	opts := mcpAutostartOptions{
		DB:             strings.TrimSpace(db),
		DBSet:          cmd.Flags().Changed("db"),
		Host:           strings.TrimSpace(host),
		HostSet:        cmd.Flags().Changed("host"),
		AllowedHosts:   append([]string(nil), allowedHosts...),
		BrowserPort:    browserPort,
		BrowserPortSet: cmd.Flags().Changed("browser-port"),
		HTTPPort:       httpPort,
		HTTPPortSet:    cmd.Flags().Changed("http"),
		GRPCPort:       grpcPort,
		GRPCPortSet:    cmd.Flags().Changed("grpc"),
	}
	if root := cmd.Root(); root != nil && root.Annotations != nil {
		opts.SettingsPath = root.Annotations[settingsPathAnnotation]
	}
	return opts
}

func ensureMCPViewer(ctx context.Context, opts mcpAutostartOptions) (string, error) {
	if opts.DBSet {
		if opts.DB == "" {
			return "", errors.New("invalid --db value: path cannot be empty (omit --db for managed sessions)")
		}
		if strings.EqualFold(opts.DB, ":memory:") {
			return "", errors.New("in-memory mode (--db :memory:) is not supported. Omit --db for managed sessions or pass a database file path")
		}
	}

	if len(opts.AllowedHosts) > 0 {
		if _, err := hostguard.ParseAllowedHosts(opts.AllowedHosts); err != nil {
			return "", fmt.Errorf("--allowed-host: %w", err)
		}
	}

	appDataDir, settingsFile, err := resolveMCPAppDataDir(opts.SettingsPath)
	if err != nil {
		return "", err
	}
	settingsDir := filepath.Join(appDataDir, settings.SettingsDirName)
	if err := settings.EnsurePrivateDir(appDataDir); err != nil {
		return "", err
	}
	if err := settings.EnsurePrivateDir(settingsDir); err != nil {
		return "", err
	}

	saved, err := settings.LoadFile(settingsFile)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	var overrides settings.Overrides
	if opts.HostSet {
		v := opts.Host
		overrides.Host = &v
	}
	if opts.BrowserPortSet {
		v := opts.BrowserPort
		overrides.BrowserPort = &v
	}
	if opts.HTTPPortSet {
		v := opts.HTTPPort
		overrides.HTTPPort = &v
	}
	if opts.GRPCPortSet {
		v := opts.GRPCPort
		overrides.GRPCPort = &v
	}
	resolved, err := settings.Resolve(saved, overrides)
	if err != nil {
		return "", err
	}
	effective := resolved.Effective

	dbPath := ""
	if opts.DBSet {
		dbPath, err = filepath.Abs(opts.DB)
		if err != nil {
			return "", fmt.Errorf("resolve --db path %q: %w", opts.DB, err)
		}
	}
	storageID, err := settings.StorageID(appDataDir, dbPath)
	if err != nil {
		return "", err
	}
	if len(storageID) < 32 {
		return "", fmt.Errorf("unexpected storage ID %q: expected at least 32 characters", storageID)
	}
	shortHash := storageID[:32]
	lockPath := filepath.Join(settingsDir, "mcp-autostart-"+shortHash+".lock")
	statePath := filepath.Join(settingsDir, "mcp-autostart-"+shortHash+".json")
	logPath := filepath.Join(settingsDir, "mcp-viewer-"+shortHash+".log")

	unlock, err := acquireFileLock(ctx, lockPath)
	if err != nil {
		return "", err
	}
	defer unlock()

	probeClient := &http.Client{
		Timeout: mcpProbeTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	configuredURL := viewerEndpointURL(effective.Host, effective.BrowserPort)

	// 1. Prefer an existing viewer on the configured browser port.
	// Without --db, attach to any genuine otel-desktop-viewer listening there.
	// With --db, require an exact storageId match so separate databases stay isolated.
	if probeViewer(ctx, probeClient, configuredURL, storageID, !opts.DBSet) {
		return configuredURL, nil
	}

	// 2. Check the last viewer spawned for this exact storage target.
	if rec, ok := readMCPAutostartRecord(statePath); ok && rec.URL != "" {
		if probeViewer(ctx, probeClient, rec.URL, storageID, false) {
			return rec.URL, nil
		}
	}

	// 3. Allocate free, distinct ports and spawn a detached background viewer.
	// Retry once if the child exits immediately before readiness.
	exePath := opts.ExecutablePath
	if exePath == "" {
		exePath, err = os.Executable()
		if err != nil {
			return "", fmt.Errorf("locate otel-desktop-viewer binary: %w", err)
		}
	}

	timeout := opts.StartupTimeout
	if timeout <= 0 {
		timeout = mcpStartupTimeout
	}

	var lastErr error
	for attempt := range mcpMaxSpawnAttempts {
		targetURL, exitedEarly, spawnErr := spawnAndWaitForViewer(
			ctx,
			probeClient,
			effective.Host,
			opts.AllowedHosts,
			effective.BrowserPort,
			opts.BrowserPortSet,
			effective.HTTPPort,
			opts.HTTPPortSet,
			effective.GRPCPort,
			opts.GRPCPortSet,
			exePath,
			appDataDir,
			dbPath,
			storageID,
			statePath,
			logPath,
			timeout,
		)
		if spawnErr == nil {
			return targetURL, nil
		}
		lastErr = spawnErr
		if !exitedEarly || attempt+1 >= mcpMaxSpawnAttempts {
			break
		}
	}
	return "", lastErr
}

func spawnAndWaitForViewer(
	ctx context.Context,
	probeClient *http.Client,
	host string,
	allowedHosts []string,
	browserPref int,
	browserExplicit bool,
	httpPref int,
	httpExplicit bool,
	grpcPref int,
	grpcExplicit bool,
	exePath string,
	appDataDir string,
	dbPath string,
	storageID string,
	statePath string,
	logPath string,
	timeout time.Duration,
) (string, bool, error) {
	ports, err := reserveViewerPorts(host, browserPref, httpPref, grpcPref, browserExplicit, httpExplicit, grpcExplicit)
	if err != nil {
		return "", false, err
	}
	defer ports.close()

	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", false, fmt.Errorf("open viewer log %s: %w", logPath, err)
	}

	args := []string{
		"--open-browser=false",
		"--host", host,
		"--browser-port", strconv.Itoa(ports.browserPort),
		"--http", strconv.Itoa(ports.httpPort),
		"--grpc", strconv.Itoa(ports.grpcPort),
	}
	if dbPath != "" {
		args = append(args, "--db", dbPath)
	}
	for _, allowed := range allowedHosts {
		args = append(args, "--allowed-host", allowed)
	}

	child := exec.Command(exePath, args...)
	child.Stdin = nil
	child.Stdout = nil
	child.Stderr = logFile
	child.Env = buildChildEnv(appDataDir)
	setDetachedProcessAttrs(child)

	// Hold all three listeners open until right before spawning so they remain distinct and free.
	targetURL := viewerEndpointURL(host, ports.browserPort)
	ports.close()

	if err := child.Start(); err != nil {
		_ = logFile.Close()
		return "", false, fmt.Errorf("start background viewer: %w", err)
	}
	// Close the parent's descriptor immediately so the child owns its log file with no pipe coupling.
	_ = logFile.Close()

	exitedCh := make(chan error, 1)
	go func() {
		exitedCh <- child.Wait()
	}()

	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(mcpStartupPollEvery)
	defer ticker.Stop()

	for {
		if probeViewer(ctx, probeClient, targetURL, storageID, false) {
			rec := mcpAutostartRecord{
				URL:       targetURL,
				StorageID: storageID,
				PID:       child.Process.Pid,
			}
			if err := writeMCPAutostartRecord(statePath, rec); err != nil {
				fmt.Fprintf(os.Stderr, "warning: could not save MCP autostart state to %s: %v\n", statePath, err)
			}
			return targetURL, false, nil
		}
		select {
		case waitErr := <-exitedCh:
			tail := readLogTail(logPath, mcpLogTailMaxBytes)
			if tail != "" {
				return "", true, fmt.Errorf("background viewer exited before ready (%v): %s", waitErr, tail)
			}
			return "", true, fmt.Errorf("background viewer exited before ready: %v", waitErr)
		case <-ctx.Done():
			_ = child.Process.Kill()
			<-exitedCh
			return "", false, ctx.Err()
		case <-deadline.C:
			_ = child.Process.Kill()
			<-exitedCh
			tail := readLogTail(logPath, mcpLogTailMaxBytes)
			if tail != "" {
				return "", false, fmt.Errorf("timed out waiting for background viewer at %s: %s", targetURL, tail)
			}
			return "", false, fmt.Errorf("timed out waiting for background viewer at %s", targetURL)
		case <-ticker.C:
		}
	}
}

func resolveMCPAppDataDir(settingsPath string) (string, string, error) {
	if trimmed := strings.TrimSpace(settingsPath); trimmed != "" {
		abs, err := filepath.Abs(trimmed)
		if err != nil {
			return "", "", fmt.Errorf("resolve settings path %q: %w", settingsPath, err)
		}
		return filepath.Dir(filepath.Dir(abs)), abs, nil
	}
	appDataDir, err := settings.DefaultAppDataDir()
	if err != nil {
		return "", "", err
	}
	return appDataDir, settings.FilePath(appDataDir), nil
}

func buildChildEnv(appDataDir string) []string {
	prefixWatch := "OTEL_DESKTOP_WATCH_STDIN="
	prefixData := strings.ToUpper(settings.AppDataDirEnv) + "="
	env := make([]string, 0, len(os.Environ())+1)
	for _, kv := range os.Environ() {
		upper := strings.ToUpper(kv)
		if strings.HasPrefix(upper, prefixWatch) || strings.HasPrefix(upper, prefixData) {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, settings.AppDataDirEnv+"="+appDataDir)
	return env
}

func probeViewer(ctx context.Context, client *http.Client, baseURL, wantStorageID string, allowAnyODV bool) bool {
	baseURL = strings.TrimRight(baseURL, "/")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/api/databases", nil)
	if err != nil {
		return false
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	var list struct {
		StorageID string            `json:"storageId"`
		Managed   *bool             `json:"managed"`
		Databases []json.RawMessage `json:"databases"`
	}
	if err := viewerquery.DecodeExactJSONReader(io.LimitReader(resp.Body, 1<<20), &list); err != nil {
		return false
	}
	if list.Managed == nil || list.Databases == nil {
		return false
	}
	if list.StorageID != "" && list.StorageID == wantStorageID {
		return true
	}
	if !allowAnyODV {
		return false
	}
	return probeImportConfig(ctx, client, baseURL)
}

func probeImportConfig(ctx context.Context, client *http.Client, baseURL string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/api/import-config", nil)
	if err != nil {
		return false
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	var cfg struct {
		OTLPHTTPPort int `json:"otlpHttpPort"`
	}
	if err := viewerquery.DecodeExactJSONReader(io.LimitReader(resp.Body, 64<<10), &cfg); err != nil {
		return false
	}
	return cfg.OTLPHTTPPort > 0
}

type reservedViewerPorts struct {
	browserPort int
	httpPort    int
	grpcPort    int
	listeners   []net.Listener
}

func (r *reservedViewerPorts) close() {
	for _, ln := range r.listeners {
		if ln != nil {
			_ = ln.Close()
		}
	}
	r.listeners = nil
}

func reserveViewerPorts(host string, browserPref, httpPref, grpcPref int, browserExplicit, httpExplicit, grpcExplicit bool) (*reservedViewerPorts, error) {
	res := &reservedViewerPorts{}
	used := map[int]bool{}
	var err error
	var ln net.Listener

	res.browserPort, ln, err = reserveViewerPort(host, browserPref, browserExplicit, "browser-port", used)
	if err != nil {
		res.close()
		return nil, err
	}
	res.listeners = append(res.listeners, ln)
	used[res.browserPort] = true

	res.httpPort, ln, err = reserveViewerPort(host, httpPref, httpExplicit, "http", used)
	if err != nil {
		res.close()
		return nil, err
	}
	res.listeners = append(res.listeners, ln)
	used[res.httpPort] = true

	res.grpcPort, ln, err = reserveViewerPort(host, grpcPref, grpcExplicit, "grpc", used)
	if err != nil {
		res.close()
		return nil, err
	}
	res.listeners = append(res.listeners, ln)
	return res, nil
}

func reserveViewerPort(host string, preferred int, explicit bool, flagName string, used map[int]bool) (int, net.Listener, error) {
	if !used[preferred] {
		if ln, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(preferred))); err == nil {
			return ln.Addr().(*net.TCPAddr).Port, ln, nil
		}
	}
	if explicit {
		return 0, nil, fmt.Errorf("requested --%s %d is already in use on %s", flagName, preferred, host)
	}
	for range 16 {
		ln, err := net.Listen("tcp", net.JoinHostPort(host, "0"))
		if err != nil {
			return 0, nil, fmt.Errorf("allocate free port on %s: %w", host, err)
		}
		port := ln.Addr().(*net.TCPAddr).Port
		if !used[port] {
			return port, ln, nil
		}
		_ = ln.Close()
	}
	return 0, nil, fmt.Errorf("could not allocate distinct free port on %s", host)
}

func pickFreeTCPPort(host string, used map[int]bool) (int, error) {
	for range 16 {
		ln, err := net.Listen("tcp", net.JoinHostPort(host, "0"))
		if err != nil {
			return 0, fmt.Errorf("allocate free port on %s: %w", host, err)
		}
		port := ln.Addr().(*net.TCPAddr).Port
		_ = ln.Close()
		if !used[port] {
			return port, nil
		}
	}
	return 0, fmt.Errorf("could not allocate distinct free port on %s", host)
}

func readMCPAutostartRecord(path string) (mcpAutostartRecord, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return mcpAutostartRecord{}, false
	}
	var rec mcpAutostartRecord
	if err := decodeExactJSON(raw, &rec); err != nil {
		return mcpAutostartRecord{}, false
	}
	return rec, true
}

func writeMCPAutostartRecord(path string, rec mcpAutostartRecord) error {
	data, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".mcp-autostart-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func readLogTail(path string, maxBytes int64) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Size() == 0 {
		return ""
	}
	offset := max(info.Size()-maxBytes, 0)
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return ""
	}
	buf, err := io.ReadAll(io.LimitReader(f, maxBytes))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(buf))
}
