//go:build blood_oracle

package oracle

import (
	"bufio"
	"bytes"
	"compress/gzip"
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
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"go.opentelemetry.io/collector/pdata/plog/plogotlp"
	"go.opentelemetry.io/collector/pdata/pmetric/pmetricotlp"
	"go.opentelemetry.io/collector/pdata/ptrace/ptraceotlp"
)

type otlpRequest struct {
	Signal      string // "traces", "logs", "metrics"
	Name        string
	ContentType string // "application/json" or "application/x-protobuf"
	Gzip        bool
	Body        []byte
}

type manifestFile struct {
	Description  string            `json:"description"`
	Requests     []manifestRequest `json:"requests"`
	StoredCounts map[string]int    `json:"storedCounts"`
}

type manifestRequest struct {
	Signal string `json:"signal"`
	File   string `json:"file"`
}

type bloodProfileLine struct {
	Signal            string `json:"signal"`
	Encoding          string `json:"encoding"`
	BodyBytes         uint64 `json:"body_bytes"`
	DecompressNS      uint64 `json:"decompress_ns"`
	DecodeNS          uint64 `json:"decode_ns"`
	RedactNS          uint64 `json:"redact_ns"`
	VariantEncodeNS   uint64 `json:"variant_encode_ns"`
	SignalWriteNS     uint64 `json:"signal_write_ns"`
	SearchPlanNS      uint64 `json:"search_plan_ns"`
	SearchWriteNS     uint64 `json:"search_write_ns"`
	CommitNS          uint64 `json:"commit_ns"`
	TotalNS           uint64 `json:"total_ns"`
	Accepted          uint64 `json:"accepted"`
	Rejected          uint64 `json:"rejected"`
	CoalescedRequests uint64 `json:"coalesced_requests"`
	CommitSeq         uint64 `json:"commit_seq"`
}

type profileSums struct {
	Requests        int
	BodyBytes       uint64
	DecompressNS    uint64
	DecodeNS        uint64
	RedactNS        uint64
	VariantEncodeNS uint64
	SignalWriteNS   uint64
	SearchPlanNS    uint64
	SearchWriteNS   uint64
	CommitNS        uint64
	TotalNS         uint64
	Accepted        uint64
	Rejected        uint64
	CommitSeqs      map[uint64]struct{}
	MaxCoalesced    uint64
}

func (p *profileSums) add(l bloodProfileLine) {
	p.Requests++
	p.BodyBytes += l.BodyBytes
	p.DecompressNS += l.DecompressNS
	p.DecodeNS += l.DecodeNS
	p.RedactNS += l.RedactNS
	p.VariantEncodeNS += l.VariantEncodeNS
	p.SignalWriteNS += l.SignalWriteNS
	p.SearchPlanNS += l.SearchPlanNS
	p.SearchWriteNS += l.SearchWriteNS
	p.CommitNS += l.CommitNS
	p.TotalNS += l.TotalNS
	p.Accepted += l.Accepted
	p.Rejected += l.Rejected
	if l.CommitSeq != 0 {
		if p.CommitSeqs == nil {
			p.CommitSeqs = make(map[uint64]struct{})
		}
		p.CommitSeqs[l.CommitSeq] = struct{}{}
	}
	if l.CoalescedRequests > p.MaxCoalesced {
		p.MaxCoalesced = l.CoalescedRequests
	}
}

func (p profileSums) distinctCommits() int {
	return len(p.CommitSeqs)
}

type ingestMetrics struct {
	WallTime    time.Duration
	E2ETime     time.Duration
	MaxRSSBytes int64
	DBSizeBytes int64
	Stages      profileSums
}

type queryColumn struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

type queryResult struct {
	Columns   []queryColumn `json:"columns"`
	Rows      [][]any       `json:"rows"`
	Truncated bool          `json:"truncated"`
}

func findRepoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if fileExists(filepath.Join(dir, "go.mod")) && dirExists(filepath.Join(dir, "testdata", "otlp")) {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("could not locate repo root containing go.mod and testdata/otlp")
		}
		dir = parent
	}
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func resolveBinaries(repoRoot string) (goBin string, bloodBin string, err error) {
	outDir := filepath.Join(repoRoot, "blood", "oracle", "out")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", "", err
	}

	if env := strings.TrimSpace(os.Getenv("ORACLE_GO_BIN")); env != "" {
		goBin = env
	} else {
		goBin = filepath.Join(outDir, "otel-desktop-viewer")
		cmd := exec.Command("go", "build", "-o", goBin, ".")
		cmd.Dir = repoRoot
		if out, err := cmd.CombinedOutput(); err != nil {
			return "", "", fmt.Errorf("build go binary failed: %w\n%s", err, string(out))
		}
	}

	if env := strings.TrimSpace(os.Getenv("ORACLE_BLOOD_BIN")); env != "" {
		bloodBin = env
	} else {
		bloodBin = filepath.Join(repoRoot, "blood", "bin", "otel-blood-ingest")
		if !fileExists(bloodBin) {
			return "", "", fmt.Errorf("blood binary not found at %s (run make -C blood build)", bloodBin)
		}
	}

	return goBin, bloodBin, nil
}

