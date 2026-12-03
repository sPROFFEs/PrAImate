package installer

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestManagedREAUsesStableVersionAndKeepsWorkingInstallOnFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("npm fixture uses POSIX shell commands")
	}
	t.Setenv("PRAIMATE_HOME", t.TempDir())
	bin := t.TempDir()
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	for name, body := range map[string]string{
		"node": "cat \"$1\"",
		"npm": `case "$1" in
  view)
    printf '{"version":"%s"}\n' "$FIXTURE_REA_LATEST"
    ;;
  install)
    for arg in "$@"; do case "$arg" in
      rea-agents@latest) latest=yes ;;
      --ignore-scripts) ignore_scripts=yes ;;
    esac; done
    [ "$latest" = yes ] && [ "$ignore_scripts" = yes ] || exit 1
    version="$FIXTURE_REA_LATEST"
    mkdir -p node_modules/rea-agents/scripts
    printf '{"name":"rea-agents","version":"%s"}\n' "$version" > node_modules/rea-agents/package.json
    printf '%s\n' "${FIXTURE_REA_PROBE_VERSION:-$version}" > node_modules/rea-agents/scripts/rea.mjs
    ;;
  *) exit 1 ;;
esac`,
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\nset -eu\n"+body+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	t.Setenv("FIXTURE_REA_LATEST", "8.42.0")
	if err := installREA(ctx, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	dir, err := reaDirectory()
	if err != nil {
		t.Fatal(err)
	}
	assertInstalled := func(want string) {
		t.Helper()
		raw, err := os.ReadFile(reaCLI(dir))
		if err != nil || strings.TrimSpace(string(raw)) != want || !fileExists(filepath.Join(dir, "praimate-mcp.mjs")) {
			t.Fatalf("installed REA = %q, %v, want %s and a launcher", raw, err, want)
		}
	}
	assertInstalled("8.42.0")
	t.Setenv("FIXTURE_REA_LATEST", "8.43.0-beta.1")
	if err := installREA(ctx, io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "stable rea-agents package") {
		t.Fatalf("prerelease tag accepted: %v", err)
	}
	assertInstalled("8.42.0")
	t.Setenv("FIXTURE_REA_LATEST", "8.43.0")
	t.Setenv("FIXTURE_REA_PROBE_VERSION", "8.41.0")
	if err := installREA(ctx, io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "expected 8.43.0") {
		t.Fatalf("unverified candidate accepted: %v", err)
	}
	assertInstalled("8.42.0")
	t.Setenv("FIXTURE_REA_PROBE_VERSION", "")
	if err := installREA(ctx, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	assertInstalled("8.43.0")
}
