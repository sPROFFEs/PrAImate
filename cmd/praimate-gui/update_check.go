package main

// Update check and perform update bindings over internal/updater.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/sPROFFEs/PrAImate/internal/updater"
	"github.com/sPROFFEs/PrAImate/internal/version"
)

// UpdateInfo is the check result for the GUI update notifications and Settings page.
type UpdateInfo struct {
	Current         string `json:"current"`
	Latest          string `json:"latest"`
	HasUpdate       bool   `json:"hasUpdate"`
	URL             string `json:"url"`
	Edition         string `json:"edition"`
	InstallPath     string `json:"installPath,omitempty"`
	Installed       string `json:"installed,omitempty"`
	RestartRequired bool   `json:"restartRequired,omitempty"`
	CanRestart      bool   `json:"canRestart,omitempty"`
}

// CheckUpdate distinguishes the live service from the executable on disk.
// A Server update must be activated by its supervisor or a manual restart.
func (a *App) CheckUpdate() (*UpdateInfo, error) {
	if !a.updateMu.TryLock() {
		return nil, fmt.Errorf("a PrAImate update is in progress")
	}
	defer a.updateMu.Unlock()
	info := a.localUpdateInfo()
	if info.RestartRequired {
		return &info, nil
	}
	rel, err := updater.FetchLatest()
	if err != nil {
		return nil, err
	}
	info.Latest, info.URL = rel.TagName, rel.HTMLURL
	info.HasUpdate = updater.IsNewer(rel.TagName, version.Current)
	return &info, nil
}

func (a *App) localUpdateInfo() UpdateInfo {
	exePath, _ := os.Executable()
	info := UpdateInfo{Current: version.Current, Edition: version.Edition, InstallPath: exePath}
	if version.Edition == "server" {
		info.Installed = a.installedUpdate
		info.RestartRequired = info.Installed != "" || (runtime.GOOS == "linux" && executableWasReplaced("/proc/self/exe", exePath))
		info.CanRestart = a.headless && os.Getenv("PRAIMATE_SERVER_SUPERVISED") == "1"
	}
	return info
}

func executableWasReplaced(runningPath, installedPath string) bool {
	running, err := os.Stat(runningPath)
	if err != nil {
		return false
	}
	installed, err := os.Stat(installedPath)
	return err == nil && !os.SameFile(running, installed)
}

// PerformUpdate downloads and applies the latest update, then restarts the application.
func (a *App) PerformUpdate() error {
	if !a.updateMu.TryLock() {
		return fmt.Errorf("a PrAImate update is in progress")
	}
	defer a.updateMu.Unlock()
	if a.localUpdateInfo().RestartRequired {
		return fmt.Errorf("an update is already installed; restart PrAImate Server to activate it")
	}
	if err := updater.CheckPermissions(); err != nil {
		return err
	}
	rel, err := updater.FetchLatest()
	if err != nil {
		return err
	}
	if !updater.IsNewer(rel.TagName, version.Current) {
		return fmt.Errorf("already up to date (version %s)", version.Current)
	}
	asset, err := updater.AssetForHost(rel)
	if err != nil {
		return err
	}
	if err := updater.Apply(asset, nil); err != nil {
		return err
	}
	// A server owns active jobs and the profile lease. Leave it running until
	// an explicit, graceful restart; spawning a second owner would fail and
	// stdin/environment database credentials cannot safely be replayed here.
	if version.Edition == "server" {
		a.installedUpdate = rel.TagName
		return nil
	}

	exePath, err := os.Executable()
	if err != nil {
		return nil
	}
	exePath, _ = filepath.EvalSymlinks(exePath)

	cmd := exec.Command(exePath, os.Args[1:]...)
	cmd.Dir, _ = os.Getwd()
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("restart application: %w", err)
	}

	go func() {
		time.Sleep(150 * time.Millisecond)
		os.Exit(0)
	}()

	return nil
}
