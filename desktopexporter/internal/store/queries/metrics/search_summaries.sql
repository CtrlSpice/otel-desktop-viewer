-- Query flat metric_points directly without reading attributes or joining metric_records.
with {{if .CTEs}}{{.CTEs}},
{{end}}{{if .CandidateLimit}}		filtered_metrics as materialized (
			select s.*
			{{.From}}
			where {{.Where}}
		),
		metric_latest_dp as (
			select d.metric_id, max(d.timestamp) as last_dp_ts
			from metric_points d
			inner join filtered_metrics fm on d.metric_id = fm.id
			{{.DatapointWhere}}
			group by d.metric_id
		),
		candidate_metrics as materialized (
			select fm.*
			from filtered_metrics fm
			inner join metric_latest_dp mldp on mldp.metric_id = fm.id
			{{if .CandidateOrder}}order by {{.CandidateOrder}}{{.CandidateLimit}}{{end}}
		),
{{else}}		candidate_metrics as materialized (
			select s.*
			{{.From}}
			where {{.Where}}
		),
{{end}}		-- Single-pass window stats over selected candidate_metrics so DuckDB pushes
		-- metric_id IN (...) dynamic filters into metric_points once instead of three times.
		metric_window_stats as (
			select
				d.metric_id,
				max(d.timestamp) as last_dp_ts,
				count(distinct d.series_id) as series_count,
				count(*) as datapoint_count,
				last(coalesce(d.double_value, d.int_value) order by d.timestamp, d.id) filter (where fm.metric_type in ('Gauge', 'Sum') and (d.double_value is not null or d.int_value is not null) and d.timestamp is not null) as last_value
			from metric_points d
			inner join candidate_metrics fm on d.metric_id = fm.id
			{{.DatapointWhere}}
			group by d.metric_id
		),
		summary_rows as (
			select
				fm.id,
				fm.name,
				fm.unit,
				fm.metric_type,
				fm.aggregation_temporality,
				fm.is_monotonic,
				fm.service_name,
				mws.series_count,
				mws.datapoint_count,
				mws.last_value,
				mws.last_dp_ts
			from candidate_metrics fm
			inner join metric_window_stats mws on mws.metric_id = fm.id
		),
		selected_summaries as {{if .SummaryLimit}}materialized {{end}}(
			select *
			from summary_rows
			order by {{.SummaryOrder}}{{.SummaryLimit}}
		){{if .DatapointWhere}},
		-- series_count is window-scoped while series_cardinality covers all retained
		-- datapoints when a time window narrows the active set.
		metric_series_cardinality as (
			select metric_id, count(distinct series_id) as series_cardinality
			from metric_points
			where metric_id in ({{if .SummaryLimit}}select cm.id from candidate_metrics cm where cm.id in (select id from selected_summaries){{else}}select id from candidate_metrics{{end}})
			group by metric_id
		){{end}}
		{{if arrow}}select sub.id::varchar as metricRef,
			sub.name, sub.unit, sub.metric_type as metricType,
			case when sub.metric_type in ('Sum', 'Histogram', 'ExponentialHistogram')
				then sub.aggregation_temporality end as aggregationTemporalityCode,
			case when sub.metric_type = 'Sum' then sub.is_monotonic end as isMonotonic,
			sub.service_name as serviceName, sub.series_count as seriesCount,
			{{if .DatapointWhere}}coalesce(msc_all.series_cardinality, 0){{else}}coalesce(sub.series_count, 0){{end}} as seriesCardinality, sub.datapoint_count as dataPointCount,
			sub.last_value as lastValue, sub.last_dp_ts as lastSeen
		from selected_summaries sub{{if .DatapointWhere}}
		left join metric_series_cardinality msc_all on msc_all.metric_id = sub.id{{end}} order by {{.SummaryOrder}}{{else}}
		select cast(coalesce(to_json(list(json_object(
			'metricRef', cast(sub.id as varchar),
			'name', sub.name,
			'unit', sub.unit,
			'metricType', sub.metric_type,
			-- Code is received OTLP data; label is a display projection.
			'aggregationTemporalityCode', case
				when sub.metric_type in ('Sum', 'Histogram', 'ExponentialHistogram') then sub.aggregation_temporality
				else null end,
			'aggregationTemporality', case
				when sub.metric_type in ('Sum', 'Histogram', 'ExponentialHistogram') then case sub.aggregation_temporality
				when 0 then 'Unspecified'
				when 1 then 'Delta'
				when 2 then 'Cumulative'
				else 'Unknown (' || sub.aggregation_temporality::varchar || ')'
				end else null end,
			'isMonotonic', case
				when sub.metric_type = 'Sum' then sub.is_monotonic
				else null
			end,
			'serviceName', sub.service_name,
			'seriesCount', sub.series_count,
			'seriesCardinality', {{if .DatapointWhere}}coalesce(msc_all.series_cardinality, 0){{else}}coalesce(sub.series_count, 0){{end}},
			'dataPointCount', sub.datapoint_count,
			'lastValue', double_wire_json(sub.last_value),
			'lastSeen', sub.last_dp_ts::varchar
		) order by {{.SummaryOrder}})), '[]') as varchar) as summaries
		from selected_summaries sub{{if .DatapointWhere}}
		left join metric_series_cardinality msc_all on msc_all.metric_id = sub.id{{end}}{{end}}
