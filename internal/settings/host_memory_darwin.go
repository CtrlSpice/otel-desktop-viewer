//go:build darwin

package settings

import "golang.org/x/sys/unix"

func queryHostMemoryBytes() (uint64, bool) {
	total, err := unix.SysctlUint64("hw.memsize")
	if err != nil || total == 0 {
		return 0, false
	}
	return total, true
}
