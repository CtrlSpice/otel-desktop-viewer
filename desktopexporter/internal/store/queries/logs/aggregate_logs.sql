{{if .CTEs}}{{.CTEs}},{{else}}with{{end}}{{if .ExtractedSelects}}
		extracted as materialized (
			select
				{{if .StepParam}}((coalesce(nullif(l.timestamp, 0), l.observed_timestamp) // {{.StepParam}}::ubigint) * {{.StepParam}}::ubigint){{else}}null::ubigint{{end}} as bucket_start{{range $expr := .ExtractedSelects}},
				{{$expr}}{{end}}
			{{.From}}
			where {{.Where}}
		),
		typed as materialized (
			select
				bucket_start{{range $expr := .TypeSelects}},
				{{$expr}}{{end}}
			from extracted
		),{{end}}
		grouped as materialized (
			select
				{{if .ExtractedSelects}}bucket_start{{else}}{{if .StepParam}}((coalesce(nullif(l.timestamp, 0), l.observed_timestamp) // {{.StepParam}}::ubigint) * {{.StepParam}}::ubigint){{else}}null::ubigint{{end}}{{end}} as bucket_start{{range $i, $expr := .GroupExprs}},
				{{$expr}} as g_{{$i}}{{end}},
				count(*)::bigint as grp_count
			{{if .ExtractedSelects}}from typed{{else}}{{.From}}
			where {{.Where}}{{end}}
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
			limit {{.LimitProbeParam}}
		),
		trimmed as (
			select *
			from capped
			limit {{.LimitParam}}
		)
		select cast(json_object(
			'total', (select total from total_count),
			'truncated', (select count(*) from capped) > (select count(*) from trimmed),
			'groups', coalesce((
				select to_json(list(json_object(
					'bucketStart', cast(bucket_start as varchar),
					'values', json_object({{range $i, $p := .GroupLabelParams}}{{if $i}}, {{end}}{{$p}}, g_{{$i}}{{end}}),
					'count', grp_count
				) order by bucket_start asc nulls last, grp_count desc{{range $i, $_ := .GroupExprs}}, g_{{$i}} asc{{end}}))
				from trimmed
			), '[]'::json)
		) as varchar) as result
