# Slice B3 compile-fail proofs (sourced by scripts/run_compile_fail_tests.sh)

SLICE_B3_DEPS='        Dep { name: "duckdb_sys", allow_ffi: true }
        Dep { name: "ids" }
        Dep { name: "redaction" }
        Dep { name: "ingest" }
        Dep { name: "store", allow_ffi: true }
        Dep { name: "session", allow_ffi: true }'

# Positive control: proves valid session.Epoch, CommitGen, EpochCache, UninspectedDb -> VerifiedV30Db -> Store,
# ReadLease, WriteLease, and session.Catalog effect usage compile cleanly.
run_positive "slice_b3_control" "$SLICE_B3_DEPS" 'namespace probe

pub fn valid_session_and_migration(
    path: str
    ddl_dir: str
) -> session.DatabaseList needs { duckdb_sys.DuckDb, std.sys.Fs, session.Catalog } fails { store.MigrationError, session.Error } {
    let verified = store.open_verified_v30(path, ddl_dir)?
    let coord = session.Coordinator.from_verified(move verified, session.CatalogMode.Pinned, "test.duckdb", ddl_dir)
    defer session.Coordinator.close(move coord)
    let lease = coord.acquire_read_lease()?
    let _ep = lease.epoch()
    let _gen = lease.commit_gen()
    let cache: session.EpochCache<u64> = session.EpochCache.new<u64>()
    let _ = cache.put(lease.epoch(), lease.commit_gen(), 42u64)
    session.ReadLease.release(move lease)
    let w = coord.acquire_write_lease()?
    session.WriteLease.abort(move w)
    session.Catalog.list_databases()?
}
'

# 48. Forging session.Epoch directly bypasses monotonic epoch generation and must fail privacy check.
run_negative "forge_session_epoch_b3" "privacy_violation|private|sealed" "$SLICE_B3_DEPS" 'namespace probe

pub fn forge_epoch() -> session.Epoch {
    session.Epoch { id: 0u64, db_name: "forged.duckdb" }
}
'

# 49. Forging session.CommitGen directly bypasses commit fencing and must fail privacy check.
run_negative "forge_commit_gen_b3" "privacy_violation|private|sealed" "$SLICE_B3_DEPS" 'namespace probe

pub fn forge_gen() -> session.CommitGen {
    session.CommitGen { gen: 99u64 }
}
'

# 50. Forging store.VerifiedV30Db directly bypasses schema inspection and v27..30 migration and must fail privacy check.
run_negative "forge_verified_v30_db" "privacy_violation|private|sealed" "$SLICE_B3_DEPS" 'namespace probe

pub fn forge_verified(move db: duckdb_sys.Database) -> store.VerifiedV30Db {
    store.VerifiedV30Db { db: move db, path: "fake.duckdb", upgraded_from: 30i64 }
}
'

# 51. Passing UninspectedDb directly to VerifiedV30Db.into_store skips schema verification and must fail type check.
run_negative "uninspected_db_into_store" "type_mismatch|VerifiedV30Db|UninspectedDb" "$SLICE_B3_DEPS" 'namespace probe

pub fn skip_inspect(move u: store.UninspectedDb) -> store.Store {
    store.VerifiedV30Db.into_store(move u)
}
'

# 52. Passing UpgradePendingDb directly to VerifiedV30Db.into_store skips v27..30 migration and must fail type check.
run_negative "upgrade_pending_into_store" "type_mismatch|VerifiedV30Db|UpgradePendingDb" "$SLICE_B3_DEPS" 'namespace probe

pub fn skip_upgrade(move u: store.UpgradePendingDb) -> store.Store {
    store.VerifiedV30Db.into_store(move u)
}
'

# 53. Dropping linear UninspectedDb without inspecting or closing must fail linearity.
run_negative "drop_uninspected_db" "linear_not_consumed|linear" "$SLICE_B3_DEPS" 'namespace probe

pub fn leak_uninspected() needs { duckdb_sys.DuckDb } fails { store.Error } {
    let _u = store.UninspectedDb.open_memory()?
}
'

# 54. Dropping linear VerifiedV30Db without consuming via into_store or close must fail linearity.
run_negative "drop_verified_v30_db" "linear_not_consumed|linear" "$SLICE_B3_DEPS" 'namespace probe

pub fn leak_verified(move v: store.VerifiedV30Db) {
    let _x = move v
}
'

# 55. Double-consuming linear VerifiedV30Db must fail single-use linearity.
run_negative "double_consume_verified_v30_db" "use_after_move|moved|linear" "$SLICE_B3_DEPS" 'namespace probe

pub fn double_consume(move v: store.VerifiedV30Db) -> (store.Store, store.Store) {
    let a = store.VerifiedV30Db.into_store(move v)
    let b = store.VerifiedV30Db.into_store(move v)
    (move a, move b)
}
'

# 56. Dropping linear ReadLease without calling ReadLease.release must fail linearity.
run_negative "drop_read_lease" "linear_not_consumed|linear" "$SLICE_B3_DEPS" 'namespace probe

pub fn leak_read_lease(coord: session.Coordinator) fails { session.Error } {
    let _l = coord.acquire_read_lease()?
}
'

# 57. Double-releasing linear ReadLease must fail single-use linearity.
run_negative "double_release_read_lease" "use_after_move|moved|linear" "$SLICE_B3_DEPS" 'namespace probe

pub fn double_release(move l: session.ReadLease) needs { duckdb_sys.DuckDb } {
    session.ReadLease.release(move l)
    session.ReadLease.release(move l)
}
'

# 58. Dropping linear WriteLease without committing or aborting must fail linearity.
run_negative "drop_write_lease" "linear_not_consumed|linear" "$SLICE_B3_DEPS" 'namespace probe

pub fn leak_write_lease(coord: session.Coordinator) fails { session.Error } {
    let _w = coord.acquire_write_lease()?
}
'

# 59. Calling session.Catalog.open_database without declaring needs { session.Catalog } must fail effect check.
run_negative "session_catalog_missing_effect" "missing_provider|service|Catalog|needs" "$SLICE_B3_DEPS" 'namespace probe

pub fn switch_without_capability(name: str) -> session.DatabaseList fails { session.Error } {
    session.Catalog.open_database(name)?
}
'
