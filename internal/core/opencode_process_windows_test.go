//go:build windows

package core

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenCodeWindowsShimReceivesEnvironment(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "folder with spaces")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	shim := filepath.Join(dir, "opencode.cmd")
	if err := os.WriteFile(shim, []byte("@echo off\r\nif not \"%~1\"==\"run\" exit /b 2\r\necho %PRAIMATE_FIXTURE_KEY%\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cmd, err := openCodeProcessCommand(context.Background(), shim, []string{"run", "--model", "foo/bar#fast"})
	if err != nil {
		t.Fatal(err)
	}
	cmd.Env = mergeEnv(cmd.Environ(), map[string]string{"PRAIMATE_FIXTURE_KEY": "fixture-key"})
	raw, err := cmd.Output()
	if err != nil || strings.TrimSpace(string(raw)) != "fixture-key" {
		t.Fatalf("Windows shim did not start or inherit the launch environment: %v", err)
	}
}
