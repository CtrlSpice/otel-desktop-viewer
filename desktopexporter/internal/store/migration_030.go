package store

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"runtime"
	"sync"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/arrowbridge"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/ingest"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/queries"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/schema"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/searchindex"
	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
)

const (
	mig30ArrowChunkSize      = 65_536
	mig30TokenBucketCount    = 32
	mig30TokenDedupBatch     = 8
	mig30HotTokenCacheCap    = 200_000
	mig30ValueCacheCap       = 150_000
	mig30OwnerBucketSpan     = 25_000
	mig30MaxBatchPostings    = 1_500_000
	mig30MaxBatchValues      = 80_000
	mig30PostingsCommitEvery = 25
	mig30ValueReclaimChunk   = 1_000_000
	mig30PostingsCopyChunk   = 5_000_000
	mig30MaxStageCopyRows    = 1_000_000
	mig30MaxTextBatchBytes   = 16 << 20
)

var errMig30BatchFull = errors.New("migration 030 text batch full")

type mig30IDRange struct {
	lo int64
	hi int64
}

func isMigration030(m schema.Migration) bool {
	return m.Version == 30 && m.Name == "030_token_search_and_flat_eval_steps.sql"
}

func hasMigration030(pending []schema.Migration) bool {
	for _, m := range pending {
		if isMigration030(m) {
			return true
		}
	}
	return false
}

func ensureArrowExtensionLoaded(ctx context.Context, conn driver.Conn) error {
	loaded, err := rawQueryBool(ctx, conn,
		`select exists(select 1 from duckdb_extensions() where extension_name = 'otel_arrow' and loaded)`)
	if err != nil {
		return err
	}
	if loaded {
		return nil
	}
	return arrowbridge.Load(ctx, conn)
}

func checkpointDB(ctx context.Context, conn driver.Conn) error {
	return rawExec(ctx, conn, `checkpoint`)
}

func applyChainWithMigration030(ctx context.Context, rawConn driver.Conn, current, target int, pending []schema.Migration, ddl []queries.Statement) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	var before030 []schema.Migration
	var mig030 schema.Migration
	var after030 []schema.Migration
	seen030 := false
	for _, m := range pending {
		if isMigration030(m) {
			mig030 = m
			seen030 = true
			continue
		}
		if !seen030 {
			before030 = append(before030, m)
		} else {
			after030 = append(after030, m)
		}
	}

	if len(before030) > 0 {
		if err := ingest.InTransaction(ctx, rawConn, func() error {
			for _, m := range before030 {
				if err := rawExec(ctx, rawConn, m.SQL); err != nil {
					return fmt.Errorf("migration %s (schema %d to %d): %w", m.Name, m.Version-1, m.Version, err)
				}
			}
			lastVersion := before030[len(before030)-1].Version
			if err := rawExec(ctx, rawConn, `update schema_meta set version = ?`, lastVersion); err != nil {
				return fmt.Errorf("update schema version: %w", err)
			}
			return ctx.Err()
		}); err != nil {
			return err
		}
		if err := checkpointDB(ctx, rawConn); err != nil {
			return err
		}
	}

	if err := applyMigration030(ctx, rawConn, mig030.SQL, target, ddl, len(after030) == 0); err != nil {
		return fmt.Errorf("migration %s (schema %d to %d): %w", mig030.Name, mig030.Version-1, mig030.Version, err)
	}

	if len(after030) > 0 {
		if err := ingest.InTransaction(ctx, rawConn, func() error {
			for _, m := range after030 {
				if err := rawExec(ctx, rawConn, m.SQL); err != nil {
					return fmt.Errorf("migration %s (schema %d to %d): %w", m.Name, m.Version-1, m.Version, err)
				}
			}
			return applyDDLAndStamp(ctx, rawConn, 30, target, ddl)
		}); err != nil {
			return err
		}
		return checkpointDB(ctx, rawConn)
	}
	return nil
}

// applyMigration030 executes Migration 030 across bounded stage transactions with
// explicit checkpoints between heavy backfills and catalogue reclamation so DuckDB
// flushes LocalStorage and ART index allocations cleanly inside 2 GiB RAM.
// Once _mig30_reclaim_started is committed, Stage 1-4 outputs are preserved so
// resume after crash picks up reclamation without dropping populated token postings.
func applyMigration030(ctx context.Context, conn driver.Conn, ddlSQL string, target int, ddl []queries.Statement, isFinalVersion bool) error {
	reclaimStarted, err := rawQueryBool(ctx, conn,
		`select exists(select 1 from duckdb_tables() where database_name = current_database() and schema_name = current_schema() and table_name = '_mig30_reclaim_started')`)
	if err != nil {
		return err
	}
	if !reclaimStarted {
		if err := ingest.InTransaction(ctx, conn, func() error {
			if err := cleanupPartialMigration030(ctx, conn); err != nil {
				return err
			}
			return rawExec(ctx, conn, ddlSQL)
		}); err != nil {
			return err
		}
		if err := checkpointDB(ctx, conn); err != nil {
			return err
		}

		if err := migrateEvalSteps030(ctx, conn); err != nil {
			return err
		}
		if err := backfillSearchTokens030(ctx, conn); err != nil {
			return err
		}
		usedTokens, err := backfillTokenPostings030(ctx, conn)
		if err != nil {
			return err
		}
		if err := pruneUnusedTokens030(ctx, conn, usedTokens); err != nil {
			return err
		}
		usedTokens = nil

		if err := ingest.InTransaction(ctx, conn, func() error {
			if err := rawExec(ctx, conn, `create or replace table _mig30_reclaim_started (stage varchar not null)`); err != nil {
				return err
			}
			return rawExec(ctx, conn, `insert into _mig30_reclaim_started values ('postings')`)
		}); err != nil {
			return err
		}
		if err := checkpointDB(ctx, conn); err != nil {
			return err
		}
	} else if err := cleanupPartialReclaim030(ctx, conn); err != nil {
		return err
	}

	if err := reclaimNonAttributeCatalogue030(ctx, conn); err != nil {
		return err
	}

	if err := ingest.InTransaction(ctx, conn, func() error {
		if err := rawExec(ctx, conn, `drop table if exists _mig30_reclaim_started`); err != nil {
			return err
		}
		if err := rawExec(ctx, conn, `alter table eval_records drop column if exists steps`); err != nil {
			return err
		}
		if err := ensureEvalStepTurnColumn030(ctx, conn); err != nil {
			return err
		}
		if err := rawExec(ctx, conn, evalViewsDDL030); err != nil {
			return err
		}
		if isFinalVersion {
			return applyDDLAndStamp(ctx, conn, 29, target, ddl)
		}
		return rawExec(ctx, conn, `update schema_meta set version = 30`)
	}); err != nil {
		return err
	}
	return checkpointDB(ctx, conn)
}

func cleanupPartialReclaim030(ctx context.Context, conn driver.Conn) error {
	return rawExec(ctx, conn, `
		drop table if exists _mig30_live_vals;
		drop table if exists _mig30_search_postings_new;
		drop table if exists _mig30_search_values_new;
	`)
}

func cleanupPartialMigration030(ctx context.Context, conn driver.Conn) error {
	return rawExec(ctx, conn, `
		drop view if exists eval_steps;
		drop view if exists eval_grades;
		drop view if exists eval_results;
		drop view if exists eval_cases;
		drop view if exists eval_experiments;
		drop table if exists _mig30_rec_steps;
		drop table if exists _mig30_eval_step_rows_new;
		drop table if exists _mig30_latest_results;
		drop table if exists _mig30_tok_cand;
		drop table if exists _mig30_bvt;
		drop table if exists _mig30_bt;
		drop table if exists _mig30_miss_v;
		drop table if exists _mig30_bp;
		drop table if exists _mig30_path_tokens;
		drop table if exists _mig30_postings_stage;
		drop table if exists _mig30_dead_tokens;
		drop table if exists _mig30_live_vals;
		drop table if exists _mig30_search_postings_new;
		drop table if exists _mig30_search_values_new;
		drop table if exists eval_step_payloads;
		drop table if exists eval_step_rows;
		drop table if exists search_token_postings;
		drop table if exists search_tokens;
		drop sequence if exists search_token_ids;
	`)
}

