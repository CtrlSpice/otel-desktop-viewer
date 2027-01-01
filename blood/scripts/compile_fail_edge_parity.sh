# HTTP HostGuard + MCP Edge Parity compile-fail proofs (sourced by scripts/run_compile_fail_tests.sh)

EDGE_PARITY_DEPS='        Dep { name: "hostguard" }
        Dep { name: "ingest" }
        Dep { name: "query", allow_ffi: true }
        Dep { name: "self_telemetry", caps: [.Clock, .Fs, .Net, .Process, .Random, .Scheduler] }
        Dep { name: "http", source: .Blood, caps: [.Clock, .Fs, .Net, .Process, .Random, .Scheduler] }
        Dep { name: "receiver_otlp_http", caps: [.Clock, .Fs, .Net, .Process, .Random, .Scheduler] }
        Dep { name: "mcp_server", allow_ffi: true, caps: [.Clock, .Fs, .Net, .Process, .Random, .Scheduler] }'

# Positive control: valid edge parity usage compiles cleanly.
run_positive "edge_parity_control" "$EDGE_PARITY_DEPS" 'namespace probe

pub fn valid_edge_parity(raw: str) -> str needs { query.Engine } fails { mcp_server.IrValidationError } {
    let spec = mcp_server.decode_and_validate_spec(raw)?
    let resolved = mcp_server.resolve_illustration(spec)
    mcp_server.format_fallback_text(resolved)
}
'

# E1. External callers cannot forge ValidatedIllustrationSpec bypassing decode_and_validate_spec.
run_negative "forge_validated_illustration_spec" "privacy_violation|private|sealed" "$EDGE_PARITY_DEPS" 'namespace probe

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
run_negative "read_validated_spec_blocks" "sealed_field_read|privacy_violation|private" "$EDGE_PARITY_DEPS" 'namespace probe

pub fn read_priv(s: mcp_server.ValidatedIllustrationSpec) -> u64 {
    s.blocks.len()
}
'

# E3. External callers cannot forge ResourcePaths directly bypassing ResourcePaths.new / resolve_resource_paths.
run_negative "forge_resource_paths" "privacy_violation|private|sealed" "$EDGE_PARITY_DEPS" 'namespace probe

pub fn forge_paths() -> mcp_server.ResourcePaths {
    mcp_server.ResourcePaths {
        app_html: "/etc/passwd"
        sql_guide: "/etc/passwd"
        ir_guide: "/etc/passwd"
    }
}
'

# E4. External callers cannot forge HostGuardHandle directly bypassing HostGuardHandle.new.
run_negative "forge_host_guard_handle" "privacy_violation|private|sealed" "$EDGE_PARITY_DEPS" 'namespace probe

pub fn forge_guard(m: hostguard.HostMatcher) -> receiver_otlp_http.HostGuardHandle {
    receiver_otlp_http.HostGuardHandle {
        inner: std.sync.Shared.new_mutex(m)
    }
}
'

# E5. Calling serve_with_mcp without providing HostGuard fails service wiring at compile time.
run_negative "serve_with_mcp_missing_hostguard" "missing_provider|service_wiring|HostGuard" "$EDGE_PARITY_DEPS" 'namespace probe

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

# E6. Calling serve_stdio without providing ResourceStore fails service wiring at compile time.
run_negative "serve_stdio_missing_resource_store" "missing_provider|service_wiring|ResourceStore" "$EDGE_PARITY_DEPS" 'namespace probe

pub fn run_stdio_without_resources(
    cfg: mcp_server.ServerConfig
) needs {
    query.Engine
    std.sys.Clock
    std.sys.Stdio
    std.sys.Random
    self_telemetry.SelfTelemetry
} fails { std.sys.IoError } {
    mcp_server.serve_stdio(cfg)?
}
'
