//go:build blood_oracle

package oracle

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	_ "github.com/duckdb/duckdb-go/v2"
)

const oracleQueryLimit uint64 = 1_000_000

type tableCheck struct {
	Name   string
	GoRows int
	BlRows int
	Pass   bool
	Detail string
}

type tableSpec struct {
	Name      string
	SQL       string
	Normalize func(rows [][]any, cols []queryColumn) []string
}

func canonicalValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = canonicalValue(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = canonicalValue(val)
		}
		return out
	default:
		return v
	}
}

func marshalCanonical(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(canonicalValue(v))
	return strings.TrimSuffix(buf.String(), "\n")
}

func canonicalRows(rows [][]any, _ []queryColumn) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = marshalCanonical(r)
	}
	sort.Strings(out)
	return out
}

func canonicalJSONField(raw any) string {
	s, ok := raw.(string)
	if !ok {
		return marshalCanonical(raw)
	}
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	var parsed any
	if err := dec.Decode(&parsed); err != nil {
		return s
	}
	return marshalCanonical(parsed)
}

// canonicalRowsWithJSONCols normalizes columns whose names contain "json" or start with "path"
// via JSON parse + canonical re-encode, then sorts rows as a multiset.
func canonicalRowsWithJSONCols(jsonColNames map[string]bool) func([][]any, []queryColumn) []string {
	return func(rows [][]any, cols []queryColumn) []string {
		isJSON := make([]bool, len(cols))
		for i, c := range cols {
			if jsonColNames[c.Name] {
				isJSON[i] = true
			}
		}
		out := make([]string, len(rows))
		for i, r := range rows {
			norm := make([]any, len(r))
			for j, cell := range r {
				if isJSON[j] && cell != nil {
					norm[j] = canonicalJSONField(cell)
				} else {
					norm[j] = cell
				}
			}
			out[i] = marshalCanonical(norm)
		}
		sort.Strings(out)
		return out
	}
}

func isRandomUUIDOwner(owner string) bool {
	switch owner {
	case "log", "event", "link", "metric", "record", "point", "datapoint", "exemplar", "metric_record", "metric_point":
		return true
	default:
		return false
	}
}

func looksLikeUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i := 0; i < 36; i++ {
		c := s[i]
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
			continue
		}
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func normalizeSearchPostingRows(rows [][]any, cols []queryColumn) []string {
	idx := make(map[string]int, len(cols))
	for i, c := range cols {
		idx[c.Name] = i
	}
	out := make([]string, len(rows))
	for i, r := range rows {
		norm := make([]any, len(r))
		copy(norm, r)
		owner := fmt.Sprint(r[idx["owner"]])
		if isRandomUUIDOwner(owner) {
			if j, ok := idx["record_key"]; ok {
				if s, isStr := norm[j].(string); isStr && looksLikeUUID(s) {
					norm[j] = "<uuid>"
				}
			}
			// Logs have a random root_key (their own UUID).
			if owner == "log" {
				if j, ok := idx["root_key"]; ok {
					if s, isStr := norm[j].(string); isStr && looksLikeUUID(s) {
						norm[j] = "<uuid>"
					}
				}
			}
		}
		out[i] = marshalCanonical(norm)
	}
	sort.Strings(out)
	return out
}

func diffSortedMultiset(goLines, blLines []string, maxShow int) string {
	gCount := make(map[string]int, len(goLines))
	bCount := make(map[string]int, len(blLines))
	for _, s := range goLines {
		gCount[s]++
	}
	for _, s := range blLines {
		bCount[s]++
	}
	var onlyGo, onlyBl []string
	for k, gc := range gCount {
		bc := bCount[k]
		if gc > bc {
			onlyGo = append(onlyGo, fmt.Sprintf("(x%d vs x%d) %s", gc, bc, k))
		}
	}
	for k, bc := range bCount {
		gc := gCount[k]
		if bc > gc {
			onlyBl = append(onlyBl, fmt.Sprintf("(x%d vs x%d) %s", bc, gc, k))
		}
	}
	sort.Strings(onlyGo)
	sort.Strings(onlyBl)
	var b strings.Builder
	fmt.Fprintf(&b, "go_rows=%d blood_rows=%d only_go=%d only_blood=%d", len(goLines), len(blLines), len(onlyGo), len(onlyBl))
	for i := 0; i < len(onlyGo) && i < maxShow; i++ {
		fmt.Fprintf(&b, "\n  -GO: %s", onlyGo[i])
	}
	for i := 0; i < len(onlyBl) && i < maxShow; i++ {
		fmt.Fprintf(&b, "\n  +BL: %s", onlyBl[i])
	}
	return b.String()
}

