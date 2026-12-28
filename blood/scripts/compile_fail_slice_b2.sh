# Slice B2 compile-fail proofs (sourced by scripts/run_compile_fail_tests.sh)

SLICE_B2_DEPS='        Dep { name: "ids" }
        Dep { name: "signals" }
        Dep { name: "metrics_math" }'

# Positive control: proves valid signals and metrics_math stage transitions compile cleanly.
run_positive "slice_b2_control" "$SLICE_B2_DEPS" 'namespace probe

pub fn valid_signals_and_metrics() -> Option<f64> fails { ids.InvalidSpanId, metrics_math.ExpHistogramError, metrics_math.MixedExplicitBounds } {
    let sid = ids.SpanId.from_u64(1u64)?
    let iv = signals.SpanInterval.new(ids.TimestampNs.from_u64(10u64), ids.TimestampNs.from_u64(20u64))
    let st = signals.SpanStatus.from_raw(1i32, "dropped")
    let _tree = signals.build_trace_tree([signals.SpanNodeInput {
        span_id: sid
        parent_span_id: .None
        interval: iv
        status: move st
    }])

    let _h = metrics_math.AlignedHistogram.from_single(metrics_math.RawHistogramPoint {
        timestamp: ids.TimestampNs.from_u64(100u64)
        start_time: ids.TimestampNs.zero()
        count: 1u64
        sum: .Some(1.0)
        explicit_bounds: [1.0, 2.0]
        bucket_counts: [1u64, 0u64, 0u64]
    })?

    let p0 = metrics_math.RawExpBuckets.new(
        .Cumulative, ids.TimestampNs.from_u64(100u64), ids.TimestampNs.zero(),
        2i32, 10u64, .Some(10.0), 0u64, 0.0, 0i32, [5u64, 5u64], 0i32, []
    )
    let p1 = metrics_math.RawExpBuckets.new(
        .Cumulative, ids.TimestampNs.from_u64(200u64), ids.TimestampNs.zero(),
        1i32, 30u64, .Some(30.0), 0u64, 0.0, 0i32, [30u64], 0i32, []
    )
    let aligned = metrics_math.align_cumulative_scales([p0, p1])?
    let deltas = metrics_math.diff_cumulative(move aligned)
    let merged = metrics_math.sum_time_bucket(deltas.view_of())?
    let folded = metrics_math.fold_zero_threshold(merged)
    folded.quantile(0.5)
}
'

# 37. Forging SpanInterval directly bypasses start <= end invariant and must fail privacy check.
run_negative "forge_span_interval" "privacy_violation|private|sealed" "$SLICE_B2_DEPS" 'namespace probe

pub fn forge_skewed() -> signals.SpanInterval {
    signals.SpanInterval {
        start: ids.TimestampNs.from_u64(200u64),
        end: ids.TimestampNs.from_u64(100u64),
        raw_end: ids.TimestampNs.from_u64(100u64),
        was_clamped: false,
    }
}
'

# 38. Forging TraceTree directly bypasses cycle-free reducer and must fail privacy check.
run_negative "forge_trace_tree" "privacy_violation|private|sealed" "$SLICE_B2_DEPS" 'namespace probe

pub fn forge_cyclic_tree() -> signals.TraceTree {
    signals.TraceTree {
        nodes: [],
        error_indices: [],
        trace_start: .None,
        trace_end: .None,
        salvaged_count: 0u64,
        cycle_cut_count: 0u64,
    }
}
'

# 39. Forging AlignedHistogram directly bypasses explicit_bounds alignment check and must fail privacy check.
run_negative "forge_aligned_histogram" "privacy_violation|private|sealed" "$SLICE_B2_DEPS" 'namespace probe

pub fn bypass_aligned_histogram() -> metrics_math.AlignedHistogram {
    metrics_math.AlignedHistogram {
        timestamp: ids.TimestampNs.zero(),
        start_time: ids.TimestampNs.zero(),
        count: metrics_math.Count128.zero(),
        sum: .None,
        explicit_bounds: [10.0, 5.0],
        bucket_counts: [],
        was_reset: false,
    }
}
'

# 40. Calling diff_cumulative_pair on unaligned RawExpBuckets (skipping scale alignment) must fail type check.
run_negative "diff_cumulative_pair_unaligned_raw" "type_mismatch|ScaleAlignedExpBuckets|RawExpBuckets" "$SLICE_B2_DEPS" 'namespace probe

