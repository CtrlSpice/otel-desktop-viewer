//go:build blood_oracle

package oracle

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

var uuidRegexp = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)

type rawHTTPResp struct {
	Status int
	Header http.Header
	Body   string
}

// doRawHostRequest sends an HTTP request to connectAddr while explicitly overriding the Host header
// (plus optional Origin, Sec-Fetch-Site, Access-Control-Request-*, Content-Type headers) so we can
// verify DNS-rebinding and CORS behavior over live TCP sockets on both Go and Blood servers.
func doRawHostRequest(
	ctx context.Context,
	connectBase string,
	method string,
	path string,
	hostHeader string,
	extraHeaders map[string]string,
	body string,
) (rawHTTPResp, error) {
	url := strings.TrimRight(connectBase, "/") + path
	var bodyReader io.Reader
	if body != "" {
		bodyReader = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, bodyReader)
	if err != nil {
		return rawHTTPResp{}, err
	}
	req.Host = hostHeader
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	client := &http.Client{
		Transport: &http.Transport{DisableKeepAlives: true},
		Timeout:   15 * time.Second,
	}
	resp, err := client.Do(req)
	if err != nil {
		return rawHTTPResp{}, err
	}
	defer resp.Body.Close()
	rawBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return rawHTTPResp{}, err
	}
	return rawHTTPResp{
		Status: resp.StatusCode,
		Header: resp.Header.Clone(),
		Body:   string(rawBody),
	}, nil
}

// doRawTCPHTTP writes verbatim HTTP/1.1 bytes over a raw TCP socket (bypassing Go's
// net/http.Client path cleaning and header normalization) and parses the raw HTTP response.
func doRawTCPHTTP(ctx context.Context, addr string, reqMethod string, wire string) (rawHTTPResp, error) {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return rawHTTPResp{}, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	if _, err := io.WriteString(conn, wire); err != nil {
		return rawHTTPResp{}, err
	}
	dummyReq, _ := http.NewRequest(reqMethod, "http://"+addr+"/", nil)
	resp, err := http.ReadResponse(bufio.NewReader(conn), dummyReq)
	if err != nil {
		return rawHTTPResp{}, err
	}
	defer resp.Body.Close()
	rawBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return rawHTTPResp{}, err
	}
	return rawHTTPResp{
		Status: resp.StatusCode,
		Header: resp.Header.Clone(),
		Body:   string(rawBody),
	}, nil
}

type jsonRPCEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func extractJSONRPCBody(contentType string, raw []byte) ([]byte, error) {
	if strings.Contains(strings.ToLower(contentType), "text/event-stream") {
		sc := bufio.NewScanner(bytes.NewReader(raw))
		sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
		var lastData []byte
		for sc.Scan() {
			line := sc.Text()
			if strings.HasPrefix(line, "data:") {
				payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
				if payload != "" {
					lastData = []byte(payload)
				}
			}
		}
		if len(lastData) == 0 {
			return nil, fmt.Errorf("no SSE data event found in %q", string(raw))
		}
		return lastData, nil
	}
	return raw, nil
}

type mcpHTTPClient struct {
	baseURL   string
	sessionID string
	client    *http.Client
	nextID    int
}

func newMCPHTTPClient(baseURL string) *mcpHTTPClient {
	return &mcpHTTPClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		client:  &http.Client{Timeout: 30 * time.Second},
	}
}

