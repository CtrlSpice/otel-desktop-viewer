//go:build !darwin && !linux && !windows

package settings

func queryHostMemoryBytes() (uint64, bool) {
	return 0, false
}
