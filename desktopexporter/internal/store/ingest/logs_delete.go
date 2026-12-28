package ingest

import (
	"context"
	"database/sql"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/searchindex"
)

func hasRowsAffected(res sql.Result) bool {
	if res == nil {
		return true
	}
	n, err := res.RowsAffected()
	if err != nil {
		return true
	}
	return n > 0
}

// DeleteLogsByIDs removes the named log rows and their search catalogue entries
// atomically, sweeping only contexts referenced by deleted owners.
func DeleteLogsByIDs(ctx context.Context, db *sql.DB, logIDs []string) error {
	if len(logIDs) == 0 {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `delete from logs where id in (select id from uuid_list(?))`, logIDs)
	if err != nil {
		return err
	}
	deletedOwners, err := searchindex.DeleteOwnersByRootUUIDs(ctx, tx, "log", logIDs)
	if err != nil {
		return err
	}
	if hasRowsAffected(res) || deletedOwners {
		if err := searchindex.DeleteRootTokenPostings(ctx, tx, searchindex.SignalCodeLog, logIDs); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeleteLogs commits log deletion and search catalogue cleanup together.
// Cancellation or any statement failure rolls back both sides of the boundary.
// The caller holds the store write lock and must not already hold a transaction.
func DeleteLogs(ctx context.Context, db *sql.DB, query string, args ...any) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return err
	}

	var hasRemaining bool
	if err := tx.QueryRowContext(ctx, `select exists(select 1 from logs limit 1)`).Scan(&hasRemaining); err != nil {
		return err
	}
	if !hasRemaining {
		if _, err := searchindex.DeleteSignalOwners(ctx, tx, "log"); err != nil {
			return err
		}
		if err := searchindex.DeleteSignalTokenPostings(ctx, tx, searchindex.SignalCodeLog); err != nil {
			return err
		}
		return tx.Commit()
	}

	dropDeadLogs := func() {
		_, _ = tx.ExecContext(ctx, `drop table if exists search_gc_dead_logs`)
	}
	dropDeadLogs()
	defer dropDeadLogs()

	if _, err := tx.ExecContext(ctx, `create or replace temp table search_gc_dead_logs as
		select o.id, try_cast(o.root_key as uuid)::varchar as root_id
		from search_owners o
		where o.signal = 'log'
		  and not exists (select 1 from logs l where l.id::varchar = o.root_key)`); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `select distinct root_id from search_gc_dead_logs where root_id is not null`)
	if err != nil {
		return err
	}
	var deadIDs []string
	for rows.Next() {
		var id sql.NullString
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return err
		}
		if id.Valid && id.String != "" {
			deadIDs = append(deadIDs, id.String)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `delete from search_owners where id in (select id from search_gc_dead_logs)`); err != nil {
		return err
	}
	dropDeadLogs()

	if len(deadIDs) > 0 {
		if err := searchindex.DeleteRootTokenPostings(ctx, tx, searchindex.SignalCodeLog, deadIDs); err != nil {
			return err
		}
	}
	if err := searchindex.CollectAttributeAndContextGarbage(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}
