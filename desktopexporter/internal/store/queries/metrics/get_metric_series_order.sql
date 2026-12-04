-- Filter metric_points directly by metric, timestamp bounds, and requested series.
with requested as materialized (
    select distinct try_cast(id as uuid) as id
    from (select unnest($4::varchar[]) as id)
    where try_cast(id as uuid) is not null
), selected_series as materialized (
    select d.series_id::varchar as id,
        first(d.attributes order by r.received_order, d.id) as attributes
    from metric_points d
    join metric_records r on r.record_id = d.record_id
    join requested q on q.id = d.series_id
    where d.metric_id = $1::uuid
      and (list_extract($2::ubigint[], 1) is null or d.timestamp >= list_extract($2::ubigint[], 1))
      and (list_extract($3::ubigint[], 1) is null or d.timestamp <= list_extract($3::ubigint[], 1))
    group by d.series_id
), column_parts as materialized (
    select s.id, variant_to_parquet_variant(attribute_native_field(
        variant_to_parquet_variant(variant_normalize(s.attributes))::struct(metadata blob, value blob),
        $5::varchar))::struct(metadata blob, value blob) as parts
    from selected_series s
    where list_contains(variant_keys(s.attributes), $5::varchar)
), value_info as materialized (
    select parts, otel_metric_sort_info(parts.metadata, parts.value) as info
    from (select distinct parts from column_parts)
), cells as (
    select s.id, coalesce(v.info.label, '[absent]') as label,
        coalesce(v.info.signature, '[]') as signature,
        coalesce(v.info.kind, 'missing') as kind, v.info.numericKey as numeric_key
    from selected_series s left join column_parts c using (id)
    left join value_info v using (parts)
), displays as materialized (
    select *, case
        when count(distinct signature) over (partition by label) <= 1 then label
        when count(distinct signature) over (partition by label, kind) <= 1 then label || ' (' || kind || ')'
        else signature end as display
    from cells
), text_keys as materialized (
    select display, signature, otel_metric_text_sort_key(display, true) as display_key,
        otel_metric_text_sort_key(signature, false) as signature_key
    from (select distinct display, signature from displays)
), ordered as (
    select id as seriesRef, row_number() over (order by
        (numeric_key is null) asc,
        numeric_key {{if .Descending}}desc{{else}}asc{{end}},
        display_key {{if .Descending}}desc{{else}}asc{{end}},
        signature_key {{if .Descending}}desc{{else}}asc{{end}},
        id asc) as position
    from displays join text_keys using (display, signature)
)
{{if arrow}}
select seriesRef from ordered order by position
{{else}}
select coalesce(to_json(list(seriesRef order by position)), '[]'::json)::varchar from ordered
{{end}}
