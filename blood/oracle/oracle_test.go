//go:build blood_oracle

package oracle

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/collector/pdata/ptrace/ptraceotlp"
)

var allDatasets = []string{
	"small",
	"checkout",
	"usability-pilot",
	"gauge-gaps",
	"heatmap-density",
	"heatmap-playground",
	"demo",
}

type oracleCase struct {
	name     string
	requests []otlpRequest
}

type caseSummary struct {
	Name   string
	Go     ingestMetrics
	Blood  ingestMetrics
	Passed int
	Failed int
}

func ms(ns uint64) string {
	return fmt.Sprintf("%.2f", float64(ns)/1e6)
}

func mib(b int64) string {
	return fmt.Sprintf("%.1f", float64(b)/(1024*1024))
}

func kib(b int64) string {
	return fmt.Sprintf("%.0f", float64(b)/1024)
}

func TestOracleDifferential(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 9*time.Minute)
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
	outRoot := filepath.Join(repoRoot, "blood", "oracle", "out")

	var cases []oracleCase
	var smallReqs, checkoutReqs []otlpRequest

	for _, ds := range allDatasets {
		reqs, _, err := loadDatasetRequests(repoRoot, ds)
		if err != nil {
			t.Fatalf("load dataset %s: %v", ds, err)
		}
		if ds == "small" {
			smallReqs = reqs
		}
		if ds == "checkout" {
			checkoutReqs = reqs
		}
		cases = append(cases, oracleCase{name: ds, requests: reqs})
	}

	advReqs, err := buildAdversarialRequests()
	if err != nil {
		t.Fatalf("build adversarial requests: %v", err)
	}
	cases = append(cases, oracleCase{name: "adversarial-json", requests: advReqs})

	smallProto, err := jsonToProtoRequests(smallReqs, false)
	if err != nil {
		t.Fatalf("small json->proto: %v", err)
	}
	checkoutProtoGz, err := jsonToProtoRequests(checkoutReqs, true)
	if err != nil {
		t.Fatalf("checkout json->proto+gzip: %v", err)
	}
	advProtoGz, err := jsonToProtoRequests(advReqs, true)
	if err != nil {
		t.Fatalf("adversarial json->proto+gzip: %v", err)
	}
	var combinedProto []otlpRequest
	combinedProto = append(combinedProto, smallProto...)
	combinedProto = append(combinedProto, checkoutProtoGz...)
	combinedProto = append(combinedProto, advProtoGz...)
	cases = append(cases, oracleCase{name: "protobuf-gzip-combined", requests: combinedProto})

	summaries := make([]caseSummary, 0, len(cases))

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			caseDir := filepath.Join(outRoot, c.name)
			if err := os.MkdirAll(caseDir, 0o755); err != nil {
				t.Fatalf("mkdir %s: %v", caseDir, err)
			}
			goDB := filepath.Join(caseDir, "oracle_go.duckdb")
			bloodDB := filepath.Join(caseDir, "actual_blood.duckdb")

			goMetrics, err := runGoIngest(ctx, goBin, goDB, c.requests)
			if err != nil {
				t.Fatalf("go ingest failed for %s: %v", c.name, err)
			}
			bloodMetrics, err := runBloodIngest(ctx, bloodBin, bloodDB, ddlDir, c.requests)
			if err != nil {
				t.Fatalf("blood ingest failed for %s: %v", c.name, err)
			}

			// Verify pristine Blood catalog on disk BEFORE Go viewer opens bloodDB.
			catalogChecks := checkBloodPureCatalog(ctx, bloodDB)

			goSrv, err := startViewerServer(ctx, goBin, goDB)
			if err != nil {
				t.Fatalf("open go db with viewer: %v", err)
			}
			defer goSrv.stop()

			bloodSrv, err := startViewerServer(ctx, goBin, bloodDB)
			if err != nil {
				t.Fatalf("open blood db with viewer: %v", err)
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
			passed, failed := 0, 0
			for _, chk := range allChecks {
				if chk.Pass {
					passed++
					t.Logf("[PASS] %s (go=%d, blood=%d)", chk.Name, chk.GoRows, chk.BlRows)
				} else {
					failed++
					t.Errorf("[FAIL] %s: %s", chk.Name, chk.Detail)
				}
			}

			summaries = append(summaries, caseSummary{
				Name:   c.name,
				Go:     goMetrics,
				Blood:  bloodMetrics,
				Passed: passed,
				Failed: failed,
			})
		})
	}

	var report strings.Builder
	report.WriteString("\n=== DIFFERENTIAL ORACLE SUMMARY (Go main vs Blood otel-blood-ingest) ===\n")
	report.WriteString(fmt.Sprintf("%-24s | %-7s | %-10s | %-10s | %-10s | %-10s | %-7s | %-9s | %-9s | %-9s | %-9s\n",
		"Dataset", "Checks", "Go HTTP ms", "Go E2E ms", "Bl HTTP ms", "Bl E2E ms", "Commits", "Go RSS MB", "Bl RSS MB", "Go DB KB", "Bl DB KB"))
	report.WriteString(strings.Repeat("-", 142) + "\n")
	for _, s := range summaries {
		report.WriteString(fmt.Sprintf("%-24s | %2d/%-4d | %10.2f | %10.2f | %10.2f | %10.2f | %7d | %9s | %9s | %9s | %9s\n",
			s.Name, s.Passed, s.Passed+s.Failed,
			float64(s.Go.WallTime.Microseconds())/1000.0,
			float64(s.Go.E2ETime.Microseconds())/1000.0,
			float64(s.Blood.WallTime.Microseconds())/1000.0,
			float64(s.Blood.E2ETime.Microseconds())/1000.0,
			s.Blood.Stages.distinctCommits(),
			mib(s.Go.MaxRSSBytes), mib(s.Blood.MaxRSSBytes),
			kib(s.Go.DBSizeBytes), kib(s.Blood.DBSizeBytes)))
	}
	report.WriteString("\n=== BLOOD PER-STAGE BREAKDOWN (ms) ===\n")
	report.WriteString(fmt.Sprintf("%-24s | %4s | %7s | %7s | %7s | %7s | %7s | %7s | %7s | %7s | %7s\n",
		"Dataset", "Reqs", "commits", "decomp", "decode", "redact", "variant", "sig_wr", "srch_pl", "srch_wr", "commit"))
	report.WriteString(strings.Repeat("-", 122) + "\n")
	for _, s := range summaries {
		st := s.Blood.Stages
		report.WriteString(fmt.Sprintf("%-24s | %4d | %7d | %7s | %7s | %7s | %7s | %7s | %7s | %7s | %7s\n",
			s.Name, st.Requests, st.distinctCommits(),
			ms(st.DecompressNS), ms(st.DecodeNS), ms(st.RedactNS),
			ms(st.VariantEncodeNS), ms(st.SignalWriteNS),
			ms(st.SearchPlanNS), ms(st.SearchWriteNS), ms(st.CommitNS)))
	}
	t.Log(report.String())
}

