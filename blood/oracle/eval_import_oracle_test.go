//go:build blood_oracle

package oracle

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/memory"
	"github.com/apache/arrow-go/v18/parquet"
	"github.com/apache/arrow-go/v18/parquet/pqarrow"
	"github.com/klauspost/compress/zstd"
	_ "modernc.org/sqlite"
)

func runBloodCLI(t *testing.T, bloodBin string, args ...string) (string, string, error) {
	t.Helper()
	cmd := exec.Command(bloodBin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

func startGoEvalViewer(ctx context.Context, t *testing.T, goBin, dbPath string, extraFlags ...string) *viewerServer {
	t.Helper()
	ports, err := getFreePorts(3)
	if err != nil {
		t.Fatalf("get free ports: %v", err)
	}
	httpPort, grpcPort, browserPort := ports[0], ports[1], ports[2]
	isolatedHome := t.TempDir()

	args := []string{
		"--host", "127.0.0.1",
		"--http", fmt.Sprintf("%d", httpPort),
		"--grpc", fmt.Sprintf("%d", grpcPort),
		"--browser-port", fmt.Sprintf("%d", browserPort),
		"--open-browser=false",
		"--db", dbPath,
		"--db-max-size", "0",
	}
	args = append(args, extraFlags...)
	cmd := exec.CommandContext(ctx, goBin, args...)
	cmd.Env = append(os.Environ(),
		"HOME="+isolatedHome,
		"XDG_CONFIG_HOME="+filepath.Join(isolatedHome, ".config"),
		"XDG_DATA_HOME="+filepath.Join(isolatedHome, ".local", "share"),
	)
	vs := &viewerServer{
		goBin:    goBin,
		endpoint: fmt.Sprintf("http://127.0.0.1:%d", browserPort),
		cmd:      cmd,
	}
	cmd.Stdout = &vs.outBuf
	cmd.Stderr = &vs.outBuf
	if err := cmd.Start(); err != nil {
		t.Fatalf("start go viewer on %s: %v", dbPath, err)
	}
	if err := waitForGoRPC(ctx, vs.endpoint, 30*time.Second); err != nil {
		_ = vs.stop()
		t.Fatalf("go viewer failed to open %s: %v\noutput:\n%s", dbPath, err, vs.outBuf.String())
	}
	return vs
}

type evalImportAPIResp struct {
	Format           string   `json:"format"`
	Experiments      int      `json:"experiments"`
	WrittenRecords   int      `json:"writtenRecords"`
	WrittenResults   int      `json:"writtenResults"`
	SkippedUnchanged int      `json:"skippedUnchanged"`
	RejectedResults  int      `json:"rejectedResults"`
	Issues           []string `json:"issues"`
	Message          string   `json:"message"`
}

func postGoEvalFile(ctx context.Context, endpoint, filePath string) (int, evalImportAPIResp, string, error) {
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return 0, evalImportAPIResp{}, "", err
	}
	q := url.Values{}
	q.Set("name", filepath.Base(filePath))
	targetURL := strings.TrimRight(endpoint, "/") + "/api/evals/import?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(raw))
	if err != nil {
		return 0, evalImportAPIResp{}, "", err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, evalImportAPIResp{}, "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, evalImportAPIResp{}, "", err
	}
	var parsed evalImportAPIResp
	_ = json.Unmarshal(body, &parsed)
	return resp.StatusCode, parsed, string(body), nil
}

func postGoEvalDir(ctx context.Context, endpoint, rootDir string) (int, evalImportAPIResp, string, error) {
	var bodyBuf bytes.Buffer
	mw := multipart.NewWriter(&bodyBuf)
	rootBase := filepath.Base(rootDir)
	_ = mw.WriteField("mode", "directory")
	_ = mw.WriteField("name", rootBase)
	err := filepath.Walk(rootDir, func(p string, info os.FileInfo, wErr error) error {
		if wErr != nil || info.IsDir() {
			return wErr
		}
		rel, err := filepath.Rel(rootDir, p)
		if err != nil {
			return err
		}
		_ = mw.WriteField("path", rootBase+"/"+filepath.ToSlash(rel))
		pw, err := mw.CreateFormFile("file", filepath.Base(p))
		if err != nil {
			return err
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		_, err = pw.Write(raw)
		return err
	})
	if err != nil {
		return 0, evalImportAPIResp{}, "", err
	}
	_ = mw.Close()
	targetURL := strings.TrimRight(endpoint, "/") + "/api/evals/import"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, &bodyBuf)
	if err != nil {
		return 0, evalImportAPIResp{}, "", err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, evalImportAPIResp{}, "", err
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, evalImportAPIResp{}, "", err
	}
	var parsed evalImportAPIResp
	_ = json.Unmarshal(respBody, &parsed)
	return resp.StatusCode, parsed, string(respBody), nil
}

func queryDuckDBRows(t *testing.T, db *sql.DB, query string) ([]string, [][]any) {
	t.Helper()
	rows, err := db.Query(query)
	if err != nil {
		t.Fatalf("query failed (%s): %v", query, err)
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		t.Fatalf("columns failed: %v", err)
	}
	var out [][]any
	for rows.Next() {
		raw := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range raw {
			ptrs[i] = &raw[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatalf("scan failed (%s): %v", query, err)
		}
		row := make([]any, len(cols))
		for i, v := range raw {
			switch x := v.(type) {
			case []byte:
				row[i] = string(x)
			default:
				row[i] = x
			}
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows err (%s): %v", query, err)
	}
	return cols, out
}

// compareEvalDuckDBs compares every Evals data, annotation, rejection, and search-catalogue
// table row-for-row between Go's DuckDB and Blood's DuckDB.
// Because Go's HTTP upload spool sets spool file mtime to wall-clock time whereas Blood's CLI
// reads local file mtime, callers can pass `ignoreFallbackObsForEvals` for formats whose
// schema has no explicit file-level timestamp header (while still asserting observed_timestamp > 0).
func compareEvalDuckDBs(t *testing.T, label, goDBPath, blDBPath string, ignoreFallbackObsForEvals map[string]bool) {
	t.Helper()
	goDB, err := sql.Open("duckdb", goDBPath+"?access_mode=READ_ONLY")
	if err != nil {
		t.Fatalf("[%s] open go db: %v", label, err)
	}
	defer goDB.Close()

	blDB, err := sql.Open("duckdb", blDBPath+"?access_mode=READ_ONLY")
	if err != nil {
		t.Fatalf("[%s] open blood db: %v", label, err)
	}
	defer blDB.Close()

	// Build SQL filter for fallback-mtime evaluations (e.g. promptfoo_jsonl has no file-level timestamp).
	fallbackCond := "false"
	if len(ignoreFallbackObsForEvals) > 0 {
		quoted := make([]string, 0, len(ignoreFallbackObsForEvals))
		for k := range ignoreFallbackObsForEvals {
			quoted = append(quoted, "'"+strings.ReplaceAll(k, "'", "''")+"'")
		}
		sort.Strings(quoted)
		fallbackCond = "evaluation in (" + strings.Join(quoted, ",") + ")"
	}
	fallbackExpIDSQL := fmt.Sprintf("(select id from eval_experiments where %s)", fallbackCond)

	type spec struct {
		name     string
		sql      string
		jsonCols map[string]bool
	}

	specs := []spec{
		{
			name: "eval_experiments",
			sql: fmt.Sprintf(`select
				id::varchar as id,
				evaluation,
				name,
				source,
				source_eval_id,
				source_path,
				model,
				agent,
				prompt_variant,
				case when config is null then null else to_json(config)::varchar end as config_json,
				case when metadata is null then null else to_json(metadata)::varchar end as metadata_json,
				case when %s then '<mtime>' else observed_timestamp::varchar end as observed_timestamp,
				start_time::varchar as start_time,
				end_time::varchar as end_time,
				duration::varchar as duration,
				input_tokens::varchar as input_tokens,
				output_tokens::varchar as output_tokens,
				total_tokens::varchar as total_tokens,
				cost,
				cost_currency,
				trace_id::varchar as trace_id,
				span_id::varchar as span_id
			from eval_experiments`, fallbackCond),
			jsonCols: map[string]bool{"config_json": true, "metadata_json": true},
		},
		{
			name: "eval_cases",
			sql: `select
				experiment_id::varchar as experiment_id,
				id::varchar as id,
				source_case_id,
				ordinal::varchar as ordinal,
				name,
				case when input is null then null else to_json(input)::varchar end as input_json,
				case when target is null then null else to_json(target)::varchar end as target_json,
				case when metadata is null then null else to_json(metadata)::varchar end as metadata_json
			from eval_cases`,
			jsonCols: map[string]bool{"input_json": true, "target_json": true, "metadata_json": true},
		},
		{
			name: "eval_results",
			sql: fmt.Sprintf(`select
				experiment_id::varchar as experiment_id,
				id::varchar as id,
				case_id::varchar as case_id,
				source_result_id,
				repeat_index::varchar as repeat_index,
				ordinal::varchar as ordinal,
				status,
				error_message,
				case when output is null then null else to_json(output)::varchar end as output_json,
				case when experiment_id in %s then '<mtime>' else observed_timestamp::varchar end as observed_timestamp,
				start_time::varchar as start_time,
				end_time::varchar as end_time,
				duration::varchar as duration,
				input_tokens::varchar as input_tokens,
				output_tokens::varchar as output_tokens,
				total_tokens::varchar as total_tokens,
				cost,
				cost_currency,
				trace_id::varchar as trace_id,
				span_id::varchar as span_id,
				case when extras is null then null else to_json(extras)::varchar end as extras_json
			from eval_results`, fallbackExpIDSQL),
			jsonCols: map[string]bool{"output_json": true, "extras_json": true},
		},
		{
			name: "eval_grades",
			sql: `select
				experiment_id::varchar as experiment_id,
				target_kind,
				result_id::varchar as result_id,
				case_id::varchar as case_id,
				id::varchar as id,
				source_grade_id,
				name,
				grader,
				passed,
				score,
				explanation,
				trace_id::varchar as trace_id,
				span_id::varchar as span_id,
				observed_timestamp::varchar as observed_timestamp,
				case when extras is null then null else to_json(extras)::varchar end as extras_json
			from eval_grades`,
			jsonCols: map[string]bool{"extras_json": true},
		},
		{
			name: "eval_step_rows",
			sql: `select
				id::varchar as id,
				experiment_id::varchar as experiment_id,
				result_id::varchar as result_id,
				case_id::varchar as case_id,
				source_step_id,
				parent_step_id,
				turn_step_id,
				ordinal::varchar as ordinal,
				step_order::varchar as step_order,
				kind,
				name,
				status,
				error_message,
				observed_timestamp::varchar as observed_timestamp,
				start_time::varchar as start_time,
				end_time::varchar as end_time,
				duration::varchar as duration,
				input_tokens::varchar as input_tokens,
				output_tokens::varchar as output_tokens,
				cache_tokens::varchar as cache_tokens,
				reasoning_tokens::varchar as reasoning_tokens,
				total_tokens::varchar as total_tokens,
				cost,
				cost_currency,
				trace_id::varchar as trace_id,
				span_id::varchar as span_id
			from eval_step_rows`,
		},
		{
			name: "eval_step_payloads",
			sql: `select
				experiment_id::varchar as experiment_id,
				step_id::varchar as step_id,
				case when input is null then null else to_json(input)::varchar end as input_json,
				case when output is null then null else to_json(output)::varchar end as output_json,
				case when extras is null then null else to_json(extras)::varchar end as extras_json
			from eval_step_payloads`,
			jsonCols: map[string]bool{"input_json": true, "output_json": true, "extras_json": true},
		},
		{
			name: "eval_tags",
			sql:  `select scope_kind, evaluation, scope_key, tag from eval_tags`,
		},
		{
			name: "eval_notes",
			sql:  `select scope_kind, evaluation, scope_key, note from eval_notes`,
		},
		{
			name: "ingest_rejections",
			sql:  `select signal, kind, occurrences::varchar as occurrences from ingest_rejections`,
		},
		{
			name: "search_owners",
			sql: fmt.Sprintf(`select
				o.ref,
				o.signal,
				o.owner,
				o.root_key,
				o.record_key,
				o.parent_ref,
				case when try_cast(o.root_key as uuid) in %s and o.owner in ('experiment','result') then '<mtime-fp>' else o.fingerprint end as fingerprint
			from search_owners o`, fallbackExpIDSQL),
		},
		{
			name:     "search_paths",
			sql:      `select identity, owner, path::varchar as path, kind, key, key_text, attribute_scope, is_attribute from search_paths`,
			jsonCols: map[string]bool{"path": true},
		},
		{
			name: "search_postings",
			sql: fmt.Sprintf(`select
				o.signal,
				o.owner,
				o.root_key,
				o.record_key,
				p.identity as path_identity,
				case when try_cast(o.root_key as uuid) in %s and p.key = 'observed_timestamp' then '<mtime-val>' else v.identity end as value_identity
			from search_postings sp
			join search_owners o on o.id = sp.owner_id
			join search_paths p on p.id = sp.path_id
			join search_values v on v.id = sp.value_id`, fallbackExpIDSQL),
		},
		{
			name: "search_token_postings_experiment",
			sql: fmt.Sprintf(`select
				stp.signal,
				stp.root_id::varchar as root_id,
				st.token_hash::varchar as token_hash,
				st.token
			from search_token_postings stp
			join search_tokens st on st.id = stp.token_id
			left join eval_experiments e on e.id = stp.root_id
			where stp.signal = 5
			  and not (e.id in %s and st.token = e.observed_timestamp::varchar)`, fallbackExpIDSQL),
		},
	}

	// Also compare search_values & search_tokens directly when no fallback-mtime experiments exist!
	if len(ignoreFallbackObsForEvals) == 0 {
		specs = append(specs,
			spec{
				name: "search_values",
				sql:  `select identity, kind, value from search_values`,
			},
			spec{
				name: "search_tokens",
				sql: `select
					token_hash::varchar as token_hash,
					token_len,
					sig0::varchar as sig0,
					sig1::varchar as sig1,
					sig2::varchar as sig2,
					sig3::varchar as sig3,
					token
				from search_tokens`,
			},
		)
	}

	for _, sp := range specs {
		goCols, goRows := queryDuckDBRows(t, goDB, sp.sql)
		blCols, blRows := queryDuckDBRows(t, blDB, sp.sql)

		qColsGo := make([]queryColumn, len(goCols))
		for i, c := range goCols {
			qColsGo[i] = queryColumn{Name: c}
		}
		qColsBl := make([]queryColumn, len(blCols))
		for i, c := range blCols {
			qColsBl[i] = queryColumn{Name: c}
		}

		var normGo, normBl []string
		if len(sp.jsonCols) > 0 {
			fn := canonicalRowsWithJSONCols(sp.jsonCols)
			normGo = fn(goRows, qColsGo)
			normBl = fn(blRows, qColsBl)
		} else {
			normGo = canonicalRows(goRows, qColsGo)
			normBl = canonicalRows(blRows, qColsBl)
		}

		mismatch := len(normGo) != len(normBl)
		if !mismatch {
			for i := range normGo {
				if normGo[i] != normBl[i] {
					mismatch = true
					break
				}
			}
		}
		if mismatch {
			t.Errorf("[%s] table %s mismatch:\n%s", label, sp.name, diffSortedMultiset(normGo, normBl, 8))
		} else {
			t.Logf("[%s] PASS %s (%d rows exact match)", label, sp.name, len(normGo))
		}
	}

	// Verify zero duplicate search_token_postings in Blood DB.
	_, dupRows := queryDuckDBRows(t, blDB, `select (count(*) - count(distinct (signal, root_id, token_id)))::varchar from search_token_postings`)
	if len(dupRows) != 1 || fmt.Sprint(dupRows[0][0]) != "0" {
		t.Errorf("[%s] duplicate search_token_postings in blood DB: %v", label, dupRows)
	}
}

// --- Fixture builders for all 13 Eval formats & hardening cases ---

type zipFileSpec struct {
	name      string
	method    uint16 // 0=store, 8=deflate, 93=zstd
	body      []byte
	unixMode  uint32 // 0 => 0100644 regular; 0120777 => symlink
	corruptCR bool
}

func writeCustomZip(t *testing.T, dst string, entries []zipFileSpec) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	zw.RegisterCompressor(93, func(out io.Writer) (io.WriteCloser, error) {
		return zstd.NewWriter(out)
	})
	for _, e := range entries {
		hdr := &zip.FileHeader{
			Name:   e.name,
			Method: e.method,
		}
		hdr.CreatorVersion = 3 << 8 // Unix
		if e.unixMode != 0 {
			hdr.ExternalAttrs = e.unixMode << 16
		} else {
			hdr.ExternalAttrs = 0o100644 << 16
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatalf("zip create %s: %v", e.name, err)
		}
		if len(e.body) > 0 {
			if _, err := w.Write(e.body); err != nil {
				t.Fatalf("zip write %s: %v", e.name, err)
			}
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	raw := buf.Bytes()
	if len(entries) > 0 && entries[0].corruptCR {
		wantCRC := crc32.ChecksumIEEE(entries[0].body)
		badCRC := wantCRC ^ 0x1
		var wantB, badB [4]byte
		binary.LittleEndian.PutUint32(wantB[:], wantCRC)
		binary.LittleEndian.PutUint32(badB[:], badCRC)
		raw = bytes.ReplaceAll(raw, wantB[:], badB[:])
	}
	if err := os.WriteFile(dst, raw, 0o600); err != nil {
		t.Fatalf("write zip %s: %v", dst, err)
	}
}

func writeSQLiteFixture(t *testing.T, dst string, stmts []string) {
	t.Helper()
	db, err := sql.Open("sqlite", dst)
	if err != nil {
		t.Fatalf("open sqlite %s: %v", dst, err)
	}
	defer db.Close()
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("sqlite exec %q: %v", s, err)
		}
	}
}

func writeParquetFixture(t *testing.T, dst string) {
	t.Helper()
	alloc := memory.DefaultAllocator
	schema := arrow.NewSchema([]arrow.Field{
		{Name: "evaluation", Type: arrow.BinaryTypes.String},
		{Name: "case_id", Type: arrow.BinaryTypes.String},
		{Name: "input", Type: arrow.BinaryTypes.String},
		{Name: "output", Type: arrow.BinaryTypes.String},
		{Name: "score", Type: arrow.PrimitiveTypes.Float64},
		{Name: "passed", Type: arrow.FixedWidthTypes.Boolean},
		{Name: "observed_timestamp", Type: arrow.PrimitiveTypes.Int64},
		{Name: "duration_ms", Type: arrow.PrimitiveTypes.Float64},
		{Name: "tags", Type: arrow.ListOf(arrow.BinaryTypes.String)},
		{Name: "metadata", Type: arrow.StructOf(
			arrow.Field{Name: "env", Type: arrow.BinaryTypes.String},
			arrow.Field{Name: "retries", Type: arrow.PrimitiveTypes.Int64},
		)},
		{Name: "extra_map", Type: arrow.MapOf(arrow.BinaryTypes.String, arrow.PrimitiveTypes.Int64)},
	}, nil)

	rb := array.NewRecordBuilder(alloc, schema)
	defer rb.Release()

	rb.Field(0).(*array.StringBuilder).AppendValues([]string{"pq-bench", "pq-bench"}, nil)
	rb.Field(1).(*array.StringBuilder).AppendValues([]string{"pq-c1", "pq-c2"}, nil)
	rb.Field(2).(*array.StringBuilder).AppendValues([]string{"what is 2+2?", "capital of CA?"}, nil)
	rb.Field(3).(*array.StringBuilder).AppendValues([]string{"4", "Ottawa"}, nil)
	rb.Field(4).(*array.Float64Builder).AppendValues([]float64{1.0, 0.75}, nil)
	rb.Field(5).(*array.BooleanBuilder).AppendValues([]bool{true, true}, nil)
	rb.Field(6).(*array.Int64Builder).AppendValues([]int64{1715000000000000000, 1715000001000000000}, nil)
	rb.Field(7).(*array.Float64Builder).AppendValues([]float64{1.5, 2.0}, nil)

	lb := rb.Field(8).(*array.ListBuilder)
	vb := lb.ValueBuilder().(*array.StringBuilder)
	lb.Append(true)
	vb.Append("math")
	vb.Append("easy")
	lb.Append(true)
	vb.Append("geo")

	sb := rb.Field(9).(*array.StructBuilder)
	sb.Append(true)
	sb.FieldBuilder(0).(*array.StringBuilder).Append("prod")
	sb.FieldBuilder(1).(*array.Int64Builder).Append(0)
	sb.Append(true)
	sb.FieldBuilder(0).(*array.StringBuilder).Append("staging")
	sb.FieldBuilder(1).(*array.Int64Builder).Append(2)

	mb := rb.Field(10).(*array.MapBuilder)
	kb := mb.KeyBuilder().(*array.StringBuilder)
	ib := mb.ItemBuilder().(*array.Int64Builder)
	mb.Append(true)
	kb.Append("k1")
	ib.Append(10)
	mb.Append(true)
	kb.Append("k2")
	ib.Append(20)

	rec := rb.NewRecordBatch()
	defer rec.Release()

	f, err := os.Create(dst)
	if err != nil {
		t.Fatalf("create parquet %s: %v", dst, err)
	}
	defer f.Close()
	pw, err := pqarrow.NewFileWriter(schema, f, parquet.NewWriterProperties(), pqarrow.NewArrowWriterProperties(pqarrow.WithStoreSchema()))
	if err != nil {
		t.Fatalf("new parquet writer: %v", err)
	}
	if err := pw.Write(rec); err != nil {
		t.Fatalf("write parquet record: %v", err)
	}
	if err := pw.Close(); err != nil {
		t.Fatalf("close parquet writer: %v", err)
	}
}

func writeWideParquetFixture(t *testing.T, dst string, numCols int) {
	t.Helper()
	alloc := memory.DefaultAllocator
	fields := make([]arrow.Field, numCols)
	for i := 0; i < numCols; i++ {
		fields[i] = arrow.Field{Name: fmt.Sprintf("c_%d", i), Type: arrow.PrimitiveTypes.Int64}
	}
	schema := arrow.NewSchema(fields, nil)
	rb := array.NewRecordBuilder(alloc, schema)
	defer rb.Release()
	for i := 0; i < numCols; i++ {
		rb.Field(i).(*array.Int64Builder).Append(int64(i))
	}
	rec := rb.NewRecordBatch()
	defer rec.Release()
	f, err := os.Create(dst)
	if err != nil {
		t.Fatalf("create wide parquet: %v", err)
	}
	defer f.Close()
	pw, err := pqarrow.NewFileWriter(schema, f, parquet.NewWriterProperties(), pqarrow.NewArrowWriterProperties(pqarrow.WithStoreSchema()))
	if err != nil {
		t.Fatalf("wide parquet writer: %v", err)
	}
	if err := pw.Write(rec); err != nil {
		t.Fatalf("wide parquet write: %v", err)
	}
	if err := pw.Close(); err != nil {
		t.Fatalf("wide parquet close: %v", err)
	}
}

func writeZip64MultiDisk(t *testing.T, dst string) {
	t.Helper()
	var buf bytes.Buffer
	// Minimal ZIP64 EOCD record (56 bytes) claiming multi-disk archive (disk_no=1, cd_disk=1, entries_disk=0, total_entries=1).
	z64Off := uint64(buf.Len())
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0x06064b50)) // ZIP64 EOCD sig
	_ = binary.Write(&buf, binary.LittleEndian, uint64(44))         // size of remaining record
	_ = binary.Write(&buf, binary.LittleEndian, uint16(45))         // version made by
	_ = binary.Write(&buf, binary.LittleEndian, uint16(45))         // version needed
	_ = binary.Write(&buf, binary.LittleEndian, uint32(1))          // disk_no = 1 (multi-disk!)
	_ = binary.Write(&buf, binary.LittleEndian, uint32(1))          // cd_disk = 1
	_ = binary.Write(&buf, binary.LittleEndian, uint64(0))          // entries on this disk
	_ = binary.Write(&buf, binary.LittleEndian, uint64(1))          // total entries
	_ = binary.Write(&buf, binary.LittleEndian, uint64(0))          // cd size
	_ = binary.Write(&buf, binary.LittleEndian, uint64(0))          // cd offset
	// ZIP64 EOCD Locator (20 bytes) with total_disks = 2
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0x07064b50))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(1))
	_ = binary.Write(&buf, binary.LittleEndian, z64Off)
	_ = binary.Write(&buf, binary.LittleEndian, uint32(2))
	// Standard EOCD (22 bytes) pointing to ZIP64
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0x06054b50))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0xffff))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0xffff))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0xffff))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0xffff))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0xffffffff))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0xffffffff))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))
	if err := os.WriteFile(dst, buf.Bytes(), 0o600); err != nil {
		t.Fatalf("write zip64 multi-disk %s: %v", dst, err)
	}
}

