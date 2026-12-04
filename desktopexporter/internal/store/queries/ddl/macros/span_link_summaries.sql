-- Read-time presentation metadata, never received link attributes. A target
-- must match both IDs; missing or invalid targets remain in the result.
-- Omit owner_span_id to resolve the links for a whole trace in one query.
create or replace macro span_link_summaries(owner_trace_id, owner_span_id := null) as table (
    select l.*,
        json_object(
            'target', case when target.span_id is not null then json_object(
                'name', coalesce(target.name, ''),
                'serviceName', target.service_name
            ) else null end
        ) as summary
    from (
        select s.l.id as id, s.trace_id, s.span_id, s.l.linked_trace_id as linked_trace_id,
               s.l.linked_span_id as linked_span_id, s.l.trace_state as trace_state,
               s.l.attributes as attributes, s.l.dropped_attributes_count as dropped_attributes_count,
               s.l.flags as flags, s.l.ordinal as ordinal
        from (
            select trace_id, span_id, unnest(links) as l
            from spans
            where trace_id = owner_trace_id
              and (owner_span_id is null or span_id = owner_span_id)
        ) s
    ) l
    left join spans target on target.trace_id = l.linked_trace_id and target.span_id = l.linked_span_id
)
