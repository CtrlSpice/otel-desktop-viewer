# Slice 5 compile-fail proofs (sourced by scripts/run_compile_fail_tests.sh)

SLICE5_DEPS='        Dep { name: "duckdb_sys", allow_ffi: true }
        Dep { name: "ids" }
        Dep { name: "redaction" }
        Dep { name: "searchindex" }
        Dep { name: "ingest" }
        Dep { name: "store", allow_ffi: true }
        Dep { name: "coalescer", allow_ffi: true }'

# Positive control: valid QueueConfig, PendingReply, ItemPermit, Channel<WriteJob>, WriterSession, and TelemetrySink.
run_positive "slice5_control" "$SLICE5_DEPS" 'namespace probe

pub fn valid_queue_and_permit() -> coalescer.QueueConfig fails { coalescer.ConfigError, store.Error } {
    let cfg = coalescer.QueueConfig.new(100u64, 50u64, 1_048_576u64, 524_288u64, 1000u64)?
    let pool = coalescer.PermitPool.new(100u64, 1_048_576u64)
    defer coalescer.PermitPool.close(move pool)
    let permit = pool.acquire(5u64, 512u64, 100u64)?
    coalescer.ItemPermit.release(move permit)
    cfg
}

pub fn valid_reply_and_channel(
    move batch: store.SignalBatch
    drop_job: |move coalescer.WriteJob| -> () from { drop_job }
) {
    let pool = coalescer.PermitPool.new(100u64, 1_048_576u64)
    let permit_res = try { pool.acquire(1u64, 256u64, 0u64)? }
    let (reply, reply_ch) = coalescer.PendingReply.new_pair()
    match permit_res {
        .Ok(permit) => {
            let ch = std.sync.Channel.new<coalescer.WriteJob>(4u64)
            let job = coalescer.WriteJob.new(move batch, 1u64, 256u64, move permit, move reply)
            match ch.try_send(move job) {
                .Ok(_) => {}
                .Err(.Full { item }) => drop_job(move item)
                .Err(.Closed { item }) => drop_job(move item)
            }
            std.sync.Channel.close_drain(move ch, drop_job)
        }
        .Err(_) => {
            coalescer.PendingReply.resolve(move reply, .Err(store.Error { message: "no permit" }))
        }
    }
    std.sync.Channel.release(move reply_ch)
    coalescer.PermitPool.close(move pool)
}

pub fn valid_writer_session(
    move sess: store.WriterSession
    batches: [store.SignalBatch]
) -> store.WriterSession needs { duckdb_sys.DuckDb, std.sys.Random } {
    let tx0 = match store.WriterSession.begin_tx(move sess) {
        .Ok(t) => t
        .Err((s_back, _)) => return move s_back
    }
    let tx1 = match store.SessionOpenTx.write_mixed_batch(move tx0, batches) {
        .Ok(t) => t
        .Err((s_back, _)) => return move s_back
    }
    let tx2 = match store.SessionWrittenTx.write_search_index(move tx1) {
        .Ok(t) => t
        .Err((s_back, _)) => return move s_back
    }
    match store.SessionIndexedTx.commit_batch(move tx2) {
        .Ok((s_back, _)) => move s_back
        .Err((s_back, _)) => move s_back
    }
}

pub fn valid_sink_submit(move raw: redaction.UnredactedTraces) -> ingest.SubmitReport needs { ingest.TelemetrySink } fails { ingest.SinkError } {
    ingest.TelemetrySink.submit_traces(move raw)?
}

pub fn valid_step_a_opaque_handles() -> (redaction.IngestBudget, ingest.SessionEpoch, searchindex.PathId) fails { redaction.BudgetConfigError } {
    let budget = redaction.IngestBudget.new(1000u64, 5000u64, 16u64, 256u64, 512u64)?
    let epoch = ingest.SessionEpoch.initial().next()
    let arena = searchindex.PathArena.new()
    let pid = arena.root_str("attributes")
    (budget, epoch, pid)
}
'

# 26. Forging QueueConfig directly bypasses validation and must fail privacy check.
run_negative "forge_queue_config" "privacy_violation|private|sealed" "$SLICE5_DEPS" 'namespace probe

