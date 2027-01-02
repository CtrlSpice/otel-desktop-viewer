#!/usr/bin/env bash
set -euo pipefail

BLOOD="${BLOOD:-$(command -v blood 2>/dev/null || echo "$HOME/.blood/bin/blood")}"
export BLOOD_JOBS="${BLOOD_JOBS:-2}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
TMP_BASE="$(mktemp -d "${TMPDIR:-/tmp}/blood-compile-fail.XXXXXX")"
trap 'rm -rf "$TMP_BASE"' EXIT

WS="$TMP_BASE/ws"
mkdir -p "$WS/pkg" "$WS/probe"

# Copy workspace packages (excluding vendored binaries and .blood caches) into an isolated temp workspace.
MEMBERS=""
copy_pkg() {
  local rel="$1"
  if [ -d "$ROOT/$rel" ]; then
    mkdir -p "$WS/$rel"
    tar -C "$ROOT/$rel" --exclude='vendor' --exclude='.blood' -cf - . | tar -C "$WS/$rel" -xf -
    MEMBERS="${MEMBERS}        \"$rel\"\n"
  fi
}

copy_pkg "pkg/ids"
if [ -d "$ROOT/pkg/decompress" ]; then
  copy_pkg "pkg/decompress"
fi
if [ -d "$ROOT/pkg/safe_fs" ]; then
  copy_pkg "pkg/safe_fs"
fi
if [ -d "$ROOT/pkg/hostguard" ]; then
  copy_pkg "pkg/hostguard"
fi
if [ -d "$ROOT/pkg/signals" ]; then
  copy_pkg "pkg/signals"
fi
if [ -d "$ROOT/pkg/self_telemetry" ]; then
  copy_pkg "pkg/self_telemetry"
fi
if [ -d "$ROOT/pkg/metrics_math" ]; then
  copy_pkg "pkg/metrics_math"
fi
copy_pkg "pkg/redaction"
if [ -d "$ROOT/pkg/settings" ]; then
  copy_pkg "pkg/settings"
fi
if [ -d "$ROOT/pkg/settings_fs" ]; then
  copy_pkg "pkg/settings_fs"
fi
copy_pkg "pkg/variant"
if [ -d "$ROOT/pkg/duckdb_sys" ]; then
  copy_pkg "pkg/duckdb_sys"
  if [ -d "$ROOT/pkg/duckdb_sys/vendor" ]; then
    mkdir -p "$WS/pkg/duckdb_sys/vendor"
    # Blood refuses symlinks inside package directories; use APFS CoW clone when supported.
    cp -cR "$ROOT/pkg/duckdb_sys/vendor/." "$WS/pkg/duckdb_sys/vendor/" 2>/dev/null \
      || cp -R "$ROOT/pkg/duckdb_sys/vendor/." "$WS/pkg/duckdb_sys/vendor/"
  fi
fi

if [ -f "$ROOT/package.lock" ]; then
  cp "$ROOT/package.lock" "$WS/package.lock"
fi
if [ -d "$ROOT/.blood/pkgs" ]; then
  mkdir -p "$WS/.blood"
  ln -s "$ROOT/.blood/pkgs" "$WS/.blood/pkgs"
fi

# Optionally include Slice 2+ packages if present.
if [ -d "$ROOT/pkg/searchindex" ]; then
  copy_pkg "pkg/searchindex"
fi
if [ -d "$ROOT/pkg/ingest" ]; then
  copy_pkg "pkg/ingest"
fi
if [ -d "$ROOT/pkg/sample_telemetry" ]; then
  copy_pkg "pkg/sample_telemetry"
fi
if [ -d "$ROOT/pkg/store" ]; then
  copy_pkg "pkg/store"
fi
if [ -d "$ROOT/pkg/session" ]; then
  copy_pkg "pkg/session"
fi
if [ -d "$ROOT/pkg/query" ]; then
  copy_pkg "pkg/query"
fi
if [ -d "$ROOT/pkg/mcp_server" ]; then
  copy_pkg "pkg/mcp_server"
