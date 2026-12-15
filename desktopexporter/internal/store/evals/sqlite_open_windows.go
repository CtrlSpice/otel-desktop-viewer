//go:build windows

package evals

import "os"

func openNoFollow(path string) (*os.File, error) {
	return os.Open(path)
}
