# Slice gRPC compile-fail & purity proofs (sourced by scripts/run_compile_fail_tests.sh)

SLICE_GRPC_DEPS='        Dep { name: "ids" }
        Dep { name: "redaction" }
        Dep { name: "ingest" }
        Dep { name: "http", source: .Blood, caps: [.Clock, .Fs, .Net, .Process, .Random, .Scheduler] }
        Dep { name: "grpc", source: .Blood, caps: [.Clock, .Fs, .Net, .Process, .Random, .Scheduler] }
        Dep { name: "receiver_otlp_http", caps: [.Clock, .Fs, .Net, .Process, .Random, .Scheduler] }
        Dep { name: "receiver_otlp_grpc", caps: [.Clock, .Fs, .Net, .Process, .Random, .Scheduler] }'

write_pure_caps_probe() {
  local extra_body="$1"
  rm -rf "$WS/probe"
  mkdir -p "$WS/probe"
  cat > "$WS/probe/package.blood" <<EOF
Package {
    name: "probe"
    caps: []
    deps: [
        Dep { name: "ids" }
        Dep { name: "decompress" }
        Dep { name: "redaction" }
        Dep { name: "ingest" }
    ]
}
EOF
  printf "%s\n" "$extra_body" > "$WS/probe/lib.blood"
}

write_pure_framing_probe() {
  local extra_body="$1"
  rm -rf "$WS/probe"
  mkdir -p "$WS/probe"
  cat > "$WS/probe/package.blood" <<EOF
Package {
    name: "probe"
    deps: [
        Dep { name: "ids" }
        Dep { name: "decompress" }
        Dep { name: "redaction" }
        Dep { name: "ingest" }
        Dep { name: "grpc", source: .Blood, caps: [.Clock, .Fs, .Net, .Process, .Random, .Scheduler] }
    ]
}
EOF
  # Copy production `framing.blood` verbatim under namespace `probe` to prove zero-`needs` effect purity.
  sed '1s/^namespace receiver_otlp_grpc$/namespace probe/' "$ROOT/pkg/receiver_otlp_grpc/framing.blood" > "$WS/probe/framing.blood"
  printf "%s\n" "$extra_body" > "$WS/probe/lib.blood"
}

run_pure_framing_positive() {
  local label="$1"
  local body="$2"
  if grep -Eq '^[[:space:]]*provide[[:space:]]*\{|\bneeds[[:space:]]*\{' "$ROOT/pkg/receiver_otlp_grpc/framing.blood"; then
    echo "FAIL [purity audit] $label: framing.blood must not contain provide or needs clauses"
    FAIL=$((FAIL + 1))
    return
  fi
  write_pure_framing_probe "$body"
  if out=$(cd "$WS" && "$BLOOD" --db "$TMP_BASE/.store" check probe 2>&1); then
    echo "PASS [positive control] $label"
    PASS=$((PASS + 1))
  else
    echo "FAIL [positive control] $label failed unexpectedly:"
    echo "$out"
    FAIL=$((FAIL + 1))
  fi
}

run_pure_caps_negative() {
  local label="$1"
  local expect_re="$2"
  local body="$3"
  write_pure_caps_probe "$body"
  set +e
  out=$(cd "$WS" && "$BLOOD" --db "$TMP_BASE/.store" check probe 2>&1)
  rc=$?
  set -e
  if [ "$rc" -eq 0 ]; then
    echo "FAIL [compile-fail] $label: compiled successfully (should have been rejected!)"
    FAIL=$((FAIL + 1))
    return
  fi
  local diag_lines
  diag_lines=$(echo "$out" | grep -E "rejected|error\[" || true)
  if echo "$diag_lines" | grep -Eqi "$expect_re"; then
    local first_line
    first_line=$(echo "$diag_lines" | grep -Ei "$expect_re" | head -n 1)
    echo "PASS [compile-fail] $label -> $first_line"
    PASS=$((PASS + 1))
  else
    echo "FAIL [compile-fail] $label: rejected, but diagnostic did not match /$expect_re/:"
    echo "$out"
    FAIL=$((FAIL + 1))
  fi
}

# Positive control 1: `framing.blood` has zero `needs`/`provide` clauses and its framing/codec helpers check pure.
run_pure_framing_positive "grpc_framing_pure_zero_needs_control" 'namespace probe

pub fn verify_pure_framing(wire: [u8]) -> Option<ingest.SignalKind> fails { GrpcError } {
    let _frame = decode_grpc_frame(wire, DEFAULT_MAX_COMPRESSED_BYTES)?
    let _enc = parse_grpc_encoding_header(.Some("deflate"))?
    let _msg = percent_encode_grpc_message("ok")
    route_otlp_method(PATH_TRACE_EXPORT)
}
'

