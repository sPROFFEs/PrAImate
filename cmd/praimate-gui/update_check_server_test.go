//go:build server

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sPROFFEs/PrAImate/internal/version"
)

func TestServerUpdateWaitsForRestartWithoutDownloadingAgain(t *testing.T) {
	t.Setenv("PRAIMATE_SERVER_SUPERVISED", "1")
	app := &App{headless: true, installedUpdate: "v9.9.9"}
	info, err := app.CheckUpdate()
	if err != nil || !info.RestartRequired || !info.CanRestart || info.HasUpdate ||
		info.Installed != "v9.9.9" || info.Current != version.Current || info.InstallPath == "" {
		t.Fatalf("update status = %+v, %v", info, err)
	}
	if err := app.PerformUpdate(); err == nil || !strings.Contains(err.Error(), "already installed") {
		t.Fatalf("second installation was not prevented: %v", err)
	}
}

func TestDetectsReplacedServiceExecutable(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "praimate-gui")
	running := filepath.Join(dir, "running-image")
	if err := os.WriteFile(path, []byte("first binary"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(path, running); err != nil {
		t.Fatal(err)
	}
	if executableWasReplaced(running, path) {
		t.Fatal("unchanged installation reported a pending restart")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("updated binary"), 0700); err != nil {
		t.Fatal(err)
	}
	if !executableWasReplaced(running, path) {
		t.Fatal("replacement on disk was missed")
	}
}