func defaultTableSpecs() []tableSpec {
	return []tableSpec{
		{
			Name:      "schema_meta",
			SQL:       `select version from schema_meta order by version`,
			Normalize: canonicalRows,
		},
		{
			Name: "spans",
			SQL: `select
				trace_id::varchar as trace_id,
				trace_state,
				span_id::varchar as span_id,
				parent_span_id::varchar as parent_span_id,
				flags,
				name,
				kind,
				start_time::varchar as start_time,
				end_time::varchar as end_time,
				dropped_attributes_count,
				dropped_events_count,
				dropped_links_count,
				status_code,
				status_message,
				service_name,
				otel_value_json(attributes)::varchar as attrs_json,
				otel_value_text(attributes) as attrs_text,
				resource.id::varchar as res_id,
				resource.payload_id::varchar as res_payload_id,
				resource.schema_url as res_schema_url,
				resource.dropped_attributes_count as res_dropped,
				otel_value_json(resource.attributes)::varchar as res_attrs_json,
				scope.id::varchar as scope_id,
				scope.name as scope_name,
				scope.version as scope_version,
				scope.schema_url as scope_schema_url,
				scope.dropped_attributes_count as scope_dropped,
				otel_value_json(scope.attributes)::varchar as scope_attrs_json
			from spans`,
			Normalize: canonicalRowsWithJSONCols(map[string]bool{
				"attrs_json": true, "res_attrs_json": true, "scope_attrs_json": true,
			}),
		},
		{
			Name: "events",
			SQL: `select
				trace_id::varchar as trace_id,
				span_id::varchar as span_id,
				ordinal,
				name,
				timestamp::varchar as timestamp,
				dropped_attributes_count,
				otel_value_json(attributes)::varchar as attrs_json
			from events`,
			Normalize: canonicalRowsWithJSONCols(map[string]bool{"attrs_json": true}),
		},
		{
			Name: "links",
			SQL: `select
				trace_id::varchar as trace_id,
				span_id::varchar as span_id,
				ordinal,
				linked_trace_id::varchar as linked_trace_id,
				linked_span_id::varchar as linked_span_id,
				trace_state,
				dropped_attributes_count,
				flags,
				otel_value_json(attributes)::varchar as attrs_json
			from links`,
			Normalize: canonicalRowsWithJSONCols(map[string]bool{"attrs_json": true}),
		},
		{
			Name: "logs",
			SQL: `select
				timestamp::varchar as timestamp,
				observed_timestamp::varchar as observed_timestamp,
				trace_id::varchar as trace_id,
				span_id::varchar as span_id,
				severity_text,
				severity_number,
				otel_value_json(body)::varchar as body_json,
				otel_value_text(body) as body_text,
				otel_value_json(attributes)::varchar as attrs_json,
				dropped_attributes_count,
				flags,
				event_name,
				service_name,
				resource.id::varchar as res_id,
				resource.payload_id::varchar as res_payload_id,
				resource.schema_url as res_schema_url,
				resource.dropped_attributes_count as res_dropped,
				otel_value_json(resource.attributes)::varchar as res_attrs_json,
				scope.id::varchar as scope_id,
				scope.name as scope_name,
				scope.version as scope_version,
				scope.schema_url as scope_schema_url,
				scope.dropped_attributes_count as scope_dropped,
				otel_value_json(scope.attributes)::varchar as scope_attrs_json
			from logs`,
			Normalize: canonicalRowsWithJSONCols(map[string]bool{
				"body_json": true, "attrs_json": true, "res_attrs_json": true, "scope_attrs_json": true,
			}),
		},
		{
			Name: "metric_records",
			SQL: `select
				id::varchar as id,
				resource_id::varchar as resource_id,
				resource_payload_id::varchar as resource_payload_id,
				scope_id::varchar as scope_id,
				name,
				description,
				unit,
				otel_value_json(metadata)::varchar as metadata_json,
				metric_type,
				aggregation_temporality,
				is_monotonic,
				service_name,
				resource.id::varchar as res_id,
				resource.payload_id::varchar as res_payload_id,
				resource.schema_url as res_schema_url,
				resource.dropped_attributes_count as res_dropped,
				otel_value_json(resource.attributes)::varchar as res_attrs_json,
				scope.id::varchar as scope_id_s,
				scope.name as scope_name,
				scope.version as scope_version,
				scope.schema_url as scope_schema_url,
				scope.dropped_attributes_count as scope_dropped,
				otel_value_json(scope.attributes)::varchar as scope_attrs_json
			from metric_records`,
			Normalize: canonicalRowsWithJSONCols(map[string]bool{
				"metadata_json": true, "res_attrs_json": true, "scope_attrs_json": true,
			}),
		},
		{
			Name: "metrics_view",
			SQL: `select
				id::varchar as id,
				resource_id::varchar as resource_id,
				resource_payload_id::varchar as resource_payload_id,
				scope_id::varchar as scope_id,
				name,
				description,
				unit,
				otel_value_json(metadata)::varchar as metadata_json,
				metric_type,
				aggregation_temporality,
				is_monotonic,
				service_name
			from metrics`,
			Normalize: canonicalRowsWithJSONCols(map[string]bool{"metadata_json": true}),
		},
		{
			Name: "metric_series_view",
			SQL: `select
				id::varchar as id,
				metric_id::varchar as metric_id,
				attribute_key,
				otel_value_json(attributes)::varchar as attrs_json
			from metric_series`,
			Normalize: canonicalRowsWithJSONCols(map[string]bool{"attrs_json": true}),
		},
		{
			Name: "metric_points",
			SQL: `select
				point_ordinal,
				metric_id::varchar as metric_id,
				resource_id::varchar as resource_id,
				series_id::varchar as series_id,
				timestamp::varchar as timestamp,
				start_time::varchar as start_time,
				flags,
				double_value,
				int_value::varchar as int_value,
				value_type,
				count::varchar as count,
				sum,
				min,
				max,
				bucket_counts::varchar as bucket_counts,
				explicit_bounds::varchar as explicit_bounds,
				scale,
				zero_count::varchar as zero_count,
				zero_threshold,
				positive_bucket_offset,
				positive_bucket_counts::varchar as positive_bucket_counts,
				negative_bucket_offset,
				negative_bucket_counts::varchar as negative_bucket_counts,
				otel_value_json(attributes)::varchar as attrs_json,
				attribute_key,
				exemplar_count
			from metric_points`,
			Normalize: canonicalRowsWithJSONCols(map[string]bool{"attrs_json": true}),
		},
		{
			Name: "metric_datapoints_view",
			SQL: `select
				metric_id::varchar as metric_id,
				series_id::varchar as series_id,
				timestamp::varchar as timestamp,
				start_time::varchar as start_time,
				flags,
				double_value,
				int_value::varchar as int_value,
				value_type,
				count::varchar as count,
				sum,
				min,
				max,
				bucket_counts::varchar as bucket_counts,
				explicit_bounds::varchar as explicit_bounds,
				scale,
				zero_count::varchar as zero_count,
				zero_threshold,
				positive_bucket_offset,
				positive_bucket_counts::varchar as positive_bucket_counts,
				negative_bucket_offset,
				negative_bucket_counts::varchar as negative_bucket_counts,
				otel_value_json(attributes)::varchar as attrs_json,
				resource.id::varchar as res_id,
				scope.id::varchar as scope_id
			from metric_datapoints`,
			Normalize: canonicalRowsWithJSONCols(map[string]bool{"attrs_json": true}),
		},
		{
			Name: "exemplars",
			SQL: `select
				metric_id::varchar as metric_id,
				exemplar_ordinal,
				timestamp::varchar as timestamp,
				double_value,
				int_value::varchar as int_value,
				trace_id::varchar as trace_id,
				span_id::varchar as span_id,
				otel_value_json(attributes)::varchar as attrs_json
			from exemplars`,
			Normalize: canonicalRowsWithJSONCols(map[string]bool{"attrs_json": true}),
		},
		{
			Name: "search_services",
			SQL: `select ref, name, namespace, name_kind, namespace_kind, name_preview, namespace_preview
				from search_services`,
			Normalize: canonicalRows,
		},
		{
			Name:      "search_service_resources",
			SQL:       `select resource_id::varchar as resource_id, service_ref from search_service_resources`,
			Normalize: canonicalRows,
		},
		{
			Name: "search_paths",
			SQL: `select identity, owner, path::varchar as path, kind, key, key_text, attribute_scope, is_attribute
				from search_paths`,
			Normalize: canonicalRowsWithJSONCols(map[string]bool{"path": true}),
		},
		{
			Name:      "search_values",
			SQL:       `select identity, kind, value from search_values`,
			Normalize: canonicalRows,
		},
		{
			Name: "search_postings",
			SQL: `select
				o.signal,
				o.owner,
				o.root_key,
				o.record_key,
				p.identity as path_identity,
				v.identity as value_identity
			from search_postings sp
			join search_owners o on o.id = sp.owner_id
			join search_paths p on p.id = sp.path_id
			join search_values v on v.id = sp.value_id`,
			Normalize: normalizeSearchPostingRows,
		},
		{
			Name: "search_tokens",
			SQL: `select
				token_hash::varchar as token_hash,
				token_len,
				sig0::varchar as sig0,
				sig1::varchar as sig1,
				sig2::varchar as sig2,
				sig3::varchar as sig3,
				token
			from search_tokens`,
			Normalize: canonicalRows,
		},
		{
			Name: "search_token_postings_non_logs",
			SQL: `select
				stp.signal,
				stp.root_id::varchar as root_id,
				st.token_hash::varchar as token_hash,
				st.token
			from search_token_postings stp
			join search_tokens st on st.id = stp.token_id
			where stp.signal in (0, 1, 2, 4)`,
			Normalize: canonicalRows,
		},
		{
			Name: "search_token_postings_logs_counts",
			SQL: `select
				stp.signal,
				st.token_hash::varchar as token_hash,
				st.token,
				count(*)::varchar as cnt
			from search_token_postings stp
			join search_tokens st on st.id = stp.token_id
			where stp.signal = 3
			group by stp.signal, st.token_hash, st.token`,
			Normalize: canonicalRows,
		},
	}
}

