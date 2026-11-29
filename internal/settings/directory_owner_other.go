//go:build windows

package settings

import "io/fs"

func checkDirectoryOwner(string, fs.FileInfo) error { return nil }