fi
if [ -d "$ROOT/pkg/coalescer" ]; then
  copy_pkg "pkg/coalescer"
fi
if [ -d "$ROOT/pkg/receiver_otlp_http" ]; then
  copy_pkg "pkg/receiver_otlp_http"
fi
if [ -d "$ROOT/pkg/receiver_otlp_grpc" ]; then
  copy_pkg "pkg/receiver_otlp_grpc"
fi
if [ -d "$ROOT/pkg/otlp_file_io" ]; then
  copy_pkg "pkg/otlp_file_io"
fi
if [ -d "$ROOT/pkg/read_state" ]; then
  copy_pkg "pkg/read_state"
fi
if [ -d "$ROOT/pkg/query_ast" ]; then
  copy_pkg "pkg/query_ast"
fi
if [ -d "$ROOT/pkg/shell_state" ]; then
  copy_pkg "pkg/shell_state"
fi
if [ -d "$ROOT/app/otel_blood_ingest" ]; then
  copy_pkg "app/otel_blood_ingest"
fi

cat > "$WS/workspace.blood" <<EOF
Workspace {
    toolchain: "0.0.30"
    members: [
$(printf "%b" "$MEMBERS")
        "probe"
    ]
    grants: [
        Grant { via: ["http", "schedule"], source: .Blood, caps: [.Clock] }
        Grant { via: ["http", "tls.io"], source: .Blood, caps: [.Fs, .Net] }
    ]
}
EOF

PASS=0
FAIL=0

