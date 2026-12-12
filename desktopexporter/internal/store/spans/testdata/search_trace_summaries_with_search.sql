with search_attr_paths_0 as materialized (select id, owner, kind from search_paths where owner = $3 and is_attribute and path = $4::json and kind = $5), search_attr_vals_0 as materialized (select v.id from search_values v where v.kind = $7 and (v.value = $6)), search_raw_0 as materialized (select sp.owner_id as id from search_postings sp where sp.path_id in(select id from search_attr_paths_0) and sp.value_id in(select id from search_attr_vals_0)), search_hits_0 as (select id as candidate_id from search_raw_0), search_matched_ids as materialized (select candidate_id as id from search_hits_0), search_candidates as materialized (select distinct try_cast(split_part(root_key,':',1) as uuid) as root_trace_id, try_cast('0x'||split_part(root_key,':',2) as ubigint) as root_span_id from search_owners o where o.signal='span' and o.id in(select id from search_matched_ids)),
		eligible_spans as materialized (
			select distinct s.trace_id
			from spans s
			where ((s.trace_id, s.span_id) in(select root_trace_id, root_span_id from search_candidates)) and s.start_time >= $1::ubigint and s.start_time <= $2::ubigint
		),
		selected_trace_ids as materialized (
			select trace_id from eligible_spans
		),
		trace_summaries as (
			select distinct on (s.trace_id)
				s.trace_id,
				(s.parent_span_id is null) as has_root_span,
				case when s.parent_span_id is null then nullif(s.service_name, '') end as service_name,
				case when s.parent_span_id is null then s.name end as root_name,
				min(s.start_time) over (partition by s.trace_id) as trace_start_time,
				max(s.end_time) over (partition by s.trace_id) as trace_end_time,
				count(*) over (partition by s.trace_id) as span_count,
				count(case when s.status_code = 2 then 1 end) over (partition by s.trace_id) as error_count
			from spans s
			join selected_trace_ids selected on selected.trace_id = s.trace_id
			order by
				s.trace_id,
				case when s.parent_span_id is null then 0 else 1 end
		),
		selected_summaries as (
			select *
			from trace_summaries
			order by trace_start_time desc, trace_id asc
		),
		query_matches as materialized (
			select distinct s.trace_id, s.span_id, s.start_time
			from spans s
			join selected_summaries selected on selected.trace_id = s.trace_id
			where (s.trace_id, s.span_id) in(select root_trace_id, root_span_id from search_candidates)
		),
		matched_span_lists as (
			select trace_id as matched_trace_id, list(json_object(
				'traceID', replace(trace_id::varchar, '-', ''),
				'spanID', span_id_wire(span_id)
			) order by start_time, span_id) as matched_spans
			from query_matches
			group by trace_id
		),
		service_counts as (
			select s.trace_id, coalesce(s.service_name, '') as service_name, count(*) as span_count
			from spans s
			join selected_summaries selected on selected.trace_id = s.trace_id
			group by s.trace_id, coalesce(s.service_name, '')
		),
		ranked_services as (
			select *, row_number() over (partition by trace_id order by span_count desc, service_name) as rank
			from service_counts
		),
		service_parts as (
			select trace_id, 'service:' || service_name as key,
				coalesce(nullif(service_name, ''), 'Unknown service') as label,
				span_count, false as other
			from ranked_services where rank <= 8
			union all
			select trace_id, 'other-services', 'Other services', sum(span_count), true
			from ranked_services where rank > 8 group by trace_id
		),
		service_breakdowns as (
			select trace_id, to_json(list(json_object(
				'key', key, 'label', label, 'count', span_count, 'other', other
			) order by other, span_count desc, key)) as parts
			from service_parts group by trace_id
		)
		select cast(coalesce(to_json(list(json_object(
			'traceID',      replace(sub.trace_id::varchar, '-', ''),
			'hasRootSpan',  sub.has_root_span,
			'rootSpan',     case when sub.has_root_span then json_object(
				'serviceName', sub.service_name,
				'name',        sub.root_name
			) end,
			'startTime',    sub.trace_start_time::varchar,
			'durationNs',   case
				when sub.trace_start_time is not null
					and sub.trace_end_time is not null
					then (sub.trace_end_time::hugeint - sub.trace_start_time::hugeint)::varchar
				else null
			end,
			'spanCount',    sub.span_count,
			'errorCount',   sub.error_count,
			'serviceBreakdown', (select parts from service_breakdowns where trace_id = sub.trace_id),
			'matchedSpans', to_json(matches.matched_spans)
		) order by trace_start_time desc, trace_id asc
		)), '[]') as varchar) as summaries
		from selected_summaries sub
		join matched_span_lists matches on matches.matched_trace_id = sub.trace_id