func migrateEvalSteps030(ctx context.Context, conn driver.Conn) error {
	defer func() {
		_, _ = conn.(driver.ExecerContext).ExecContext(context.Background(), `drop table if exists _mig30_rec_steps`, nil)
		_, _ = conn.(driver.ExecerContext).ExecContext(context.Background(), `drop table if exists _mig30_latest_results`, nil)
	}()

	var recordIDs []string
	if err := rawQueryRows(ctx, conn, `select record_id::varchar from eval_records order by received_order asc`, nil, 1, func(vals []driver.Value) error {
		id, err := asString(vals[0])
		if err != nil {
			return err
		}
		recordIDs = append(recordIDs, id)
		return nil
	}); err != nil {
		return err
	}
	if len(recordIDs) == 0 {
		return nil
	}

	if err := ingest.InTransaction(ctx, conn, func() error {
		return rawExec(ctx, conn, `create or replace temp table _mig30_latest_results as
			select record_id, r.id as result_id
			from (select record_id, received_order, unnest(results) as r from eval_records) raw_results
			qualify row_number() over(partition by r.id order by received_order desc) = 1`)
	}); err != nil {
		return err
	}

	for _, recID := range recordIDs {
		if err := ingest.InTransaction(ctx, conn, func() error {
			return migrateEvalRecordSteps030(ctx, conn, recID)
		}); err != nil {
			return err
		}
		if err := checkpointDB(ctx, conn); err != nil {
			return err
		}
	}

	return rawExec(ctx, conn, `drop table if exists _mig30_latest_results`)
}

func migrateEvalRecordSteps030(ctx context.Context, conn driver.Conn, recordID string) error {
	if err := rawExec(ctx, conn, `create or replace temp table _mig30_rec_steps as
		select
			u.s.id,
			s_rows.experiment_id,
			u.s.result_id,
			u.s.case_id,
			u.s.source_step_id,
			case
				when variant_type(u.s.extras) = 'OBJECT' and variant_type(u.s.extras['parent_step_id']) = 'VARCHAR'
					then try_cast(u.s.extras['parent_step_id'] as varchar)
				else null::varchar
			end as parent_step_id,
			case
				when variant_type(u.s.extras) = 'OBJECT' and variant_type(u.s.extras['turn_step_id']) = 'VARCHAR'
					then nullif(trim(try_cast(u.s.extras['turn_step_id'] as varchar)), '')
				else null::varchar
			end as turn_step_id,
			u.s.ordinal,
			(u.step_idx - 1)::uinteger as step_order,
			u.s.kind,
			u.s.name,
			u.s.status,
			u.s.error_message,
			u.s.observed_timestamp,
			u.s.start_time,
			u.s.end_time,
			u.s.duration,
			u.s.input_tokens,
			u.s.output_tokens,
			case
				when variant_type(u.s.extras) = 'OBJECT' then case
					when contains(variant_type(u.s.extras['cached_tokens']), 'INT') then try_cast(u.s.extras['cached_tokens'] as ubigint)
					when contains(variant_type(u.s.extras['cache_tokens']), 'INT') then try_cast(u.s.extras['cache_tokens'] as ubigint)
					when contains(variant_type(u.s.extras['cache_read_tokens']), 'INT') then try_cast(u.s.extras['cache_read_tokens'] as ubigint)
					else null::ubigint
				end
				else null::ubigint
			end as cache_tokens,
			case
				when variant_type(u.s.extras) = 'OBJECT' and contains(variant_type(u.s.extras['reasoning_tokens']), 'INT')
					then try_cast(u.s.extras['reasoning_tokens'] as ubigint)
				else null::ubigint
			end as reasoning_tokens,
			u.s.total_tokens,
			u.s.cost,
			u.s.cost_currency,
			u.s.trace_id,
			u.s.span_id,
			u.s.input,
			u.s.output,
			u.s.extras
		from (select id as experiment_id, record_id, steps from eval_records where record_id = ?::uuid) s_rows
		cross join unnest(s_rows.steps) with ordinality u(s, step_idx)
		join _mig30_latest_results win
		  on win.record_id = s_rows.record_id and win.result_id = u.s.result_id`, recordID); err != nil {
		return err
	}
	if err := normalizeEvalStepTurnLinks(ctx, conn, `_mig30_rec_steps`); err != nil {
		return err
	}
	if err := rawExec(ctx, conn, `insert into eval_step_rows (
			id, experiment_id, result_id, case_id, source_step_id, parent_step_id, turn_step_id,
			ordinal, step_order, kind, name, status, error_message, observed_timestamp,
			start_time, end_time, duration, input_tokens, output_tokens,
			cache_tokens, reasoning_tokens, total_tokens, cost, cost_currency,
			trace_id, span_id
		)
		select id, experiment_id, result_id, case_id, source_step_id, parent_step_id, turn_step_id,
			ordinal, step_order, kind, name, status, error_message, observed_timestamp,
			start_time, end_time, duration, input_tokens, output_tokens,
			cache_tokens, reasoning_tokens, total_tokens, cost, cost_currency,
			trace_id, span_id
		from _mig30_rec_steps`); err != nil {
		return err
	}
	if err := rawExec(ctx, conn, `insert into eval_step_payloads (experiment_id, step_id, input, output, extras)
		select experiment_id, id, input, output, extras
		from _mig30_rec_steps
		where input is not null or output is not null or extras is not null`); err != nil {
		return err
	}
	return rawExec(ctx, conn, `drop table if exists _mig30_rec_steps`)
}

func normalizeEvalStepTurnLinks(ctx context.Context, conn driver.Conn, tableName string) error {
	return rawExec(ctx, conn, fmt.Sprintf(`update %s as s
		set turn_step_id = normalized.next_turn_step_id,
		    parent_step_id = normalized.next_parent_step_id
		from (
			select
				child.experiment_id,
				child.result_id,
				child.id as step_id,
				model_row.id::varchar as next_turn_step_id,
				model_row.parent_step_id as next_parent_step_id
			from %s child
			join %s model_row
			  on model_row.experiment_id = child.experiment_id
			 and model_row.result_id = child.result_id
			 and model_row.id <> child.id
			 and lower(coalesce(model_row.kind, '')) = 'model'
			 and (
			     lower(trim(model_row.id::varchar)) = lower(trim(child.parent_step_id))
			     or (model_row.source_step_id is not null and trim(model_row.source_step_id) <> '' and trim(model_row.source_step_id) = trim(child.parent_step_id))
			 )
			where lower(coalesce(child.kind, '')) in ('tool', 'observation')
			  and nullif(trim(child.turn_step_id), '') is null
			  and nullif(trim(child.parent_step_id), '') is not null
			qualify row_number() over (
				partition by child.experiment_id, child.result_id, child.id
				order by case when lower(trim(model_row.id::varchar)) = lower(trim(child.parent_step_id)) then 0 else 1 end,
				         model_row.step_order asc,
				         model_row.id asc
			) = 1
		) normalized
		where s.experiment_id = normalized.experiment_id
		  and s.result_id = normalized.result_id
		  and s.id = normalized.step_id`, tableName, tableName, tableName))
}

