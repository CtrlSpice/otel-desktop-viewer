#!/usr/bin/env bash
# Structured `blood check --json` + `jq` compile-fail & purity proofs for
# `pkg/arrow_ipc_read` and `pkg/otap` (sourced by `run_compile_fail_tests.sh`,
# or runnable standalone via `./scripts/compile_fail_otap.sh`).

OTAP_STANDALONE=0
if [[ "${BASH_SOURCE[0]}" == "${0}" ]]; then
  set -euo pipefail
  OTAP_STANDALONE=1
  BLOOD="${BLOOD:-$(command -v blood 2>/dev/null || echo "$HOME/.blood/bin/blood")}"
  export BLOOD_JOBS="${BLOOD_JOBS:-2}"
  ROOT="$(cd "$(dirname "$0")/.." && pwd)"
  TMP_BASE="$(mktemp -d "${TMPDIR:-/tmp}/blood-compile-fail-otap.XXXXXX")"
  trap 'rm -rf "$TMP_BASE"' EXIT
  WS="$TMP_BASE/ws"
  mkdir -p "$WS/pkg" "$WS/probe"
  MEMBERS=""
  for rel in pkg/ids pkg/hostguard pkg/signals pkg/self_telemetry pkg/redaction pkg/variant pkg/ingest pkg/arrow_ipc_read pkg/otap pkg/receiver_otlp_http; do
    mkdir -p "$WS/$rel"
    tar -C "$ROOT/$rel" --exclude='vendor' --exclude='.blood' -cf - . | tar -C "$WS/$rel" -xf -
    MEMBERS="${MEMBERS}        \"$rel\"\n"
  done
  if [ -f "$ROOT/package.lock" ]; then
    cp "$ROOT/package.lock" "$WS/package.lock"
  fi
  if [ -d "$ROOT/.blood/pkgs" ]; then
    mkdir -p "$WS/.blood"
    ln -s "$ROOT/.blood/pkgs" "$WS/.blood/pkgs"
  fi
  cat > "$WS/workspace.blood" <<EOF
Workspace {
    toolchain: "0.0.26"
    members: [
$(printf "%b" "$MEMBERS")
        "probe"
    ]
    grants: [
        Grant { via: ["http", "schedule"], caps: [.Clock] }
        Grant { via: ["http", "tls"], caps: [.Fs] }
        Grant { via: ["http", "tls.io"], caps: [.Fs, .Net] }
    ]
}
EOF
  PASS=0
  FAIL=0
fi

command -v jq >/dev/null 2>&1 || {
  echo "FAIL: jq is required for structured blood check --json verification"
  exit 1
}

write_otap_json_probe() {
  local deps="$1"
  local body="$2"
  local manifest_extra="${3:-}"
  rm -rf "$WS/probe"
  mkdir -p "$WS/probe"
  {
    printf 'Package {\n    name: "probe"\n'
    if [ -n "$manifest_extra" ]; then
      printf '%s\n' "$manifest_extra"
    fi
    printf '    deps: [\n%s\n    ]\n}\n' "$deps"
  } > "$WS/probe/package.blood"
  printf "%s\n" "$body" > "$WS/probe/lib.blood"
}

run_otap_json_positive() {
  local label="$1"
  local deps="$2"
  local body="$3"
  local manifest_extra="${4:-}"
  write_otap_json_probe "$deps" "$body" "$manifest_extra"
  set +e
  local out
  out=$(cd "$WS" && "$BLOOD" --db "$TMP_BASE/.store" check --json probe 2>/dev/null)
  local rc=$?
  set -e
  if [ "$rc" -eq 0 ] && printf '%s' "$out" | jq -e '.ok == true and (.diagnostics | length) == 0' >/dev/null 2>&1; then
    echo "PASS [positive control --json] $label"
    PASS=$((PASS + 1))
  else
    echo "FAIL [positive control --json] $label failed unexpectedly (rc=$rc):"
    echo "$out"
    FAIL=$((FAIL + 1))
  fi
}

