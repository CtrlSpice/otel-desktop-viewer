//go:build evals

package evals

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/searchindex"
	"github.com/google/uuid"
)

// ErrEvalsDeleteInternal reports an unexpected DuckDB failure during Eval deletion.
var ErrEvalsDeleteInternal = errors.New("evals delete internal error")

// ErrInvalidRunID reports a malformed Run UUID argument.
var ErrInvalidRunID = errors.New("invalid evaluation run ID")

func evalRefsFromRecordsSQL(targetCTE, filter string) string {
	return targetCTE + `select 'experiment:experiment:' || id::varchar as ref
		from eval_records` + filter + `
		group by id
		union
		select 'experiment:grade:' || sg.id::varchar as ref
		from (select unnest(summary_grades) as sg from eval_records` + filter + `)
		where sg.id is not null
		union
		select 'experiment:case:' || id::varchar || ':' || c.id::varchar as ref
		from (select id, unnest(cases) as c from eval_records` + filter + `)
		where c.id is not null
		union
		select 'experiment:result:' || r.id::varchar as ref
		from (select unnest(results) as r from eval_records` + filter + `)
		where r.id is not null
		union
		select 'experiment:grade:' || g.id::varchar as ref
		from (select unnest(grades) as g from eval_records` + filter + `)
		where g.id is not null
		union
		select 'experiment:step:' || s.step_id::varchar as ref
		from (
			select step_id
			from (select experiment_id as id, id as step_id from eval_step_rows)` + filter + `
		) s
		where s.step_id is not null`
}

func queryInt64Column(ctx context.Context, tx *sql.Tx, query string, args ...any) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if scanErr := rows.Scan(&id); scanErr != nil {
			return nil, scanErr
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func collectOwnerIDsForExperiments(ctx context.Context, tx *sql.Tx, expIDs []string) ([]int64, error) {
	if len(expIDs) == 0 {
		return nil, nil
	}
	return queryInt64Column(ctx, tx,
		`select id from search_owners where signal = 'experiment' and try_cast(root_key as uuid) in (select id from uuid_list($1))`,
		expIDs)
}

func collectAllEvalOwnerIDs(ctx context.Context, tx *sql.Tx) ([]int64, error) {
	return queryInt64Column(ctx, tx, `select id from search_owners where signal = 'experiment'`)
}

// DeleteRun deletes one Run (experiment_id) from eval_records and garbage-collects
// its search_owners, search_postings, search_paths, and search_values entries atomically.
// It returns true when at least one eval_records row was removed.
func DeleteRun(ctx context.Context, st *store.Store, runID string) (bool, error) {
	parsed, err := uuid.Parse(runID)
	if err != nil {
		return false, fmt.Errorf("%w %q: %w", ErrInvalidRunID, runID, err)
	}
	canonical := parsed.String()
	var deleted bool
	err = st.WithDBWrite(func(db *sql.DB) error {
		tx, txErr := db.BeginTx(ctx, nil)
		if txErr != nil {
			return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, txErr)
		}
		defer tx.Rollback()
		ownerIDs, idErr := collectOwnerIDsForExperiments(ctx, tx, []string{canonical})
		if idErr != nil {
			return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, idErr)
		}
		res, execErr := tx.ExecContext(ctx, `delete from eval_records where id = ?::uuid`, canonical)
		if execErr != nil {
			return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, execErr)
		}
		if _, execErr := tx.ExecContext(ctx, `delete from eval_step_payloads where experiment_id = ?::uuid`, canonical); execErr != nil {
			return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, execErr)
		}
		if _, execErr := tx.ExecContext(ctx, `delete from eval_step_rows where experiment_id = ?::uuid`, canonical); execErr != nil {
			return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, execErr)
		}
		if _, execErr := tx.ExecContext(ctx, `delete from eval_tags where scope_kind = 'experiment' and evaluation = '' and scope_key = ?`, canonical); execErr != nil {
			return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, execErr)
		}
		if _, execErr := tx.ExecContext(ctx, `delete from eval_notes where scope_kind = 'experiment' and evaluation = '' and scope_key = ?`, canonical); execErr != nil {
			return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, execErr)
		}
		affected, rowsErr := res.RowsAffected()
		if rowsErr != nil {
			return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, rowsErr)
		}
		deleted = affected > 0
		if len(ownerIDs) > 0 {
			if gcErr := searchindex.DeleteOwnersByIDs(ctx, tx, ownerIDs); gcErr != nil {
				return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, gcErr)
			}
		}
		if gcErr := searchindex.DeleteRootTokenPostings(ctx, tx, searchindex.SignalCodeExperiment, []string{canonical}); gcErr != nil {
			return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, gcErr)
		}
		if commitErr := tx.Commit(); commitErr != nil {
			return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, commitErr)
		}
		return nil
	})
	return deleted, err
}