// expectedPureBloodMacros is the exact set of pure relational, time-bucket,
// Stage-A histogram pre-reduction, and typed VARIANT scan macros allowed in
// Blood's .duckdb catalog (zero JSON-wrapping, wire-hex, or preview macros).
var expectedPureBloodMacros = []string{
	"attribute_native_field",
	"bucket_start_utc",
	"bucket_width_ns",
	"diff_bucket_vectors",
	"downscale_exp_buckets",
	"epoch_ns",
	"exp_zero_cutoff",
	"floor_div",
	"fold_below_cutoff",
	"metric_points_for",
	"otel_search_text",
	"otel_type_kind",
	"otel_value_kind",
	"otel_value_text",
	"otel_value_text_parts",
	"pad_left_to_offset",
	"tz_offset_ns_at",
	"uuid_list",
	"zero_fold",
}

// checkBloodPureCatalog opens the pristine Blood-created DuckDB file READ_ONLY
// before the Go viewer touches it and verifies:
// (1) ZERO JSON-wrapping / wire-shaping / preview macros exist in the catalog,
// (2) the exact 19 pure columnar macros are installed (and legacy scalar
// sum_bucket_vectors is absent so Blood's streaming C aggregate takes over).
func checkBloodPureCatalog(ctx context.Context, bloodDB string) []tableCheck {
	db, err := sql.Open("duckdb", bloodDB+"?access_mode=READ_ONLY")
	if err != nil {
		return []tableCheck{{
			Name:   "blood_pure_catalog_open",
			Pass:   false,
			Detail: fmt.Sprintf("open blood db read-only: %v", err),
		}}
	}
	defer db.Close()

	rows, err := db.QueryContext(ctx, `
		select distinct function_name, coalesce(macro_definition, '')
		from duckdb_functions()
		where database_name = current_database()
		  and schema_name = 'main'
		  and function_type in ('macro', 'table_macro')
		  and internal = false
		order by 1, 2
	`)
	if err != nil {
		return []tableCheck{{
			Name:   "blood_pure_catalog_query",
			Pass:   false,
			Detail: fmt.Sprintf("query duckdb_functions(): %v", err),
		}}
	}
	defer rows.Close()

	seen := make(map[string]bool)
	var forbidden []string
	for rows.Next() {
		var name, def string
		if scanErr := rows.Scan(&name, &def); scanErr != nil {
			return []tableCheck{{
				Name:   "blood_pure_catalog_scan",
				Pass:   false,
				Detail: fmt.Sprintf("scan duckdb_functions(): %v", scanErr),
			}}
		}
		seen[name] = true
		lowerDef := strings.ToLower(def)
		if strings.Contains(lowerDef, "to_json") ||
			strings.Contains(lowerDef, "json_object") ||
			strings.Contains(lowerDef, "json_array") ||
			strings.Contains(lowerDef, "json_merge_patch") ||
			strings.Contains(lowerDef, "json_extract") ||
			strings.Contains(lowerDef, "otel_wire_json") ||
			strings.Contains(lowerDef, "otel_otlp_json") ||
			strings.HasSuffix(name, "_json") ||
			strings.HasSuffix(name, "_wire") ||
			strings.Contains(name, "preview") ||
			name == "attribute_document" ||
			name == "attribute_entries" ||
			name == "attribute_native_entries" ||
			name == "span_link_summaries" ||
			name == "sum_bucket_vectors" {
			forbidden = append(forbidden, name)
		}
	}
	if err := rows.Err(); err != nil {
		return []tableCheck{{
			Name:   "blood_pure_catalog_rows",
			Pass:   false,
			Detail: fmt.Sprintf("iterate duckdb_functions(): %v", err),
		}}
	}

	gotNames := make([]string, 0, len(seen))
	for name := range seen {
		gotNames = append(gotNames, name)
	}
	sort.Strings(gotNames)

	checks := make([]tableCheck, 0, 2)
	if len(forbidden) > 0 {
		sort.Strings(forbidden)
		checks = append(checks, tableCheck{
			Name:   "blood_pure_catalog_zero_wire_macros",
			BlRows: len(forbidden),
			Pass:   false,
			Detail: fmt.Sprintf("found forbidden JSON/wire macros in Blood catalog: %v", forbidden),
		})
	} else {
		checks = append(checks, tableCheck{
			Name:   "blood_pure_catalog_zero_wire_macros",
			GoRows: 0,
			BlRows: 0,
			Pass:   true,
		})
	}

	wantJoined := strings.Join(expectedPureBloodMacros, ",")
	gotJoined := strings.Join(gotNames, ",")
	if wantJoined != gotJoined {
		checks = append(checks, tableCheck{
			Name:   "blood_pure_catalog_kept_macros",
			GoRows: len(expectedPureBloodMacros),
			BlRows: len(gotNames),
			Pass:   false,
			Detail: fmt.Sprintf("pure macro set mismatch\n  WANT (%d): %s\n  GOT  (%d): %s",
				len(expectedPureBloodMacros), wantJoined, len(gotNames), gotJoined),
		})
	} else {
		checks = append(checks, tableCheck{
			Name:   "blood_pure_catalog_kept_macros",
			GoRows: len(expectedPureBloodMacros),
			BlRows: len(gotNames),
			Pass:   true,
		})
	}
	return checks
}

