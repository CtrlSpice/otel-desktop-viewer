# Eval importers & annotations compile-fail proofs (sourced by scripts/run_compile_fail_tests.sh)
# Uses structured `blood --json check` diagnostics so every rejection is verified against
# `"ok": false` and exact compiler rejection codes inside the JSON `"diagnostics"` array.

EVAL_IMPORT_DEPS='        Dep { name: "ids" }
        Dep { name: "redaction" }
        Dep { name: "searchindex" }
        Dep { name: "eval_import" }'

EVAL_STORE_DEPS='        Dep { name: "duckdb_sys", allow_ffi: true }
        Dep { name: "ids" }
        Dep { name: "redaction" }
        Dep { name: "searchindex" }
        Dep { name: "eval_import" }
        Dep { name: "store" }
        Dep { name: "session" }'

EVAL_PURE_LIB_MANIFEST='    caps: []'
EVAL_PURE_ENTRY_MANIFEST='    caps: []
    entry: "probe.main"'

run_negative_json() {
  local label="$1"
  local expect_re="$2"
  local deps="$3"
  local body="$4"
  local manifest_extra="${5:-}"
  write_probe "$deps" "$body" "$manifest_extra"
  set +e
  out=$(cd "$WS" && "$BLOOD" --json --db "$TMP_BASE/.store" check probe 2>&1)
  rc=$?
  set -e
  if [ "$rc" -eq 0 ]; then
    echo "FAIL [compile-fail-json] $label: compiled successfully (should have been rejected!)"
    FAIL=$((FAIL + 1))
    return
  fi
  local json_line
  json_line=$(echo "$out" | grep -E '^\{.*"diagnostics":' | tail -n 1 || true)
  if [ -z "$json_line" ]; then
    echo "FAIL [compile-fail-json] $label: missing structured --json check output:"
    echo "$out"
    FAIL=$((FAIL + 1))
    return
  fi
  local ok_flag diag_text
  if command -v jq >/dev/null 2>&1; then
    ok_flag=$(printf '%s\n' "$json_line" | jq -r '.ok')
    diag_text=$(printf '%s\n' "$json_line" | jq -r '.diagnostics[]?')
  else
    if printf '%s\n' "$json_line" | grep -q '"ok":false'; then
      ok_flag="false"
    else
      ok_flag="true"
    fi
    diag_text="$json_line"
  fi
  if [ "$ok_flag" != "false" ]; then
    echo "FAIL [compile-fail-json] $label: expected ok=false in JSON output, got ok=$ok_flag"
    FAIL=$((FAIL + 1))
    return
  fi
  if printf '%s\n' "$diag_text" | grep -Eq "$expect_re"; then
    local first_line
    first_line=$(printf '%s\n' "$diag_text" | grep -E "$expect_re" | head -n 1)
    echo "PASS [compile-fail-json] $label -> $first_line"
    PASS=$((PASS + 1))
  else
    echo "FAIL [compile-fail-json] $label: rejected, but JSON diagnostics did not match /$expect_re/:"
    echo "$diag_text"
    FAIL=$((FAIL + 1))
  fi
}

# Positive control: valid linear redaction + preparation + annotation sealing + persistence flow.
run_positive "eval_import_control" "$EVAL_STORE_DEPS" 'namespace probe

pub fn valid_eval_pipeline(
    s: store.Store
    p: redaction.Policy
    move raw: eval_import.UnredactedEvalBatch
    sip_key: std.crypto.SipKey
) -> store.EvalIngestOutcome needs { duckdb_sys.DuckDb, std.sys.Clock, std.sys.Random } fails { eval_import.ImportError, store.Error } {
    let prep = eval_import.prepare_eval_batch(p, move raw, 1000u64, redaction.IngestBudget.default(), sip_key)?
    let rep = s.ingest_eval_batch(move prep)?
    let target = eval_import.AnnotationTarget.new(.Experiment, "", rep.experiment_id.to_uuid())?
    let sealed_tag = eval_import.seal_eval_tag(p, eval_import.UnredactedEvalTag.from_str("baseline"))?
    let _ = s.add_eval_tag(target, sealed_tag)?
    let sealed_note = eval_import.seal_eval_note(p, eval_import.UnredactedEvalNote.from_str("verified"))?
    let _ = s.set_eval_note(target, sealed_note)?
    rep
}
'

# 80. Dropping linear UnredactedEvalBatch without calling prepare_eval_batch fails linearity.
run_negative_json "drop_unredacted_eval_batch" 'rejected linear_not_consumed:' "$EVAL_IMPORT_DEPS" 'namespace probe

pub fn leak_batch() {
    let _b = eval_import.UnredactedEvalBatch.wrap(eval_import.RawEvalBatch {})
}
'

