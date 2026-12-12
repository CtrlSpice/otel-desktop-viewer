package searchindex

import "context"

// Accepted native telemetry owners are new, and Resource/Scope objects are
// immutable content identities. Missing refs are checked before insert so an
// existing shared context does not acquire duplicate entry links or tokens.
// All inserts belong to the enclosing native mutation transaction.
func writeNewOwners(ctx context.Context, exec Executor, owners [][]string, paths, values map[string][]string, refs, pathRefs, valueRefs []string, tokens *tokenStage) error {
	dropAll := func() {
		for _, tbl := range []string{"search_append_added_owners", "search_append_new_refs", "search_append_incoming"} {
			_, _ = exec.ExecContext(ctx, "drop table if exists "+tbl)
		}
	}
	dropAll()
	defer dropAll()

	if err := stageOwnersTable(ctx, exec, "search_append_incoming", owners); err != nil {
		return err
	}
	for _, stmt := range []string{
		`create or replace temp table search_append_new_refs as
		 select i.ref, i.local_id
		 from search_append_incoming i
		 where not exists (select 1 from search_owners o where o.ref = i.ref)`,
		`insert into search_owners(ref,signal,owner,root_key,record_key,parent_ref,resource_ref,scope_ref,fingerprint)
		 select i.ref,i.signal,i.owner,i.root_key,i.record_key,nullif(i.parent_ref,''),nullif(i.resource_ref,''),nullif(i.scope_ref,''),i.fingerprint
		 from search_append_incoming i
		 join search_append_new_refs nr using(ref)
		 on conflict(ref) do nothing`,
		`create or replace temp table search_append_added_owners as
		 select o.id, o.ref, o.signal, o.owner, o.record_key, nr.local_id
		 from search_owners o
		 join search_append_new_refs nr using(ref)`,
	} {
		if _, err := exec.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	if err := writeAttributePostings(ctx, exec, "search_append_added_owners", paths, values, refs, pathRefs, valueRefs); err != nil {
		return err
	}
	return tokens.write(ctx, exec, "search_append_added_owners", true)
}