func compareDatabases(ctx context.Context, goSrv, bloodSrv *viewerServer) ([]tableCheck, error) {
	specs := defaultTableSpecs()
	checks := make([]tableCheck, 0, len(specs)+2)

	for _, spec := range specs {
		goRes, err := goSrv.querySQL(ctx, spec.SQL, oracleQueryLimit)
		if err != nil {
			checks = append(checks, tableCheck{Name: spec.Name, Pass: false, Detail: fmt.Sprintf("go query failed: %v", err)})
			continue
		}
		if goRes.Truncated {
			checks = append(checks, tableCheck{Name: spec.Name, Pass: false, Detail: "go query result truncated"})
			continue
		}
		blRes, err := bloodSrv.querySQL(ctx, spec.SQL, oracleQueryLimit)
		if err != nil {
			checks = append(checks, tableCheck{Name: spec.Name, Pass: false, Detail: fmt.Sprintf("blood query failed: %v", err)})
			continue
		}
		if blRes.Truncated {
			checks = append(checks, tableCheck{Name: spec.Name, Pass: false, Detail: "blood query result truncated"})
			continue
		}

		normGo := spec.Normalize(goRes.Rows, goRes.Columns)
		normBl := spec.Normalize(blRes.Rows, blRes.Columns)

		if len(normGo) != len(normBl) {
			checks = append(checks, tableCheck{
				Name:   spec.Name,
				GoRows: len(normGo),
				BlRows: len(normBl),
				Pass:   false,
				Detail: diffSortedMultiset(normGo, normBl, 5),
			})
			continue
		}
		mismatch := false
		for i := range normGo {
			if normGo[i] != normBl[i] {
				mismatch = true
				break
			}
		}
		if mismatch {
			checks = append(checks, tableCheck{
				Name:   spec.Name,
				GoRows: len(normGo),
				BlRows: len(normBl),
				Pass:   false,
				Detail: diffSortedMultiset(normGo, normBl, 5),
			})
			continue
		}
		checks = append(checks, tableCheck{
			Name:   spec.Name,
			GoRows: len(normGo),
			BlRows: len(normBl),
			Pass:   true,
		})
	}

	// Verify schema_meta version is strictly 30 on Blood.
	verRes, err := bloodSrv.querySQL(ctx, `select version from schema_meta`, 10)
	if err != nil || len(verRes.Rows) != 1 || fmt.Sprint(verRes.Rows[0][0]) != "30" {
		detail := fmt.Sprintf("expected single row version=30, got %v (err=%v)", verRes.Rows, err)
		checks = append(checks, tableCheck{Name: "schema_meta_v30", Pass: false, Detail: detail})
	} else {
		checks = append(checks, tableCheck{Name: "schema_meta_v30", GoRows: 1, BlRows: 1, Pass: true})
	}

	// Verify zero duplicate (signal, root_id, token_id) rows in search_token_postings.
	dupRes, err := bloodSrv.querySQL(ctx, `select (count(*) - count(distinct (signal, root_id, token_id)))::varchar as dups from search_token_postings`, 10)
	if err != nil || len(dupRes.Rows) != 1 || fmt.Sprint(dupRes.Rows[0][0]) != "0" {
		detail := fmt.Sprintf("expected 0 duplicates, got %v (err=%v)", dupRes.Rows, err)
		checks = append(checks, tableCheck{Name: "search_token_postings_unique", Pass: false, Detail: detail})
	} else {
		checks = append(checks, tableCheck{Name: "search_token_postings_unique", GoRows: 1, BlRows: 1, Pass: true})
	}

	return checks, nil
}