func TestOracleConcurrentDemo(t *testing.T) {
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
	reqs, _, err := loadDatasetRequests(repoRoot, "demo")
	if err != nil {
		t.Fatalf("load demo dataset: %v", err)
	}

	outDir := filepath.Join(repoRoot, "blood", "oracle", "out", "demo-concurrent")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", outDir, err)
	}

	// Sequential baseline for side-by-side comparison.
	goSeqDB := filepath.Join(outDir, "oracle_go_seq.duckdb")
	blSeqDB := filepath.Join(outDir, "actual_blood_seq.duckdb")
	goSeq, err := runGoIngestWithWorkers(ctx, goBin, goSeqDB, reqs, 1)
	if err != nil {
		t.Fatalf("go sequential demo failed: %v", err)
	}
	blSeq, err := runBloodIngestWithWorkers(ctx, bloodBin, blSeqDB, ddlDir, reqs, 1)
	if err != nil {
		t.Fatalf("blood sequential demo failed: %v", err)
	}

	// 8-way concurrent HTTP demo against both frozen Go main and live Blood supervisor.
	const concWorkers = 8
	goConcDB := filepath.Join(outDir, "oracle_go_concurrent.duckdb")
	blConcDB := filepath.Join(outDir, "actual_blood_concurrent.duckdb")
	goConc, err := runGoIngestWithWorkers(ctx, goBin, goConcDB, reqs, concWorkers)
	if err != nil {
		t.Fatalf("go concurrent demo failed: %v", err)
	}
	blConc, err := runBloodIngestWithWorkers(ctx, bloodBin, blConcDB, ddlDir, reqs, concWorkers)
	if err != nil {
		t.Fatalf("blood concurrent demo failed: %v", err)
	}

	catalogChecks := checkBloodPureCatalog(ctx, blConcDB)

	goSrv, err := startViewerServer(ctx, goBin, goConcDB)
	if err != nil {
		t.Fatalf("open go concurrent db with viewer: %v", err)
	}
	defer goSrv.stop()

	bloodSrv, err := startViewerServer(ctx, goBin, blConcDB)
	if err != nil {
		t.Fatalf("open blood concurrent db with viewer: %v", err)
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
	passed, failed := 0, 0
	for _, chk := range allChecks {
		if chk.Pass {
			passed++
			t.Logf("[PASS] %s (go=%d, blood=%d)", chk.Name, chk.GoRows, chk.BlRows)
		} else {
			failed++
			t.Errorf("[FAIL] %s: %s", chk.Name, chk.Detail)
		}
	}

	seqCommits := blSeq.Stages.distinctCommits()
	concCommits := blConc.Stages.distinctCommits()

	var report strings.Builder
	report.WriteString("\n=== DEMO SEQUENTIAL vs 8-WAY CONCURRENT HTTP ===\n")
	report.WriteString(fmt.Sprintf("%-18s | %-7s | %-10s | %-10s | %-10s | %-10s | %-22s | %-9s | %-9s | %-9s | %-9s\n",
		"Mode", "Checks", "Go HTTP ms", "Go E2E ms", "Bl HTTP ms", "Bl E2E ms", "Blood Commits", "Go RSS MB", "Bl RSS MB", "Go DB KB", "Bl DB KB"))
	report.WriteString(strings.Repeat("-", 154) + "\n")
	report.WriteString(fmt.Sprintf("%-18s | %7s | %10.2f | %10.2f | %10.2f | %10.2f | %-22s | %9s | %9s | %9s | %9s\n",
		"Sequential (1w)", "-",
		float64(goSeq.WallTime.Microseconds())/1000.0,
		float64(goSeq.E2ETime.Microseconds())/1000.0,
		float64(blSeq.WallTime.Microseconds())/1000.0,
		float64(blSeq.E2ETime.Microseconds())/1000.0,
		fmt.Sprintf("%d reqs -> %d commits", blSeq.Stages.Requests, seqCommits),
		mib(goSeq.MaxRSSBytes), mib(blSeq.MaxRSSBytes),
		kib(goSeq.DBSizeBytes), kib(blSeq.DBSizeBytes)))
	report.WriteString(fmt.Sprintf("%-18s | %2d/%-4d | %10.2f | %10.2f | %10.2f | %10.2f | %-22s | %9s | %9s | %9s | %9s\n",
		"Concurrent (8w)", passed, passed+failed,
		float64(goConc.WallTime.Microseconds())/1000.0,
		float64(goConc.E2ETime.Microseconds())/1000.0,
		float64(blConc.WallTime.Microseconds())/1000.0,
		float64(blConc.E2ETime.Microseconds())/1000.0,
		fmt.Sprintf("%d reqs -> %d commits", blConc.Stages.Requests, concCommits),
		mib(goConc.MaxRSSBytes), mib(blConc.MaxRSSBytes),
		kib(goConc.DBSizeBytes), kib(blConc.DBSizeBytes)))
	report.WriteString("\n=== DEMO BLOOD PER-STAGE BREAKDOWN (ms) ===\n")
	report.WriteString(fmt.Sprintf("%-18s | %4s | %7s | %7s | %7s | %7s | %7s | %7s | %7s | %7s | %7s\n",
		"Mode", "Reqs", "commits", "decomp", "decode", "redact", "variant", "sig_wr", "srch_pl", "srch_wr", "commit"))
	report.WriteString(strings.Repeat("-", 116) + "\n")
	for _, row := range []struct {
		mode string
		st   profileSums
	}{
		{"Sequential (1w)", blSeq.Stages},
		{"Concurrent (8w)", blConc.Stages},
	} {
		st := row.st
		report.WriteString(fmt.Sprintf("%-18s | %4d | %7d | %7s | %7s | %7s | %7s | %7s | %7s | %7s | %7s\n",
			row.mode, st.Requests, st.distinctCommits(),
			ms(st.DecompressNS), ms(st.DecodeNS), ms(st.RedactNS),
			ms(st.VariantEncodeNS), ms(st.SignalWriteNS),
			ms(st.SearchPlanNS), ms(st.SearchWriteNS), ms(st.CommitNS)))
	}
	t.Log(report.String())
}

