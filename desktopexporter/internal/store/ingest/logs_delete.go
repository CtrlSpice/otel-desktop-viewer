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
	if _, err := tx.ExecContext(ctx, `delete from search_owners where signal='log' and root_key not in (select id::varchar from logs)`); err != nil {
		return err
	}
	if err := searchindex.CollectGarbage(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}
