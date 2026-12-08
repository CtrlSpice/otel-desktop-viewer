//go:build linux

package settings

import (
	"math"

	"golang.org/x/sys/unix"
)

func queryHostMemoryBytes() (uint64, bool) {
	var info unix.Sysinfo_t
	if err := unix.Sysinfo(&info); err != nil || info.Totalram == 0 || info.Unit == 0 {
		return 0, false
	}
	total := uint64(info.Totalram)
	unit := uint64(info.Unit)
	if total > math.MaxUint64/unit {
		return 0, false
	}
	return total * unit, true
}
