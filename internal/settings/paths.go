package settings

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	// AppDataDirEnv overrides the default per-user application data directory.
	AppDataDirEnv = "OTEL_DESKTOP_APP_DATA_DIR"

	// SettingsDirName is the subdirectory inside the app-data folder that stores active-database and settings.json.
	SettingsDirName = "settings"

	// SettingsFileName is the filename for persistent viewer startup settings.
	SettingsFileName = "settings.json"
)

// DefaultAppDataDir returns the OS-specific private directory where the viewer
// stores managed session databases and settings.
func DefaultAppDataDir() (string, error) {
	if override := strings.TrimSpace(os.Getenv(AppDataDirEnv)); override != "" {
		if !filepath.IsAbs(override) || strings.ContainsAny(override, "?%") {
			return "", fmt.Errorf("invalid application data directory %q", override)
		}
		return filepath.Clean(override), nil
	}
	var dir string
	switch runtime.GOOS {
	case "darwin":
		root, err := os.UserConfigDir() // ~/Library/Application Support
		if err != nil {
			return "", err
		}
		dir = filepath.Join(root, "com.ctrlspice.otel-desktop-viewer")
	case "windows":
		root, err := os.UserCacheDir() // LocalAppData rather than roaming AppData
		if err != nil {
			return "", err
		}
		dir = filepath.Join(root, "OTel Desktop Viewer")
	default:
		root := os.Getenv("XDG_DATA_HOME")
		if !filepath.IsAbs(root) {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", err
			}
			root = filepath.Join(home, ".local", "share")
		}
		dir = filepath.Join(root, "otel-desktop-viewer")
	}
	if !filepath.IsAbs(dir) || strings.ContainsAny(dir, "?%") {
		return "", fmt.Errorf("invalid application data directory %q", dir)
	}
	return filepath.Clean(dir), nil
}

// FilePath returns the settings.json path inside the supplied app-data directory.
func FilePath(appDataDir string) string {
	return filepath.Join(appDataDir, SettingsDirName, SettingsFileName)
}

// DefaultFilePath returns the default per-user settings.json path.
func DefaultFilePath() (string, error) {
	dir, err := DefaultAppDataDir()
	if err != nil {
		return "", err
	}
	return FilePath(dir), nil
}

// EnsurePrivateDir creates dir if absent and verifies private permissions and ownership.
func EnsurePrivateDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return checkPrivateDir(dir)
}

func checkPrivateDir(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	// Protect the whole directory on Unix. Windows inherits the user's LocalAppData ACL.
	if !info.IsDir() || (runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0) {
		return fmt.Errorf("expected a private app data directory at %s", dir)
	}
	return checkDirectoryOwner(dir, info)
}
