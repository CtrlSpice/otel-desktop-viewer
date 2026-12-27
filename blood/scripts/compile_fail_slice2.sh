# Slice 2 compile-fail proofs (sourced by scripts/run_compile_fail_tests.sh)

SLICE2_DEPS='        Dep { name: "duckdb_sys", allow_ffi: true }
        Dep { name: "ids" }
        Dep { name: "redaction" }
        Dep { name: "variant" }
        Dep { name: "searchindex" }
        Dep { name: "store" }'

# Positive control: valid linear typestate pipeline OpenTx -> SignalWrittenTx -> IndexedTx -> commit
run_positive "slice2_control" "$SLICE2_DEPS" 'namespace probe

pub fn valid_tx_flow(s: store.Store, traces: redaction.RedactedTraces) -> store.IngestReport needs { duckdb_sys.DuckDb, std.sys.Random } fails { store.Error } {
    let tx0 = s.begin_ingest()?
    let tx1 = tx0.write_traces(traces)?
    let tx2 = tx1.write_search_index()?
    tx2.commit()?
}

pub fn valid_read_only() -> i64 needs { store.ReadStore } fails { store.Error } {
    store.ReadStore.schema_version()?
}
'

# 14. Committing SignalWrittenTx without calling write_search_index must fail type check.
run_negative "commit_without_indexing" "type_mismatch|IndexedTx|SignalWrittenTx|no trait impl" "$SLICE2_DEPS" 'namespace probe

pub fn skip_index(s: store.Store, traces: redaction.RedactedTraces) -> store.IngestReport needs { duckdb_sys.DuckDb, std.sys.Random } fails { store.Error } {
    let tx0 = s.begin_ingest()?
    let tx1 = tx0.write_traces(traces)?
    store.IndexedTx.commit(move tx1)?
}
'

# 15. Committing OpenTx directly without writing signal rows or indexing must fail type check.
run_negative "commit_open_tx" "type_mismatch|IndexedTx|OpenTx|no trait impl" "$SLICE2_DEPS" 'namespace probe

pub fn skip_write_and_index(s: store.Store) -> store.IngestReport needs { duckdb_sys.DuckDb } fails { store.Error } {
    let tx0 = s.begin_ingest()?
    store.IndexedTx.commit(move tx0)?
}
'

# 16. Indexing OpenTx before writing signal rows must fail type check.
run_negative "index_before_signal_write" "type_mismatch|SignalWrittenTx|OpenTx|no trait impl" "$SLICE2_DEPS" 'namespace probe

pub fn index_too_early(s: store.Store) -> store.IndexedTx needs { duckdb_sys.DuckDb } fails { store.Error } {
    let tx0 = s.begin_ingest()?
    store.SignalWrittenTx.write_search_index(move tx0)?
}
'

# 17. Dropping OpenTx without committing or rolling back must fail linearity.
run_negative "drop_open_tx" "linear_not_consumed|linear" "$SLICE2_DEPS" 'namespace probe

pub fn leak_open_tx(s: store.Store) needs { duckdb_sys.DuckDb } fails { store.Error } {
    let _tx0 = s.begin_ingest()?
}
'

# 18. Dropping SignalWrittenTx without indexing or rolling back must fail linearity.
run_negative "drop_written_tx" "linear_not_consumed|linear" "$SLICE2_DEPS" 'namespace probe

pub fn leak_written_tx(s: store.Store, traces: redaction.RedactedTraces) needs { duckdb_sys.DuckDb, std.sys.Random } fails { store.Error } {
    let tx0 = s.begin_ingest()?
    let _tx1 = tx0.write_traces(traces)?
}
'

# 19. Dropping IndexedTx without committing or rolling back must fail linearity.
run_negative "drop_indexed_tx" "linear_not_consumed|linear" "$SLICE2_DEPS" 'namespace probe

pub fn leak_indexed_tx(s: store.Store, traces: redaction.RedactedTraces) needs { duckdb_sys.DuckDb, std.sys.Random } fails { store.Error } {
    let tx0 = s.begin_ingest()?
    let tx1 = tx0.write_traces(traces)?
    let _tx2 = tx1.write_search_index()?
}
'

# 20. Double-committing IndexedTx must fail linear single-use check.
run_negative "double_commit_tx" "use_after_move|moved|linear" "$SLICE2_DEPS" 'namespace probe

pub fn double_commit(move tx2: store.IndexedTx) -> (store.IngestReport, store.IngestReport) needs { duckdb_sys.DuckDb } fails { store.Error } {
    let a = store.IndexedTx.commit(move tx2)?
    let b = store.IndexedTx.commit(move tx2)?
    (a, b)
}
'

# 21. Passing UnredactedTraces directly to IngestStore.ingest_traces must fail type check.
run_negative "ingest_unredacted_traces" "type_mismatch|RedactedTraces|UnredactedTraces" "$SLICE2_DEPS" 'namespace probe

pub fn bypass_ingest_redaction(move raw: redaction.UnredactedTraces) -> store.IngestReport needs { store.IngestStore } fails { store.Error } {
    store.IngestStore.ingest_traces(raw)?
}
'

# 22. Reading private db handle field on store.Store must fail privacy check.
run_negative "read_store_private_db" "sealed_field_read|privacy_violation|private" "$SLICE2_DEPS" 'namespace probe

pub fn escape_db(s: store.Store) -> duckdb_sys.Connection needs { duckdb_sys.DuckDb } fails { duckdb_sys.DbError } {
    duckdb_sys.Connection.connect(s.db)?
}
'

# 23. Forging IndexedTx directly to skip signal write and indexing must fail privacy check.
run_negative "forge_indexed_tx" "privacy_violation|private|sealed" "$SLICE2_DEPS" 'namespace probe

pub fn forge_tx(move conn: duckdb_sys.Connection) -> store.IndexedTx {
    store.IndexedTx {
        conn: conn
        accepted: 0u64
        rejected: 0u64
        timings: store.StageTimings {
            variant_encode_ns: 0u64
            signal_write_ns: 0u64
            search_plan_ns: 0u64
            search_write_ns: 0u64
            commit_ns: 0u64
        }
    }
}
'

# 24. Read-only handler needing only ReadStore cannot invoke IngestStore.ingest_traces.
run_negative "read_store_cannot_ingest" "missing_provider|service|IngestStore|needs" "$SLICE2_DEPS" 'namespace probe

pub fn read_handler_tries_write(traces: redaction.RedactedTraces) -> store.IngestReport needs { store.ReadStore } fails { store.Error } {
    store.IngestStore.ingest_traces(traces)?
}
'

# 25. ReadStore exposes no raw SQL escape hatch.
run_negative "read_store_no_raw_sql" "no member|not found|unknown|unresolved|query_u64" "$SLICE2_DEPS" 'namespace probe

pub fn raw_sql_via_read_store() -> Option<u64> needs { store.ReadStore } fails { store.Error } {
    store.ReadStore.query_u64("DELETE FROM spans")?
}
'