# 81. Dropping linear UnredactedEvalValue without calling redact_eval_value fails linearity.
run_negative_json "drop_unredacted_eval_value" 'rejected linear_not_consumed:' "$EVAL_IMPORT_DEPS" 'namespace probe

pub fn leak_value() {
    let _v = eval_import.UnredactedEvalValue.wrap(.String("sk-secret-123"))
}
'

# 82. Dropping linear UnredactedEvalTag without calling seal_eval_tag fails linearity.
run_negative_json "drop_unredacted_eval_tag" 'rejected linear_not_consumed:' "$EVAL_IMPORT_DEPS" 'namespace probe

pub fn leak_tag() {
    let _t = eval_import.UnredactedEvalTag.from_str("secret-tag")
}
'

# 83. Dropping linear UnredactedEvalNote without calling seal_eval_note fails linearity.
run_negative_json "drop_unredacted_eval_note" 'rejected linear_not_consumed:' "$EVAL_IMPORT_DEPS" 'namespace probe

pub fn leak_note() {
    let _n = eval_import.UnredactedEvalNote.from_str("secret-note")
}
'

# 84. Double-consuming linear UnredactedEvalBatch fails single-use check.
run_negative_json "double_use_unredacted_eval_batch" 'rejected use_after_move:' "$EVAL_IMPORT_DEPS" 'namespace probe

pub fn double_prepare(
    p: redaction.Policy
    move raw: eval_import.UnredactedEvalBatch
    sip_key: std.crypto.SipKey
) -> (eval_import.PreparedEvalBatch, eval_import.PreparedEvalBatch) fails { eval_import.ImportError } {
    let a = eval_import.prepare_eval_batch(p, move raw, 1u64, redaction.IngestBudget.default(), sip_key)?
    let b = eval_import.prepare_eval_batch(p, move raw, 1u64, redaction.IngestBudget.default(), sip_key)?
    (a, b)
}
'

# 85. Interpolating/showing linear UnredactedEvalTag fails because Show is omitted.
run_negative_json "show_unredacted_eval_tag" 'rejected trait_impl: no impl of `std\.Show` for `eval_import\.UnredactedEvalTag`' "$EVAL_IMPORT_DEPS" 'namespace probe

pub fn show_tag(p: redaction.Policy, move raw: eval_import.UnredactedEvalTag) -> str fails { eval_import.ImportError } {
    let s = "${raw}"
    let _sealed = eval_import.seal_eval_tag(p, move raw)?
    s
}
'

# 86. Reading private raw field of UnredactedEvalValue fails privacy check.
run_negative_json "read_unredacted_eval_value_field" 'rejected sealed_field_read:' "$EVAL_IMPORT_DEPS" 'namespace probe

pub fn steal_val(p: redaction.Policy, move raw: eval_import.UnredactedEvalValue) -> eval_import.EvalValue {
    let leaked = raw.val.clone()
    let _red = eval_import.redact_eval_value(p, move raw)
    leaked
}
'

# 87. Forging RedactedEvalValue directly without Policy fails privacy check.
run_negative_json "forge_redacted_eval_value" 'rejected privacy_violation: priv struct literal is sealed' "$EVAL_IMPORT_DEPS" 'namespace probe

pub fn forge_rv() -> eval_import.RedactedEvalValue {
    eval_import.RedactedEvalValue { val: .String("sk-secret") }
}
'

# 88. Forging StoredString directly without RedactedText fails privacy check.
run_negative_json "forge_stored_string" 'rejected privacy_violation: priv struct literal is sealed' "$EVAL_IMPORT_DEPS" 'namespace probe

pub fn forge_ss() -> eval_import.StoredString {
    eval_import.StoredString { text: "sk-secret" }
}
'

# 88b. Forging StoredString from raw str via from_redacted fails type check.
run_negative_json "forge_stored_string_from_raw_str" 'rejected type_mismatch: expected `redaction\.RedactedText`, found `str`' "$EVAL_IMPORT_DEPS" 'namespace probe

pub fn forge_ss_raw() -> eval_import.StoredString {
    eval_import.StoredString.from_redacted("sk-secret")
}
'

# 88c. Removed raw StoredString.from_stored_db backdoor cannot be called.
run_negative_json "stored_string_from_stored_db_removed" 'rejected trait_impl: no trait impl providing `from_stored_db` for `eval_import\.StoredString`' "$EVAL_IMPORT_DEPS" 'namespace probe

pub fn forge_ss_db() -> eval_import.StoredString {
    eval_import.StoredString.from_stored_db("sk-secret")
}
'

# 89. Forging SealedEvalTag directly without Policy fails privacy check.
run_negative_json "forge_sealed_eval_tag" 'rejected privacy_violation: priv struct literal is sealed' "$EVAL_IMPORT_DEPS" 'namespace probe