var volatileStatsKeys = map[string]bool{
	"dbSizeBytes":       true,
	"databaseSizeBytes": true,
	"walSizeBytes":      true,
	"storageBytes":      true,
	"memoryBytes":       true,
	"dbBytes":           true,
}

var randomIDKeys = map[string]bool{
	"logRef":            true,
	"logID":             true,
	"eventID":           true,
	"linkID":            true,
	"recordID":          true,
	"datapointID":       true,
	"metricDatapointID": true,
	"exemplarID":        true,
}

func normalizeCLIJSON(v any, stripStatsSize bool) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			if stripStatsSize && volatileStatsKeys[k] {
				continue
			}
			if stripStatsSize && k == "storage" {
				if sm, ok := val.(map[string]any); ok {
					sc := make(map[string]any, len(sm))
					for sk, sv := range sm {
						if sk == "sizeBytes" {
							continue
						}
						sc[sk] = normalizeCLIJSON(sv, false)
					}
					out[k] = sc
					continue
				}
			}
			if randomIDKeys[k] {
				if s, ok := val.(string); ok && looksLikeUUID(s) {
					out[k] = "<uuid>"
					continue
				}
			}
			out[k] = normalizeCLIJSON(val, stripStatsSize)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = normalizeCLIJSON(val, stripStatsSize)
		}
		return out
	default:
		return v
	}
}

