// Package searchindex maintains a derived structured discovery catalogue and
// root-grain scalar token-trigram search index. Owned native telemetry remains canonical.
package searchindex

import (
	"context"
	"database/sql"
	"fmt"
)

type Executor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func deletedRowCount(res sql.Result) (int64, bool) {
	if res == nil {
		return 0, false
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, false
	}
	return n, true
}

func hasRowsAffected(res sql.Result) bool {
	n, ok := deletedRowCount(res)
	if !ok {
		return true
	}
	return n > 0
}

func dropTargetOwnerTempTables(ctx context.Context, exec Executor) {
	for _, tbl := range []string{
		"search_gc_cand_tokens",
		"search_gc_cand_pairs",
		"search_gc_dead_ctx",
		"search_gc_cand_ctx",
		"search_gc_target_owners",
	} {
		_, _ = exec.ExecContext(ctx, "drop table if exists "+tbl)
	}
}

// DeleteSignalOwners removes every search_owners row for signal along with any
// contexts, token postings, service entries, postings, and dictionary rows that
// become unreferenced. Reports whether any signal owner rows were deleted,
// failing open to true when the driver does not report RowsAffected.
func DeleteSignalOwners(ctx context.Context, exec Executor, signal string) (bool, error) {
	if signal == "" {
		return false, fmt.Errorf("searchindex: signal must not be empty")
	}
	dropTargetOwnerTempTables(ctx, exec)
	if _, err := exec.ExecContext(ctx, `create or replace temp table search_gc_target_owners as
		select id, resource_ref, scope_ref
		from search_owners
		where signal = ?`, signal); err != nil {
		dropTargetOwnerTempTables(ctx, exec)
		return false, err
	}
	return deleteTargetOwnersWithContextGC(ctx, exec)
}

// DeleteOwnersByRootUUIDs removes search_owners rows for signal whose root_key
// UUID matches rootIDs along with any newly unreferenced contexts, token postings,
// service entries, postings, and dictionary rows. Reports whether any signal
// owner rows were deleted, failing open to true when RowsAffected is unavailable.
func DeleteOwnersByRootUUIDs(ctx context.Context, exec Executor, signal string, rootIDs []string) (bool, error) {
	if signal == "" {
		return false, fmt.Errorf("searchindex: signal must not be empty")
	}
	if len(rootIDs) == 0 {
		return false, nil
	}
	dropTargetOwnerTempTables(ctx, exec)
	if _, err := exec.ExecContext(ctx, `create or replace temp table search_gc_target_owners as
		select id, resource_ref, scope_ref
		from search_owners
		where signal = ? and try_cast(root_key as uuid) in (select id from uuid_list(?))`, signal, rootIDs); err != nil {
		dropTargetOwnerTempTables(ctx, exec)
		return false, err
	}
	return deleteTargetOwnersWithContextGC(ctx, exec)
}

// DeleteSpanOwnersByTraceIDs removes span, event, and link search_owners rows for
// traceIDs along with any newly unreferenced contexts, token postings, service
// entries, postings, and dictionary rows. Reports whether any signal owner rows
// were deleted, failing open to true when RowsAffected is unavailable.
func DeleteSpanOwnersByTraceIDs(ctx context.Context, exec Executor, traceIDs []string) (bool, error) {
	if len(traceIDs) == 0 {
		return false, nil
	}
	dropTargetOwnerTempTables(ctx, exec)
	if _, err := exec.ExecContext(ctx, `create or replace temp table search_gc_target_owners as
		select id, resource_ref, scope_ref
		from search_owners
		where signal = 'span' and try_cast(split_part(root_key, ':', 1) as uuid) in (select id from uuid_list(?))`, traceIDs); err != nil {
		dropTargetOwnerTempTables(ctx, exec)
		return false, err
	}
	return deleteTargetOwnersWithContextGC(ctx, exec)
}

