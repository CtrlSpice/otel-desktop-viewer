
		with selected_metric as (
			select s.*, s.resource.schema_url as resource_schema_url,
				s.scope.schema_url as scope_schema_url
			from metrics s
			where s.id = {{bind "metric_id"}}::uuid
		),
		-- Attach parent Metric descriptor fields to datapoints.
		filtered_dps as (
			select d.*,
				-- Per-instant zone offset, falling back to the fixed caller offset.
				coalesce(tz_offset_ns_at(d.timestamp, {{bind "tz_name"}}::varchar),
				         {{bind "tz_offset_ns"}}::bigint) as tz_shift,
				s.metric_type as metric_type,
				s.aggregation_temporality as aggregation_temporality,
				s.is_monotonic as is_monotonic
			from metric_points_for({{bind "metric_id"}}::uuid,
				list_extract({{bind "time_start"}}::ubigint[], 1),
				list_extract({{bind "time_end"}}::ubigint[], 1)) d,
				selected_metric s
			where d.metric_id = {{bind "metric_id"}}::uuid
			  {{if .HasStart}}and d.timestamp >= list_extract({{bind "time_start"}}::ubigint[], 1){{end}}
			  {{if .HasEnd}}and d.timestamp <= list_extract({{bind "time_end"}}::ubigint[], 1){{end}}
			  -- Filter before reduction. NULL means no filter; [] means no series.
			  and ({{bind "series_ids"}}::varchar[] is null
			       or list_contains({{bind "series_ids"}}::varchar[], d.series_id::varchar))
		),
		-- Rank exemplars from both value extremes. Non-finite and absent values
		-- sort last. DOUBLE orders mixed numeric values; HUGEINT distinguishes
		-- adjacent int64 values that DOUBLE cannot represent separately.
		exemplars_valued as materialized (
			select e.*,
				case
					when e.int_value is not null then struct_pack(
						approx := e.int_value::double,
						exact_int := e.int_value::hugeint
					)
					when isfinite(e.double_value) then struct_pack(
						approx := e.double_value,
						exact_int := try_cast(e.double_value as hugeint)
					)
				end as value_order
			from exemplars e
			where e.metric_id = {{bind "metric_id"}}::uuid
			  and e.metric_datapoint_id in (select id from filtered_dps where exemplar_count > 0)
		),
		-- Precompute per-datapoint counts, extents, and dual-extreme top-5 IDs
		-- in one hash aggregate without stacked window sorts.
		exemplars_dp_top as materialized (
			select e.metric_datapoint_id,
				count(*) as exemplar_count,
				min(e.value_order) as low,
				max(e.value_order) as high,
				case when count(*) > 5 then
					list(e.id order by e.value_order asc nulls last, e.id)[1:5]
				end as asc_ids,
				case when count(*) > 5 then
					list(e.id order by e.value_order desc nulls last, e.id)[1:5]
				end as desc_ids
			from exemplars_valued e
			group by e.metric_datapoint_id
		),
		exemplars_dp_kept as (
			select metric_datapoint_id, exemplar_count,
				case when exemplar_count > 5 then
					list_transform(
						list_sort(
							list_transform(
								list_distinct(list_concat(asc_ids, desc_ids)),
								lambda eid: struct_pack(
									from_end := least(
										coalesce(list_position(asc_ids, eid), 99),
										coalesce(list_position(desc_ids, eid), 99)
									),
									id := eid
								)
							)
						)[1:5],
						lambda x: x.id
					)
				end as kept_ids
			from exemplars_dp_top
		),

		selected_metric_json as materialized (
			{{if arrow}}select s.*, s.metadata as metadata_json,
				{{template "resource" "s.resource"}} as resource_json,
				{{template "scope" "s.scope"}} as scope_json
			{{else}}select s.*, attribute_document(s.metadata) as metadata_json,
				json_object('attributes', attribute_document(s.resource.attributes),
					'droppedAttributesCount', s.resource.dropped_attributes_count) as resource_json,
				json_object('name', s.scope.name, 'version', s.scope.version,
					'attributes', attribute_document(s.scope.attributes),
					'droppedAttributesCount', s.scope.dropped_attributes_count) as scope_json{{end}}
			from selected_metric s
		),
		exemplars_agg as (
			-- (timestamp, id) gives total order; json_group_array rejects ORDER BY.
			select e.metric_datapoint_id,
				-- Retain at most five exemplars per datapoint.
				{{if arrow}}list({{template "exemplar"}} order by e.timestamp, e.id){{else}}to_json(list(exemplar_json(e, attribute_document(e.attributes)) order by e.timestamp, e.id)){{end}} as exemplars,
				-- Count before capping so the wire reports withheld exemplars.
				any_value(k.exemplar_count) as exemplar_count
			from exemplars_valued e
			join exemplars_dp_kept k on k.metric_datapoint_id = e.metric_datapoint_id
			where k.exemplar_count <= 5 or list_contains(k.kept_ids, e.id)
			group by e.metric_datapoint_id
		),
		-- M4 retains each bucket's earliest, latest, minimum, and maximum scalar
		-- datapoints. NULL target_buckets disables reduction. The inclusive span
		-- adds 1ns so one datapoint still occupies a non-zero window.
		data_extent as (
			select min(timestamp) as min_ts, max(timestamp) as max_ts
			from filtered_dps
		),
		effective_window as (
			select coalesce(list_extract({{bind "time_start"}}::ubigint[], 1), e.min_ts) as start_ns,
				coalesce(list_extract({{bind "time_end"}}::ubigint[], 1), e.max_ts) as end_ns
			from data_extent e
		),
		reduction_span as (
			select case
				when start_ns is not null and end_ns is not null then least(
					end_ns::hugeint - start_ns::hugeint + 1,
					9223372036854775807::hugeint)::bigint
			end as span_ns
			from effective_window
		),
		reduction as (
			select case
				-- Gauge and Sum elect scalar points; histograms merge counts.
				when s.metric_type in ('Gauge', 'Sum')
					then bucket_width_ns(rs.span_ns, {{bind "target_buckets"}}::bigint)
				-- Delta histograms add activity; Cumulative histograms difference
				-- consecutive running totals before adding.
				when s.metric_type in ('Histogram', 'ExponentialHistogram')
				     and s.aggregation_temporality in (1, 2)
					then bucket_width_ns(rs.span_ns, {{bind "target_buckets"}}::bigint)
			end as width_ns
			-- Keep lambda arguments relational; DuckDB rejects subqueries in lambdas.
			from selected_metric s, reduction_span rs
		),

		-- Histogram merge and scalar election share bucket boundaries.
		reduction_kind as (
			select case
				when (select width_ns from reduction) is null then 'none'
				when s.metric_type in ('Histogram', 'ExponentialHistogram') then 'merge'
				else 'elect'
			end as kind
			from selected_metric s
		),

		-- Shift to local time, floor on the absolute grid, then shift to UTC.
		-- floor_div handles negative pre-epoch timestamps correctly.
		bucketed_dps as (
			select d.*,
				case
					-- A one-bucket summary covers the whole window rather than one
					-- absolute ladder interval.
					when {{bind "target_buckets"}}::bigint = 1
						then coalesce((select min_ts from data_extent), d.timestamp)
					else
						bucket_start_utc(
							floor_div(d.timestamp::hugeint + d.tz_shift::hugeint,
							          (select width_ns from reduction))
								::hugeint * (select width_ns from reduction)::hugeint,
							{{bind "tz_name"}}::varchar,
							{{bind "tz_offset_ns"}}::bigint)
				end as bucket_start
			from filtered_dps d
			where (select width_ns from reduction) is not null
		),

