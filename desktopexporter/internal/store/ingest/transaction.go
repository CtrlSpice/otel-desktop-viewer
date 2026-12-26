package ingest

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
)

// InTransaction runs fn inside a single DuckDB transaction on conn, committing
// on nil and rolling back otherwise.
//
// Appenders commit at every flush unless a transaction holds them together, so
// without this a batch that failed after its first flush left earlier rows
// durable -- and the sender's retry then collided with them. Appenders honour a
// transaction on their own connection.
func InTransaction(ctx context.Context, conn driver.Conn, fn func() error) (err error) {
	exec, ok := conn.(driver.ExecerContext)
	if !ok {
		return fmt.Errorf("InTransaction: %w: connection cannot execute statements", ErrIngestInternal)
	}

	if _, beginErr := exec.ExecContext(ctx, "begin transaction", nil); beginErr != nil {
		return fmt.Errorf("InTransaction: %w: begin: %w", ErrIngestInternal, beginErr)
	}

	// Closing ignores cancellation at both ends. Ingest owns one connection for
	// the life of the process, so a transaction left open fails every later
	// batch with "cannot start a transaction within a transaction" -- and that
	// begin returns before reaching any rollback, so nothing recovers it.
	closeCtx := context.WithoutCancel(ctx)
	ok = false

	defer func() {
		if !ok {
			if _, rbErr := exec.ExecContext(closeCtx, "rollback", nil); rbErr != nil {
				rbWrapped := fmt.Errorf("InTransaction: %w: rollback: %w", ErrIngestInternal, rbErr)
				if err != nil {
					err = errors.Join(err, rbWrapped)
				} else {
					err = rbWrapped
				}
			}
			return
		}
		if _, cErr := exec.ExecContext(closeCtx, "commit", nil); cErr != nil {
			err = fmt.Errorf("InTransaction: %w: commit: %w", ErrIngestInternal, cErr)
			// Harmless if the failed commit already closed it, essential if not.
			if _, rbErr := exec.ExecContext(closeCtx, "rollback", nil); rbErr != nil {
				err = errors.Join(err, fmt.Errorf("InTransaction: %w: rollback after failed commit: %w", ErrIngestInternal, rbErr))
			}
		}
	}()

	err = fn()
	ok = err == nil
	return err
}
