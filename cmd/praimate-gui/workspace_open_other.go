//go:build !windows

package main

import (
	"os/exec"
	"runtime"
)

func openWorkspaceFile(path string) error {
	name := "xdg-open"
	if runtime.GOOS == "darwin" {
		name = "open"
	}
	return startPathOpener(exec.Command(name, path), path)
}
