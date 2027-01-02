# cli_views compile-fail and caps:[] purity proofs (sourced by scripts/run_compile_fail_tests.sh)
# Uses structured `blood check --json` + `jq` assertions instead of brittle text grepping.

CLI_VIEWS_DEPS='        Dep { name: "cli_views" }
        Dep { name: "ids" }'
CLI_VIEWS_PURE_LIB='    caps: []'
CLI_VIEWS_PURE_ENTRY='    caps: []
    entry: "probe.main"'

run_cli_views_json_positive() {
  local label="$1"
  local body="$2"
  local manifest_extra="${3:-}"
  write_probe "$CLI_VIEWS_DEPS" "$body" "$manifest_extra"
  set +e
  local out
  out=$(cd "$WS" && "$BLOOD" --db "$TMP_BASE/.store" check --json probe 2>/dev/null)
  local rc=$?
  set -e
  if [ "$rc" -eq 0 ] && printf '%s\n' "$out" | jq -e '.ok == true' >/dev/null 2>&1; then
    echo "PASS [json positive] $label"
    PASS=$((PASS + 1))
  else
    echo "FAIL [json positive] $label failed unexpectedly (rc=$rc):"
    echo "$out"
    FAIL=$((FAIL + 1))
  fi
}

run_cli_views_json_negative() {
  local label="$1"
  local jq_expr="$2"
  local body="$3"
  local manifest_extra="${4:-}"
  write_probe "$CLI_VIEWS_DEPS" "$body" "$manifest_extra"
  set +e
  local out
  out=$(cd "$WS" && "$BLOOD" --db "$TMP_BASE/.store" check --json probe 2>/dev/null)
  local rc=$?
  set -e
  if [ "$rc" -eq 0 ]; then
    echo "FAIL [json compile-fail] $label: compiled successfully (should have been rejected!)"
    FAIL=$((FAIL + 1))
    return
  fi
  if printf '%s\n' "$out" | jq -e "$jq_expr" >/dev/null 2>&1; then
    local first_diag
    first_diag=$(printf '%s\n' "$out" | jq -r '.diagnostics[0] // ""' 2>/dev/null | head -n 1)
    echo "PASS [json compile-fail] $label -> $first_diag"
    PASS=$((PASS + 1))
  else
    echo "FAIL [json compile-fail] $label: jq assertion failed ($jq_expr):"
    echo "$out"
    FAIL=$((FAIL + 1))
  fi
}

# Verify pkg/cli_views manifest declares caps: [].
if grep -Eq '^[[:space:]]*caps:[[:space:]]*\[\][[:space:]]*$' "$ROOT/pkg/cli_views/package.blood"; then
  echo "PASS [manifest] pkg/cli_views declares caps: []"
  PASS=$((PASS + 1))
else
  echo "FAIL [manifest] pkg/cli_views missing caps: []"
  FAIL=$((FAIL + 1))
fi

# Positive control: valid cli_views usage compiles cleanly with caps: [].
run_cli_views_json_positive "cli_views_control" 'namespace probe

pub fn valid_cli_views() -> str fails { cli_views.CliViewError } {
    let tid = cli_views.NormalizedTraceId.parse("0123456789abcdef0123456789abcdef")?
    let sid = cli_views.NormalizedSpanId.parse("0000000000000001")?
    let dref = cli_views.DetailRef.parse("018f0000-0000-7000-8000-000000000001", "log")?
    let ep = cli_views.ViewerEndpoint.parse("http://127.0.0.1:4318")?
    let q = cli_views.QuantileList.parse("0.5,0.95")?
    let _st = cli_views.StepSpec.parse("5m")?
    "${tid.hex()}:${sid.hex()}:${dref.uuid()}:${ep.mcp_url()}:${q.values().len()}"
}
' "$CLI_VIEWS_PURE_LIB"

# 1. Cannot forge sealed NormalizedTraceId directly (real priv field `inner`).
run_cli_views_json_negative "forge_normalized_trace_id" \
  '.ok == false and (.diagnostics | length > 0) and any(.diagnostics[]; contains("rejected privacy_violation:"))' \
  'namespace probe

pub fn forge(tid: ids.TraceId) -> cli_views.NormalizedTraceId {
    cli_views.NormalizedTraceId { inner: tid }
}
'