// deleteTargetOwnersWithContextGC expects search_gc_target_owners(id, resource_ref, scope_ref)
// to be populated before entry and drops all targeted GC temp tables before returning.
// Returns false only when RowsAffected confirms zero deleted owner rows.
func deleteTargetOwnersWithContextGC(ctx context.Context, exec Executor) (bool, error) {
	defer dropTargetOwnerTempTables(ctx, exec)

	res, err := exec.ExecContext(ctx, `delete from search_owners where id in (select id from search_gc_target_owners)`)
	if err != nil {
		return false, err
	}
	deletedOwners, ok := deletedRowCount(res)
	if ok && deletedOwners == 0 {
		return false, nil
	}

	if _, err := exec.ExecContext(ctx, `create or replace temp table search_gc_cand_ctx as
		select resource_ref as ref from search_gc_target_owners where resource_ref is not null
		union
		select scope_ref as ref from search_gc_target_owners where scope_ref is not null`); err != nil {
		return false, err
	}
	if _, err := exec.ExecContext(ctx, `create or replace temp table search_gc_dead_ctx as
		select c.id,
		       (case c.owner when 'resource' then 0::utinyint else 1::utinyint end) as signal_code,
		       try_cast(c.record_key as uuid) as root_id
		from (
		    select o.id, o.ref, o.owner, o.record_key
		    from search_owners o
		    join search_gc_cand_ctx cand on cand.ref = o.ref
		    where o.signal = ''
		) c
		anti join (
		    select resource_ref as ref from search_owners where resource_ref is not null
		    union all
		    select scope_ref as ref from search_owners where scope_ref is not null
		) live on live.ref = c.ref`); err != nil {
		return false, err
	}
	deadCtxRes, err := exec.ExecContext(ctx, `delete from search_owners where id in (select id from search_gc_dead_ctx)`)
	if err != nil {
		return false, err
	}
	if hasRowsAffected(deadCtxRes) {
		if _, err := exec.ExecContext(ctx, `create or replace temp table search_gc_cand_tokens as
			select distinct tp.token_id as id
			from search_token_postings tp
			join search_gc_dead_ctx dc on dc.signal_code = tp.signal and dc.root_id = tp.root_id`); err != nil {
			return false, err
		}
		delTokRes, err := exec.ExecContext(ctx, `delete from search_token_postings tp
			where tp.signal in (0::utinyint, 1::utinyint)
			  and exists (select 1 from search_gc_dead_ctx dc where dc.signal_code = tp.signal and dc.root_id = tp.root_id)`)
		if err != nil {
			return false, err
		}
		if hasRowsAffected(delTokRes) {
			if err := pruneCandidateTokens(ctx, exec, "search_gc_cand_tokens"); err != nil {
				return false, err
			}
		}
		delSvcRes, err := exec.ExecContext(ctx, `delete from search_service_resources
			where resource_id in (select root_id from search_gc_dead_ctx where signal_code = 0::utinyint and root_id is not null)`)
		if err != nil {
			return false, err
		}
		if hasRowsAffected(delSvcRes) {
			if _, err := exec.ExecContext(ctx, `delete from search_services s
				where not exists (select 1 from search_service_resources r where r.service_ref = s.ref)`); err != nil {
				return false, err
			}
		}
		if _, err := exec.ExecContext(ctx, `insert into search_gc_target_owners (id, resource_ref, scope_ref)
			select id, null, null from search_gc_dead_ctx`); err != nil {
			return false, err
		}
	}

	if _, err := exec.ExecContext(ctx, `create or replace temp table search_gc_cand_pairs as
		select distinct p.path_id, p.value_id
		from search_postings p
		join search_gc_target_owners t on t.id = p.owner_id`); err != nil {
		return false, err
	}
	delPostingsRes, err := exec.ExecContext(ctx, `delete from search_postings where owner_id in (select id from search_gc_target_owners)`)
	if err != nil {
		return false, err
	}
	if hasRowsAffected(delPostingsRes) {
		if err := pruneCandidatePathsAndValues(ctx, exec, "search_gc_cand_pairs"); err != nil {
			return false, err
		}
	}
	return true, nil
}

