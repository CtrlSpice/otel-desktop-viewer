package ingest

import (
	"context"
	"database/sql"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/searchindex"
)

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
		if _, err := tx.ExecContext(ctx, `delete from search_owners where signal='log'`); err != nil {
			return err
		}
		if err := searchindex.DeleteSignalTokenPostings(ctx, tx, searchindex.SignalCodeLog); err != nil {
			return err
		}
	} else {
		rows, err := tx.QueryContext(ctx, `select distinct try_cast(root_key as uuid)::varchar from search_owners where signal='log' and root_key not in (select id::varchar from logs)`)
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
		if _, err := tx.ExecContext(ctx, `delete from search_owners where signal='log' and root_key not in (select id::varchar from logs)`); err != nil {
			return err
		}
		if len(deadIDs) > 0 {
			if err := searchindex.DeleteRootTokenPostings(ctx, tx, searchindex.SignalCodeLog, deadIDs); err != nil {
				return err
			}
		}
	}

	if err := searchindex.CollectAttributeAndContextGarbage(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}
