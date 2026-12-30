# Slice C1 compile-fail proofs (sourced by scripts/run_compile_fail_tests.sh)

SLICE_C1_DEPS='        Dep { name: "ingest" }
        Dep { name: "read_state" }
        Dep { name: "query_ast" }
        Dep { name: "shell_state" }'

PURE_LIB_MANIFEST='    caps: []'
PURE_ENTRY_MANIFEST='    caps: []
    entry: "probe.main"'

assert_pure_package_caps() {
  local pkg_rel="$1"
  local manifest="$ROOT/$pkg_rel/package.blood"
  if grep -Eq '^[[:space:]]*caps:[[:space:]]*\[\][[:space:]]*$' "$manifest"; then
    echo "PASS [manifest] ${pkg_rel} declares caps: []"
    PASS=$((PASS + 1))
  else
    echo "FAIL [manifest] ${pkg_rel} missing caps: [] in $manifest"
    FAIL=$((FAIL + 1))
  fi
}

# Positive control: proves read_state, query_ast, and shell_state compose cleanly from an external package.
run_positive "slice_c1_control" "$SLICE_C1_DEPS" 'namespace probe

pub fn copy_displayed(d: read_state.Displayed<str>) -> str {
    d.value().to_owned()
}

pub fn valid_c1_flow() -> bool fails { shell_state.InvalidTimeRange } {
    let ep = ingest.SessionEpoch.initial()
    let alloc = read_state.ReqAlloc.new()
    let req = alloc.next()
    let slot: read_state.Read<str> = read_state.Read.idle<str>().begin_load(req, ep)
    let (slot2, accepted) = slot.apply_ok(req, ep, ep, "ok")
    let copied = match slot2.displayed() {
        .Some(d) => copy_displayed(d)
        .None => ""
    }
    let parsed = query_ast.parse("status = ERROR")
    let range = shell_state.FrozenRange.new(10i64, 20i64)?
    let cmds: Vec<shell_state.ShellCmd> = []
    let st = shell_state.ShellState.init(ep, mut cmds)
    shell_state.step(mut st, .EditQuery { text: "status = ERROR" }, mut cmds)
    shell_state.step(mut st, .SubmitQuery, mut cmds)
    shell_state.step(mut st, .SetTimeWindow { window: .Frozen { range } }, mut cmds)
    accepted && copied == "ok" && parsed.is_ok() && !st.is_live()
}
'

# 67. External callers cannot forge read_state.Displayed<T> directly.
run_negative "forge_displayed_c1" "privacy_violation: priv struct literal is sealed" "$SLICE_C1_DEPS" 'namespace probe

pub fn forge_displayed(req: read_state.ReqId) -> read_state.Displayed<str> {
    read_state.Displayed {
        value: "forged"
        epoch: ingest.SessionEpoch.initial()
        req_id: req
    }
}
'

# 68. External callers cannot forge read_state.ReqId directly.
run_negative "forge_req_id_c1" "privacy_violation: priv struct literal is sealed" "$SLICE_C1_DEPS" 'namespace probe

pub fn forge_req() -> read_state.ReqId {
    read_state.ReqId { id: 1u64 }
}
'

# 68b. External callers cannot forge read_state.ReqAlloc directly.
run_negative "forge_req_alloc_c1" "privacy_violation: priv struct literal is sealed" "$SLICE_C1_DEPS" 'namespace probe

pub fn forge_alloc() -> read_state.ReqAlloc {
    read_state.ReqAlloc { next: 1u64 }
}
'

# 68c. External callers cannot implicitly copy read_state.ReqAlloc to mint duplicate ReqIds.
run_negative "copy_req_alloc_c1" 'use_after_move: use of moved value `a`' "$SLICE_C1_DEPS" 'namespace probe

pub fn dup_alloc() -> (read_state.ReqId, read_state.ReqId) {
    let a = read_state.ReqAlloc.new()
    let b = a
    (a.next(), b.next())
}
'

# 68d. read_state.ReqAlloc does not implement std.Copy.
run_negative "req_alloc_not_copy_c1" 'type_argument: a type not declared `@derive\(Copy\)`' "$SLICE_C1_DEPS" 'namespace probe

priv fn require_copy<T: std.Copy>(_x: T) {}

pub fn check_not_copy() {
    let a = read_state.ReqAlloc.new()
    require_copy(a)
}
'

# 69. External callers cannot mutate Displayed<T> inner value.
run_negative "mutate_displayed_value_c1" "sealed_field_write: value is sealed" "$SLICE_C1_DEPS" 'namespace probe