func (c *mcpHTTPClient) call(ctx context.Context, method string, params any) (jsonRPCEnvelope, int, error) {
	c.nextID++
	reqObj := map[string]any{
		"jsonrpc": "2.0",
		"id":      c.nextID,
		"method":  method,
	}
	if params != nil {
		reqObj["params"] = params
	}
	rawReq, err := json.Marshal(reqObj)
	if err != nil {
		return jsonRPCEnvelope{}, 0, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/mcp", bytes.NewReader(rawReq))
	if err != nil {
		return jsonRPCEnvelope{}, 0, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json, text/event-stream")
	if c.sessionID != "" {
		httpReq.Header.Set("Mcp-Session-Id", c.sessionID)
	}
	resp, err := c.client.Do(httpReq)
	if err != nil {
		return jsonRPCEnvelope{}, 0, err
	}
	defer resp.Body.Close()
	if sid := resp.Header.Get("Mcp-Session-Id"); sid != "" && c.sessionID == "" {
		c.sessionID = sid
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return jsonRPCEnvelope{}, resp.StatusCode, err
	}
	payload, err := extractJSONRPCBody(resp.Header.Get("Content-Type"), body)
	if err != nil {
		return jsonRPCEnvelope{}, resp.StatusCode, fmt.Errorf("HTTP %d: %w", resp.StatusCode, err)
	}
	var env jsonRPCEnvelope
	if err := json.Unmarshal(payload, &env); err != nil {
		return jsonRPCEnvelope{}, resp.StatusCode, fmt.Errorf("HTTP %d unmarshal %q: %w", resp.StatusCode, string(payload), err)
	}
	return env, resp.StatusCode, nil
}

func (c *mcpHTTPClient) notifyInitialized(ctx context.Context) error {
	rawReq := []byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/mcp", bytes.NewReader(rawReq))
	if err != nil {
		return err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json, text/event-stream")
	if c.sessionID != "" {
		httpReq.Header.Set("Mcp-Session-Id", c.sessionID)
	}
	resp, err := c.client.Do(httpReq)
	if err != nil {
		return err
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted && resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("notifications/initialized returned HTTP %d", resp.StatusCode)
	}
	return nil
}

func startGoViewer(
	ctx context.Context,
	goBin string,
	dbPath string,
	host string,
	allowedHosts []string,
) (browserBase string, otlpBase string, browserPort int, cleanup func(), err error) {
	ports, err := getFreePorts(3)
	if err != nil {
		return "", "", 0, nil, err
	}
	httpPort, grpcPort, bPort := ports[0], ports[1], ports[2]
	args := []string{
		"--host", host,
		"--http", fmt.Sprintf("%d", httpPort),
		"--grpc", fmt.Sprintf("%d", grpcPort),
		"--browser-port", fmt.Sprintf("%d", bPort),
		"--open-browser=false",
		"--db", dbPath,
		"--db-max-size", "0",
	}
	for _, ah := range allowedHosts {
		args = append(args, "--allowed-host", ah)
	}
	cmd := exec.CommandContext(ctx, goBin, args...)
	var outBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &outBuf
	if err := cmd.Start(); err != nil {
		return "", "", 0, nil, fmt.Errorf("start go viewer: %w", err)
	}
	bBase := fmt.Sprintf("http://127.0.0.1:%d", bPort)
	hBase := fmt.Sprintf("http://127.0.0.1:%d", httpPort)
	if err := waitForGoRPC(ctx, bBase, 30*time.Second); err != nil {
		_ = stopGracefully(cmd)
		return "", "", 0, nil, fmt.Errorf("go viewer failed to start: %w\noutput:\n%s", err, outBuf.String())
	}
	return bBase, hBase, bPort, func() { _ = stopGracefully(cmd) }, nil
}

func startBloodServerOpts(
	ctx context.Context,
	bloodBin string,
	dbPath string,
	ddlDir string,
	listen string,
	allowedHosts []string,
	workDir string,
	extraArgs ...string,
) (connectBase string, port int, cleanup func(), err error) {
	args := []string{
		"--db", dbPath,
		"--listen", listen,
		"--ddl-dir", ddlDir,
	}
	for _, ah := range allowedHosts {
		args = append(args, "--allowed-host", ah)
	}
	args = append(args, extraArgs...)
	cmd := exec.CommandContext(ctx, bloodBin, args...)
	if workDir != "" {
		cmd.Dir = workDir
	}
	listenURL, stopFn, err := startBloodProcess(cmd)
	if err != nil {
		return "", 0, nil, err
	}
	var p int
	if idx := strings.LastIndexByte(listenURL, ':'); idx >= 0 {
		_, _ = fmt.Sscanf(listenURL[idx+1:], "%d", &p)
	}
	cBase := fmt.Sprintf("http://127.0.0.1:%d", p)
	if err := waitForHTTP(ctx, cBase+"/healthz", 15*time.Second); err != nil {
		stopFn()
		return "", 0, nil, fmt.Errorf("blood healthz failed at %s: %w", cBase, err)
	}
	return cBase, p, stopFn, nil
}

func startBloodServer(
	ctx context.Context,
	bloodBin string,
	dbPath string,
	ddlDir string,
	listen string,
	allowedHosts []string,
) (connectBase string, port int, cleanup func(), err error) {
	return startBloodServerOpts(ctx, bloodBin, dbPath, ddlDir, listen, allowedHosts, "")
}

func asNum(t *testing.T, label string, v any) float64 {
	t.Helper()
	switch x := v.(type) {
	case int64:
		return float64(x)
	case uint64:
		return float64(x)
	case float64:
		return x
	default:
		t.Fatalf("%s: expected numeric value, got %T (%#v)", label, v, v)
		return 0
	}
}

func assertApproxEqual(t *testing.T, label string, goVal any, blVal any, eps float64) {
	t.Helper()
	if goVal == nil && blVal == nil {
		return
	}
	if goVal == nil || blVal == nil {
		t.Fatalf("%s: nullability mismatch go=%#v blood=%#v", label, goVal, blVal)
	}
	g := asNum(t, label+".go", goVal)
	b := asNum(t, label+".blood", blVal)
	if math.IsNaN(g) && math.IsNaN(b) {
		return
	}
	if math.Abs(g-b) > eps {
		t.Fatalf("%s: numeric mismatch go=%v blood=%v (eps=%v)", label, g, b, eps)
	}
}

type evalFixtureIDs struct {
	Run1ID      string
	Run2ID      string
	Run3ID      string
	CaseShared  string
	CaseExtra   string
	CaseSpill   string
	Step1ID     string
	Step1cID    string
	StepSrcUUID string
}

// seedEvalFixtureRows inserts deterministic multi-repeat, multi-case, UUID-source-step,
// and time-window eval rows into an initialized DuckDB database so every eval block,
// companion tool, and rate formula can be differentially verified between Go and Blood.
func seedEvalFixtureRows(t *testing.T, dbPath string, baseNs uint64) evalFixtureIDs {
	t.Helper()
	ids := evalFixtureIDs{
		Run1ID:      "33333333-3333-4333-8333-333333333331",
		Run2ID:      "33333333-3333-4333-8333-333333333332",
		Run3ID:      "33333333-3333-4333-8333-333333333333",
		CaseShared:  "55555555-5555-4555-8555-555555555551",
		CaseExtra:   "55555555-5555-4555-8555-555555555552",
		CaseSpill:   "55555555-5555-4555-8555-555555555553",
		Step1ID:     "88888888-8888-4888-8888-888888888881",
		Step1cID:    "88888888-8888-4888-8888-888888888883",
		StepSrcUUID: "99999999-9999-4999-8999-999999999991",
	}
	rec1ID := "44444444-4444-4444-8444-444444444441"
	rec2ID := "44444444-4444-4444-8444-444444444442"
	rec3ID := "44444444-4444-4444-8444-444444444443"

	res1SharedR0 := "66666666-6666-4666-8666-666666666661"
	res1SharedR1 := "66666666-6666-4666-8666-666666666662"
	res1ExtraR0 := "66666666-6666-4666-8666-666666666663"
	res1ExtraR1 := "66666666-6666-4666-8666-666666666664"
	res2Shared := "66666666-6666-4666-8666-666666666665"
	res2Spill := "66666666-6666-4666-8666-666666666666"
	res3Shared := "66666666-6666-4666-8666-666666666667"

	g1 := "77777777-7777-4777-8777-777777777771"
	g2 := "77777777-7777-4777-8777-777777777772"
	g3 := "77777777-7777-4777-8777-777777777773"
	g4 := "77777777-7777-4777-8777-777777777774"
	g5 := "77777777-7777-4777-8777-777777777775"
	g6 := "77777777-7777-4777-8777-777777777776"
	g7 := "77777777-7777-4777-8777-777777777777"

	step1bID := "88888888-8888-4888-8888-888888888882"
	stepEx1ID := "88888888-8888-4888-8888-888888888884"
	stepEx2ID := "88888888-8888-4888-8888-888888888885"
	stepEx3ID := "88888888-8888-4888-8888-888888888886"
	step2ID := "88888888-8888-4888-8888-888888888887"

	db, err := sql.Open("duckdb", dbPath)
	if err != nil {
		t.Fatalf("open duckdb %s for eval seed: %v", dbPath, err)
	}
	defer db.Close()

	// Run 1 (baseNs): 2 cases x 2 repeats -> passRate=0.5, passAt1=0.75, passPowK=0.5, passAtK=1.0, errorCount=1.
	// case-shared has 3 tool calls across its 2 repeats (repeat 0: 1 ok, repeat 1: 2 incl 1 error w/ UUID source_step_id);
	// case-extra has 3 extra tool calls (total run toolCallCount=6, while case-shared per-case toolCallCount=3!).
	// Run 2 (baseNs + 10s): case-shared (failed, no error_message -> hasError=false) + case-spill (600 KiB input -> forces spill!).
	// Run 3 (baseNs + 60s): newer run outside [baseNs-10s, baseNs+20s] to prove eval_pareto filters time before limit!
	stmts := []string{
		fmt.Sprintf(`insert into eval_records (
			id, record_id, evaluation, name, source, model, agent, prompt_variant,
			observed_timestamp, start_time, end_time, duration, input_tokens, output_tokens, total_tokens, cost, cost_currency,
			cases, results, grades
		) values (
			'%s'::uuid, '%s'::uuid, 'orca-bench', 'run-v1', 'pytest', 'gemini-3', 'agent-a', 'v1',
			%d::ubigint, %d::ubigint, %d::ubigint, 5000000000::ubigint, 600::ubigint, 400::ubigint, 1000::ubigint, 0.04, 'USD',
			[
				{'id': '%s'::uuid, 'source_case_id': 'case-shared', 'ordinal': 0::ubigint, 'name': 'case-shared', 'input': 'solve task'::variant, 'target': 'ok'::variant, 'metadata': null::variant},
				{'id': '%s'::uuid, 'source_case_id': 'case-extra', 'ordinal': 1::ubigint, 'name': 'case-extra', 'input': 'extra task'::variant, 'target': 'ok'::variant, 'metadata': null::variant}
			],
			[
				{'id': '%s'::uuid, 'case_id': '%s'::uuid, 'source_result_id': 'res-1-r0', 'repeat_index': 0::ubigint, 'ordinal': 0::ubigint, 'status': 'passed', 'error_message': null::varchar, 'output': 'ok'::variant, 'observed_timestamp': %d::ubigint, 'start_time': %d::ubigint, 'end_time': %d::ubigint, 'duration': 2000000000::ubigint, 'input_tokens': 300::ubigint, 'output_tokens': 200::ubigint, 'total_tokens': 500::ubigint, 'cost': 0.02, 'cost_currency': 'USD', 'trace_id': null::uuid, 'span_id': null::ubigint, 'extras': null::variant},
				{'id': '%s'::uuid, 'case_id': '%s'::uuid, 'source_result_id': 'res-1-r1', 'repeat_index': 1::ubigint, 'ordinal': 1::ubigint, 'status': 'error', 'error_message': 'tool crashed', 'output': 'err'::variant, 'observed_timestamp': %d::ubigint, 'start_time': %d::ubigint, 'end_time': %d::ubigint, 'duration': 1500000000::ubigint, 'input_tokens': 150::ubigint, 'output_tokens': 100::ubigint, 'total_tokens': 250::ubigint, 'cost': 0.01, 'cost_currency': 'USD', 'trace_id': null::uuid, 'span_id': null::ubigint, 'extras': null::variant},
				{'id': '%s'::uuid, 'case_id': '%s'::uuid, 'source_result_id': 'res-ex-r0', 'repeat_index': 0::ubigint, 'ordinal': 0::ubigint, 'status': 'passed', 'error_message': null::varchar, 'output': 'ok'::variant, 'observed_timestamp': %d::ubigint, 'start_time': %d::ubigint, 'end_time': %d::ubigint, 'duration': 800000000::ubigint, 'input_tokens': 75::ubigint, 'output_tokens': 50::ubigint, 'total_tokens': 125::ubigint, 'cost': 0.005, 'cost_currency': 'USD', 'trace_id': null::uuid, 'span_id': null::ubigint, 'extras': null::variant},
				{'id': '%s'::uuid, 'case_id': '%s'::uuid, 'source_result_id': 'res-ex-r1', 'repeat_index': 1::ubigint, 'ordinal': 1::ubigint, 'status': 'passed', 'error_message': null::varchar, 'output': 'ok'::variant, 'observed_timestamp': %d::ubigint, 'start_time': %d::ubigint, 'end_time': %d::ubigint, 'duration': 700000000::ubigint, 'input_tokens': 75::ubigint, 'output_tokens': 50::ubigint, 'total_tokens': 125::ubigint, 'cost': 0.005, 'cost_currency': 'USD', 'trace_id': null::uuid, 'span_id': null::ubigint, 'extras': null::variant}
			],
			[
				{'id': '%s'::uuid, 'result_id': '%s'::uuid, 'case_id': '%s'::uuid, 'source_grade_id': 'g-1', 'name': 'exact_match', 'grader': 'pytest', 'passed': true, 'score': 1.0, 'explanation': 'matched', 'trace_id': null::uuid, 'span_id': null::ubigint, 'observed_timestamp': %d::ubigint, 'extras': null::variant},
				{'id': '%s'::uuid, 'result_id': '%s'::uuid, 'case_id': '%s'::uuid, 'source_grade_id': 'g-2', 'name': 'exact_match', 'grader': 'pytest', 'passed': false, 'score': 0.0, 'explanation': 'crashed', 'trace_id': null::uuid, 'span_id': null::ubigint, 'observed_timestamp': %d::ubigint, 'extras': null::variant},
				{'id': '%s'::uuid, 'result_id': '%s'::uuid, 'case_id': '%s'::uuid, 'source_grade_id': 'g-3', 'name': 'exact_match', 'grader': 'pytest', 'passed': true, 'score': 1.0, 'explanation': 'matched', 'trace_id': null::uuid, 'span_id': null::ubigint, 'observed_timestamp': %d::ubigint, 'extras': null::variant},
				{'id': '%s'::uuid, 'result_id': '%s'::uuid, 'case_id': '%s'::uuid, 'source_grade_id': 'g-4', 'name': 'exact_match', 'grader': 'pytest', 'passed': true, 'score': 1.0, 'explanation': 'matched', 'trace_id': null::uuid, 'span_id': null::ubigint, 'observed_timestamp': %d::ubigint, 'extras': null::variant}
			]
		)`,
			ids.Run1ID, rec1ID, baseNs, baseNs-5_000_000_000, baseNs,
			ids.CaseShared, ids.CaseExtra,
			res1SharedR0, ids.CaseShared, baseNs, baseNs-2_000_000_000, baseNs,
			res1SharedR1, ids.CaseShared, baseNs, baseNs-1_500_000_000, baseNs,
			res1ExtraR0, ids.CaseExtra, baseNs, baseNs-800_000_000, baseNs,
			res1ExtraR1, ids.CaseExtra, baseNs, baseNs-700_000_000, baseNs,
			g1, res1SharedR0, ids.CaseShared, baseNs,
			g2, res1SharedR1, ids.CaseShared, baseNs,
			g3, res1ExtraR0, ids.CaseExtra, baseNs,
			g4, res1ExtraR1, ids.CaseExtra, baseNs),
		fmt.Sprintf(`insert into eval_records (
			id, record_id, evaluation, name, source, model, agent, prompt_variant,
			observed_timestamp, start_time, end_time, duration, input_tokens, output_tokens, total_tokens, cost, cost_currency,
			cases, results, grades
		) values (
			'%s'::uuid, '%s'::uuid, 'orca-bench', 'run-v2', 'pytest', 'gemini-3', 'agent-b', 'v2',
			%d::ubigint, %d::ubigint, %d::ubigint, 3000000000::ubigint, 400::ubigint, 300::ubigint, 700::ubigint, 0.02, 'USD',
			[
				{'id': '%s'::uuid, 'source_case_id': 'case-shared', 'ordinal': 0::ubigint, 'name': 'case-shared', 'input': 'solve task'::variant, 'target': 'ok'::variant, 'metadata': null::variant},
				{'id': '%s'::uuid, 'source_case_id': 'case-spill', 'ordinal': 1::ubigint, 'name': 'case-spill', 'input': 'second task'::variant, 'target': 'ok'::variant, 'metadata': null::variant}
			],
			[
				{'id': '%s'::uuid, 'case_id': '%s'::uuid, 'source_result_id': 'res-2', 'repeat_index': 0::ubigint, 'ordinal': 0::ubigint, 'status': 'failed', 'error_message': null::varchar, 'output': 'wrong'::variant, 'observed_timestamp': %d::ubigint, 'start_time': %d::ubigint, 'end_time': %d::ubigint, 'duration': 1500000000::ubigint, 'input_tokens': 400::ubigint, 'output_tokens': 300::ubigint, 'total_tokens': 700::ubigint, 'cost': 0.02, 'cost_currency': 'USD', 'trace_id': null::uuid, 'span_id': null::ubigint, 'extras': null::variant},
				{'id': '%s'::uuid, 'case_id': '%s'::uuid, 'source_result_id': 'res-2-spill', 'repeat_index': 0::ubigint, 'ordinal': 1::ubigint, 'status': 'passed', 'error_message': null::varchar, 'output': 'ok'::variant, 'observed_timestamp': %d::ubigint, 'start_time': %d::ubigint, 'end_time': %d::ubigint, 'duration': 500000000::ubigint, 'input_tokens': 100::ubigint, 'output_tokens': 50::ubigint, 'total_tokens': 150::ubigint, 'cost': 0.005, 'cost_currency': 'USD', 'trace_id': null::uuid, 'span_id': null::ubigint, 'extras': null::variant}
			],
			[
				{'id': '%s'::uuid, 'result_id': '%s'::uuid, 'case_id': '%s'::uuid, 'source_grade_id': 'g-5', 'name': 'exact_match', 'grader': 'pytest', 'passed': false, 'score': 0.0, 'explanation': 'mismatch', 'trace_id': null::uuid, 'span_id': null::ubigint, 'observed_timestamp': %d::ubigint, 'extras': null::variant},
				{'id': '%s'::uuid, 'result_id': '%s'::uuid, 'case_id': '%s'::uuid, 'source_grade_id': 'g-6', 'name': 'exact_match', 'grader': 'pytest', 'passed': true, 'score': 1.0, 'explanation': 'matched', 'trace_id': null::uuid, 'span_id': null::ubigint, 'observed_timestamp': %d::ubigint, 'extras': null::variant}
			]
		)`,
			ids.Run2ID, rec2ID, baseNs+10_000_000_000, baseNs+7_000_000_000, baseNs+10_000_000_000,
			ids.CaseShared, ids.CaseSpill,
			res2Shared, ids.CaseShared, baseNs+10_000_000_000, baseNs+8_500_000_000, baseNs+10_000_000_000,
			res2Spill, ids.CaseSpill, baseNs+10_000_000_000, baseNs+9_500_000_000, baseNs+10_000_000_000,
			g5, res2Shared, ids.CaseShared, baseNs+10_000_000_000,
			g6, res2Spill, ids.CaseSpill, baseNs+10_000_000_000),
		fmt.Sprintf(`insert into eval_records (
			id, record_id, evaluation, name, source, model, agent, prompt_variant,
			observed_timestamp, start_time, end_time, duration, input_tokens, output_tokens, total_tokens, cost, cost_currency,
			cases, results, grades
		) values (
			'%s'::uuid, '%s'::uuid, 'orca-bench', 'run-v3-newer', 'pytest', 'gemini-3', 'agent-c', 'v3',
			%d::ubigint, %d::ubigint, %d::ubigint, 1000000000::ubigint, 200::ubigint, 100::ubigint, 300::ubigint, 0.01, 'USD',
			[{'id': '%s'::uuid, 'source_case_id': 'case-shared', 'ordinal': 0::ubigint, 'name': 'case-shared', 'input': 'solve task'::variant, 'target': 'ok'::variant, 'metadata': null::variant}],
			[{'id': '%s'::uuid, 'case_id': '%s'::uuid, 'source_result_id': 'res-3', 'repeat_index': 0::ubigint, 'ordinal': 0::ubigint, 'status': 'passed', 'error_message': null::varchar, 'output': 'ok'::variant, 'observed_timestamp': %d::ubigint, 'start_time': %d::ubigint, 'end_time': %d::ubigint, 'duration': 1000000000::ubigint, 'input_tokens': 200::ubigint, 'output_tokens': 100::ubigint, 'total_tokens': 300::ubigint, 'cost': 0.01, 'cost_currency': 'USD', 'trace_id': null::uuid, 'span_id': null::ubigint, 'extras': null::variant}],
			[{'id': '%s'::uuid, 'result_id': '%s'::uuid, 'case_id': '%s'::uuid, 'source_grade_id': 'g-7', 'name': 'exact_match', 'grader': 'pytest', 'passed': true, 'score': 1.0, 'explanation': 'matched', 'trace_id': null::uuid, 'span_id': null::ubigint, 'observed_timestamp': %d::ubigint, 'extras': null::variant}]
		)`,
			ids.Run3ID, rec3ID, baseNs+60_000_000_000, baseNs+59_000_000_000, baseNs+60_000_000_000,
			ids.CaseShared,
			res3Shared, ids.CaseShared, baseNs+60_000_000_000, baseNs+59_000_000_000, baseNs+60_000_000_000,
			g7, res3Shared, ids.CaseShared, baseNs+60_000_000_000),
		fmt.Sprintf(`insert into eval_step_rows (
			id, experiment_id, result_id, case_id, source_step_id, ordinal, step_order, kind, name, status,
			observed_timestamp, start_time, end_time, duration, input_tokens, output_tokens, total_tokens, cost, cost_currency
		) values
			('%s'::uuid, '%s'::uuid, '%s'::uuid, '%s'::uuid, 'step-1', 0::ubigint, 1::uinteger, 'tool', 'run_tests', 'ok', %d::ubigint, %d::ubigint, %d::ubigint, 500000000::ubigint, 120::ubigint, 80::ubigint, 200::ubigint, 0.005, 'USD'),
			('%s'::uuid, '%s'::uuid, '%s'::uuid, '%s'::uuid, 'step-1b', 0::ubigint, 1::uinteger, 'tool', 'read_file', 'ok', %d::ubigint, %d::ubigint, %d::ubigint, 200000000::ubigint, 50::ubigint, 20::ubigint, 70::ubigint, 0.002, 'USD'),
			('%s'::uuid, '%s'::uuid, '%s'::uuid, '%s'::uuid, '%s', 1::ubigint, 2::uinteger, 'tool', 'run_tests', 'error', %d::ubigint, %d::ubigint, %d::ubigint, 300000000::ubigint, 80::ubigint, 40::ubigint, 120::ubigint, 0.003, 'USD'),
			('%s'::uuid, '%s'::uuid, '%s'::uuid, '%s'::uuid, 'step-ex-1', 0::ubigint, 1::uinteger, 'tool', 'grep', 'ok', %d::ubigint, %d::ubigint, %d::ubigint, 100000000::ubigint, 20::ubigint, 10::ubigint, 30::ubigint, 0.001, 'USD'),
			('%s'::uuid, '%s'::uuid, '%s'::uuid, '%s'::uuid, 'step-ex-2', 1::ubigint, 2::uinteger, 'tool', 'edit', 'ok', %d::ubigint, %d::ubigint, %d::ubigint, 100000000::ubigint, 20::ubigint, 10::ubigint, 30::ubigint, 0.001, 'USD'),
			('%s'::uuid, '%s'::uuid, '%s'::uuid, '%s'::uuid, 'step-ex-3', 0::ubigint, 1::uinteger, 'tool', 'run_tests', 'ok', %d::ubigint, %d::ubigint, %d::ubigint, 100000000::ubigint, 20::ubigint, 10::ubigint, 30::ubigint, 0.001, 'USD'),
			('%s'::uuid, '%s'::uuid, '%s'::uuid, '%s'::uuid, 'step-2', 0::ubigint, 1::uinteger, 'tool', 'run_tests', 'error', %d::ubigint, %d::ubigint, %d::ubigint, 400000000::ubigint, 100::ubigint, 50::ubigint, 150::ubigint, 0.003, 'USD')`,
			ids.Step1ID, ids.Run1ID, res1SharedR0, ids.CaseShared, baseNs, baseNs-500_000_000, baseNs,
			step1bID, ids.Run1ID, res1SharedR1, ids.CaseShared, baseNs, baseNs-500_000_000, baseNs-300_000_000,
			ids.Step1cID, ids.Run1ID, res1SharedR1, ids.CaseShared, ids.StepSrcUUID, baseNs, baseNs-300_000_000, baseNs,
			stepEx1ID, ids.Run1ID, res1ExtraR0, ids.CaseExtra, baseNs, baseNs-200_000_000, baseNs-100_000_000,
			stepEx2ID, ids.Run1ID, res1ExtraR0, ids.CaseExtra, baseNs, baseNs-100_000_000, baseNs,
			stepEx3ID, ids.Run1ID, res1ExtraR1, ids.CaseExtra, baseNs, baseNs-100_000_000, baseNs,
			step2ID, ids.Run2ID, res2Shared, ids.CaseShared, baseNs+10_000_000_000, baseNs+9_600_000_000, baseNs+10_000_000_000),
		fmt.Sprintf(`insert into eval_step_payloads (experiment_id, step_id, input, output, extras) values
			('%s'::uuid, '%s'::uuid, 'pytest -q'::variant, '1 passed'::variant, 'ok'::variant),
			('%s'::uuid, '%s'::uuid, 'pytest -q'::variant, 'boom'::variant, 'err'::variant),
			('%s'::uuid, '%s'::uuid, 'pytest -q'::variant, '1 failed'::variant, 'err'::variant)`,
			ids.Run1ID, ids.Step1ID, ids.Run1ID, ids.Step1cID, ids.Run2ID, step2ID),
	}
	for idx, q := range stmts {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("seed eval stmt %d on %s failed: %v", idx, dbPath, err)
		}
	}
	return ids
}

func TestLiveHTTPAndMCPEdgeParity(t *testing.T) {
	repoRoot, err := findRepoRoot()
	if err != nil {
		t.Fatalf("find repo root: %v", err)
	}
	goBin, bloodBin, err := resolveBinaries(repoRoot)
	if err != nil {
		t.Fatalf("resolve binaries: %v", err)
	}
	ddlDir := filepath.Join(repoRoot, "desktopexporter", "internal", "store", "queries", "ddl")

	t.Run("CLI_Invalid_AllowedHost_Fails_Fast", func(t *testing.T) {
		tmpDir := t.TempDir()
		badPatterns := []string{"http://bad.example", "*.ts.net", "otel.internal:8000", "0.0.0.0", ""}
		for _, bad := range badPatterns {
			goCmd := exec.Command(goBin, "--open-browser=false", "--db", filepath.Join(tmpDir, "go.duckdb"), "--allowed-host", bad)
			goOut, goErr := goCmd.CombinedOutput()
			if goErr == nil {
				t.Fatalf("Go viewer unexpectedly accepted invalid --allowed-host %q", bad)
			}
			if !strings.Contains(string(goOut), "--allowed-host") {
				t.Fatalf("Go viewer error for %q missing --allowed-host: %s", bad, string(goOut))
			}

			blCmd := exec.Command(bloodBin, "--db", filepath.Join(tmpDir, "blood.duckdb"), "--listen", "127.0.0.1:0", "--ddl-dir", ddlDir, "--allowed-host", bad)
			blOut, blErr := blCmd.CombinedOutput()
			if blErr == nil {
				t.Fatalf("Blood server unexpectedly accepted invalid --allowed-host %q", bad)
			}
			if !strings.Contains(string(blOut), "--allowed-host") {
				t.Fatalf("Blood server error for %q missing --allowed-host: %s", bad, string(blOut))
			}
		}
	})

	t.Run("HTTP_HostGuard_Loopback_Wildcard_And_RawTCP_Parity", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		tmpDir := t.TempDir()

		// 1. Loopback bind (127.0.0.1): Go vs Blood parity across Host, Origin, Sec-Fetch-Site, OPTIONS preflight.
		goLoopBase, _, goLoopPort, stopGoLoop, err := startGoViewer(ctx, goBin, filepath.Join(tmpDir, "go-loop.duckdb"), "127.0.0.1", nil)
		if err != nil {
			t.Fatalf("startGoViewer loopback: %v", err)
		}
		defer stopGoLoop()

		blLoopBase, blLoopPort, stopBlLoop, err := startBloodServer(ctx, bloodBin, filepath.Join(tmpDir, "bl-loop.duckdb"), ddlDir, "127.0.0.1:0", nil)
		if err != nil {
			t.Fatalf("startBloodServer loopback: %v", err)
		}
		defer stopBlLoop()

		type guardCase struct {
			name         string
			method       string
			goPath       string
			blPath       string
			hostFmt      string // %d replaced with bound port
			headers      map[string]string
			goBody       string
			blBody       string
			wantStatus   int
			wantACAO     string
			wantNoACAO   bool
			wantNosniff  bool
			wantNoStore  bool
			wantVaryOrig bool
			wantBodySub  string
		}

		goRPCBody := `{"jsonrpc":"2.0","id":1,"method":"getStats","params":[]}`
		mcpInitBody := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"oracle","version":"1.0"}}}`

		loopCases := []guardCase{
			{
				name:   "evil Host DNS rebinding on /mcp rejected before CORS",
				method: http.MethodPost, goPath: "/mcp", blPath: "/mcp", hostFmt: "evil.example:%d",
				headers: map[string]string{"Origin": "http://localhost:8000", "Content-Type": "application/json"},
				goBody:  mcpInitBody, blBody: mcpInitBody,
				wantStatus: 403, wantNoACAO: true, wantNosniff: true, wantNoStore: true,
				wantBodySub: "Forbidden: disallowed Host header",
			},
			{
				name:   "localhost.evil.example suffix spoof rejected",
				method: http.MethodGet, goPath: "/mcp", blPath: "/mcp", hostFmt: "localhost.evil.example:%d",
				wantStatus: 403, wantNoACAO: true, wantNosniff: true, wantNoStore: true,
				wantBodySub: "Forbidden: disallowed Host header",
			},
			{
				name:   "evil Host on unknown route rejected with 403 not 404",
				method: http.MethodGet, goPath: "/definitely-missing", blPath: "/definitely-missing", hostFmt: "evil.example:%d",
				wantStatus: 403, wantNoACAO: true, wantNosniff: true, wantNoStore: true,
			},
			{
				name:   "evil Origin on POST /mcp rejected with 403",
				method: http.MethodPost, goPath: "/mcp", blPath: "/mcp", hostFmt: "localhost:%d",
				headers: map[string]string{"Origin": "https://evil.example", "Content-Type": "application/json"},
				goBody:  mcpInitBody, blBody: mcpInitBody,
				wantStatus: 403, wantNoACAO: true, wantNosniff: true, wantNoStore: true, wantVaryOrig: true,
				wantBodySub: "Forbidden: cross-origin MCP request",
			},
			{
				name:   "Sec-Fetch-Site cross-site on POST /mcp rejected with 403",
				method: http.MethodPost, goPath: "/mcp", blPath: "/mcp", hostFmt: "127.0.0.1:%d",
				headers: map[string]string{"Sec-Fetch-Site": "cross-site", "Content-Type": "application/json"},
				goBody:  mcpInitBody, blBody: mcpInitBody,
				wantStatus: 403, wantNoACAO: true, wantNosniff: true, wantNoStore: true, wantVaryOrig: true,
				wantBodySub: "Forbidden: cross-origin MCP request",
			},
			{
				name:   "OPTIONS preflight with allowed *.localhost origin gets 204 + ACAO",
				method: http.MethodOptions, goPath: "/mcp", blPath: "/mcp", hostFmt: "otel.localhost:%d",
				headers: map[string]string{
					"Origin":                        "http://otel.localhost:8000",
					"Access-Control-Request-Method": "POST",
				},
				wantStatus: 204, wantACAO: "http://otel.localhost:8000", wantVaryOrig: true,
			},
			{
				name:   "OPTIONS preflight with evil origin gets 204 without ACAO",
				method: http.MethodOptions, goPath: "/mcp", blPath: "/mcp", hostFmt: "localhost:%d",
				headers: map[string]string{
					"Origin":                        "https://evil.example",
					"Access-Control-Request-Method": "POST",
				},
				wantStatus: 204, wantNoACAO: true, wantVaryOrig: true,
			},
			{
				name:   "OPTIONS preflight with evil Host rejected with 403 before CORS",
				method: http.MethodOptions, goPath: "/mcp", blPath: "/mcp", hostFmt: "evil.example:%d",
				headers: map[string]string{
					"Origin":                        "http://localhost:8000",
					"Access-Control-Request-Method": "POST",
				},
				wantStatus: 403, wantNoACAO: true, wantNosniff: true, wantNoStore: true,
			},
			{
				name:   "allowed *.localhost Host succeeds with ACAO and Vary",
				method: http.MethodPost, goPath: "/rpc", blPath: "/mcp", hostFmt: "otel.localhost:%d",
				headers: map[string]string{
					"Origin":       "http://localhost:3000",
					"Content-Type": "application/json",
					"Accept":       "application/json, text/event-stream",
				},
				goBody: goRPCBody, blBody: mcpInitBody,
				wantStatus: 200, wantACAO: "http://localhost:3000", wantVaryOrig: true,
			},
			{
				name:   "allowed localhost initialize POST /mcp returns 200 with ACAO and Vary",
				method: http.MethodPost, goPath: "/mcp", blPath: "/mcp", hostFmt: "localhost:%d",
				headers: map[string]string{
					"Origin":       "http://localhost:3000",
					"Content-Type": "application/json",
					"Accept":       "application/json, text/event-stream",
				},
				goBody: mcpInitBody, blBody: mcpInitBody,
				wantStatus: 200, wantACAO: "http://localhost:3000", wantVaryOrig: true,
			},
		}

		checkPair := func(t *testing.T, cases []guardCase, goBase string, goPort int, blBase string, blPort int) {
			t.Helper()
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					goHost := tc.hostFmt
					blHost := tc.hostFmt
					if strings.Contains(tc.hostFmt, "%d") {
						goHost = fmt.Sprintf(tc.hostFmt, goPort)
						blHost = fmt.Sprintf(tc.hostFmt, blPort)
					}
					goResp, err := doRawHostRequest(ctx, goBase, tc.method, tc.goPath, goHost, tc.headers, tc.goBody)
					if err != nil {
						t.Fatalf("Go request failed: %v", err)
					}
					blResp, err := doRawHostRequest(ctx, blBase, tc.method, tc.blPath, blHost, tc.headers, tc.blBody)
					if err != nil {
						t.Fatalf("Blood request failed: %v", err)
					}
					if goResp.Status != tc.wantStatus || blResp.Status != tc.wantStatus {
						t.Fatalf("status mismatch: want=%d go=%d (body=%q) blood=%d (body=%q)",
							tc.wantStatus, goResp.Status, goResp.Body, blResp.Status, blResp.Body)
					}
					for label, resp := range map[string]rawHTTPResp{"go": goResp, "blood": blResp} {
						if tc.wantACAO != "" && resp.Header.Get("Access-Control-Allow-Origin") != tc.wantACAO {
							t.Fatalf("%s ACAO mismatch: got %q want %q", label, resp.Header.Get("Access-Control-Allow-Origin"), tc.wantACAO)
						}
						if tc.wantNoACAO && resp.Header.Get("Access-Control-Allow-Origin") != "" {
							t.Fatalf("%s unexpectedly emitted ACAO=%q", label, resp.Header.Get("Access-Control-Allow-Origin"))
						}
						if tc.wantNosniff && resp.Header.Get("X-Content-Type-Options") != "nosniff" {
							t.Fatalf("%s missing X-Content-Type-Options: nosniff (got %q)", label, resp.Header.Get("X-Content-Type-Options"))
						}
						if tc.wantNoStore && resp.Header.Get("Cache-Control") != "no-store" {
							t.Fatalf("%s missing Cache-Control: no-store (got %q)", label, resp.Header.Get("Cache-Control"))
						}
						if tc.wantVaryOrig && !strings.Contains(strings.ToLower(strings.Join(resp.Header.Values("Vary"), ",")), "origin") {
							t.Fatalf("%s missing Vary: Origin (got %v)", label, resp.Header.Values("Vary"))
						}
						if tc.wantBodySub != "" && !strings.Contains(resp.Body, tc.wantBodySub) {
							t.Fatalf("%s body %q missing %q", label, resp.Body, tc.wantBodySub)
						}
						if strings.Contains(strings.ToLower(resp.Header.Get("Access-Control-Expose-Headers")), "mcp-session-id") {
							t.Fatalf("%s must never expose Mcp-Session-Id via CORS", label)
						}
					}
				})
			}
		}

		checkPair(t, loopCases, goLoopBase, goLoopPort, blLoopBase, blLoopPort)

		// 1b. Raw TCP wire-level tests bypassing net/http.Client canonicalization & path cleaning!
		t.Run("Raw_TCP_Duplicate_Headers_Path_Normalization_And_Whitespace_ACRM", func(t *testing.T) {
			goAddr := fmt.Sprintf("127.0.0.1:%d", goLoopPort)
			blAddr := fmt.Sprintf("127.0.0.1:%d", blLoopPort)

			// Duplicate Host headers -> both Go and Blood reject with 400 Bad Request.
			for label, target := range map[string]struct {
				addr string
				port int
			}{"go": {goAddr, goLoopPort}, "blood": {blAddr, blLoopPort}} {
				wire := fmt.Sprintf("GET /mcp HTTP/1.1\r\nHost: localhost:%d\r\nHost: evil.example:%d\r\nConnection: close\r\n\r\n", target.port, target.port)
				resp, err := doRawTCPHTTP(ctx, target.addr, http.MethodGet, wire)
				if err != nil {
					t.Fatalf("%s duplicate Host raw TCP failed: %v", label, err)
				}
				if resp.Status != 400 {
					t.Fatalf("%s duplicate Host expected 400, got %d (body=%q)", label, resp.Status, resp.Body)
				}
			}

			// Duplicate Origin headers (evil first, good second) -> both Go and Blood reject with 403.
			for label, target := range map[string]struct {
				addr string
				port int
			}{"go": {goAddr, goLoopPort}, "blood": {blAddr, blLoopPort}} {
				wire := fmt.Sprintf(
					"POST /mcp HTTP/1.1\r\nHost: localhost:%d\r\nOrigin: https://evil.example\r\nOrigin: http://localhost:3000\r\nContent-Type: application/json\r\nAccept: application/json, text/event-stream\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s",
					target.port, len(mcpInitBody), mcpInitBody,
				)
				resp, err := doRawTCPHTTP(ctx, target.addr, http.MethodPost, wire)
				if err != nil {
					t.Fatalf("%s duplicate Origin (evil first) failed: %v", label, err)
				}
				if resp.Status != 403 {
					t.Fatalf("%s duplicate Origin (evil first) expected 403, got %d (body=%q)", label, resp.Status, resp.Body)
				}
			}

			// Duplicate Origin headers (good first, evil second) -> Go & Blood agree on first-header policy.
			var goDupGood, blDupGood rawHTTPResp
			for label, target := range map[string]struct {
				addr string
				port int
				dst  *rawHTTPResp
			}{"go": {goAddr, goLoopPort, &goDupGood}, "blood": {blAddr, blLoopPort, &blDupGood}} {
				wire := fmt.Sprintf(
					"POST /mcp HTTP/1.1\r\nHost: localhost:%d\r\nOrigin: http://localhost:3000\r\nOrigin: https://evil.example\r\nContent-Type: application/json\r\nAccept: application/json, text/event-stream\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s",
					target.port, len(mcpInitBody), mcpInitBody,
				)
				resp, err := doRawTCPHTTP(ctx, target.addr, http.MethodPost, wire)
				if err != nil {
					t.Fatalf("%s duplicate Origin (good first) failed: %v", label, err)
				}
				*target.dst = resp
			}
			if goDupGood.Status != blDupGood.Status || goDupGood.Header.Get("Access-Control-Allow-Origin") != blDupGood.Header.Get("Access-Control-Allow-Origin") {
				t.Fatalf("duplicate Origin (good first) mismatch: go=(%d,%q) blood=(%d,%q)",
					goDupGood.Status, goDupGood.Header.Get("Access-Control-Allow-Origin"),
					blDupGood.Status, blDupGood.Header.Get("Access-Control-Allow-Origin"))
			}

			// Path normalization bypass probes on GET with evil Origin:
			// percent-encoded /%6dcp, /%2e/mcp, /a/%2e%2e/mcp, double-slash, trailing slash, dot-dot, and query.
			for _, rawPath := range []string{"//mcp", "/%6dcp", "/%2e/mcp", "/a/%2e%2e/mcp", "/mcp/", "/a/../mcp", "/mcp?foo=1"} {
				for label, target := range map[string]struct {
					addr string
					port int
				}{"go": {goAddr, goLoopPort}, "blood": {blAddr, blLoopPort}} {
					wire := fmt.Sprintf(
						"GET %s HTTP/1.1\r\nHost: localhost:%d\r\nOrigin: https://evil.example\r\nConnection: close\r\n\r\n",
						rawPath, target.port,
					)
					resp, err := doRawTCPHTTP(ctx, target.addr, http.MethodGet, wire)
					if err != nil {
						t.Fatalf("%s raw path %q failed: %v", label, rawPath, err)
					}
					if resp.Status != 403 || !strings.Contains(resp.Body, "Forbidden: cross-origin MCP request") {
						t.Fatalf("%s raw path %q expected 403 cross-origin MCP rejection, got %d body=%q", label, rawPath, resp.Status, resp.Body)
					}
					if resp.Header.Get("Access-Control-Allow-Origin") != "" {
						t.Fatalf("%s raw path %q unexpectedly emitted ACAO=%q", label, rawPath, resp.Header.Get("Access-Control-Allow-Origin"))
					}
				}
			}

			// Fragment on wire (/mcp#x): Go parses RequestURI literally as non-/mcp path (never routes to /mcp, no ACAO);
			// Blood's RFC 9112 parser rejects raw '#' in request-target with 400 (and hostguard also strips '#' as defense-in-depth).
			{
				goWire := fmt.Sprintf("GET /mcp#x HTTP/1.1\r\nHost: localhost:%d\r\nOrigin: https://evil.example\r\nConnection: close\r\n\r\n", goLoopPort)
				goResp, err := doRawTCPHTTP(ctx, goAddr, http.MethodGet, goWire)
				if err != nil {
					t.Fatalf("go raw path /mcp#x failed: %v", err)
				}
				if goResp.Header.Get("Access-Control-Allow-Origin") != "" || strings.Contains(goResp.Body, "jsonrpc") {
					t.Fatalf("go raw path /mcp#x leaked MCP or ACAO: status=%d acao=%q body=%q", goResp.Status, goResp.Header.Get("Access-Control-Allow-Origin"), goResp.Body)
				}
				blWire := fmt.Sprintf("GET /mcp#x HTTP/1.1\r\nHost: localhost:%d\r\nOrigin: https://evil.example\r\nConnection: close\r\n\r\n", blLoopPort)
				blResp, err := doRawTCPHTTP(ctx, blAddr, http.MethodGet, blWire)
				if err != nil {
					t.Fatalf("blood raw path /mcp#x failed: %v", err)
				}
				if blResp.Status != 400 && blResp.Status != 403 {
					t.Fatalf("blood raw path /mcp#x expected 400 or 403 rejection, got %d body=%q", blResp.Status, blResp.Body)
				}
				if blResp.Header.Get("Access-Control-Allow-Origin") != "" {
					t.Fatalf("blood raw path /mcp#x unexpectedly emitted ACAO=%q", blResp.Header.Get("Access-Control-Allow-Origin"))
				}
			}

			// Double-encoded /%256dcp decodes once to literal "/%6dcp" (NOT /mcp): neither Go nor Blood
			// may route it to /mcp or emit CORS ACAO (Go serves its SPA fallback without ACAO; Blood returns 404).
			for label, target := range map[string]struct {
				addr string
				port int
			}{"go": {goAddr, goLoopPort}, "blood": {blAddr, blLoopPort}} {
				wire := fmt.Sprintf("GET /%%256dcp HTTP/1.1\r\nHost: localhost:%d\r\nOrigin: https://evil.example\r\nConnection: close\r\n\r\n", target.port)
				resp, err := doRawTCPHTTP(ctx, target.addr, http.MethodGet, wire)
				if err != nil {
					t.Fatalf("%s raw path /%%256dcp failed: %v", label, err)
				}
				if resp.Header.Get("Access-Control-Allow-Origin") != "" || strings.Contains(resp.Body, "jsonrpc") || strings.Contains(resp.Body, "cross-origin MCP") {
					t.Fatalf("%s raw path /%%256dcp unexpectedly hit MCP or emitted ACAO: status=%d acao=%q body=%q",
						label, resp.Status, resp.Header.Get("Access-Control-Allow-Origin"), resp.Body)
				}
			}

			// Malformed percent-encodings (/%ZZ, /%6dcp%2) must never succeed with 200 or emit CORS ACAO.
			for _, rawPath := range []string{"/%ZZ", "/%6dcp%2"} {
				for label, target := range map[string]struct {
					addr string
					port int
				}{"go": {goAddr, goLoopPort}, "blood": {blAddr, blLoopPort}} {
					wire := fmt.Sprintf(
						"GET %s HTTP/1.1\r\nHost: localhost:%d\r\nOrigin: https://evil.example\r\nConnection: close\r\n\r\n",
						rawPath, target.port,
					)
					resp, err := doRawTCPHTTP(ctx, target.addr, http.MethodGet, wire)
					if err != nil {
						t.Fatalf("%s raw path %q failed: %v", label, rawPath, err)
					}
					if resp.Status == 200 {
						t.Fatalf("%s raw path %q unexpectedly succeeded with 200 (body=%q)", label, rawPath, resp.Body)
					}
					if resp.Header.Get("Access-Control-Allow-Origin") != "" {
						t.Fatalf("%s raw path %q unexpectedly emitted ACAO=%q", label, rawPath, resp.Header.Get("Access-Control-Allow-Origin"))
					}
				}
			}

			// Whitespace Access-Control-Request-Method on OPTIONS /mcp with evil Origin MUST NOT bypass origin guard!
			for label, target := range map[string]struct {
				addr string
				port int
			}{"go": {goAddr, goLoopPort}, "blood": {blAddr, blLoopPort}} {
				wire := fmt.Sprintf(
					"OPTIONS /mcp HTTP/1.1\r\nHost: localhost:%d\r\nOrigin: https://evil.example\r\nAccess-Control-Request-Method:    \r\nConnection: close\r\n\r\n",
					target.port,
				)
				resp, err := doRawTCPHTTP(ctx, target.addr, http.MethodOptions, wire)
				if err != nil {
					t.Fatalf("%s whitespace ACRM failed: %v", label, err)
				}
				if resp.Status != 403 || !strings.Contains(resp.Body, "Forbidden: cross-origin MCP request") {
					t.Fatalf("%s whitespace ACRM bypassed origin guard: status=%d body=%q", label, resp.Status, resp.Body)
				}
			}

			// Cross-origin POST /v1/traces on Blood and POST /rpc on Go both reject with 403!
			blTracesWire := fmt.Sprintf(
				"POST /v1/traces HTTP/1.1\r\nHost: localhost:%d\r\nOrigin: https://evil.example\r\nContent-Type: application/json\r\nContent-Length: 2\r\nConnection: close\r\n\r\n{}",
				blLoopPort,
			)
			blTracesResp, err := doRawTCPHTTP(ctx, blAddr, http.MethodPost, blTracesWire)
			if err != nil {
				t.Fatalf("blood cross-origin POST /v1/traces failed: %v", err)
			}
			if blTracesResp.Status != 403 || !strings.Contains(blTracesResp.Body, "Forbidden: cross-origin request") || blTracesResp.Header.Get("Access-Control-Allow-Origin") != "" {
				t.Fatalf("blood cross-origin POST /v1/traces mismatch: status=%d acao=%q body=%q",
					blTracesResp.Status, blTracesResp.Header.Get("Access-Control-Allow-Origin"), blTracesResp.Body)
			}
			goRPCWire := fmt.Sprintf(
				"POST /rpc HTTP/1.1\r\nHost: localhost:%d\r\nOrigin: https://evil.example\r\nContent-Type: application/json\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s",
				goLoopPort, len(goRPCBody), goRPCBody,
			)
			goRPCResp, err := doRawTCPHTTP(ctx, goAddr, http.MethodPost, goRPCWire)
			if err != nil {
				t.Fatalf("go cross-origin POST /rpc failed: %v", err)
			}
			if goRPCResp.Status != 403 || !strings.Contains(goRPCResp.Body, "Forbidden: cross-origin request") {
				t.Fatalf("go cross-origin POST /rpc mismatch: status=%d body=%q", goRPCResp.Status, goRPCResp.Body)
			}
		})

		// 2. Wildcard bind (0.0.0.0) + repeatable & comma-separated --allowed-host on both Go and Blood!
		allowedArgs := []string{"otel.internal,.ts.net", "192.168.1.50"}
		goWildBase, _, goWildPort, stopGoWild, err := startGoViewer(ctx, goBin, filepath.Join(tmpDir, "go-wild.duckdb"), "0.0.0.0", allowedArgs)
		if err != nil {
			t.Fatalf("startGoViewer wildcard: %v", err)
		}
		defer stopGoWild()

		blWildBase, blWildPort, stopBlWild, err := startBloodServer(ctx, bloodBin, filepath.Join(tmpDir, "bl-wild.duckdb"), ddlDir, "0.0.0.0:0", allowedArgs)
		if err != nil {
			t.Fatalf("startBloodServer wildcard: %v", err)
		}
		defer stopBlWild()

		wildCases := []guardCase{
			{
				name:   "wildcard bind allows direct non-unspecified IP literal Host",
				method: http.MethodPost, goPath: "/rpc", blPath: "/mcp", hostFmt: "10.244.0.15:%d",
				headers: map[string]string{
					"Content-Type": "application/json",
					"Accept":       "application/json, text/event-stream",
				},
				goBody: goRPCBody, blBody: mcpInitBody,
				wantStatus: 200, wantVaryOrig: true,
			},
			{
				name:   "wildcard bind rejects unspecified 0.0.0.0 Host",
				method: http.MethodPost, goPath: "/rpc", blPath: "/mcp", hostFmt: "0.0.0.0:%d",
				headers: map[string]string{"Content-Type": "application/json"},
				goBody:  `{}`, blBody: `{}`,
				wantStatus: 403, wantNoACAO: true, wantNosniff: true, wantNoStore: true,
			},
			{
				name:   "allowed-host exact + TLS reverse-proxy Origin allowed with ACAO",
				method: http.MethodPost, goPath: "/rpc", blPath: "/mcp", hostFmt: "otel.internal",
				headers: map[string]string{
					"Origin":       "https://otel.internal",
					"Content-Type": "application/json",
					"Accept":       "application/json, text/event-stream",
				},
				goBody: goRPCBody, blBody: mcpInitBody,
				wantStatus: 200, wantACAO: "https://otel.internal", wantVaryOrig: true,
			},
			{
				name:   "allowed-host suffix .ts.net preflight allowed",
				method: http.MethodOptions, goPath: "/mcp", blPath: "/mcp", hostFmt: "viewer.tail123.ts.net:%d",
				headers: map[string]string{
					"Origin":                        "https://viewer.tail123.ts.net",
					"Access-Control-Request-Method": "POST",
				},
				wantStatus: 204, wantACAO: "https://viewer.tail123.ts.net", wantVaryOrig: true,
			},
			{
				name:   "allowed-host repeatable IP entry 192.168.1.50 allowed",
				method: http.MethodPost, goPath: "/rpc", blPath: "/mcp", hostFmt: "192.168.1.50:%d",
				headers: map[string]string{
					"Origin":       "http://192.168.1.50:8000",
					"Content-Type": "application/json",
					"Accept":       "application/json, text/event-stream",
				},
				goBody: goRPCBody, blBody: mcpInitBody,
				wantStatus: 200, wantACAO: "http://192.168.1.50:8000", wantVaryOrig: true,
			},
			{
				name:   "unlisted domain still rejected under wildcard + allowed-host",
				method: http.MethodPost, goPath: "/rpc", blPath: "/mcp", hostFmt: "evil.internal:%d",
				headers: map[string]string{"Content-Type": "application/json"},
				goBody:  `{}`, blBody: `{}`,
				wantStatus: 403, wantNoACAO: true, wantNosniff: true, wantNoStore: true,
			},
		}
		checkPair(t, wildCases, goWildBase, goWildPort, blWildBase, blWildPort)
	})

	t.Run("MCP_All7Blocks_StructuredJSON_CompanionTools_Concurrent_And_OutOfRepoCWD_Parity", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		tmpDir := t.TempDir()
		outsideCWD := t.TempDir()

		goDB := filepath.Join(tmpDir, "go-mcp.duckdb")
		blDB := filepath.Join(tmpDir, "bl-mcp.duckdb")

		// Pre-initialize schemas on both DBs, seed OTLP data across 2 timestamps and 2 services,
		// then seed identical eval rows into both DBs before running full differential verification.
		trace1ID := "0102030405060708090a0b0c0d0e0f10"
		trace2ID := "1112131415161718191a1b1c1d1e1f20"
		nowNs := uint64(time.Now().UnixNano())
		// Space the two telemetry waves 10 minutes apart so overview_bubble produces multiple buckets!
		t1Start := nowNs - 600_000_000_000
		t1End := t1Start + 200_000_000
		t2Start := nowNs - 200_000_000
		t2End := nowNs

		seedReqs := []otlpRequest{
			{
				Signal: "traces", Name: "seed-traces-multi-service-multi-bucket", ContentType: "application/json",
				Body: []byte(fmt.Sprintf(`{"resourceSpans":[
					{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"gateway-api"}}]},"scopeSpans":[{"spans":[
						{"traceId":"%s","spanId":"1111111111111111","name":"POST /checkout","kind":2,"startTimeUnixNano":"%d","endTimeUnixNano":"%d","status":{"code":1}},
						{"traceId":"%s","spanId":"3333333333333333","name":"GET /health","kind":2,"startTimeUnixNano":"%d","endTimeUnixNano":"%d","status":{"code":1}}
					]}]},
					{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout-api"}}]},"scopeSpans":[{"spans":[
						{"traceId":"%s","spanId":"2222222222222222","parentSpanId":"1111111111111111","name":"db.query","kind":3,"startTimeUnixNano":"%d","endTimeUnixNano":"%d","status":{"code":2,"message":"timeout"}}
					]}]}
				]}`,
					trace1ID, t1Start, t1End,
					trace2ID, t2Start, t2End,
					trace1ID, t1Start+20_000_000, t1End-30_000_000)),
			},
			{
				Signal: "logs", Name: "seed-logs-multi-bucket", ContentType: "application/json",
				Body: []byte(fmt.Sprintf(`{"resourceLogs":[
					{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout-api"}}]},"scopeLogs":[{"logRecords":[
						{"timeUnixNano":"%d","severityNumber":17,"severityText":"ERROR","body":{"stringValue":"payment timeout"},"traceId":"%s","spanId":"2222222222222222"}
					]}]},
					{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"gateway-api"}}]},"scopeLogs":[{"logRecords":[
						{"timeUnixNano":"%d","severityNumber":9,"severityText":"INFO","body":{"stringValue":"health ok"},"traceId":"%s","spanId":"3333333333333333"}
					]}]}
				]}`,
					t1Start+50_000_000, trace1ID,
					t2Start+10_000_000, trace2ID)),
			},
			{
				Signal: "metrics", Name: "seed-metrics-multi-bucket", ContentType: "application/json",
				Body: []byte(fmt.Sprintf(`{"resourceMetrics":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout-api"}}]},"scopeMetrics":[{"metrics":[
					{"name":"http.checkout.duration","unit":"ms","histogram":{"aggregationTemporality":1,"dataPoints":[
						{"timeUnixNano":"%d","count":"5","sum":250,"bucketCounts":["1","3","1"],"explicitBounds":[50,100]},
						{"timeUnixNano":"%d","count":"3","sum":180,"bucketCounts":["0","2","1"],"explicitBounds":[50,100]}
					]}},
					{"name":"http.checkout.requests","unit":"1","sum":{"aggregationTemporality":1,"isMonotonic":true,"dataPoints":[
						{"attributes":[{"key":"route","value":{"stringValue":"/pay"}}],"timeUnixNano":"%d","asInt":"10"},
						{"attributes":[{"key":"route","value":{"stringValue":"/pay"}}],"timeUnixNano":"%d","asInt":"20"},
						{"attributes":[{"key":"route","value":{"stringValue":"/refund"}}],"timeUnixNano":"%d","asInt":"5"},
						{"attributes":[{"key":"route","value":{"stringValue":"/refund"}}],"timeUnixNano":"%d","asInt":"15"}
					]}}
				]}]}]}`,
					t1Start+100_000_000, t2End,
					t1Start+100_000_000, t2End,
					t1Start+100_000_000, t2End)),
			},
		}

		// Phase 1: Start both servers, ingest identical OTLP payloads, wait for flush, then stop cleanly so we can seed eval tables.
		{
			goBase1, goOTLP1, _, stopGo1, err := startGoViewer(ctx, goBin, goDB, "127.0.0.1", nil)
			if err != nil {
				t.Fatalf("startGoViewer phase1: %v", err)
			}
			blBase1, _, stopBl1, err := startBloodServerOpts(ctx, bloodBin, blDB, ddlDir, "127.0.0.1:0", nil, outsideCWD)
			if err != nil {
				stopGo1()
				t.Fatalf("startBloodServer phase1: %v", err)
			}
			httpClient := newPooledHTTPClient(2)
			if err := sendOTLPRequests(ctx, httpClient, goOTLP1, "go", seedReqs, 1); err != nil {
				httpClient.CloseIdleConnections()
				stopGo1()
				stopBl1()
				t.Fatalf("seed go OTLP: %v", err)
			}
			if err := sendOTLPRequests(ctx, httpClient, blBase1, "blood", seedReqs, 1); err != nil {
				httpClient.CloseIdleConnections()
				stopGo1()
				stopBl1()
				t.Fatalf("seed blood OTLP: %v", err)
			}
			httpClient.CloseIdleConnections()

			// Wait until Go collector batch processors commit all 3 spans, 2 logs, and 1 metric.
			goPoll := newMCPHTTPClient(goBase1)
			if _, _, err := goPoll.call(ctx, "initialize", map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "p", "version": "1"}}); err != nil {
				stopGo1()
				stopBl1()
				t.Fatalf("go poll init: %v", err)
			}
			_ = goPoll.notifyInitialized(ctx)
			deadline := time.Now().Add(8 * time.Second)
			for {
				env, _, err := goPoll.call(ctx, "tools/call", map[string]any{
					"name":      "query_telemetry",
					"arguments": map[string]any{"sql": "select (select count(*) from spans)::varchar || ':' || (select count(*) from logs)::varchar || ':' || (select count(*) from metric_points)::varchar"},
				})
				if err == nil && env.Error == nil && strings.Contains(string(env.Result), "3:2:6") {
					break
				}
				if time.Now().After(deadline) {
					stopGo1()
					stopBl1()
					t.Fatalf("timed out waiting for Go OTLP flush (last=%s)", string(env.Result))
				}
				time.Sleep(50 * time.Millisecond)
			}
			stopGo1()
			stopBl1()
		}

		// Phase 2: Seed identical eval rows into both DuckDB files.
		evalBaseNs := nowNs - 90_000_000_000
		evIDs := seedEvalFixtureRows(t, goDB, evalBaseNs)
		seedEvalFixtureRows(t, blDB, evalBaseNs)
		run1ID := evIDs.Run1ID
		run2ID := evIDs.Run2ID
		step1ID := evIDs.Step1ID

		// Phase 3: Launch Go and Blood (Blood launched from temp CWD outside repo root!) against the fully seeded DBs.
		goBase, _, _, stopGo, err := startGoViewer(ctx, goBin, goDB, "127.0.0.1", nil)
		if err != nil {
			t.Fatalf("startGoViewer phase3: %v", err)
		}
		defer stopGo()

		blBase, _, stopBl, err := startBloodServerOpts(ctx, bloodBin, blDB, ddlDir, "127.0.0.1:0", nil, outsideCWD)
		if err != nil {
			t.Fatalf("startBloodServer phase3 (outside CWD): %v", err)
		}
		defer stopBl()

		// 1. Headless clients on both Go and Blood hide all UI-only tools and UI-only resources.
		headlessInit := map[string]any{
			"protocolVersion": "2025-03-26",
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]any{"name": "headless-oracle", "version": "1.0"},
		}
		sharedUIOnlyTools := map[string]bool{
			"draw_telemetry":    true,
			"inspect_span":      true,
			"inspect_eval_case": true,
			"inspect_eval_step": true,
		}
		for label, base := range map[string]string{"go": goBase, "blood": blBase} {
			mc := newMCPHTTPClient(base)
			env, st, err := mc.call(ctx, "initialize", headlessInit)
			if err != nil || st != 200 || env.Error != nil {
				t.Fatalf("%s headless initialize failed: status=%d err=%v rpcErr=%v", label, st, err, env.Error)
			}
			if err := mc.notifyInitialized(ctx); err != nil {
				t.Fatalf("%s headless initialized notif failed: %v", label, err)
			}
			toolsEnv, _, err := mc.call(ctx, "tools/list", map[string]any{})
			if err != nil || toolsEnv.Error != nil {
				t.Fatalf("%s headless tools/list failed: %v / %v", label, err, toolsEnv.Error)
			}
			var tList struct {
				Tools []struct {
					Name string `json:"name"`
				} `json:"tools"`
			}
			if err := json.Unmarshal(toolsEnv.Result, &tList); err != nil {
				t.Fatalf("%s unmarshal tools/list: %v", label, err)
			}
			for _, tool := range tList.Tools {
				if sharedUIOnlyTools[tool.Name] || tool.Name == "fetch_arrow_frame" {
					t.Fatalf("%s headless tools/list unexpectedly exposed UI-only tool %q", label, tool.Name)
				}
			}

			resEnv, _, err := mc.call(ctx, "resources/list", map[string]any{})
			if err != nil || resEnv.Error != nil {
				t.Fatalf("%s headless resources/list failed: %v / %v", label, err, resEnv.Error)
			}
			var rList struct {
				Resources []struct {
					URI string `json:"uri"`
				} `json:"resources"`
			}
			if err := json.Unmarshal(resEnv.Result, &rList); err != nil {
				t.Fatalf("%s unmarshal resources/list: %v", label, err)
			}
			if len(rList.Resources) != 1 || rList.Resources[0].URI != "otel://guide" {
				t.Fatalf("%s headless resources/list mismatch: got %+v, want only otel://guide", label, rList.Resources)
			}

			for toolName := range sharedUIOnlyTools {
				callEnv, _, err := mc.call(ctx, "tools/call", map[string]any{"name": toolName, "arguments": map[string]any{}})
				if err != nil || callEnv.Error != nil {
					t.Fatalf("%s headless %s rpc error: %v / %v", label, toolName, err, callEnv.Error)
				}
				var callRes struct {
					IsError bool `json:"isError"`
					Content []struct {
						Text string `json:"text"`
					} `json:"content"`
				}
				if err := json.Unmarshal(callEnv.Result, &callRes); err != nil {
					t.Fatalf("%s unmarshal headless %s: %v", label, toolName, err)
				}
				if !callRes.IsError || len(callRes.Content) == 0 || !strings.Contains(callRes.Content[0].Text, "io.modelcontextprotocol/ui") {
					t.Fatalf("%s headless %s did not fail with UI requirement: %+v", label, toolName, callRes)
				}
			}

			readUIEnv, _, err := mc.call(ctx, "resources/read", map[string]any{"uri": "ui://otel-desktop-viewer/canvas.html"})
			if err != nil {
				t.Fatalf("%s headless resources/read transport err: %v", label, err)
			}
			if readUIEnv.Error == nil || !strings.Contains(readUIEnv.Error.Message, "io.modelcontextprotocol/ui") {
				t.Fatalf("%s headless resources/read canvas.html expected UI error, got %+v", label, readUIEnv)
			}
		}

		// 2. UI-capable sessions on Go and Blood: compare all 4 shared UI tools (inputSchema, _meta, annotations),
		// verify Blood does not expose legacy fetch_arrow_frame, and verify resources/list + byte-exact resources/read!
		uiInit := map[string]any{
			"protocolVersion": "2025-03-26",
			"capabilities": map[string]any{
				"extensions": map[string]any{
					"io.modelcontextprotocol/ui": map[string]any{
						"mimeTypes": []string{"text/html;profile=mcp-app"},
					},
				},
			},
			"clientInfo": map[string]any{"name": "ui-oracle", "version": "1.0"},
		}

		goMC := newMCPHTTPClient(goBase)
		blMC := newMCPHTTPClient(blBase)
		for label, mc := range map[string]*mcpHTTPClient{"go": goMC, "blood": blMC} {
			env, st, err := mc.call(ctx, "initialize", uiInit)
			if err != nil || st != 200 || env.Error != nil {
				t.Fatalf("%s UI initialize failed: status=%d err=%v rpcErr=%v", label, st, err, env.Error)
			}
			if err := mc.notifyInitialized(ctx); err != nil {
				t.Fatalf("%s UI initialized notif failed: %v", label, err)
			}
		}

		extractToolsByName := func(t *testing.T, label string, mc *mcpHTTPClient) map[string]map[string]any {
			t.Helper()
			env, _, err := mc.call(ctx, "tools/list", map[string]any{})
			if err != nil || env.Error != nil {
				t.Fatalf("%s UI tools/list failed: %v / %v", label, err, env.Error)
			}
			var parsed struct {
				Tools []map[string]any `json:"tools"`
			}
			if err := json.Unmarshal(env.Result, &parsed); err != nil {
				t.Fatalf("%s unmarshal UI tools/list: %v", label, err)
			}
			out := make(map[string]map[string]any, len(parsed.Tools))
			for _, tool := range parsed.Tools {
				out[fmt.Sprint(tool["name"])] = tool
			}
			return out
		}
		goTools := extractToolsByName(t, "go", goMC)
		blTools := extractToolsByName(t, "blood", blMC)
		if _, hasLegacy := blTools["fetch_arrow_frame"]; hasLegacy {
			t.Fatalf("blood UI tools/list must not advertise removed fetch_arrow_frame tool")
		}
		for name := range sharedUIOnlyTools {
			gt, okG := goTools[name]
			bt, okB := blTools[name]
			if !okG || !okB {
				t.Fatalf("UI tools/list missing %q: go=%v blood=%v", name, okG, okB)
			}
			if !reflect.DeepEqual(gt["inputSchema"], bt["inputSchema"]) {
				t.Fatalf("%s inputSchema drift:\ngo:    %#v\nblood: %#v", name, gt["inputSchema"], bt["inputSchema"])
			}
			if !reflect.DeepEqual(gt["_meta"], bt["_meta"]) {
				t.Fatalf("%s _meta drift:\ngo:    %#v\nblood: %#v", name, gt["_meta"], bt["_meta"])
			}
			if !reflect.DeepEqual(gt["annotations"], bt["annotations"]) {
				t.Fatalf("%s annotations drift:\ngo:    %#v\nblood: %#v", name, gt["annotations"], bt["annotations"])
			}
		}

		// Compare resources/list and byte-for-byte resources/read across all 3 URIs!
		readResList := func(t *testing.T, label string, mc *mcpHTTPClient) map[string]map[string]any {
			t.Helper()
			env, _, err := mc.call(ctx, "resources/list", map[string]any{})
			if err != nil || env.Error != nil {
				t.Fatalf("%s UI resources/list failed: %v / %v", label, err, env.Error)
			}
			var parsed struct {
				Resources []map[string]any `json:"resources"`
			}
			if err := json.Unmarshal(env.Result, &parsed); err != nil {
				t.Fatalf("%s unmarshal resources/list: %v", label, err)
			}
			byURI := make(map[string]map[string]any, len(parsed.Resources))
			for _, r := range parsed.Resources {
				byURI[fmt.Sprint(r["uri"])] = r
			}
			return byURI
		}
		goResList := readResList(t, "go", goMC)
		blResList := readResList(t, "blood", blMC)
		if !reflect.DeepEqual(goResList, blResList) {
			t.Fatalf("resources/list drift:\ngo:    %#v\nblood: %#v", goResList, blResList)
		}

		readResContent := func(t *testing.T, label string, mc *mcpHTTPClient, uri string) (string, string) {
			t.Helper()
			env, _, err := mc.call(ctx, "resources/read", map[string]any{"uri": uri})
			if err != nil || env.Error != nil {
				t.Fatalf("%s resources/read %s failed: %v / %v", label, uri, err, env.Error)
			}
			var parsed struct {
				Contents []struct {
					URI      string `json:"uri"`
					MIMEType string `json:"mimeType"`
					Text     string `json:"text"`
				} `json:"contents"`
			}
			if err := json.Unmarshal(env.Result, &parsed); err != nil || len(parsed.Contents) != 1 {
				t.Fatalf("%s unmarshal resources/read %s: %v", label, uri, err)
			}
			return parsed.Contents[0].MIMEType, parsed.Contents[0].Text
		}
		var expectedAppHTML string
		for _, uri := range []string{"ui://otel-desktop-viewer/canvas.html", "otel://guide", "otel://ir-guide"} {
			goMime, goText := readResContent(t, "go", goMC, uri)
			blMime, blText := readResContent(t, "blood", blMC, uri)
			if goMime != blMime {
				t.Fatalf("resources/read %s mimeType mismatch: go=%q blood=%q", uri, goMime, blMime)
			}
			if goText != blText {
				t.Fatalf("resources/read %s content mismatch: go=%d bytes blood=%d bytes", uri, len(goText), len(blText))
			}
			if uri == "ui://otel-desktop-viewer/canvas.html" {
				expectedAppHTML = goText
			}
		}

		// Lookup metric UUIDs on both Go and Blood.
		lookupMetricUUIDByName := func(t *testing.T, label string, mc *mcpHTTPClient, name string) string {
			t.Helper()
			env, _, err := mc.call(ctx, "tools/call", map[string]any{
				"name":      "query_telemetry",
				"arguments": map[string]any{"sql": fmt.Sprintf("select id::varchar from metrics where name = '%s' limit 1", name)},
			})
			if err != nil || env.Error != nil {
				t.Fatalf("%s lookup metric %s UUID failed: %v / %v", label, name, err, env.Error)
			}
			if m := uuidRegexp.FindString(string(env.Result)); m != "" {
				return m
			}
			t.Fatalf("%s could not find metric %s UUID in %s", label, name, string(env.Result))
			return ""
		}
		goMetricID := lookupMetricUUIDByName(t, "go", goMC, "http.checkout.duration")
		blMetricID := lookupMetricUUIDByName(t, "blood", blMC, "http.checkout.duration")
		goScalarMetricID := lookupMetricUUIDByName(t, "go", goMC, "http.checkout.requests")
		blScalarMetricID := lookupMetricUUIDByName(t, "blood", blMC, "http.checkout.requests")

		// 3. Differentially test ALL 7 draw_telemetry block kinds (plus a missing trace = 8 blocks max!):
		// verify Go-vs-Blood exact block metadata, summaries, fallback text, overview_bubble & service_map parity,
		// and Blood's clean structured JSON payloads ("encoding": "json") across all blocks and companion tools!
		makeFull7BlockSpec := func(metricID string) map[string]any {
			return map[string]any{
				"version": 1,
				"title":   "Full 7-block parity investigation",
				"mode":    "tabs",
				"blocks": []any{
					map[string]any{
						"kind":  "trace_waterfall",
						"title": "Checkout trace",
						"note":  "DB timeout in child span",
						"ref":   map[string]any{"traceId": trace1ID, "includeLogs": true},
						"overlay": map[string]any{
							"focusSpanId":      "1111111111111111",
							"highlightSpanIds": []string{"2222222222222222"},
							"fields":           []string{"db.system"},
						},
					},
					map[string]any{
						"kind":    "metric_chart",
						"title":   "Checkout latency",
						"ref":     map[string]any{"metricRef": metricID},
						"overlay": map[string]any{"view": "heatmap"},
					},
					map[string]any{
						"kind":  "overview_bubble",
						"title": "Home overview",
						"ref":   map[string]any{"signal": "home"},
					},
					map[string]any{
						"kind":  "service_map",
						"title": "Service topology",
						"ref":   map[string]any{},
					},
					map[string]any{
						"kind":    "eval_pareto",
						"title":   "Eval Pareto",
						"ref":     map[string]any{"datasets": []string{"orca-bench"}, "limit": 50},
						"overlay": map[string]any{"yMetric": "passPowK", "xMetric": "cost", "baseRunId": run1ID},
					},
					map[string]any{
						"kind":    "eval_run_tree",
						"title":   "Eval Run Diff",
						"ref":     map[string]any{"baseRunId": run1ID, "compareRunIds": []string{run2ID}},
						"overlay": map[string]any{"focusCaseId": "case-shared"},
					},
					map[string]any{
						"kind":    "eval_step_chart",
						"title":   "Eval Step Chart",
						"ref":     map[string]any{"runIds": []string{run1ID, run2ID}, "caseId": "case-shared"},
						"overlay": map[string]any{"metric": "tokens", "activeStepIndex": 0},
					},
					map[string]any{
						"kind":  "trace_waterfall",
						"title": "Missing trace",
						"ref":   map[string]any{"traceId": "00000000000000000000000000000099"},
					},
				},
			}
		}

		type bloodSpanJSON struct {
			SpanID        string `json:"spanId"`
			Name          string `json:"name"`
			ServiceName   string `json:"serviceName"`
			Depth         uint32 `json:"depth"`
			Status        string `json:"status"`
			StatusMessage string `json:"statusMessage"`
		}
		type bloodLogJSON struct {
			ServiceName    string `json:"serviceName"`
			SeverityText   string `json:"severityText"`
			SeverityNumber uint64 `json:"severityNumber"`
			SpanID         string `json:"spanId"`
			BodyText       string `json:"bodyText"`
		}
		type bloodEvalRunJSON struct {
			RunID             string   `json:"runId"`
			Evaluation        string   `json:"evaluation"`
			Name              string   `json:"name"`
			Model             string   `json:"model"`
			Agent             string   `json:"agent"`
			CaseCount         uint64   `json:"caseCount"`
			ResultCount       uint64   `json:"resultCount"`
			RepeatCount       *uint64  `json:"repeatCount"`
			RepeatScope       string   `json:"repeatScope"`
			PassedCount       uint64   `json:"passedCount"`
			FailedCount       uint64   `json:"failedCount"`
			ErrorCount        uint64   `json:"errorCount"`
			HasPassRule       *bool    `json:"hasPassRule"`
			HasError          *bool    `json:"hasError"`
			PassRate          *float64 `json:"passRate"`
			PassAt1           *float64 `json:"passAt1"`
			PassPowK          *float64 `json:"passPowK"`
			PassAtK           *float64 `json:"passAtK"`
			PrimaryMetricName *string  `json:"primaryMetricName"`
			ToolCallCount     uint64   `json:"toolCallCount"`
			HasToolError      bool     `json:"hasToolError"`
		}
		type bloodEvalStepJSON struct {
			StepID       string   `json:"stepId"`
			SourceStepID string   `json:"sourceStepId"`
			RunID        string   `json:"runId"`
			ResultID     string   `json:"resultId"`
			CaseID       string   `json:"caseId"`
			Kind         string   `json:"kind"`
			Name         string   `json:"name"`
			Status       string   `json:"status"`
			TotalTokens  *uint64  `json:"totalTokens"`
			Cost         *float64 `json:"cost"`
			Input        any      `json:"input"`
			Output       any      `json:"output"`
		}
		type bloodEvalDetailJSON struct {
			Runs  []bloodEvalRunJSON `json:"runs"`
			Items []struct {
				RunID          string `json:"runId"`
				ResultID       string `json:"resultId"`
				SourceResultID string `json:"sourceResultId"`
				RepeatIndex    *int64 `json:"repeatIndex"`
				CaseID         string `json:"caseId"`
				SourceCaseID   string `json:"sourceCaseId"`
				Status         string `json:"status"`
			} `json:"items"`
			Steps []bloodEvalStepJSON `json:"steps"`
		}

		type drawParsed struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			StructuredContent struct {
				Version int    `json:"version"`
				Title   string `json:"title"`
				Mode    string `json:"mode"`
				Blocks  []struct {
					ID             string `json:"id"`
					Kind           string `json:"kind"`
					Status         string `json:"status"`
					Summary        string `json:"summary"`
					TraceWaterfall *struct {
						TraceID    string `json:"traceId"`
						SpanCount  int64  `json:"spanCount"`
						LogCount   int64  `json:"logCount"`
						DurationNs string `json:"durationNs"`
						Encoding   string `json:"encoding"`
						Trace      *struct {
							TraceID string          `json:"traceId"`
							Spans   []bloodSpanJSON `json:"spans"`
						} `json:"trace"`
						Logs []bloodLogJSON `json:"logs"`
					} `json:"traceWaterfall"`
					MetricChart *struct {
						Name                   string `json:"name"`
						Unit                   string `json:"unit"`
						MetricType             string `json:"metricType"`
						AggregationTemporality string `json:"aggregationTemporality"`
						IsMonotonic            *bool  `json:"isMonotonic"`
						ServiceName            string `json:"serviceName"`
						SeriesCount            int    `json:"seriesCount"`
						VisibleSeriesCount     int    `json:"visibleSeriesCount"`
						DatapointCount         int64  `json:"datapointCount"`
						Encoding               string `json:"encoding"`
						Metric                 *struct {
							Name       string `json:"name"`
							MetricType string `json:"metricType"`
							Series     []struct {
								DatapointCount uint64   `json:"datapointCount"`
								HistogramCount string   `json:"histogramCount"`
								HistogramSum   *float64 `json:"histogramSum"`
								Quantiles      []struct {
									Q     float64  `json:"q"`
									Value *float64 `json:"value"`
								} `json:"quantiles"`
								ScalarView *struct {
									BucketCount uint64 `json:"bucketCount"`
								} `json:"scalarView"`
							} `json:"series"`
						} `json:"metric"`
					} `json:"metricChart"`
					OverviewBubble *struct {
						Signal      string `json:"signal"`
						BucketCount int    `json:"bucketCount"`
						Overview    struct {
							StartTime     *string           `json:"startTime"`
							EndTime       *string           `json:"endTime"`
							BucketWidthNs *string           `json:"bucketWidthNs"`
							Buckets       []json.RawMessage `json:"buckets"`
						} `json:"overview"`
					} `json:"overviewBubble"`
					ServiceMap *struct {
						Services []struct {
							ServiceName    string  `json:"serviceName"`
							TraceCount     uint64  `json:"traceCount"`
							SpanCount      uint64  `json:"spanCount"`
							ErrorSpanCount uint64  `json:"errorSpanCount"`
							LogCount       uint64  `json:"logCount"`
							ErrorLogCount  uint64  `json:"errorLogCount"`
							MetricCount    uint64  `json:"metricCount"`
							DataPointCount uint64  `json:"dataPointCount"`
							LastSeen       *string `json:"lastSeen"`
						} `json:"services"`
						Connections []struct {
							Source struct {
								ServiceName string `json:"serviceName"`
							} `json:"source"`
							Target struct {
								ServiceName string `json:"serviceName"`
							} `json:"target"`
							SpanCount      uint64 `json:"spanCount"`
							TraceCount     uint64 `json:"traceCount"`
							ErrorSpanCount uint64 `json:"errorSpanCount"`
						} `json:"connections"`
						TotalServices int `json:"totalServices"`
					} `json:"serviceMap"`
					EvalPareto *struct {
						RunCount int64              `json:"runCount"`
						Encoding string             `json:"encoding"`
						Runs     []bloodEvalRunJSON `json:"runs"`
					} `json:"evalPareto"`
					EvalRunTree *struct {
						BaseRunID     string   `json:"baseRunId"`
						CompareRunIDs []string `json:"compareRunIds"`
						Encoding      string   `json:"encoding"`
						Runs          []struct {
							RunID  string              `json:"runId"`
							Detail bloodEvalDetailJSON `json:"detail"`
						} `json:"runs"`
					} `json:"evalRunTree"`
					EvalStepChart *struct {
						RunIDs     []string             `json:"runIds"`
						CaseID     string               `json:"caseId"`
						Encoding   string               `json:"encoding"`
						CaseDetail *bloodEvalDetailJSON `json:"caseDetail"`
					} `json:"evalStepChart"`
				} `json:"blocks"`
			} `json:"structuredContent"`
		}

		callDraw := func(t *testing.T, label string, mc *mcpHTTPClient, spec map[string]any) drawParsed {
			t.Helper()
			env, _, err := mc.call(ctx, "tools/call", map[string]any{"name": "draw_telemetry", "arguments": spec})
			if err != nil || env.Error != nil {
				t.Fatalf("%s draw_telemetry rpc failed: %v / %v", label, err, env.Error)
			}
			var out drawParsed
			if err := json.Unmarshal(env.Result, &out); err != nil {
				t.Fatalf("%s unmarshal draw_telemetry: %v (raw=%s)", label, err, string(env.Result))
			}
			return out
		}

		goDraw := callDraw(t, "go", goMC, makeFull7BlockSpec(goMetricID))
		blDraw := callDraw(t, "blood", blMC, makeFull7BlockSpec(blMetricID))
		if goDraw.IsError || blDraw.IsError {
			t.Fatalf("7-block draw_telemetry failed: go=%+v blood=%+v", goDraw, blDraw)
		}
		if len(goDraw.StructuredContent.Blocks) != 8 || len(blDraw.StructuredContent.Blocks) != 8 {
			t.Fatalf("block count mismatch: go=%d blood=%d", len(goDraw.StructuredContent.Blocks), len(blDraw.StructuredContent.Blocks))
		}
		if len(goDraw.Content) == 0 || len(blDraw.Content) == 0 || goDraw.Content[0].Text != blDraw.Content[0].Text {
			t.Fatalf("format_fallback_text mismatch:\ngo:\n%s\nblood:\n%s", goDraw.Content[0].Text, blDraw.Content[0].Text)
		}
		for i := 0; i < 8; i++ {
			gb := goDraw.StructuredContent.Blocks[i]
			bb := blDraw.StructuredContent.Blocks[i]
			if gb.ID != bb.ID || gb.Kind != bb.Kind || gb.Status != bb.Status {
				t.Fatalf("block[%d] metadata mismatch: go=(%s,%s,%s) blood=(%s,%s,%s)", i, gb.ID, gb.Kind, gb.Status, bb.ID, bb.Kind, bb.Status)
			}
			if gb.Summary != bb.Summary {
				t.Fatalf("block[%d] (%s) summary mismatch:\ngo:    %q\nblood: %q", i, gb.Kind, gb.Summary, bb.Summary)
			}
		}

		// Go-vs-Blood parity on overview_bubble and service_map JSON payloads:
		for label, dr := range map[string]drawParsed{"go": goDraw, "blood": blDraw} {
			b2 := dr.StructuredContent.Blocks[2].OverviewBubble
			if b2 == nil || b2.BucketCount < 2 || b2.Overview.BucketWidthNs == nil || len(b2.Overview.Buckets) < 2 {
				t.Fatalf("%s b2 overviewBubble expected >=2 real time buckets, got %+v", label, b2)
			}
			b3 := dr.StructuredContent.Blocks[3].ServiceMap
			if b3 == nil || b3.TotalServices != 2 || len(b3.Services) != 2 || len(b3.Connections) != 1 {
				t.Fatalf("%s b3 serviceMap mismatch: %+v", label, b3)
			}
			edge := b3.Connections[0]
			if edge.Source.ServiceName != "gateway-api" || edge.Target.ServiceName != "checkout-api" || edge.SpanCount != 1 || edge.TraceCount != 1 || edge.ErrorSpanCount != 1 {
				t.Fatalf("%s b3 serviceMap edge mismatch: %+v", label, edge)
			}
			for _, svc := range b3.Services {
				if svc.TraceCount == 0 || svc.LastSeen == nil {
					t.Fatalf("%s b3 serviceMap node missing real traceCount/lastSeen: %+v", label, svc)
				}
				if svc.ServiceName == "checkout-api" && (svc.ErrorLogCount != 1 || svc.DataPointCount != 6) {
					t.Fatalf("%s b3 checkout-api missing real errorLogCount/dataPointCount: %+v", label, svc)
				}
			}
		}

		// 3a. Blood structured JSON verification: trace_waterfall (trace + linked logs)
		{
			b0 := blDraw.StructuredContent.Blocks[0].TraceWaterfall
			if b0 == nil || b0.Encoding != "json" || b0.SpanCount != 2 || b0.LogCount != 1 || b0.Trace == nil {
				t.Fatalf("blood b0 traceWaterfall mismatch: %+v", b0)
			}
			if b0.Trace.TraceID != trace1ID || len(b0.Trace.Spans) != 2 {
				t.Fatalf("blood b0 traceWaterfall.trace mismatch: %+v", b0.Trace)
			}
			sp0, sp1 := b0.Trace.Spans[0], b0.Trace.Spans[1]
			if sp0.SpanID != "1111111111111111" || sp0.Name != "POST /checkout" || sp0.ServiceName != "gateway-api" || sp0.Depth != 0 {
				t.Fatalf("blood b0 root span mismatch: %+v", sp0)
			}
			if sp1.SpanID != "2222222222222222" || sp1.Name != "db.query" || sp1.ServiceName != "checkout-api" || sp1.Depth != 1 || sp1.Status != "ERROR" || sp1.StatusMessage != "timeout" {
				t.Fatalf("blood b0 child span mismatch: %+v", sp1)
			}
			if len(b0.Logs) != 1 || b0.Logs[0].ServiceName != "checkout-api" || b0.Logs[0].SeverityText != "ERROR" || b0.Logs[0].SeverityNumber != 17 || b0.Logs[0].SpanID != "2222222222222222" || b0.Logs[0].BodyText != "payment timeout" {
				t.Fatalf("blood b0 logs mismatch: %+v", b0.Logs)
			}
		}

		// 3b. Blood structured JSON verification: Histogram metric_chart
		{
			b1 := blDraw.StructuredContent.Blocks[1].MetricChart
			if b1 == nil || b1.Encoding != "json" || b1.Name != "http.checkout.duration" || b1.Unit != "ms" || b1.DatapointCount != 2 || b1.Metric == nil {
				t.Fatalf("blood b1 histogram metricChart mismatch: %+v", b1)
			}
			if len(b1.Metric.Series) != 1 || b1.Metric.Series[0].DatapointCount != 2 || b1.Metric.Series[0].HistogramCount != "8" {
				t.Fatalf("blood b1 histogram series mismatch: %+v", b1.Metric.Series)
			}
			if b1.Metric.Series[0].HistogramSum == nil {
				t.Fatalf("blood b1 histogramSum nil")
			}
			assertApproxEqual(t, "blood.hist.sum", 430.0, *b1.Metric.Series[0].HistogramSum, 1e-6)
			if len(b1.Metric.Series[0].Quantiles) == 0 {
				t.Fatalf("blood b1 histogram quantiles empty")
			}
		}

		// 3c. Blood structured JSON verification: Multi-series Scalar metric_chart
		{
			goScDraw := callDraw(t, "go-scalar", goMC, map[string]any{
				"version": 1, "title": "Scalar multi-series",
				"blocks": []any{map[string]any{"kind": "metric_chart", "ref": map[string]any{"metricRef": goScalarMetricID}}},
			}).StructuredContent.Blocks[0].MetricChart
			blScDraw := callDraw(t, "blood-scalar", blMC, map[string]any{
				"version": 1, "title": "Scalar multi-series",
				"blocks": []any{map[string]any{"kind": "metric_chart", "ref": map[string]any{"metricRef": blScalarMetricID}}},
			}).StructuredContent.Blocks[0].MetricChart
			if goScDraw == nil || blScDraw == nil || goScDraw.SeriesCount != 2 || blScDraw.SeriesCount != 2 || blScDraw.Encoding != "json" || blScDraw.Metric == nil {
				t.Fatalf("scalar metric_chart mismatch: go=%+v blood=%+v", goScDraw, blScDraw)
			}
			if blScDraw.IsMonotonic == nil || !*blScDraw.IsMonotonic || len(blScDraw.Metric.Series) != 2 {
				t.Fatalf("blood scalar metric series mismatch: %+v", blScDraw)
			}
			for i, s := range blScDraw.Metric.Series {
				if s.DatapointCount != 2 || s.ScalarView == nil || s.ScalarView.BucketCount == 0 {
					t.Fatalf("blood scalar series[%d] missing scalarView buckets: %+v", i, s)
				}
			}
		}

		// 3d. Blood structured JSON + Go parity: eval_pareto (passRate / passAt1 / passPowK / passAtK / repeatScope) + pre-limit time window!
		{
			b4 := blDraw.StructuredContent.Blocks[4].EvalPareto
			if b4 == nil || b4.RunCount != 3 || b4.Encoding != "json" || len(b4.Runs) != 3 {
				t.Fatalf("blood b4 evalPareto mismatch: %+v", b4)
			}
			runs := append([]bloodEvalRunJSON(nil), b4.Runs...)
			sort.Slice(runs, func(i, j int) bool { return runs[i].RunID < runs[j].RunID })
			r1 := runs[0]
			if r1.RunID != run1ID || r1.CaseCount != 2 || r1.ResultCount != 4 || r1.RepeatScope != "uniform" || r1.PassedCount != 1 || r1.FailedCount != 0 || r1.ErrorCount != 1 || r1.ToolCallCount != 6 || !r1.HasToolError {
				t.Fatalf("blood run1 rollup mismatch: %+v", r1)
			}
			if r1.RepeatCount == nil || *r1.RepeatCount != 2 || r1.HasPassRule == nil || !*r1.HasPassRule || r1.HasError == nil || !*r1.HasError {
				t.Fatalf("blood run1 flags mismatch: %+v", r1)
			}
			if r1.PassRate == nil || r1.PassAt1 == nil || r1.PassPowK == nil || r1.PassAtK == nil || r1.PrimaryMetricName == nil || *r1.PrimaryMetricName != "exact_match" {
				t.Fatalf("blood run1 pass metrics missing: %+v", r1)
			}
			assertApproxEqual(t, "run1.passRate", 0.5, *r1.PassRate, 1e-6)
			assertApproxEqual(t, "run1.passAt1", 0.75, *r1.PassAt1, 1e-6)
			assertApproxEqual(t, "run1.passPowK", 0.5, *r1.PassPowK, 1e-6)
			assertApproxEqual(t, "run1.passAtK", 1.0, *r1.PassAtK, 1e-6)

			// Verify pre-limit time-window filtering excludes run3 (at evalBaseNs + 60s) before applying limit=2 on both Go & Blood!
			winSpec := map[string]any{
				"version": 1, "title": "Eval Pareto Window",
				"blocks": []any{map[string]any{
					"kind": "eval_pareto",
					"ref": map[string]any{
						"datasets":  []string{"orca-bench"},
						"startTime": fmt.Sprintf("%d", evalBaseNs-10_000_000_000),
						"endTime":   fmt.Sprintf("%d", evalBaseNs+20_000_000_000),
						"limit":     2,
					},
				}},
			}
			goWinEP := callDraw(t, "go-pareto-win", goMC, winSpec).StructuredContent.Blocks[0].EvalPareto
			blWinEP := callDraw(t, "blood-pareto-win", blMC, winSpec).StructuredContent.Blocks[0].EvalPareto
			if goWinEP == nil || blWinEP == nil || goWinEP.RunCount != 2 || blWinEP.RunCount != 2 || len(blWinEP.Runs) != 2 {
				t.Fatalf("eval_pareto pre-limit time window mismatch: go=%+v blood=%+v", goWinEP, blWinEP)
			}
			winRuns := append([]bloodEvalRunJSON(nil), blWinEP.Runs...)
			sort.Slice(winRuns, func(i, j int) bool { return winRuns[i].RunID < winRuns[j].RunID })
			if winRuns[0].RunID != run1ID || winRuns[1].RunID != run2ID {
				t.Fatalf("eval_pareto pre-limit window returned wrong runs: %+v", winRuns)
			}
		}

		// 3e. Blood structured JSON verification: eval_run_tree (2 runs, items populated, steps empty)
		{
			b5 := blDraw.StructuredContent.Blocks[5].EvalRunTree
			if b5 == nil || b5.Encoding != "json" || b5.BaseRunID != run1ID || len(b5.Runs) != 2 {
				t.Fatalf("blood b5 evalRunTree mismatch: %+v", b5)
			}
			if b5.Runs[0].RunID != run1ID || b5.Runs[1].RunID != run2ID {
				t.Fatalf("blood b5 evalRunTree run ordering mismatch: %+v", b5.Runs)
			}
			for ri, entry := range b5.Runs {
				if len(entry.Detail.Runs) != 1 || len(entry.Detail.Items) == 0 || len(entry.Detail.Steps) != 0 {
					t.Fatalf("blood b5 evalRunTree.runs[%d] unexpected detail shape: runs=%d items=%d steps=%d",
						ri, len(entry.Detail.Runs), len(entry.Detail.Items), len(entry.Detail.Steps))
				}
			}
		}

		// 3f. Blood structured JSON verification: eval_step_chart (2 runs, 3 items, 4 steps)
		verifyEvalCaseDetail := func(t *testing.T, label string, cd *bloodEvalDetailJSON) {
			t.Helper()
			if cd == nil {
				t.Fatalf("%s: caseDetail is nil", label)
			}
			if len(cd.Runs) != 2 || cd.Runs[0].RunID != run1ID || cd.Runs[1].RunID != run2ID {
				t.Fatalf("%s: expected runs [%s, %s], got %+v", label, run1ID, run2ID, cd.Runs)
			}
			if len(cd.Items) != 3 {
				t.Fatalf("%s: expected 3 case items, got %d (%+v)", label, len(cd.Items), cd.Items)
			}
			if cd.Items[0].RunID != run1ID || cd.Items[1].RunID != run1ID || cd.Items[2].RunID != run2ID {
				t.Fatalf("%s: items run ordering mismatch: %+v", label, cd.Items)
			}
			if len(cd.Steps) != 4 {
				t.Fatalf("%s: expected 4 steps, got %d (%+v)", label, len(cd.Steps), cd.Steps)
			}
			if cd.Steps[0].RunID != run1ID || cd.Steps[3].RunID != run2ID {
				t.Fatalf("%s: steps run ordering mismatch: %+v", label, cd.Steps)
			}
		}
		{
			b6 := blDraw.StructuredContent.Blocks[6].EvalStepChart
			if b6 == nil || b6.Encoding != "json" || b6.CaseID != "case-shared" {
				t.Fatalf("blood b6 evalStepChart mismatch: %+v", b6)
			}
			verifyEvalCaseDetail(t, "evalStepChart", b6.CaseDetail)
		}

		// Also verify multi-bucket overview_bubble across traces, logs, metrics signals on both Go and Blood!
		for _, sig := range []string{"traces", "logs", "metrics"} {
			spec := map[string]any{
				"version": 1,
				"title":   "Overview " + sig,
				"blocks":  []any{map[string]any{"kind": "overview_bubble", "ref": map[string]any{"signal": sig}}},
			}
			gOb := callDraw(t, "go-"+sig, goMC, spec).StructuredContent.Blocks[0].OverviewBubble
			bOb := callDraw(t, "blood-"+sig, blMC, spec).StructuredContent.Blocks[0].OverviewBubble
			if gOb == nil || bOb == nil || gOb.BucketCount < 2 || bOb.BucketCount != gOb.BucketCount {
				t.Fatalf("overview_bubble %s bucketCount drift: go=%+v blood=%+v", sig, gOb, bOb)
			}
		}

		// 4. Test ALL 3 UI-only companion tools on Go & Blood (structured JSON on Blood; inspect_eval_step incl. UUID source_step_id)!
		callCompanion := func(t *testing.T, label string, mc *mcpHTTPClient, name string, args map[string]any) json.RawMessage {
			t.Helper()
			env, _, err := mc.call(ctx, "tools/call", map[string]any{"name": name, "arguments": args})
			if err != nil || env.Error != nil {
				t.Fatalf("%s %s rpc err: %v / %v", label, name, err, env.Error)
			}
			return env.Result
		}

		// 4a. inspect_span
		{
			var goSp struct {
				IsError bool `json:"isError"`
			}
			var blSp struct {
				IsError           bool `json:"isError"`
				StructuredContent struct {
					TraceID  string `json:"traceId"`
					SpanID   string `json:"spanId"`
					Encoding string `json:"encoding"`
					Trace    *struct {
						TraceID string          `json:"traceId"`
						Spans   []bloodSpanJSON `json:"spans"`
					} `json:"trace"`
				} `json:"structuredContent"`
			}
			if err := json.Unmarshal(callCompanion(t, "go", goMC, "inspect_span", map[string]any{"traceId": trace1ID, "spanId": "2222222222222222"}), &goSp); err != nil || goSp.IsError {
				t.Fatalf("go inspect_span failed: err=%v res=%+v", err, goSp)
			}
			if err := json.Unmarshal(callCompanion(t, "blood", blMC, "inspect_span", map[string]any{"traceId": trace1ID, "spanId": "2222222222222222"}), &blSp); err != nil || blSp.IsError {
				t.Fatalf("blood inspect_span failed: err=%v res=%+v", err, blSp)
			}
			sc := blSp.StructuredContent
			if sc.Encoding != "json" || sc.TraceID != trace1ID || sc.SpanID != "2222222222222222" || sc.Trace == nil || len(sc.Trace.Spans) != 1 {
				t.Fatalf("blood inspect_span payload mismatch: %+v", sc)
			}
			sp := sc.Trace.Spans[0]
			if sp.SpanID != "2222222222222222" || sp.Name != "db.query" || sp.ServiceName != "checkout-api" || sp.Status != "ERROR" || sp.StatusMessage != "timeout" {
				t.Fatalf("blood inspect_span span fields mismatch: %+v", sp)
			}
		}

		// 4b. inspect_eval_case
		{
			var goEC struct {
				IsError bool `json:"isError"`
			}
			var blEC struct {
				IsError           bool `json:"isError"`
				StructuredContent struct {
					CaseID     string               `json:"caseId"`
					Encoding   string               `json:"encoding"`
					CaseDetail *bloodEvalDetailJSON `json:"caseDetail"`
				} `json:"structuredContent"`
			}
			if err := json.Unmarshal(callCompanion(t, "go", goMC, "inspect_eval_case", map[string]any{"runIds": []string{run1ID, run2ID}, "caseId": "case-shared"}), &goEC); err != nil || goEC.IsError {
				t.Fatalf("go inspect_eval_case failed: err=%v res=%+v", err, goEC)
			}
			if err := json.Unmarshal(callCompanion(t, "blood", blMC, "inspect_eval_case", map[string]any{"runIds": []string{run1ID, run2ID}, "caseId": "case-shared"}), &blEC); err != nil || blEC.IsError {
				t.Fatalf("blood inspect_eval_case failed: err=%v res=%+v", err, blEC)
			}
			if blEC.StructuredContent.Encoding != "json" || blEC.StructuredContent.CaseID != "case-shared" {
				t.Fatalf("blood inspect_eval_case header mismatch: %+v", blEC.StructuredContent)
			}
			verifyEvalCaseDetail(t, "inspect_eval_case", blEC.StructuredContent.CaseDetail)
		}

		// 4c. inspect_eval_step — BOTH by real step UUID AND by UUID-shaped source_step_id!
		for _, stepLookup := range []struct {
			name       string
			goStepID   string
			blStepID   string
			wantStepID string
			wantSrcID  string
			wantStatus string
			wantTokens uint64
		}{
			{"by_id", step1ID, step1ID, step1ID, "step-1", "ok", 200},
			{"by_uuid_source_step_id", evIDs.Step1cID, evIDs.StepSrcUUID, evIDs.Step1cID, evIDs.StepSrcUUID, "error", 120},
		} {
			var goES struct {
				IsError bool `json:"isError"`
			}
			var blES struct {
				IsError           bool `json:"isError"`
				StructuredContent struct {
					StepID   string             `json:"stepId"`
					RunID    string             `json:"runId"`
					Encoding string             `json:"encoding"`
					Step     *bloodEvalStepJSON `json:"step"`
				} `json:"structuredContent"`
			}
			if err := json.Unmarshal(callCompanion(t, "go", goMC, "inspect_eval_step", map[string]any{"stepId": stepLookup.goStepID, "runId": run1ID}), &goES); err != nil || goES.IsError {
				t.Fatalf("go inspect_eval_step (%s) failed: err=%v res=%+v", stepLookup.name, err, goES)
			}
			if err := json.Unmarshal(callCompanion(t, "blood", blMC, "inspect_eval_step", map[string]any{"stepId": stepLookup.blStepID, "runId": run1ID}), &blES); err != nil || blES.IsError {
				t.Fatalf("blood inspect_eval_step (%s) failed: err=%v res=%+v", stepLookup.name, err, blES)
			}
			sc := blES.StructuredContent
			if sc.Encoding != "json" || sc.RunID != run1ID || sc.Step == nil {
				t.Fatalf("blood inspect_eval_step (%s) header mismatch: %+v", stepLookup.name, sc)
			}
			if sc.Step.StepID != stepLookup.wantStepID || sc.Step.SourceStepID != stepLookup.wantSrcID || sc.Step.RunID != run1ID || sc.Step.Kind != "tool" || sc.Step.Name != "run_tests" || sc.Step.Status != stepLookup.wantStatus || sc.Step.TotalTokens == nil || *sc.Step.TotalTokens != stepLookup.wantTokens {
				t.Fatalf("blood inspect_eval_step (%s) step mismatch: %+v", stepLookup.name, sc.Step)
			}
		}

		// 5. Concurrent interleaved UI + headless /mcp sessions on Blood!
		t.Run("Concurrent_UI_And_Headless_Sessions", func(t *testing.T) {
			var wg sync.WaitGroup
			errCh := make(chan error, 8)
			for g := 0; g < 4; g++ {
				isUI := g%2 == 0
				wg.Add(1)
				go func(id int, ui bool) {
					defer wg.Done()
					mc := newMCPHTTPClient(blBase)
					initP := headlessInit
					if ui {
						initP = uiInit
					}
					if env, st, err := mc.call(ctx, "initialize", initP); err != nil || st != 200 || env.Error != nil {
						errCh <- fmt.Errorf("worker %d init failed: st=%d err=%v rpc=%v", id, st, err, env.Error)
						return
					}
					_ = mc.notifyInitialized(ctx)
					for iter := 0; iter < 5; iter++ {
						tEnv, _, err := mc.call(ctx, "tools/list", map[string]any{})
						if err != nil || tEnv.Error != nil {
							errCh <- fmt.Errorf("worker %d tools/list failed: %v/%v", id, err, tEnv.Error)
							return
						}
						hasDraw := strings.Contains(string(tEnv.Result), `"draw_telemetry"`)
						if ui != hasDraw {
							errCh <- fmt.Errorf("worker %d session leakage: ui=%v hasDraw=%v", id, ui, hasDraw)
							return
						}
						if ui {
							rEnv, _, err := mc.call(ctx, "resources/read", map[string]any{"uri": "ui://otel-desktop-viewer/canvas.html"})
							if err != nil || rEnv.Error != nil || !strings.Contains(string(rEnv.Result), "<!doctype html>") && !strings.Contains(string(rEnv.Result), "<html") {
								errCh <- fmt.Errorf("worker %d cached resources/read failed: %v/%v", id, err, rEnv.Error)
								return
							}
						} else {
							dEnv, _, err := mc.call(ctx, "tools/call", map[string]any{"name": "draw_telemetry", "arguments": map[string]any{}})
							if err != nil || !strings.Contains(string(dEnv.Result), `"isError":true`) {
								errCh <- fmt.Errorf("worker %d headless draw_telemetry unexpectedly succeeded: %s", id, string(dEnv.Result))
								return
							}
						}
					}
				}(g, isUI)
			}
			wg.Wait()
			close(errCh)
			for e := range errCh {
				t.Fatal(e)
			}
		})

		// 6. Compare invalid draw_telemetry payloads between live Go and live Blood!
		invalidSpecs := []struct {
			name     string
			args     map[string]any
			wantHint string
		}{
			{"unknown top-level key", map[string]any{"version": 1, "title": "Bad", "padding": "8px", "blocks": []any{}}, `Allowed block kinds: "trace_waterfall"`},
			{"unsupported version", map[string]any{"version": 2, "title": "Bad", "blocks": []any{}}, `set "version": 1`},
			{"invalid mode", map[string]any{"version": 1, "title": "Bad", "mode": "grid", "blocks": []any{}}, `use "stack" or "tabs"`},
			{"unknown kind", map[string]any{"version": 1, "title": "Bad", "blocks": []any{map[string]any{"kind": "pie_chart", "ref": map[string]any{}}}}, `allowed kinds: "trace_waterfall"`},
			{"bad traceId", map[string]any{"version": 1, "title": "Bad", "blocks": []any{map[string]any{"kind": "trace_waterfall", "ref": map[string]any{"traceId": "short"}}}}, `trace_waterfall expects ref:`},
			{"too many overlay fields", map[string]any{"version": 1, "title": "Bad", "blocks": []any{map[string]any{"kind": "trace_waterfall", "ref": map[string]any{"traceId": trace1ID}, "overlay": map[string]any{"fields": []string{"a", "b", "c", "d", "e", "f", "g"}}}}}, `at most 6 span or attribute keys`},
			{"bad metricRef", map[string]any{"version": 1, "title": "Bad", "blocks": []any{map[string]any{"kind": "metric_chart", "ref": map[string]any{"metricRef": "not-uuid"}}}}, `discover_telemetry`},
			{"inverted timestamps", map[string]any{"version": 1, "title": "Bad", "blocks": []any{map[string]any{"kind": "metric_chart", "ref": map[string]any{"metricRef": goMetricID, "startTime": "2026-10-02T09:00:00Z", "endTime": "2026-10-02T08:00:00Z"}}}}, `metric_chart expects ref:`},
			{"negative activeStepIndex", map[string]any{"version": 1, "title": "Bad", "blocks": []any{map[string]any{"kind": "eval_step_chart", "ref": map[string]any{"runIds": []string{run1ID}, "caseId": "c1"}, "overlay": map[string]any{"activeStepIndex": -1}}}}, `eval_step_chart expects ref:`},
		}
		for _, tc := range invalidSpecs {
			t.Run("invalid_"+tc.name, func(t *testing.T) {
				goBad := callDraw(t, "go", goMC, tc.args)
				blBad := callDraw(t, "blood", blMC, tc.args)
				if !goBad.IsError || !blBad.IsError {
					t.Fatalf("expected isError=true on both Go (%v) and Blood (%v)", goBad.IsError, blBad.IsError)
				}
				if len(goBad.Content) == 0 || !strings.Contains(goBad.Content[0].Text, tc.wantHint) {
					t.Fatalf("Go error missing hint %q: %+v", tc.wantHint, goBad.Content)
				}
				if len(blBad.Content) == 0 || !strings.Contains(blBad.Content[0].Text, tc.wantHint) {
					t.Fatalf("Blood error missing hint %q: %+v", tc.wantHint, blBad.Content)
				}
			})
		}

		// 7. Verify Blood `mcp` stdio subcommand launched from outsideCWD serves exact mcp-app.html and structured JSON draw_telemetry!
		stopBl()
		stdioCmd := exec.CommandContext(ctx, bloodBin, "mcp", "--db", blDB, "--ddl-dir", ddlDir)
		stdioCmd.Dir = outsideCWD
		stdinLines := strings.Join([]string{
			`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{"extensions":{"io.modelcontextprotocol/ui":{"mimeTypes":["text/html;profile=mcp-app"]}}}}}`,
			`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
			`{"jsonrpc":"2.0","id":2,"method":"resources/list"}`,
			`{"jsonrpc":"2.0","id":3,"method":"resources/read","params":{"uri":"ui://otel-desktop-viewer/canvas.html"}}`,
			fmt.Sprintf(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"draw_telemetry","arguments":{"version":1,"title":"Stdio test","blocks":[{"kind":"trace_waterfall","ref":{"traceId":"%s"}}]}}}`, trace1ID),
		}, "\n") + "\n"
		stdioCmd.Stdin = strings.NewReader(stdinLines)
		var stdioOut, stdioErr bytes.Buffer
		stdioCmd.Stdout = &stdioOut
		stdioCmd.Stderr = &stdioErr
		if err := stdioCmd.Run(); err != nil {
			t.Fatalf("blood mcp stdio failed: %v\nstderr:\n%s", err, stdioErr.String())
		}
		outLines := strings.Split(strings.TrimSpace(stdioOut.String()), "\n")
		if len(outLines) != 4 {
			t.Fatalf("expected 4 stdio JSON-RPC responses, got %d (stderr=%s)", len(outLines), stdioErr.String())
		}
		var stdioAppEnv jsonRPCEnvelope
		if err := json.Unmarshal([]byte(outLines[2]), &stdioAppEnv); err != nil || stdioAppEnv.Error != nil {
			t.Fatalf("stdio resources/read failed: %v / %v", err, stdioAppEnv.Error)
		}
		var stdioAppRes struct {
			Contents []struct {
				MIMEType string `json:"mimeType"`
				Text     string `json:"text"`
			} `json:"contents"`
		}
		if err := json.Unmarshal(stdioAppEnv.Result, &stdioAppRes); err != nil || len(stdioAppRes.Contents) != 1 {
			t.Fatalf("stdio unmarshal resources/read: %v", err)
		}
		if stdioAppRes.Contents[0].MIMEType != "text/html;profile=mcp-app" || stdioAppRes.Contents[0].Text != expectedAppHTML {
			t.Fatalf("stdio resources/read canvas.html mismatch: mime=%q len=%d wantLen=%d",
				stdioAppRes.Contents[0].MIMEType, len(stdioAppRes.Contents[0].Text), len(expectedAppHTML))
		}
		var stdioDrawEnv jsonRPCEnvelope
		if err := json.Unmarshal([]byte(outLines[3]), &stdioDrawEnv); err != nil || stdioDrawEnv.Error != nil {
			t.Fatalf("stdio draw_telemetry failed: %v / %v", err, stdioDrawEnv.Error)
		}
		var stdioDrawRes struct {
			StructuredContent struct {
				Blocks []struct {
					TraceWaterfall *struct {
						Encoding string `json:"encoding"`
						Trace    *struct {
							TraceID string          `json:"traceId"`
							Spans   []bloodSpanJSON `json:"spans"`
						} `json:"trace"`
					} `json:"traceWaterfall"`
				} `json:"blocks"`
			} `json:"structuredContent"`
		}
		if err := json.Unmarshal(stdioDrawEnv.Result, &stdioDrawRes); err != nil || len(stdioDrawRes.StructuredContent.Blocks) != 1 || stdioDrawRes.StructuredContent.Blocks[0].TraceWaterfall == nil {
			t.Fatalf("stdio draw_telemetry decode failed: %v / %s", err, string(stdioDrawEnv.Result))
		}
		stw := stdioDrawRes.StructuredContent.Blocks[0].TraceWaterfall
		if stw.Encoding != "json" || stw.Trace == nil || stw.Trace.TraceID != trace1ID || len(stw.Trace.Spans) != 2 {
			t.Fatalf("stdio draw_telemetry structured JSON mismatch: %+v", stw)
		}
	})

	t.Run("MCP_Session_Lifecycle_Epoch_Fencing_And_IPv6_Listen", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		tmpDir := t.TempDir()
		dbPath := filepath.Join(tmpDir, "edge_lifecycle.duckdb")

		listenFlag := "[::1]:0"
		ipv6Available := true
		if ln, err := net.Listen("tcp6", "[::1]:0"); err != nil {
			ipv6Available = false
			listenFlag = "127.0.0.1:0"
		} else {
			_ = ln.Close()
		}

		// Set --max-body-bytes below the 4 MiB MCP cap to verify http.Config.max_body = max(otlp, mcp).
		cmd := exec.CommandContext(ctx, bloodBin,
			"--db", dbPath,
			"--listen", listenFlag,
			"--ddl-dir", ddlDir,
			"--max-body-bytes", "1048576",
		)
		baseURL, stopSrv, err := startBloodProcess(cmd)
		if err != nil {
			t.Fatalf("start blood server on %s: %v", listenFlag, err)
		}
		defer stopSrv()

		if ipv6Available && !strings.HasPrefix(baseURL, "http://[::1]:") {
			t.Fatalf("expected bracketed IPv6 announce URL http://[::1]:<port>, got %q", baseURL)
		}
		if err := waitForHTTP(ctx, baseURL+"/healthz", 15*time.Second); err != nil {
			t.Fatalf("healthz on %s failed: %v", baseURL, err)
		}

		hostHeader := strings.TrimPrefix(baseURL, "http://")

		// 1. HostGuard over IPv6/IPv4 listener rejects spoofed Host header with 403.
		spoofResp, err := doRawHostRequest(ctx, baseURL, http.MethodGet, "/healthz", "evil.example", nil, "")
		if err != nil || spoofResp.Status != http.StatusForbidden {
			t.Fatalf("expected 403 for spoofed Host on %s, got status=%d err=%v", baseURL, spoofResp.Status, err)
		}

		// 2. HTTP /mcp session lifecycle error codes: 400 missing sid, 404 unknown sid, 415 bad content-type, 413 oversize.
		rMissing, err := doRawHostRequest(ctx, baseURL, http.MethodPost, "/mcp", hostHeader,
			map[string]string{"Content-Type": "application/json", "Accept": "application/json, text/event-stream"},
			`{"jsonrpc":"2.0","id":1,"method":"ping"}`)
		if err != nil || rMissing.Status != http.StatusBadRequest {
			t.Fatalf("POST /mcp without Mcp-Session-Id: want 400, got %d (err=%v body=%q)", rMissing.Status, err, rMissing.Body)
		}

		rUnknown, err := doRawHostRequest(ctx, baseURL, http.MethodPost, "/mcp", hostHeader,
			map[string]string{"Content-Type": "application/json", "Accept": "application/json, text/event-stream", "Mcp-Session-Id": "00000000000000000000000000000000"},
			`{"jsonrpc":"2.0","id":2,"method":"ping"}`)
		if err != nil || rUnknown.Status != http.StatusNotFound {
			t.Fatalf("POST /mcp unknown Mcp-Session-Id: want 404, got %d (err=%v body=%q)", rUnknown.Status, err, rUnknown.Body)
		}

		rBadCT, err := doRawHostRequest(ctx, baseURL, http.MethodPost, "/mcp", hostHeader,
			map[string]string{"Content-Type": "text/plain"},
			`{"jsonrpc":"2.0","id":3,"method":"initialize","params":{}}`)
		if err != nil || rBadCT.Status != http.StatusUnsupportedMediaType {
			t.Fatalf("POST /mcp text/plain: want 415, got %d (err=%v body=%q)", rBadCT.Status, err, rBadCT.Body)
		}

		// Verify http.Config.max_body = max(max_body_bytes, max_mcp_body_bytes):
		// 1.5 MiB exceeds --max-body-bytes (1 MiB) yet fits the 4 MiB MCP cap (reaches MCP -> 400 missing sid, not 413).
		midBody := `{"jsonrpc":"2.0","id":4,"method":"ping","params":{"pad":"` + strings.Repeat("a", 1_500_000) + `"}}`
		rMid, err := doRawHostRequest(ctx, baseURL, http.MethodPost, "/mcp", hostHeader,
			map[string]string{"Content-Type": "application/json", "Accept": "application/json, text/event-stream"},
			midBody)
		if err != nil || rMid.Status != http.StatusBadRequest {
			t.Fatalf("POST /mcp 1.5MiB (above 1MiB OTLP cap, below 4MiB MCP cap): want 400 missing sid, got %d (err=%v)", rMid.Status, err)
		}

		// >4 MiB Content-Length is rejected immediately with 413 on headers before draining the body
		// (use raw TCP headers so Linux does not race EPIPE while streaming a 4.3 MiB body after server close).
		wireTooBig := fmt.Sprintf(
			"POST /mcp HTTP/1.1\r\nHost: %s\r\nContent-Type: application/json\r\nAccept: application/json, text/event-stream\r\nContent-Length: 4300000\r\nConnection: close\r\n\r\n",
			hostHeader,
		)
		rTooBig, err := doRawTCPHTTP(ctx, hostHeader, http.MethodPost, wireTooBig)
		if err != nil || rTooBig.Status != http.StatusRequestEntityTooLarge {
			t.Fatalf("POST /mcp >4MiB: want 413, got %d (err=%v)", rTooBig.Status, err)
		}

		// 3. Initialize a session + verify GET /mcp is routed (400 missing sid, 406 bad Accept with sid).
		mc := newMCPHTTPClient(baseURL)
		initEnv, initSt, err := mc.call(ctx, "initialize", map[string]any{
			"protocolVersion": "2025-11-25",
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]any{"name": "oracle", "version": "1.0"},
		})
		if err != nil || initSt != http.StatusOK || initEnv.Error != nil || len(mc.sessionID) < 16 {
			t.Fatalf("initialize failed: st=%d sid=%q err=%v rpc=%v", initSt, mc.sessionID, err, initEnv.Error)
		}
		if err := mc.notifyInitialized(ctx); err != nil {
			t.Fatalf("notifications/initialized failed: %v", err)
		}

		// GET /mcp is registered on the router and handled by mcp.http.Server:
		// missing Mcp-Session-Id returns 405, wrong Accept returns 406, and valid SSE returns 200 text/event-stream.
		rGetNoSid, err := doRawHostRequest(ctx, baseURL, http.MethodGet, "/mcp", hostHeader,
			map[string]string{"Accept": "text/event-stream"}, "")
		if err != nil || rGetNoSid.Status != http.StatusMethodNotAllowed {
			t.Fatalf("GET /mcp without Mcp-Session-Id: want 405, got %d (err=%v)", rGetNoSid.Status, err)
		}
		rGetBadAccept, err := doRawHostRequest(ctx, baseURL, http.MethodGet, "/mcp", hostHeader,
			map[string]string{"Mcp-Session-Id": mc.sessionID, "Accept": "application/json"}, "")
		if err != nil || rGetBadAccept.Status != http.StatusNotAcceptable {
			t.Fatalf("GET /mcp with bad Accept: want 406, got %d (err=%v)", rGetBadAccept.Status, err)
		}
		rGetWithSid, err := doRawHostRequest(ctx, baseURL, http.MethodGet, "/mcp", hostHeader,
			map[string]string{"Mcp-Session-Id": mc.sessionID, "Accept": "text/event-stream"}, "")
		if err != nil || rGetWithSid.Status != http.StatusOK || !strings.Contains(rGetWithSid.Header.Get("Content-Type"), "text/event-stream") {
			t.Fatalf("GET /mcp with Mcp-Session-Id + text/event-stream: want 200 text/event-stream, got %d ct=%q (err=%v)", rGetWithSid.Status, rGetWithSid.Header.Get("Content-Type"), err)
		}

		// 4. Live commit_gen EpochCache fencing: cache frame, fetch hit, ingest new trace (bumps commit_gen), fetch rejects stale!
		traceA := `{"resourceSpans":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"edge-svc"}}]},"scopeSpans":[{"spans":[{"traceId":"aa112233445566778899aabbccddeeff","spanId":"1111111111111111","name":"op-a","kind":2,"startTimeUnixNano":"1700000000000000000","endTimeUnixNano":"1700000000010000000"}]}]}]}`
		ingA, err := doRawHostRequest(ctx, baseURL, http.MethodPost, "/v1/traces", hostHeader,
			map[string]string{"Content-Type": "application/json"}, traceA)
		if err != nil || ingA.Status != http.StatusOK {
			t.Fatalf("ingest trace A failed: st=%d err=%v body=%q", ingA.Status, err, ingA.Body)
		}

		gtEnv, gtSt, err := mc.call(ctx, "tools/call", map[string]any{
			"name":      "get_trace",
			"arguments": map[string]any{"traceId": "aa112233445566778899aabbccddeeff", "cacheFrame": true},
		})
		if err != nil || gtSt != http.StatusOK || gtEnv.Error != nil {
			t.Fatalf("get_trace cacheFrame failed: st=%d err=%v rpc=%v", gtSt, err, gtEnv.Error)
		}
		var gtMeta struct {
			Meta struct {
				CachedFrameHandle string `json:"cachedFrameHandle"`
			} `json:"_meta"`
		}
		if err := json.Unmarshal(gtEnv.Result, &gtMeta); err != nil || gtMeta.Meta.CachedFrameHandle == "" {
			t.Fatalf("expected non-empty _meta.cachedFrameHandle, got %q (err=%v)", string(gtEnv.Result), err)
		}
		handle := gtMeta.Meta.CachedFrameHandle

		hitEnv, hitSt, err := mc.call(ctx, "tools/call", map[string]any{
			"name":      "fetch_cached_frame",
			"arguments": map[string]any{"handle": handle},
		})
		if err != nil || hitSt != http.StatusOK || hitEnv.Error != nil || strings.Contains(string(hitEnv.Result), `"isError":true`) {
			t.Fatalf("fetch_cached_frame expected live hit, got st=%d err=%v res=%s", hitSt, err, string(hitEnv.Result))
		}

		// Ingest second trace -> advances commit_gen -> prior cached handle must be fenced as stale!
		traceB := `{"resourceSpans":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"edge-svc"}}]},"scopeSpans":[{"spans":[{"traceId":"bb112233445566778899aabbccddeeff","spanId":"2222222222222222","name":"op-b","kind":2,"startTimeUnixNano":"1700000001000000000","endTimeUnixNano":"1700000001010000000"}]}]}]}`
		ingB, err := doRawHostRequest(ctx, baseURL, http.MethodPost, "/v1/traces", hostHeader,
			map[string]string{"Content-Type": "application/json"}, traceB)
		if err != nil || ingB.Status != http.StatusOK {
			t.Fatalf("ingest trace B failed: st=%d err=%v", ingB.Status, err)
		}

		staleEnv, staleSt, err := mc.call(ctx, "tools/call", map[string]any{
			"name":      "fetch_cached_frame",
			"arguments": map[string]any{"handle": handle},
		})
		if err != nil || staleSt != http.StatusOK || staleEnv.Error != nil || !strings.Contains(string(staleEnv.Result), `"isError":true`) {
			t.Fatalf("fetch_cached_frame after commit_gen bump must fail as stale, got st=%d err=%v res=%s", staleSt, err, string(staleEnv.Result))
		}

		// 5. DELETE /mcp returns 204, repeat DELETE returns 404, subsequent POST returns 404.
		rDel1, err := doRawHostRequest(ctx, baseURL, http.MethodDelete, "/mcp", hostHeader,
			map[string]string{"Mcp-Session-Id": mc.sessionID}, "")
		if err != nil || rDel1.Status != http.StatusNoContent {
			t.Fatalf("DELETE /mcp: want 204, got %d (err=%v body=%q)", rDel1.Status, err, rDel1.Body)
		}
		rDel2, err := doRawHostRequest(ctx, baseURL, http.MethodDelete, "/mcp", hostHeader,
			map[string]string{"Mcp-Session-Id": mc.sessionID}, "")
		if err != nil || rDel2.Status != http.StatusNotFound {
			t.Fatalf("repeat DELETE /mcp: want 404, got %d (err=%v)", rDel2.Status, err)
		}
		rPostDeleted, err := doRawHostRequest(ctx, baseURL, http.MethodPost, "/mcp", hostHeader,
			map[string]string{"Content-Type": "application/json", "Accept": "application/json, text/event-stream", "Mcp-Session-Id": mc.sessionID},
			`{"jsonrpc":"2.0","id":9,"method":"ping"}`)
		if err != nil || rPostDeleted.Status != http.StatusNotFound {
			t.Fatalf("POST /mcp after DELETE: want 404, got %d (err=%v)", rPostDeleted.Status, err)
		}
	})
}