// DeleteExperiments deletes the specified Experiments and cleans up all owned
// Case, Result, Grade, Step, and orphaned search catalogue rows atomically.
func DeleteExperiments(ctx context.Context, db *sql.DB, experimentIDs []string) error {
	if len(experimentIDs) == 0 {
		return nil
	}
	cleaned := make([]string, 0, len(experimentIDs))
	for _, raw := range experimentIDs {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			return fmt.Errorf("invalid experiment ID %q: %w", raw, err)
		}
		cleaned = append(cleaned, parsed.String())
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, err)
	}
	defer tx.Rollback()
	ownerIDs, idErr := collectOwnerIDsForExperiments(ctx, tx, cleaned)
	if idErr != nil {
		return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, idErr)
	}
	if _, err := tx.ExecContext(ctx, `delete from eval_records where id in (select id from uuid_list(?))`, cleaned); err != nil {
		return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, err)
	}
	if _, err := tx.ExecContext(ctx, `delete from eval_step_payloads where experiment_id in (select id from uuid_list(?))`, cleaned); err != nil {
		return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, err)
	}
	if _, err := tx.ExecContext(ctx, `delete from eval_step_rows where experiment_id in (select id from uuid_list(?))`, cleaned); err != nil {
		return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, err)
	}
	if _, err := tx.ExecContext(ctx, `delete from eval_tags where scope_kind = 'experiment' and evaluation = '' and scope_key = any(?::varchar[])`, cleaned); err != nil {
		return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, err)
	}
	if _, err := tx.ExecContext(ctx, `delete from eval_notes where scope_kind = 'experiment' and evaluation = '' and scope_key = any(?::varchar[])`, cleaned); err != nil {
		return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, err)
	}
	if len(ownerIDs) > 0 {
		if err := searchindex.DeleteOwnersByIDs(ctx, tx, ownerIDs); err != nil {
			return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, err)
		}
	}
	if err := searchindex.DeleteRootTokenPostings(ctx, tx, searchindex.SignalCodeExperiment, cleaned); err != nil {
		return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, err)
	}
	return nil
}

// Clear deletes all stored Experiments, their search catalogue entries, and Evals ingestion rejections.
func Clear(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, err)
	}
	defer tx.Rollback()
	ownerIDs, idErr := collectAllEvalOwnerIDs(ctx, tx)
	if idErr != nil {
		return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, idErr)
	}
	if _, err := tx.ExecContext(ctx, `truncate table eval_records`); err != nil {
		return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, err)
	}
	if _, err := tx.ExecContext(ctx, `truncate table eval_step_payloads`); err != nil {
		return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, err)
	}
	if _, err := tx.ExecContext(ctx, `truncate table eval_step_rows`); err != nil {
		return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, err)
	}
	if _, err := tx.ExecContext(ctx, `truncate table eval_tags`); err != nil {
		return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, err)
	}
	if _, err := tx.ExecContext(ctx, `truncate table eval_notes`); err != nil {
		return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, err)
	}
	if _, err := tx.ExecContext(ctx, `delete from ingest_rejections where signal = ?`, RejectionSignal); err != nil {
		return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, err)
	}
	if len(ownerIDs) > 0 {
		if err := searchindex.DeleteOwnersByIDs(ctx, tx, ownerIDs); err != nil {
			return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, err)
		}
	}
	if err := searchindex.DeleteSignalTokenPostings(ctx, tx, searchindex.SignalCodeExperiment); err != nil {
		return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, err)
	}
	return nil
}
