//go:build !windows

package installer

import (
	"os"

	"golang.org/x/sys/unix"
)

const errPackageBusy = unix.EWOULDBLOCK

func tryPackageLock(f *os.File) error {
	return unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
}