pub fn forge_tag() -> eval_import.SealedEvalTag {
    eval_import.SealedEvalTag { normalized: "sk-secret" }
}
'

# 90. Forging SealedEvalNote directly without Policy fails privacy check.
run_negative_json "forge_sealed_eval_note" 'rejected privacy_violation: priv struct literal is sealed' "$EVAL_IMPORT_DEPS" 'namespace probe

pub fn forge_note() -> eval_import.SealedEvalNote {
    eval_import.SealedEvalNote { normalized: "sk-secret" }
}
'

# 91. Passing UnredactedEvalBatch directly to store.Store.ingest_eval_batch fails type check.
run_negative_json "store_ingest_unredacted_eval_batch" 'rejected type_mismatch: expected (another type|`eval_import\.PreparedEvalBatch`), found `eval_import\.UnredactedEvalBatch`' "$EVAL_STORE_DEPS" 'namespace probe

pub fn bypass_store_eval_redaction(
    s: store.Store
    move raw: eval_import.UnredactedEvalBatch
) -> store.EvalIngestOutcome needs { duckdb_sys.DuckDb, std.sys.Clock, std.sys.Random } fails { store.Error } {
    s.ingest_eval_batch(move raw)?
}
'

# 92. Passing raw str to store.Store.add_eval_tag fails type check (must pass SealedEvalTag).
run_negative_json "store_add_raw_eval_tag" 'rejected type_mismatch: expected (another type|`eval_import\.SealedEvalTag`), found `str`' "$EVAL_STORE_DEPS" 'namespace probe

pub fn bypass_tag_redaction(
    s: store.Store
    t: eval_import.AnnotationTarget
) -> store.EvalTagMutationResult needs { duckdb_sys.DuckDb, std.sys.Clock } fails { store.Error } {
    s.add_eval_tag(t, "sk-raw-tag")?
}
'

# 92b. Passing raw str to store.Store.remove_eval_tag fails type check (must pass SealedEvalTagRemoval).
run_negative_json "store_remove_raw_eval_tag" 'rejected type_mismatch: expected (another type|`eval_import\.SealedEvalTagRemoval`), found `str`' "$EVAL_STORE_DEPS" 'namespace probe

pub fn bypass_remove_tag_redaction(
    s: store.Store
    t: eval_import.AnnotationTarget
) -> store.EvalTagMutationResult needs { duckdb_sys.DuckDb, std.sys.Clock } fails { store.Error } {
    s.remove_eval_tag(t, "sk-raw-tag")?
}
'

# 93. Passing raw str to session.Coordinator.set_eval_note fails type check (must pass SealedEvalNote).
run_negative_json "session_set_raw_eval_note" 'rejected type_mismatch: expected (another type|`eval_import\.SealedEvalNote`), found `str`' "$EVAL_STORE_DEPS" 'namespace probe

pub fn bypass_session_note_redaction(
    c: session.Coordinator
    t: eval_import.AnnotationTarget
) -> (store.EvalNoteMutationResult, session.CommitGen) needs { duckdb_sys.DuckDb, std.sys.Clock } fails { session.Error } {
    c.set_eval_note(t, "sk-raw-note")?
}
'

# 94. Verify pkg/eval_import declares caps: [] in its manifest.
assert_pure_package_caps "pkg/eval_import"

# 95. Pure caps: [] pkg/eval_import boundary refuses std.sys.Fs capability.
run_negative_json "eval_import_pure_caps_reject_fs" 'service_wiring: cannot provide `std\.sys\.Fs`: package does not declare capability `\.Fs`' "$EVAL_IMPORT_DEPS" 'namespace probe

pub fn main() needs { std.sys.Fs } {
    let _ = std.sys.Fs.exists("/tmp")
}
' "$EVAL_PURE_ENTRY_MANIFEST"

# 96. Pure caps: [] pkg/eval_import boundary refuses std.sys.Clock capability.
run_negative_json "eval_import_pure_caps_reject_clock" 'service_wiring: cannot provide `std\.sys\.Clock`: package does not declare capability `\.Clock`' "$EVAL_IMPORT_DEPS" 'namespace probe

pub fn main() needs { std.sys.Clock } {
    let _ = std.sys.Clock.now()
}
' "$EVAL_PURE_ENTRY_MANIFEST"

# 97. Pure caps: [] library package cannot provide std.sys.Host.
run_negative_json "eval_import_pure_lib_reject_host" 'service_wiring: `std\.sys\.Host` is the whole machine, and only a program root grants it' "$EVAL_IMPORT_DEPS" 'namespace probe

pub fn leak_host() -> bool {
    provide { std.sys.Host } {
        std.sys.Fs.exists("/tmp")
    }
}
' "$EVAL_PURE_LIB_MANIFEST"