{{- if not .NoScalarPools}}
		-- Difference cumulative values before reduction. The first reading has no
		-- interval; after a reset, the current value is the interval activity.
		-- Non-finite doubles remain in the datapoint response but not arithmetic.
		scalar_sequence as (
			select d.series_id, d.id, d.timestamp, d.tz_shift,
				d.metric_type, d.aggregation_temporality, d.is_monotonic,
				d.double_value, d.int_value,
				coalesce(d.double_value, d.int_value) as value,
				case
					when d.int_value is not null then d.int_value::hugeint
					when trunc(d.double_value) = d.double_value
						then try_cast(d.double_value as hugeint)
				end as exact_integer
			from filtered_dps d
			where d.metric_type in ('Gauge', 'Sum')
			  -- Empty arms break intervals; non-finite doubles skip arithmetic.
			  and (d.int_value is not null or d.double_value is null
			       or isfinite(d.double_value))
		),
		-- Views and sparklines use numeric observations only.
		scalar_dps as (
			select * from scalar_sequence
			where int_value is not null or double_value is not null
		),
		scalar_lagged as (
			select s.*,
				lag(s.id) over (
					partition by s.series_id order by s.timestamp, s.id
				) as prev_id,
				lag(s.double_value) over (
					partition by s.series_id order by s.timestamp, s.id
				) as prev_double_value,
				lag(s.int_value) over (
					partition by s.series_id order by s.timestamp, s.id
				) as prev_int_value,
				lag(s.exact_integer) over (
					partition by s.series_id order by s.timestamp, s.id
				) as prev_exact_integer
			from scalar_sequence s
		),
		scalar_compared as (
			select l.*,
				case when exact_integer is not null and prev_exact_integer is not null then case
					when prev_exact_integer < 0 then
						exact_integer <= 170141183460469231731687303715884105727::hugeint
							+ prev_exact_integer
					when prev_exact_integer > 0 then
						exact_integer >= (-170141183460469231731687303715884105727::hugeint - 1)
							+ prev_exact_integer
					else true
				end
				end as exact_difference_fits,
				case
					when (int_value is null and double_value is null)
					  or (prev_int_value is null and prev_double_value is null) then null
					when metric_type = 'Sum' and aggregation_temporality = 2 and is_monotonic then case
					when int_value is not null and prev_int_value is not null
						then int_value < prev_int_value
					when double_value is not null and prev_double_value is not null
						then double_value < prev_double_value
					when int_value is not null then case
						when prev_double_value >= 9223372036854775808.0 then true
						when prev_double_value <= -9223372036854775808.0 then false
						else int_value::hugeint < ceil(prev_double_value)::hugeint
					end
					else case
						when double_value < -9223372036854775808.0 then true
						when double_value >= 9223372036854775808.0 then false
						else floor(double_value)::hugeint < prev_int_value::hugeint
					end
					end
					else false
				end as is_reset
			from scalar_lagged l
			where prev_id is not null
		),
		-- Join deltas by datapoint ID because OTLP permits duplicate timestamps.
		scalar_deltas as (
			select series_id,
				id,
				timestamp,
				case
					when exact_integer is not null and prev_exact_integer is not null
					 and (int_value is not null or prev_int_value is not null)
					 and (is_reset or exact_difference_fits)
						then case when is_reset then exact_integer
						          else exact_integer - prev_exact_integer end
					when exact_integer is not null and is_reset
					 and (int_value is not null or prev_int_value is not null)
						then exact_integer
				end as delta_int,
				case
					when exact_integer is not null and prev_exact_integer is not null
					 and (int_value is not null or prev_int_value is not null)
					 and (is_reset or exact_difference_fits) then null
					when exact_integer is not null and is_reset
					 and (int_value is not null or prev_int_value is not null) then null
					when is_reset then coalesce(double_value, int_value::double)
					else coalesce(double_value, int_value::double)
						- coalesce(prev_double_value, prev_int_value::double)
				end as delta_double,
				is_reset
			from scalar_compared
		),

		-- Use a shared absolute grid no finer than the Metric's median reporting
		-- cadence. Per-series medians ignore outages; the median across series
		-- prevents one series setting the grid. Legend changes do not alter it.
		series_gaps as (
			select d.series_id,
				d.timestamp::hugeint - lag(d.timestamp) over (
					partition by d.series_id order by d.timestamp, d.id
				)::hugeint as gap_ns
			from scalar_dps d
		),
		series_cadence as (
			select median(gap_ns) as cadence_ns
			from (
				select series_id, median(gap_ns) as gap_ns
				from series_gaps
				where gap_ns is not null and gap_ns > 0
				group by series_id
			)
		),
		-- Keep bucket_width_ns arguments relational; DuckDB rejects subqueries
		-- in lambda expressions.
		scalar_view_grid as (
			-- Cap bucket count by reporting intervals, then select a ladder rung.
			-- A one-bucket summary covers the whole inclusive window span.
			-- A requested count of 0 must still produce NULL width.
			select case
				when {{bind "view_buckets"}}::bigint = 1 then
					case
						when rs.span_ns is not null and rs.span_ns > 1 then rs.span_ns
						else bucket_width_ns(rs.span_ns, 1::bigint)
					end
				else bucket_width_ns(rs.span_ns,
					case when c.cadence_ns is null or c.cadence_ns <= 0
						then {{bind "view_buckets"}}::bigint
						else least({{bind "view_buckets"}}::bigint,
						           greatest(1, (rs.span_ns // c.cadence_ns)::bigint))
					end)
			end as width_ns
			from reduction_span rs, series_cadence c
		),
		scalar_view_bucketed as (
			select d.series_id, d.timestamp, d.id,
				case
					when {{bind "view_buckets"}}::bigint = 1
						then coalesce((select min_ts from data_extent), d.timestamp)::hugeint
					else floor_div(d.timestamp::hugeint + d.tz_shift::hugeint,
					               (select width_ns from scalar_view_grid))
						::hugeint * (select width_ns from scalar_view_grid)::hugeint
				end as bucket_local,
				case
					when {{bind "view_buckets"}}::bigint = 1
						then coalesce((select min_ts from data_extent), d.timestamp)::hugeint
					else bucket_start_utc(
						floor_div(d.timestamp::hugeint + d.tz_shift::hugeint,
						          (select width_ns from scalar_view_grid))
							::hugeint * (select width_ns from scalar_view_grid)::hugeint,
						{{bind "tz_name"}}::varchar,
						{{bind "tz_offset_ns"}}::bigint)
				end as bucket_start,
				d.value,
				coalesce(sd.delta_double, hugeint_to_double(sd.delta_int)) as delta,
				sd.is_reset
			from scalar_dps d
			left join scalar_deltas sd
				on sd.id = d.id
		),
		-- Trim leading and trailing empty buckets per series on the local grid.
		scalar_view_extent as (
			select series_id,
				min(bucket_local) as first_bucket,
				max(bucket_local) as last_bucket
			from scalar_view_bucketed
			group by series_id
		),
		-- Preserve interior gaps. Step in local time, convert each bucket to UTC,
		-- and deduplicate skipped DST instants that map to one bucket.
		scalar_view_spine as (
			select e.series_id, e.first_bucket as bucket_start
			from scalar_view_extent e
			where {{bind "view_buckets"}}::bigint = 1
			union all
			select distinct series_id, bucket_start
			from (
				select e.series_id,
					bucket_start_utc(
						e.first_bucket + unnest(range(
							((e.last_bucket - e.first_bucket) // g.width_ns)::bigint + 1
						))::hugeint * g.width_ns::hugeint,
						{{bind "tz_name"}}::varchar,
						{{bind "tz_offset_ns"}}::bigint) as bucket_start
				from scalar_view_extent e, scalar_view_grid g
				where coalesce({{bind "view_buckets"}}::bigint, 0) <> 1
			)
		),
		-- One row per (series, bucket). Empty Sum/Rate buckets draw zero; Average
		-- remains NULL. Only Rate uses cumulative differences.
		scalar_view_agg as (
			select sp.series_id,
				sp.bucket_start,
				count(b.series_id) as sample_count,
				-- Order additions, not just output rows. IDs resolve timestamp ties.
				sum(b.value order by b.timestamp, b.id) as value_sum,
				avg(b.value order by b.timestamp, b.id) as value_avg,
				case
					when (select metric_type = 'Sum' and aggregation_temporality = 1 from selected_metric)
						then sum(b.value order by b.timestamp, b.id)
					when (select metric_type = 'Sum' and aggregation_temporality = 2 from selected_metric)
						then sum(b.delta order by b.timestamp, b.id)
				end as increase,
				case
					when (select span_ns is null or span_ns <= 1 from reduction_span)
						then null
					when (select metric_type = 'Sum' and aggregation_temporality = 1 from selected_metric)
						then sum(b.value order by b.timestamp, b.id) / ((select width_ns from scalar_view_grid) / 1e9)
					when (select metric_type = 'Sum' and aggregation_temporality = 2 from selected_metric)
						then sum(b.delta order by b.timestamp, b.id) / ((select width_ns from scalar_view_grid) / 1e9)
					when (select metric_type <> 'Sum' from selected_metric)
						then sum(b.delta order by b.timestamp, b.id) / ((select width_ns from scalar_view_grid) / 1e9)
				end as rate,
				-- Mark any cumulative-counter reset within the bucket.
				coalesce(bool_or(b.is_reset), false) as has_reset
			from scalar_view_spine sp
			left join scalar_view_bucketed b
				on b.series_id = sp.series_id
			   and b.bucket_start = sp.bucket_start
			group by sp.series_id, sp.bucket_start
		),
		-- Empty buckets draw zero; a first sampled bucket without rate is omitted.
		scalar_view_drawn as (
			select series_id, bucket_start,
				case when sample_count = 0 then 0 else rate end as drawn_rate
			from scalar_view_agg
			where sample_count = 0 or rate is not null
		),
		-- Incoming segment slope = delta rate / elapsed seconds.
		scalar_view_slope as (
			select series_id, bucket_start,
				(drawn_rate - lag(drawn_rate) over w)
					/ (hugeint_to_double(bucket_start - lag(bucket_start) over w) / 1e9) as slope
			from scalar_view_drawn
			window w as (partition by series_id order by bucket_start)
		),
		-- Rate stats include drawn gap zeros.
		scalar_rate_stats as (
			select series_id,
				{{if arrow}}struct_pack(min := min(drawn_rate), max := max(drawn_rate), avg := avg(drawn_rate order by bucket_start)){{else}}json_object('min', double_wire_json(min(drawn_rate)),
				            'max', double_wire_json(max(drawn_rate)),
				            'avg', double_wire_json(avg(drawn_rate order by bucket_start))){{end}} as rate_stats
			from scalar_view_drawn
			group by series_id
		),
		scalar_views_agg as (
			select a.series_id,
				{{if arrow}}list({{template "scalarBucket"}} order by a.bucket_start){{else}}to_json(list(json_object(
					'bucketStart', a.bucket_start::varchar,
					'sampleCount', a.sample_count,
					'sum', double_wire_json(a.value_sum),
					'avg', double_wire_json(a.value_avg),
					'increase', double_wire_json(a.increase),
					'rate', double_wire_json(a.rate),
					'slope', double_wire_json(sl.slope),
					'hasReset', a.has_reset
				) order by a.bucket_start)){{end}} as views
			from scalar_view_agg a
			left join scalar_view_slope sl
				on sl.series_id = a.series_id and sl.bucket_start = a.bucket_start
			group by a.series_id
		),

		-- Fold all-series and selected-series pools on the per-series grid.
		-- Sum adds values, Average weights every sample, and Rate adds rates.
		scalar_pool_rows as (
			select 'all' as pool, a.* from scalar_view_agg a
			union all by name
			select 'selected' as pool, a.*
			from scalar_view_agg a
			where {{bind "selected_series_ids"}}::varchar[] is not null
			  and list_contains({{bind "selected_series_ids"}}::varchar[], a.series_id::varchar)
		),
		-- Inherit per-series spines so interior gaps remain and absent pool extents
		-- do not become invented zero observations.
		scalar_pool_agg as (
			select pool,
				bucket_start,
				sum(sample_count) as sample_count,
				sum(value_sum order by series_id) as value_sum,
				sum(value_sum order by series_id) / hugeint_to_double(nullif(sum(sample_count), 0)) as value_avg,
				sum(increase order by series_id) as increase,
				sum(rate order by series_id) as rate,
				coalesce(bool_or(has_reset), false) as has_reset
			from scalar_pool_rows
			group by pool, bucket_start
		),
		-- Match the per-series bucket shape.
		scalar_pool_drawn as (
			select pool, bucket_start,
				case when sample_count = 0 then 0 else rate end as drawn_rate
			from scalar_pool_agg
			where sample_count = 0 or rate is not null
		),
		scalar_pool_slope as (
			select pool, bucket_start,
				(drawn_rate - lag(drawn_rate) over w)
					/ (hugeint_to_double(bucket_start - lag(bucket_start) over w) / 1e9) as slope
			from scalar_pool_drawn
			window w as (partition by pool order by bucket_start)
		),
		scalar_pools_json as (
			select
				{{if arrow}}coalesce(list({{template "scalarBucket"}} order by a.bucket_start) filter (where a.pool = 'selected'), []) as selected,
				coalesce(list({{template "scalarBucket"}} order by a.bucket_start) filter (where a.pool = 'all'), []) as all_series{{else}}coalesce(to_json(list(json_object(
					'bucketStart', a.bucket_start::varchar,
					'sampleCount', a.sample_count,
					'sum', double_wire_json(a.value_sum),
					'avg', double_wire_json(a.value_avg),
					'increase', double_wire_json(a.increase),
					'rate', double_wire_json(a.rate),
					'slope', double_wire_json(sl.slope),
					'hasReset', a.has_reset
				) order by a.bucket_start) filter (where a.pool = 'selected')), json('[]')) as selected,
				coalesce(to_json(list(json_object(
					'bucketStart', a.bucket_start::varchar,
					'sampleCount', a.sample_count,
					'sum', double_wire_json(a.value_sum),
					'avg', double_wire_json(a.value_avg),
					'increase', double_wire_json(a.increase),
					'rate', double_wire_json(a.rate),
					'slope', double_wire_json(sl.slope),
					'hasReset', a.has_reset
				) order by a.bucket_start) filter (where a.pool = 'all')), json('[]')) as all_series{{end}}
			from scalar_pool_agg a
			left join scalar_pool_slope sl
				on sl.pool = a.pool and sl.bucket_start = a.bucket_start
		),

		-- Detect empty M4 buckets from original per-series occupancy. A repeated
		-- local hour can send chronological samples back to an occupied bucket.
		gauge_bucketed as (
			select series_id, id, timestamp, bucket_start, tz_shift
			from bucketed_dps
			where metric_type = 'Gauge'
		),
		gauge_grid_extent as (
			select distinct
				floor_div(e.first_ts::hugeint + d.tz_shift::hugeint, g.width_ns)::hugeint * g.width_ns::hugeint as first_local,
				floor_div(e.last_ts::hugeint + d.tz_shift::hugeint, g.width_ns)::hugeint * g.width_ns::hugeint as last_local
			from (select min(timestamp) as first_ts, max(timestamp) as last_ts from gauge_bucketed) e,
				(select distinct tz_shift from gauge_bucketed) d, reduction g
		),
		-- Construct the possible bucket sequence once, shared by all series.
		-- Separate offset ranges avoid enumerating a skipped day at millisecond
		-- resolution when a short requested window straddles a date-line jump.
		gauge_local_grid as (
			select distinct e.first_local + r.i::hugeint * g.width_ns::hugeint as bucket_local,
				g.width_ns::hugeint as width_ns
			from gauge_grid_extent e, reduction g,
				lateral range(0, ((e.last_local - e.first_local) // g.width_ns)::bigint + 1) r(i)
			where {{bind "target_buckets"}}::bigint > 1
		),
		gauge_resolved_grid as (
			select *,
				bucket_start_utc(bucket_local,
					{{bind "tz_name"}}::varchar, {{bind "tz_offset_ns"}}::bigint) as bucket_start,
				bucket_start_utc(bucket_local + width_ns,
					{{bind "tz_name"}}::varchar, {{bind "tz_offset_ns"}}::bigint) - 1000 as last_ns
			from gauge_local_grid
		),
		gauge_roundtrip_grid as (
			select *,
				bucket_start + coalesce(tz_offset_ns_at(bucket_start, {{bind "tz_name"}}::varchar),
					{{bind "tz_offset_ns"}}::bigint) as start_local,
				last_ns + coalesce(tz_offset_ns_at(last_ns, {{bind "tz_name"}}::varchar),
					{{bind "tz_offset_ns"}}::bigint) as last_local
			from gauge_resolved_grid
		),
		-- A local interval can receive samples if either its resolved start or
		-- the instant just before its resolved end maps back inside it. Entirely
		-- skipped intervals cannot be empty buckets; partially skipped ones can.
		gauge_possible_buckets as (
			select distinct bucket_start
			from gauge_roundtrip_grid
			where (start_local >= bucket_local and start_local < bucket_local + width_ns)
				or (last_local >= bucket_local and last_local < bucket_local + width_ns)
		),
		-- Multiple local labels can resolve to one UTC bucket at a clock jump.
		gauge_grid as (
			select bucket_start, row_number() over (order by bucket_start) as bucket_index
			from gauge_possible_buckets
		),
		gauge_occupied as (
			select series_id, bucket_start, bucket_index,
				lag(bucket_index) over (
					partition by series_id order by bucket_start) as previous_index
			from gauge_bucketed
			join gauge_grid using (bucket_start)
			group by series_id, bucket_start, bucket_index
		),
		gauge_bucket_sections as (
			select series_id, bucket_start,
				count(*) filter (where bucket_index > previous_index + 1) over (
					partition by series_id order by bucket_start) as bucket_section
			from gauge_occupied
		),
		-- Attach a break only when real chronological neighbours cross forward
		-- over empty buckets. Moving back during a repeated hour is not a gap.
		-- Match chart order: the reverse of timestamp DESC, id ASC on the wire.
		gauge_neighbors as (
			select d.series_id, d.id, d.timestamp, s.bucket_section,
				lag(d.id) over w as previous_id,
				lag(s.bucket_section) over w as previous_section
			from gauge_bucketed d
			join gauge_bucket_sections s using (series_id, bucket_start)
			window w as (partition by d.series_id order by d.timestamp, d.id desc)
		),
		gauge_gaps as (
			select series_id, id, previous_id, timestamp
			from gauge_neighbors
			where bucket_section > previous_section
		),
		gauge_gap_endpoints as (
			select id from gauge_gaps
			union
			select previous_id as id from gauge_gaps
		),

		-- Exclude non-finite values from scalar min/max election.
		bucket_elected as (
			select
				series_id,
				bucket_start,
				-- ID tie-breaks make first/last/min/max election deterministic.
				arg_min(id, (timestamp, id)) as first_id,
				arg_max(id, (timestamp, id)) as last_id,
				arg_min(id, (coalesce(double_value, int_value), id))
					filter (where isfinite(coalesce(double_value, int_value))) as min_id,
				arg_max(id, (coalesce(double_value, int_value), id))
					filter (where isfinite(coalesce(double_value, int_value))) as max_id
			from bucketed_dps
			group by series_id, bucket_start
		),

		-- Retain exemplar-bearing datapoints from both value extremes so scalar
		-- election does not remove all trace links.
		exemplar_carriers_ranked as (
			select b.series_id, b.bucket_start,
				count(*) as carrier_count,
				list(b.id order by x.low asc nulls last, b.id)[1:2] as asc_ids,
				list(b.id order by x.high desc nulls last, b.id)[1:2] as desc_ids
			from bucketed_dps b
			join exemplars_dp_top x on x.metric_datapoint_id = b.id
			group by b.series_id, b.bucket_start
		),
		exemplar_carriers as (
			-- At most two extra carriers plus the four elected datapoints.
			select unnest(
				case when carrier_count <= 2 then asc_ids
				else list_transform(
					list_sort(
						list_transform(
							list_distinct(list_concat(asc_ids, desc_ids)),
							lambda cid: struct_pack(
								from_end := least(
									coalesce(list_position(asc_ids, cid), 99),
									coalesce(list_position(desc_ids, cid), 99)
								),
								id := cid
							)
						)
					)[1:2],
					lambda x: x.id
				)
				end
			) as id
			from exemplar_carriers_ranked
		),

		-- Retain elected scalar points and capped exemplar carriers.
		retained_ids as (
			select unnest([first_id, last_id, min_id, max_id]) as id from bucket_elected
			union
			select id from exemplar_carriers
			union
			select id from gauge_gap_endpoints
		),

		-- Cheap row previews reuse the main chart's elected samples and breaks.
		-- No second original-sample occupancy scan or calendar grid is needed.
		sparkline_samples as (
			select d.series_id, d.id, d.timestamp,
				coalesce(d.double_value, d.int_value) as value,
				((d.timestamp::hugeint - (select start_ns from effective_window)::hugeint)
					* {{bind "sparkline_buckets"}}::bigint
					// (select end_ns::hugeint - start_ns::hugeint + 1 from effective_window)) as bucket,
				count(g.id) over (partition by d.series_id order by d.timestamp, d.id desc
					rows between unbounded preceding and current row) as section_id
			from filtered_dps d
			left join retained_ids r on r.id = d.id
			left join gauge_gaps g on g.id = d.id
			where d.metric_type in ('Gauge', 'Sum')
			  and ((select kind from reduction_kind) <> 'elect' or r.id is not null)
			  and {{bind "sparkline_buckets"}}::bigint > 0
		),
		-- At most two points per preview bucket. Carry inherited sections through
		-- numeric filtering, but do not add extra points to preserve every boundary.
		sparkline_extrema as (
			select series_id, bucket,
				arg_min(timestamp, (value, timestamp, id)) as min_ts,
				arg_min(section_id, (value, timestamp, id)) as min_section,
				min(value) as min_value,
				arg_max(timestamp, (value, timestamp, id)) as max_ts,
				arg_max(section_id, (value, timestamp, id)) as max_section,
				max(value) as max_value
			from sparkline_samples
			where isfinite(value)
			group by series_id, bucket
		),
		sparkline_points as (
			select series_id, min_ts as timestamp, min_value as value, min_section as section_id
			from sparkline_extrema
			union by name
			select series_id, max_ts as timestamp, max_value as value, max_section as section_id
			from sparkline_extrema
		),
		sparkline_marked as (
			select *, case when section_id <> lag(section_id) over (
				partition by series_id order by timestamp, section_id, value) then true end as break_before
			from sparkline_points
		),
		-- Histogram series have NULL sparklines.
		sparkline_agg as (
			select sp.series_id,
				{{if arrow}}list(struct_pack(timestamp := sp.timestamp, value := sp.value,
					breakBefore := sp.break_before)
					order by sp.timestamp, sp.section_id, sp.value){{else}}to_json(list(json_merge_patch(json_object(
					'timestamp', sp.timestamp::varchar,
					'value', double_wire_json(sp.value)
				), json_object('breakBefore', sp.break_before))
					order by sp.timestamp, sp.section_id, sp.value)){{end}} as sparkline
			from sparkline_marked sp
			group by sp.series_id
		),
{{- end}}

{{- if not .NoHistogramMerge}}
		-- Merge histogram activity exactly. Exponential buckets first downscale
		-- to the coarsest scale and left-pad to the smallest offset.
{{- if .ExplicitHistogram}}
		hist_padded as (
			select b.*, null::integer as target_scale,
				null::bigint as pos_target_offset, null::bigint as neg_target_offset,
				null::hugeint[] as pos_p, null::hugeint[] as neg_p
			from bucketed_dps b
			where (select kind from reduction_kind) = 'merge'
		),
{{- else}}
		hist_scaled as (
			select b.*,
				-- Cumulative series share one scale and zero threshold because
				-- differences cross buckets; Delta series align within each bucket.
				case when b.aggregation_temporality = 2
					then min(b.scale) over (partition by b.series_id)
					else min(b.scale) over (partition by b.series_id, b.bucket_start)
				end as target_scale,
				case when b.aggregation_temporality = 2
					then max(case when isfinite(b.zero_threshold) then b.zero_threshold end)
						over (partition by b.series_id)
					else b.zero_threshold
				end as target_zero_threshold
			from bucketed_dps b
			where (select kind from reduction_kind) = 'merge'
		),
		-- Fold Cumulative series to their shared zero threshold at each point's
		-- own scale before downscaling so a widened threshold folds sub-buckets
		-- into zero_count instead of merging them into a coarser bucket and
		-- producing a negative bucket delta.
		hist_pre_folds as (
			select h.*,
				case when h.aggregation_temporality = 2
					then zero_fold(h.positive_bucket_counts, h.positive_bucket_offset,
						h.target_zero_threshold, h.scale)
					else {'counts': h.positive_bucket_counts, 'offset': h.positive_bucket_offset::bigint, 'folded': 0::hugeint}
				end as pos_pf,
				case when h.aggregation_temporality = 2
					then zero_fold(h.negative_bucket_counts, h.negative_bucket_offset,
						h.target_zero_threshold, h.scale)
					else {'counts': h.negative_bucket_counts, 'offset': h.negative_bucket_offset::bigint, 'folded': 0::hugeint}
				end as neg_pf
			from hist_scaled h
		),
		hist_downscaled as (
			select f.* exclude (
					pos_pf, neg_pf, zero_count, zero_threshold, target_zero_threshold
				),
				f.zero_count::hugeint + f.pos_pf.folded + f.neg_pf.folded as zero_count,
				case when f.aggregation_temporality = 2
					then coalesce(f.target_zero_threshold, f.zero_threshold)
					else f.zero_threshold
				end as zero_threshold,
				downscale_exp_buckets(f.pos_pf.counts, f.pos_pf.offset,
					f.scale - f.target_scale) as pos_d,
				downscale_exp_buckets(f.neg_pf.counts, f.neg_pf.offset,
					f.scale - f.target_scale) as neg_d
			from hist_pre_folds f
		),
		-- Empty arrays do not influence alignment offsets.
		hist_aligned as (
			select d.*,
				case when d.aggregation_temporality = 2
					then min(case when len(d.pos_d.counts) > 0 then d.pos_d.offset end)
						over (partition by d.series_id)
					else min(case when len(d.pos_d.counts) > 0 then d.pos_d.offset end)
						over (partition by d.series_id, d.bucket_start)
				end as pos_target_offset,
				case when d.aggregation_temporality = 2
					then min(case when len(d.neg_d.counts) > 0 then d.neg_d.offset end)
						over (partition by d.series_id)
					else min(case when len(d.neg_d.counts) > 0 then d.neg_d.offset end)
						over (partition by d.series_id, d.bucket_start)
				end as neg_target_offset
			from hist_downscaled d
		),
		hist_padded as (
			select a.*,
				pad_left_to_offset(a.pos_d.counts, a.pos_d.offset,
					coalesce(a.pos_target_offset, a.pos_d.offset)) as pos_p,
				pad_left_to_offset(a.neg_d.counts, a.neg_d.offset,
					coalesce(a.neg_target_offset, a.neg_d.offset)) as neg_p
			from hist_aligned a
		),
{{- end}}
{{- if .DeltaHistogram}}
		hist_activity as (
			select * from hist_padded
		),
{{- else}}
		-- Previous cumulative reading for interval activity.
		hist_lagged as (
			select p.*,
				lag(p.start_time) over w as prev_start_time,
				lag(p.count) over w as prev_count,
				lag(p.sum) over w as prev_sum,
				lag(p.zero_count) over w as prev_zero_count,
				lag(p.bucket_counts) over w as prev_bucket_counts,
				lag(p.pos_p) over w as prev_pos_p,
				lag(p.neg_p) over w as prev_neg_p
			from hist_padded p
			window w as (partition by p.series_id order by p.timestamp, p.id)
		),
		-- Compute bucket diffs once per row so reset detection and activity
		-- projection agree atomically across count, sum, zero_count, and buckets.
		hist_diffed as (
			select l.*,
				diff_bucket_vectors(l.bucket_counts, l.prev_bucket_counts) as diff_bucket_counts,
				diff_bucket_vectors(l.pos_p, l.prev_pos_p) as diff_pos_p,
				diff_bucket_vectors(l.neg_p, l.prev_neg_p) as diff_neg_p
			from hist_lagged l
			where l.aggregation_temporality <> 2
			   or l.prev_count is not null
		),
		hist_reset_flags as (
			select d.*,
				coalesce(d.aggregation_temporality = 2 and (
					coalesce(d.prev_start_time > 0 and d.start_time > d.prev_start_time, false)
					or coalesce(d.count < d.prev_count, false)
					or coalesce(d.zero_count < d.prev_zero_count, false)
					or (d.bucket_counts is not null and d.diff_bucket_counts is null)
					or (d.pos_p is not null and d.diff_pos_p is null)
					or (d.neg_p is not null and d.diff_neg_p is null)
				), false) as is_hist_reset
			from hist_diffed d
		),
		-- Convert Cumulative readings to interval activity. A reset uses the later
		-- row atomically for every field; the first reading has no interval and is dropped.
		hist_activity as (
			select l.* exclude (
					count, sum, zero_count, bucket_counts, pos_p, neg_p,
					prev_start_time, prev_count, prev_sum, prev_zero_count,
					prev_bucket_counts, prev_pos_p, prev_neg_p,
					diff_bucket_counts, diff_pos_p, diff_neg_p, is_hist_reset
				),
				case when l.aggregation_temporality <> 2 or l.is_hist_reset then l.count
					else l.count - l.prev_count end as count,
				case when l.aggregation_temporality <> 2 or l.is_hist_reset then l.sum
					else l.sum - l.prev_sum end as sum,
				case when l.aggregation_temporality <> 2 or l.is_hist_reset then l.zero_count
					else l.zero_count - l.prev_zero_count end as zero_count,
				case when l.aggregation_temporality <> 2 or l.is_hist_reset then l.bucket_counts::hugeint[]
					else l.diff_bucket_counts end as bucket_counts,
				case when l.aggregation_temporality <> 2 or l.is_hist_reset then l.pos_p
					else l.diff_pos_p end as pos_p,
				case when l.aggregation_temporality <> 2 or l.is_hist_reset then l.neg_p
					else l.diff_neg_p end as neg_p
			from hist_reset_flags l
		),
{{- end}}

		hist_merged as (
			select
				p.series_id,
				p.bucket_start,
				-- Use the latest real datapoint ID for selection links.
				arg_max(p.id, (p.timestamp, p.id)) as id,
				-- series_id guarantees one attribute set per group.
				any_value(p.attributes) as attributes,
				-- timestamp is the bucket start; start_time is the earliest received
				-- observation-period start among constituents.
				p.bucket_start as timestamp,
				min(p.start_time) as start_time,
				any_value(p.metric_type) as metric_type,
				any_value(p.aggregation_temporality) as aggregation_temporality,
				any_value(p.flags) as flags,
				any_value(p.is_monotonic) as is_monotonic,
				-- hist_activity has already normalized both temporalities to activity.
				sum(p.count) as count,
				case when count(p.sum) = count(*) then sum(p.sum order by p.timestamp, p.id) end as sum,
				-- Explicit bounds must match exactly within the group.
				any_value(p.explicit_bounds) as explicit_bounds,
				count(distinct p.explicit_bounds::varchar) as distinct_bounds,
				sum_bucket_vectors(list(p.bucket_counts)) as bucket_counts,
				any_value(p.target_scale) as scale,
				max(p.zero_threshold) as zero_threshold,
				sum(p.zero_count) as zero_count,
				any_value(coalesce(p.pos_target_offset, 0)) as positive_bucket_offset,
				sum_bucket_vectors(list(p.pos_p)) as positive_bucket_counts,
				any_value(coalesce(p.neg_target_offset, 0)) as negative_bucket_offset,
				sum_bucket_vectors(list(p.neg_p)) as negative_bucket_counts
			from hist_activity p
			group by p.series_id, p.bucket_start
		),

{{- if .ExplicitHistogram}}
		hist_folded as (
			select * from hist_merged
		),
{{- else}}
		-- Fold buckets below the largest merged zero threshold into zero_count.
		-- Separate CTEs compute each fold once before unpacking its fields.
		hist_folds as (
			select m.*,
				zero_fold(m.positive_bucket_counts, m.positive_bucket_offset,
					m.zero_threshold, m.scale) as pos_fold,
				zero_fold(m.negative_bucket_counts, m.negative_bucket_offset,
					m.zero_threshold, m.scale) as neg_fold
			from hist_merged m
		),
		hist_folded as (
			select f.* exclude (pos_fold, neg_fold, zero_count,
					positive_bucket_offset, positive_bucket_counts,
					negative_bucket_offset, negative_bucket_counts),
				f.zero_count + f.pos_fold.folded + f.neg_fold.folded as zero_count,
				f.pos_fold.offset as positive_bucket_offset,
				f.pos_fold.counts as positive_bucket_counts,
				f.neg_fold.offset as negative_bucket_offset,
				f.neg_fold.counts as negative_bucket_counts
			from hist_folds f
		),
{{- end}}
		-- Expand each merged distribution once for extents and quantiles.
		hist_buckets_expanded as materialized (
			select m.*, case when m.metric_type = 'Histogram'
				then hist_buckets(m.explicit_bounds, m.bucket_counts)
				else exp_buckets(m.scale, m.negative_bucket_offset, m.negative_bucket_counts,
					m.zero_count, m.positive_bucket_offset, m.positive_bucket_counts)
			end as buckets
			from hist_folded m
			where m.distinct_bounds <= 1
		),
		hist_values as materialized (
			select m.*, bucket_extents(m.buckets) as extents
			from hist_buckets_expanded m
		),
{{- end}}

		-- Add scalar interval activity. First and non-finite readings have NULL delta.
		filtered_with_deltas as (
{{- if .NoScalarPools}}
			select d.*, null::hugeint as delta_int, null::double as delta_double,
				null::boolean as is_reset
			from filtered_dps d
{{- else}}
			select d.*, sd.delta_int, sd.delta_double, sd.is_reset as is_reset
			from filtered_dps d
			left join scalar_deltas sd
				on sd.id = d.id
{{- end}}
		),
		projected_dps as (
			select * from filtered_with_deltas
			where (select kind from reduction_kind) <> 'merge'
{{- if not .NoHistogramMerge}}
			union all by name
			select
				m.id, m.series_id, m.timestamp, m.start_time,
				m.metric_type, m.aggregation_temporality, m.flags,
				m.count, m.sum,
				-- Derive extents from merged buckets, not received observations.
				m.extents.min as min, m.extents.max as max,
				m.buckets as histogram_buckets,
				m.attributes,
				m.explicit_bounds, m.bucket_counts,
				m.scale, m.zero_count, m.zero_threshold,
				m.positive_bucket_offset, m.positive_bucket_counts,
				m.negative_bucket_offset, m.negative_bucket_counts,
				null::double as double_value, null::bigint as int_value,
				null::varchar as value_type, m.is_monotonic,
				-- Histograms have no scalar delta.
				null::hugeint as delta_int, null::double as delta_double,
				null::boolean as is_reset
			from hist_values m
{{- end}}
		),

		-- Response series order: latest activity first, then series ID.
		datapoint_series_rank as (
			-- Rank projected timestamps so reduced histogram ordering matches the wire.
			select series_id,
				row_number() over (
					order by max(timestamp) desc, series_id::varchar
				) as rn
			from projected_dps
			group by series_id
		),
		-- Named series override the limit; otherwise 0 means all series.
		datapoint_series_allowed as (
			select r.series_id
			from datapoint_series_rank r
			where case
				when {{bind "datapoint_series_ids"}}::varchar[] is not null
					then list_contains({{bind "datapoint_series_ids"}}::varchar[], r.series_id::varchar)
				when {{bind "datapoint_series_limit"}}::bigint > 0
					then r.rn <= {{bind "datapoint_series_limit"}}::bigint
				else true
			end
		),

		-- Full-window count and latest timestamp before reduction and narrowing.
		series_window_counts as (
			select series_id,
				count(*) as datapoint_count,
				max(timestamp) as latest_ns
			from filtered_dps
			group by series_id
		),
		ts_dps_agg as (
			select
				d.series_id,
				-- Stable database-local series reference for URLs and grouping.
				d.series_id::varchar as attrs_key,
				any_value(d.attributes) as attributes,
				max(d.timestamp) as latest_ts,
				-- Scalar stats cover the full window. Histogram scalar values are NULL.
				count(coalesce(d.double_value, d.int_value)) as value_count,
				min(coalesce(d.double_value, d.int_value)) as value_min,
				max(coalesce(d.double_value, d.int_value)) as value_max,
				sum(coalesce(d.double_value, d.int_value) order by d.timestamp, d.id) as value_sum
			-- Group on the fixed-width indexed series ID.
		from projected_dps d
			group by d.series_id
		),

		-- Label candidates use the complete window cohort, not the datapoint
		-- shipping/visibility subset. Compare canonical typed values, never JSON
		-- scalar coercions or hashes. Counting presence separately keeps absent
		-- attributes distinct from received empty/null values.
		series_label_entries as materialized (
			select t.series_id, keys.key,
				attribute_native_field(parts.value, keys.key) as value
			from ts_dps_agg t,
			lateral (select variant_to_parquet_variant(variant_normalize(t.attributes))
				::struct(metadata blob, value blob) as value) parts,
			unnest(variant_keys(t.attributes)) keys(key)
		),
		series_label_parts as materialized (
			select series_id, key, variant_to_parquet_variant(variant_normalize(value))
				::struct(metadata blob, value blob) as parts
			from series_label_entries
		),
		-- Shared context values recur across series and keys. Encode each distinct
		-- native value once, before joining its exact identity back to the cohort.
		series_label_values as materialized (
			select parts, otel_wire_json(parts.metadata, parts.value) as signature
			from (select distinct parts from series_label_parts)
		),
		series_label_comparisons as materialized (
			select p.*, v.signature
			from series_label_parts p join series_label_values v using (parts)
		),
		series_label_keys as (
			select key from series_label_comparisons
			group by key
			having count(distinct signature) > 1
				or count(*) < (select count(*) from ts_dps_agg)
		),
		series_label_renderings as materialized (
			select parts, otel_metric_label_info(parts.metadata, parts.value) as info
			from (select distinct parts from series_label_comparisons
				where key in (select key from series_label_keys))
		),
		series_label_classes as materialized (
			select t.series_id, k.key, c.signature,
				dense_rank() over (partition by k.key order by c.signature nulls first) as class,
				coalesce(r.info.label, '[absent]') as label,
				coalesce(r.info.kind, 'missing') as kind,
				coalesce(r.info.labelLength, 8) as label_cost,
				coalesce(r.info.signatureLength, 2) as signature_cost,
				coalesce(r.info.kindLength, 7) as kind_cost
			from ts_dps_agg t cross join series_label_keys k
			left join series_label_comparisons c on c.series_id = t.series_id and c.key = k.key
			left join series_label_renderings r on r.parts = c.parts
		),
		series_label_kind_collisions as (
			select key, label, kind,
				min(coalesce(signature, '[missing]')) as min_sig,
				max(coalesce(signature, '[missing]')) as max_sig
			from series_label_classes
			group by key, label, kind
		),
		series_label_label_collisions as (
			select key, label,
				min(min_sig) <> max(max_sig) as label_collides
			from series_label_kind_collisions
			group by key, label
		),
		series_label_costs as (
			select c.*, case
				when lc.label_collides then
					case when kc.min_sig <> kc.max_sig then c.signature_cost
						else c.label_cost + c.kind_cost + 3 end
				else c.label_cost
			end as cost
			from series_label_classes c
			join series_label_label_collisions lc on lc.key = c.key and lc.label = c.label
			join series_label_kind_collisions kc on kc.key = c.key and kc.label = c.label and kc.kind = c.kind
		),
		series_label_columns as (
			select key, list(class order by series_id) as groups,
				sum(cost)::bigint as cost
			from series_label_costs group by key
		),
		series_label_selected as materialized (
			select unnest(otel_metric_label_columns(coalesce(to_json(list(
				struct_pack(key := key, groups := groups, cost := cost))), '[]'))) as key
			from series_label_columns
		),
		series_label_preview_values as materialized (
			select c.series_id, c.key, c.class, c.kind,
				case when c.signature is null then '[absent]'
					else native_column_preview(e.value) end as preview
			from series_label_classes c
			left join series_label_entries e on e.series_id = c.series_id and e.key = c.key
			where c.key in (select key from series_label_selected)
		),
		series_label_preview_kind_collisions as (
			select key, preview, kind,
				min(class) as min_class,
				max(class) as max_class
			from series_label_preview_values
			group by key, preview, kind
		),
		series_label_preview_collisions as (
			select key, preview,
				min(min_class) <> max(max_class) as preview_collides
			from series_label_preview_kind_collisions
			group by key, preview
		),
		series_label_preview_displays as (
			select v.series_id, v.key, v.kind, case
				when not pc.preview_collides then v.preview
				when pkc.min_class = pkc.max_class
					then v.preview || ' (' || v.kind || ')'
				else v.preview || ' (value ' || v.class::varchar || ')'
			end as text
			from series_label_preview_values v
			join series_label_preview_collisions pc
				on pc.key = v.key and pc.preview is not distinct from v.preview
			join series_label_preview_kind_collisions pkc
				on pkc.key = v.key and pkc.preview is not distinct from v.preview and pkc.kind = v.kind
		),
		series_label_previews as (
			select series_id, list(struct_pack(key := key, text := text, kind := kind) order by key) as previews
			from series_label_preview_displays group by series_id
		),

		-- Build wire JSON only for datapoints surviving reduction and narrowing.
		shipped_dps as (
{{- if .NoScalarPools}}
			select d.*, null::boolean as break_before from projected_dps d
			where d.series_id in (select series_id from datapoint_series_allowed)
{{- else}}
			select d.*, case when g.id is not null then true end as break_before
			from projected_dps d
			left join gauge_gaps g on g.id = d.id
			left join retained_ids r on r.id = d.id
			where ((select kind from reduction_kind) <> 'elect' or r.id is not null)
			  and d.series_id in (select series_id from datapoint_series_allowed)
{{- end}}
		),
{{- if not .NoHistogramMerge}}
		-- Compute requested quantiles relationally with one bucket walk per datapoint.
		dp_qsrc as (
			select d.id,
				coalesce(d.histogram_buckets, case when d.metric_type = 'Histogram'
					then hist_buckets(d.explicit_bounds, d.bucket_counts)
					else exp_buckets(d.scale,
						d.negative_bucket_offset, d.negative_bucket_counts,
						d.zero_count,
						d.positive_bucket_offset, d.positive_bucket_counts) end) as buckets,
				d.metric_type = 'Histogram' as is_linear
			from shipped_dps d
			where d.metric_type in ('Histogram', 'ExponentialHistogram')
			  and len({{bind "quantiles"}}::double[]) > 0
		),
		-- One unnest and cumulative count per datapoint.
		dp_q_acc as (
			select b.id, b.is_linear, u.b.lo as lo, u.b.hi as hi, u.b.cnt as cnt, u.i as i,
				coalesce(sum(u.b.cnt) over (partition by b.id order by u.i
					rows between unbounded preceding and 1 preceding), 0) as acc_prev,
				sum(u.b.cnt) over (partition by b.id order by u.i
					rows between unbounded preceding and current row) as acc,
				sum(u.b.cnt) over (partition by b.id) as n
			from dp_qsrc b, unnest(b.buckets) with ordinality u(b, i)
		),
		-- First non-empty bucket whose cumulative count crosses q * n.
		-- The window sums remain exact HUGEINTs. Only the probability comparison
		-- and interpolation project counts to correctly rounded binary64.
		dp_q_picked as (
			select a.id, qq.q,
				arg_min(struct_pack(lo := a.lo, hi := a.hi, acc_prev := a.acc_prev,
					cnt := a.cnt, n := a.n, is_linear := a.is_linear), a.i) as bucket
			from dp_q_acc a, (select unnest({{bind "quantiles"}}::double[]) as q) qq
			where a.n > 0 and a.cnt > 0 and hugeint_to_double(a.acc) >= qq.q * hugeint_to_double(a.n)
			group by a.id, qq.q
		),
		dp_q_values as (
			select id, q, case when bucket.is_linear
				then interp_linear(bucket.lo, bucket.hi, bucket.acc_prev, bucket.cnt, q * hugeint_to_double(bucket.n))
				else interp_loglin(bucket.lo, bucket.hi, bucket.acc_prev, bucket.cnt, q * hugeint_to_double(bucket.n)) end as v
			from dp_q_picked
		),
		-- Preserve request key order with ordered lists. Empty histograms emit each
		-- requested key with NULL value.
		dp_quantiles as (
			select t.id, {{if arrow}}map(list(t.q::varchar order by t.qi), list(p.v order by t.qi)){{else}}to_json(map(
				list(t.q::varchar order by t.qi),
				list(double_wire_json(p.v) order by t.qi))){{end}} as quantiles
			from (select b.id, qq.q, qq.qi from dp_qsrc b,
				(select u.q, u.i as qi from unnest({{bind "quantiles"}}::double[]) with ordinality u(q, i)) qq) t
			left join dp_q_values p on p.id = t.id and p.q = t.q
			group by t.id
		),
{{- end}}
		ts_dps_json as (
			select d.series_id,
				{{if arrow}}list({{template "viewPoint" .}} order by d.timestamp desc, d.id){{else}}to_json(list(json_merge_patch(metric_datapoint_view_json(
					d,
					coalesce(ea.exemplars, json('[]')),
					coalesce(ea.exemplar_count, 0),
					{{if .NoHistogramMerge}}null::json{{else}}dq.quantiles{{end}}
				), json_object('breakBefore', d.break_before)) order by d.timestamp desc, d.id)){{end}} as datapoints
			from shipped_dps d
			left join exemplars_agg ea on ea.metric_datapoint_id = d.id
{{- if not .NoHistogramMerge}}
			left join dp_quantiles dq on dq.id = d.id
{{- end}}
			group by d.series_id
		),
		-- Pack series newest first with their exact parent Metric Resource payload.
		timeseries_agg as (
			select {{if arrow}}list({{template "viewSeries" .}} order by t.latest_ts desc, t.attrs_key){{else}}to_json(list(metric_series_view_json(
				t.attrs_key,
				'[]'::json,
				s.resource_json,
				-- [] means this series shipped no datapoints.
				coalesce(tj.datapoints, json('[]')),
				series_stats_json(t.value_count, t.value_min, t.value_max, t.value_sum),
				swc.datapoint_count,
				swc.latest_ns::varchar,
{{- if .NoScalarPools}}
				null::json, null::json, null::json
{{- else}}
				srs.rate_stats,
				sv.views,
				sp.sparkline
{{- end}}
				, coalesce(slp.previews, [])
			-- Series ID makes equal latest timestamps deterministic.
			) order by t.latest_ts desc, t.attrs_key)){{end}} as timeseries
			from ts_dps_agg t
			left join series_label_previews slp on slp.series_id = t.series_id
			-- Narrowed series have no datapoint JSON row.
			left join ts_dps_json tj on tj.series_id = t.series_id
			cross join selected_metric_json s
{{- if not .NoScalarPools}}
			-- Histograms and empty scalar series have no scalar views.
			left join scalar_views_agg sv on sv.series_id = t.series_id
			-- Sparklines are returned for every scalar series, including unchecked rows.
			left join sparkline_agg sp on sp.series_id = t.series_id
			-- Histograms have no rate stats.
			left join scalar_rate_stats srs on srs.series_id = t.series_id
{{- end}}
			-- Every aggregated series has a window-count row.
			left join series_window_counts swc on swc.series_id = t.series_id
		)
{{- if not .NoHistogramMerge}}
		,
		-- Merge reduced histogram series by bucket for heatmaps and summaries.
		-- Exclude any bucket already refused by a per-series bounds mismatch.
		agg_refused_buckets as (
			select distinct bucket_start
			from hist_folded
			where distinct_bounds > 1
		),
{{- if .ExplicitHistogram}}
		agg_padded as (
			select f.*, null::integer as agg_scale,
				null::bigint as pos_agg_offset, null::bigint as neg_agg_offset,
				f.positive_bucket_counts as pos_p, f.negative_bucket_counts as neg_p
			from hist_folded f
			where f.bucket_start not in (select bucket_start from agg_refused_buckets)
		),
{{- else}}
		agg_scaled as (
			select f.*, min(f.scale) over (partition by f.bucket_start) as agg_scale
			from hist_folded f
			where f.bucket_start not in (select bucket_start from agg_refused_buckets)
		),
		agg_downscaled as (
			select a.*,
				downscale_exp_buckets(a.positive_bucket_counts, a.positive_bucket_offset,
					a.scale - a.agg_scale) as pos_d,
				downscale_exp_buckets(a.negative_bucket_counts, a.negative_bucket_offset,
					a.scale - a.agg_scale) as neg_d
			from agg_scaled a
		),
		agg_aligned as (
			select d.*,
				min(case when len(d.pos_d.counts) > 0 then d.pos_d.offset end)
					over (partition by d.bucket_start) as pos_agg_offset,
				min(case when len(d.neg_d.counts) > 0 then d.neg_d.offset end)
					over (partition by d.bucket_start) as neg_agg_offset
			from agg_downscaled d
		),
		agg_padded as (
			select a.*,
				pad_left_to_offset(a.pos_d.counts, a.pos_d.offset,
					coalesce(a.pos_agg_offset, a.pos_d.offset)) as pos_p,
				pad_left_to_offset(a.neg_d.counts, a.neg_d.offset,
					coalesce(a.neg_agg_offset, a.neg_d.offset)) as neg_p
			from agg_aligned a
		),
{{- end}}
		agg_merged as (
			select
				p.bucket_start,
				-- Cross-series rows use the shared bucket start as timestamp.
				p.bucket_start as timestamp,
				min(p.start_time) as start_time,
				sum(p.count) as count,
				case when count(p.sum) = count(*) then sum(p.sum order by p.series_id) end as sum,
				any_value(p.agg_scale) as scale,
				max(p.zero_threshold) as zero_threshold,
				sum(p.zero_count) as zero_count,
				any_value(coalesce(p.pos_agg_offset, 0)) as positive_bucket_offset,
				sum_bucket_vectors(list(p.pos_p)) as positive_bucket_counts,
				any_value(coalesce(p.neg_agg_offset, 0)) as negative_bucket_offset,
				sum_bucket_vectors(list(p.neg_p)) as negative_bucket_counts,
				-- hist_folded has normalized both temporalities to bucket activity.
				sum_bucket_vectors(list(p.bucket_counts)) as bucket_counts,
				any_value(p.explicit_bounds) as explicit_bounds,
				-- Explicit bounds must match across series.
				count(distinct p.explicit_bounds::varchar) as distinct_bounds
			from agg_padded p
			group by p.bucket_start
		),
		-- Fold buckets below the merged zero threshold into zero_count.
		-- Materialize folded vectors before repeated JSON macro expansion to
		-- bound DuckDB 2's correlated-subquery planning work.
		agg_folds as materialized (
			select m.*,
{{- if .ExplicitHistogram}}
				struct_pack(counts := m.positive_bucket_counts, "offset" := m.positive_bucket_offset, folded := 0::hugeint) as pos_fold,
				struct_pack(counts := m.negative_bucket_counts, "offset" := m.negative_bucket_offset, folded := 0::hugeint) as neg_fold
{{- else}}
				zero_fold(m.positive_bucket_counts, m.positive_bucket_offset,
					m.zero_threshold, m.scale) as pos_fold,
				zero_fold(m.negative_bucket_counts, m.negative_bucket_offset,
					m.zero_threshold, m.scale) as neg_fold
{{- end}}
			from agg_merged m
		),
		agg_buckets_expanded as materialized (
			select f.*, case when f.explicit_bounds is not null
				then hist_buckets(f.explicit_bounds, f.bucket_counts)
				else exp_buckets(f.scale, f.neg_fold.offset, f.neg_fold.counts,
					f.zero_count + f.pos_fold.folded + f.neg_fold.folded,
					f.pos_fold.offset, f.pos_fold.counts)
			end as buckets
			from agg_folds f
			where f.distinct_bounds <= 1
		),
		agg_values as materialized (
			select f.*, bucket_extents(f.buckets) as extents
			from agg_buckets_expanded f
		),
		-- Report refused per-series and cross-series explicit-bounds merges.
		bounds_mismatch as (
			select
				(select count(*) from hist_folded where distinct_bounds > 1)
					as series_buckets,
				-- Include both per-series and cross-series incompatibilities.
				(select count(*) from agg_refused_buckets)
				+ (select count(*) from agg_folds where distinct_bounds > 1)
					as aggregate_buckets
		),
		-- Aggregate quantiles use the same relational bucket walk as datapoints.
		agg_qsrc as (
			select f.bucket_start,
				f.buckets,
				(f.explicit_bounds is not null) as is_linear
			from agg_values f
			where len({{bind "quantiles"}}::double[]) > 0
		),
		agg_q_acc as (
			select b.bucket_start, b.is_linear, u.b.lo as lo, u.b.hi as hi, u.b.cnt as cnt, u.i as i,
				coalesce(sum(u.b.cnt) over (partition by b.bucket_start order by u.i
					rows between unbounded preceding and 1 preceding), 0) as acc_prev,
				sum(u.b.cnt) over (partition by b.bucket_start order by u.i
					rows between unbounded preceding and current row) as acc,
				sum(u.b.cnt) over (partition by b.bucket_start) as n
			from agg_qsrc b, unnest(b.buckets) with ordinality u(b, i)
		),
		agg_q_picked as (
			select a.bucket_start, qq.q,
				arg_min(struct_pack(lo := a.lo, hi := a.hi, acc_prev := a.acc_prev,
					cnt := a.cnt, n := a.n, is_linear := a.is_linear), a.i) as bucket
			from agg_q_acc a, (select unnest({{bind "quantiles"}}::double[]) as q) qq
			where a.n > 0 and a.cnt > 0 and hugeint_to_double(a.acc) >= qq.q * hugeint_to_double(a.n)
			group by a.bucket_start, qq.q
		),
		agg_q_values as (
			select bucket_start, q, case when bucket.is_linear
				then interp_linear(bucket.lo, bucket.hi, bucket.acc_prev, bucket.cnt, q * hugeint_to_double(bucket.n))
				else interp_loglin(bucket.lo, bucket.hi, bucket.acc_prev, bucket.cnt, q * hugeint_to_double(bucket.n)) end as v
			from agg_q_picked
		),
		agg_quantiles as (
			select t.bucket_start, {{if arrow}}map(list(t.q::varchar order by t.qi), list(p.v order by t.qi)){{else}}to_json(map(
				list(t.q::varchar order by t.qi),
				list(double_wire_json(p.v) order by t.qi))){{end}} as quantiles
			from (select b.bucket_start, qq.q, qq.qi from agg_qsrc b,
				(select u.q, u.i as qi from unnest({{bind "quantiles"}}::double[]) with ordinality u(q, i)) qq) t
			left join agg_q_values p on p.bucket_start = t.bucket_start and p.q = t.q
			group by t.bucket_start
		),
{{- if .ContributionID}}
		-- Project one source's activity through the SAME two zero folds and scale
		-- alignment as its containing aggregate. Filtering before hist_activity
		-- would lose the cumulative predecessor and falsely show a raw snapshot.
		contribution_series_fold as (
			select p.*, m.zero_threshold as series_zero_threshold,
				zero_fold(p.pos_p, coalesce(p.pos_target_offset, 0),
					m.zero_threshold, p.target_scale) as pos_fold,
				zero_fold(p.neg_p, coalesce(p.neg_target_offset, 0),
					m.zero_threshold, p.target_scale) as neg_fold
			from hist_activity p
			join hist_merged m using (series_id, bucket_start)
			where p.id::varchar = {{bind "contribution_id"}}::varchar
			  and m.distinct_bounds <= 1
		),
		contribution_scaled as (
			select p.*, a.scale as aggregate_scale,
				a.zero_threshold as aggregate_zero_threshold,
				downscale_exp_buckets(p.pos_fold.counts, p.pos_fold.offset,
					p.target_scale - a.scale) as contribution_pos,
				downscale_exp_buckets(p.neg_fold.counts, p.neg_fold.offset,
					p.target_scale - a.scale) as contribution_neg
			from contribution_series_fold p
			join agg_folds a using (bucket_start)
			where a.distinct_bounds <= 1
		),
		-- The contribution projection repeats the same folded vectors too.
		contribution_folded as materialized (
			select p.*,
				zero_fold(p.contribution_pos.counts, p.contribution_pos.offset,
					p.aggregate_zero_threshold, p.aggregate_scale) as final_pos,
				zero_fold(p.contribution_neg.counts, p.contribution_neg.offset,
					p.aggregate_zero_threshold, p.aggregate_scale) as final_neg
			from contribution_scaled p
		),
		contribution_values as materialized (
			select p.*, bucket_extents(case when p.explicit_bounds is not null
				then hist_buckets(p.explicit_bounds, p.bucket_counts)
				else exp_buckets(p.aggregate_scale, p.final_neg.offset, p.final_neg.counts,
					p.zero_count + p.pos_fold.folded + p.neg_fold.folded + p.final_pos.folded + p.final_neg.folded,
					p.final_pos.offset, p.final_pos.counts)
			end) as extents
			from contribution_folded p
		),
		contribution_agg as (
			select {{if arrow}}list({{template "contributionBucket"}}){{else}}to_json(list(metric_aggregate_bucket_view_json(
				p.bucket_start, p.start_time, p.count, p.sum, p.aggregate_scale,
				p.aggregate_zero_threshold,
				p.zero_count + p.pos_fold.folded + p.neg_fold.folded,
				p.final_pos, p.final_neg, p.explicit_bounds, p.bucket_counts, null, p.extents
			))){{end}} as contribution
			from contribution_values p
		),
{{- end}}
		aggregate_agg as (
			select {{if arrow}}list({{template "aggregateBucket"}} order by f.bucket_start){{else}}to_json(list(metric_aggregate_bucket_view_json(
				f.timestamp, f.start_time, f.count, f.sum, f.scale,
				f.zero_threshold, f.zero_count, f.pos_fold, f.neg_fold,
				f.explicit_bounds, f.bucket_counts,
				aq.quantiles, f.extents
			) order by f.bucket_start)){{end}} as aggregate
			from agg_values f
			left join agg_quantiles aq on aq.bucket_start = f.bucket_start
			-- Do not merge incompatible explicit bounds.
			where f.distinct_bounds <= 1
		)
{{- end}}
		-- Known Metrics return a row even when the window has no datapoints.
		{{if arrow}}{{template "metricView" .}}{{else}}select cast(json_object(
{{- if not .AggregateOnly}}
			'metricRef', s.id, 'name', s.name, 'description', s.description, 'unit', s.unit,
			'metadata', s.metadata_json,
			'metricType', s.metric_type,
			'aggregationTemporalityCode', case
				when s.metric_type in ('Sum', 'Histogram', 'ExponentialHistogram') then s.aggregation_temporality
				else null end,
			'aggregationTemporality', case
				when s.metric_type in ('Sum', 'Histogram', 'ExponentialHistogram') then case s.aggregation_temporality
				when 0 then 'Unspecified' when 1 then 'Delta' when 2 then 'Cumulative'
				else 'Unknown (' || s.aggregation_temporality::varchar || ')' end else null end,
			'isMonotonic', case when s.metric_type = 'Sum' then s.is_monotonic else null end,
			'resourceDroppedAttributesCount', s.resource.dropped_attributes_count,
			'resourceSchemaUrl', s.resource_schema_url,
			'resource', s.resource_json,
			'scopeName', s.scope.name, 'scopeVersion', s.scope.version,
			'scopeSchemaUrl', s.scope_schema_url,
			'scopeDroppedAttributesCount', s.scope.dropped_attributes_count,
			'scope', coalesce(
				s.scope_json,
				json_object('name', s.scope.name, 'version', s.scope.version,
				            'attributes', json('[]'), 'droppedAttributesCount', 0)
			),
			'timeseries', coalesce((select timeseries from timeseries_agg), json('[]')),
{{- end}}
			-- NULL means no histogram merge; [] means a merge with no output buckets.
			'aggregate', {{if .NoHistogramMerge}}null{{else}}(select aggregate from aggregate_agg){{end}},
{{- if .ContributionID}}
			'contribution', {{if .NoHistogramMerge}}json('[]'){{else}}coalesce((select contribution from contribution_agg), json('[]')){{end}},
{{- end}}
			-- Scalar pools use the per-series bucket shape. Histograms emit empty pools.
			'scalarAggregate', {{if .NoScalarPools}}json_object(
				'selected', json('[]'),
				'all', json('[]')
			){{else}}json_object(
				'selected', coalesce((select selected from scalar_pools_json), json('[]')),
				'all', coalesce((select all_series from scalar_pools_json), json('[]'))
			){{end}}{{if not .AggregateOnly}},
			-- Full-window latest timestamp and datapoint count before reduction.
			'lastSeenNs', (select max_ts from data_extent)::varchar,
			'datapointCount', coalesce((select sum(dp_count) from (
				select count(*) as dp_count from filtered_dps group by series_id
			)), 0),
			-- NULL boundsMismatch means no histogram merge was refused.
			'boundsMismatch', {{if .NoHistogramMerge}}null{{else}}(
				select case when series_buckets > 0 or aggregate_buckets > 0
					then json_object(
						'seriesBuckets', series_buckets,
						'aggregateBuckets', aggregate_buckets)
				end
				from bounds_mismatch
			){{end}},
			'window', json_object(
				'requested', json_object(
					'startNs', list_extract({{bind "time_start"}}::ubigint[], 1)::varchar,
					'endNs', list_extract({{bind "time_end"}}::ubigint[], 1)::varchar
				),
				'effective', json_object(
					'startNs', (select start_ns from effective_window)::varchar,
					'endNs', (select end_ns from effective_window)::varchar
				)
			)
{{- end}}
		) as varchar) as metric
		from {{if .AggregateOnly}}selected_metric{{else}}selected_metric_json{{end}} s{{end}}