pub fn skip_scale_alignment(a: metrics_math.RawExpBuckets, b: metrics_math.RawExpBuckets) -> metrics_math.DeltaExpBuckets {
    metrics_math.diff_cumulative_pair(move a, move b)
}
'

# 41. Calling diff_cumulative on raw Vec<RawExpBuckets> must fail type check.
run_negative "diff_cumulative_raw_series" "type_mismatch|ScaleAlignedExpSeries|RawExpBuckets" "$SLICE_B2_DEPS" 'namespace probe

pub fn skip_series_alignment(move raw: Vec<metrics_math.RawExpBuckets>) -> Vec<metrics_math.DeltaExpBuckets> {
    metrics_math.diff_cumulative(move raw)
}
'

# 42. Calling sum_time_bucket on undifferenced RawExpBuckets must fail type check.
run_negative "sum_time_bucket_raw_exp" "type_mismatch|DeltaExpBuckets|RawExpBuckets" "$SLICE_B2_DEPS" 'namespace probe

pub fn sum_undifferenced_raw(raw: [metrics_math.RawExpBuckets]) -> metrics_math.DeltaExpBuckets fails { metrics_math.ExpHistogramError } {
    metrics_math.sum_time_bucket(raw)
}
'

# 43. Calling sum_time_bucket on undifferenced ScaleAlignedExpBuckets must fail type check.
run_negative "sum_time_bucket_scale_aligned" "type_mismatch|DeltaExpBuckets|ScaleAlignedExpBuckets" "$SLICE_B2_DEPS" 'namespace probe

pub fn sum_undifferenced_aligned(aligned: [metrics_math.ScaleAlignedExpBuckets]) -> metrics_math.DeltaExpBuckets fails { metrics_math.ExpHistogramError } {
    metrics_math.sum_time_bucket(aligned)
}
'

# 44. Dropping linear ScaleAlignedExpSeries without calling diff_cumulative must fail linearity.
run_negative "drop_scale_aligned_series" "linear_not_consumed|linear" "$SLICE_B2_DEPS" 'namespace probe

pub fn leak_aligned(raw: [metrics_math.RawExpBuckets]) fails { metrics_math.ExpHistogramError } {
    let _aligned = metrics_math.align_cumulative_scales(raw)?
}
'

# 45. Double-consuming linear ScaleAlignedExpSeries must fail single-use linearity.
run_negative "double_diff_scale_aligned_series" "use_after_move|moved|linear" "$SLICE_B2_DEPS" 'namespace probe

pub fn double_diff(move aligned: metrics_math.ScaleAlignedExpSeries) -> (Vec<metrics_math.DeltaExpBuckets>, Vec<metrics_math.DeltaExpBuckets>) {
    let a = metrics_math.diff_cumulative(move aligned)
    let b = metrics_math.diff_cumulative(move aligned)
    (move a, move b)
}
'

# 46. Calling quantile directly on unfolded DeltaExpBuckets (skipping fold_zero_threshold) must fail type check.
run_negative "quantile_on_unfolded_delta_exp" "dot_call|no method|type_mismatch|ZeroFoldedExpBuckets|DeltaExpBuckets" "$SLICE_B2_DEPS" 'namespace probe

pub fn skip_zero_fold(d: metrics_math.DeltaExpBuckets) -> Option<f64> {
    d.quantile(0.5)
}
'

# 47. Forging ZeroFoldedExpBuckets directly bypasses zero-folding stage and must fail privacy check.
run_negative "forge_zero_folded_exp" "privacy_violation|private|sealed" "$SLICE_B2_DEPS" 'namespace probe

pub fn forge_folded() -> metrics_math.ZeroFoldedExpBuckets {
    metrics_math.ZeroFoldedExpBuckets {
        timestamp: ids.TimestampNs.zero(),
        start_time: ids.TimestampNs.zero(),
        scale: 0i32,
        count: metrics_math.Count128.zero(),
        sum: .None,
        zero_count: metrics_math.Count128.zero(),
        zero_threshold: 0.0,
        positive_offset: 0i64,
        positive_counts: [],
        negative_offset: 0i64,
        negative_counts: [],
        was_reset: false,
    }
}
'
