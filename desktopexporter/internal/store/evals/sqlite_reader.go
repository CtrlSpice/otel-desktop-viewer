//go:build evals

package evals

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	_ "modernc.org/sqlite"
)

// ErrSQLiteInvalid reports an unreadable, non-regular, or corrupted SQLite file.
var ErrSQLiteInvalid = errors.New("invalid SQLite database file")

// OpenSQLiteReadOnly opens an external SQLite database file on an isolated,
// strictly read-only pure-Go connection handle without attaching anything to DuckDB.
func OpenSQLiteReadOnly(ctx context.Context, path string) (*sql.DB, error) {
	cleaned := filepath.Clean(path)
	info, err := os.Stat(cleaned)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrSQLiteInvalid, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: %q is not a regular file", ErrSQLiteInvalid, cleaned)
	}
	abs, err := filepath.Abs(cleaned)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrSQLiteInvalid, err)
	}

	dsn := sqliteReadOnlyURI(abs)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrSQLiteInvalid, err)
	}
	db.SetMaxOpenConns(2)
	db.SetMaxIdleConns(2)

	var schemaVersion int64
	if err := db.QueryRowContext(ctx, `pragma schema_version`).Scan(&schemaVersion); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("%w: %w", ErrSQLiteInvalid, err)
	}
	return db, nil
}

func sqliteReadOnlyURI(absPath string) string {
	slashed := filepath.ToSlash(absPath)
	if runtime.GOOS == "windows" && !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	u := url.URL{
		Scheme: "file",
		Path:   slashed,
	}
	q := url.Values{}
	q.Set("mode", "ro")
	q.Add("_pragma", "query_only(1)")
	q.Add("_pragma", "busy_timeout(5000)")
	u.RawQuery = q.Encode()
	return u.String()
}
