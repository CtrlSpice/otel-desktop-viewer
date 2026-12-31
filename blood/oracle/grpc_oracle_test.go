//go:build blood_oracle

package oracle

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	collogspb "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	colmetricspb "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	coltracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/encoding/gzip"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

type grpcOtlpCall struct {
	Signal   string // "traces", "logs", "metrics"
	Name     string
	Gzip     bool
	TraceReq *coltracepb.ExportTraceServiceRequest
	LogReq   *collogspb.ExportLogsServiceRequest
	MetReq   *colmetricspb.ExportMetricsServiceRequest
}

func toGrpcOtlpCalls(reqs []otlpRequest, useGzip bool) ([]grpcOtlpCall, error) {
	protoReqs, err := jsonToProtoRequests(reqs, false)
	if err != nil {
		return nil, err
	}
	calls := make([]grpcOtlpCall, 0, len(protoReqs))
	for _, r := range protoReqs {
		c := grpcOtlpCall{
			Signal: r.Signal,
			Name:   r.Name,
			Gzip:   useGzip,
		}
		switch r.Signal {
		case "traces":
			req := &coltracepb.ExportTraceServiceRequest{}
			if err := proto.Unmarshal(r.Body, req); err != nil {
				return nil, fmt.Errorf("unmarshal trace proto %s: %w", r.Name, err)
			}
			c.TraceReq = req
		case "logs":
			req := &collogspb.ExportLogsServiceRequest{}
			if err := proto.Unmarshal(r.Body, req); err != nil {
				return nil, fmt.Errorf("unmarshal log proto %s: %w", r.Name, err)
			}
			c.LogReq = req
		case "metrics":
			req := &colmetricspb.ExportMetricsServiceRequest{}
			if err := proto.Unmarshal(r.Body, req); err != nil {
				return nil, fmt.Errorf("unmarshal metric proto %s: %w", r.Name, err)
			}
			c.MetReq = req
		default:
			return nil, fmt.Errorf("unsupported signal %q", r.Signal)
		}
		calls = append(calls, c)
	}
	return calls, nil
}