func getFreePorts(n int) ([]int, error) {
	listeners := make([]net.Listener, 0, n)
	ports := make([]int, 0, n)
	defer func() {
		for _, ln := range listeners {
			_ = ln.Close()
		}
	}()
	for range n {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return nil, err
		}
		listeners = append(listeners, ln)
		ports = append(ports, ln.Addr().(*net.TCPAddr).Port)
	}
	return ports, nil
}

func loadDatasetRequests(repoRoot, dataset string) ([]otlpRequest, manifestFile, error) {
	dir := filepath.Join(repoRoot, "testdata", "otlp", dataset)
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return nil, manifestFile{}, fmt.Errorf("read manifest for %s: %w", dataset, err)
	}
	var m manifestFile
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, manifestFile{}, fmt.Errorf("parse manifest for %s: %w", dataset, err)
	}
	reqs := make([]otlpRequest, 0, len(m.Requests))
	for _, r := range m.Requests {
		body, err := os.ReadFile(filepath.Join(dir, r.File))
		if err != nil {
			return nil, manifestFile{}, fmt.Errorf("read %s/%s: %w", dataset, r.File, err)
		}
		reqs = append(reqs, otlpRequest{
			Signal:      r.Signal,
			Name:        dataset + "/" + r.File,
			ContentType: "application/json",
			Body:        body,
		})
	}
	return reqs, m, nil
}

func jsonToProtoRequests(reqs []otlpRequest, gzipCompress bool) ([]otlpRequest, error) {
	out := make([]otlpRequest, 0, len(reqs))
	for _, r := range reqs {
		if r.ContentType != "application/json" {
			out = append(out, r)
			continue
		}
		var protoBytes []byte
		var err error
		switch r.Signal {
		case "traces":
			er := ptraceotlp.NewExportRequest()
			if err = er.UnmarshalJSON(r.Body); err == nil {
				protoBytes, err = er.MarshalProto()
			}
		case "logs":
			er := plogotlp.NewExportRequest()
			if err = er.UnmarshalJSON(r.Body); err == nil {
				protoBytes, err = er.MarshalProto()
			}
		case "metrics":
			er := pmetricotlp.NewExportRequest()
			if err = er.UnmarshalJSON(r.Body); err == nil {
				protoBytes, err = er.MarshalProto()
			}
		default:
			return nil, fmt.Errorf("unknown signal %q", r.Signal)
		}
		if err != nil {
			return nil, fmt.Errorf("convert %s (%s) to protobuf: %w", r.Name, r.Signal, err)
		}
		body := protoBytes
		if gzipCompress {
			var buf bytes.Buffer
			gw := gzip.NewWriter(&buf)
			if _, err := gw.Write(protoBytes); err != nil {
				_ = gw.Close()
				return nil, err
			}
			if err := gw.Close(); err != nil {
				return nil, err
			}
			body = buf.Bytes()
		}
		out = append(out, otlpRequest{
			Signal:      r.Signal,
			Name:        r.Name,
			ContentType: "application/x-protobuf",
			Gzip:        gzipCompress,
			Body:        body,
		})
	}
	return out, nil
}

func maxRSSBytes(ps *os.ProcessState) int64 {
	if ps == nil {
		return 0
	}
	ru, ok := ps.SysUsage().(*syscall.Rusage)
	if !ok || ru == nil {
		return 0
	}
	if runtime.GOOS == "darwin" {
		return ru.Maxrss
	}
	return ru.Maxrss * 1024
}

func dbFileSize(path string) int64 {
	st, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return st.Size()
}

func removeDBFiles(path string) {
	_ = os.Remove(path)
	_ = os.Remove(path + ".wal")
	_ = os.Remove(path + ".tmp")
}