func TestBloodPartialSuccess(t *testing.T) {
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
	outRoot := filepath.Join(repoRoot, "blood", "oracle", "out", "partial-success")
	if err := os.MkdirAll(outRoot, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	jsonReq, validTraceUUID, validSpanHex, err := buildPartialSuccessBatch()
	if err != nil {
		t.Fatalf("build partial success batch: %v", err)
	}
	protoReqs, err := jsonToProtoRequests([]otlpRequest{jsonReq}, false)
	if err != nil {
		t.Fatalf("convert partial success batch to proto: %v", err)
	}
	protoReq := protoReqs[0]

	cases := []struct {
		name string
		req  otlpRequest
	}{
		{name: "json", req: jsonReq},
		{name: "protobuf", req: protoReq},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dbPath := filepath.Join(outRoot, tc.name+".duckdb")
			removeDBFiles(dbPath)

			// Start Blood directly to inspect exact HTTP response body.
			cmd := execCommandBlood(ctx, bloodBin, dbPath, ddlDir)
			baseURL, cleanup, err := startBloodProcess(cmd)
			if err != nil {
				t.Fatalf("start blood: %v", err)
			}
			if err := waitForHTTP(ctx, baseURL+"/healthz", 15*time.Second); err != nil {
				cleanup()
				t.Fatalf("blood healthz: %v", err)
			}

			status, body, ct, err := postOTLP(ctx, &http.Client{Timeout: 30 * time.Second}, baseURL, tc.req)
			cleanup()
			if err != nil {
				t.Fatalf("POST partial batch: %v", err)
			}
			if status != http.StatusOK {
				t.Fatalf("expected HTTP 200, got %d: %s", status, string(body))
			}

			if tc.name == "json" {
				var resp struct {
					PartialSuccess struct {
						RejectedSpans json.Number `json:"rejectedSpans"`
						ErrorMessage  string      `json:"errorMessage"`
					} `json:"partialSuccess"`
				}
				if err := json.Unmarshal(body, &resp); err != nil {
					t.Fatalf("decode JSON partialSuccess: %v (body=%s)", err, string(body))
				}
				if resp.PartialSuccess.RejectedSpans.String() != "2" {
					t.Fatalf("expected rejectedSpans=2, got %q (body=%s)", resp.PartialSuccess.RejectedSpans.String(), string(body))
				}
			} else {
				if !strings.Contains(ct, "application/x-protobuf") {
					t.Fatalf("expected protobuf Content-Type, got %q", ct)
				}
				resp := ptraceotlp.NewExportResponse()
				if err := resp.UnmarshalProto(body); err != nil {
					t.Fatalf("unmarshal protobuf ExportResponse: %v", err)
				}
				if got := resp.PartialSuccess().RejectedSpans(); got != 2 {
					t.Fatalf("expected rejected_spans=2 in protobuf response, got %d", got)
				}
			}

			// Verify stored rows using unmodified Go viewer.
			srv, err := startViewerServer(ctx, goBin, dbPath)
			if err != nil {
				t.Fatalf("open blood db with go viewer: %v", err)
			}
			defer srv.stop()

			res, err := srv.querySQL(ctx, `select trace_id::varchar as trace_id, span_id::varchar as span_id, name from spans`, 20)
			if err != nil {
				t.Fatalf("query spans: %v", err)
			}
			if len(res.Rows) != 1 {
				t.Fatalf("expected exactly 1 valid span stored, got %d: %v", len(res.Rows), res.Rows)
			}
			gotTrace := fmt.Sprint(res.Rows[0][0])
			gotSpan := fmt.Sprint(res.Rows[0][1])
			gotName := fmt.Sprint(res.Rows[0][2])
			if gotTrace != validTraceUUID {
				t.Fatalf("expected trace_id %s, got %s", validTraceUUID, gotTrace)
			}
			if gotName != "valid-span" {
				t.Fatalf("expected span name valid-span, got %s", gotName)
			}
			if gotSpan == "0" || gotSpan == "" {
				t.Fatalf("unexpected zero span_id (expected hex %s)", validSpanHex)
			}
			zeroRes, err := srv.querySQL(ctx, `select count(*)::varchar from spans where trace_id = '00000000-0000-0000-0000-000000000000'::uuid or span_id = 0::ubigint`, 10)
			if err != nil || len(zeroRes.Rows) != 1 || fmt.Sprint(zeroRes.Rows[0][0]) != "0" {
				t.Fatalf("found zero trace_id/span_id rows: %v (err=%v)", zeroRes.Rows, err)
			}
		})
	}
}