func ensureEvalStepTurnColumn030(ctx context.Context, conn driver.Conn) error {
	needsTurnColumn, err := rawQueryBool(ctx, conn, `select exists(
		select 1 from duckdb_tables()
		where database_name = current_database()
		  and schema_name = current_schema()
		  and table_name = 'eval_step_rows'
	) and not exists(
		select 1 from duckdb_columns()
		where database_name = current_database()
		  and schema_name = current_schema()
		  and table_name = 'eval_step_rows'
		  and column_name = 'turn_step_id'
	)`)
	if err != nil || !needsTurnColumn {
		return err
	}

	hasPayloads, err := rawQueryBool(ctx, conn, `select exists(
		select 1 from duckdb_tables()
		where database_name = current_database()
		  and schema_name = current_schema()
		  and table_name = 'eval_step_payloads'
	)`)
	if err != nil {
		return err
	}

	if err := rawExec(ctx, conn, `
		drop view if exists eval_steps;
		drop table if exists _mig30_eval_step_rows_new;
		create table _mig30_eval_step_rows_new (
			id uuid not null,
			experiment_id uuid not null,
			result_id uuid not null,
			case_id uuid not null,
			source_step_id varchar,
			parent_step_id varchar,
			turn_step_id varchar,
			ordinal ubigint,
			step_order uinteger not null,
			kind varchar,
			name varchar,
			status varchar,
			error_message varchar,
			observed_timestamp ubigint,
			start_time ubigint,
			end_time ubigint,
			duration ubigint,
			input_tokens ubigint,
			output_tokens ubigint,
			cache_tokens ubigint,
			reasoning_tokens ubigint,
			total_tokens ubigint,
			cost double,
			cost_currency varchar,
			trace_id uuid,
			span_id ubigint
		);
	`); err != nil {
		return err
	}

	turnExpr := `null::varchar`
	fromClause := `from eval_step_rows s`
	if hasPayloads {
		turnExpr = `case
			when p.extras is not null and variant_type(p.extras) = 'OBJECT' then coalesce(
				case when variant_type(p.extras['turn_step_id']) = 'VARCHAR' then nullif(trim(try_cast(p.extras['turn_step_id'] as varchar)), '') else null end,
				case when variant_type(p.extras['turnStepID']) = 'VARCHAR' then nullif(trim(try_cast(p.extras['turnStepID'] as varchar)), '') else null end,
				case when variant_type(p.extras['model_step_id']) = 'VARCHAR' then nullif(trim(try_cast(p.extras['model_step_id'] as varchar)), '') else null end,
				case when variant_type(p.extras['modelStepID']) = 'VARCHAR' then nullif(trim(try_cast(p.extras['modelStepID'] as varchar)), '') else null end
			)
			else null::varchar
		end`
		fromClause = `from eval_step_rows s
		left join eval_step_payloads p
		  on p.experiment_id = s.experiment_id and p.step_id = s.id`
	}

	if err := rawExec(ctx, conn, fmt.Sprintf(`insert into _mig30_eval_step_rows_new (
			id, experiment_id, result_id, case_id, source_step_id, parent_step_id, turn_step_id,
			ordinal, step_order, kind, name, status, error_message, observed_timestamp,
			start_time, end_time, duration, input_tokens, output_tokens,
			cache_tokens, reasoning_tokens, total_tokens, cost, cost_currency,
			trace_id, span_id
		)
		select s.id, s.experiment_id, s.result_id, s.case_id, s.source_step_id, s.parent_step_id, %s,
			s.ordinal, s.step_order, s.kind, s.name, s.status, s.error_message, s.observed_timestamp,
			s.start_time, s.end_time, s.duration, s.input_tokens, s.output_tokens,
			s.cache_tokens, s.reasoning_tokens, s.total_tokens, s.cost, s.cost_currency,
			s.trace_id, s.span_id
		%s`, turnExpr, fromClause)); err != nil {
		return err
	}

	if err := normalizeEvalStepTurnLinks(ctx, conn, `_mig30_eval_step_rows_new`); err != nil {
		return err
	}

	return rawExec(ctx, conn, `
		drop table eval_step_rows;
		alter table _mig30_eval_step_rows_new rename to eval_step_rows;
	`)
}

const evalViewsDDL030 = `
create or replace view eval_experiments as
select * exclude(record_id, received_order, cases, results, grades)
from eval_records
qualify row_number() over(partition by id order by received_order desc) = 1;

create or replace view eval_cases as
select experiment_id, c.id, c.source_case_id, c.ordinal, c.name, c.input, c.target, c.metadata
from (
    select id as experiment_id, received_order, unnest(cases) as c
    from eval_records
) raw_cases
qualify row_number() over(partition by experiment_id, c.id order by received_order desc) = 1;

create or replace view eval_results as
select experiment_id, r.id, r.case_id, r.source_result_id, r.repeat_index, r.ordinal,
       r.status, r.error_message, r.output, r.observed_timestamp, r.start_time, r.end_time,
       r.duration, r.input_tokens, r.output_tokens, r.total_tokens, r.cost, r.cost_currency,
       r.trace_id, r.span_id, r.extras
from (
    select id as experiment_id, received_order, unnest(results) as r
    from eval_records
) raw_results
qualify row_number() over(partition by r.id order by received_order desc) = 1;

create or replace view eval_grades as
with latest_experiments as (
    select id as experiment_id, summary_grades
    from eval_records
    qualify row_number() over(partition by id order by received_order desc) = 1
),
latest_result_records as (
    select record_id, r.id as result_id
    from (select record_id, received_order, unnest(results) as r from eval_records) raw_results
    qualify row_number() over(partition by r.id order by received_order desc) = 1
)
select experiment_id,
       'experiment' as target_kind,
       null::uuid as result_id,
       null::uuid as case_id,
       g.id,
       g.source_grade_id,
       g.name,
       g.grader,
       g.passed,
       g.score,
       g.explanation,
       g.trace_id,
       g.span_id,
       g.observed_timestamp,
       g.extras
from (select experiment_id, unnest(summary_grades) as g from latest_experiments) summary
union all
select g_rows.experiment_id,
       'result' as target_kind,
       g_rows.g.result_id,
       g_rows.g.case_id,
       g_rows.g.id,
       g_rows.g.source_grade_id,
       g_rows.g.name,
       g_rows.g.grader,
       g_rows.g.passed,
       g_rows.g.score,
       g_rows.g.explanation,
       g_rows.g.trace_id,
       g_rows.g.span_id,
       g_rows.g.observed_timestamp,
       g_rows.g.extras
from (select id as experiment_id, record_id, unnest(grades) as g from eval_records) g_rows
join latest_result_records win
  on win.record_id = g_rows.record_id and win.result_id = g_rows.g.result_id;

create or replace view eval_steps as
select s.experiment_id,
       s.result_id,
       s.case_id,
       s.id,
       s.source_step_id,
       s.parent_step_id,
       s.turn_step_id,
       s.ordinal,
       s.step_order,
       s.kind,
       s.name,
       s.status,
       s.error_message,
       p.input,
       p.output,
       s.observed_timestamp,
       s.start_time,
       s.end_time,
       s.duration,
       s.input_tokens,
       s.output_tokens,
       s.cache_tokens,
       s.reasoning_tokens,
       s.total_tokens,
       s.cost,
       s.cost_currency,
       s.trace_id,
       s.span_id,
       p.extras
from eval_step_rows s
left join eval_step_payloads p
  on p.experiment_id = s.experiment_id and p.step_id = s.id;
`

func backfillSearchTokens030(ctx context.Context, conn driver.Conn) error {
	defer func() {
		_, _ = conn.(driver.ExecerContext).ExecContext(context.Background(), `drop table if exists _mig30_tok_cand`, nil)
	}()

	if err := ingest.InTransaction(ctx, conn, func() error {
		if err := rawExec(ctx, conn, `create or replace temp table _mig30_tok_cand (
			bucket utinyint not null,
			token_hash ubigint not null,
			token varchar not null
		)`); err != nil {
			return err
		}

		hotCache := make(map[string]struct{}, mig30HotTokenCacheCap)
		flushTexts := func(texts []string) error {
			if len(texts) == 0 {
				return nil
			}
			perWorker := extractBatchTokensParallel(texts)
			chunkSeen := make(map[string]struct{}, mig30ArrowChunkSize)
			var unseen []string
			for _, toks := range perWorker {
				for _, tok := range toks {
					if _, ok := chunkSeen[tok]; ok {
						continue
					}
					if _, ok := hotCache[tok]; ok {
						continue
					}
					chunkSeen[tok] = struct{}{}
					if len(hotCache) < mig30HotTokenCacheCap {
						hotCache[tok] = struct{}{}
						continue
					}
					unseen = append(unseen, tok)
				}
			}
			return insertTokenCandidatesArrow(ctx, conn, unseen)
		}

		var pathTexts []string
		if err := rawQueryRows(ctx, conn,
			`select key_text from search_paths where is_attribute and key_text is not null and key_text <> ''`,
			nil, 1, func(vals []driver.Value) error {
				text, err := asString(vals[0])
				if err != nil {
					return err
				}
				pathTexts = append(pathTexts, text)
				return nil
			}); err != nil {
			return err
		}
		if err := flushTexts(pathTexts); err != nil {
			return err
		}
		pathTexts = nil

		if err := backfillSearchValueTokens030(ctx, conn, mig30MaxTextBatchBytes, flushTexts); err != nil {
			return err
		}

		if len(hotCache) > 0 {
			hotList := make([]string, 0, len(hotCache))
			for tok := range hotCache {
				hotList = append(hotList, tok)
			}
			hotCache = nil
			if err := insertTokenCandidatesArrow(ctx, conn, hotList); err != nil {
				return err
			}
		}
		return ctx.Err()
	}); err != nil {
		return err
	}

	for startB := 0; startB < mig30TokenBucketCount; startB += mig30TokenDedupBatch {
		endB := min(startB+mig30TokenDedupBatch, mig30TokenBucketCount)
		if err := ingest.InTransaction(ctx, conn, func() error {
			for b := startB; b < endB; b++ {
				var bucketToks []string
				if err := rawQueryRows(ctx, conn, `select distinct token from _mig30_tok_cand where bucket = ?`, []any{b}, 1, func(vals []driver.Value) error {
					tok, err := asString(vals[0])
					if err != nil {
						return err
					}
					bucketToks = append(bucketToks, tok)
					return nil
				}); err != nil {
					return err
				}
				if err := insertSearchTokensArrow(ctx, conn, bucketToks); err != nil {
					return err
				}
			}
			return ctx.Err()
		}); err != nil {
			return err
		}
		if err := checkpointDB(ctx, conn); err != nil {
			return err
		}
	}

	if err := rawExec(ctx, conn, `drop table if exists _mig30_tok_cand`); err != nil {
		return err
	}
	return checkpointDB(ctx, conn)
}

