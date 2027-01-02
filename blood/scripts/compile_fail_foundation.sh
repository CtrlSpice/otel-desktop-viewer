# Phase 1 foundation compile-fail proofs (sourced by scripts/run_compile_fail_tests.sh)
# Uses structured `blood --json check` + `jq` verification for exact diagnostic codes
# with zero syntax/parse/lexer/unbound fallbacks.

FOUNDATION_DEPS='        Dep { name: "ids" }
        Dep { name: "decompress" }
        Dep { name: "safe_fs", allow_ffi: true }
        Dep { name: "redaction" }
        Dep { name: "ingest" }'

run_foundation_positive() {
  local label="$1"
  local deps="$2"
  local body="$3"
  write_probe "$deps" "$body"
  set +e
  out=$(cd "$WS" && "$BLOOD" --json --db "$TMP_BASE/.store" check probe 2>&1)
  rc=$?
  set -e
  if [ "$rc" -eq 0 ] && printf '%s\n' "$out" | jq -e '.ok == true and (.error == null) and ((.diagnostics // []) | length == 0)' >/dev/null 2>&1; then
    echo "PASS [positive control/json] $label"
    PASS=$((PASS + 1))
  else
    echo "FAIL [positive control/json] $label failed unexpectedly (rc=$rc):"
    echo "$out"
    FAIL=$((FAIL + 1))
  fi
}