run_otap_json_negative() {
  local label="$1"
  local expect_re="$2"
  local deps="$3"
  local body="$4"
  local manifest_extra="${5:-}"
  write_otap_json_probe "$deps" "$body" "$manifest_extra"
  set +e
  local out
  out=$(cd "$WS" && "$BLOOD" --db "$TMP_BASE/.store" check --json probe 2>/dev/null)
  local rc=$?
  set -e
  if [ "$rc" -eq 0 ]; then
    echo "FAIL [compile-fail --json] $label: compiled successfully (should have been rejected!)"
    FAIL=$((FAIL + 1))
    return
  fi
  if printf '%s' "$out" | jq -e --arg re "$expect_re" '.ok == false and ((.diagnostics | length) > 0) and any(.diagnostics[]; test($re; "i"))' >/dev/null 2>&1; then
    local first_diag
    first_diag=$(printf '%s' "$out" | jq -r --arg re "$expect_re" '[.diagnostics[] | select(test($re; "i"))][0] | split("\n")[0]')
    echo "PASS [compile-fail --json] $label -> $first_diag"
    PASS=$((PASS + 1))
  else
    echo "FAIL [compile-fail --json] $label: rejected (rc=$rc), but JSON diagnostics did not match /$expect_re/:"
    echo "$out"
    FAIL=$((FAIL + 1))
  fi
}

OTAP_PURE_DEPS='        Dep { name: "ids" }
        Dep { name: "redaction" }
        Dep { name: "variant" }
        Dep { name: "ingest" }
        Dep { name: "arrow_ipc_read" }
        Dep { name: "otap" }'

# 1. Verify production `pkg/arrow_ipc_read` and `pkg/otap` both declare `caps: []` and check clean via `--json`.
write_otap_json_probe "$OTAP_PURE_DEPS" 'namespace probe' '    caps: []'
for pkg_rel in pkg/arrow_ipc_read pkg/otap; do
  if ! grep -Eq '^[[:space:]]*caps:[[:space:]]*\[\]' "$WS/$pkg_rel/package.blood"; then
    echo "FAIL [caps audit] $pkg_rel/package.blood must declare caps: []"
    FAIL=$((FAIL + 1))
  else
    set +e
    out=$(cd "$WS" && "$BLOOD" --db "$TMP_BASE/.store" check --json "$pkg_rel" 2>/dev/null)
    rc=$?
    set -e
    if [ "$rc" -eq 0 ] && printf '%s' "$out" | jq -e '.ok == true and (.diagnostics | length) == 0' >/dev/null 2>&1; then
      echo "PASS [caps:[] verified --json] $pkg_rel"
      PASS=$((PASS + 1))
    else
      echo "FAIL [caps:[] verified --json] $pkg_rel (rc=$rc):"
      echo "$out"
      FAIL=$((FAIL + 1))
    fi
  fi
done

# 2. Positive control: pure `caps: []` caller decodes OTAP traces and redacts linear `UnredactedTraces`.
run_otap_json_positive "otap_pure_caps_empty_control" "$OTAP_PURE_DEPS" 'namespace probe

pub fn decode_and_redact_traces(wire: [u8]) -> u64 fails { redaction.PolicyError, otap.BatchNoData } {
    let pol = redaction.Policy.default()?
    let sess = otap.Session.new(ingest.SignalKind.Traces, otap.SessionConfig.default())
    let decoded = sess.process_traces_batch(wire)?
    let (_batch_id, raw, _rej) = decoded.into_parts()
    let red = pol.redact_traces(move raw)
    red.resource_spans_len()
}
' '    caps: []'

# 3. `caps: []` purity: OTAP/Arrow consumer cannot provide `std.sys.Net.Live`.
run_otap_json_negative "otap_caps_empty_forbids_net" "service_wiring.*does not declare capability.*\.Net" "$OTAP_PURE_DEPS" 'namespace probe

pub fn illegal_net() -> std.os.Fd fails { std.sys.IoError } {
    provide { std.sys.Net.Live } {
        std.sys.Net.connect(std.sys.SocketAddr.localhost(4317u16), .None)?
    }
}
' '    caps: []'

# 4. `caps: []` purity: OTAP/Arrow consumer cannot provide `std.sys.Clock.Live`.
run_otap_json_negative "otap_caps_empty_forbids_clock" "service_wiring.*does not declare capability.*\.Clock" "$OTAP_PURE_DEPS" 'namespace probe

pub fn illegal_clock() -> u64 {
    provide { std.sys.Clock.Live } {
        std.sys.Clock.now()
    }
}
' '    caps: []'

# 5. Sealed `arrow_ipc_read.ReadLimits`: external caller cannot forge unbounded limits by struct literal.
run_otap_json_negative "arrow_read_limits_private_sealed" "privacy_violation|private|sealed" "$OTAP_PURE_DEPS" 'namespace probe

