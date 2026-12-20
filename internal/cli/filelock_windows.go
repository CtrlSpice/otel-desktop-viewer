//go:build windows

package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"time"
	"unsafe"
)

var (
	kernel32DLL      = syscall.NewLazyDLL("kernel32.dll")
	procLockFileEx   = kernel32DLL.NewProc("LockFileEx")
	procUnlockFileEx = kernel32DLL.NewProc("UnlockFileEx")
)

const (
	lockfileExclusiveLock   = 0x00000002
	lockfileFailImmediately = 0x00000001
	errLockViolation        = syscall.Errno(33)
)

func acquireFileLock(ctx context.Context, lockPath string) (func(), error) {
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open autostart lock %s: %w", lockPath, err)
	}
	var overlapped syscall.Overlapped
	for {
		r1, _, callErr := procLockFileEx.Call(
			f.Fd(),
			uintptr(lockfileExclusiveLock|lockfileFailImmediately),
			0,
			1,
			0,
			uintptr(unsafe.Pointer(&overlapped)),
		)
		if r1 != 0 {
			return func() {
				_, _, _ = procUnlockFileEx.Call(
					f.Fd(),
					0,
					1,
					0,
					uintptr(unsafe.Pointer(&overlapped)),
				)
				_ = f.Close()
			}, nil
		}
		if callErr != errLockViolation {
			_ = f.Close()
			return nil, fmt.Errorf("lock %s: %w", lockPath, callErr)
		}
		select {
		case <-ctx.Done():
			_ = f.Close()
			return nil, ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
	}
}

func setDetachedProcessAttrs(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
}
