package settings

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
)

// StorageID returns an opaque lowercase SHA-256 hex digest identifying the
// active storage target (either managed directory mode or a single --db file)
// without exposing raw local filesystem paths over HTTP.
func StorageID(managedDir, dbPath string) (string, error) {
	var scope, target string
	if trimmedDB := strings.TrimSpace(dbPath); trimmedDB != "" {
		scope = "db"
		target = trimmedDB
	} else {
		scope = "managed"
		target = strings.TrimSpace(managedDir)
		if target == "" {
			var err error
			target, err = DefaultAppDataDir()
			if err != nil {
				return "", err
			}
		}
	}
	canon, err := canonicalStoragePath(target)
	if err != nil {
		return "", fmt.Errorf("resolve %s storage path %q: %w", scope, target, err)
	}
	sum := sha256.Sum256([]byte(scope + ":" + canon))
	return hex.EncodeToString(sum[:]), nil
}

func canonicalStoragePath(p string) (string, error) {
	abs, err := filepath.Abs(strings.TrimSpace(p))
	if err != nil {
		return "", err
	}
	abs = filepath.Clean(abs)
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = filepath.Clean(resolved)
	} else {
		// Walk upward until an existing ancestor resolves symlinks (e.g. /var -> /private/var on macOS).
		cur := abs
		var missing []string
		for {
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			missing = append(missing, filepath.Base(cur))
			cur = parent
			if resolved, rerr := filepath.EvalSymlinks(cur); rerr == nil {
				joined := resolved
				for i := len(missing) - 1; i >= 0; i-- {
					joined = filepath.Join(joined, missing[i])
				}
				abs = filepath.Clean(joined)
				break
			}
		}
	}
	if runtime.GOOS == "windows" {
		abs = strings.ToLower(abs)
	}
	return abs, nil
}