func waitForHTTP(ctx context.Context, url string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	client := &http.Client{Timeout: 500 * time.Millisecond}
	var lastErr error
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return err
		}
		resp, err := client.Do(req)
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
			lastErr = fmt.Errorf("HTTP %d from %s", resp.StatusCode, url)
		} else {
			lastErr = err
		}
		time.Sleep(25 * time.Millisecond)
	}
	return fmt.Errorf("timed out waiting for %s: %v", url, lastErr)
}

func waitForGoRPC(ctx context.Context, browserBase string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	client := &http.Client{Timeout: 1 * time.Second}
	payload := []byte(`{"jsonrpc":"2.0","id":1,"method":"getStats","params":[]}`)
	var lastErr error
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, browserBase+"/rpc", bytes.NewReader(payload))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
			lastErr = fmt.Errorf("HTTP %d from %s/rpc", resp.StatusCode, browserBase)
		} else {
			lastErr = err
		}
		time.Sleep(25 * time.Millisecond)
	}
	return fmt.Errorf("timed out waiting for Go RPC at %s: %v", browserBase, lastErr)
}

func postOTLP(ctx context.Context, client *http.Client, baseURL string, r otlpRequest) (int, []byte, string, error) {
	url := fmt.Sprintf("%s/v1/%s", strings.TrimRight(baseURL, "/"), r.Signal)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(r.Body))
	if err != nil {
		return 0, nil, "", err
	}
	req.Header.Set("Content-Type", r.ContentType)
	if r.Gzip {
		req.Header.Set("Content-Encoding", "gzip")
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, resp.Header.Get("Content-Type"), err
	}
	return resp.StatusCode, body, resp.Header.Get("Content-Type"), nil
}

func stopGracefully(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	_ = cmd.Process.Signal(syscall.SIGTERM)
	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()
	select {
	case err := <-done:
		return err
	case <-time.After(15 * time.Second):
		_ = cmd.Process.Kill()
		return <-done
	}
}

func newPooledHTTPClient(workers int) *http.Client {
	if workers < 1 {
		workers = 1
	}
	tr := &http.Transport{
		MaxIdleConns:        workers * 2,
		MaxIdleConnsPerHost: workers * 2,
		MaxConnsPerHost:     workers * 2,
	}
	return &http.Client{
		Transport: tr,
		Timeout:   120 * time.Second,
	}
}

func sendOTLPRequests(ctx context.Context, client *http.Client, baseURL, label string, reqs []otlpRequest, workers int) error {
	if workers <= 1 || len(reqs) <= 1 {
		for _, r := range reqs {
			status, respBody, _, err := postOTLP(ctx, client, baseURL, r)
			if err != nil {
				return fmt.Errorf("%s POST %s: %w", label, r.Name, err)
			}
			if status != http.StatusOK {
				return fmt.Errorf("%s POST %s returned HTTP %d: %s", label, r.Name, status, string(respBody))
			}
		}
		return nil
	}

	reqCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	ch := make(chan otlpRequest, len(reqs))
	for _, r := range reqs {
		ch <- r
	}
	close(ch)

	errCh := make(chan error, 1)
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for r := range ch {
				if reqCtx.Err() != nil {
					return
				}
				status, respBody, _, err := postOTLP(reqCtx, client, baseURL, r)
				if err != nil {
					select {
					case errCh <- fmt.Errorf("%s POST %s: %w", label, r.Name, err):
						cancel()
					default:
					}
					return
				}
				if status != http.StatusOK {
					select {
					case errCh <- fmt.Errorf("%s POST %s returned HTTP %d: %s", label, r.Name, status, string(respBody)):
						cancel()
					default:
					}
					return
				}
			}
		}()
	}
	wg.Wait()
	select {
	case err := <-errCh:
		return err
	default:
		return nil
	}
}

func runGoIngest(ctx context.Context, goBin, dbPath string, reqs []otlpRequest) (ingestMetrics, error) {
	return runGoIngestWithWorkers(ctx, goBin, dbPath, reqs, 1)
}

