# Operational parity compile-fail & caps:[] proofs (sourced by scripts/run_compile_fail_tests.sh)
# Parses structured `blood check --json` output with `jq` to verify `.ok`, zero `syntax_error`,
# exact compiler diagnostic codes, and `caps: []` purity against actual production sources.

if ! command -v jq >/dev/null 2>&1; then
  echo "FAIL [harness] jq is required for structured blood check --json verification"
  FAIL=$((FAIL + 1))
  return 0 2>/dev/null || exit 1
fi

OPS_PARITY_DEPS='        Dep { name: "ids" }
        Dep { name: "redaction" }
        Dep { name: "settings" }
        Dep { name: "ingest" }
        Dep { name: "sample_telemetry" }
        Dep { name: "duckdb_sys", allow_ffi: true }
        Dep { name: "session", allow_ffi: true }
        Dep { name: "otlp_file_io", allow_ffi: true, caps: [.Clock, .Fs, .Net, .Process, .Random, .Scheduler] }'

assert_json_check_ok() {
  local label="$1"
  local stderr_file="$TMP_BASE/probe.stderr"
  set +e
  out=$(cd "$WS" && "$BLOOD" --db "$TMP_BASE/.store" check --json probe 2>"$stderr_file")
  rc=$?
  set -e
  if [ "$rc" -eq 0 ] && printf '%s' "$out" | jq -e '.ok == true and ((.diagnostics // []) | length == 0)' >/dev/null 2>&1; then
    echo "PASS [positive control --json] $label"
    PASS=$((PASS + 1))
  else
    echo "FAIL [positive control --json] $label failed unexpectedly (rc=$rc):"
    echo "$out"
    cat "$stderr_file"
    FAIL=$((FAIL + 1))
  fi
}

