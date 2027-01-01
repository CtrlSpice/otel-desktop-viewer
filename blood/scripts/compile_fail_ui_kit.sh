# State 7a structured `--json` compile-fail proofs for pkg/ui_kit (sourced by scripts/run_compile_fail_tests.sh)

UI_KIT_DEPS='        Dep { name: "ui", source: .Blood, allow_ffi: true, allow_callbacks: ["blood_ui_live_relayout_cb"] }
        Dep { name: "ui.tokens", source: .Blood }
        Dep { name: "ingest" }
        Dep { name: "read_state" }
        Dep { name: "query_ast" }
        Dep { name: "shell_state" }
        Dep { name: "ui_kit", allow_ffi: true }'

UI_KIT_PURE_ENTRY_MANIFEST='    caps: []
    entry: "probe.main"'

run_ui_kit_positive_json() {
  local label="$1"
  local deps="$2"
  local body="$3"
  local manifest_extra="${4:-}"
  write_probe "$deps" "$body" "$manifest_extra"
  set +e
  local out
  out=$(cd "$WS" && "$BLOOD" --db "$TMP_BASE/.store" check --json probe 2>/dev/null)
  local rc=$?
  set -e
  if [ "$rc" -eq 0 ] && printf '%s\n' "$out" | jq -e '.ok == true and ((.diagnostics // []) | length == 0)' >/dev/null 2>&1; then
    echo "PASS [positive control --json] $label"
    PASS=$((PASS + 1))
  else
    echo "FAIL [positive control --json] $label failed unexpectedly:"
    echo "$out"
    FAIL=$((FAIL + 1))
  fi
}

assert_ui_kit_json_rejection() {
  local label="$1"
  local expect_code="$2"
  local expect_detail="$3"
  local target_pkg="$4"
  set +e
  local out
  out=$(cd "$WS" && "$BLOOD" --db "$TMP_BASE/.store" check --json "$target_pkg" 2>/dev/null)
  local rc=$?
  set -e
  if [ "$rc" -eq 0 ]; then
    echo "FAIL [compile-fail --json] $label: compiled successfully (should have been rejected!)"
    FAIL=$((FAIL + 1))
    return
  fi
  if ! printf '%s\n' "$out" | jq -e '.ok == false and .stage == "check"' >/dev/null 2>&1; then
    echo "FAIL [compile-fail --json] $label: expected .ok == false and .stage == \"check\", got:"
    echo "$out"
    FAIL=$((FAIL + 1))
    return
  fi
  if printf '%s\n' "$out" | jq -e '(.diagnostics // []) | any(contains("syntax_error"))' >/dev/null 2>&1; then
    echo "FAIL [compile-fail --json] $label: unexpected syntax_error diagnostic:"
    echo "$out"
    FAIL=$((FAIL + 1))
    return
  fi
  if printf '%s\n' "$out" | jq -e --arg code "$expect_code" --arg det "$expect_detail" \
    '(.diagnostics // []) | any(contains($code) and contains($det))' >/dev/null 2>&1; then
    local summary
    summary=$(printf '%s\n' "$out" | jq -r '.diagnostics[0] | split("\n")[0]')
    echo "PASS [compile-fail --json] $label -> $summary"
    PASS=$((PASS + 1))
  else
    echo "FAIL [compile-fail --json] $label: missing expected code ($expect_code) / detail ($expect_detail):"
    echo "$out"
    FAIL=$((FAIL + 1))
  fi
}

run_ui_kit_negative_json() {
  local label="$1"
  local expect_code="$2"
  local expect_detail="$3"
  local deps="$4"
  local body="$5"
  local manifest_extra="${6:-}"
  write_probe "$deps" "$body" "$manifest_extra"
  assert_ui_kit_json_rejection "$label" "$expect_code" "$expect_detail" "probe"
}

# Positive control: proves external packages compose ui_kit with read_state, query_ast, and shell_state.
run_ui_kit_positive_json "ui_kit_control" "$UI_KIT_DEPS" 'namespace probe

@derive(Copy, Eq)
priv enum Msg {
    Copy(u64)
    Download(u64)
}

priv fn draw_probe(r: read_state.Read<u64>, mut v: ui.View<Msg>) {
    let p = ui_kit.MadoromiPalette.dark()
    let f = ui_kit.FontSet.system()
    ui_kit.displayed_action_bar(
        mut v
        "bar"
        r
        ""
        "Refreshing…"
        p
        f
        |d| .Copy(d.req_id().as_u64())
        |d| .Download(d.req_id().as_u64())
    )
}

