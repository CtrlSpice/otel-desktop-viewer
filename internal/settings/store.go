package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"unicode/utf8"
)

// MaxSettingsFileBytes bounds the size of settings.json on disk.
const MaxSettingsFileBytes = 64 * 1024

// LoadFile reads and validates persisted settings from path.
// When the file does not exist yet, it returns empty FileValues with nil error.
func LoadFile(path string) (FileValues, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return FileValues{}, nil
	}
	if err != nil {
		return FileValues{}, fmt.Errorf("stat settings file %s: %w", path, err)
	}
	if !info.Mode().IsRegular() || info.Size() > MaxSettingsFileBytes {
		return FileValues{}, fmt.Errorf("%w: settings file %s must be a regular file under %d bytes", ErrInvalidSettings, path, MaxSettingsFileBytes)
	}

	dir := filepath.Dir(path)
	f, err := os.OpenInRoot(dir, filepath.Base(path))
	if err != nil {
		return FileValues{}, fmt.Errorf("open settings file %s: %w", path, err)
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, MaxSettingsFileBytes+1))
	if err != nil {
		return FileValues{}, fmt.Errorf("read settings file %s: %w", path, err)
	}
	if len(data) > MaxSettingsFileBytes {
		return FileValues{}, fmt.Errorf("%w: settings file %s exceeds %d bytes", ErrInvalidSettings, path, MaxSettingsFileBytes)
	}
	if !utf8.Valid(data) {
		return FileValues{}, fmt.Errorf("%w: settings file %s must be valid UTF-8", ErrInvalidSettings, path)
	}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return FileValues{}, fmt.Errorf("%w: settings file %s must contain a JSON object", ErrInvalidSettings, path)
	}

	var raw FileValues
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&raw); err != nil {
		return FileValues{}, fmt.Errorf("%w: decode settings file %s: %v", ErrInvalidSettings, path, err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return FileValues{}, fmt.Errorf("%w: unexpected trailing data in settings file %s", ErrInvalidSettings, path)
	}

	resolved, err := Resolve(raw, Overrides{})
	if err != nil {
		return FileValues{}, err
	}
	return resolved.Saved, nil
}

// SaveFile validates and atomically writes values to path with private file permissions.
func SaveFile(path string, values FileValues) error {
	resolved, err := Resolve(values, Overrides{})
	if err != nil {
		return err
	}

	dir := filepath.Dir(path)
	if err := EnsurePrivateDir(dir); err != nil {
		return err
	}

	encoded, err := json.MarshalIndent(resolved.Saved, "", "  ")
	if err != nil {
		return fmt.Errorf("encode settings: %w", err)
	}
	encoded = append(encoded, '\n')

	tmp, err := os.CreateTemp(dir, ".settings-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(encoded); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()

	if err := root.Rename(filepath.Base(tmpName), filepath.Base(path)); err != nil {
		return err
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
