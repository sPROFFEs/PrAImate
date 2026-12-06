package core

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

func TestOpenCodeInteractiveArgsKeepModelAndResume(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture uses a POSIX executable")
	}
	for _, test := range []struct {
		name, help string
		want       []string
	}{
		{"v1", "FLAGS\n  --model        Model", []string{"--model", "provider/model", "--continue"}},
		{"v2", "FLAGS\n  --standalone  Private runtime\nSUBCOMMANDS\n  mini          Start the minimal interactive interface", []string{"mini", "--standalone", "--model", "provider/model", "--continue"}},
		{"v2-root-model", "FLAGS\n  --model, -m   Model\n  --standalone  Private runtime\nSUBCOMMANDS\n  mini          Start the minimal interactive interface", []string{"--standalone", "--model", "provider/model", "--continue"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			bin := filepath.Join(root, "opencode")
			body := "#!/bin/sh\ncat <<'HELP'\n" + test.help + "\nHELP\n"
			if err := os.WriteFile(bin, []byte(body), 0700); err != nil {
				t.Fatal(err)
			}
			if got := OpenCodeInteractiveArgs(context.Background(), bin, root, []string{"--model", "provider/model", "--continue"}); !reflect.DeepEqual(got, test.want) {
				t.Errorf("launch args = %v, want %v", got, test.want)
			}
		})
	}
}

func TestInteractiveCLICommand(t *testing.T) {
	for _, cli := range []string{"claude", "openclaude", "codex", "opencode", "praimate-code", "praimate-cli", "copilot", "antigravity"} {
		t.Run(cli, func(t *testing.T) {
			binary := cli
			if cli == "antigravity" {
				binary = "agy"
			}
			name, args, err := InteractiveCLICommand(cli, "")
			if err != nil || name != binary || len(args) != 0 {
				t.Fatalf("default launch: %q %q %v", name, args, err)
			}
			model := "provider/model with spaces; literal-not-a-shell-command"
			name, args, err = InteractiveCLICommand(cli, model)
			flag := "--model"
			if cli == "codex" {
				flag = "-m"
			}
			if err != nil || name != binary || !reflect.DeepEqual(args, []string{flag, model}) {
				t.Fatalf("model not kept as one argv value: %q %q %v", name, args, err)
			}
		})
	}
	for _, cli := range []string{"", "sh", "powershell", "codex;echo injected"} {
		if _, _, err := InteractiveCLICommand(cli, ""); err == nil {
			t.Fatalf("accepted unknown CLI %q", cli)
		}
	}
	for _, model := range []string{"--help", "a\nb", "a\rb", "a\x00b"} {
		if _, _, err := InteractiveCLICommand("claude", model); err == nil {
			t.Fatalf("accepted invalid model %q", model)
		}
	}
}

func TestResolvePraimateCLIBinaryPrefersDesktopBundle(t *testing.T) {
	desktopDir := t.TempDir()
	managedDir := t.TempDir()
	name := "praimate-cli"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	for _, dir := range []string{desktopDir, managedDir} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("test"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	got, err := resolvePraimateCLIBinary(desktopDir, managedDir)
	if err != nil || got != filepath.Join(desktopDir, name) {
		t.Fatalf("with bundled CLI: got %q, %v", got, err)
	}
	if err := os.Remove(filepath.Join(desktopDir, name)); err != nil {
		t.Fatal(err)
	}
	got, err = resolvePraimateCLIBinary(desktopDir, managedDir)
	if err != nil || got != filepath.Join(managedDir, name) {
		t.Fatalf("without bundled CLI: got %q, %v", got, err)
	}
}
