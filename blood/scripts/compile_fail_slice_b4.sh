# Slice B4 compile-fail proofs (sourced by scripts/run_compile_fail_tests.sh)

SLICE_B4_MCP_DEPS='        Dep { name: "ids" }
        Dep { name: "signals" }
        Dep { name: "metrics_math" }
        Dep { name: "ingest" }
        Dep { name: "session", allow_ffi: true }
        Dep { name: "query", allow_ffi: true }
        Dep { name: "http", source: .Blood, caps: [.Clock, .Fs, .Net, .Process, .Random, .Scheduler] }
        Dep { name: "receiver_otlp_http", caps: [.Clock, .Fs, .Net, .Process, .Random, .Scheduler] }
        Dep { name: "mcp_server", allow_ffi: true, caps: [.Clock, .Fs, .Net, .Process, .Random, .Scheduler, .Stdio] }'

SLICE_B4_STORE_DEPS='        Dep { name: "duckdb_sys", allow_ffi: true }
        Dep { name: "store", allow_ffi: true }'

# Positive control: proves valid QueryEngine + mcp_server.dispatch_jsonrpc usage compiles cleanly.
run_positive "slice_b4_control" "$SLICE_B4_MCP_DEPS" 'namespace probe

pub fn valid_mcp_dispatch(
    state: std.sync.Shared<std.sync.Mutex<mcp_server.McpState>>
    body: str
) -> mcp_server.DispatchOutcome needs { query.Engine, std.sys.Random } {
    mcp_server.dispatch_jsonrpc(state, .None, false, body)
}
'

# 59. Calling mcp_server.dispatch_jsonrpc without declaring `needs { query.Engine }` must fail effect checking.
run_negative "mcp_dispatch_missing_query_engine_effect" "service_wiring.*query\.Engine" "$SLICE_B4_MCP_DEPS" 'namespace probe

pub fn bypass_query_engine_effect(
    state: std.sync.Shared<std.sync.Mutex<mcp_server.McpState>>
    body: str
) -> mcp_server.DispatchOutcome needs { std.sys.Random } {
    mcp_server.dispatch_jsonrpc(state, .None, false, body)
}
'

# 60. An MCP/CLI handler package without duckdb_sys cannot touch raw DuckDB directly.
run_negative "mcp_handler_cannot_touch_raw_duckdb" "undeclared_dep.*duckdb_sys" "$SLICE_B4_MCP_DEPS" 'namespace probe

pub fn raw_duckdb_from_mcp() -> u64 {
    let _db = duckdb_sys.Database.open_memory()
    0u64
}
'

# 61. Forging mcp_server.EpochFrameToken directly bypasses EpochCache fencing and must fail privacy check.
run_negative "forge_epoch_frame_token_b4" "privacy_violation|private|sealed" "$SLICE_B4_MCP_DEPS" 'namespace probe

pub fn forge_token() -> mcp_server.EpochFrameToken {
    mcp_server.EpochFrameToken { epoch_id: 99u64, commit_gen: 0u64, handle_id: "forged" }
}
'

# 62. Forging store.ReadHandle directly bypasses Store/ReadLease scoping and must fail privacy check.
run_negative "forge_store_read_handle_b4" "privacy_violation|private|sealed" "$SLICE_B4_STORE_DEPS" 'namespace probe

pub fn forge_read_handle(move conn: duckdb_sys.Connection) -> store.ReadHandle {
    store.ReadHandle { conn: move conn }
}
'

# 63. Dropping linear store.ReadHandle without calling ReadHandle.close must fail linearity check.
run_negative "drop_store_read_handle_b4" "linear_not_consumed|linear" "$SLICE_B4_STORE_DEPS" 'namespace probe

pub fn leak_read_handle(s: store.Store) needs { duckdb_sys.DuckDb } fails { store.Error } {
    let _h = s.open_read_handle()?
}
'

# 64. Calling write `exec` on read-only store.ReadHandle must fail (ReadHandle exposes zero write capability).
run_negative "read_handle_has_no_exec_b4" "dot_call|no method|exec" "$SLICE_B4_STORE_DEPS" 'namespace probe

pub fn write_via_read_handle(h: store.ReadHandle) needs { duckdb_sys.DuckDb } fails { duckdb_sys.DbError } {
    h.exec("delete from spans")?
}
'

# 65. Dropping linear session.LeasedReadHandle without calling close must fail linearity check.
run_negative "drop_leased_read_handle_b4" "linear_not_consumed|linear" "$SLICE_B4_MCP_DEPS" 'namespace probe

pub fn leak_leased_handle(move h: session.LeasedReadHandle) {
    let _x = move h
}
'

# 66. Forging session.LeasedReadHandle directly must fail privacy check.
SLICE_B4_LEASE_DEPS='        Dep { name: "duckdb_sys", allow_ffi: true }
        Dep { name: "store", allow_ffi: true }
        Dep { name: "session", allow_ffi: true }'

run_negative "forge_leased_read_handle_b4" "privacy_violation" "$SLICE_B4_LEASE_DEPS" 'namespace probe

pub fn forge_leased(move h: store.ReadHandle, move l: session.ReadLease) -> session.LeasedReadHandle {
    session.LeasedReadHandle { handle: move h, lease: move l }
}
'
