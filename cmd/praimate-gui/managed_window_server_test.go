//go:build server

package main

import (
	"context"
	"net/url"
	"path/filepath"
	"testing"
)

func TestManagedWindowRouteAllowsOnlySessionAndWorkspaceViews(t *testing.T) {
	workspace := url.QueryEscape(t.TempDir())
	for in, want := range map[string]string{
		"page=chats&chat=chat+%26+1":              "chat=chat+%26+1&page=chats",
		"terminal=terminal-1&page=code":           "page=code&terminal=terminal-1",
		"worker=worker-1&page=workers":            "page=workers&worker=worker-1",
		"workspace=" + workspace + "&chat=chat-1": "chat=chat-1&workspace=" + workspace,
	} {
		got, err := managedWindowRoute(in)
		if err != nil || got != want {
			t.Errorf("%s resolved to %q, %v, want %q", in, got, err, want)
		}
	}
	for _, in := range []string{
		"page=settings", "page=chats&chat=chat-1&token=secret", "page=code&terminal=",
		"page=chats&chat=chat-1&chat=chat-2", "workspace=relative", "page=chats&chat=%0A",
	} {
		if _, err := managedWindowRoute(in); err == nil {
			t.Errorf("accepted unexpected route %q", in)
		}
	}
}

func TestManagedWindowNeverOpensProfileWhenServiceIsUnavailable(t *testing.T) {
	t.Setenv(managedWindowRouteEnv, "page=chats&chat=chat-1")
	app := &App{dbPath: filepath.Join(t.TempDir(), "synthetic.db"), ctx: context.Background()}
	if !app.edition.connectManaged(app) {
		t.Fatal("detached managed window would take ownership of the profile")
	}
	info, err := app.ManagedServerConnection()
	if err == nil || info.Active {
		t.Fatalf("unavailable service accepted: %+v, %v", info, err)
	}
}
