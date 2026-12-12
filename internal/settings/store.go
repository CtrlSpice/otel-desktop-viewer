package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// MaxSettingsFileBytes bounds the size of settings.json on disk.
const MaxSettingsFileBytes = 64 * 1024

// ErrSettingsFile indicates a failure reading, verifying, or writing the settings file on disk.
var ErrSettingsFile = errors.New("settings file error")

// LoadFile reads and validates persisted settings from path.
// When the file does not exist yet, it returns empty FileValues with nil error.
func LoadFile(path string) (FileValues, error) {
	if strings.TrimSpace(path) == "" {
		return FileValues{}, fmt.Errorf("%w: settings file path cannot be empty", ErrSettingsFile)
	}
	dir := filepath.Dir(path)
	if _, err := os.Lstat(dir); errors.Is(err, os.ErrNotExist) {
		return FileValues{}, nil
	} else if err != nil {
		return FileValues{}, fmt.Errorf("%w: stat settings directory %s: %v", ErrSettingsFile, dir, err)
	}
	if err := checkPrivateDir(dir); err != nil {
		return FileValues{}, fmt.Errorf("%w: %v", ErrSettingsFile, err)
	}

	root, err := os.OpenRoot(dir)
	if errors.Is(err, os.ErrNotExist) {
		return FileValues{}, nil
	}
	if err != nil {
		return FileValues{}, fmt.Errorf("%w: open settings directory %s: %v", ErrSettingsFile, dir, err)
	}
	defer root.Close()

	base := filepath.Base(path)
	lstatInfo, err := root.Lstat(base)
	if errors.Is(err, os.ErrNotExist) {
		return FileValues{}, nil
	}
	if err != nil {
		return FileValues{}, fmt.Errorf("%w: stat settings file %s: %v", ErrSettingsFile, path, err)
	}
	if !lstatInfo.Mode().IsRegular() || lstatInfo.Size() > MaxSettingsFileBytes {
		return FileValues{}, fmt.Errorf("%w: settings file %s must be a regular file under %d bytes", ErrSettingsFile, path, MaxSettingsFileBytes)
	}

	f, err := root.Open(base)
	if errors.Is(err, os.ErrNotExist) {
		return FileValues{}, nil
	}
	if err != nil {
		return FileValues{}, fmt.Errorf("%w: open settings file %s: %v", ErrSettingsFile, path, err)
	}
	defer f.Close()

	fstatInfo, err := f.Stat()
	if err != nil {
		return FileValues{}, fmt.Errorf("%w: inspect settings file %s: %v", ErrSettingsFile, path, err)
	}
	if !os.SameFile(lstatInfo, fstatInfo) || !fstatInfo.Mode().IsRegular() || fstatInfo.Size() > MaxSettingsFileBytes {
		return FileValues{}, fmt.Errorf("%w: settings file %s must be a regular file under %d bytes", ErrSettingsFile, path, MaxSettingsFileBytes)
	}

	data, err := io.ReadAll(io.LimitReader(f, MaxSettingsFileBytes+1))
	if err != nil {
		return FileValues{}, fmt.Errorf("%w: read settings file %s: %v", ErrSettingsFile, path, err)
	}
	if len(data) > MaxSettingsFileBytes {
		return FileValues{}, fmt.Errorf("%w: settings file %s exceeds %d bytes", ErrSettingsFile, path, MaxSettingsFileBytes)
	}
	if !utf8.Valid(data) {
		return FileValues{}, fmt.Errorf("%w: settings file %s must be valid UTF-8", ErrSettingsFile, path)
	}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return FileValues{}, fmt.Errorf("%w: settings file %s must contain a JSON object", ErrSettingsFile, path)
	}

	var raw FileValues
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&raw); err != nil {
		return FileValues{}, fmt.Errorf("%w: decode settings file %s: %v", ErrSettingsFile, path, err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return FileValues{}, fmt.Errorf("%w: unexpected trailing data in settings file %s", ErrSettingsFile, path)
	}

	resolved, err := Resolve(raw, Overrides{})
	if err != nil {
		return FileValues{}, fmt.Errorf("%w: %v", ErrSettingsFile, err)
	}
	return resolved.Saved, nil
}

// SaveFile validates and atomically writes values to path with private file permissions.
func SaveFile(path string, values FileValues) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("%w: settings file path cannot be empty", ErrSettingsFile)
	}
	resolved, err := Resolve(values, Overrides{})
	if err != nil {
		return err
	}

	encoded, err := json.MarshalIndent(resolved.Saved, "", "  ")
	if err != nil {
		return fmt.Errorf("%w: encode settings: %v", ErrSettingsFile, err)
	}
	encoded = append(encoded, '\n')
	if len(encoded) > MaxSettingsFileBytes {
		return fmt.Errorf("%w: %w: settings file exceeds %d bytes", ErrSettingsFile, ErrInvalidSettings, MaxSettingsFileBytes)
	}

	dir := filepath.Dir(path)
	if err := EnsurePrivateDir(dir); err != nil {
		return fmt.Errorf("%w: %v", ErrSettingsFile, err)
	}

	tmp, err := os.CreateTemp(dir, ".settings-*.tmp")
	if err != nil {
		return fmt.Errorf("%w: %v", ErrSettingsFile, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("%w: %v", ErrSettingsFile, err)
	}
	if _, err := tmp.Write(encoded); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("%w: %v", ErrSettingsFile, err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("%w: %v", ErrSettingsFile, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("%w: %v", ErrSettingsFile, err)
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrSettingsFile, err)
	}
	defer root.Close()

	if err := root.Rename(filepath.Base(tmpName), filepath.Base(path)); err != nil {
		return fmt.Errorf("%w: %v", ErrSettingsFile, err)
	}
	syncDirBestEffort(dir)
	return nil
}

func syncDirBestEffort(dir string) {
	d, err := os.Open(dir)
	if err != nil {
		return
	}
	_ = d.Sync()
	_ = d.Close()
}
