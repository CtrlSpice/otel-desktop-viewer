package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/ingest"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/nested"
)

var ErrRetentionInternal = errors.New("retention internal error")

const (
	// pruneFraction is the share of the oldest telemetry (by time percentile)
	// deleted per pruning round. Small enough that one round rarely erases
	// history someone is actively looking at; EnforceRetention loops when a
	// single round doesn't free enough space.
	pruneFraction = 0.10

	// maxPruneRounds bounds the prune-measure loop within one enforcement
	// pass because deleted bytes do not map linearly to rows.
	maxPruneRounds = 3

	// pruneSampleMinRows is the row-count threshold above which cutoff
	// estimation switches from an exact sort to deterministic block sampling.
	pruneSampleMinRows = 100_000

	// pruneSamplePercent is the deterministic system block sample percentage
	// used when estimating a retention cutoff on large tables.
	pruneSamplePercent = 5
)

// SizeBytes reports the current size of the telemetry store.
//
// In disk mode this is the size of the database file plus its write-ahead
// log, which is what actually occupies the user's disk. In in-memory mode
// it is the total tracked by DuckDB's duckdb_memory() table function, since
// there is no file to measure.
func (s *Store) SizeBytes(ctx context.Context) (int64, error) {
	var size int64
	err := s.WithDBRead(func(db *sql.DB) error {
		var err error
		size, err = s.sizeBytes(ctx, db)
		return err
	})
	return size, err
}

// SizeBytesWithDB reports store size using a *sql.DB the caller already
// obtained from WithDBRead or WithDBWrite. Use this instead of SizeBytes when
// already inside a WithDB* callback: calling SizeBytes there would acquire the
// read lock a second time, which deadlocks if a writer queues between the two
// acquisitions.
func (s *Store) SizeBytesWithDB(ctx context.Context, db *sql.DB) (int64, error) {
	return s.sizeBytes(ctx, db)
}

// sizeBytes is the unlocked implementation. Callers must already hold s.mu.
func (s *Store) sizeBytes(ctx context.Context, db *sql.DB) (int64, error) {
	if s.dbPath == "" {
		var size int64
		err := db.QueryRowContext(ctx,
			`select coalesce(sum(memory_usage_bytes), 0) from duckdb_memory()`,
		).Scan(&size)
		if err != nil {
			return 0, fmt.Errorf("SizeBytes: %w: %w", ErrRetentionInternal, err)
		}
		return size, nil
	}

	var total int64
	for _, path := range []string{s.dbPath, s.dbPath + ".wal"} {
		info, err := os.Stat(path)
		if errors.Is(err, fs.ErrNotExist) {
			// The WAL is transient; it not existing is normal.
			continue
		}
		if err != nil {
			return 0, fmt.Errorf("SizeBytes: %w: %w", ErrRetentionInternal, err)
		}
		total += info.Size()
	}
	return total, nil
}

// EnforceRetention prunes the oldest telemetry until the store fits within
// maxBytes. maxBytes <= 0 disables enforcement. Each round deletes the oldest
// pruneFraction of every signal (by time percentile) and checkpoints so
// DuckDB reclaims the space, re-measuring between rounds.
//
// The write lock is taken per round, not for the whole pass, so queries can
// interleave between rounds. A full pass runs up to three checkpoints; holding
// the lock across all of them would block every reader for the entire pass.
func (s *Store) EnforceRetention(ctx context.Context, maxBytes int64) error {
	if maxBytes <= 0 {
		return nil
	}

	for round := 0; round < maxPruneRounds; round++ {
		fits, err := s.enforceRound(ctx, maxBytes)
		if err != nil {
			return err
		}
		if fits {
			return nil
		}
	}
	return nil
}

// enforceRound runs one measure-prune-checkpoint round under the write lock.
// It reports whether the store already fits within maxBytes, in which case no
// pruning was done and the caller can stop.
func (s *Store) enforceRound(ctx context.Context, maxBytes int64) (bool, error) {
	fits := false
	err := s.WithDBWrite(func(db *sql.DB) error {
		size, err := s.sizeBytes(ctx, db)
		if err != nil {
			return err
		}
		if size <= maxBytes {
			fits = true
			return nil
		}

		prunedSpans, err := s.pruneOldestSpans(ctx, db)
		if err != nil {
			return err
		}
		prunedLogs, err := s.pruneOldestLogs(ctx, db)
		if err != nil {
			return err
		}
		prunedPoints, err := s.pruneOldestDatapoints(ctx, db)
		if err != nil {
			return err
		}
		if !prunedSpans && !prunedLogs && !prunedPoints {
			fits = true
			return nil
		}

		// Checkpoint flushes the WAL and lets DuckDB reuse the freed blocks.
		// Without it the file/memory measurement would not move.
		if _, err := db.ExecContext(ctx, `checkpoint`); err != nil {
			return fmt.Errorf("EnforceRetention: %w: %w", ErrRetentionInternal, err)
		}
		return nil
	})
	return fits, err
}