# 2. Cannot forge sealed NormalizedSpanId directly (real priv field `inner`).
run_cli_views_json_negative "forge_normalized_span_id" \
  '.ok == false and (.diagnostics | length > 0) and any(.diagnostics[]; contains("rejected privacy_violation:"))' \
  'namespace probe

pub fn forge(sid: ids.SpanId) -> cli_views.NormalizedSpanId {
    cli_views.NormalizedSpanId { inner: sid }
}
'

# 3. Cannot forge sealed DetailRef directly (real priv field `inner`).
run_cli_views_json_negative "forge_detail_ref" \
  '.ok == false and (.diagnostics | length > 0) and any(.diagnostics[]; contains("rejected privacy_violation:"))' \
  'namespace probe

pub fn forge(u: ids.EntityUuid) -> cli_views.DetailRef {
    cli_views.DetailRef { inner: u }
}
'

# 4. Cannot forge sealed ServiceIdentityRef directly.
run_cli_views_json_negative "forge_service_identity_ref" \
  '.ok == false and (.diagnostics | length > 0) and any(.diagnostics[]; contains("rejected privacy_violation:"))' \
  'namespace probe

pub fn forge() -> cli_views.ServiceIdentityRef {
    cli_views.ServiceIdentityRef { hex64: "short" }
}
'

# 5. Cannot forge sealed ViewerEndpoint directly (all real priv fields).
run_cli_views_json_negative "forge_viewer_endpoint" \
  '.ok == false and (.diagnostics | length > 0) and any(.diagnostics[]; contains("rejected privacy_violation:"))' \
  'namespace probe

pub fn forge() -> cli_views.ViewerEndpoint {
    cli_views.ViewerEndpoint { base_url: "file:///etc/passwd", host: "evil", port: 80u16, is_http: true, loopback: false }
}
'

# 6. Cannot mutate sealed ViewerEndpoint private field.
run_cli_views_json_negative "mutate_viewer_endpoint_field" \
  '.ok == false and (.diagnostics | length > 0) and any(.diagnostics[]; contains("rejected sealed_field_write:") or contains("rejected privacy_violation:"))' \
  'namespace probe

pub fn tamper(mut ep: cli_views.ViewerEndpoint) {
    ep.base_url = "http://evil.invalid"
}
'

# 7. Cannot forge sealed QuantileList or StepSpec directly.
run_cli_views_json_negative "forge_quantile_list" \
  '.ok == false and (.diagnostics | length > 0) and any(.diagnostics[]; contains("rejected privacy_violation:"))' \
  'namespace probe

pub fn forge() -> cli_views.QuantileList {
    cli_views.QuantileList { values: [2.0] }
}
'

run_cli_views_json_negative "forge_step_spec" \
  '.ok == false and (.diagnostics | length > 0) and any(.diagnostics[]; contains("rejected privacy_violation:"))' \
  'namespace probe

pub fn forge() -> cli_views.StepSpec {
    cli_views.StepSpec { step_ns: 0u64 }
}
'

# 8. Pure caps: [] refuses std.sys.Fs, std.sys.Net, and std.sys.Clock capabilities.
run_cli_views_json_negative "cli_views_pure_reject_fs" \
  '.ok == false and (.diagnostics | length > 0) and any(.diagnostics[]; contains("rejected service_wiring:"))' \
  'namespace probe

pub fn main() needs { std.sys.Fs } {
    let _ = std.sys.Fs.exists("/tmp")
}
' "$CLI_VIEWS_PURE_ENTRY"

run_cli_views_json_negative "cli_views_pure_reject_net" \
  '.ok == false and (.diagnostics | length > 0) and any(.diagnostics[]; contains("rejected service_wiring:"))' \
  'namespace probe

pub fn main() needs { std.sys.Net } {
    let _ = std.sys.Net.tcp_connect("127.0.0.1:80")
}
' "$CLI_VIEWS_PURE_ENTRY"

run_cli_views_json_negative "cli_views_pure_reject_clock" \
  '.ok == false and (.diagnostics | length > 0) and any(.diagnostics[]; contains("rejected service_wiring:"))' \
  'namespace probe

pub fn main() needs { std.sys.Clock } {
    let _ = std.sys.Clock.now()
}
' "$CLI_VIEWS_PURE_ENTRY"