func backfillSearchValueTokens030(ctx context.Context, conn driver.Conn, maxBatchBytes int, flushTexts func([]string) error) error {
	valRanges, err := planIDRanges(ctx, conn,
		`select (id // ?) as b, count(*) from search_values where value is not null and value <> '' group by 1 order by 1`,
		mig30ArrowChunkSize, mig30ArrowChunkSize)
	if err != nil {
		return err
	}
	for _, r := range valRanges {
		curLo := r.lo
		for curLo < r.hi {
			var vals []string
			var valBytes int
			lastID := curLo - 1
			hitCap := false
			if err := rawQueryRows(ctx, conn,
				`select id, value from search_values where id >= ? and id < ? and value is not null and value <> '' order by id`,
				[]any{curLo, r.hi}, 2, func(row []driver.Value) error {
					id, err := asInt64(row[0])
					if err != nil {
						return err
					}
					s, err := asString(row[1])
					if err != nil {
						return err
					}
					if len(vals) > 0 && (len(vals) >= mig30ArrowChunkSize || valBytes+len(s) > maxBatchBytes) {
						hitCap = true
						return errMig30BatchFull
					}
					vals = append(vals, s)
					valBytes += len(s)
					lastID = id
					return nil
				}); err != nil && !errors.Is(err, errMig30BatchFull) {
				return err
			}
			if err := flushTexts(vals); err != nil {
				return err
			}
			if !hitCap {
				break
			}
			curLo = lastID + 1
		}
	}
	return nil
}

func extractBatchTokensParallel(texts []string) [][]string {
	workers := min(runtime.NumCPU(), 8)
	if len(texts) < 1024 {
		workers = 1
	}
	perW := (len(texts) + workers - 1) / workers
	out := make([][]string, workers)
	var wg sync.WaitGroup
	for w := range workers {
		start := w * perW
		end := min(start+perW, len(texts))
		if start >= end {
			continue
		}
		wg.Add(1)
		go func(w, start, end int) {
			defer wg.Done()
			seen := map[string]struct{}{}
			local := map[string]struct{}{}
			var buf, toks []string
			for i := start; i < end; i++ {
				clear(seen)
				buf = searchindex.AppendExtractedTokens(buf[:0], seen, texts[i])
				for _, tok := range buf {
					if _, ok := local[tok]; ok {
						continue
					}
					local[tok] = struct{}{}
					toks = append(toks, tok)
				}
			}
			out[w] = toks
		}(w, start, end)
	}
	wg.Wait()
	return out
}

func insertTokenCandidatesArrow(ctx context.Context, conn driver.Conn, tokens []string) error {
	if len(tokens) == 0 {
		return nil
	}
	schema := arrow.NewSchema([]arrow.Field{
		{Name: "bucket", Type: arrow.PrimitiveTypes.Uint8},
		{Name: "token_hash", Type: arrow.PrimitiveTypes.Uint64},
		{Name: "token", Type: arrow.BinaryTypes.String},
	}, nil)
	for start := 0; start < len(tokens); start += mig30ArrowChunkSize {
		end := min(start+mig30ArrowChunkSize, len(tokens))
		b := array.NewRecordBuilder(arrowbridge.Allocator(), schema)
		b.Reserve(end - start)
		bktB := b.Field(0).(*array.Uint8Builder)
		hashB := b.Field(1).(*array.Uint64Builder)
		tokB := b.Field(2).(*array.StringBuilder)
		for i := start; i < end; i++ {
			tok := tokens[i]
			h := searchindex.TokenHash(tok)
			bktB.Append(uint8(h & (mig30TokenBucketCount - 1)))
			hashB.Append(h)
			tokB.Append(tok)
		}
		rec := b.NewRecordBatch()
		err := arrowbridge.Insert(ctx, conn, `insert into _mig30_tok_cand select * from appended_data`, rec)
		rec.Release()
		b.Release()
		if err != nil {
			return err
		}
	}
	return nil
}

func insertSearchTokensArrow(ctx context.Context, conn driver.Conn, tokens []string) error {
	if len(tokens) == 0 {
		return nil
	}
	schema := arrow.NewSchema([]arrow.Field{
		{Name: "token_hash", Type: arrow.PrimitiveTypes.Uint64},
		{Name: "token_len", Type: arrow.PrimitiveTypes.Uint32},
		{Name: "sig0", Type: arrow.PrimitiveTypes.Uint64},
		{Name: "sig1", Type: arrow.PrimitiveTypes.Uint64},
		{Name: "sig2", Type: arrow.PrimitiveTypes.Uint64},
		{Name: "sig3", Type: arrow.PrimitiveTypes.Uint64},
		{Name: "token", Type: arrow.BinaryTypes.String},
	}, nil)
	for start := 0; start < len(tokens); start += mig30ArrowChunkSize {
		end := min(start+mig30ArrowChunkSize, len(tokens))
		b := array.NewRecordBuilder(arrowbridge.Allocator(), schema)
		b.Reserve(end - start)
		hashB := b.Field(0).(*array.Uint64Builder)
		lenB := b.Field(1).(*array.Uint32Builder)
		sig0B := b.Field(2).(*array.Uint64Builder)
		sig1B := b.Field(3).(*array.Uint64Builder)
		sig2B := b.Field(4).(*array.Uint64Builder)
		sig3B := b.Field(5).(*array.Uint64Builder)
		tokB := b.Field(6).(*array.StringBuilder)
		for i := start; i < end; i++ {
			m := searchindex.ComputeTokenMeta(tokens[i])
			hashB.Append(m.Hash)
			lenB.Append(m.Len)
			sig0B.Append(m.Sig0)
			sig1B.Append(m.Sig1)
			sig2B.Append(m.Sig2)
			sig3B.Append(m.Sig3)
			tokB.Append(m.Token)
		}
		rec := b.NewRecordBatch()
		err := arrowbridge.Insert(ctx, conn,
			`insert into search_tokens(token_hash, token_len, sig0, sig1, sig2, sig3, token) select * from appended_data`, rec)
		rec.Release()
		b.Release()
		if err != nil {
			return err
		}
	}
	return nil
}

type mig30TokenTracker struct {
	bits     []uint64
	overflow map[int64]struct{}
}

func newTokenTracker(maxID int64) *mig30TokenTracker {
	if maxID < 0 {
		maxID = 0
	}
	if maxID > 64_000_000 {
		maxID = 64_000_000
	}
	return &mig30TokenTracker{
		bits:     make([]uint64, (maxID+64)/64),
		overflow: map[int64]struct{}{},
	}
}

func (tr *mig30TokenTracker) mark(ids []int64) {
	for _, id := range ids {
		if id < 0 {
			continue
		}
		word := int(id >> 6)
		if word < len(tr.bits) {
			tr.bits[word] |= 1 << (uint(id) & 63)
		} else {
			tr.overflow[id] = struct{}{}
		}
	}
}

func (tr *mig30TokenTracker) has(id int64) bool {
	if id < 0 {
		return false
	}
	word := int(id >> 6)
	if word < len(tr.bits) {
		return (tr.bits[word] & (1 << (uint(id) & 63))) != 0
	}
	_, ok := tr.overflow[id]
	return ok
}

type mig30ValueCache struct {
	entries map[int64][]int64
	queue   []int64
	cap     int
}

func newValueCache(cap int) *mig30ValueCache {
	return &mig30ValueCache{
		entries: make(map[int64][]int64, cap),
		queue:   make([]int64, 0, cap),
		cap:     cap,
	}
}

func (c *mig30ValueCache) get(id int64) ([]int64, bool) {
	v, ok := c.entries[id]
	return v, ok
}

