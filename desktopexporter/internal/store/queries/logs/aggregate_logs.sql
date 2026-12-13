{{if .CTEs}}{{.CTEs}},{{else}}with{{end}}
		filtered_base as materialized (
			select l.timestamp, l.observed_timestamp, l.service_name, l.severity_text, l.severity_number, l.event_name, l.attributes, l.resource
			{{.From}}
			where {{.Where}}
		),
		projected as (
			select
				{{if .HasStep}}((coalesce(nullif(l.timestamp, 0), l.observed_timestamp) // ?::ubigint) * ?::ubigint){{else}}null::ubigint{{end}} as bucket_start{{range $i, $expr := .GroupExprs}},
				{{$expr}} as g_{{$i}}{{end}}
			from filtered_base l
		),
		grouped as (
			select bucket_start{{range $i, $_ := .GroupExprs}}, g_{{$i}}{{end}}, count(*)::bigint as grp_count
			from projected
			group by bucket_start{{range $i, $_ := .GroupExprs}}, g_{{$i}}{{end}}
		),
		total_count as (
			select coalesce(sum(grp_count), 0)::bigint as total
			from grouped
		),
		capped as (
			select *
			from grouped
			order by bucket_start asc nulls last, grp_count desc{{range $i, $_ := .GroupExprs}}, g_{{$i}} asc{{end}}
			limit ?
		),
		trimmed as (
			select *
			from capped
			limit ?
		)
		select cast(json_object(
			'total', (select total from total_count),
			'truncated', (select count(*) from capped) > (select count(*) from trimmed),
			'groups', coalesce((
				select to_json(list(json_object(
					'bucketStart', cast(bucket_start as varchar),
					'values', json_object({{range $i, $_ := .GroupExprs}}{{if $i}}, {{end}}?, g_{{$i}}{{end}}),
					'count', grp_count
				) order by bucket_start asc nulls last, grp_count desc{{range $i, $_ := .GroupExprs}}, g_{{$i}} asc{{end}}))
				from trimmed
			), '[]'::json)
		) as varchar) as result