pub fn valid_ui_kit_flow() -> bool {
    let ep = ingest.SessionEpoch.initial()
    let alloc = read_state.ReqAlloc.new()
    let req = alloc.next()
    let r = read_state.Read.idle<u64>().begin_load(req, ep)
    let (r2, ok) = r.apply_ok(req, ep, ep, 7u64)
    let w = ui.Scene.open<Msg>(64u64, 640.0, 200.0)
    let sh = ui.Window.headless(.Dark)
    let _ = w.step_with(r2, mut sh, ui.OutlineText {}, draw_probe)
    ok && ui_kit.format_bracket_count(248u64) == "[248]"
}
'

# 80. Verify pkg/ui_kit declares caps: [].
assert_pure_package_caps "pkg/ui_kit"

# 81. displayed_action_bar rejects callbacks accepting raw T instead of read_state.Displayed<T>.
run_ui_kit_negative_json \
  "ui_kit_action_bar_rejects_raw_value" \
  "rejected type_mismatch:" \
  "Displayed" \
  "$UI_KIT_DEPS" 'namespace probe

@derive(Copy, Eq)
priv enum Msg { Copy(u64), Download(u64) }

priv fn raw_copy(v: u64) -> Msg { .Copy(v) }
priv fn raw_download(v: u64) -> Msg { .Download(v) }

pub fn bad_bar(r: read_state.Read<u64>, mut v: ui.View<Msg>) {
    let p = ui_kit.MadoromiPalette.dark()
    let f = ui_kit.FontSet.system()
    ui_kit.displayed_action_bar(mut v, "bar", r, "", "Refreshing…", p, f, raw_copy, raw_download)
}
'

# 82. External callers cannot forge a read_state.Displayed<T> to bypass displayed_action_bar.
run_ui_kit_negative_json \
  "ui_kit_rejects_forged_displayed" \
  "rejected privacy_violation:" \
  "sealed" \
  "$UI_KIT_DEPS" 'namespace probe

pub fn forge_for_bar(req: read_state.ReqId) -> read_state.Displayed<u64> {
    read_state.Displayed {
        value: 99u64
        epoch: ingest.SessionEpoch.initial()
        req_id: req
    }
}
'

# 83. Pure caps: [] package composing ui_kit cannot request std.sys.Fs capability.
run_ui_kit_negative_json \
  "ui_kit_pure_caps_reject_fs" \
  "rejected service_wiring:" \
  "does not declare capability \`.Fs\`" \
  "$UI_KIT_DEPS" 'namespace probe

pub fn main() needs { std.sys.Fs } {
    let _ = ui_kit.format_bracket_count(1u64)
    let _ = std.sys.Fs.exists("/tmp")
}
' "$UI_KIT_PURE_ENTRY_MANIFEST"

# 84. Probe pkg/ui_kit itself directly in the isolated temp workspace to prove caps: [] rejects .Clock effects.
cat > "$WS/pkg/ui_kit/_cap_probe.blood" <<'EOF'
namespace ui_kit

test "ui_kit cap probe rejects clock" {
    provide { std.sys.Host } {
        let _ = std.sys.Clock.now()
    }
}
EOF
assert_ui_kit_json_rejection \
  "ui_kit_pkg_rejects_clock_capability" \
  "rejected service_wiring:" \
  "does not declare capability \`.Clock\`" \
  "pkg/ui_kit"
rm -f "$WS/pkg/ui_kit/_cap_probe.blood"

# 85. Probe pkg/ui_kit itself directly in the isolated temp workspace to prove caps: [] rejects .Fs effects.
cat > "$WS/pkg/ui_kit/_cap_probe.blood" <<'EOF'
namespace ui_kit

test "ui_kit cap probe rejects fs" {
    provide { std.sys.Host } {
        let _ = std.sys.Fs.exists("/tmp") catch { _ => false }
    }
}
EOF
assert_ui_kit_json_rejection \
  "ui_kit_pkg_rejects_fs_capability" \
  "rejected service_wiring:" \
  "does not declare capability \`.Fs\`" \
  "pkg/ui_kit"
rm -f "$WS/pkg/ui_kit/_cap_probe.blood"