func (c *mig30ValueCache) put(id int64, tokenIDs []int64) {
	if _, exists := c.entries[id]; exists {
		return
	}
	if len(c.entries) >= c.cap && len(c.queue) > 0 {
		evict := c.queue[0]
		c.queue = c.queue[1:]
		delete(c.entries, evict)
	}
	c.entries[id] = tokenIDs
	c.queue = append(c.queue, id)
}

func backfillTokenPostings030(ctx context.Context, conn driver.Conn) (*mig30TokenTracker, error) {
	defer func() {
		_, _ = conn.(driver.ExecerContext).ExecContext(context.Background(), `drop table if exists _mig30_bvt`, nil)
		_, _ = conn.(driver.ExecerContext).ExecContext(context.Background(), `drop table if exists _mig30_bt`, nil)
		_, _ = conn.(driver.ExecerContext).ExecContext(context.Background(), `drop table if exists _mig30_miss_v`, nil)
		_, _ = conn.(driver.ExecerContext).ExecContext(context.Background(), `drop table if exists _mig30_bp`, nil)
		_, _ = conn.(driver.ExecerContext).ExecContext(context.Background(), `drop table if exists _mig30_path_tokens`, nil)
		_, _ = conn.(driver.ExecerContext).ExecContext(context.Background(), `drop table if exists _mig30_postings_stage`, nil)
	}()

	var maxTokID int64
	var pathTokenMap map[int64][]int64
	var ranges []mig30IDRange
	if err := ingest.InTransaction(ctx, conn, func() error {
		if err := rawExec(ctx, conn, `set preserve_insertion_order = false`); err != nil {
			return err
		}
		var err error
		maxTokID, err = rawQueryInt64(ctx, conn, `select coalesce(max(id), 0)::bigint from search_tokens`)
		if err != nil {
			return err
		}
		pathTokenMap, err = stagePathTokens030(ctx, conn)
		if err != nil {
			return err
		}
		ranges, err = planOwnerPostingBatches(ctx, conn)
		if err != nil {
			return err
		}
		return rawExec(ctx, conn, `create or replace table _mig30_postings_stage (
			signal utinyint not null,
			root_id uuid not null,
			token_id bigint not null
		)`)
	}); err != nil {
		return nil, err
	}

	tracker := newTokenTracker(maxTokID)
	valCache := newValueCache(mig30ValueCacheCap)
	usedPaths := make(map[int64]struct{}, len(pathTokenMap))

	for start := 0; start < len(ranges); start += mig30PostingsCommitEvery {
		end := min(start+mig30PostingsCommitEvery, len(ranges))
		if err := ingest.InTransaction(ctx, conn, func() error {
			for _, r := range ranges[start:end] {
				if err := ctx.Err(); err != nil {
					return err
				}
				if err := rawExec(ctx, conn, `create or replace temp table _mig30_bp as
					select (case o.signal
						when '' then case o.owner when 'resource' then 0::utinyint else 1::utinyint end
						when 'span' then 2::utinyint
						when 'log' then 3::utinyint
						when 'metric' then 4::utinyint
						else 5::utinyint
					end) as signal,
					(case o.signal
						when '' then try_cast(o.record_key as uuid)
						when 'span' then try_cast(split_part(o.root_key, ':', 1) as uuid)
						else try_cast(o.root_key as uuid)
					end) as root_id,
					p.path_id,
					p.value_id
					from search_owners o
					join search_postings p on p.owner_id = o.id
					where o.id >= ? and o.id < ? and p.owner_id >= ? and p.owner_id < ?`,
					r.lo, r.hi, r.lo, r.hi); err != nil {
					return err
				}

				if err := rawQueryRows(ctx, conn, `select distinct path_id from _mig30_bp`, nil, 1, func(vals []driver.Value) error {
					pid, err := asInt64(vals[0])
					if err != nil {
						return err
					}
					if _, ok := usedPaths[pid]; !ok {
						usedPaths[pid] = struct{}{}
						tracker.mark(pathTokenMap[pid])
					}
					return nil
				}); err != nil {
					return err
				}

				var allBatchVIDs []int64
				var missVIDs []int64
				if err := rawQueryRows(ctx, conn, `select distinct value_id from _mig30_bp`, nil, 1, func(vals []driver.Value) error {
					vid, err := asInt64(vals[0])
					if err != nil {
						return err
					}
					allBatchVIDs = append(allBatchVIDs, vid)
					if _, ok := valCache.get(vid); !ok {
						missVIDs = append(missVIDs, vid)
					}
					return nil
				}); err != nil {
					return err
				}

				batchValMap, err := resolveMissingValueTokens030(ctx, conn, missVIDs)
				if err != nil {
					return err
				}
				for vid, tids := range batchValMap {
					valCache.put(vid, tids)
				}

				if err := stageBatchValueTokens030(ctx, conn, allBatchVIDs, batchValMap, valCache, tracker); err != nil {
					return err
				}

				if err := rawExec(ctx, conn, `insert into _mig30_postings_stage(signal, root_id, token_id)
					select distinct signal, root_id, token_id
					from (
						select bp.signal, bp.root_id, vt.token_id
						from _mig30_bp bp
						join _mig30_bvt vt on vt.value_id = bp.value_id
						where bp.root_id is not null
						union all
						select bp.signal, bp.root_id, pt.token_id
						from _mig30_bp bp
						join _mig30_path_tokens pt on pt.path_id = bp.path_id
						where bp.root_id is not null
					)`); err != nil {
					return err
				}

				if err := rawExec(ctx, conn, `drop table if exists _mig30_bvt`); err != nil {
					return err
				}
				if err := rawExec(ctx, conn, `drop table if exists _mig30_bp`); err != nil {
					return err
				}
			}
			return ctx.Err()
		}); err != nil {
			return nil, err
		}
		if err := checkpointDB(ctx, conn); err != nil {
			return nil, err
		}
	}

	valCache = nil
	pathTokenMap = nil
	if err := rawExec(ctx, conn, `drop table if exists _mig30_path_tokens`); err != nil {
		return nil, err
	}
	if err := checkpointDB(ctx, conn); err != nil {
		return nil, err
	}

	stageRanges, err := planSignalTokenRanges030(ctx, conn, maxTokID)
	if err != nil {
		return nil, err
	}
	for i, sr := range stageRanges {
		if err := ingest.InTransaction(ctx, conn, func() error {
			if err := ctx.Err(); err != nil {
				return err
			}
			return rawExec(ctx, conn, `insert into search_token_postings(signal, root_id, token_id)
				select distinct signal, root_id, token_id
				from _mig30_postings_stage
				where signal = ?::utinyint and token_id >= ? and token_id < ?
				order by token_id, root_id`,
				int(sr.signal), sr.lo, sr.hi)
		}); err != nil {
			return nil, err
		}
		if (i+1)%4 == 0 || i+1 == len(stageRanges) {
			if err := checkpointDB(ctx, conn); err != nil {
				return nil, err
			}
		}
	}

	if err := rawExec(ctx, conn, `drop table if exists _mig30_postings_stage`); err != nil {
		return nil, err
	}
	if err := checkpointDB(ctx, conn); err != nil {
		return nil, err
	}
	return tracker, nil
}

type mig30SignalTokRange struct {
	signal uint8
	lo     int64
	hi     int64
}

func planSignalTokenRanges030(ctx context.Context, conn driver.Conn, maxTokID int64) ([]mig30SignalTokRange, error) {
	bucketSpan := max(int64(64), (maxTokID+1)/1024)
	type bucket struct {
		signal uint8
		b      int64
		cnt    int64
	}
	var buckets []bucket
	if err := rawQueryRows(ctx, conn,
		`select signal, (token_id // ?) as b, count(*) as cnt
		 from _mig30_postings_stage
		 group by 1, 2
		 order by 1, 2`,
		[]any{bucketSpan}, 3, func(vals []driver.Value) error {
			var sig uint8
			switch v := vals[0].(type) {
			case uint8:
				sig = v
			case int64:
				sig = uint8(v)
			case int32:
				sig = uint8(v)
			default:
				return fmt.Errorf("expected signal uint8, got %T", vals[0])
			}
			b, err := asInt64(vals[1])
			if err != nil {
				return err
			}
			cnt, err := asInt64(vals[2])
			if err != nil {
				return err
			}
			buckets = append(buckets, bucket{signal: sig, b: b, cnt: cnt})
			return nil
		}); err != nil {
		return nil, err
	}
	if len(buckets) == 0 {
		return nil, nil
	}

	var ranges []mig30SignalTokRange
	curSig := buckets[0].signal
	curLo := buckets[0].b * bucketSpan
	curLastB := buckets[0].b
	var curCnt int64
	for _, bk := range buckets {
		lo := bk.b * bucketSpan
		if bk.signal != curSig || (curCnt > 0 && curCnt+bk.cnt > mig30MaxStageCopyRows) {
			ranges = append(ranges, mig30SignalTokRange{
				signal: curSig,
				lo:     curLo,
				hi:     (curLastB + 1) * bucketSpan,
			})
			curSig = bk.signal
			curLo = lo
			curCnt = 0
		}
		curLastB = bk.b
		curCnt += bk.cnt
	}
	if curCnt > 0 {
		ranges = append(ranges, mig30SignalTokRange{
			signal: curSig,
			lo:     curLo,
			hi:     (curLastB + 1) * bucketSpan,
		})
	}
	return ranges, nil
}

