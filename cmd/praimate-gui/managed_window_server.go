//go:build server

package main

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/sPROFFEs/PrAImate/internal/serverboot"
)

const managedWindowRouteEnv = "PRAIMATE_MANAGED_WINDOW_ROUTE"

// These routes are local UI state. The profile's normal managed transport
// continues to authorize every request in the new window.
func managedWindowRoute(raw string) (string, error) {
	if len(raw) > 8192 {
		return "", errors.New("Server window route is too long")
	}
	query, err := url.ParseQuery(raw)
	if err != nil {
		return "", errors.New("Invalid Server window route")
	}
	for _, values := range query {
		if len(values) != 1 || strings.ContainsAny(values[0], "\r\n\x00") {
			return "", errors.New("Invalid Server window route")
		}
	}
	if folder := query.Get("workspace"); folder != "" && filepath.IsAbs(folder) {
		if len(query) == 1 || len(query) == 2 && query.Has("chat") {
			return query.Encode(), nil
		}
	}
	key := map[string]string{"chats": "chat", "code": "terminal", "workers": "worker"}[query.Get("page")]
	if key == "" || len(query) != 2 || strings.TrimSpace(query.Get(key)) == "" {
		return "", errors.New("Invalid Server window route")
	}
	return query.Encode(), nil
}

func (a *App) OpenManagedWindow(route string) error {
	if a.headless || !a.edition.isClient() {
		return errors.New("Open a Server window from the local desktop app")
	}
	route, err := managedWindowRoute(route)
	if err != nil {
		return err
	}
	if _, err := serverboot.LoadSession(a.dbPath); err != nil {
		return errors.New("Background Server is unavailable")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), managedWindowRouteEnv+"="+route, "PRAIMATE_DB="+a.dbPath)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("open Server window: %w", err)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