pub fn forge_cfg() -> coalescer.QueueConfig {
    coalescer.QueueConfig {
        max_queued_items: 0,
        max_batch_items: 0,
        max_queued_bytes: 0,
        max_batch_bytes: 0,
        admit_timeout_ms: 0,
    }
}
'

# 27. Dropping PendingReply without calling resolve must fail linearity.
run_negative "drop_pending_reply" "linear_not_consumed|linear" "$SLICE5_DEPS" 'namespace probe

pub fn leak_reply() {
    let (reply, ch) = coalescer.PendingReply.new_pair()
    std.sync.Channel.release(move ch)
    let _r = move reply
}
'

# 28. Resolving PendingReply twice must fail single-use linearity.
run_negative "double_resolve_pending_reply" "use_after_move|moved|linear" "$SLICE5_DEPS" 'namespace probe

pub fn double_resolve(move reply: coalescer.PendingReply) {
    coalescer.PendingReply.resolve(move reply, .Err(store.Error { message: "a" }))
    coalescer.PendingReply.resolve(move reply, .Err(store.Error { message: "b" }))
}
'

# 29. Dropping ItemPermit without calling release must fail linearity.
run_negative "drop_item_permit" "linear_not_consumed|linear" "$SLICE5_DEPS" 'namespace probe

pub fn leak_permit(move permit: coalescer.ItemPermit) {
    let _p = move permit
}
'

# 30. Calling Channel.release on Channel<WriteJob> must fail because WriteJob is linear (not Discard).
run_negative "channel_release_write_job" "type_argument|Discard|linear" "$SLICE5_DEPS" 'namespace probe

pub fn leak_jobs(move ch: std.sync.Channel<coalescer.WriteJob>) {
    std.sync.Channel.release(move ch)
}
'

# 31. Dropping WriterSession without closing must fail linearity.
run_negative "drop_writer_session" "linear_not_consumed|linear" "$SLICE5_DEPS" 'namespace probe

pub fn leak_session(move sess: store.WriterSession) {
    let _s = move sess
}
'

# 32. Calling WriterSession.begin_tx twice on the same WriterSession must fail single-use linearity.
run_negative "double_begin_writer_session" "use_after_move" "$SLICE5_DEPS" 'namespace probe

pub fn double_begin(
    move sess: store.WriterSession
) -> (
    Result<store.SessionOpenTx, (store.WriterSession, store.Error)>,
    Result<store.SessionOpenTx, (store.WriterSession, store.Error)>,
) needs { duckdb_sys.DuckDb } {
    let a = store.WriterSession.begin_tx(move sess)
    let b = store.WriterSession.begin_tx(move sess)
    (move a, move b)
}
'

# 33. TelemetrySink.submit_traces rejects RedactedTraces so callers cannot bypass policy/sink boundary.
run_negative "sink_rejects_redacted_bypass" "type_mismatch|UnredactedTraces|RedactedTraces" "$SLICE5_DEPS" 'namespace probe

pub fn bypass_sink_type(move red: redaction.RedactedTraces) -> ingest.SubmitReport needs { ingest.TelemetrySink } fails { ingest.SinkError } {
    ingest.TelemetrySink.submit_traces(move red)?
}
'

# 34. Forging IngestBudget directly bypasses budget validation and must fail privacy check.
run_negative "forge_ingest_budget" "privacy_violation|private|sealed" "$SLICE5_DEPS" 'namespace probe

pub fn forge_budget() -> redaction.IngestBudget {
    redaction.IngestBudget {
        max_items: 0,
        max_nodes: 0,
        max_depth: 0,
        max_buckets: 0,
        max_tokens_per_owner: 0,
    }
}
'

# 35. Forging SessionEpoch directly bypasses monotonic epoch generation and must fail privacy check.
run_negative "forge_session_epoch" "privacy_violation|private|sealed" "$SLICE5_DEPS" 'namespace probe

pub fn forge_epoch() -> ingest.SessionEpoch {
    ingest.SessionEpoch { id: 0u64 }
}
'

# 36. Forging PathId directly bypasses PathArena interning and must fail privacy check.
run_negative "forge_path_id" "privacy_violation|private|sealed" "$SLICE5_DEPS" 'namespace probe

pub fn forge_path_id() -> searchindex.PathId {
    searchindex.PathId { idx: 0u32 }
}
'
