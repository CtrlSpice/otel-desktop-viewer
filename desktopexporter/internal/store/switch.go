package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/commitbridge"
	"go.uber.org/zap"
)

// OpenDatabase switches the store to an existing database file by checkpointing
// and closing the active DuckDB instance, then opening targetPath cleanly.
// onActivated runs after the target database opens; if it fails, the previous
// database is reopened. onActivated must not call back into Store.
func (s *Store) OpenDatabase(ctx context.Context, targetPath string, onActivated func() error) error {
	return s.switchDatabase(ctx, targetPath, false, onActivated)
}

// CreateDatabase creates a new database file without overwriting an existing
// one, switches the store to it, and runs onActivated before exposing it.
// onActivated must not call back into Store.
func (s *Store) CreateDatabase(ctx context.Context, targetPath string, onActivated func() error) error {
	return s.switchDatabase(ctx, targetPath, true, onActivated)
}

func (s *Store) switchDatabase(ctx context.Context, targetPath string, create bool, onActivated func() error) error {
	if s.inMemory {
		return ErrDatabaseSwitchUnsupported
	}
	targetPath = filepath.Clean(targetPath)
	if !filepath.IsAbs(targetPath) || strings.Contains(targetPath, "?") {
		return fmt.Errorf("invalid database path: %q", targetPath)
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	s.switchMu.Lock()
	defer s.switchMu.Unlock()

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed || s.db == nil {
		return ErrStoreConnectionClosed
	}

	if create {
		if err := checkCreateTargetAbsent(targetPath); err != nil {
			return err
		}
	} else {
		info, err := os.Lstat(targetPath)
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%w: %s", ErrDatabaseNotFound, filepath.Base(targetPath))
		}
		if err != nil {
			return fmt.Errorf("inspect database: %w", err)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("database is not a regular file: %s", filepath.Base(targetPath))
		}
		if sameFilePath(targetPath, s.dbPath) {
			if onActivated != nil {
				return onActivated()
			}
			return nil
		}
	}

	oldPath := s.dbPath
	oldCommits := s.commits
	var oldRev uint64
	if oldCommits != nil {
		oldRev, _, _ = oldCommits.Snapshot()
	}

	// Flush WAL into the main database file so switching away leaves a
	// clean, self-contained .duckdb file on disk.
	if _, err := s.db.ExecContext(context.Background(), "checkpoint"); err != nil {
		s.logger.Warn("checkpoint before database switch failed",
			zap.String("database", oldPath),
			zap.Error(err))
	}
	if err := s.databaseHandles.closeDB(); err != nil {
		s.logger.Warn("closing active database before switch returned error",
			zap.String("database", oldPath),
			zap.Error(err))
	}

	var (
		next         databaseHandles
		createdInfo  os.FileInfo
		createdOwned bool
		err          error
	)
	if create {
		next, createdInfo, createdOwned, err = createDatabaseHandles(ctx, targetPath, s.memoryCapBytes, s.logger)
	} else {
		next, err = openDatabaseHandles(ctx, targetPath, s.memoryCapBytes, s.logger)
	}
	if err != nil {
		if restoreErr := s.restorePrevious(oldPath, oldCommits, oldRev); restoreErr != nil {
			return errors.Join(err, restoreErr)
		}
		return err
	}

	if onActivated != nil {
		if err := onActivated(); err != nil {
			_ = next.closeAll()
			if create && createdOwned {
				removeOwnedDatabaseArtifacts(targetPath, createdInfo)
			}
			if restoreErr := s.restorePrevious(oldPath, oldCommits, oldRev); restoreErr != nil {
				return errors.Join(err, restoreErr)
			}
			return err
		}
	}

	s.databaseHandles = next
	s.revisionBase += oldRev + 1
	if oldCommits != nil {
		oldCommits.Close()
	}
	return nil
}

// Test hooks for deterministically exercising TOCTOU races during CreateDatabase.
var (
	beforeCreateOpenHook      func()
	beforeCreateConnectorHook func()
)