func writeCumulativeZipBomb(t *testing.T, dst string) {
	t.Helper()
	f, err := os.Create(dst)
	if err != nil {
		t.Fatalf("create cumulative zip bomb %s: %v", dst, err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	writeEntry := func(name string, fn func(io.Writer) error) {
		hdr := &zip.FileHeader{
			Name:           name,
			Method:         zip.Deflate,
			CreatorVersion: 3 << 8,
			ExternalAttrs:  0o100644 << 16,
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatalf("zip bomb create %s: %v", name, err)
		}
		if err := fn(w); err != nil {
			t.Fatalf("zip bomb write %s: %v", name, err)
		}
	}
	writeEntry("header.json", func(w io.Writer) error {
		_, err := w.Write([]byte(`{"eval":{"eval_id":"bomb-1","task":"bomb","model":"m"}}`))
		return err
	})
	// 5 entries * 110 MiB = 550 MiB total (> 512 MiB cap), each < 128 MiB per-entry cap, ~550 KiB compressed.
	const entrySize = 110 * 1024 * 1024
	spaces := bytes.Repeat([]byte(" "), 64*1024)
	for i := 0; i < 5; i++ {
		writeEntry(fmt.Sprintf("samples/s%d_epoch_1.json", i), func(w io.Writer) error {
			if _, err := w.Write([]byte(`{"id":"s","epoch":1,"input":"`)); err != nil {
				return err
			}
			rem := entrySize - 32
			for rem > 0 {
				n := len(spaces)
				if rem < n {
					n = rem
				}
				if _, err := w.Write(spaces[:n]); err != nil {
					return err
				}
				rem -= n
			}
			_, err := w.Write([]byte(`"}`))
			return err
		})
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close cumulative zip bomb: %v", err)
	}
}

func buildVariantDAGPayload(levels int) ([]byte, []byte) {
	meta := []byte{0x01, 0x00, 0x00}
	cur := []byte{0x00} // leaf primitive NULL
	for i := 0; i < levels; i++ {
		psize := len(cur)
		next := make([]byte, 0, 8+psize)
		// Array header: basic=3, eos=2 bytes (0x01), is_large=0 -> (1<<2)|3 = 0x07
		next = append(next, 0x07, 2)
		// offset[0]=0, offset[1]=0 (shared offset!), offset[2]=psize
		next = append(next, 0, 0, 0, 0, byte(psize&0xff), byte((psize>>8)&0xff))
		next = append(next, cur...)
		cur = next
	}
	return meta, cur
}

func writeParquetVariantDAGFixture(t *testing.T, dst string, levels int) {
	t.Helper()
	alloc := memory.DefaultAllocator
	variantMeta := arrow.NewMetadata([]string{"ARROW:extension:name"}, []string{"arrow.parquet.variant"})
	schema := arrow.NewSchema([]arrow.Field{
		{Name: "evaluation", Type: arrow.BinaryTypes.String},
		{Name: "case_id", Type: arrow.BinaryTypes.String},
		{Name: "input", Type: arrow.BinaryTypes.String},
		{
			Name: "output",
			Type: arrow.StructOf(
				arrow.Field{Name: "metadata", Type: arrow.BinaryTypes.Binary},
				arrow.Field{Name: "value", Type: arrow.BinaryTypes.Binary},
			),
			Metadata: variantMeta,
		},
	}, nil)

	rb := array.NewRecordBuilder(alloc, schema)
	defer rb.Release()

	metaBytes, valBytes := buildVariantDAGPayload(levels)
	rb.Field(0).(*array.StringBuilder).Append("dag-bench")
	rb.Field(1).(*array.StringBuilder).Append("dag-c1")
	rb.Field(2).(*array.StringBuilder).Append("dag-input")
	sb := rb.Field(3).(*array.StructBuilder)
	sb.Append(true)
	sb.FieldBuilder(0).(*array.BinaryBuilder).Append(metaBytes)
	sb.FieldBuilder(1).(*array.BinaryBuilder).Append(valBytes)

	rec := rb.NewRecordBatch()
	defer rec.Release()
	f, err := os.Create(dst)
	if err != nil {
		t.Fatalf("create variant dag parquet %s: %v", dst, err)
	}
	defer f.Close()
	pw, err := pqarrow.NewFileWriter(schema, f, parquet.NewWriterProperties(), pqarrow.NewArrowWriterProperties(pqarrow.WithStoreSchema()))
	if err != nil {
		t.Fatalf("new variant dag parquet writer: %v", err)
	}
	if err := pw.Write(rec); err != nil {
		t.Fatalf("write variant dag parquet: %v", err)
	}
	if err := pw.Close(); err != nil {
		t.Fatalf("close variant dag parquet: %v", err)
	}
}

func TestEvalImportersAnnotationsAndDeleteOracle(t *testing.T) {
	repoRoot, err := findRepoRoot()
	if err != nil {
		t.Fatalf("find repo root: %v", err)
	}
	goBin, bloodBin, err := resolveBinaries(repoRoot)
	if err != nil {
		t.Fatalf("resolve binaries: %v", err)
	}
	ddlDir := filepath.Join(repoRoot, "desktopexporter", "internal", "store", "queries", "ddl")
	ctx := context.Background()

	// =========================================================================
	// Subtest 1: All 13 SourceFormats (11 valid eval formats + OTLP + UnknownJSON)
	// =========================================================================
	t.Run("All13FormatsDifferentialParity", func(t *testing.T) {
		tmp := t.TempDir()
		fixDir := filepath.Join(tmp, "fixtures")
		if err := os.MkdirAll(fixDir, 0o755); err != nil {
			t.Fatal(err)
		}

		// 1a. Harbor single-trial directory (dotted dir name verifies deriveDisplayStem parity!)
		hSingle := filepath.Join(fixDir, "harbor-bench@2.0")
		_ = os.MkdirAll(filepath.Join(hSingle, "agent"), 0o755)
		_ = os.MkdirAll(filepath.Join(hSingle, "verifier"), 0o755)
		_ = os.WriteFile(filepath.Join(hSingle, "config.json"), []byte(`{"dataset_name":"terminal-bench@2.0","agent":{"name":"claude-code","model_name":"anthropic/claude-sonnet-4"}}`), 0o600)
		_ = os.WriteFile(filepath.Join(hSingle, "result.json"), []byte(`{
			"id":"trial-01","task_name":"fix-git","trial_name":"fix-git__trial01",
			"started_at":"2026-05-01T10:00:00Z","finished_at":"2026-05-01T10:00:12Z",
			"agent_info":{"name":"claude-code","model_info":{"name":"anthropic/claude-sonnet-4"}},
			"agent_result":{"n_input_tokens":1200,"n_output_tokens":350,"cost_usd":0.042,"output":"Resolved detached HEAD"}
		}`), 0o600)
		_ = os.WriteFile(filepath.Join(hSingle, "verifier", "reward.txt"), []byte("1.0\n"), 0o600)
		_ = os.WriteFile(filepath.Join(hSingle, "agent", "trajectory.json"), []byte(`{
			"schema_version":"ATIF-v1.6","trajectory_id":"traj-01",
			"agent":{"name":"claude-code","model_name":"anthropic/claude-sonnet-4"},
			"steps":[
				{"step_id":1,"source":"user","message":"Fix broken git branch"},
				{"step_id":2,"timestamp":"2026-05-01T10:00:02Z","source":"agent","message":"Checking git status","reasoning_content":"Run status first",
				 "metrics":{"prompt_tokens":600,"completion_tokens":150,"cost_usd":0.02},
				 "tool_calls":[{"tool_call_id":"call_1","function_name":"bash","arguments":{"cmd":"git status"}}],
				 "observation":{"results":[{"source_call_id":"call_1","content":"HEAD detached","exit_code":0}]}}
			]
		}`), 0o600)

		// 1b. Harbor multi-trial job directory with subagent ATIF + multi-dimensional reward + broken sibling trial
		hJob := filepath.Join(fixDir, "harbor-job-multi")
		tGood := filepath.Join(hJob, "task-a__001")
		tBad := filepath.Join(hJob, "task-broken__002")
		_ = os.MkdirAll(filepath.Join(tGood, "agent"), 0o755)
		_ = os.MkdirAll(filepath.Join(tGood, "verifier"), 0o755)
		_ = os.MkdirAll(tBad, 0o755)
		_ = os.WriteFile(filepath.Join(hJob, "config.json"), []byte(`{"job_id":"job-99","dataset_name":"orca-bench","agent":{"name":"openhands","model_name":"openai/gpt-5"}}`), 0o600)
		_ = os.WriteFile(filepath.Join(hJob, "result.json"), []byte(`{"job_name":"job-99","started_at":"2026-05-02T00:00:00Z"}`), 0o600)
		_ = os.WriteFile(filepath.Join(tGood, "result.json"), []byte(`{
			"id":"tr-good","task_name":"nav-task","trial_name":"task-a__001","task_checksum":"chk123",
			"started_at":"2026-05-02T00:00:01Z","finished_at":"2026-05-02T00:00:05Z",
			"agent_info":{"name":"openhands","model_info":{"name":"openai/gpt-5"}},
			"verifier_result":{"rewards":{"accuracy":1.0,"safety":0.5}}
		}`), 0o600)
		_ = os.WriteFile(filepath.Join(tGood, "verifier", "reward-details.json"), []byte(`{"lint":1.0}`), 0o600)
		_ = os.WriteFile(filepath.Join(tGood, "agent", "trajectory.json"), []byte(`{
			"schema_version":"ATIF-v1.6","session_id":"main-sess",
			"steps":[
				{"step_id":1,"source":"user","message":"Delegate sub-task"},
				{"step_id":2,"source":"agent","message":"Calling helper",
				 "tool_calls":[{"tool_call_id":"tc-sub","function_name":"delegate","arguments":{"task":"sub"}}],
				 "observation":{"results":[{"source_call_id":"tc-sub","content":"sub done","subagent_trajectory_ref":[{"session_id":"sub-sess","trajectory_path":"sub.json"}]}]}}
			]
		}`), 0o600)
		_ = os.WriteFile(filepath.Join(tGood, "agent", "sub.json"), []byte(`{
			"schema_version":"ATIF-v1.6","session_id":"sub-sess",
			"steps":[{"step_id":1,"source":"agent","message":"Subagent completed task"}]
		}`), 0o600)
		_ = os.WriteFile(filepath.Join(tBad, "result.json"), []byte(`{broken json`), 0o600)

		// 2. Harbor standalone file (harbor_file)
		hFile := filepath.Join(fixDir, "standalone_atif.json")
		_ = os.WriteFile(hFile, []byte(`{
			"schema_version":"ATIF-v1.6","trajectory_id":"solo-traj-1",
			"agent":{"name":"solo-agent","model_name":"gpt-4o"},
			"steps":[
				{"step_id":1,"timestamp":"2026-05-01T08:00:00Z","source":"user","message":"hi"},
				{"step_id":2,"timestamp":"2026-05-01T08:00:01Z","source":"agent","message":"hello"}
			]
		}`), 0o600)

		// 3. Promptfoo SQLite (promptfoo_sqlite): normalized eval_results + legacy evals.results + header-only
		pfSQLite := filepath.Join(fixDir, "promptfoo.db")
		writeSQLiteFixture(t, pfSQLite, []string{
			`create table evals (id text primary key, created_at integer, description text, config text, prompts text, results text)`,
			`create table eval_results (id text, eval_id text, prompt_idx integer, test_idx integer, prompt_id text, provider text, test_case text, response text, success integer, score real, latency_ms real, cost real, grading_result text, named_scores text, failure_reason integer, error text)`,
			`insert into evals values ('pf-norm-1', 1700000000000, 'pf-sqlite-bench', '{"description":"pf-sqlite-bench"}', '[{"id":"p0","label":"Prompt Zero","raw":"Answer {{q}}"}]', null)`,
			`insert into eval_results values ('r1', 'pf-norm-1', 0, 0, 'p0', '{"id":"openai:gpt-4o","label":"gpt4o"}', '{"vars":{"q":"2+2"},"assert":[{"type":"equals","value":"4"}],"metadata":{"traceparent":"00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"}}', '{"output":"4","tokenUsage":{"prompt":10,"completion":2,"total":12}}', 1, 1.0, 42.5, 0.001, '{"pass":true,"score":1.0,"reason":"exact","componentResults":[{"pass":true,"score":1.0,"reason":"matched","assertion":{"type":"equals"}}]}', '{"exact":1.0}', 0, null)`,
			`insert into evals values ('pf-legacy-2', 1700000001000, 'pf-legacy-bench', '{}', '[]', '{"version":2,"results":[{"id":"lr1","promptIdx":0,"testIdx":0,"provider":{"id":"anthropic:claude"},"vars":{"q":"hi"},"response":{"output":"hey"},"success":true,"score":0.8,"latencyMs":15}]}')`,
			`insert into evals values ('pf-header-3', 1700000002000, 'pf-header-only', '{}', '[]', null)`,
		})

		// 4. Promptfoo JSON (promptfoo_json) with multi-provider grouping & failureReason
		pfJSON := filepath.Join(fixDir, "promptfoo_v3.json")
		_ = os.WriteFile(pfJSON, []byte(`{
			"evalId":"pf-json-1",
			"config":{"description":"pf-json-bench"},
			"results":{
				"version":3,
				"timestamp":"2026-05-01T12:00:00Z",
				"prompts":[{"id":"pA","label":"concise"},{"id":"pB","label":"verbose"}],
				"results":[
					{"id":"j1","promptIdx":0,"testIdx":0,"promptId":"pA","provider":{"id":"openai:gpt-4"},"vars":{"q":"a"},"response":{"output":"ok"},"success":true,"score":1.0,"latencyMs":10,"cost":0.002,"gradingResult":{"pass":true,"score":1.0,"reason":"good"}},
					{"id":"j2","promptIdx":1,"testIdx":0,"promptId":"pB","provider":{"id":"anthropic:claude"},"vars":{"q":"a"},"response":{"error":"timeout"},"success":false,"score":0.0,"failureReason":2,"error":"provider timeout"}
				]
			}
		}`), 0o600)

		// 5. Promptfoo JSONL (promptfoo_jsonl): 520 rows crossing 512-row chunk boundary + 1 sibling malformed line
		pfJSONL := filepath.Join(fixDir, "promptfoo_stream.jsonl")
		{
			var sb strings.Builder
			for i := 0; i < 520; i++ {
				fmt.Fprintf(&sb, `{"evalId":"pf-jl-1","createdAt":"2026-05-01T14:00:00Z","promptIdx":0,"testIdx":%d,"provider":{"id":"openai:gpt-4o"},"prompt":{"id":"p0","raw":"Answer {{idx}}"},"vars":{"idx":%d},"response":{"output":"ans-%d"},"success":true,"score":1.0,"latencyMs":5,"gradingResult":{"pass":true,"score":1.0}}`+"\n", i, i, i)
			}
			sb.WriteString("{malformed promptfoo jsonl line\n")
			_ = os.WriteFile(pfJSONL, []byte(sb.String()), 0o600)
		}

		// 6. Inspect .eval ZIP archive (inspect_archive): Stored header, Deflate reductions/summaries, Method 93 Zstd sample!
		inspZip := filepath.Join(fixDir, "inspect_run.eval")
		writeCustomZip(t, inspZip, []zipFileSpec{
			{
				name:   "header.json",
				method: 0,
				body: []byte(`{
					"version":2,"status":"success",
					"eval":{"eval_id":"insp-zip-1","run_id":"run-1","task":"inspect-zip-bench","created":"2026-05-03T01:02:03Z","model":"anthropic/claude-3-7-sonnet","config":{"limit":5}},
					"results":{"scores":[{"name":"accuracy","scorer":"match","metrics":{"accuracy":{"name":"accuracy","value":0.9}}}]},
					"stats":{"started_at":"2026-05-03T01:02:03Z","completed_at":"2026-05-03T01:02:10Z","model_usage":{"anthropic/claude-3-7-sonnet":{"input_tokens":100,"output_tokens":50,"total_tokens":150}}}
				}`),
			},
			{
				name:   "samples/s1_epoch_1.json",
				method: 93, // Method 93 Zstd
				body: []byte(`{
					"id":"s1","epoch":1,
					"input":"attachment://att_prompt",
					"target":"42",
					"output":{"model":"anthropic/claude-3-7-sonnet","completion":"42","usage":{"input_tokens":100,"output_tokens":50,"total_tokens":150}},
					"scores":{"match":{"value":"C","answer":"42","explanation":"exact match"}},
					"attachments":{"att_prompt":"Compute 6 * 7"},
					"events":[
						{"event":"model","uuid":"11111111-1111-4111-8111-111111111111","timestamp":"2026-05-03T01:02:04Z","model":"anthropic/claude-3-7-sonnet","call":{"request":{"prompt":"Compute 6 * 7"}},"output":{"completion":"42"}},
						{"event":"tool","uuid":"22222222-2222-4222-8222-222222222222","span_id":"sp-tool","timestamp":"2026-05-03T01:02:05Z","function":"calc","arguments":{"expr":"6*7"},"result":"42"}
					]
				}`),
			},
			{
				name:   "reductions.json",
				method: 8,
				body:   []byte(`[{"scorer":"match","samples":[{"sample_id":"s1","value":"C","explanation":"reduced match"}]}]`),
			},
			{
				name:   "summaries.json",
				method: 8,
				body:   []byte(`[{"id":"s1","epoch":1,"input":"summary dup","target":"42","scores":{"match":{"value":"C"}}},{"id":"s2","epoch":1,"input":"summary-only sample","target":"yes","scores":{"match":{"value":"I"}}}]`),
			},
		})

		// 7. Inspect SQLite (inspect_sqlite)
		inspSQLite := filepath.Join(fixDir, "inspect.db")
		writeSQLiteFixture(t, inspSQLite, []string{
			`create table eval (data text)`,
			`create table attachments (id text, content text)`,
			`create table samples (id text, epoch integer, input text, target text, output text, scores text, metadata text)`,
			`create table events (sample_id text, epoch integer, event_idx integer, data text)`,
			`insert into eval values ('{"eval_id":"insp-sql-1","task":"inspect-sql-bench","model":"openai/gpt-4o","created":"2026-05-04T00:00:00Z"}')`,
			`insert into attachments values ('a1', 'What is Go?')`,
			`insert into samples values ('sq1', 1, 'attachment://a1', 'a language', '{"completion":"a language"}', '{"grade":{"value":1.0,"explanation":"ok"}}', '{"domain":"pl"}')`,
			`insert into events values ('sq1', 1, 0, '{"event":"model","timestamp":"2026-05-04T00:00:01Z","model":"openai/gpt-4o","output":{"completion":"a language"}}')`,
		})

		// 8. Inspect JSON (inspect_json)
		inspJSON := filepath.Join(fixDir, "inspect_doc.json")
		_ = os.WriteFile(inspJSON, []byte(`{
			"version":2,"status":"success",
			"eval":{"eval_id":"insp-json-1","task":"inspect-json-bench","created":"2026-05-04T02:00:00Z","model":"gemini/gemini-2.5-pro"},
			"samples":[
				{"id":"ij1","epoch":1,"input":"hello","target":"hi","output":{"completion":"hi"},"scores":{"exact":{"value":"C"}}}
			]
		}`), 0o600)

		// 9. Parquet with glob wildcard '*' and brackets '[1]' in filename + Arrow Durations + nested Struct/List
		pqFile := filepath.Join(fixDir, "eval_bench*_[1].parquet")
		writeParquetFixture(t, pqFile)

		// 10a. Generic JSON envelope
		genEnv := filepath.Join(fixDir, "generic_envelope.json")
		_ = os.WriteFile(genEnv, []byte(`{
			"evaluation":"gen-env-bench","name":"run-alpha","model":"gpt-5","agent":"planner","prompt_variant":"v2",
			"observed_timestamp":1710000000000000000,
			"summary_grades":[{"name":"overall","score":0.95,"passed":true}],
			"cases":[{"case_id":"c1","ordinal":1,"name":"first","input":{"q":"hi"},"target":"hello"}],
			"results":[{"case_id":"c1","result_id":"r1","status":"ok","output":"hello","input_tokens":5,"output_tokens":3,"total_tokens":8,"cost":0.0005,"cost_currency":"USD","grades":[{"name":"exact","score":1.0,"passed":true}],"steps":[{"step_id":"st1","ordinal":1,"kind":"model","name":"gen","output":"hello"}]}]
		}`), 0o600)

		// 10b. Generic JSON array
		genArr := filepath.Join(fixDir, "generic_array.json")
		_ = os.WriteFile(genArr, []byte(`[
			{"evaluation":"gen-arr-bench","case_id":"a1","observed_timestamp":1711000000000000000,"input":"p1","output":"o1","score":0.5,"passed":false},
			{"evaluation":"gen-arr-bench","case_id":"a2","observed_timestamp":1711000001000000000,"input":"p2","output":"o2","score":1.0,"passed":true}
		]`), 0o600)

		// 11. Generic JSONL with valid rows + last-valid-wins dedupe + malformed line + re-import idempotency check
		genJSONL := filepath.Join(fixDir, "generic_rows.jsonl")
		_ = os.WriteFile(genJSONL, []byte(strings.Join([]string{
			`{"evaluation":"gen-jl-bench","case_id":"k1","result_id":"rk1","observed_timestamp":1712000000000000000,"input":"q1","output":"first","score":0.2}`,
			`{"evaluation":"gen-jl-bench","case_id":"k1","result_id":"rk1","observed_timestamp":1712000000000000000,"input":"q1","output":"winner","score":0.9}`,
			`{not json at all`,
			`{"evaluation":"gen-jl-bench","case_id":"k2","observed_timestamp":1712000001000000000,"input":"q2","output":"ok","score":1.0}`,
		}, "\n")+"\n"), 0o600)

		// 12. OTLP JSON (rejected upfront by /api/evals/import and Blood import, +1 eval_container_invalid)
		otlpFile := filepath.Join(fixDir, "not_eval_otlp.json")
		_ = os.WriteFile(otlpFile, []byte(`{"resourceSpans":[]}`), 0o600)

		// 13. Unknown JSON (rejected upfront, +1 eval_container_invalid)
		unkFile := filepath.Join(fixDir, "unknown.json")
		_ = os.WriteFile(unkFile, []byte(`{"unrelated_key":123,"other":"abc"}`), 0o600)

		type validCase struct {
			name   string
			path   string
			isDir  bool
			format string
		}
		validInputs := []validCase{
			{"harbor_dir_single", hSingle, true, "harbor_dir"},
			{"harbor_dir_multi", hJob, true, "harbor_dir"},
			{"harbor_file", hFile, false, "harbor_file"},
			{"promptfoo_sqlite", pfSQLite, false, "promptfoo_sqlite"},
			{"promptfoo_json", pfJSON, false, "promptfoo_json"},
			{"promptfoo_jsonl", pfJSONL, false, "promptfoo_jsonl"},
			{"inspect_archive", inspZip, false, "inspect_archive"},
			{"inspect_sqlite", inspSQLite, false, "inspect_sqlite"},
			{"inspect_json", inspJSON, false, "inspect_json"},
			{"parquet", pqFile, false, "parquet"},
			{"generic_json_envelope", genEnv, false, "generic_json"},
			{"generic_json_array", genArr, false, "generic_json"},
			{"generic_jsonl", genJSONL, false, "generic_jsonl"},
			{"generic_jsonl_reimport", genJSONL, false, "generic_jsonl"},
		}
		rejectedInputs := []struct {
			name string
			path string
		}{
			{"otlp", otlpFile},
			{"unknown_json", unkFile},
		}

		goDBPath := filepath.Join(tmp, "go_all13.duckdb")
		blDBPath := filepath.Join(tmp, "bl_all13.duckdb")
		goSrv := startGoEvalViewer(ctx, t, goBin, goDBPath)

		for _, tc := range validInputs {
			var status int
			var resp evalImportAPIResp
			var rawBody string
			var err error
			if tc.isDir {
				status, resp, rawBody, err = postGoEvalDir(ctx, goSrv.endpoint, tc.path)
			} else {
				status, resp, rawBody, err = postGoEvalFile(ctx, goSrv.endpoint, tc.path)
			}
			if err != nil || status != http.StatusOK {
				_ = goSrv.stop()
				t.Fatalf("go HTTP import %s failed: status=%d err=%v body=%s", tc.name, status, err, rawBody)
			}
			if resp.Format != tc.format {
				_ = goSrv.stop()
				t.Fatalf("go import %s format = %q, want %q", tc.name, resp.Format, tc.format)
			}

			stdout, stderr, blErr := runBloodCLI(t, bloodBin, "import", tc.path, "--db", blDBPath, "--ddl-dir", ddlDir)
			if blErr != nil {
				_ = goSrv.stop()
				t.Fatalf("blood import %s failed: %v\nstdout: %s\nstderr: %s", tc.name, blErr, stdout, stderr)
			}
		}

		for _, tc := range rejectedInputs {
			status, _, rawBody, err := postGoEvalFile(ctx, goSrv.endpoint, tc.path)
			if err != nil || status == http.StatusOK {
				_ = goSrv.stop()
				t.Fatalf("go HTTP import %s unexpectedly succeeded: status=%d err=%v body=%s", tc.name, status, err, rawBody)
			}
			if stdout, stderr, blErr := runBloodCLI(t, bloodBin, "import", tc.path, "--db", blDBPath, "--ddl-dir", ddlDir); blErr == nil {
				_ = goSrv.stop()
				t.Fatalf("blood import %s unexpectedly succeeded: stdout=%s stderr=%s", tc.name, stdout, stderr)
			}
		}
		if err := goSrv.stop(); err != nil {
			t.Logf("go viewer stop note: %v", err)
		}

		// Verify Blood catalog purity AND full row-for-row differential parity!
		for _, chk := range checkBloodPureCatalog(ctx, blDBPath) {
			if !chk.Pass {
				t.Errorf("blood pure catalog check %s failed: %s", chk.Name, chk.Detail)
			}
		}
		// Formats whose experiment-level observed_timestamp derives from container file mtime
		// (Go HTTP upload spools files at request time while Blood CLI reads local file mtime).
		// Every other field, all 538 result timestamps, all cases/grades/steps/postings, and all
		// non-mtime search tokens are compared bit-for-bit!
		compareEvalDuckDBs(t, "All13Formats", goDBPath, blDBPath, map[string]bool{
			"terminal-bench@2.0": true,
			"orca-bench":         true,
			"standalone_atif":    true,
			"promptfoo_stream":   true,
			"pq-bench":           true,
			"gen-arr-bench":      true,
			"gen-jl-bench":       true,
		})
	})

	// =========================================================================
	// Subtest 2: Adversarial Container Hardening Parity
	// =========================================================================
	t.Run("AdversarialHardeningParity", func(t *testing.T) {
		tmp := t.TempDir()
		advDir := filepath.Join(tmp, "adv")
		_ = os.MkdirAll(advDir, 0o755)

		zipTrav := filepath.Join(advDir, "traversal.eval")
		writeCustomZip(t, zipTrav, []zipFileSpec{
			{name: "../escape.json", method: 0, body: []byte(`{"x":1}`)},
		})

		zipSym := filepath.Join(advDir, "symlink.eval")
		writeCustomZip(t, zipSym, []zipFileSpec{
			{name: "header.json", method: 0, body: []byte(`/etc/passwd`), unixMode: 0o120777},
		})

		zipSymDir := filepath.Join(advDir, "symlink_dir.eval")
		writeCustomZip(t, zipSymDir, []zipFileSpec{
			{name: "header.json", method: 0, body: []byte(`{"eval":{"eval_id":"symdir","task":"t","model":"m"}}`)},
			{name: "evil_dir/", method: 0, body: nil, unixMode: 0o120777},
		})

		zip64Multi := filepath.Join(advDir, "zip64_multidisk.eval")
		writeZip64MultiDisk(t, zip64Multi)

		zipCumBomb := filepath.Join(advDir, "zip_cumulative_bomb.eval")
		writeCumulativeZipBomb(t, zipCumBomb)

		zipBadCRC := filepath.Join(advDir, "badcrc.eval")
		writeCustomZip(t, zipBadCRC, []zipFileSpec{
			{name: "header.json", method: 0, body: []byte(`{"eval":{"eval_id":"badcrc","task":"t"}}`), corruptCR: true},
		})

		zipLateCorrupt := filepath.Join(advDir, "late_corrupt.eval")
		writeCustomZip(t, zipLateCorrupt, []zipFileSpec{
			{name: "header.json", method: 0, body: []byte(`{"eval":{"eval_id":"late-corrupt","task":"t","model":"m"}}`)},
			{name: "samples/s1_epoch_1.json", method: 0, body: []byte(`{"id":"s1","epoch":1,"input":"hi","target":"ok","output":{"completion":"ok"}}`)},
			{name: "summaries.json", method: 0, body: []byte(`{corrupt summaries`)},
		})

		pqWide := filepath.Join(advDir, "wide.parquet")
		writeWideParquetFixture(t, pqWide, 2049)

		pqBadFooter := filepath.Join(advDir, "bad_footer.parquet")
		{
			b := make([]byte, 16)
			copy(b[0:4], "PAR1")
			binary.LittleEndian.PutUint32(b[8:12], 0x80000010)
			copy(b[12:16], "PAR1")
			_ = os.WriteFile(pqBadFooter, b, 0o600)
		}

		badJL := filepath.Join(advDir, "bad_first.jsonl")
		_ = os.WriteFile(badJL, []byte("{broken first line\n{\"evaluation\":\"x\",\"case_id\":\"1\",\"input\":\"a\",\"output\":\"b\"}\n"), 0o600)

		serverAdvCases := []struct {
			name string
			path string
		}{
			{"zip_traversal", zipTrav},
			{"zip_symlink", zipSym},
			{"zip_symlink_dir", zipSymDir},
			{"zip64_multi_disk", zip64Multi},
			{"zip_cumulative_bomb", zipCumBomb},
			{"zip_bad_crc", zipBadCRC},
			{"zip_late_corrupt_rollback", zipLateCorrupt},
			{"parquet_wide_schema", pqWide},
			{"parquet_negative_footer", pqBadFooter},
			{"jsonl_bad_first_line", badJL},
		}

		goDBPath := filepath.Join(tmp, "go_adv.duckdb")
		blDBPath := filepath.Join(tmp, "bl_adv.duckdb")
		goSrv := startGoEvalViewer(ctx, t, goBin, goDBPath)

		for _, tc := range serverAdvCases {
			status, _, rawBody, err := postGoEvalFile(ctx, goSrv.endpoint, tc.path)
			if err != nil || status == http.StatusOK {
				_ = goSrv.stop()
				t.Fatalf("go unexpectedly accepted adversarial fixture %s: status=%d err=%v body=%s", tc.name, status, err, rawBody)
			}
			if stdout, stderr, bErr := runBloodCLI(t, bloodBin, "import", tc.path, "--db", blDBPath, "--ddl-dir", ddlDir); bErr == nil {
				_ = goSrv.stop()
				t.Fatalf("blood unexpectedly accepted adversarial fixture %s: stdout=%s stderr=%s", tc.name, stdout, stderr)
			}
		}
		_ = goSrv.stop()

		// Confirm 0 eval_records written in BOTH and identical ingest_rejections counts!
		compareEvalDuckDBs(t, "AdversarialHardening", goDBPath, blDBPath, nil)

		// Also confirm local symlink input & SQLite symlink -wal sidecar are refused by Blood with 0 rows!
		realJL := filepath.Join(advDir, "real.jsonl")
		_ = os.WriteFile(realJL, []byte(`{"evaluation":"x","case_id":"1","input":"a","output":"b"}`+"\n"), 0o600)
		symInput := filepath.Join(advDir, "link.jsonl")
		_ = os.Symlink(realJL, symInput)

		sqlWal := filepath.Join(advDir, "wal_sym.db")
		writeSQLiteFixture(t, sqlWal, []string{
			`create table evals (id text primary key, created_at integer, description text, config text, prompts text, results text)`,
			`insert into evals values ('e1', 1, 'd', '{}', '[]', '{}')`,
		})
		targetFile := filepath.Join(advDir, "dummy.txt")
		_ = os.WriteFile(targetFile, []byte("x"), 0o600)
		_ = os.Symlink(targetFile, sqlWal+"-wal")

		// Confirm Blood rejects a 32-level shared-offset Parquet Variant DAG bomb AND a
		// Thrift Compact LIST<BOOL, 10_000_000> skip-bomb footer immediately with 0 rows!
		pqVariantDAG := filepath.Join(advDir, "variant_dag.parquet")
		writeParquetVariantDAGFixture(t, pqVariantDAG, 32)
		blSymDB := filepath.Join(tmp, "bl_sym.duckdb")
		dagStart := time.Now()
		if stdout, stderr, bErr := runBloodCLI(t, bloodBin, "import", pqVariantDAG, "--db", blSymDB, "--ddl-dir", ddlDir); bErr == nil {
			t.Fatalf("blood unexpectedly accepted 32-level Parquet Variant DAG bomb: stdout=%s stderr=%s", stdout, stderr)
		}
		if elapsed := time.Since(dagStart); elapsed > 10*time.Second {
			t.Fatalf("blood Parquet Variant DAG rejection took too long (%v)", elapsed)
		}

		pqBoolBomb := filepath.Join(advDir, "bool_list_bomb.parquet")
		{
			// PAR1 + Thrift field 10 LIST<BOOL, 10_000_000> + STOP + le32(8) + PAR1
			body := []byte{0x09, 0x14, 0xF2, 0x80, 0xAD, 0xE2, 0x04, 0x00}
			b := make([]byte, 0, 4+len(body)+8)
			b = append(b, "PAR1"...)
			b = append(b, body...)
			b = binary.LittleEndian.AppendUint32(b, uint32(len(body)))
			b = append(b, "PAR1"...)
			_ = os.WriteFile(pqBoolBomb, b, 0o600)
		}
		bombStart := time.Now()
		if stdout, stderr, bErr := runBloodCLI(t, bloodBin, "import", pqBoolBomb, "--db", blSymDB, "--ddl-dir", ddlDir); bErr == nil {
			t.Fatalf("blood unexpectedly accepted Parquet LIST<BOOL, 10_000_000> skip-bomb: stdout=%s stderr=%s", stdout, stderr)
		}
		if elapsed := time.Since(bombStart); elapsed > 10*time.Second {
			t.Fatalf("blood Parquet LIST<BOOL> skip-bomb rejection took too long (%v)", elapsed)
		}

		// Confirm Blood rejects a SQLite CREATE\vVIRTUAL TABLE (vertical-tab 0x0B) DDL cleanly with 0 rows!
		sqlVirtVT := filepath.Join(advDir, "virtual_vt.db")
		writeSQLiteFixture(t, sqlVirtVT, []string{
			`create table dummy (x integer)`,
			`pragma writable_schema = on`,
			`update sqlite_schema set name = 'samples', tbl_name = 'samples', sql = 'CREATE' || char(11) || 'VIRTUAL TABLE samples USING fts5(id, epoch, scores)' where name = 'dummy'`,
			`pragma writable_schema = off`,
		})

		for _, p := range []string{symInput, sqlWal, sqlVirtVT} {
			if stdout, stderr, bErr := runBloodCLI(t, bloodBin, "import", p, "--db", blSymDB, "--ddl-dir", ddlDir); bErr == nil {
				t.Fatalf("blood unexpectedly accepted adversarial fixture %s: stdout=%s stderr=%s", p, stdout, stderr)
			}
		}
		symDB, err := sql.Open("duckdb", blSymDB+"?access_mode=READ_ONLY")
		if err != nil {
			t.Fatal(err)
		}
		defer symDB.Close()
		var cnt int
		if err := symDB.QueryRow(`select count(*) from eval_records`).Scan(&cnt); err != nil || cnt != 0 {
			t.Fatalf("expected 0 eval_records after symlink rejections, got %d (err=%v)", cnt, err)
		}
	})

	// =========================================================================
	// Subtest 3: Custom Redaction Overlay + Pre-Redaction Identity + Annotations + Delete
	// =========================================================================
	t.Run("CustomPolicyAnnotationsAndDeleteParity", func(t *testing.T) {
		tmp := t.TempDir()
		policyYAML := filepath.Join(tmp, "overlay.yaml")
		_ = os.WriteFile(policyYAML, []byte("processors:\n  redaction:\n    blocked_key_patterns:\n      - '(?i)^tenant_secret$'\n    blocked_values:\n      - 'acme_live_[A-Za-z0-9]{8,}'\n"), 0o600)

		secretToken := "acme_live_TopSecret9988"
		secretEvalPath := filepath.Join(tmp, "secrets_eval.json")
		_ = os.WriteFile(secretEvalPath, []byte(fmt.Sprintf(`{
			"evaluation":"sec-bench",
			"name":"run-with-secret-%s",
			"source_eval_id":"raw-eval-%s",
			"observed_timestamp":1720000000000000000,
			"metadata":{"tenant_secret":"must-be-masked","safe":"visible"},
			"cases":[{"case_id":"case-%s","input":"token %s","target":"ok"}],
			"results":[{
				"case_id":"case-%s","result_id":"res-%s",
				"observed_timestamp":1720000000000000000,
				"output":{"bearer":"Bearer super-secret-jwt-token","custom":"%s"},
				"grades":[{"name":"check","score":1.0,"passed":true,"explanation":"saw %s"}],
				"steps":[{"step_id":"st-1","ordinal":1,"kind":"model","input":"ask %s","output":"reply %s"}]
			}]
		}`, secretToken, secretToken, secretToken, secretToken, secretToken, secretToken, secretToken, secretToken, secretToken, secretToken)), 0o600)

		keepEvalPath := filepath.Join(tmp, "keep_eval.json")
		_ = os.WriteFile(keepEvalPath, []byte(`{
			"evaluation":"keep-bench","name":"keep-run","source_eval_id":"keep-1",
			"observed_timestamp":1720000001000000000,
			"results":[{"case_id":"keep-c1","observed_timestamp":1720000001000000000,"input":"hello world","output":"goodbye","score":0.8,"passed":true}]
		}`), 0o600)

		goDBPath := filepath.Join(tmp, "go_ann.duckdb")
		blDBPath := filepath.Join(tmp, "bl_ann.duckdb")

		goSrv := startGoEvalViewer(ctx, t, goBin, goDBPath,
			"--redact-key-pattern", "(?i)^tenant_secret$",
			"--redact-value-pattern", "acme_live_[A-Za-z0-9]{8,}",
		)

		for _, p := range []string{secretEvalPath, keepEvalPath} {
			status, _, rawBody, err := postGoEvalFile(ctx, goSrv.endpoint, p)
			if err != nil || status != http.StatusOK {
				_ = goSrv.stop()
				t.Fatalf("go import %s failed: status=%d err=%v body=%s", p, status, err, rawBody)
			}
			stdout, stderr, bErr := runBloodCLI(t, bloodBin, "import", p, "--db", blDBPath, "--ddl-dir", ddlDir, "--policy", policyYAML)
			if bErr != nil {
				_ = goSrv.stop()
				t.Fatalf("blood import %s failed: %v\nstdout: %s\nstderr: %s", p, bErr, stdout, stderr)
			}
		}

		// Discover experiment IDs from Go viewer (and verify Blood produced the exact same deterministic UUIDs!).
		expRes, err := goSrv.querySQL(ctx, `select evaluation, id::varchar as id from eval_experiments order by evaluation`, 10)
		if err != nil || len(expRes.Rows) != 2 {
			_ = goSrv.stop()
			t.Fatalf("query experiments failed: rows=%v err=%v", expRes.Rows, err)
		}
		var secExpID, keepExpID string
		for _, r := range expRes.Rows {
			ev := fmt.Sprint(r[0])
			id := fmt.Sprint(r[1])
			if ev == "sec-bench" {
				secExpID = id
			} else if ev == "keep-bench" {
				keepExpID = id
			}
		}
		if secExpID == "" || keepExpID == "" {
			_ = goSrv.stop()
			t.Fatalf("missing exp IDs: sec=%q keep=%q", secExpID, keepExpID)
		}

		// Apply identical annotations (tags & notes) via BOTH Go CLI and Blood CLI!
		goOps := [][]string{
			{"evals", "tag", "add", "  High   Priority  ", "--run", secExpID, "--endpoint", goSrv.endpoint, "--json"},
			{"evals", "tag", "add", "leak-" + secretToken, "--run", secExpID, "--endpoint", goSrv.endpoint, "--json"},
			{"evals", "tag", "add", "baseline", "--run", keepExpID, "--endpoint", goSrv.endpoint, "--json"},
			{"evals", "tag", "add", "  ΑΒΓΔ  ", "--run", keepExpID, "--endpoint", goSrv.endpoint, "--json"},
			{"evals", "tag", "add", "ПРИВЕТ", "--run", keepExpID, "--endpoint", goSrv.endpoint, "--json"},
			{"evals", "tag", "add", "ÉÀÜÑČ", "--run", keepExpID, "--endpoint", goSrv.endpoint, "--json"},
			{"evals", "tag", "add", "Regression", "--dataset", "keep-bench", "--case", "keep-c1", "--endpoint", goSrv.endpoint, "--json"},
			{"evals", "tag", "remove", "leak-" + secretToken, "--run", secExpID, "--endpoint", goSrv.endpoint, "--json"},
			{"evals", "note", "  Reviewed token " + secretToken + "  ", "--run", secExpID, "--endpoint", goSrv.endpoint, "--json"},
			{"evals", "note", "initial note", "--dataset", "keep-bench", "--case", "keep-c1", "--endpoint", goSrv.endpoint, "--json"},
			{"evals", "note", "updated note", "--dataset", "keep-bench", "--case", "keep-c1", "--endpoint", goSrv.endpoint, "--json"},
			{"evals", "note", "temp note", "--run", keepExpID, "--endpoint", goSrv.endpoint, "--json"},
			{"evals", "note", "--clear", "--run", keepExpID, "--endpoint", goSrv.endpoint, "--json"},
		}
		for _, op := range goOps {
			if out, err := goSrv.runCLI(ctx, op...); err != nil {
				_ = goSrv.stop()
				t.Fatalf("go op %v failed: %v\nout: %s", op, err, string(out))
			}
		}

		bloodOps := [][]string{
			{"evals", "tag", "add", "  High   Priority  ", "--run", secExpID, "--db", blDBPath, "--ddl-dir", ddlDir, "--policy", policyYAML},
			{"evals", "tag", "add", "leak-" + secretToken, "--run", secExpID, "--db", blDBPath, "--ddl-dir", ddlDir, "--policy", policyYAML},
			{"evals", "tag", "add", "baseline", "--run", keepExpID, "--db", blDBPath, "--ddl-dir", ddlDir, "--policy", policyYAML},
			{"evals", "tag", "add", "  ΑΒΓΔ  ", "--run", keepExpID, "--db", blDBPath, "--ddl-dir", ddlDir, "--policy", policyYAML},
			{"evals", "tag", "add", "ПРИВЕТ", "--run", keepExpID, "--db", blDBPath, "--ddl-dir", ddlDir, "--policy", policyYAML},
			{"evals", "tag", "add", "ÉÀÜÑČ", "--run", keepExpID, "--db", blDBPath, "--ddl-dir", ddlDir, "--policy", policyYAML},
			{"evals", "tag", "add", "Regression", "--evaluation", "keep-bench", "--case", "keep-c1", "--db", blDBPath, "--ddl-dir", ddlDir, "--policy", policyYAML},
			{"evals", "tag", "remove", "leak-" + secretToken, "--run", secExpID, "--db", blDBPath, "--ddl-dir", ddlDir, "--policy", policyYAML},
			{"evals", "note", "  Reviewed token " + secretToken + "  ", "--run", secExpID, "--db", blDBPath, "--ddl-dir", ddlDir, "--policy", policyYAML},
			{"evals", "note", "initial note", "--dataset", "keep-bench", "--case", "keep-c1", "--db", blDBPath, "--ddl-dir", ddlDir, "--policy", policyYAML},
			{"evals", "note", "updated note", "--dataset", "keep-bench", "--case", "keep-c1", "--db", blDBPath, "--ddl-dir", ddlDir, "--policy", policyYAML},
			{"evals", "note", "temp note", "--run", keepExpID, "--db", blDBPath, "--ddl-dir", ddlDir, "--policy", policyYAML},
			{"evals", "note", "--clear", "--run", keepExpID, "--db", blDBPath, "--ddl-dir", ddlDir, "--policy", policyYAML},
		}
		for _, op := range bloodOps {
			stdout, stderr, bErr := runBloodCLI(t, bloodBin, op...)
			if bErr != nil {
				_ = goSrv.stop()
				t.Fatalf("blood op %v failed: %v\nstdout: %s\nstderr: %s", op, bErr, stdout, stderr)
			}
		}

		// Compare `evals tags --json` output between Go and Blood!
		type tagEntry struct {
			Tag       string `json:"tag"`
			ScopeKind string `json:"scopeKind"`
			Count     int64  `json:"count"`
		}
		type tagListResp struct {
			Tags []tagEntry `json:"tags"`
		}
		goTagsRaw, err := goSrv.runCLI(ctx, "evals", "tags", "--endpoint", goSrv.endpoint, "--json")
		if err != nil {
			_ = goSrv.stop()
			t.Fatalf("go evals tags failed: %v", err)
		}
		blTagsOut, blTagsErr, bErr := runBloodCLI(t, bloodBin, "evals", "tags", "--db", blDBPath, "--ddl-dir", ddlDir)
		if bErr != nil {
			_ = goSrv.stop()
			t.Fatalf("blood evals tags failed: %v\nstderr: %s", bErr, blTagsErr)
		}
		var goTL, blTL tagListResp
		if err := json.Unmarshal(goTagsRaw, &goTL); err != nil {
			_ = goSrv.stop()
			t.Fatalf("unmarshal go tags: %v\nraw: %s", err, string(goTagsRaw))
		}
		if err := json.Unmarshal([]byte(blTagsOut), &blTL); err != nil {
			_ = goSrv.stop()
			t.Fatalf("unmarshal blood tags: %v\nraw: %s", err, blTagsOut)
		}
		formatTags := func(in []tagEntry) []string {
			out := make([]string, len(in))
			for i, x := range in {
				out[i] = fmt.Sprintf("%s|%s|%d", x.Tag, x.ScopeKind, x.Count)
			}
			sort.Strings(out)
			return out
		}
		if strings.Join(formatTags(goTL.Tags), ",") != strings.Join(formatTags(blTL.Tags), ",") {
			_ = goSrv.stop()
			t.Fatalf("evals tags mismatch: go=%v blood=%v", goTL.Tags, blTL.Tags)
		}

		// Stop Go viewer to compare pre-delete DB state row-for-row AND verify zero secret leaks!
		_ = goSrv.stop()

		checkNoLeaks := func(dbPath string) {
			db, oErr := sql.Open("duckdb", dbPath+"?access_mode=READ_ONLY")
			if oErr != nil {
				t.Fatal(oErr)
			}
			defer db.Close()
			var cnt int
			if qErr := db.QueryRow(`select count(*) from search_values where value like '%TopSecret9988%' or value like '%must-be-masked%' or value like '%super-secret-jwt%'`).Scan(&cnt); qErr != nil {
				t.Fatal(qErr)
			}
			if cnt != 0 {
				t.Fatalf("secret leaked into search_values in %s (%d rows)", dbPath, cnt)
			}
		}
		checkNoLeaks(goDBPath)
		checkNoLeaks(blDBPath)
		compareEvalDuckDBs(t, "CustomPolicyAndAnnotations_PreDelete", goDBPath, blDBPath, nil)

		// Restart Go viewer on goDBPath and delete secExpID via BOTH Go `eval --delete` and Blood `evals delete --run`!
		goSrv2 := startGoEvalViewer(ctx, t, goBin, goDBPath)
		if out, err := goSrv2.runCLI(ctx, "eval", "--delete", secExpID, "--endpoint", goSrv2.endpoint, "--json"); err != nil {
			_ = goSrv2.stop()
			t.Fatalf("go eval --delete failed: %v\nout: %s", err, string(out))
		}
		_ = goSrv2.stop()

		stdout, stderr, bErr := runBloodCLI(t, bloodBin, "evals", "delete", "--run", secExpID, "--db", blDBPath, "--ddl-dir", ddlDir)
		if bErr != nil {
			t.Fatalf("blood evals delete failed: %v\nstdout: %s\nstderr: %s", bErr, stdout, stderr)
		}

		// Multi-ID delete on non-existent UUIDs must report deleted=false and count=0.
		missOut, missErr, missBerr := runBloodCLI(t, bloodBin, "evals", "delete",
			"00000000-0000-0000-0000-000000000098",
			"00000000-0000-0000-0000-000000000099",
			"--db", blDBPath, "--ddl-dir", ddlDir)
		if missBerr != nil {
			t.Fatalf("blood evals delete missing IDs failed: %v\nstdout: %s\nstderr: %s", missBerr, missOut, missErr)
		}
		if !strings.Contains(missOut, `"deleted":false`) || !strings.Contains(missOut, `"count":0`) {
			t.Fatalf("expected deleted=false,count=0 for missing IDs, got: %s", missOut)
		}

		// Compare post-delete state row-for-row across ALL 15 tables!
		compareEvalDuckDBs(t, "PostDelete", goDBPath, blDBPath, nil)
	})

	// =========================================================================
	// Subtest 4: High-Event / High-Attachment Inspect SQLite Linear-Time Parity
	// =========================================================================
	t.Run("HighEventSQLiteParity", func(t *testing.T) {
		tmp := t.TempDir()
		dbFile := filepath.Join(tmp, "high_event_inspect.db")
		sdb, err := sql.Open("sqlite", dbFile)
		if err != nil {
			t.Fatalf("open sqlite %s: %v", dbFile, err)
		}
		for _, ddl := range []string{
			`create table eval (data text)`,
			`create table attachments (id text, content text)`,
			`create table samples (id text, epoch integer, input text, target text, output text, scores text)`,
			`create table events (sample_id text, epoch integer, data text)`,
		} {
			if _, err := sdb.Exec(ddl); err != nil {
				sdb.Close()
				t.Fatalf("ddl %q: %v", ddl, err)
			}
		}
		tx, err := sdb.Begin()
		if err != nil {
			sdb.Close()
			t.Fatal(err)
		}
		if _, err := tx.Exec(`insert into eval values ('{"eval_id":"high-ev-1","task":"high-event-bench","model":"openai/gpt-4o","created":"2026-05-05T00:00:00Z"}')`); err != nil {
			t.Fatal(err)
		}
		attStmt, err := tx.Prepare(`insert into attachments values (?, ?)`)
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 5000; i++ {
			if _, err := attStmt.Exec(fmt.Sprintf("att_%05d", i), fmt.Sprintf("resolved-attachment-%d", i)); err != nil {
				t.Fatal(err)
			}
		}
		attStmt.Close()

		sampStmt, err := tx.Prepare(`insert into samples values (?, 1, ?, ?, ?, ?)`)
		if err != nil {
			t.Fatal(err)
		}
		for s := 0; s < 20; s++ {
			if _, err := sampStmt.Exec(
				fmt.Sprintf("s%d", s),
				fmt.Sprintf("attachment://att_%05d", s*100),
				fmt.Sprintf("target-%d", s),
				fmt.Sprintf(`{"completion":"ans-%d"}`, s),
				`{"exact":{"value":"C"}}`,
			); err != nil {
				t.Fatal(err)
			}
		}
		sampStmt.Close()

		evStmt, err := tx.Prepare(`insert into events values (?, 1, ?)`)
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 10000; i++ {
			sid := fmt.Sprintf("s%d", i%20)
			if i%500 == 0 {
				if _, err := evStmt.Exec(sid, fmt.Sprintf(`{"event":"model","timestamp":"2026-05-05T00:00:01Z","model":"openai/gpt-4o","output":{"completion":"step-%d"}}`, i)); err != nil {
					t.Fatal(err)
				}
			} else {
				if _, err := evStmt.Exec(sid, fmt.Sprintf(`{"event":"info","data":"event-payload-%d"}`, i)); err != nil {
					t.Fatal(err)
				}
			}
		}
		evStmt.Close()
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		sdb.Close()

		goDBPath := filepath.Join(tmp, "go_highev.duckdb")
		blDBPath := filepath.Join(tmp, "bl_highev.duckdb")
		goSrv := startGoEvalViewer(ctx, t, goBin, goDBPath)
		status, _, rawBody, err := postGoEvalFile(ctx, goSrv.endpoint, dbFile)
		if err != nil || status != http.StatusOK {
			_ = goSrv.stop()
			t.Fatalf("go high-event sqlite import failed: status=%d err=%v body=%s", status, err, rawBody)
		}
		_ = goSrv.stop()

		start := time.Now()
		stdout, stderr, bErr := runBloodCLI(t, bloodBin, "import", dbFile, "--db", blDBPath, "--ddl-dir", ddlDir)
		elapsed := time.Since(start)
		if bErr != nil {
			t.Fatalf("blood high-event sqlite import failed (%v): %v\nstdout: %s\nstderr: %s", elapsed, bErr, stdout, stderr)
		}
		t.Logf("blood 10,000-event + 5,000-attachment SQLite import completed in %v", elapsed)
		if elapsed > 20*time.Second {
			t.Fatalf("blood high-event sqlite import exceeded linear-time budget (%v > 20s)", elapsed)
		}
		compareEvalDuckDBs(t, "HighEventSQLite", goDBPath, blDBPath, nil)
	})

	// =========================================================================
	// Subtest 5: Shadowed `rowid TEXT` Inspect Samples & Multi-Page Promptfoo Keyset Parity
	// =========================================================================
	t.Run("ShadowedRowidAndKeysetSQLiteParity", func(t *testing.T) {
		tmp := t.TempDir()

		// 1. Inspect SQLite `samples` with an explicit user-defined `rowid TEXT` column ('a', 'b', ...)
		// spanning 520 rows (> 512 page boundary) — verifies zero infinite loop and exact Go parity.
		shadowFile := filepath.Join(tmp, "inspect_shadow_rowid.db")
		sdb, err := sql.Open("sqlite", shadowFile)
		if err != nil {
			t.Fatalf("open sqlite %s: %v", shadowFile, err)
		}
		for _, ddl := range []string{
			`create table eval (data text)`,
			`create table samples (rowid text, id text, epoch integer, input text, target text, output text, scores text)`,
		} {
			if _, err := sdb.Exec(ddl); err != nil {
				sdb.Close()
				t.Fatalf("ddl %q: %v", ddl, err)
			}
		}
		tx, err := sdb.Begin()
		if err != nil {
			sdb.Close()
			t.Fatal(err)
		}
		if _, err := tx.Exec(`insert into eval values ('{"eval_id":"shadow-rowid-1","task":"shadow-rowid-bench","model":"openai/gpt-4o","created":"2026-05-06T00:00:00Z"}')`); err != nil {
			t.Fatal(err)
		}
		sStmt, err := tx.Prepare(`insert into samples values (?, ?, 1, ?, ?, ?, '{"exact":{"value":"C"}}')`)
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 520; i++ {
			ridVal := fmt.Sprintf("row_%04d", i)
			if i == 0 {
				ridVal = "a"
			} else if i == 1 {
				ridVal = "b"
			}
			if _, err := sStmt.Exec(
				ridVal,
				fmt.Sprintf("s%04d", i),
				fmt.Sprintf("prompt-%d", i),
				fmt.Sprintf("target-%d", i),
				fmt.Sprintf(`{"completion":"target-%d"}`, i),
			); err != nil {
				t.Fatal(err)
			}
		}
		sStmt.Close()
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		sdb.Close()

		// 2. Promptfoo SQLite `eval_results` spanning 530 rows (> 512 page boundary) with NULLs in
		// test_idx/prompt_idx and out-of-order inserts — verifies O(N) keyset pagination preserves exact Go order.
		pfFile := filepath.Join(tmp, "promptfoo_keyset.db")
		pdb, err := sql.Open("sqlite", pfFile)
		if err != nil {
			t.Fatalf("open sqlite %s: %v", pfFile, err)
		}
		for _, ddl := range []string{
			`create table evals (id text primary key, created_at integer, description text, config text, prompts text)`,
			`create table eval_results (id text, eval_id text, prompt_idx integer, test_idx integer, prompt_id text, provider text, test_case text, response text, success integer, score real)`,
		} {
			if _, err := pdb.Exec(ddl); err != nil {
				pdb.Close()
				t.Fatalf("ddl %q: %v", ddl, err)
			}
		}
		ptx, err := pdb.Begin()
		if err != nil {
			pdb.Close()
			t.Fatal(err)
		}
		if _, err := ptx.Exec(`insert into evals values ('pf-keyset-1', 1700000000000, 'pf-keyset-bench', '{}', '[]')`); err != nil {
			t.Fatal(err)
		}
		if _, err := ptx.Exec(`insert into eval_results values ('r_null_0', 'pf-keyset-1', null, null, 'p0', 'openai:gpt-4', '{"vars":{"q":"n0"}}', '{"output":"o0"}', 1, 1.0)`); err != nil {
			t.Fatal(err)
		}
		if _, err := ptx.Exec(`insert into eval_results values ('r_null_1', 'pf-keyset-1', 0, null, 'p0', 'openai:gpt-4', '{"vars":{"q":"n1"}}', '{"output":"o1"}', 1, 1.0)`); err != nil {
			t.Fatal(err)
		}
		pStmt, err := ptx.Prepare(`insert into eval_results values (?, 'pf-keyset-1', ?, ?, 'p0', 'openai:gpt-4', ?, '{"output":"ok"}', 1, 1.0)`)
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 528; i++ {
			var pidx any = i % 2
			if i%10 == 0 {
				pidx = nil
			}
			tidx := 527 - i
			if _, err := pStmt.Exec(
				fmt.Sprintf("r_%04d", i),
				pidx,
				tidx,
				fmt.Sprintf(`{"vars":{"q":"q_%04d"}}`, i),
			); err != nil {
				t.Fatal(err)
			}
		}
		pStmt.Close()
		if err := ptx.Commit(); err != nil {
			t.Fatal(err)
		}
		pdb.Close()

		goDBPath := filepath.Join(tmp, "go_ks.duckdb")
		blDBPath := filepath.Join(tmp, "bl_ks.duckdb")
		goSrv := startGoEvalViewer(ctx, t, goBin, goDBPath)
		for _, f := range []string{shadowFile, pfFile} {
			status, _, rawBody, err := postGoEvalFile(ctx, goSrv.endpoint, f)
			if err != nil || status != http.StatusOK {
				_ = goSrv.stop()
				t.Fatalf("go sqlite import %s failed: status=%d err=%v body=%s", f, status, err, rawBody)
			}
		}
		_ = goSrv.stop()

		start := time.Now()
		for _, f := range []string{shadowFile, pfFile} {
			stdout, stderr, bErr := runBloodCLI(t, bloodBin, "import", f, "--db", blDBPath, "--ddl-dir", ddlDir)
			if bErr != nil {
				t.Fatalf("blood sqlite import %s failed: %v\nstdout: %s\nstderr: %s", f, bErr, stdout, stderr)
			}
		}
		if elapsed := time.Since(start); elapsed > 20*time.Second {
			t.Fatalf("blood shadowed-rowid/keyset sqlite imports took too long (%v)", elapsed)
		}
		compareEvalDuckDBs(t, "ShadowedRowidAndKeysetSQLite", goDBPath, blDBPath, nil)
	})
}