func runGoIngestWithWorkers(ctx context.Context, goBin, dbPath string, reqs []otlpRequest, workers int) (ingestMetrics, error) {
	removeDBFiles(dbPath)
	ports, err := getFreePorts(3)
	if err != nil {
		return ingestMetrics{}, err
	}
	httpPort, grpcPort, browserPort := ports[0], ports[1], ports[2]

	cmd := exec.CommandContext(ctx, goBin,
		"--host", "127.0.0.1",
		"--http", fmt.Sprintf("%d", httpPort),
		"--grpc", fmt.Sprintf("%d", grpcPort),
		"--browser-port", fmt.Sprintf("%d", browserPort),
		"--open-browser=false",
		"--db", dbPath,
		"--db-max-size", "0",
	)
	var outBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &outBuf

	if err := cmd.Start(); err != nil {
		return ingestMetrics{}, fmt.Errorf("start go viewer: %w", err)
	}
	browserBase := fmt.Sprintf("http://127.0.0.1:%d", browserPort)
	httpBase := fmt.Sprintf("http://127.0.0.1:%d", httpPort)

	if err := waitForGoRPC(ctx, browserBase, 30*time.Second); err != nil {
		_ = stopGracefully(cmd)
		return ingestMetrics{}, fmt.Errorf("go viewer failed to start: %w\noutput:\n%s", err, outBuf.String())
	}

	client := newPooledHTTPClient(workers)
	defer client.CloseIdleConnections()
	t0 := time.Now()
	if err := sendOTLPRequests(ctx, client, httpBase, "go", reqs, workers); err != nil {
		_ = stopGracefully(cmd)
		return ingestMetrics{}, err
	}
	httpWall := time.Since(t0)

	_ = stopGracefully(cmd)
	e2eWall := time.Since(t0)

	return ingestMetrics{
		WallTime:    httpWall,
		E2ETime:     e2eWall,
		MaxRSSBytes: maxRSSBytes(cmd.ProcessState),
		DBSizeBytes: dbFileSize(dbPath),
	}, nil
}

func execCommandBlood(ctx context.Context, bloodBin, dbPath, ddlDir string) *exec.Cmd {
	return exec.CommandContext(ctx, bloodBin,
		"--db", dbPath,
		"--listen", "127.0.0.1:0",
		"--ddl-dir", ddlDir,
		"--profile",
	)
}

func startBloodProcess(cmd *exec.Cmd) (string, func(), error) {
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return "", nil, err
	}
	var stdoutBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf

	if err := cmd.Start(); err != nil {
		return "", nil, fmt.Errorf("start blood ingest: %w", err)
	}

	urlCh := make(chan string, 1)
	var mu sync.Mutex
	var otherLines []string
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		scanner := bufio.NewScanner(stderr)
		scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		sentURL := false
		for scanner.Scan() {
			line := scanner.Text()
			if !sentURL {
				if idx := strings.Index(line, "listening on http://"); idx >= 0 {
					rest := line[idx+len("listening on "):]
					if sp := strings.IndexByte(rest, ' '); sp > 0 {
						rest = rest[:sp]
					}
					urlCh <- strings.TrimSpace(rest)
					sentURL = true
					continue
				}
			}
			mu.Lock()
			otherLines = append(otherLines, line)
			mu.Unlock()
		}
		if !sentURL {
			close(urlCh)
		}
	}()

	cleanup := func() {
		_ = stopGracefully(cmd)
		wg.Wait()
	}

	select {
	case u, ok := <-urlCh:
		if !ok || u == "" {
			cleanup()
			return "", nil, fmt.Errorf("blood ingest exited before printing listen address:\n%s", strings.Join(otherLines, "\n"))
		}
		return u, cleanup, nil
	case <-time.After(30 * time.Second):
		cleanup()
		return "", nil, errors.New("timed out waiting for blood listen address")
	}
}

func runBloodIngest(ctx context.Context, bloodBin, dbPath, ddlDir string, reqs []otlpRequest) (ingestMetrics, error) {
	return runBloodIngestWithWorkers(ctx, bloodBin, dbPath, ddlDir, reqs, 1)
}