func stagePathTokens030(ctx context.Context, conn driver.Conn) (map[int64][]int64, error) {
	if err := rawExec(ctx, conn, `create or replace temp table _mig30_path_tokens (
		path_id bigint not null,
		token_id bigint not null
	)`); err != nil {
		return nil, err
	}

	type pathItem struct {
		id  int64
		key string
	}
	var paths []pathItem
	if err := rawQueryRows(ctx, conn,
		`select id, key_text from search_paths where is_attribute and key_text is not null and key_text <> ''`,
		nil, 2, func(vals []driver.Value) error {
			id, err := asInt64(vals[0])
			if err != nil {
				return err
			}
			key, err := asString(vals[1])
			if err != nil {
				return err
			}
			paths = append(paths, pathItem{id: id, key: key})
			return nil
		}); err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return map[int64][]int64{}, nil
	}

	seen := map[string]struct{}{}
	var buf []string
	tokToPathIDs := make(map[string][]int64, len(paths)*2)
	var uniqueToks []string
	for _, p := range paths {
		clear(seen)
		buf = searchindex.AppendExtractedTokens(buf[:0], seen, p.key)
		for _, tok := range buf {
			if _, ok := tokToPathIDs[tok]; !ok {
				uniqueToks = append(uniqueToks, tok)
			}
			tokToPathIDs[tok] = append(tokToPathIDs[tok], p.id)
		}
	}
	if len(uniqueToks) == 0 {
		return map[int64][]int64{}, nil
	}

	resolved, err := lookupTokenIDs030(ctx, conn, uniqueToks)
	if err != nil {
		return nil, err
	}
	pathMap := make(map[int64][]int64, len(paths))
	var outP, outT []int64
	for tok, tid := range resolved {
		for _, pid := range tokToPathIDs[tok] {
			pathMap[pid] = append(pathMap[pid], tid)
			outP = append(outP, pid)
			outT = append(outT, tid)
		}
	}
	if err := insertInt64PairsArrow(ctx, conn, `_mig30_path_tokens`, `path_id`, `token_id`, outP, outT); err != nil {
		return nil, err
	}
	return pathMap, nil
}

func resolveMissingValueTokens030(ctx context.Context, conn driver.Conn, missVIDs []int64) (map[int64][]int64, error) {
	result := make(map[int64][]int64, len(missVIDs))
	if len(missVIDs) == 0 {
		return result, nil
	}

	type valItem struct {
		id  int64
		val string
	}
	for start := 0; start < len(missVIDs); start += mig30ArrowChunkSize {
		end := min(start+mig30ArrowChunkSize, len(missVIDs))
		chunk := missVIDs[start:end]
		minVID, maxVID := chunk[0], chunk[0]
		for _, vid := range chunk[1:] {
			if vid < minVID {
				minVID = vid
			}
			if vid > maxVID {
				maxVID = vid
			}
		}

		if err := rawExec(ctx, conn, `create or replace temp table _mig30_miss_v (id bigint not null)`); err != nil {
			return nil, err
		}
		if err := insertInt64ListArrow(ctx, conn, `_mig30_miss_v`, `id`, chunk); err != nil {
			return nil, err
		}

		items := make([]valItem, 0, len(chunk))
		if err := rawQueryRows(ctx, conn,
			`select v.id, v.value from search_values v
			 join _mig30_miss_v m on m.id = v.id
			 where v.id >= ? and v.id <= ? and v.value is not null and v.value <> ''`,
			[]any{minVID, maxVID}, 2, func(vals []driver.Value) error {
				id, err := asInt64(vals[0])
				if err != nil {
					return err
				}
				val, err := asString(vals[1])
				if err != nil {
					return err
				}
				items = append(items, valItem{id: id, val: val})
				return nil
			}); err != nil {
			return nil, err
		}
		if err := rawExec(ctx, conn, `drop table if exists _mig30_miss_v`); err != nil {
			return nil, err
		}
		if len(items) == 0 {
			continue
		}

		workers := min(runtime.NumCPU(), 8)
		if len(items) < 256 {
			workers = 1
		}
		perW := (len(items) + workers - 1) / workers
		tokSlices := make([][][]string, workers)
		var wg sync.WaitGroup
		for w := range workers {
			s := w * perW
			e := min(s+perW, len(items))
			if s >= e {
				continue
			}
			tokSlices[w] = make([][]string, e-s)
			wg.Add(1)
			go func(w, s, e int) {
				defer wg.Done()
				seen := map[string]struct{}{}
				var buf []string
				for i := s; i < e; i++ {
					clear(seen)
					buf = searchindex.AppendExtractedTokens(buf[:0], seen, items[i].val)
					cp := make([]string, len(buf))
					copy(cp, buf)
					tokSlices[w][i-s] = cp
				}
			}(w, s, e)
		}
		wg.Wait()

		tokToVIDs := make(map[string][]int64, len(items)*4)
		var uniqueToks []string
		for w := range workers {
			s := w * perW
			for idx, toks := range tokSlices[w] {
				vid := items[s+idx].id
				for _, tok := range toks {
					if _, ok := tokToVIDs[tok]; !ok {
						uniqueToks = append(uniqueToks, tok)
					}
					tokToVIDs[tok] = append(tokToVIDs[tok], vid)
				}
			}
		}
		if len(uniqueToks) == 0 {
			continue
		}

		resolved, err := lookupTokenIDs030(ctx, conn, uniqueToks)
		if err != nil {
			return nil, err
		}
		for tok, tid := range resolved {
			for _, vid := range tokToVIDs[tok] {
				result[vid] = append(result[vid], tid)
			}
		}
	}
	return result, nil
}

func lookupTokenIDs030(ctx context.Context, conn driver.Conn, tokens []string) (map[string]int64, error) {
	resolved := make(map[string]int64, len(tokens))
	if len(tokens) == 0 {
		return resolved, nil
	}
	if err := rawExec(ctx, conn, `create or replace temp table _mig30_bt (
		token_hash ubigint not null,
		token varchar not null
	)`); err != nil {
		return nil, err
	}
	schema := arrow.NewSchema([]arrow.Field{
		{Name: "token_hash", Type: arrow.PrimitiveTypes.Uint64},
		{Name: "token", Type: arrow.BinaryTypes.String},
	}, nil)
	for start := 0; start < len(tokens); start += mig30ArrowChunkSize {
		end := min(start+mig30ArrowChunkSize, len(tokens))
		b := array.NewRecordBuilder(arrowbridge.Allocator(), schema)
		b.Reserve(end - start)
		hashB := b.Field(0).(*array.Uint64Builder)
		tokB := b.Field(1).(*array.StringBuilder)
		for i := start; i < end; i++ {
			tok := tokens[i]
			hashB.Append(searchindex.TokenHash(tok))
			tokB.Append(tok)
		}
		rec := b.NewRecordBatch()
		err := arrowbridge.Insert(ctx, conn, `insert into _mig30_bt select * from appended_data`, rec)
		rec.Release()
		b.Release()
		if err != nil {
			return nil, err
		}
	}
	if err := rawQueryRows(ctx, conn,
		`select b.token, t.id from _mig30_bt b join search_tokens t on t.token_hash = b.token_hash and t.token = b.token`,
		nil, 2, func(vals []driver.Value) error {
			tok, err := asString(vals[0])
			if err != nil {
				return err
			}
			tid, err := asInt64(vals[1])
			if err != nil {
				return err
			}
			resolved[tok] = tid
			return nil
		}); err != nil {
		return nil, err
	}
	if err := rawExec(ctx, conn, `drop table if exists _mig30_bt`); err != nil {
		return nil, err
	}
	return resolved, nil
}