// normalizeLogRows handles logs where `logRef`/`id` is a random UUID and sorts rows
// deterministically in case timestamps tie.
func normalizeLogCLIJSON(v any) any {
	normRow := func(row any) any {
		rm, isMap := row.(map[string]any)
		if !isMap {
			return normalizeCLIJSON(row, false)
		}
		rc := make(map[string]any, len(rm))
		for rk, rv := range rm {
			if (rk == "id" || rk == "logRef" || rk == "logID" || rk == "log_id") && rv != nil {
				if s, isStr := rv.(string); isStr && looksLikeUUID(s) {
					rc[rk] = "<uuid>"
					continue
				}
			}
			rc[rk] = normalizeCLIJSON(rv, false)
		}
		return rc
	}
	if arr, ok := v.([]any); ok {
		normRows := make([]any, len(arr))
		for i, row := range arr {
			normRows[i] = normRow(row)
		}
		sort.Slice(normRows, func(i, j int) bool {
			return marshalCanonical(normRows[i]) < marshalCanonical(normRows[j])
		})
		return normRows
	}
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	out := make(map[string]any, len(m))
	for k, val := range m {
		if k == "rows" {
			if rows, isArr := val.([]any); isArr {
				normRows := make([]any, len(rows))
				for i, row := range rows {
					normRows[i] = normRow(row)
				}
				sort.Slice(normRows, func(i, j int) bool {
					return marshalCanonical(normRows[i]) < marshalCanonical(normRows[j])
				})
				out[k] = normRows
				continue
			}
		}
		out[k] = normalizeCLIJSON(val, false)
	}
	return out
}