func runBloodIngestWithWorkers(ctx context.Context, bloodBin, dbPath, ddlDir string, reqs []otlpRequest, workers int) (ingestMetrics, error) {
	removeDBFiles(dbPath)
	cmd := exec.CommandContext(ctx, bloodBin,
		"--db", dbPath,
		"--listen", "127.0.0.1:0",
		"--ddl-dir", ddlDir,
		"--profile",
	)
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return ingestMetrics{}, err
	}
	var stdoutBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf

	if err := cmd.Start(); err != nil {
		return ingestMetrics{}, fmt.Errorf("start blood ingest: %w", err)
	}

	urlCh := make(chan string, 1)
	var mu sync.Mutex
	var stages profileSums
	var otherLines []string
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		scanner := bufio.NewScanner(stderr)
		scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		sentURL := false
		for scanner.Scan() {
			line := scanner.Text()
			if !sentURL {
				if idx := strings.Index(line, "listening on http://"); idx >= 0 {
					rest := line[idx+len("listening on "):]
					if sp := strings.IndexByte(rest, ' '); sp > 0 {
						rest = rest[:sp]
					}
					urlCh <- strings.TrimSpace(rest)
					sentURL = true
					continue
				}
			}
			if strings.HasPrefix(line, "{") && strings.Contains(line, "\"signal\"") {
				var pl bloodProfileLine
				if err := json.Unmarshal([]byte(line), &pl); err == nil {
					mu.Lock()
					stages.add(pl)
					mu.Unlock()
					continue
				}
			}
			mu.Lock()
			otherLines = append(otherLines, line)
			mu.Unlock()
		}
		if !sentURL {
			close(urlCh)
		}
	}()

	var baseURL string
	select {
	case u, ok := <-urlCh:
		if !ok || u == "" {
			_ = stopGracefully(cmd)
			wg.Wait()
			return ingestMetrics{}, fmt.Errorf("blood ingest exited before printing listen address:\n%s", strings.Join(otherLines, "\n"))
		}
		baseURL = u
	case <-time.After(30 * time.Second):
		_ = stopGracefully(cmd)
		wg.Wait()
		return ingestMetrics{}, errors.New("timed out waiting for blood listen address")
	}

	if err := waitForHTTP(ctx, baseURL+"/healthz", 15*time.Second); err != nil {
		_ = stopGracefully(cmd)
		wg.Wait()
		return ingestMetrics{}, fmt.Errorf("blood healthz failed: %w\nstderr:\n%s", err, strings.Join(otherLines, "\n"))
	}

	client := newPooledHTTPClient(workers)
	defer client.CloseIdleConnections()
	t0 := time.Now()
	if err := sendOTLPRequests(ctx, client, baseURL, "blood", reqs, workers); err != nil {
		_ = stopGracefully(cmd)
		wg.Wait()
		return ingestMetrics{}, err
	}
	httpWall := time.Since(t0)

	_ = stopGracefully(cmd)
	e2eWall := time.Since(t0)
	wg.Wait()

	mu.Lock()
	finalStages := stages
	mu.Unlock()

	return ingestMetrics{
		WallTime:    httpWall,
		E2ETime:     e2eWall,
		MaxRSSBytes: maxRSSBytes(cmd.ProcessState),
		DBSizeBytes: dbFileSize(dbPath),
		Stages:      finalStages,
	}, nil
}

type viewerServer struct {
	goBin    string
	endpoint string
	cmd      *exec.Cmd
	outBuf   bytes.Buffer
}

func startViewerServer(ctx context.Context, goBin, dbPath string) (*viewerServer, error) {
	ports, err := getFreePorts(3)
	if err != nil {
		return nil, err
	}
	httpPort, grpcPort, browserPort := ports[0], ports[1], ports[2]
	cmd := exec.CommandContext(ctx, goBin,
		"--host", "127.0.0.1",
		"--http", fmt.Sprintf("%d", httpPort),
		"--grpc", fmt.Sprintf("%d", grpcPort),
		"--browser-port", fmt.Sprintf("%d", browserPort),
		"--open-browser=false",
		"--db", dbPath,
		"--db-max-size", "0",
	)
	vs := &viewerServer{
		goBin:    goBin,
		endpoint: fmt.Sprintf("http://127.0.0.1:%d", browserPort),
		cmd:      cmd,
	}
	cmd.Stdout = &vs.outBuf
	cmd.Stderr = &vs.outBuf
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start viewer on %s: %w", dbPath, err)
	}
	if err := waitForGoRPC(ctx, vs.endpoint, 30*time.Second); err != nil {
		_ = vs.stop()
		return nil, fmt.Errorf("viewer failed to open %s: %w\noutput:\n%s", dbPath, err, vs.outBuf.String())
	}
	return vs, nil
}

func (vs *viewerServer) stop() error {
	return stopGracefully(vs.cmd)
}

func (vs *viewerServer) runCLI(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, vs.goBin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("cli %v failed: %w\nstderr: %s\nstdout: %s", args, err, stderr.String(), stdout.String())
	}
	return stdout.Bytes(), nil
}

func (vs *viewerServer) querySQL(ctx context.Context, sql string, limit uint64) (queryResult, error) {
	raw, err := vs.runCLI(ctx, "query", "--endpoint", vs.endpoint, "--limit", fmt.Sprintf("%d", limit), "--json", sql)
	if err != nil {
		return queryResult{}, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var res queryResult
	if err := dec.Decode(&res); err != nil {
		return queryResult{}, fmt.Errorf("decode query result for %q: %w\nraw: %s", sql, err, string(raw))
	}
	return res, nil
}