func stageBatchValueTokens030(
	ctx context.Context,
	conn driver.Conn,
	allBatchVIDs []int64,
	batchValMap map[int64][]int64,
	valCache *mig30ValueCache,
	tracker *mig30TokenTracker,
) error {
	if err := rawExec(ctx, conn, `create or replace temp table _mig30_bvt (
		value_id bigint not null,
		token_id bigint not null
	)`); err != nil {
		return err
	}
	var outV, outT []int64
	for _, vid := range allBatchVIDs {
		tids, ok := batchValMap[vid]
		if !ok {
			tids, _ = valCache.get(vid)
		}
		if len(tids) == 0 {
			continue
		}
		tracker.mark(tids)
		for _, tid := range tids {
			outV = append(outV, vid)
			outT = append(outT, tid)
		}
	}
	return insertInt64PairsArrow(ctx, conn, `_mig30_bvt`, `value_id`, `token_id`, outV, outT)
}

func pruneUnusedTokens030(ctx context.Context, conn driver.Conn, tracker *mig30TokenTracker) error {
	var deadIDs []int64
	if err := rawQueryRows(ctx, conn, `select id from search_tokens`, nil, 1, func(vals []driver.Value) error {
		id, err := asInt64(vals[0])
		if err != nil {
			return err
		}
		if !tracker.has(id) {
			deadIDs = append(deadIDs, id)
		}
		return nil
	}); err != nil {
		return err
	}
	if len(deadIDs) == 0 {
		return nil
	}
	defer func() {
		_, _ = conn.(driver.ExecerContext).ExecContext(context.Background(), `drop table if exists _mig30_dead_tokens`, nil)
	}()
	if err := ingest.InTransaction(ctx, conn, func() error {
		if err := rawExec(ctx, conn, `create or replace temp table _mig30_dead_tokens (id bigint not null)`); err != nil {
			return err
		}
		if err := insertInt64ListArrow(ctx, conn, `_mig30_dead_tokens`, `id`, deadIDs); err != nil {
			return err
		}
		if err := rawExec(ctx, conn, `delete from search_tokens where id in (select id from _mig30_dead_tokens)`); err != nil {
			return err
		}
		return rawExec(ctx, conn, `drop table if exists _mig30_dead_tokens`)
	}); err != nil {
		return err
	}
	return checkpointDB(ctx, conn)
}

func reclaimNonAttributeCatalogue030(ctx context.Context, conn driver.Conn) error {
	defer func() {
		_, _ = conn.(driver.ExecerContext).ExecContext(context.Background(), `drop table if exists _mig30_live_vals`, nil)
		_, _ = conn.(driver.ExecerContext).ExecContext(context.Background(), `drop table if exists _mig30_search_postings_new`, nil)
		_, _ = conn.(driver.ExecerContext).ExecContext(context.Background(), `drop table if exists _mig30_search_values_new`, nil)
	}()

	stage, err := rawQueryString(ctx, conn, `select stage from _mig30_reclaim_started limit 1`)
	if err != nil {
		return err
	}

	if stage == "postings" {
		hasNonAttr, err := rawQueryBool(ctx, conn, `select exists(select 1 from search_paths where not is_attribute)`)
		if err != nil {
			return err
		}
		nextStage := "values"
		if hasNonAttr {
			ranges, err := planIDRanges(ctx, conn,
				`select (owner_id // ?) as b, count(*) from search_postings group by 1 order by 1`,
				mig30ValueReclaimChunk, mig30PostingsCopyChunk)
			if err != nil {
				return err
			}
			if err := ingest.InTransaction(ctx, conn, func() error {
				return rawExec(ctx, conn, `create or replace table _mig30_search_postings_new (
					owner_id bigint not null,
					path_id bigint not null,
					value_id bigint not null
				)`)
			}); err != nil {
				return err
			}
			for i, r := range ranges {
				if err := ingest.InTransaction(ctx, conn, func() error {
					return rawExec(ctx, conn,
						`insert into _mig30_search_postings_new
						 select p.owner_id, p.path_id, p.value_id
						 from search_postings p
						 join search_paths sp on sp.id = p.path_id
						 where p.owner_id >= ? and p.owner_id < ? and sp.is_attribute`,
						r.lo, r.hi)
				}); err != nil {
					return err
				}
				if (i+1)%mig30PostingsCommitEvery == 0 {
					if err := checkpointDB(ctx, conn); err != nil {
						return err
					}
				}
			}
			if err := ingest.InTransaction(ctx, conn, func() error {
				if err := rawExec(ctx, conn, `drop table search_postings; alter table _mig30_search_postings_new rename to search_postings`); err != nil {
					return err
				}
				if err := rawExec(ctx, conn, `delete from search_paths where not is_attribute`); err != nil {
					return err
				}
				return rawExec(ctx, conn, `update _mig30_reclaim_started set stage = ?`, nextStage)
			}); err != nil {
				return err
			}
			if err := checkpointDB(ctx, conn); err != nil {
				return err
			}
		} else {
			hasValues, err := rawQueryBool(ctx, conn, `select exists(select 1 from search_values)`)
			if err != nil {
				return err
			}
			hasOrphans := false
			if hasValues {
				hasOrphans, err = rawQueryBool(ctx, conn, `select exists(
					select 1 from search_values v where not exists (select 1 from search_postings p where p.value_id = v.id)
				)`)
				if err != nil {
					return err
				}
			}
			if !hasOrphans {
				nextStage = "done"
			}
			if err := ingest.InTransaction(ctx, conn, func() error {
				return rawExec(ctx, conn, `update _mig30_reclaim_started set stage = ?`, nextStage)
			}); err != nil {
				return err
			}
		}
		stage = nextStage
	}

	if stage != "values" {
		return nil
	}

	hasValues, err := rawQueryBool(ctx, conn, `select exists(select 1 from search_values)`)
	if err != nil {
		return err
	}
	if !hasValues {
		return ingest.InTransaction(ctx, conn, func() error {
			return rawExec(ctx, conn, `update _mig30_reclaim_started set stage = 'done'`)
		})
	}

	valRanges, err := planIDRanges(ctx, conn,
		`select (id // ?) as b, count(*) from search_values group by 1 order by 1`,
		mig30ValueReclaimChunk, mig30ValueReclaimChunk)
	if err != nil {
		return err
	}
	if err := ingest.InTransaction(ctx, conn, func() error {
		return rawExec(ctx, conn, `create or replace table _mig30_search_values_new (
			id bigint primary key default nextval('search_value_ids'),
			identity varchar unique not null,
			kind varchar not null,
			value varchar
		)`)
	}); err != nil {
		return err
	}
	for i, r := range valRanges {
		if err := ingest.InTransaction(ctx, conn, func() error {
			if err := rawExec(ctx, conn, `create or replace temp table _mig30_live_vals as
				select distinct p.value_id as id
				from search_postings p
				where p.value_id >= ? and p.value_id < ?`, r.lo, r.hi); err != nil {
				return err
			}
			if err := rawExec(ctx, conn, `insert into _mig30_search_values_new (id, identity, kind, value)
				select v.id, v.identity, v.kind, v.value
				from search_values v
				join _mig30_live_vals l on l.id = v.id
				where v.id >= ? and v.id < ?`, r.lo, r.hi); err != nil {
				return err
			}
			return rawExec(ctx, conn, `drop table if exists _mig30_live_vals`)
		}); err != nil {
			return err
		}
		if (i+1)%2 == 0 {
			if err := checkpointDB(ctx, conn); err != nil {
				return err
			}
		}
	}
	if err := ingest.InTransaction(ctx, conn, func() error {
		if err := rawExec(ctx, conn, `drop table search_values; alter table _mig30_search_values_new rename to search_values`); err != nil {
			return err
		}
		return rawExec(ctx, conn, `update _mig30_reclaim_started set stage = 'done'`)
	}); err != nil {
		return err
	}
	return checkpointDB(ctx, conn)
}