func invokeGrpcCalls(ctx context.Context, target string, calls []grpcOtlpCall, concurrency int) error {
	conn, err := grpc.NewClient(target, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return fmt.Errorf("grpc dial %s: %w", target, err)
	}
	defer conn.Close()

	traceClient := coltracepb.NewTraceServiceClient(conn)
	metricsClient := colmetricspb.NewMetricsServiceClient(conn)
	logsClient := collogspb.NewLogsServiceClient(conn)

	sendOne := func(callCtx context.Context, c grpcOtlpCall) error {
		var opts []grpc.CallOption
		if c.Gzip {
			opts = append(opts, grpc.UseCompressor(gzip.Name))
		}
		switch c.Signal {
		case "traces":
			if _, err := traceClient.Export(callCtx, c.TraceReq, opts...); err != nil {
				return fmt.Errorf("gRPC TraceService.Export %s (gzip=%v): %w", c.Name, c.Gzip, err)
			}
		case "metrics":
			if _, err := metricsClient.Export(callCtx, c.MetReq, opts...); err != nil {
				return fmt.Errorf("gRPC MetricsService.Export %s (gzip=%v): %w", c.Name, c.Gzip, err)
			}
		case "logs":
			if _, err := logsClient.Export(callCtx, c.LogReq, opts...); err != nil {
				return fmt.Errorf("gRPC LogsService.Export %s (gzip=%v): %w", c.Name, c.Gzip, err)
			}
		default:
			return fmt.Errorf("unknown signal %q", c.Signal)
		}
		return nil
	}

	if concurrency <= 1 || len(calls) <= 1 {
		for _, c := range calls {
			if err := sendOne(ctx, c); err != nil {
				return err
			}
		}
		return nil
	}

	workCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	ch := make(chan grpcOtlpCall, len(calls))
	for _, c := range calls {
		ch <- c
	}
	close(ch)

	errCh := make(chan error, 1)
	var wg sync.WaitGroup
	for range concurrency {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for c := range ch {
				if workCtx.Err() != nil {
					return
				}
				if err := sendOne(workCtx, c); err != nil {
					select {
					case errCh <- err:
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

func startBloodProcessWithGrpc(cmd *exec.Cmd) (httpURL string, grpcAddr string, cleanup func(), err error) {
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return "", "", nil, err
	}
	var stdoutBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf

	if err := cmd.Start(); err != nil {
		return "", "", nil, fmt.Errorf("start blood ingest: %w", err)
	}

	httpCh := make(chan string, 1)
	grpcCh := make(chan string, 1)
	var mu sync.Mutex
	var otherLines []string
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		scanner := bufio.NewScanner(stderr)
		scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		sentHTTP := false
		sentGRPC := false
		for scanner.Scan() {
			line := scanner.Text()
			if !sentHTTP {
				if idx := strings.Index(line, "listening on http://"); idx >= 0 {
					rest := line[idx+len("listening on "):]
					if sp := strings.IndexByte(rest, ' '); sp > 0 {
						rest = rest[:sp]
					}
					httpCh <- strings.TrimSpace(rest)
					sentHTTP = true
					continue
				}
			}
			if !sentGRPC {
				if idx := strings.Index(line, "listening on grpc://"); idx >= 0 {
					rest := line[idx+len("listening on grpc://"):]
					if sp := strings.IndexByte(rest, ' '); sp > 0 {
						rest = rest[:sp]
					}
					grpcCh <- strings.TrimSpace(rest)
					sentGRPC = true
					continue
				}
			}
			mu.Lock()
			otherLines = append(otherLines, line)
			mu.Unlock()
		}
		if !sentHTTP {
			close(httpCh)
		}
		if !sentGRPC {
			close(grpcCh)
		}
	}()

	cleanup = func() {
		_ = stopGracefully(cmd)
		wg.Wait()
	}

	deadline := time.After(30 * time.Second)
	for httpURL == "" || grpcAddr == "" {
		select {
		case u, ok := <-httpCh:
			if !ok || u == "" {
				cleanup()
				return "", "", nil, fmt.Errorf("blood exited before HTTP listen line:\n%s", strings.Join(otherLines, "\n"))
			}
			httpURL = u
			httpCh = nil
		case g, ok := <-grpcCh:
			if !ok || g == "" {
				cleanup()
				return "", "", nil, fmt.Errorf("blood exited before gRPC listen line:\n%s", strings.Join(otherLines, "\n"))
			}
			grpcAddr = g
			grpcCh = nil
		case <-deadline:
			cleanup()
			return "", "", nil, errors.New("timed out waiting for blood HTTP+gRPC listen addresses")
		}
	}
	return httpURL, grpcAddr, cleanup, nil
}

func runGoGrpcIngest(ctx context.Context, goBin, dbPath string, calls []grpcOtlpCall, concurrency int) error {
	removeDBFiles(dbPath)
	ports, err := getFreePorts(3)
	if err != nil {
		return err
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
		return fmt.Errorf("start go viewer: %w", err)
	}
	browserBase := fmt.Sprintf("http://127.0.0.1:%d", browserPort)
	grpcTarget := fmt.Sprintf("127.0.0.1:%d", grpcPort)

	if err := waitForGoRPC(ctx, browserBase, 30*time.Second); err != nil {
		_ = stopGracefully(cmd)
		return fmt.Errorf("go viewer failed to start: %w\noutput:\n%s", err, outBuf.String())
	}

	if err := invokeGrpcCalls(ctx, grpcTarget, calls, concurrency); err != nil {
		_ = stopGracefully(cmd)
		return err
	}
	_ = stopGracefully(cmd)
	return nil
}

func runBloodGrpcIngest(ctx context.Context, bloodBin, dbPath, ddlDir string, calls []grpcOtlpCall, concurrency int) error {
	removeDBFiles(dbPath)
	cmd := exec.CommandContext(ctx, bloodBin,
		"--db", dbPath,
		"--listen", "127.0.0.1:0",
		"--grpc-listen", "127.0.0.1:0",
		"--ddl-dir", ddlDir,
		"--profile",
	)
	httpURL, grpcAddr, cleanup, err := startBloodProcessWithGrpc(cmd)
	if err != nil {
		return err
	}
	if err := waitForHTTP(ctx, httpURL+"/healthz", 15*time.Second); err != nil {
		cleanup()
		return fmt.Errorf("blood healthz failed: %w", err)
	}
	if err := invokeGrpcCalls(ctx, grpcAddr, calls, concurrency); err != nil {
		cleanup()
		return err
	}
	cleanup()
	return nil
}

func TestOracleGrpcDifferential(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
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
	outRoot := filepath.Join(repoRoot, "blood", "oracle", "out", "grpc-differential")
	if err := os.MkdirAll(outRoot, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", outRoot, err)
	}

	smallReqs, _, err := loadDatasetRequests(repoRoot, "small")
	if err != nil {
		t.Fatalf("load small dataset: %v", err)
	}
	checkoutReqs, _, err := loadDatasetRequests(repoRoot, "checkout")
	if err != nil {
		t.Fatalf("load checkout dataset: %v", err)
	}
	advReqs, err := buildAdversarialRequests()
	if err != nil {
		t.Fatalf("build adversarial requests: %v", err)
	}

	smallPlain, err := toGrpcOtlpCalls(smallReqs, false)
	if err != nil {
		t.Fatalf("small->grpc: %v", err)
	}
	checkoutGzip, err := toGrpcOtlpCalls(checkoutReqs, true)
	if err != nil {
		t.Fatalf("checkout->grpc gzip: %v", err)
	}
	advGzip, err := toGrpcOtlpCalls(advReqs, true)
	if err != nil {
		t.Fatalf("adversarial->grpc gzip: %v", err)
	}

	var combined []grpcOtlpCall
	combined = append(combined, smallPlain...)
	combined = append(combined, checkoutGzip...)
	combined = append(combined, advGzip...)

	goDB := filepath.Join(outRoot, "oracle_go_grpc.duckdb")
	bloodDB := filepath.Join(outRoot, "actual_blood_grpc.duckdb")

	if err := runGoGrpcIngest(ctx, goBin, goDB, combined, 4); err != nil {
		t.Fatalf("go gRPC ingest failed: %v", err)
	}
	if err := runBloodGrpcIngest(ctx, bloodBin, bloodDB, ddlDir, combined, 4); err != nil {
		t.Fatalf("blood gRPC ingest failed: %v", err)
	}

	catalogChecks := checkBloodPureCatalog(ctx, bloodDB)

	goSrv, err := startViewerServer(ctx, goBin, goDB)
	if err != nil {
		t.Fatalf("open go gRPC db with viewer: %v", err)
	}
	defer goSrv.stop()

	bloodSrv, err := startViewerServer(ctx, goBin, bloodDB)
	if err != nil {
		t.Fatalf("open blood gRPC db with viewer: %v", err)
	}
	defer bloodSrv.stop()

	dbChecks, err := compareDatabases(ctx, goSrv, bloodSrv)
	if err != nil {
		t.Fatalf("compareDatabases failed: %v", err)
	}
	cliChecks, err := compareCLICommands(ctx, goSrv, bloodSrv)
	if err != nil {
		t.Fatalf("compareCLICommands failed: %v", err)
	}

	allChecks := append(append(catalogChecks, dbChecks...), cliChecks...)
	for _, chk := range allChecks {
		if chk.Pass {
			t.Logf("[PASS] %s (go=%d, blood=%d)", chk.Name, chk.GoRows, chk.BlRows)
		} else {
			t.Errorf("[FAIL] %s: %s", chk.Name, chk.Detail)
		}
	}
}

func TestBloodGrpcSemanticsAndConcurrentHTTP(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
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
	outRoot := filepath.Join(repoRoot, "blood", "oracle", "out", "grpc-semantics")
	if err := os.MkdirAll(outRoot, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", outRoot, err)
	}

	// Part 1: Partial success, unknown method (UNIMPLEMENTED), and simultaneous HTTP + gRPC ingest.
	dbPath := filepath.Join(outRoot, "semantics.duckdb")
	removeDBFiles(dbPath)
	cmd := exec.CommandContext(ctx, bloodBin,
		"--db", dbPath,
		"--listen", "127.0.0.1:0",
		"--grpc-listen", "127.0.0.1:0",
		"--ddl-dir", ddlDir,
	)
	httpURL, grpcAddr, cleanup, err := startBloodProcessWithGrpc(cmd)
	if err != nil {
		t.Fatalf("start blood with grpc: %v", err)
	}
	if err := waitForHTTP(ctx, httpURL+"/healthz", 15*time.Second); err != nil {
		cleanup()
		t.Fatalf("blood healthz failed: %v", err)
	}

	conn, err := grpc.NewClient(grpcAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		cleanup()
		t.Fatalf("grpc dial: %v", err)
	}
	traceClient := coltracepb.NewTraceServiceClient(conn)

	// Send partial-success trace batch over real gRPC (2 invalid spans + 1 valid span).
	jsonReq, validTraceUUID, _, err := buildPartialSuccessBatch()
	if err != nil {
		_ = conn.Close()
		cleanup()
		t.Fatalf("buildPartialSuccessBatch: %v", err)
	}
	partialCalls, err := toGrpcOtlpCalls([]otlpRequest{jsonReq}, false)
	if err != nil {
		_ = conn.Close()
		cleanup()
		t.Fatalf("partial->grpc: %v", err)
	}
	resp, err := traceClient.Export(ctx, partialCalls[0].TraceReq)
	if err != nil {
		_ = conn.Close()
		cleanup()
		t.Fatalf("gRPC partial Export failed: %v", err)
	}
	if resp.GetPartialSuccess() == nil || resp.GetPartialSuccess().GetRejectedSpans() != 2 {
		_ = conn.Close()
		cleanup()
		t.Fatalf("expected partial_success.rejected_spans=2, got %+v", resp.GetPartialSuccess())
	}

	// Unknown method must return gRPC UNIMPLEMENTED (12).
	unknownErr := conn.Invoke(ctx, "/opentelemetry.proto.collector.unknown.v1.FakeService/Export", &coltracepb.ExportTraceServiceRequest{}, &coltracepb.ExportTraceServiceResponse{})
	if status.Code(unknownErr) != codes.Unimplemented {
		_ = conn.Close()
		cleanup()
		t.Fatalf("expected codes.Unimplemented for unknown method, got %v (%v)", status.Code(unknownErr), unknownErr)
	}

	// Also ingest a log batch over HTTP on the same running instance to verify shared TelemetrySink!
	smallReqs, _, err := loadDatasetRequests(repoRoot, "small")
	if err != nil {
		_ = conn.Close()
		cleanup()
		t.Fatalf("load small dataset: %v", err)
	}
	var logReq otlpRequest
	for _, r := range smallReqs {
		if r.Signal == "logs" {
			logReq = r
			break
		}
	}
	statusCode, body, _, err := postOTLP(ctx, &http.Client{Timeout: 15 * time.Second}, httpURL, logReq)
	if err != nil || statusCode != http.StatusOK {
		_ = conn.Close()
		cleanup()
		t.Fatalf("concurrent HTTP POST /v1/logs failed: status=%d err=%v body=%s", statusCode, err, string(body))
	}

	_ = conn.Close()
	cleanup()

	srv, err := startViewerServer(ctx, goBin, dbPath)
	if err != nil {
		t.Fatalf("open semantics db: %v", err)
	}
	defer srv.stop()

	spanRes, err := srv.querySQL(ctx, `select trace_id::varchar, name from spans`, 10)
	if err != nil {
		t.Fatalf("query spans: %v", err)
	}
	if len(spanRes.Rows) != 1 || fmt.Sprint(spanRes.Rows[0][0]) != validTraceUUID || fmt.Sprint(spanRes.Rows[0][1]) != "valid-span" {
		t.Fatalf("unexpected stored spans after gRPC partial success: %v", spanRes.Rows)
	}
	logRes, err := srv.querySQL(ctx, `select count(*)::varchar from logs`, 10)
	if err != nil || len(logRes.Rows) != 1 || fmt.Sprint(logRes.Rows[0][0]) == "0" {
		t.Fatalf("expected logs stored via concurrent HTTP listener, got %v (err=%v)", logRes.Rows, err)
	}

	// Part 2: Oversized payload rejected with RESOURCE_EXHAUSTED (8) under tight --max-body-bytes.
	smallCapDB := filepath.Join(outRoot, "smallcap.duckdb")
	removeDBFiles(smallCapDB)
	capCmd := exec.CommandContext(ctx, bloodBin,
		"--db", smallCapDB,
		"--listen", "127.0.0.1:0",
		"--grpc-listen", "127.0.0.1:0",
		"--max-body-bytes", "256",
		"--ddl-dir", ddlDir,
	)
	capHTTP, capGRPC, capCleanup, err := startBloodProcessWithGrpc(capCmd)
	if err != nil {
		t.Fatalf("start smallcap blood: %v", err)
	}
	defer capCleanup()
	if err := waitForHTTP(ctx, capHTTP+"/healthz", 15*time.Second); err != nil {
		t.Fatalf("smallcap healthz failed: %v", err)
	}
	capConn, err := grpc.NewClient(capGRPC, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatalf("dial smallcap grpc: %v", err)
	}
	defer capConn.Close()
	capClient := coltracepb.NewTraceServiceClient(capConn)
	bigCalls, err := toGrpcOtlpCalls(smallReqs, false)
	if err != nil {
		t.Fatalf("small->grpc: %v", err)
	}
	for _, c := range bigCalls {
		if c.Signal == "traces" {
			_, err := capClient.Export(ctx, c.TraceReq)
			if status.Code(err) != codes.ResourceExhausted {
				t.Fatalf("expected codes.ResourceExhausted for oversized payload, got %v (%v)", status.Code(err), err)
			}
			break
		}
	}
}
