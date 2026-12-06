//go:build windows

package core

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// createNoWindow stops Windows from allocating a console for the child.
// Without it, every per-turn CLI spawn from a GUI process flashes a
// black console window. HideWindow alone is not enough for console-
// subsystem children; CREATE_NO_WINDOW suppresses the console entirely.
const createNoWindow = 0x08000000

// hideConsole configures cmd so the child process never opens a visible
// console window. Must be called before cmd.Start/Run.
func hideConsole(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
	cmd.SysProcAttr.CreationFlags |= createNoWindow
}

// Node installs expose OpenCode through .cmd shims. Use the same quoting
// rules as the VS Code extension before handing the command to ConPTY.
func OpenCodeInteractiveProcess(binary string, args []string) (string, *syscall.SysProcAttr, error) {
	if !isBatchShim(binary) {
		return binary, nil, nil
	}
	values := append([]string{binary}, args...)
	for i, value := range values {
		if strings.ContainsAny(value, `"&|<>^%!`) || strings.ContainsFunc(value, func(r rune) bool { return r < 32 }) {
			return "", nil, fmt.Errorf("Windows batch launch cannot safely quote this path or model. Use a native .exe installation")
		}
		values[i] = `"` + value + `"`
	}
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	return filepath.Join(root, "System32", "cmd.exe"), &syscall.SysProcAttr{
		CmdLine: `cmd.exe /d /s /v:off /c "` + strings.Join(values, " ") + `"`,
	}, nil
}