// DeleteOwnersByIDs removes the named search_owners rows, their attribute postings,
// and any dictionary entries that become unreferenced, without full-table owner scans.
func DeleteOwnersByIDs(ctx context.Context, exec Executor, ownerIDs []int64) error {
	if len(ownerIDs) == 0 {
		return nil
	}
	dropAll := func() {
		for _, tbl := range []string{"search_gc_cand_pairs", "search_gc_target_owners"} {
			_, _ = exec.ExecContext(ctx, "drop table if exists "+tbl)
		}
	}
	dropAll()
	defer dropAll()

	if _, err := exec.ExecContext(ctx, `create or replace temp table search_gc_target_owners as
		select distinct id from (select unnest(?::bigint[]) as id) t where id is not null`, ownerIDs); err != nil {
		return err
	}
	if _, err := exec.ExecContext(ctx, `create or replace temp table search_gc_cand_pairs as
		select distinct p.path_id, p.value_id
		from search_postings p
		join search_gc_target_owners t on t.id = p.owner_id`); err != nil {
		return err
	}
	delPostingsRes, err := exec.ExecContext(ctx, `delete from search_postings where owner_id in (select id from search_gc_target_owners)`)
	if err != nil {
		return err
	}
	if _, err := exec.ExecContext(ctx, `delete from search_owners where id in (select id from search_gc_target_owners)`); err != nil {
		return err
	}
	if hasRowsAffected(delPostingsRes) {
		return pruneCandidatePathsAndValues(ctx, exec, "search_gc_cand_pairs")
	}
	return nil
}

// DeleteRootTokenPostings removes root-grain token postings for specific dead
// root UUIDs under signalCode and prunes orphaned search_tokens.
func DeleteRootTokenPostings(ctx context.Context, exec Executor, signalCode uint8, rootIDs []string) error {
	if len(rootIDs) == 0 {
		return nil
	}
	dropAll := func() {
		for _, tbl := range []string{"search_gc_cand_tokens", "search_gc_target_roots"} {
			_, _ = exec.ExecContext(ctx, "drop table if exists "+tbl)
		}
	}
	dropAll()
	defer dropAll()

	if _, err := exec.ExecContext(ctx, `create or replace temp table search_gc_target_roots as
		select distinct id from uuid_list(?)`, rootIDs); err != nil {
		return err
	}
	if _, err := exec.ExecContext(ctx, `create or replace temp table search_gc_cand_tokens as
		select distinct tp.token_id as id
		from search_token_postings tp
		where tp.signal = ?::utinyint and tp.root_id in (select id from search_gc_target_roots)`, int(signalCode)); err != nil {
		return err
	}
	delRes, err := exec.ExecContext(ctx, `delete from search_token_postings
		where signal = ?::utinyint and root_id in (select id from search_gc_target_roots)`, int(signalCode))
	if err != nil {
		return err
	}
	if hasRowsAffected(delRes) {
		return pruneCandidateTokens(ctx, exec, "search_gc_cand_tokens")
	}
	return nil
}

// DeleteSignalTokenPostings removes every token posting for signalCode and prunes
// any search_tokens that become unreferenced.
func DeleteSignalTokenPostings(ctx context.Context, exec Executor, signalCode uint8) error {
	dropAll := func() {
		_, _ = exec.ExecContext(ctx, "drop table if exists search_gc_cand_tokens")
	}
	dropAll()
	defer dropAll()

	if _, err := exec.ExecContext(ctx, `create or replace temp table search_gc_cand_tokens as
		select distinct token_id as id
		from search_token_postings
		where signal = ?::utinyint`, int(signalCode)); err != nil {
		return err
	}
	delRes, err := exec.ExecContext(ctx, `delete from search_token_postings where signal = ?::utinyint`, int(signalCode))
	if err != nil {
		return err
	}
	if hasRowsAffected(delRes) {
		return pruneCandidateTokens(ctx, exec, "search_gc_cand_tokens")
	}
	return nil
}