// compareMetricSummariesJSON verifies exact equality on every field, allowing lastValue
// to differ only when search_summaries.sql breaks a timestamp tie by random datapoint UUID
// (verified directly against metric_points on both servers).
func compareMetricSummariesJSON(ctx context.Context, goSrv, bloodSrv *viewerServer, goVal, blVal any) (bool, string) {
	goArr, okG := goVal.([]any)
	blArr, okB := blVal.([]any)
	if !okG || !okB {
		gs, bs := marshalCanonical(goVal), marshalCanonical(blVal)
		return gs == bs, fmt.Sprintf("CLI JSON mismatch\n  GO: %s\n  BL: %s", gs, bs)
	}
	if len(goArr) != len(blArr) {
		return false, fmt.Sprintf("metric summary count mismatch: go=%d blood=%d", len(goArr), len(blArr))
	}
	for i := range goArr {
		gm, okG := goArr[i].(map[string]any)
		bm, okB := blArr[i].(map[string]any)
		if !okG || !okB {
			gs, bs := marshalCanonical(goArr[i]), marshalCanonical(blArr[i])
			if gs != bs {
				return false, fmt.Sprintf("row %d mismatch\n  GO: %s\n  BL: %s", i, gs, bs)
			}
			continue
		}
		gc := make(map[string]any, len(gm))
		bc := make(map[string]any, len(bm))
		for k, v := range gm {
			if k != "lastValue" {
				gc[k] = v
			}
		}
		for k, v := range bm {
			if k != "lastValue" {
				bc[k] = v
			}
		}
		if marshalCanonical(gc) != marshalCanonical(bc) {
			return false, fmt.Sprintf("row %d mismatch (non-lastValue)\n  GO: %s\n  BL: %s", i, marshalCanonical(goArr[i]), marshalCanonical(blArr[i]))
		}
		gv, bv := marshalCanonical(gm["lastValue"]), marshalCanonical(bm["lastValue"])
		if gv == bv {
			continue
		}
		metricRef := fmt.Sprint(gm["metricRef"])
		lastSeen := fmt.Sprint(gm["lastSeen"])
		sql := fmt.Sprintf(
			`select distinct double_wire_json(coalesce(double_value, int_value))::varchar as v from metric_points where metric_id = '%s'::uuid and timestamp = %s::ubigint and (double_value is not null or int_value is not null)`,
			metricRef, lastSeen,
		)
		gr, errG := goSrv.querySQL(ctx, sql, 10000)
		br, errB := bloodSrv.querySQL(ctx, sql, 10000)
		if errG != nil || errB != nil {
			return false, fmt.Sprintf("row %d lastValue tie-break check failed (goErr=%v, blErr=%v)", i, errG, errB)
		}
		gSet := make(map[string]bool, len(gr.Rows))
		for _, r := range gr.Rows {
			gSet[canonicalJSONField(r[0])] = true
		}
		bSet := make(map[string]bool, len(br.Rows))
		for _, r := range br.Rows {
			bSet[canonicalJSONField(r[0])] = true
		}
		if len(gSet) <= 1 || !gSet[gv] || !bSet[bv] || marshalCanonical(gSet) != marshalCanonical(bSet) {
			return false, fmt.Sprintf("row %d lastValue mismatch (metricRef=%s, lastSeen=%s, go=%s, blood=%s, distinct_at_ts=%d)",
				i, metricRef, lastSeen, gv, bv, len(gSet))
		}
	}
	return true, ""
}

func parseJSONPreserveNumbers(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return v, nil
}

