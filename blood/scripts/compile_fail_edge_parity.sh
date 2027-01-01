# HTTP HostGuard + MCP Edge Parity compile-fail proofs (sourced by scripts/run_compile_fail_tests.sh)
# Uses structured `blood check --json` + `jq` verification asserting `.ok == false`,
# zero `syntax_error` / parse errors, and exact diagnostic codes.

EDGE_PARITY_DEPS='        Dep { name: "hostguard" }
        Dep { name: "ingest" }
        Dep { name: "query", allow_ffi: true }
        Dep { name: "self_telemetry", caps: [.Clock, .Fs, .Net, .Process, .Random, .Scheduler] }
        Dep { name: "http", source: .Blood, caps: [.Clock, .Fs, .Net, .Process, .Random, .Scheduler] }
        Dep { name: "receiver_otlp_http", caps: [.Clock, .Fs, .Net, .Process, .Random, .Scheduler] }
        Dep { name: "mcp_server", allow_ffi: true, caps: [.Clock, .Fs, .Net, .Process, .Random, .Scheduler, .Stdio] }'

run_negative_edge_json() {
  local label="$1"
  local expected_codes_csv="$2"
  local deps="$3"
  local body="$4"
  local manifest_extra="${5:-}"

  write_probe "$deps" "$body" "$manifest_extra"
  set +e
  local json_out
  json_out=$(cd "$WS" && "$BLOOD" --db "$TMP_BASE/.store" check --json probe 2>/dev/null)
  local rc=$?
  set -e
  if [ "$rc" -eq 0 ]; then
    echo "FAIL [compile-fail] $label: compiled successfully (should have been rejected!)"
    FAIL=$((FAIL + 1))
    return
  fi
  if ! command -v jq >/dev/null 2>&1; then
    echo "FAIL [compile-fail] $label: jq is required for structured JSON diagnostic verification"
    FAIL=$((FAIL + 1))
    return
  fi
  if ! printf '%s\n' "$json_out" | jq -e '.ok == false and (.diagnostics | type == "array") and (.diagnostics | length > 0)' >/dev/null 2>&1; then
    echo "FAIL [compile-fail] $label: blood check --json did not return {.ok:false, .diagnostics:[...]}:"
    echo "$json_out"
    FAIL=$((FAIL + 1))
    return
  fi
  if ! printf '%s\n' "$json_out" | jq -e '[.diagnostics[] | select(test("rejected (syntax_error|parse_error|lexer_error):"))] | length == 0' >/dev/null 2>&1; then
    echo "FAIL [compile-fail] $label: rejected due to syntax/parse error instead of targeted invariant:"
    printf '%s\n' "$json_out" | jq -r '.diagnostics[]'
    FAIL=$((FAIL + 1))
    return
  fi
  if printf '%s\n' "$json_out" | jq -e --arg codes "$expected_codes_csv" '
    ($codes | split(",")) as $want
    | any(.diagnostics[]; (capture("rejected (?<code>[a-z0-9_]+):")? // {code: ""}).code as $c | ($want | index($c) != null))
  ' >/dev/null 2>&1; then
    local matched_code
    matched_code=$(printf '%s\n' "$json_out" | jq -r '.diagnostics[] | (capture("rejected (?<code>[a-z0-9_]+):")? // empty).code' | head -n 1)
    echo "PASS [compile-fail:json] $label -> code=$matched_code"
    PASS=$((PASS + 1))
  else
    echo "FAIL [compile-fail] $label: rejected, but diagnostic code(s) did not match expected [$expected_codes_csv]:"
    printf '%s\n' "$json_out" | jq -r '.diagnostics[]'
    FAIL=$((FAIL + 1))
  fi
}

# Positive control: valid edge parity usage compiles cleanly.
run_positive "edge_parity_control" "$EDGE_PARITY_DEPS" 'namespace probe

pub fn valid_edge_parity(raw: str) -> str needs { query.Engine } fails { mcp_server.IrValidationError } {
    let spec = mcp_server.decode_and_validate_spec(raw)?
    let resolved = mcp_server.resolve_illustration(spec)
    mcp_server.format_fallback_text(resolved)
}
'

# E1. External callers cannot construct ValidatedIllustrationSpec directly, bypassing decode_and_validate_spec.
run_negative_edge_json "forge_validated_illustration_spec" "privacy_violation" "$EDGE_PARITY_DEPS" 'namespace probe

pub fn forge_spec() -> mcp_server.ValidatedIllustrationSpec {
    mcp_server.ValidatedIllustrationSpec {
        version: 1i64
        title: "forged"
        mode: mcp_server.PresentationMode.Stack
        blocks: []
    }
}
'

# E2. External callers cannot read private blocks field of ValidatedIllustrationSpec.
run_negative_edge_json "read_validated_spec_blocks" "sealed_field_read" "$EDGE_PARITY_DEPS" 'namespace probe

pub fn read_priv(s: mcp_server.ValidatedIllustrationSpec) -> u64 {
    s.blocks.len()
}
'

# E3. External callers cannot construct ResourcePaths directly, bypassing startup-anchored resolvers.
run_negative_edge_json "forge_resource_paths" "privacy_violation" "$EDGE_PARITY_DEPS" 'namespace probe

pub fn forge_paths() -> mcp_server.ResourcePaths {
    mcp_server.ResourcePaths {
        app_html: .Some("/etc/passwd")
        sql_guide: .Some("/etc/passwd")
        ir_guide: .Some("/etc/passwd")
    }
}
'

# E4. External callers cannot construct lock-free HostGuardHandle directly, bypassing HostGuardHandle.new.
run_negative_edge_json "forge_host_guard_handle" "privacy_violation" "$EDGE_PARITY_DEPS" 'namespace probe

pub fn forge_guard(move m: hostguard.HostMatcher) -> receiver_otlp_http.HostGuardHandle {
    receiver_otlp_http.HostGuardHandle {
        inner: std.sync.Shared.new(move m)
    }
}
'

# E5. Calling serve_with_mcp without declaring `needs { receiver_otlp_http.HostGuard }` fails at compile time.
run_negative_edge_json "serve_with_mcp_missing_needs_hostguard" "service_wiring" "$EDGE_PARITY_DEPS" 'namespace probe

pub fn start_unguarded(
    listener: std.os.Fd
    stop: std.tasks.CancelToken
    cfg: receiver_otlp_http.ServerConfig
) needs {
    ingest.TelemetrySink
    ingest.HealthProbe
    receiver_otlp_http.McpEndpoint
    std.sys.Net
    std.sys.Poll
    std.sys.Clock
    std.sys.Stdio
    std.tasks.Tasks
} fails { std.sys.IoError, http.RouteConflict } {
    receiver_otlp_http.serve_with_mcp(listener, stop, cfg)?
}
'

# E6. Calling serve_stdio without declaring `needs { mcp_server.ResourceStore }` fails at compile time.
run_negative_edge_json "serve_stdio_missing_needs_resource_store" "service_wiring" "$EDGE_PARITY_DEPS" 'namespace probe

pub fn run_stdio_without_resources(
    cfg: mcp_server.ServerConfig
) needs {
    query.Engine
    std.sys.Clock
    std.sys.Stdio
    self_telemetry.SelfTelemetry
} fails { std.sys.IoError } {
    mcp_server.serve_stdio(cfg)?
}
'

# E7. External callers cannot construct EpochFrameToken directly, bypassing EpochCache fencing.
run_negative_edge_json "forge_epoch_frame_token_edge" "privacy_violation" "$EDGE_PARITY_DEPS" 'namespace probe

pub fn forge_token() -> mcp_server.EpochFrameToken {
    mcp_server.EpochFrameToken {
        epoch_id: 42u64
        commit_gen: 0u64
        handle_id: "forged"
    }
}
'

# E8. External callers cannot invoke private make_validated_spec helper to bypass IR validation.
run_negative_edge_json "call_priv_make_validated_spec" "unbound_name" "$EDGE_PARITY_DEPS" 'namespace probe

pub fn bypass_ir_validator() -> mcp_server.ValidatedIllustrationSpec {
    mcp_server.make_validated_spec(1i64, "forged", mcp_server.PresentationMode.Stack, [])
}
'
