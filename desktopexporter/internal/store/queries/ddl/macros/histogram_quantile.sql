-- Compute an explicit-bound histogram quantile matching get_metric_view.sql:
-- walks buckets in order, finds the first non-empty bucket whose cumulative
-- count reaches q * total, and applies interp_linear (with extreme open
-- buckets clamped to bounds[1] / bounds[end] via hist_buckets).
create or replace macro histogram_quantile(q, bounds, counts) as (
    case
        when q is null or q < 0 or q > 1
          or bounds is null or counts is null
          or len(bounds) = 0
          or len(counts) != len(bounds) + 1
          or coalesce(list_bool_or(list_transform(range(1, len(bounds)), lambda i: bounds[i] > bounds[i + 1])), false)
          or list_min(list_transform(counts, lambda c: coalesce(c::double, 0.0))) < 0
        then null::double
        else list_transform(
            [list_transform(counts, lambda c: coalesce(c, 0)::hugeint)],
            lambda cnts: list_transform(
                [{
                    'buckets': hist_buckets(bounds, cnts),
                    'total': list_sum(cnts)::hugeint
                }],
                lambda h: case
                    when h.total is null or h.total <= 0 then null::double
                    else list_transform(
                        [list_filter(
                            list_transform(
                                range(1, len(h.buckets) + 1),
                                lambda i: {
                                    'lo': h.buckets[i].lo,
                                    'hi': h.buckets[i].hi,
                                    'cnt': h.buckets[i].cnt,
                                    'acc_prev': case when i = 1 then 0::hugeint else list_sum(list_transform(h.buckets[1:i - 1], lambda x: x.cnt))::hugeint end,
                                    'acc': list_sum(list_transform(h.buckets[1:i], lambda x: x.cnt))::hugeint
                                }
                            ),
                            lambda b: b.cnt > 0 and hugeint_to_double(b.acc) >= q::double * hugeint_to_double(h.total)
                        )[1]],
                        lambda picked: case
                            when picked is null then null::double
                            else interp_linear(picked.lo, picked.hi, picked.acc_prev, picked.cnt, q::double * hugeint_to_double(h.total))
                        end
                    )[1]
                end
            )[1]
        )[1]
    end
)