// pruneCutoffForTable returns the timestamp at or below which rows in table
// should be deleted. Small tables run an exact discrete quantile so boundary
// rows behave deterministically, while large tables use a deterministic system
// block sample with an exact fallback if the sample yields no rows.
func (s *Store) pruneCutoffForTable(ctx context.Context, db *sql.DB, table, timeExpr string) (uint64, bool, error) {
	var rowCount int64
	if err := db.QueryRowContext(ctx, `select count(*) from `+table).Scan(&rowCount); err != nil {
		return 0, false, fmt.Errorf("pruneCutoff: %w: %w", ErrRetentionInternal, err)
	}
	if rowCount == 0 {
		return 0, false, nil
	}
	exactQuery := fmt.Sprintf("select quantile_disc(%s, ?) from %s", timeExpr, table)
	if rowCount >= pruneSampleMinRows {
		sampledQuery := fmt.Sprintf("select quantile_disc(%s, ?) from %s using sample %d percent (system, 1)", timeExpr, table, pruneSamplePercent)
		cutoff, ok, err := s.pruneCutoff(ctx, db, sampledQuery)
		if err != nil {
			return 0, false, err
		}
		if ok {
			return cutoff, true, nil
		}
	}
	return s.pruneCutoff(ctx, db, exactQuery)
}

// pruneCutoff returns the timestamp at or below which rows should be deleted,
// i.e. the pruneFraction percentile of the given time expression. Returns
// (0, false) when the query yields null.
func (s *Store) pruneCutoff(ctx context.Context, db *sql.DB, query string) (uint64, bool, error) {
	var cutoff sql.Null[uint64]
	if err := db.QueryRowContext(ctx, query, pruneFraction).Scan(&cutoff); err != nil {
		return 0, false, fmt.Errorf("pruneCutoff: %w: %w", ErrRetentionInternal, err)
	}
	return cutoff.V, cutoff.Valid, nil
}

// pruneOldestSpans deletes the oldest fraction of spans along with their
// owned events and links in the same transaction.
//
// Owned attributes and context are removed with their rows.
func (s *Store) pruneOldestSpans(ctx context.Context, db *sql.DB) (bool, error) {
	cutoff, ok, err := s.pruneCutoffForTable(ctx, db, "spans", "start_time")
	if err != nil || !ok {
		return false, err
	}
	if err := nested.Mutate(ctx, db, `delete from spans where start_time <= ?::ubigint`, fmt.Sprint(cutoff)); err != nil {
		return false, err
	}
	return true, nil
}

// pruneOldestLogs deletes the oldest fraction of logs. Attributes are swept
// separately, for the reason given on pruneOldestSpans.
// Logs may arrive with timestamp = 0 (unset), using observed_timestamp as the
// fallback to mirror how GetStats computes lastReceived.
func (s *Store) pruneOldestLogs(ctx context.Context, db *sql.DB) (bool, error) {
	const logTime = `coalesce(nullif(timestamp, 0), observed_timestamp)`

	cutoff, ok, err := s.pruneCutoffForTable(ctx, db, "logs", logTime)
	if err != nil || !ok {
		return false, err
	}

	if err := ingest.DeleteLogs(ctx, db, `delete from logs where `+logTime+` <= (select unnest(?::ubigint[]))`, []uint64{cutoff}); err != nil {
		return false, fmt.Errorf("pruneOldestLogs: %w: %w", ErrRetentionInternal, err)
	}
	return true, nil
}

// pruneOldestDatapoints deletes the oldest fraction of metric_points rows with
// their exemplars. Generated Metric and series identity rows remain so
// reingestion resolves the same database-local IDs.
func (s *Store) pruneOldestDatapoints(ctx context.Context, db *sql.DB) (bool, error) {
	cutoff, ok, err := s.pruneCutoffForTable(ctx, db, "metric_points", "timestamp")
	if err != nil || !ok {
		return false, err
	}
	if err := nested.PrunePoints(ctx, db, cutoff); err != nil {
		return false, err
	}
	return true, nil
}
