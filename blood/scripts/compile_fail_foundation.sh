# Phase 1 foundation compile-fail proofs (sourced by scripts/run_compile_fail_tests.sh)

FOUNDATION_DEPS='        Dep { name: "ids" }
        Dep { name: "decompress" }
        Dep { name: "safe_fs", allow_ffi: true }
        Dep { name: "redaction" }
        Dep { name: "ingest" }'

# Positive control: valid 5-signal UnredactedProfiles/UnredactedEvals, IngestContext, SafeFs, and decompress.
run_positive "foundation_control" "$FOUNDATION_DEPS" 'namespace probe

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
'

# F1. Dropping linear UnredactedProfiles without submitting or redacting must fail linearity.
run_negative "drop_unredacted_profiles" "linear_not_consumed|linear" "$FOUNDATION_DEPS" 'namespace probe

pub fn leak_profiles() {
    let _p = redaction.UnredactedProfiles.empty()
}
'

# F2. Dropping linear UnredactedEvals without submitting or redacting must fail linearity.
run_negative "drop_unredacted_evals" "linear_not_consumed|linear" "$FOUNDATION_DEPS" 'namespace probe

pub fn leak_evals() {
    let _e = redaction.UnredactedEvals.empty()
}
'

# F3. Passing RedactedProfiles to TelemetrySink.submit_profiles must fail type check.
run_negative "sink_rejects_redacted_profiles" "type_mismatch|UnredactedProfiles|RedactedProfiles" "$FOUNDATION_DEPS" 'namespace probe

pub fn bypass_profiles_sink(move red: redaction.RedactedProfiles) -> ingest.SubmitReport needs { ingest.TelemetrySink } fails { ingest.SinkError } {
    ingest.TelemetrySink.submit_profiles(move red)?
}
'

# F4. Passing RedactedEvals to TelemetrySink.submit_evals must fail type check.
run_negative "sink_rejects_redacted_evals" "type_mismatch|UnredactedEvals|RedactedEvals" "$FOUNDATION_DEPS" 'namespace probe

pub fn bypass_evals_sink(move red: redaction.RedactedEvals) -> ingest.SubmitReport needs { ingest.TelemetrySink } fails { ingest.SinkError } {
    ingest.TelemetrySink.submit_evals(move red)?
}
'

# F5. Dropping linear SafeDir without SafeFs.close_dir must fail linearity.
run_negative "drop_safe_dir" "linear_not_consumed|linear" "$FOUNDATION_DEPS" 'namespace probe

pub fn leak_dir() needs { safe_fs.SafeFs } fails { safe_fs.Error } {
    let _d = safe_fs.SafeFs.open_dir(".")?
}
'

# F6. Forging sealed SafeDir directly outside safe_fs must fail privacy/unbound check.
run_negative "forge_safe_dir" "privacy_violation|private|sealed|unbound_name" "$FOUNDATION_DEPS" 'namespace probe

pub fn forge_dir() -> safe_fs.SafeDir {
    safe_fs.SafeDir { repr: safe_fs.SafeDirRepr.Mem("/etc") }
}
'

# F7. Forging sealed UnredactedProfiles directly outside redaction must fail privacy check.
run_negative "forge_unredacted_profiles" "privacy_violation|private|sealed" "$FOUNDATION_DEPS" 'namespace probe

pub fn forge_profiles() -> redaction.UnredactedProfiles {
    redaction.UnredactedProfiles { records: [] }
}
'

# F8. Forging sealed RedactProof directly outside redaction must fail privacy/sealed check.
run_negative "forge_redact_proof" "privacy_violation|private|sealed" "$FOUNDATION_DEPS" 'namespace probe

pub fn forge_proof() -> redaction.RedactProof {
    redaction.RedactProof { records_redacted: 1u64 }
}
'

# F9. Dropping linear RedactingLogStream without finish() must fail linearity check.
run_negative "drop_redacting_log_stream" "linear_not_consumed|linear" "$FOUNDATION_DEPS" 'namespace probe

pub fn leak_stream(p: redaction.Policy, move raw: redaction.UnredactedLogs) {
    let _s = p.stream_logs(move raw)
}
'

# F10. Dropping linear RedactProof without consume() must fail linearity check.
run_negative "drop_redact_proof" "linear_not_consumed|linear" "$FOUNDATION_DEPS" 'namespace probe

pub fn leak_proof(p: redaction.Policy, move raw: redaction.UnredactedLogs) {
    let s = p.stream_logs(move raw)
    let _pr = redaction.RedactingLogStream.finish(move s)
}
'