func planOwnerPostingBatches(ctx context.Context, conn driver.Conn) ([]mig30IDRange, error) {
	type bucket struct {
		id       int64
		postings int64
		uvals    int64
	}
	var buckets []bucket
	if err := rawQueryRows(ctx, conn,
		`select (owner_id // ?) as b, count(*) as cnt, count(distinct value_id) as uvals
		 from search_postings
		 group by 1
		 order by 1`,
		[]any{mig30OwnerBucketSpan}, 3, func(vals []driver.Value) error {
			b, err := asInt64(vals[0])
			if err != nil {
				return err
			}
			cnt, err := asInt64(vals[1])
			if err != nil {
				return err
			}
			uv, err := asInt64(vals[2])
			if err != nil {
				return err
			}
			buckets = append(buckets, bucket{id: b, postings: cnt, uvals: uv})
			return nil
		}); err != nil {
		return nil, err
	}
	if len(buckets) == 0 {
		return nil, nil
	}

	var ranges []mig30IDRange
	curLo := buckets[0].id * mig30OwnerBucketSpan
	var curPostings, curUVals int64
	for _, b := range buckets {
		lo := b.id * mig30OwnerBucketSpan
		if curPostings > 0 && (curPostings+b.postings > mig30MaxBatchPostings || curUVals+b.uvals > mig30MaxBatchValues) {
			ranges = append(ranges, mig30IDRange{lo: curLo, hi: lo})
			curLo = lo
			curPostings = 0
			curUVals = 0
		}
		curPostings += b.postings
		curUVals += b.uvals
	}
	if curPostings > 0 {
		lastHi := (buckets[len(buckets)-1].id + 1) * mig30OwnerBucketSpan
		ranges = append(ranges, mig30IDRange{lo: curLo, hi: lastHi})
	}
	return ranges, nil
}

func planIDRanges(ctx context.Context, conn driver.Conn, query string, bucketSpan, maxRows int64) ([]mig30IDRange, error) {
	type bucket struct {
		id  int64
		cnt int64
	}
	var buckets []bucket
	if err := rawQueryRows(ctx, conn, query, []any{bucketSpan}, 2, func(vals []driver.Value) error {
		b, err := asInt64(vals[0])
		if err != nil {
			return err
		}
		cnt, err := asInt64(vals[1])
		if err != nil {
			return err
		}
		buckets = append(buckets, bucket{id: b, cnt: cnt})
		return nil
	}); err != nil {
		return nil, err
	}
	if len(buckets) == 0 {
		return nil, nil
	}

	var ranges []mig30IDRange
	curLo := buckets[0].id * bucketSpan
	var curRows int64
	for _, b := range buckets {
		lo := b.id * bucketSpan
		if curRows > 0 && curRows+b.cnt > maxRows {
			ranges = append(ranges, mig30IDRange{lo: curLo, hi: lo})
			curLo = lo
			curRows = 0
		}
		curRows += b.cnt
	}
	if curRows > 0 {
		lastHi := (buckets[len(buckets)-1].id + 1) * bucketSpan
		ranges = append(ranges, mig30IDRange{lo: curLo, hi: lastHi})
	}
	return ranges, nil
}

func insertInt64ListArrow(ctx context.Context, conn driver.Conn, table, col string, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	schema := arrow.NewSchema([]arrow.Field{{Name: col, Type: arrow.PrimitiveTypes.Int64}}, nil)
	for start := 0; start < len(ids); start += mig30ArrowChunkSize {
		end := min(start+mig30ArrowChunkSize, len(ids))
		b := array.NewRecordBuilder(arrowbridge.Allocator(), schema)
		b.Reserve(end - start)
		idB := b.Field(0).(*array.Int64Builder)
		for i := start; i < end; i++ {
			idB.Append(ids[i])
		}
		rec := b.NewRecordBatch()
		err := arrowbridge.Insert(ctx, conn, `insert into `+table+` select * from appended_data`, rec)
		rec.Release()
		b.Release()
		if err != nil {
			return err
		}
	}
	return nil
}

func insertInt64PairsArrow(ctx context.Context, conn driver.Conn, table, colA, colB string, a, bVals []int64) error {
	if len(a) == 0 {
		return nil
	}
	schema := arrow.NewSchema([]arrow.Field{
		{Name: colA, Type: arrow.PrimitiveTypes.Int64},
		{Name: colB, Type: arrow.PrimitiveTypes.Int64},
	}, nil)
	for start := 0; start < len(a); start += mig30ArrowChunkSize {
		end := min(start+mig30ArrowChunkSize, len(a))
		builder := array.NewRecordBuilder(arrowbridge.Allocator(), schema)
		builder.Reserve(end - start)
		aB := builder.Field(0).(*array.Int64Builder)
		bB := builder.Field(1).(*array.Int64Builder)
		for i := start; i < end; i++ {
			aB.Append(a[i])
			bB.Append(bVals[i])
		}
		rec := builder.NewRecordBatch()
		err := arrowbridge.Insert(ctx, conn, `insert into `+table+` select * from appended_data`, rec)
		rec.Release()
		builder.Release()
		if err != nil {
			return err
		}
	}
	return nil
}

func rawExec(ctx context.Context, conn driver.Conn, query string, values ...any) error {
	exec, ok := conn.(driver.ExecerContext)
	if !ok {
		return fmt.Errorf("migration connection does not implement ExecerContext")
	}
	args, err := rawNamedValues(conn, values)
	if err != nil {
		return err
	}
	_, err = exec.ExecContext(ctx, query, args)
	return err
}

func rawQueryRows(ctx context.Context, conn driver.Conn, query string, values []any, cols int, fn func([]driver.Value) error) (err error) {
	queryer, ok := conn.(driver.QueryerContext)
	if !ok {
		return fmt.Errorf("migration connection does not implement QueryerContext")
	}
	args, err := rawNamedValues(conn, values)
	if err != nil {
		return err
	}
	rows, err := queryer.QueryContext(ctx, query, args)
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, rows.Close())
	}()

	vals := make([]driver.Value, cols)
	for {
		nextErr := rows.Next(vals)
		if errors.Is(nextErr, io.EOF) {
			return nil
		}
		if nextErr != nil {
			return nextErr
		}
		if cbErr := fn(vals); cbErr != nil {
			return cbErr
		}
	}
}

func rawQueryBool(ctx context.Context, conn driver.Conn, query string, values ...any) (bool, error) {
	var out bool
	var got bool
	if err := rawQueryRows(ctx, conn, query, values, 1, func(vals []driver.Value) error {
		v, err := asBool(vals[0])
		if err != nil {
			return err
		}
		out = v
		got = true
		return nil
	}); err != nil {
		return false, err
	}
	if !got {
		return false, fmt.Errorf("expected boolean row for query")
	}
	return out, nil
}

func rawQueryString(ctx context.Context, conn driver.Conn, query string, values ...any) (string, error) {
	var out string
	var got bool
	if err := rawQueryRows(ctx, conn, query, values, 1, func(vals []driver.Value) error {
		v, err := asString(vals[0])
		if err != nil {
			return err
		}
		out = v
		got = true
		return nil
	}); err != nil {
		return "", err
	}
	if !got {
		return "", fmt.Errorf("expected string row for query")
	}
	return out, nil
}

func rawQueryInt64(ctx context.Context, conn driver.Conn, query string, values ...any) (int64, error) {
	var out int64
	var got bool
	if err := rawQueryRows(ctx, conn, query, values, 1, func(vals []driver.Value) error {
		v, err := asInt64(vals[0])
		if err != nil {
			return err
		}
		out = v
		got = true
		return nil
	}); err != nil {
		return 0, err
	}
	if !got {
		return 0, fmt.Errorf("expected int64 row for query")
	}
	return out, nil
}

func rawNamedValues(conn driver.Conn, values []any) ([]driver.NamedValue, error) {
	if len(values) == 0 {
		return nil, nil
	}
	args := make([]driver.NamedValue, len(values))
	for i, v := range values {
		args[i] = driver.NamedValue{Ordinal: i + 1, Value: v}
		if checker, ok := conn.(driver.NamedValueChecker); ok {
			err := checker.CheckNamedValue(&args[i])
			if err == nil {
				continue
			}
			if !errors.Is(err, driver.ErrSkip) {
				return nil, err
			}
		}
		var err error
		args[i].Value, err = driver.DefaultParameterConverter.ConvertValue(v)
		if err != nil {
			return nil, err
		}
	}
	return args, nil
}

func asInt64(v any) (int64, error) {
	switch n := v.(type) {
	case int64:
		return n, nil
	case int32:
		return int64(n), nil
	case int:
		return int64(n), nil
	default:
		return 0, fmt.Errorf("expected int64 value, got %T", v)
	}
}

func asString(v any) (string, error) {
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("expected string value, got %T", v)
	}
	return s, nil
}

func asBool(v any) (bool, error) {
	b, ok := v.(bool)
	if !ok {
		return false, fmt.Errorf("expected bool value, got %T", v)
	}
	return b, nil
}