// CollectAttributeAndContextGarbage sweeps orphaned shared contexts, service entries,
// and attribute postings/paths/values without scanning root token postings across unrelated signals.
func CollectAttributeAndContextGarbage(ctx context.Context, exec Executor) error {
	dropAll := func() {
		for _, tbl := range []string{"search_gc_cand_tokens", "search_gc_cand_pairs", "search_gc_dead_ctx"} {
			_, _ = exec.ExecContext(ctx, "drop table if exists "+tbl)
		}
	}
	dropAll()
	defer dropAll()

	if _, err := exec.ExecContext(ctx, `create or replace temp table search_gc_dead_ctx as
		select c.id,
		       (case c.owner when 'resource' then 0::utinyint else 1::utinyint end) as signal_code,
		       try_cast(c.record_key as uuid) as root_id
		from (
		    select id, ref, owner, record_key
		    from search_owners
		    where signal = ''
		) c
		anti join (
		    select resource_ref as ref from search_owners where resource_ref is not null
		    union all
		    select scope_ref as ref from search_owners where scope_ref is not null
		) live on live.ref = c.ref`); err != nil {
		return err
	}
	deadCtxRes, err := exec.ExecContext(ctx, `delete from search_owners where id in (select id from search_gc_dead_ctx)`)
	if err != nil {
		return err
	}
	if hasRowsAffected(deadCtxRes) {
		if _, err := exec.ExecContext(ctx, `create or replace temp table search_gc_cand_tokens as
			select distinct tp.token_id as id
			from search_token_postings tp
			join search_gc_dead_ctx dc on dc.signal_code = tp.signal and dc.root_id = tp.root_id`); err != nil {
			return err
		}
		delTokRes, err := exec.ExecContext(ctx, `delete from search_token_postings tp
			where tp.signal in (0::utinyint, 1::utinyint)
			  and exists (select 1 from search_gc_dead_ctx dc where dc.signal_code = tp.signal and dc.root_id = tp.root_id)`)
		if err != nil {
			return err
		}
		if hasRowsAffected(delTokRes) {
			if err := pruneCandidateTokens(ctx, exec, "search_gc_cand_tokens"); err != nil {
				return err
			}
		}
	}
	for _, q := range []string{
		`delete from search_service_resources r where not exists(select 1 from search_owners o where o.owner='resource' and o.record_key=r.resource_id::varchar)`,
		`delete from search_services s where not exists(select 1 from search_service_resources r where r.service_ref=s.ref)`,
		`create or replace temp table search_gc_cand_pairs as
		 select distinct p.path_id, p.value_id
		 from search_postings p
		 where not exists (select 1 from search_owners o where o.id = p.owner_id)`,
	} {
		if _, err := exec.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	postingsRes, err := exec.ExecContext(ctx, `delete from search_postings p where not exists(select 1 from search_owners o where o.id=p.owner_id)`)
	if err != nil {
		return err
	}
	if hasRowsAffected(postingsRes) {
		return pruneCandidatePathsAndValues(ctx, exec, "search_gc_cand_pairs")
	}
	return nil
}

// CollectGarbage is part of deletion/replacement transactions, never a read
// cache. Context objects and root-grain token postings survive only while live
// native records reference them.
func CollectGarbage(ctx context.Context, exec Executor) error {
	if err := CollectAttributeAndContextGarbage(ctx, exec); err != nil {
		return err
	}
	dropAll := func() {
		for _, tbl := range []string{"search_gc_cand_tokens", "search_gc_dead_roots"} {
			_, _ = exec.ExecContext(ctx, "drop table if exists "+tbl)
		}
	}
	dropAll()
	defer dropAll()

	deadWhere := `not (
		(tp.signal = 0::utinyint and tp.root_id in (select try_cast(o.record_key as uuid) from search_owners o where o.signal='' and o.owner='resource'))
		or (tp.signal = 1::utinyint and tp.root_id in (select try_cast(o.record_key as uuid) from search_owners o where o.signal='' and o.owner='scope'))
		or (tp.signal = 2::utinyint and tp.root_id in (select distinct s.trace_id from spans s))
		or (tp.signal = 3::utinyint and tp.root_id in (select l.id from logs l))
		or (tp.signal = 4::utinyint and tp.root_id in (select distinct m.id from metric_records m))
		or (tp.signal = 5::utinyint and tp.root_id in (select distinct e.id from eval_records e))
	)`
	for _, q := range []string{
		`create or replace temp table search_gc_dead_roots as
		 select distinct tp.signal, tp.root_id
		 from search_token_postings tp
		 where ` + deadWhere,
		`create or replace temp table search_gc_cand_tokens as
		 select distinct tp.token_id as id
		 from search_token_postings tp
		 join search_gc_dead_roots dr on dr.signal = tp.signal and dr.root_id = tp.root_id`,
		`delete from search_token_postings tp
		 where exists (select 1 from search_gc_dead_roots dr where dr.signal = tp.signal and dr.root_id = tp.root_id)`,
	} {
		if _, err := exec.ExecContext(ctx, q); err != nil {
			return err
		}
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