pub fn forge_read_limits() -> arrow_ipc_read.ReadLimits {
    arrow_ipc_read.ReadLimits {
        max_metadata_bytes: 999_999_999u64
        max_body_bytes: 999_999_999u64
        max_rows: 999_999_999u64
        max_columns: 999_999u64
        max_buffers: 999_999u64
        max_dict_bytes: 999_999_999u64
        max_dicts: 999_999u64
        max_depth: 999u64
    }
}
' '    caps: []'

# 6. Sealed `arrow_ipc_read.DictionaryStore`: external caller cannot mutate private dictionary map directly.
run_otap_json_negative "arrow_dict_store_private_sealed" "privacy_violation|private|sealed" "$OTAP_PURE_DEPS" 'namespace probe

pub fn tamper_dict_store(s: arrow_ipc_read.DictionaryStore) -> u64 {
    s.total_bytes
}
' '    caps: []'

# 7. Sealed `otap.SessionConfig`: external caller cannot construct zero/unbounded limits directly.
run_otap_json_negative "otap_session_config_private_sealed" "privacy_violation|private|sealed" "$OTAP_PURE_DEPS" 'namespace probe

pub fn forge_session_config() -> otap.SessionConfig {
    otap.SessionConfig {
        max_schemas: 0u64
        max_dictionary_bytes: 0u64
        max_payloads_per_batch: 0u64
        max_batch_bytes: 0u64
        budget: redaction.IngestBudget.default()
    }
}
' '    caps: []'

# 8. Sealed `otap.Session`: external caller cannot reach into private stream reader map.
run_otap_json_negative "otap_session_streams_private_sealed" "privacy_violation|private|sealed" "$OTAP_PURE_DEPS" 'namespace probe

pub fn tamper_session(s: otap.Session) -> u64 {
    s.total_dict_bytes
}
' '    caps: []'

# 9. Linear `otap.DecodedTraceBatch`: dropping without consuming must fail linearity.
run_otap_json_negative "otap_drop_decoded_trace_batch" "linear_not_consumed|linear" "$OTAP_PURE_DEPS" 'namespace probe

pub fn drop_trace_batch(wire: [u8]) fails { otap.BatchNoData } {
    let sess = otap.Session.new(ingest.SignalKind.Traces, otap.SessionConfig.default())
    let _leaked = sess.process_traces_batch(wire)?
}
' '    caps: []'

# 10. Linear `otap.DecodedLogBatch`: extracting `UnredactedLogs` and dropping without redacting fails linearity.
run_otap_json_negative "otap_drop_unredacted_logs" "linear_not_consumed|linear" "$OTAP_PURE_DEPS" 'namespace probe

pub fn drop_log_batch(wire: [u8]) fails { otap.BatchNoData } {
    let sess = otap.Session.new(ingest.SignalKind.Logs, otap.SessionConfig.default())
    let dec = sess.process_logs_batch(wire)?
    let (_bid, _raw, _rej) = dec.into_parts()
}
' '    caps: []'

# 11. Linear `otap.BatchOutcome`: dropping unified outcome without consuming fails linearity.
run_otap_json_negative "otap_drop_batch_outcome" "linear_not_consumed|linear" "$OTAP_PURE_DEPS" 'namespace probe

pub fn drop_outcome(wire: [u8]) {
    let sess = otap.Session.new(ingest.SignalKind.Metrics, otap.SessionConfig.default())
    let _leaked = sess.process_batch(wire)
}
' '    caps: []'

# 12. No unredacted DuckDB bypass: pure OTAP layer cannot import or touch `duckdb_sys`.
run_otap_json_negative "otap_cannot_bypass_to_duckdb" "(undeclared_dep|unbound_name).*duckdb_sys" "$OTAP_PURE_DEPS" 'namespace probe

pub fn bypass_to_duckdb() -> u64 {
    let _db = duckdb_sys.Database.open_memory()
    0u64
}
' '    caps: []'

# 13. Unredacted OTAP trace batch cannot bypass redaction into `variant.encode_map` / `TelemetrySink`.
run_otap_json_negative "otap_sink_requires_unredacted_linear" "type_mismatch.*UnredactedTraces.*RedactedTraces" "$OTAP_PURE_DEPS" 'namespace probe

pub fn bypass_redaction_sink(move red: redaction.RedactedTraces) -> ingest.SubmitReport needs { ingest.TelemetrySink } fails { ingest.SinkError } {
    ingest.TelemetrySink.submit_traces(move red)?
}
' '    caps: []'

if [ "$OTAP_STANDALONE" -eq 1 ]; then
  echo "OTAP compile-fail proof summary: $PASS passed, $FAIL failed"
  [ "$FAIL" -eq 0 ]
fi
