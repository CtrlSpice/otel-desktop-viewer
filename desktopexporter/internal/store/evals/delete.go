//go:build evals

package evals

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/searchindex"
	"github.com/google/uuid"
)

// ErrEvalsDeleteInternal reports an unexpected DuckDB failure during Eval deletion.
var ErrEvalsDeleteInternal = errors.New("evals delete internal error")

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
	return mutateEvals(ctx, db, `delete from eval_records where id in (select id from uuid_list(?))`, cleaned)
}

// Clear deletes all stored Experiments, their search catalogue entries, and Evals ingestion rejections.
func Clear(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `truncate table eval_records`); err != nil {
		return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, err)
	}
	if _, err := tx.ExecContext(ctx, `delete from ingest_rejections where signal = ?`, RejectionSignal); err != nil {
		return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, err)
	}
	if err := searchindex.CollectGarbage(ctx, tx); err != nil {
		return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, err)
	}
	return nil
}

func mutateEvals(ctx context.Context, db *sql.DB, query string, args ...any) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, err)
	}
	if err := searchindex.CollectGarbage(ctx, tx); err != nil {
		return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%w: %w", ErrEvalsDeleteInternal, err)
	}
	return nil
}
