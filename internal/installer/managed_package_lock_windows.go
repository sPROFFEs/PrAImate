package installer

import (
	"os"

	"golang.org/x/sys/windows"
)

const errPackageBusy = windows.ERROR_LOCK_VIOLATION

func tryPackageLock(f *os.File) error {
	return windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{})
}
