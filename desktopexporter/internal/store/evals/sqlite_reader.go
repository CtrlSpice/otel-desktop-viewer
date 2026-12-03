//go:build evals

package evals

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	_ "modernc.org/sqlite"
)

var sqliteHeaderMagic = []byte("SQLite format 3\x00")

// ErrSQLiteInvalid reports an unreadable, non-regular, or corrupted SQLite file.
var ErrSQLiteInvalid = errors.New("invalid SQLite database file")

// OpenSQLiteReadOnly opens an external SQLite database file on an isolated,
// strictly read-only pure-Go connection handle without attaching anything to DuckDB.
func OpenSQLiteReadOnly(ctx context.Context, path string) (*sql.DB, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	normalized, err := normalizeSQLitePath(path)
	if err != nil {
		return nil, err
	}
	cleaned := filepath.Clean(normalized)
	info, err := os.Lstat(cleaned)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrSQLiteInvalid, err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: %q is not a regular file", ErrSQLiteInvalid, cleaned)
	}
	if err := verifySQLiteHeader(cleaned, info); err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(cleaned)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrSQLiteInvalid, err)
	}
	if strings.HasPrefix(abs, `\\`) {
		return nil, fmt.Errorf("%w: UNC network paths are not supported", ErrSQLiteInvalid)
	}

	hasNonEmptyWAL, err := inspectSQLiteSidecars(abs)
	if err != nil {
		return nil, err
	}
	if !hasNonEmptyWAL {
		return openSQLiteHandle(ctx, abs, info, true)
	}
	db, err := openSQLiteHandle(ctx, abs, info, false)
	if err == nil {
		return db, nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return nil, err
	}
	return openSQLiteHandle(ctx, abs, info, true)
}

func openSQLiteHandle(ctx context.Context, absPath string, info os.FileInfo, immutable bool) (*sql.DB, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dsn := sqliteReadOnlyURI(absPath, immutable)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, wrapSQLiteErr(err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	var schemaVersion int64
	if err := db.QueryRowContext(ctx, `pragma schema_version`).Scan(&schemaVersion); err != nil {
		_ = db.Close()
		return nil, wrapSQLiteErr(err)
	}
	postInfo, err := os.Lstat(absPath)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("%w: %w", ErrSQLiteInvalid, err)
	}
	if postInfo.Mode()&os.ModeSymlink != 0 || !postInfo.Mode().IsRegular() || !os.SameFile(info, postInfo) {
		_ = db.Close()
		return nil, fmt.Errorf("%w: file changed or is not a regular file", ErrSQLiteInvalid)
	}
	if err := verifyNoSymlinkSidecars(absPath); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func normalizeSQLitePath(raw string) (string, error) {
	if raw == "" {
		return "", fmt.Errorf("%w: empty path", ErrSQLiteInvalid)
	}
	if strings.HasPrefix(raw, `\\.\`) {
		return "", fmt.Errorf("%w: device paths are not supported", ErrSQLiteInvalid)
	}
	if strings.HasPrefix(raw, `\\?\`) {
		rest := raw[4:]
		if len(rest) >= 4 && strings.EqualFold(rest[:4], `UNC\`) {
			return "", fmt.Errorf("%w: UNC network paths are not supported", ErrSQLiteInvalid)
		}
		if len(rest) >= 2 && isASCIIAlpha(rest[0]) && rest[1] == ':' && (len(rest) == 2 || rest[2] == '\\' || rest[2] == '/') {
			return rest, nil
		}
		return "", fmt.Errorf("%w: unsupported extended path prefix", ErrSQLiteInvalid)
	}
	if strings.HasPrefix(raw, `\\`) || (runtime.GOOS == "windows" && strings.HasPrefix(raw, `//`)) {
		return "", fmt.Errorf("%w: UNC network paths are not supported", ErrSQLiteInvalid)
	}
	return raw, nil
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

func verifyNoSymlinkSidecars(absPath string) error {
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		sidecarInfo, err := os.Lstat(absPath + suffix)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("%w: %w", ErrSQLiteInvalid, err)
		}
		if sidecarInfo.Mode()&os.ModeSymlink != 0 || !sidecarInfo.Mode().IsRegular() {
			return fmt.Errorf("%w: non-regular SQLite %s sidecar", ErrSQLiteInvalid, suffix)
		}
	}
	return nil
}

func inspectSQLiteSidecars(absPath string) (bool, error) {
	if err := verifyNoSymlinkSidecars(absPath); err != nil {
		return false, err
	}
	walInfo, err := os.Lstat(absPath + "-wal")
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("%w: %w", ErrSQLiteInvalid, err)
	}
	if walInfo.Mode()&os.ModeSymlink != 0 || !walInfo.Mode().IsRegular() {
		return false, fmt.Errorf("%w: non-regular SQLite -wal sidecar", ErrSQLiteInvalid)
	}
	return walInfo.Size() > 0, nil
}

func verifySQLiteHeader(path string, expected os.FileInfo) error {
	f, err := openNoFollow(path)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrSQLiteInvalid, err)
	}
	defer f.Close()
	fInfo, err := f.Stat()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrSQLiteInvalid, err)
	}
	if !fInfo.Mode().IsRegular() || !os.SameFile(expected, fInfo) {
		return fmt.Errorf("%w: file changed or is not a regular file", ErrSQLiteInvalid)
	}
	var header [16]byte
	if _, err := io.ReadFull(f, header[:]); err != nil {
		return fmt.Errorf("%w: missing 16-byte SQLite header: %w", ErrSQLiteInvalid, err)
	}
	if !bytes.Equal(header[:], sqliteHeaderMagic) {
		return fmt.Errorf("%w: unrecognized file header", ErrSQLiteInvalid)
	}
	return nil
}

func wrapSQLiteErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if errors.Is(err, ErrSQLiteInvalid) {
		return err
	}
	return fmt.Errorf("%w: %w", ErrSQLiteInvalid, err)
}

func sqliteReadOnlyURI(absPath string, immutable bool) string {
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
	if immutable {
		q.Set("immutable", "1")
	}
	q.Set("_defensive", "1")
	q.Set("_dqs", "0")
	q.Add("_pragma", "query_only(1)")
	q.Add("_pragma", "trusted_schema(0)")
	q.Add("_pragma", "cell_size_check(1)")
	q.Add("_pragma", "mmap_size(0)")
	q.Add("_pragma", "busy_timeout(5000)")
	u.RawQuery = q.Encode()
	return u.String()
}