# 67. Providing live `std.sys.Net` inside a `caps: []` framing package must fail capability checking.
run_pure_caps_negative "grpc_framing_cannot_provide_net_cap" "service_wiring.*does not declare capability.*\.Net" 'namespace probe

pub fn illegal_net_in_framing() -> std.os.Fd fails { std.sys.IoError } {
    provide { std.sys.Net.Live } {
        std.sys.Net.connect(std.sys.SocketAddr.localhost(4317u16), .None)?
    }
}
'

# 68. Providing live `std.sys.Clock` inside a `caps: []` framing package must fail capability checking.
run_pure_caps_negative "grpc_framing_cannot_provide_clock_cap" "service_wiring.*does not declare capability.*\.Clock" 'namespace probe

pub fn illegal_clock_in_framing() -> u64 {
    provide { std.sys.Clock.Live } {
        std.sys.Clock.now()
    }
}
'

# 68b. Calling `std.sys.Net` directly inside a pure framing function (no `needs`) must fail effect checking.
run_pure_caps_negative "grpc_framing_pure_fn_cannot_call_net" "service_wiring.*needs.*std\.sys\.Net" 'namespace probe

pub fn pure_fn_calling_net() -> std.os.Fd fails { std.sys.IoError } {
    std.sys.Net.connect(std.sys.SocketAddr.localhost(4317u16), .None)?
}
'

# Positive control 2: valid `receiver_otlp_grpc.serve` with full declared effects compiles cleanly.
run_positive "slice_grpc_control" "$SLICE_GRPC_DEPS" 'namespace probe

pub fn valid_grpc_serve(
    listener: std.os.Fd,
    stop: std.tasks.CancelToken,
) needs {
    ingest.TelemetrySink
    std.sys.Net
    std.sys.Poll
    std.sys.Clock
    std.sys.Stdio
    std.sys.Random
    std.tasks.Tasks
} fails {
    std.sys.IoError
} {
    receiver_otlp_grpc.serve(listener, stop, receiver_otlp_grpc.ServerConfig {})?
}
'

# 69. Calling `receiver_otlp_grpc.serve` without `needs { ingest.TelemetrySink }` must fail effect checking.
run_negative "grpc_serve_missing_telemetry_sink_effect" "service_wiring.*ingest\.TelemetrySink" "$SLICE_GRPC_DEPS" 'namespace probe

pub fn serve_without_sink(
    listener: std.os.Fd,
    stop: std.tasks.CancelToken,
) needs {
    std.sys.Net
    std.sys.Poll
    std.sys.Clock
    std.sys.Stdio
    std.sys.Random
    std.tasks.Tasks
} fails {
    std.sys.IoError
} {
    receiver_otlp_grpc.serve(listener, stop, receiver_otlp_grpc.ServerConfig {})?
}
'

# 70. Receiver package dependencies cannot access `duckdb_sys` or `store` directly.
run_negative "grpc_receiver_cannot_touch_duckdb" "(unbound_name.*duckdb_sys.*outside this package's declared deps|undeclared_dep.*duckdb_sys)" "$SLICE_GRPC_DEPS" 'namespace probe

pub fn bypass_sink_to_duckdb() -> u64 {
    let _db = duckdb_sys.Database.open_memory()
    0u64
}
'

# 71. Decoded linear `UnredactedTraces` from OTLP proto cannot be dropped without submitting to `TelemetrySink` or redacting.
run_negative "grpc_drop_decoded_unredacted_traces" "linear_not_consumed" "$SLICE_GRPC_DEPS" 'namespace probe

pub fn leak_decoded_grpc_traces(body: [u8]) fails { receiver_otlp_http.DecodeError } {
    let decoded = receiver_otlp_http.decode_traces_proto_with_budget(body, redaction.IngestBudget.default())?
    let (_batch, _rej) = receiver_otlp_http.DecodedTraces.into_parts(move decoded)
}
'

# 72. `TelemetrySink.submit_logs` rejects pre-redacted `RedactedLogs` so gRPC cannot bypass redaction/sink contract.
run_negative "grpc_sink_rejects_redacted_logs_bypass" "type_mismatch.*UnredactedLogs.*RedactedLogs" "$SLICE_GRPC_DEPS" 'namespace probe

pub fn bypass_logs_sink(move red: redaction.RedactedLogs) -> ingest.SubmitReport needs { ingest.TelemetrySink } fails { ingest.SinkError } {
    ingest.TelemetrySink.submit_logs(move red)?
}
'
