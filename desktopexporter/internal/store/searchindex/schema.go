// Package searchindex maintains a derived structured discovery catalogue and
// scalar token-trigram search index. Owned native telemetry remains canonical.
package searchindex

import (
	"context"
	"database/sql"
	"fmt"
)

type Executor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

// DeleteOwnersByIDs removes the named search_owners rows, their postings and
// token postings, and any dictionary entries that become unreferenced, scanning
// postings only against the bounded candidate set rather than building
// full-table hash sets over all postings or owners.
func DeleteOwnersByIDs(ctx context.Context, exec Executor, ownerIDs []int64) error {
	if len(ownerIDs) == 0 {
		return nil
	}
	dropAll := func() {
		for _, tbl := range []string{"search_gc_cand_tokens", "search_gc_cand_pairs", "search_gc_target_signals", "search_gc_target_owners"} {
			_, _ = exec.ExecContext(ctx, "drop table if exists "+tbl)
		}
	}
	dropAll()
	defer dropAll()

	if _, err := exec.ExecContext(ctx, `create or replace temp table search_gc_target_owners as
		select distinct id from (select unnest(?::bigint[]) as id) t where id is not null`, ownerIDs); err != nil {
		return err
	}
	if _, err := exec.ExecContext(ctx, `create or replace temp table search_gc_target_signals as
		select distinct (case o.signal
			when '' then 0::utinyint
			when 'span' then 1::utinyint
			when 'log' then 2::utinyint
			when 'metric' then 3::utinyint
			else 4::utinyint end) as signal
		from search_owners o
		join search_gc_target_owners t on t.id = o.id`); err != nil {
		return err
	}
	if _, err := exec.ExecContext(ctx, `create or replace temp table search_gc_cand_pairs as
		select distinct p.path_id, p.value_id
		from search_postings p
		join search_gc_target_owners t on t.id = p.owner_id`); err != nil {
		return err
	}
	if _, err := exec.ExecContext(ctx, `create or replace temp table search_gc_cand_tokens as
		select distinct tp.token_id as id
		from search_token_postings tp
		join search_gc_target_owners t on t.id = tp.owner_id
		where tp.signal in (select signal from search_gc_target_signals)`); err != nil {
		return err
	}
	for _, q := range []string{
		`delete from search_postings where owner_id in (select id from search_gc_target_owners)`,
		`delete from search_token_postings where signal in (select signal from search_gc_target_signals) and owner_id in (select id from search_gc_target_owners)`,
		`delete from search_owners where id in (select id from search_gc_target_owners)`,
	} {
		if _, err := exec.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	if err := pruneCandidatePathsAndValues(ctx, exec, "search_gc_cand_pairs"); err != nil {
		return err
	}
	return pruneCandidateTokens(ctx, exec, "search_gc_cand_tokens")
}

// CollectGarbage is part of deletion/replacement transactions, never a read
// cache. Context objects survive only while a live record references them.
func CollectGarbage(ctx context.Context, exec Executor) error {
	dropAll := func() {
		for _, tbl := range []string{"search_gc_cand_tokens", "search_gc_cand_pairs"} {
			_, _ = exec.ExecContext(ctx, "drop table if exists "+tbl)
		}
	}
	dropAll()
	defer dropAll()

	for _, q := range []string{
		`delete from search_owners c where signal='' and not exists(select 1 from search_owners r where c.ref=r.resource_ref or c.ref=r.scope_ref)`,
		`delete from search_service_resources r where not exists(select 1 from search_owners o where o.owner='resource' and o.record_key=r.resource_id::varchar)`,
		`delete from search_services s where not exists(select 1 from search_service_resources r where r.service_ref=s.ref)`,
		`create or replace temp table search_gc_cand_pairs as
		 select distinct p.path_id, p.value_id
		 from search_postings p
		 where not exists (select 1 from search_owners o where o.id = p.owner_id)`,
		`delete from search_postings p where not exists(select 1 from search_owners o where o.id=p.owner_id)`,
		`create or replace temp table search_gc_cand_tokens as
		 select distinct tp.token_id as id
		 from search_token_postings tp
		 where not exists (select 1 from search_owners o where o.id = tp.owner_id)`,
		`delete from search_token_postings tp where not exists(select 1 from search_owners o where o.id=tp.owner_id)`,
	} {
		if _, err := exec.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	if err := pruneCandidatePathsAndValues(ctx, exec, "search_gc_cand_pairs"); err != nil {
		return err
	}
	return pruneCandidateTokens(ctx, exec, "search_gc_cand_tokens")
}

func pruneDictionaryTable(ctx context.Context, exec Executor, candTable, candCol, postingTable, postingCol, dictTable string) error {
	q := fmt.Sprintf(`with cand as materialized (select distinct %s as id from %s),
		 live as materialized (
		     select distinct p.%s as id
		     from %s p
		     join cand c on c.id = p.%s
		 ),
		 dead as materialized (
		     select c.id from cand c where c.id not in (select id from live)
		 )
		 delete from %s where id in (select id from dead)`,
		candCol, candTable, postingCol, postingTable, postingCol, dictTable)
	_, err := exec.ExecContext(ctx, q)
	return err
}

func pruneCandidatePathsAndValues(ctx context.Context, exec Executor, candPairsTable string) error {
	for _, stmt := range []struct {
		col   string
		table string
	}{
		{col: "path_id", table: "search_paths"},
		{col: "value_id", table: "search_values"},
	} {
		if err := pruneDictionaryTable(ctx, exec, candPairsTable, stmt.col, "search_postings", stmt.col, stmt.table); err != nil {
			return err
		}
	}
	return nil
}

func pruneCandidateTokens(ctx context.Context, exec Executor, candTokensTable string) error {
	return pruneDictionaryTable(ctx, exec, candTokensTable, "id", "search_token_postings", "token_id", "search_tokens")
}
