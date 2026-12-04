package searchindex

import (
	"context"
	"database/sql"
	"encoding/json"
)

func definitionRows(signal, traceID string) (string, []any, error) {
	normalized, err := NormalizeSignal(signal)
	if err != nil {
		return "", nil, err
	}
	if traceID != "" {
		// Child owners use the enclosing span's root key. Shared resource/scope
		// owners are included only through references from this trace.
		q := `with trace_owners as materialized (
 select id,resource_ref,scope_ref from search_owners
 where signal=$1 and owner in ('span','event','link') and try_cast(split_part(root_key,':',1) as uuid)=$2::uuid
), discovery_context_refs as materialized (
 select resource_ref as ref from trace_owners where resource_ref is not null
 union
 select scope_ref as ref from trace_owners where scope_ref is not null
), discovery_owners as materialized (
 select id from trace_owners
 union all
 select o.id from search_owners o join discovery_context_refs r using(ref) where o.signal=''
)
select p.id,p.key,p.attribute_scope,p.owner,p.path::varchar as path,p.kind,0::bigint as match_count
from search_paths p
where p.is_attribute and p.owner in ('span','event','link','resource','scope')
  and exists (select 1 from search_postings l join discovery_owners o on o.id=l.owner_id where l.path_id=p.id)`
		return `select *,row_number() over(order by key,owner,kind,path) as ordinal from (` + q + `) definitions`, []any{normalized, traceID}, nil
	}
	if normalized == "span" {
		q, args, err := unselectedDiscoverySQL(DiscoveryOptions{Signal: normalized}, true)
		if err != nil {
			return "", nil, err
		}
		return `select *,row_number() over(order by ` + discoveryOrder + `) as ordinal from (` + q + `) definitions`, args, nil
	}
	q := `with ` + discoveryContextCTEs("$1") + `
select p.id,p.key,p.attribute_scope,p.owner,p.path::varchar as path,p.kind,0::bigint as match_count
from search_paths p
where p.is_attribute and ` + signalPathOwners + `
  and ((p.owner not in ('resource','scope') and exists (select 1 from search_postings l where l.path_id=p.id))
    or (p.owner in ('resource','scope') and exists (select 1 from search_postings l join discovery_context_owners c on c.id=l.owner_id where l.path_id=p.id)))`
	return `select *,row_number() over(order by key,attribute_scope,kind,path) as ordinal from (` + q + `) definitions`, []any{normalized}, nil
}

func DefinitionsJSON(ctx context.Context, db *sql.DB, signal, traceID string) (json.RawMessage, error) {
	q, args, err := definitionRows(signal, traceID)
	if err != nil {
		return nil, err
	}
	var raw []byte
	err = db.QueryRowContext(ctx, `select coalesce(to_json(list(json_object(
 'name',key,'attributeScope',attribute_scope,'owner',owner,'path',path::json,'type',kind)
 order by ordinal)),json('[]'))::varchar from (`+q+`) definitions`, args...).Scan(&raw)
	return json.RawMessage(raw), err
}

func DefinitionsArrowSQL(signal, traceID string) (string, []any, error) {
	q, args, err := definitionRows(signal, traceID)
	if err != nil {
		return "", nil, err
	}
	return `select key as name,attribute_scope as attributeScope,owner,` + nativePath + ` as path,kind as type from (` + q + `) definitions order by ordinal`, args, nil
}