func compareCLICommands(ctx context.Context, goSrv, bloodSrv *viewerServer) ([]tableCheck, error) {
	type cliCase struct {
		name           string
		args           []string
		stripStatsSize bool
		isLogs         bool
		isMetrics      bool
	}
	cases := []cliCase{
		{name: "cli:stats", args: []string{"stats", "--json"}, stripStatsSize: true},
		{name: "cli:services", args: []string{"services", "--all-time", "--limit", "1000", "--json"}},
		{name: "cli:traces", args: []string{"traces", "--all-time", "--limit", "1000", "--json"}},
		{name: "cli:logs", args: []string{"logs", "--all-time", "--limit", "1000", "--json"}, isLogs: true},
		{name: "cli:metrics", args: []string{"metrics", "--all-time", "--limit", "1000", "--json"}, isMetrics: true},
		{name: "cli:attributes_keys", args: []string{"attributes", "keys", "--all-time", "--limit", "1000", "--json"}},
	}

	// Discover distinct trace IDs (up to 5) to exercise `trace <trace-id>`.
	trRes, err := goSrv.querySQL(ctx, `select distinct trace_id::varchar as trace_id from spans order by 1`, 5)
	if err == nil {
		for _, row := range trRes.Rows {
			if len(row) == 1 && row[0] != nil {
				tid := fmt.Sprint(row[0])
				cases = append(cases, cliCase{
					name: "cli:trace:" + tid,
					args: []string{"trace", tid, "--json"},
				})
			}
		}
	}

	checks := make([]tableCheck, 0, len(cases))
	for _, tc := range cases {
		goArgs := append([]string{tc.args[0]}, append([]string{"--endpoint", goSrv.endpoint}, tc.args[1:]...)...)
		blArgs := append([]string{tc.args[0]}, append([]string{"--endpoint", bloodSrv.endpoint}, tc.args[1:]...)...)
		// `attributes keys` expects --endpoint before subcommand or on persistent flag (both work, insert after subcommand 2nd arg if attributes).
		if tc.args[0] == "attributes" && len(tc.args) >= 2 {
			goArgs = append([]string{"attributes", tc.args[1], "--endpoint", goSrv.endpoint}, tc.args[2:]...)
			blArgs = append([]string{"attributes", tc.args[1], "--endpoint", bloodSrv.endpoint}, tc.args[2:]...)
		}

		goRaw, err := goSrv.runCLI(ctx, goArgs...)
		if err != nil {
			checks = append(checks, tableCheck{Name: tc.name, Pass: false, Detail: fmt.Sprintf("go cli failed: %v", err)})
			continue
		}
		blRaw, err := bloodSrv.runCLI(ctx, blArgs...)
		if err != nil {
			checks = append(checks, tableCheck{Name: tc.name, Pass: false, Detail: fmt.Sprintf("blood cli failed: %v", err)})
			continue
		}

		goVal, err := parseJSONPreserveNumbers(goRaw)
		if err != nil {
			checks = append(checks, tableCheck{Name: tc.name, Pass: false, Detail: fmt.Sprintf("parse go json: %v\nraw: %s", err, string(goRaw))})
			continue
		}
		blVal, err := parseJSONPreserveNumbers(blRaw)
		if err != nil {
			checks = append(checks, tableCheck{Name: tc.name, Pass: false, Detail: fmt.Sprintf("parse blood json: %v\nraw: %s", err, string(blRaw))})
			continue
		}

		if tc.isMetrics {
			ok, detail := compareMetricSummariesJSON(ctx, goSrv, bloodSrv, goVal, blVal)
			if !ok {
				checks = append(checks, tableCheck{Name: tc.name, Pass: false, Detail: detail})
			} else {
				checks = append(checks, tableCheck{Name: tc.name, Pass: true})
			}
			continue
		}

		var goNorm, blNorm any
		if tc.isLogs {
			goNorm = normalizeLogCLIJSON(goVal)
			blNorm = normalizeLogCLIJSON(blVal)
		} else {
			goNorm = normalizeCLIJSON(goVal, tc.stripStatsSize)
			blNorm = normalizeCLIJSON(blVal, tc.stripStatsSize)
		}

		goStr := marshalCanonical(goNorm)
		blStr := marshalCanonical(blNorm)
		if goStr != blStr {
			if len(goStr) > 600 {
				goStr = goStr[:600] + "..."
			}
			if len(blStr) > 600 {
				blStr = blStr[:600] + "..."
			}
			checks = append(checks, tableCheck{
				Name:   tc.name,
				Pass:   false,
				Detail: fmt.Sprintf("CLI JSON mismatch\n  GO: %s\n  BL: %s", goStr, blStr),
			})
			continue
		}
		checks = append(checks, tableCheck{Name: tc.name, Pass: true})
	}
	return checks, nil
}