write_probe() {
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

run_positive() {
  local label="$1"
  local deps="$2"
  local body="$3"
  local manifest_extra="${4:-}"
  write_probe "$deps" "$body" "$manifest_extra"
  if out=$(cd "$WS" && "$BLOOD" --db "$TMP_BASE/.store" check probe 2>&1); then
    echo "PASS [positive control] $label"
    PASS=$((PASS + 1))
  else
    echo "FAIL [positive control] $label failed unexpectedly:"
    echo "$out"
    FAIL=$((FAIL + 1))
  fi
}

run_negative() {
  local label="$1"
  local expect_re="$2"
  local deps="$3"
  local body="$4"
  local manifest_extra="${5:-}"
  write_probe "$deps" "$body" "$manifest_extra"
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

SLICE1_DEPS='        Dep { name: "ids" }
        Dep { name: "redaction" }
        Dep { name: "variant" }'

# Positive control: proves harness compiles valid code against workspace packages.
run_positive "slice1_control" "$SLICE1_DEPS" 'namespace probe

pub fn valid_flow() -> variant.EncodedVariant fails { redaction.PolicyError, variant.Error } {
    let p = redaction.Policy.default()?
    let b = redaction.RawMapBuilder.new()
    b.put("ok", redaction.RawValue.str_val("hello"))
    let raw = b.build()
    let red = p.redact_map(move raw)
    variant.encode_map(red)?
}
'

# 1. Dropping UnredactedText without calling Policy.redact_text must fail linearity.
run_negative "drop_unredacted_text" "linear_not_consumed|linear" "$SLICE1_DEPS" 'namespace probe

pub fn leak_drop() {
    let _raw = redaction.UnredactedText.from_str("sk-secret-123")
}
'

# 1b. Cloning linear UnredactedText must fail because linear types are not Clone.
run_negative "clone_unredacted_text" "Clone|linear|trait_impl|cannot_clone" "$SLICE1_DEPS" 'namespace probe

pub fn leak_clone(move raw: redaction.UnredactedText) -> redaction.RedactedText fails { redaction.PolicyError } {
    let _dup = raw.clone()
    let p = redaction.Policy.default()?
    p.redact_text(move raw)
}
'

# 1c. Reading private raw field of UnredactedText must fail privacy check.
run_negative "read_unredacted_field" "privacy_violation|private|sealed" "$SLICE1_DEPS" 'namespace probe

pub fn leak_read(move raw: redaction.UnredactedText) -> str fails { redaction.PolicyError } {
    let s = raw.raw.clone()
    let p = redaction.Policy.default()?
    let _r = p.redact_text(move raw)
    s
}
'

# 2. Interpolating / showing UnredactedText must fail because Show is omitted.
run_negative "show_unredacted_text" "Show|trait|no_impl|missing_impl|type_mismatch" "$SLICE1_DEPS" 'namespace probe

pub fn leak_show(move raw: redaction.UnredactedText) -> str {
    let p = redaction.Policy.default() catch { _ => return "" }
    let s = "$raw"
    let _red = p.redact_text(move raw)
    s
}
'

# 3. Calling variant.encode_map with UnredactedMap instead of RedactedMap must fail type check.
run_negative "encode_unredacted_map" "type_mismatch|RedactedMap|UnredactedMap" "$SLICE1_DEPS" 'namespace probe

pub fn bypass_redaction(move raw: redaction.UnredactedMap) -> variant.EncodedVariant fails { variant.Error } {
    variant.encode_map(raw)
}
'

# 4. Constructing TraceId directly with all-zero private fields must fail privacy check.
run_negative "forge_zero_trace_id" "privacy_violation|private|sealed" "$SLICE1_DEPS" 'namespace probe

pub fn forge_zero() -> ids.TraceId {
    ids.TraceId { hi: 0, lo: 0 }
}
'

# 5. Constructing SpanId directly with zero private field must fail privacy check.
run_negative "forge_zero_span_id" "privacy_violation|private|sealed" "$SLICE1_DEPS" 'namespace probe

pub fn forge_zero() -> ids.SpanId {
    ids.SpanId { bits: 0 }
}
'

# 6. Forging RedactedText directly without Policy must fail privacy check.
run_negative "forge_redacted_text" "privacy_violation|private|sealed" "$SLICE1_DEPS" 'namespace probe

pub fn forge_redacted() -> redaction.RedactedText {
    redaction.RedactedText { text: "sk-secret" }
}
'

# 7. Forging EncodedVariant from arbitrary raw bytes must fail privacy check.
run_negative "forge_encoded_variant" "privacy_violation|private|sealed" "$SLICE1_DEPS" 'namespace probe

pub fn forge_blob() -> variant.EncodedVariant {
    variant.EncodedVariant { meta_len: 1, bytes: [0u8, 1u8] }
}
'

# 8. Using UnredactedText twice must fail linear single-use check.
run_negative "double_use_unredacted" "use_after_move|moved|linear" "$SLICE1_DEPS" 'namespace probe

pub fn double_redact(p: redaction.Policy, move raw: redaction.UnredactedText) -> (redaction.RedactedText, redaction.RedactedText) {
    let a = p.redact_text(move raw)
    let b = p.redact_text(move raw)
    (a, b)
}
'

# 9. External callers cannot construct an empty no-op Policy via private policy_from_yaml_str.
run_negative "empty_policy_yaml_private" "unbound_name|private|privacy_violation|no trait impl" "$SLICE1_DEPS" 'namespace probe

pub fn forge_empty_policy() -> redaction.Policy fails { redaction.PolicyError } {
    redaction.policy_from_yaml_str("")?
}
'

DUCKDB_DEPS='        Dep { name: "duckdb_sys", allow_ffi: true }'

# 10. External callers cannot access private RawDuckDb extern service.
run_negative "raw_duckdb_unbound" "unbound_name|private|privacy_violation" "$DUCKDB_DEPS" 'namespace probe

pub fn bypass_raw() -> u64 needs { duckdb_sys.RawDuckDb } {
    duckdb_sys.RawDuckDb.open(c":memory:")
}
'

# 11. External callers cannot forge duckdb_sys.Database from raw u64.
run_negative "forge_duckdb_database" "privacy_violation|private|sealed" "$DUCKDB_DEPS" 'namespace probe

pub fn forge_db() -> duckdb_sys.Database {
    duckdb_sys.Database { raw: 0u64 }
}
'

# 12. External callers cannot drop linear duckdb_sys.Database without closing it.
run_negative "drop_duckdb_database" "linear_not_consumed|linear" "$DUCKDB_DEPS" 'namespace probe

pub fn leak_db() needs { duckdb_sys.DuckDb } fails { duckdb_sys.DbError } {
    let _db = duckdb_sys.Database.open_memory()?
}
'

# 13. External callers cannot pass raw u64 to DuckDb.close.
run_negative "duckdb_close_raw_u64" "type_mismatch|Database" "$DUCKDB_DEPS" 'namespace probe

pub fn close_raw() needs { duckdb_sys.DuckDb } {
    duckdb_sys.DuckDb.close(0u64)
}
'

# Slice 2+ compile-fail proofs are appended here once pkg/store exists.
if [ -f "$ROOT/scripts/compile_fail_slice2.sh" ]; then
  # shellcheck source=/dev/null
  source "$ROOT/scripts/compile_fail_slice2.sh"
fi

# Slice 5 compile-fail proofs are appended here once pkg/coalescer and pkg/ingest exist.
if [ -f "$ROOT/scripts/compile_fail_slice5.sh" ]; then
  # shellcheck source=/dev/null
  source "$ROOT/scripts/compile_fail_slice5.sh"
fi

# Slice B2 compile-fail proofs for pkg/signals and pkg/metrics_math.
if [ -f "$ROOT/scripts/compile_fail_slice_b2.sh" ]; then
  # shellcheck source=/dev/null
  source "$ROOT/scripts/compile_fail_slice_b2.sh"
fi

# Slice B3 compile-fail proofs for pkg/store migrations and pkg/session.
if [ -f "$ROOT/scripts/compile_fail_slice_b3.sh" ]; then
  # shellcheck source=/dev/null
  source "$ROOT/scripts/compile_fail_slice_b3.sh"
fi

# Slice B4 compile-fail proofs for QueryEngine, EpochFrameToken, and ReadHandle boundaries.
if [ -f "$ROOT/scripts/compile_fail_slice_b4.sh" ]; then
  # shellcheck source=/dev/null
  source "$ROOT/scripts/compile_fail_slice_b4.sh"
fi

# Hostguard compile-fail proofs for sealed AllowedHosts, HostMatcher, Ipv4, and Ipv6 boundaries.
if [ -f "$ROOT/scripts/compile_fail_hostguard.sh" ]; then
  # shellcheck source=/dev/null
  source "$ROOT/scripts/compile_fail_hostguard.sh"
fi

# Self-telemetry compile-fail proofs for ValidatedEndpoint, SpanToken, TelemetryRecorder, and SelfTelemetry wiring.
if [ -f "$ROOT/scripts/compile_fail_self_telemetry.sh" ]; then
  # shellcheck source=/dev/null
  source "$ROOT/scripts/compile_fail_self_telemetry.sh"
fi

# Slice gRPC compile-fail and caps:[] purity proofs for pkg/receiver_otlp_grpc.
if [ -f "$ROOT/scripts/compile_fail_slice_grpc.sh" ]; then
  # shellcheck source=/dev/null
  source "$ROOT/scripts/compile_fail_slice_grpc.sh"
fi

# Slice C1 compile-fail proofs for read_state, query_ast, and shell_state boundaries and caps: [].
if [ -f "$ROOT/scripts/compile_fail_slice_c1.sh" ]; then
  # shellcheck source=/dev/null
  source "$ROOT/scripts/compile_fail_slice_c1.sh"
fi

# Foundation compile-fail proofs for 5-signal linear envelopes, SafeFs, and decompress.
if [ -f "$ROOT/scripts/compile_fail_foundation.sh" ]; then
  # shellcheck source=/dev/null
  source "$ROOT/scripts/compile_fail_foundation.sh"
fi

# Operational parity compile-fail proofs for settings, sample_telemetry, otlp_file_io, and SnapshotLease.
if [ -f "$ROOT/scripts/compile_fail_ops_parity.sh" ]; then
  # shellcheck source=/dev/null
  source "$ROOT/scripts/compile_fail_ops_parity.sh"
fi

echo "Compile-fail proof summary: $PASS passed, $FAIL failed"
[ "$FAIL" -eq 0 ]