pub fn tamper_displayed(mut d: read_state.Displayed<str>) {
    d.value = "tampered"
}
'

# 70. External callers cannot pass Read<T> where Displayed<T> is required (Copy/Download boundary).
run_negative "pass_read_as_displayed_c1" 'type_mismatch: expected `read_state\.Displayed<str>`, found `read_state\.Read<str>`' "$SLICE_C1_DEPS" 'namespace probe

pub fn copy_displayed(d: read_state.Displayed<str>) -> str {
    d.value().to_owned()
}

pub fn bypass_displayed_boundary(r: read_state.Read<str>) -> str {
    copy_displayed(r)
}
'

# 71. External callers cannot forge an invalid FrozenRange (start_ns > end_ns) directly.
run_negative "forge_invalid_frozen_range_c1" "privacy_violation: priv struct literal is sealed" "$SLICE_C1_DEPS" 'namespace probe

pub fn forge_reversed_range() -> shell_state.FrozenRange {
    shell_state.FrozenRange { start_ns: 200i64, end_ns: 100i64 }
}
'

# 72. External callers cannot construct TimeWindow.Frozen with raw start_ns/end_ns bypassing FrozenRange.
run_negative "frozen_window_raw_bounds_c1" 'unknown_field: no `start_ns` field on shell_state\.TimeWindow' "$SLICE_C1_DEPS" 'namespace probe

pub fn bypass_frozen_range() -> shell_state.TimeWindow {
    shell_state.TimeWindow.Frozen { start_ns: 200i64, end_ns: 100i64 }
}
'

# 73. External callers cannot attach live: true to TimeWindow.Frozen.
run_negative "frozen_window_live_true_c1" 'unknown_field: no `live` field on shell_state\.TimeWindow' "$SLICE_C1_DEPS" 'namespace probe

pub fn live_frozen(range: shell_state.FrozenRange) -> shell_state.TimeWindow {
    shell_state.TimeWindow.Frozen { range, live: true }
}
'

# 74. External callers cannot attach live: true to TimeWindow.Latest.
run_negative "latest_window_live_true_c1" 'unknown_field: no `live` field on shell_state\.TimeWindow' "$SLICE_C1_DEPS" 'namespace probe

pub fn live_latest() -> shell_state.TimeWindow {
    shell_state.TimeWindow.Latest { preset: .H1, live: true }
}
'

# 75. Verify all three pure UI state packages declare caps: [].
assert_pure_package_caps "pkg/read_state"
assert_pure_package_caps "pkg/query_ast"
assert_pure_package_caps "pkg/shell_state"

# 76. Pure caps: [] refuses std.sys.Fs (I/O) capability.
run_negative "pure_caps_reject_fs_c1" 'service_wiring: cannot provide `std\.sys\.Fs`: package does not declare capability `\.Fs`' "$SLICE_C1_DEPS" 'namespace probe

pub fn main() needs { std.sys.Fs } {
    let _ = std.sys.Fs.exists("/tmp")
}
' "$PURE_ENTRY_MANIFEST"

# 77. Pure caps: [] refuses std.sys.Clock capability.
run_negative "pure_caps_reject_clock_c1" 'service_wiring: cannot provide `std\.sys\.Clock`: package does not declare capability `\.Clock`' "$SLICE_C1_DEPS" 'namespace probe

pub fn main() needs { std.sys.Clock } {
    let _ = std.sys.Clock.now()
}
' "$PURE_ENTRY_MANIFEST"

# 78. Pure caps: [] refuses std.sys.Net capability.
run_negative "pure_caps_reject_net_c1" 'service_wiring: cannot provide `std\.sys\.Net`: package does not declare capability `\.Net`' "$SLICE_C1_DEPS" 'namespace probe

pub fn main() needs { std.sys.Net } {
    let _ = std.sys.Net.tcp_connect("127.0.0.1:80")
}
' "$PURE_ENTRY_MANIFEST"

# 79. Pure caps: [] library package (no entry:) cannot provide std.sys.Host.
run_negative "pure_lib_reject_provide_host_c1" 'service_wiring: `std\.sys\.Host` is the whole machine, and only a program root grants it' "$SLICE_C1_DEPS" 'namespace probe

pub fn leak_host() -> bool {
    provide { std.sys.Host } {
        std.sys.Fs.exists("/tmp")
    }
}
' "$PURE_LIB_MANIFEST"