// createDatabaseHandles initializes a staged capture in a private directory and
// publishes it with os.Link so an existing or racing target is never adopted
// or overwritten, and rollback deletes only the proven owned inode.
func createDatabaseHandles(ctx context.Context, targetPath string, memoryCapBytes int64, logger *zap.Logger) (databaseHandles, os.FileInfo, bool, error) {
	if beforeCreateOpenHook != nil {
		beforeCreateOpenHook()
	}
	if err := checkCreateTargetAbsent(targetPath); err != nil {
		return databaseHandles{}, nil, false, err
	}

	tmpDir, err := os.MkdirTemp(filepath.Dir(targetPath), ".create-*")
	if err != nil {
		return databaseHandles{}, nil, false, fmt.Errorf("create staging directory: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	tempPath := filepath.Join(tmpDir, "create.duckdb")
	staged, err := openDatabaseHandles(ctx, tempPath, memoryCapBytes, logger)
	if err != nil {
		return databaseHandles{}, nil, false, err
	}
	if _, err := staged.db.ExecContext(context.Background(), "checkpoint"); err != nil {
		_ = staged.closeAll()
		return databaseHandles{}, nil, false, fmt.Errorf("checkpoint staged database: %w", err)
	}
	if err := staged.closeAll(); err != nil {
		return databaseHandles{}, nil, false, fmt.Errorf("close staged database: %w", err)
	}

	createdInfo, err := os.Lstat(tempPath)
	if err != nil {
		return databaseHandles{}, nil, false, fmt.Errorf("inspect staged database: %w", err)
	}

	if beforeCreateConnectorHook != nil {
		beforeCreateConnectorHook()
	}
	if err := checkCreateSidecarsAbsent(targetPath); err != nil {
		return databaseHandles{}, nil, false, err
	}
	if err := os.Link(tempPath, targetPath); err != nil {
		if errors.Is(err, os.ErrExist) {
			return databaseHandles{}, nil, false, fmt.Errorf("%w: %s", ErrDatabaseAlreadyExists, filepath.Base(targetPath))
		}
		return databaseHandles{}, nil, false, fmt.Errorf("publish new database: %w", err)
	}
	publishedInfo, err := os.Lstat(targetPath)
	if err != nil {
		return databaseHandles{}, nil, false, fmt.Errorf("inspect published database: %w", err)
	}
	// Compare while tempPath still exists so Windows initializes lazy file IDs on both FileInfo values.
	if !publishedInfo.Mode().IsRegular() || !os.SameFile(createdInfo, publishedInfo) {
		return databaseHandles{}, nil, false, fmt.Errorf("%w: %s", ErrDatabaseAlreadyExists, filepath.Base(targetPath))
	}
	if err := checkCreateSidecarsAbsent(targetPath); err != nil {
		if sameOwnedFile(targetPath, publishedInfo) {
			_ = os.Remove(targetPath)
		}
		return databaseHandles{}, nil, false, err
	}
	_ = os.RemoveAll(tmpDir)

	next, err := openDatabaseHandles(ctx, targetPath, memoryCapBytes, logger)
	if err != nil {
		removeOwnedDatabaseArtifacts(targetPath, publishedInfo)
		return databaseHandles{}, nil, false, err
	}
	if !sameOwnedFile(targetPath, publishedInfo) {
		_ = next.closeAll()
		return databaseHandles{}, nil, false, fmt.Errorf("%w: %s", ErrDatabaseAlreadyExists, filepath.Base(targetPath))
	}
	return next, publishedInfo, true, nil
}

func checkCreateTargetAbsent(targetPath string) error {
	return checkCreatePathsAbsent(targetPath, targetPath+".wal", targetPath+".tmp")
}

func checkCreateSidecarsAbsent(targetPath string) error {
	return checkCreatePathsAbsent(targetPath+".wal", targetPath+".tmp")
}

func checkCreatePathsAbsent(paths ...string) error {
	for _, candidate := range paths {
		_, err := os.Lstat(candidate)
		if err == nil {
			return fmt.Errorf("%w: %s", ErrDatabaseAlreadyExists, filepath.Base(candidate))
		}
		if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("inspect destination database: %w", err)
		}
	}
	return nil
}

func (s *Store) restorePrevious(oldPath string, oldCommits *commitbridge.Observer, oldRev uint64) error {
	restored, err := openDatabaseHandles(context.Background(), oldPath, s.memoryCapBytes, s.logger)
	if err != nil {
		s.closed = true
		if oldCommits != nil {
			oldCommits.Close()
		}
		s.commits = nil
		return fmt.Errorf("restore previous database %s: %w", oldPath, err)
	}
	s.databaseHandles = restored
	s.revisionBase += oldRev + 1
	if oldCommits != nil {
		oldCommits.Close()
	}
	return nil
}

func sameFilePath(a, b string) bool {
	cleanA := filepath.Clean(a)
	cleanB := filepath.Clean(b)
	if cleanA == cleanB {
		return true
	}
	// Distinct filenames (such as a hard link alias) must switch paths so the
	// live Store.DBPath and session metadata never diverge.
	if filepath.Base(cleanA) != filepath.Base(cleanB) {
		return false
	}
	dirA, errA := filepath.EvalSymlinks(filepath.Dir(cleanA))
	dirB, errB := filepath.EvalSymlinks(filepath.Dir(cleanB))
	if errA != nil || errB != nil || dirA != dirB {
		return false
	}
	ai, err := os.Stat(cleanA)
	if err != nil {
		return false
	}
	bi, err := os.Stat(cleanB)
	return err == nil && os.SameFile(ai, bi)
}

func sameOwnedFile(dbPath string, createdInfo os.FileInfo) bool {
	if createdInfo == nil {
		return false
	}
	info, err := os.Lstat(dbPath)
	return err == nil && info.Mode().IsRegular() && os.SameFile(createdInfo, info)
}

func removeOwnedDatabaseArtifacts(dbPath string, createdInfo os.FileInfo) {
	if !sameOwnedFile(dbPath, createdInfo) {
		return
	}
	_ = os.Remove(dbPath)
	_ = os.Remove(dbPath + ".wal")
	_ = os.RemoveAll(dbPath + ".tmp")
}
