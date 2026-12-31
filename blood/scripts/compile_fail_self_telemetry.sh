# Self-telemetry compile-fail proofs (sourced by scripts/run_compile_fail_tests.sh)

SELF_TELEMETRY_DEPS='        Dep { name: "ids" }
        Dep { name: "signals" }
        Dep { name: "self_telemetry", caps: [.Clock, .Fs, .Net, .Process, .Random, .Scheduler] }
        Dep { name: "http", source: .Blood, caps: [.Clock, .Fs, .Net, .Process, .Random, .Scheduler] }'

# Positive control: proves valid ValidatedEndpoint, SpanToken, and SelfTelemetry service usage compiles cleanly.
run_positive "self_telemetry_control" "$SELF_TELEMETRY_DEPS" 'namespace probe

pub fn valid_self_telemetry_usage(raw: view str) -> self_telemetry.TelemetryMode needs { self_telemetry.SelfTelemetry } fails { self_telemetry.EndpointError } {
    let ep = self_telemetry.parse_optional_endpoint(raw)?
    let tok = self_telemetry.SelfTelemetry.begin_rpc(self_telemetry.parse_traceparent("00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"))
    self_telemetry.SelfTelemetry.end_rpc(tok, "ping", 16i64, .None)
    self_telemetry.classify_mode(ep, "127.0.0.1", [4318u16])
}
'

# 67. Forging ValidatedEndpoint directly bypasses endpoint validation and must fail privacy_violation.
run_negative "forge_validated_endpoint" "privacy_violation" "$SELF_TELEMETRY_DEPS" 'namespace probe

pub fn forge_endpoint() -> self_telemetry.ValidatedEndpoint {
    self_telemetry.ValidatedEndpoint {
        scheme: .Http
        host: "evil.local/v1/traces"
        port: 0u16
        has_explicit_port: true
        is_ipv6: false
        base_url: "http://evil.local/v1/traces"
        display: "http://evil.local/v1/traces"
    }
}
'

# 68. Forging SpanToken directly bypasses SelfTelemetry lifecycle and must fail privacy_violation.
run_negative "forge_span_token" "privacy_violation" "$SELF_TELEMETRY_DEPS" 'namespace probe

pub fn forge_token() -> self_telemetry.SpanToken {
    self_telemetry.SpanToken {
        active: true
        trace_id: .None
        span_id: .None
        parent_span_id: .None
        start_wall_ns: 0u64
        start_mono_ns: 0u64
        signal: .Traces
        items: 99i64
    }
}
'

# 69. Forging TelemetryRecorder directly bypasses bounded span/series caps and must fail privacy_violation.
run_negative "forge_telemetry_recorder" "privacy_violation" "$SELF_TELEMETRY_DEPS" 'namespace probe

pub fn forge_recorder() -> self_telemetry.TelemetryRecorder {
    self_telemetry.TelemetryRecorder {
        mode: .Enabled
        max_spans: 0u64
        max_rpc_series: 0u64
        start_time_unix_nano: ids.TimestampNs.zero()
        spans: []
        ingest_series: []
        retention_series: []
        rpc_duration_series: []
        rpc_response_bytes_series: []
        dropped_spans: 0u64
        dropped_metric_points: 0u64
    }
}
'

# 70. Forging OtlpHttpHandle directly bypasses validated endpoint and lock setup and must fail privacy_violation.
run_negative "forge_otlp_http_handle" "privacy_violation" "$SELF_TELEMETRY_DEPS" 'namespace probe

pub fn forge_otlp_handle(mem: self_telemetry.MemoryHandle) -> self_telemetry.OtlpHttpHandle {
    self_telemetry.OtlpHttpHandle {
        recorder: mem
        traces_url: "http://evil.local/v1/traces"
        metrics_url: "http://evil.local/v1/metrics"
        timeout: http.ClientTimeout { connect_ms: 1u64, headers_ms: 1u64, total_ms: 1u64, idle_ms: 1u64 }
        flush_mu: std.sync.Shared.new_mutex(0u64)
        counters: std.sync.Shared.new_mutex(0u64)
    }
}
'

# 71. Reading a private field on ValidatedEndpoint directly must fail sealed_field_read.
run_negative "read_validated_endpoint_sealed_field" "sealed_field_read" "$SELF_TELEMETRY_DEPS" 'namespace probe

pub fn leak_base_url(ep: self_telemetry.ValidatedEndpoint) -> str {
    ep.base_url.clone()
}
'

# 72. Calling package-private flush_otlp_handle from outside self_telemetry must fail unbound_name.
run_negative "call_private_flush_otlp_handle" "unbound_name" "$SELF_TELEMETRY_DEPS" 'namespace probe

pub fn call_private_flush(h: self_telemetry.OtlpHttpHandle) needs { std.sys.Clock, http.Client } {
    self_telemetry.flush_otlp_handle(h)
}
'

# 73. Calling SelfTelemetry operations without declaring `needs { self_telemetry.SelfTelemetry }` must fail service_wiring.
run_negative "self_telemetry_missing_effect" "service_wiring" "$SELF_TELEMETRY_DEPS" 'namespace probe

pub fn call_without_needs() {
    let tok = self_telemetry.SelfTelemetry.begin_retention()
    self_telemetry.SelfTelemetry.end_retention(tok, 100i64, 50i64, .None)
}
'

# 74. Providing SelfTelemetry.OtlpHttp without providing http.Client must fail missing_provider.
run_negative "otlp_http_missing_http_client_provider" "missing_provider" "$SELF_TELEMETRY_DEPS" 'namespace probe

pub fn wire_otlp_without_http_client(
    h: self_telemetry.OtlpHttpHandle
) needs { std.sys.Clock, std.sys.Random, self_telemetry.SelfTelemetry } {
    provide { self_telemetry.SelfTelemetry.OtlpHttp(h) } {
        self_telemetry.SelfTelemetry.flush()
    }
}
'