assert_json_check_rejected() {
  local label="$1"
  local expect_code_re="$2"
  local stderr_file="$TMP_BASE/probe.stderr"
  set +e
  out=$(cd "$WS" && "$BLOOD" --db "$TMP_BASE/.store" check --json probe 2>"$stderr_file")
  rc=$?
  set -e
  if [ "$rc" -eq 0 ]; then
    echo "FAIL [compile-fail --json] $label: compiled successfully (should have been rejected!)"
    FAIL=$((FAIL + 1))
    return
  fi
  if ! printf '%s' "$out" | jq -e '.ok == false and ((.diagnostics // []) | type == "array") and ((.diagnostics // []) | length > 0)' >/dev/null 2>&1; then
    echo "FAIL [compile-fail --json] $label: expected structured JSON with ok:false and diagnostics, got:"
    echo "$out"
    cat "$stderr_file"
    FAIL=$((FAIL + 1))
    return
  fi
  if ! printf '%s' "$out" | jq -e '[.diagnostics[] | tostring | select(test("syntax_error"; "i"))] | length == 0' >/dev/null 2>&1; then
    echo "FAIL [compile-fail --json] $label: probe triggered syntax_error instead of semantic check:"
    printf '%s' "$out" | jq '.diagnostics'
    FAIL=$((FAIL + 1))
    return
  fi
  local matched
  matched=$(printf '%s' "$out" | jq -r --arg re "$expect_code_re" '
    [.diagnostics[] | tostring | select(test("\\[(check|access|load)\\] rejected (" + $re + "):"; "i"))] | .[0] // empty
  ' 2>/dev/null || true)
  if [ -n "$matched" ]; then
    local short_match
    short_match=$(printf '%s' "$matched" | head -n 1 | sed -E 's/^(\[(check|access|load)\] rejected [^:]+:).*/\1/')
    echo "PASS [compile-fail --json] $label -> $short_match"
    PASS=$((PASS + 1))
  else
    echo "FAIL [compile-fail --json] $label: rejected, but diagnostics did not match /(${expect_code_re})/:"
    printf '%s' "$out" | jq '.diagnostics'
    FAIL=$((FAIL + 1))
  fi
}

run_json_positive() {
  local label="$1"
  local deps="$2"
  local body="$3"
  local manifest_extra="${4:-}"
  write_probe "$deps" "$body" "$manifest_extra"
  assert_json_check_ok "$label"
}

run_json_negative() {
  local label="$1"
  local expect_code_re="$2"
  local deps="$3"
  local body="$4"
  local manifest_extra="${5:-}"
  write_probe "$deps" "$body" "$manifest_extra"
  assert_json_check_rejected "$label" "$expect_code_re"
}

assert_ops_pure_manifest() {
  local pkg_rel="$1"
  local manifest="$ROOT/$pkg_rel/package.blood"
  if grep -Eq '^[[:space:]]*caps:[[:space:]]*\[\][[:space:]]*$' "$manifest"; then
    echo "PASS [manifest] ${pkg_rel} declares caps: []"
    PASS=$((PASS + 1))
  else
    echo "FAIL [manifest] ${pkg_rel} missing caps: [] in $manifest"
    FAIL=$((FAIL + 1))
  fi
}

# Manifest purity assertions.
assert_ops_pure_manifest "pkg/settings"
assert_ops_pure_manifest "pkg/sample_telemetry"

# Positive control: valid settings + sample_telemetry + otlp_file_io + SnapshotLease composition.
run_json_positive "ops_parity_control" "$OPS_PARITY_DEPS" 'namespace probe

pub fn valid_ops_flow(
    coord: session.Coordinator
    raw_jsonl: [u8]
) -> bool needs { duckdb_sys.DuckDb, ingest.TelemetrySink, std.sys.Fs } fails {
    settings.Error
    ingest.SinkError
    otlp_file_io.ImportError
    session.Error
} {
    let resolved = settings.resolve_for_ram(settings.FileValues.empty(), settings.Overrides.empty(), 16u64 << 30u64)?
    let sid = settings.storage_id_from_canonical(.Managed, "/tmp/demo")
    let _valid_sid = settings.validate_storage_id(sid.to_owned_str())?
    let bundle = sample_telemetry.generate_bundle(sample_telemetry.SampleConfig.default())
    let _srep = sample_telemetry.emit_sample_bundle(move bundle)?
    let cfg = otlp_file_io.ImportConfig.default()
    let _irep = otlp_file_io.import_otlp_bytes("mem.jsonl", raw_jsonl, cfg)?
    let lease = coord.acquire_snapshot_lease()?
    let _p = lease.active_path()
    session.SnapshotLease.finish(move lease)?
    resolved.effective().browser_port == 8000i32
}
'

# O1. External callers cannot forge settings.Resolved directly bypassing resolve().
run_json_negative "ops_settings_forge_resolved" "privacy_violation" "$OPS_PARITY_DEPS" 'namespace probe

pub fn forge_resolved() -> settings.Resolved {
    let defs = settings.defaults_for_ram(0u64)
    settings.Resolved {
        effective: defs.clone()
        saved: settings.FileValues.empty()
        defaults: move defs
        sources: settings.default_sources()
    }
}
'

# O2. External callers cannot forge settings.StorageId directly bypassing SHA-256 / hex validation.
run_json_negative "ops_settings_forge_storage_id" "privacy_violation" "$OPS_PARITY_DEPS" 'namespace probe

pub fn forge_sid() -> settings.StorageId {
    settings.StorageId { hex: "not-a-valid-sha256" }
}
'

# O3. External callers cannot mutate sealed settings.Resolved fields.
run_json_negative "ops_settings_mutate_resolved_field" "sealed_field_write|privacy_violation" "$OPS_PARITY_DEPS" 'namespace probe

pub fn tamper_resolved(mut r: settings.Resolved) {
    r.effective = settings.defaults_for_ram(0u64)
}
'

# O4a & O4b: Verify actual production `pkg/settings/*.blood` sources compile verbatim under `caps: []`
# and reject ambient `std.sys.SystemFs` / `std.sys.SystemProcess` inside that pure context.
write_pure_settings_probe() {
  local extra_body="$1"
  rm -rf "$WS/probe"
  mkdir -p "$WS/probe"
  cat > "$WS/probe/package.blood" <<EOF
Package {
    name: "probe"
    caps: []
    deps: [
        Dep { name: "redaction" }
    ]
}
EOF
  for f in settings.blood size.blood json.blood storage_id.blood store.blood; do
    sed '1s/^namespace settings$/namespace probe/' "$ROOT/pkg/settings/$f" > "$WS/probe/$f"
  done
  printf "%s\n" "$extra_body" > "$WS/probe/probe_extra.blood"
}

write_pure_settings_probe 'namespace probe

pub fn verify_pure_settings() -> bool fails { Error } {
    let res = resolve_for_ram(FileValues.empty(), Overrides.empty(), 16u64 << 30u64)?
    res.effective().browser_port == 8000i32
}
'
assert_json_check_ok "ops_settings_prod_sources_pure_caps_empty_control"

write_pure_settings_probe 'namespace probe

pub fn leak_fs_in_settings() -> bool {
    provide { std.sys.SystemFs } {
        std.sys.Fs.exists("/tmp") catch { _ => false }
    }
}
'
assert_json_check_rejected "ops_settings_prod_sources_cannot_provide_fs" "service_wiring"

# O5. Dropping linear sample_telemetry.SampleBundle without consuming via Policy/TelemetrySink must fail.
run_json_negative "ops_sample_drop_linear_bundle" "linear_not_consumed" "$OPS_PARITY_DEPS" 'namespace probe

pub fn leak_sample_bundle() {
    let _b = sample_telemetry.generate_bundle(sample_telemetry.SampleConfig.default())
}
'

# O6. Reading private unredacted traces field on SampleBundle must fail privacy check.
run_json_negative "ops_sample_read_bundle_priv_field" "sealed_field_read|privacy_violation" "$OPS_PARITY_DEPS" 'namespace probe

pub fn peek_sample_bundle(move b: sample_telemetry.SampleBundle) -> u64 {
    let n = b.traces.item_count()
    let (t, l, m) = sample_telemetry.SampleBundle.into_parts(move b)
    let .Ok(p) = try redaction.Policy.default() else { return n }
    let _rt = p.redact_traces(move t)
    let _rl = p.redact_logs(move l)
    let _rm = p.redact_metrics(move m)
    n
}
'

# O7. Passing pre-redacted RedactedTraces into ingest.TelemetrySink.submit_traces must fail type check.
run_json_negative "ops_sample_sink_rejects_redacted_bypass" "type_mismatch" "$OPS_PARITY_DEPS" 'namespace probe

pub fn bypass_sink(red: redaction.RedactedTraces) -> ingest.SubmitReport needs { ingest.TelemetrySink } fails { ingest.SinkError } {
    ingest.TelemetrySink.submit_traces(move red)?
}
'

# O8a & O8b: Verify actual production `pkg/sample_telemetry/lib.blood` compiles verbatim under `caps: []`
# and refuses `std.sys.Net.Live` inside that pure context.
write_pure_sample_probe() {
  local extra_body="$1"
  rm -rf "$WS/probe"
  mkdir -p "$WS/probe"
  cat > "$WS/probe/package.blood" <<EOF
Package {
    name: "probe"
    caps: []
    deps: [
        Dep { name: "ids" }
        Dep { name: "redaction" }
        Dep { name: "ingest" }
    ]
}
EOF
  sed '1s/^namespace sample_telemetry$/namespace probe/' "$ROOT/pkg/sample_telemetry/lib.blood" > "$WS/probe/lib.blood"
  printf "%s\n" "$extra_body" > "$WS/probe/probe_extra.blood"
}

write_pure_sample_probe 'namespace probe

pub fn verify_pure_sample() -> SampleReport needs { ingest.TelemetrySink } fails { ingest.SinkError } {
    emit_sample(SampleConfig.default())?
}
'
assert_json_check_ok "ops_sample_prod_sources_pure_caps_empty_control"

write_pure_sample_probe 'namespace probe

pub fn leak_net_in_sample() -> std.os.Fd fails { std.sys.IoError } {
    provide { std.sys.Net.Live } {
        std.sys.Net.connect(std.sys.SocketAddr.localhost(4318u16), .None)?
    }
}
'
assert_json_check_rejected "ops_sample_prod_sources_cannot_provide_net" "service_wiring"

# O9. External callers cannot forge otlp_file_io.ImportConfig with zero/unbounded limits.
run_json_negative "ops_import_forge_config" "privacy_violation" "$OPS_PARITY_DEPS" 'namespace probe

pub fn forge_import_cfg() -> otlp_file_io.ImportConfig {
    otlp_file_io.ImportConfig {
        max_request_bytes: 0u64
        max_file_bytes: 0u64
        budget: redaction.IngestBudget.default()
    }
}
'

# O10. Calling otlp_file_io.import_otlp_file without needs { ingest.TelemetrySink } must fail effect wiring.
run_json_negative "ops_import_requires_telemetry_sink" "service_wiring" "$OPS_PARITY_DEPS" 'namespace probe

pub fn import_without_sink(path: str) -> otlp_file_io.ImportFileReport needs { std.sys.Fs } fails { otlp_file_io.ImportError } {
    otlp_file_io.import_otlp_file(path, otlp_file_io.ImportConfig.default())?
}
'

# O11. Dropping linear session.SnapshotLease without calling SnapshotLease.finish must fail.
run_json_negative "ops_snapshot_drop_linear_lease" "linear_not_consumed" "$OPS_PARITY_DEPS" 'namespace probe

pub fn leak_snapshot_lease(coord: session.Coordinator) needs { duckdb_sys.DuckDb, std.sys.Fs } fails { session.Error } {
    let _lease = coord.acquire_snapshot_lease()?
}
'

# O12. Forging session.SnapshotLease directly must fail privacy check.
run_json_negative "ops_snapshot_forge_lease" "privacy_violation" "$OPS_PARITY_DEPS" 'namespace probe

pub fn forge_snapshot_lease(coord: session.Coordinator) -> session.SnapshotLease {
    session.SnapshotLease {
        coord: session.Coordinator.share(coord)
        active_path: "/tmp/evil.duckdb"
        epoch_id: 1u64
        commit_gen: 1u64
    }
}
'

# O13 & O14: Verify production `otlp_file_io/import_framer.blood` compiles verbatim under `caps: []`
# with zero Fs/Net/DuckDB dependencies, and refuses `std.sys.Fs` inside that pure context.
write_pure_import_framer_probe() {
  local extra_body="$1"
  rm -rf "$WS/probe"
  mkdir -p "$WS/probe"
  cat > "$WS/probe/package.blood" <<EOF
Package {
    name: "probe"
    caps: []
    deps: [
        Dep { name: "ids" }
        Dep { name: "redaction" }
        Dep { name: "ingest" }
    ]
}
EOF
  sed '1s/^namespace otlp_file_io$/namespace probe/' "$ROOT/pkg/otlp_file_io/import_framer.blood" > "$WS/probe/import_framer.blood"
  printf "%s\n" "$extra_body" > "$WS/probe/lib.blood"
}

write_pure_import_framer_probe 'namespace probe

pub fn verify_pure_framer(raw: [u8]) -> u64 fails { ImportError } {
    let plan = plan_otlp_json_import(raw, DEFAULT_MAX_REQUEST_BYTES)?
    plan.batches.len()
}
'
assert_json_check_ok "ops_import_framer_pure_caps_empty_control"

write_pure_import_framer_probe 'namespace probe

pub fn illegal_fs_in_framer(path: str) -> bool {
    provide { std.sys.SystemFs } {
        std.sys.Fs.exists(path) catch { _ => false }
    }
}
'
assert_json_check_rejected "ops_import_framer_cannot_provide_fs" "service_wiring"
