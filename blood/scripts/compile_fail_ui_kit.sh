# State 7a compile-fail proofs for pkg/ui_kit (sourced by scripts/run_compile_fail_tests.sh)

UI_KIT_DEPS='        Dep { name: "ui", source: .Blood, allow_ffi: true, allow_callbacks: ["blood_ui_live_relayout_cb"] }
        Dep { name: "ui.tokens", source: .Blood }
        Dep { name: "ingest" }
        Dep { name: "read_state" }
        Dep { name: "query_ast" }
        Dep { name: "shell_state" }
        Dep { name: "ui_kit", allow_ffi: true }'

# Positive control: proves external packages compose ui_kit with read_state, query_ast, and shell_state.
run_positive "ui_kit_control" "$UI_KIT_DEPS" 'namespace probe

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
        "Ready"
        "Refreshing"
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

# 81. displayed_action_bar rejects callbacks accepting a raw T instead of read_state.Displayed<T>.
run_negative "ui_kit_action_bar_rejects_raw_value" "type_mismatch|Displayed" "$UI_KIT_DEPS" 'namespace probe

@derive(Copy, Eq)
priv enum Msg { Copy(u64), Download(u64) }

priv fn raw_copy(v: u64) -> Msg { .Copy(v) }
priv fn raw_download(v: u64) -> Msg { .Download(v) }

pub fn bad_bar(r: read_state.Read<u64>, mut v: ui.View<Msg>) {
    let p = ui_kit.MadoromiPalette.dark()
    let f = ui_kit.FontSet.system()
    ui_kit.displayed_action_bar(mut v, "bar", r, "Ready", "Refreshing", p, f, raw_copy, raw_download)
}
'