run_foundation_negative() {
  local label="$1"
  local expect_code="$2"
  local deps="$3"
  local body="$4"
  write_probe "$deps" "$body"
  set +e
  out=$(cd "$WS" && "$BLOOD" --json --db "$TMP_BASE/.store" check probe 2>&1)
  rc=$?
  set -e
  if [ "$rc" -eq 0 ]; then
    echo "FAIL [compile-fail/json] $label: compiled successfully (should have been rejected!)"
    FAIL=$((FAIL + 1))
    return
  fi
  if ! printf '%s\n' "$out" | jq -e '.ok == false and (.error == null) and ((.diagnostics // []) | length > 0)' >/dev/null 2>&1; then
    echo "FAIL [compile-fail/json] $label: missing structured check diagnostics:"
    echo "$out"
    FAIL=$((FAIL + 1))
    return
  fi
  local codes
  codes=$(printf '%s\n' "$out" | jq -r '
    [.diagnostics[] | capture("\\[[^\\]]+\\] rejected (?<code>[a-z0-9_]+):") | .code] | unique | join(",")
  ')
  if printf '%s\n' "$out" | jq -e '
    [.diagnostics[] | capture("\\[[^\\]]+\\] rejected (?<code>[a-z0-9_]+):") | .code]
    | any(. == "syntax_error" or . == "parse_error" or . == "lexer_error" or . == "unbound_name")
  ' >/dev/null 2>&1; then
    echo "FAIL [compile-fail/json] $label: rejected via syntax/parse/lexer/unbound error ($codes):"
    echo "$out"
    FAIL=$((FAIL + 1))
    return
  fi
  if printf '%s\n' "$out" | jq -e --arg want "$expect_code" '
    [.diagnostics[] | capture("\\[[^\\]]+\\] rejected (?<code>[a-z0-9_]+):") | .code]
    | any(. == $want)
  ' >/dev/null 2>&1; then
    echo "PASS [compile-fail/json] $label -> code=$expect_code (all=[$codes])"
    PASS=$((PASS + 1))
  else
    echo "FAIL [compile-fail/json] $label: expected exact code=$expect_code, got [$codes]:"
    echo "$out"
    FAIL=$((FAIL + 1))
  fi
}

# Positive control: valid 5-signal UnredactedProfiles/UnredactedEvals, IngestContext, SafeFs, decompress, and RedactingLogStream.
run_foundation_positive "foundation_control" "$FOUNDATION_DEPS" 'namespace probe

pub fn valid_foundation(
    move p: redaction.UnredactedProfiles
    move e: redaction.UnredactedEvals
) -> (ingest.SubmitReport, ingest.SubmitReport) needs { ingest.TelemetrySink, ingest.IngestContext } fails { ingest.SinkError } {
    let _b = ingest.IngestContext.budget()
    let r1 = ingest.TelemetrySink.submit_profiles(move p) catch {
        err => {
            let _ = try ingest.TelemetrySink.submit_evals(move e)
            fail err
        }
    }
    let r2 = ingest.TelemetrySink.submit_evals(move e)?
    (r1, r2)
}

pub fn valid_safe_fs_and_decompress() -> Vec<u8> needs { safe_fs.SafeFs } fails { safe_fs.Error, decompress.Error } {
    let d = safe_fs.SafeFs.open_dir(".")?
    safe_fs.SafeFs.close_dir(move d)
    decompress.decompress_bounded(.Identity, [1u8, 2u8], 16u64)?
}

pub fn valid_stream_proof(
    p: redaction.Policy
    move raw: redaction.UnredactedLogs
) -> u64 fails { redaction.StreamError } {
    let s = p.stream_logs(move raw)
    while s.next_resource() {
        s.redact_current_resource()
        while s.next_scope() {
            s.redact_current_scope()
            while s.next_log() {}
        }
    }
    let pr = redaction.RedactingLogStream.finish(move s)?
    redaction.RedactProof.consume(move pr)
}
'

# F1. Dropping linear UnredactedProfiles without submitting or redacting must fail linearity.
run_foundation_negative "drop_unredacted_profiles" "linear_not_consumed" "$FOUNDATION_DEPS" 'namespace probe

pub fn leak_profiles() {
    let _p = redaction.UnredactedProfiles.empty()
}
'

# F2. Dropping linear UnredactedEvals without submitting or redacting must fail linearity.
run_foundation_negative "drop_unredacted_evals" "linear_not_consumed" "$FOUNDATION_DEPS" 'namespace probe

pub fn leak_evals() {
    let _e = redaction.UnredactedEvals.empty()
}
'

# F3. Passing RedactedProfiles to TelemetrySink.submit_profiles must fail exact type_mismatch.
run_foundation_negative "sink_rejects_redacted_profiles" "type_mismatch" "$FOUNDATION_DEPS" 'namespace probe

pub fn bypass_profiles_sink(move red: redaction.RedactedProfiles) -> ingest.SubmitReport needs { ingest.TelemetrySink } fails { ingest.SinkError } {
    ingest.TelemetrySink.submit_profiles(move red)?
}
'

# F4. Passing RedactedEvals to TelemetrySink.submit_evals must fail exact type_mismatch.
run_foundation_negative "sink_rejects_redacted_evals" "type_mismatch" "$FOUNDATION_DEPS" 'namespace probe

pub fn bypass_evals_sink(move red: redaction.RedactedEvals) -> ingest.SubmitReport needs { ingest.TelemetrySink } fails { ingest.SinkError } {
    ingest.TelemetrySink.submit_evals(move red)?
}
'

# F5. Dropping linear SafeDir without SafeFs.close_dir must fail linearity.
run_foundation_negative "drop_safe_dir" "linear_not_consumed" "$FOUNDATION_DEPS" 'namespace probe

pub fn leak_dir() needs { safe_fs.SafeFs } fails { safe_fs.Error } {
    let _d = safe_fs.SafeFs.open_dir(".")?
}
'

# F6. Forging sealed SafeDir directly outside safe_fs must fail exact privacy_violation (not unbound_name).
run_foundation_negative "forge_safe_dir" "privacy_violation" "$FOUNDATION_DEPS" 'namespace probe

pub fn forge_dir() -> safe_fs.SafeDir {
    safe_fs.SafeDir { repr: 0u64 }
}
'

# F6b. Reading sealed SafeDir.repr outside safe_fs must fail exact sealed_field_read.
run_foundation_negative "read_safe_dir_repr" "sealed_field_read" "$FOUNDATION_DEPS" 'namespace probe

pub fn inspect_dir(move d: safe_fs.SafeDir) needs { safe_fs.SafeFs } {
    let _x = d.repr
    safe_fs.SafeFs.close_dir(move d)
}
'

# F7. Forging sealed UnredactedProfiles directly outside redaction must fail exact privacy_violation.
run_foundation_negative "forge_unredacted_profiles" "privacy_violation" "$FOUNDATION_DEPS" 'namespace probe

pub fn forge_profiles() -> redaction.UnredactedProfiles {
    redaction.UnredactedProfiles { records: [] }
}
'

# F8. Forging sealed RedactProof directly outside redaction must fail exact privacy_violation.
run_foundation_negative "forge_redact_proof" "privacy_violation" "$FOUNDATION_DEPS" 'namespace probe

pub fn forge_proof() -> redaction.RedactProof {
    redaction.RedactProof { records_redacted: 1u64 }
}
'

# F9. Dropping linear RedactingLogStream without finish()/abort() must fail linearity.
run_foundation_negative "drop_redacting_log_stream" "linear_not_consumed" "$FOUNDATION_DEPS" 'namespace probe

pub fn leak_stream(p: redaction.Policy, move raw: redaction.UnredactedLogs) {
    let _s = p.stream_logs(move raw)
}
'

# F10. Dropping linear RedactProof without consume() must fail linearity.
run_foundation_negative "drop_redact_proof" "linear_not_consumed" "$FOUNDATION_DEPS" 'namespace probe

pub fn leak_proof(p: redaction.Policy, move raw: redaction.UnredactedLogs) fails { redaction.StreamError } {
    let s = p.stream_logs(move raw)
    let _pr = redaction.RedactingLogStream.finish(move s)?
}
'
