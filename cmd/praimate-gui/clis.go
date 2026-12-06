package main

// CLIs tab bindings — detection + installation of the wrapped CLI
// agents: list the known CLIs with
// live detection status, surface the per-OS install methods from
// internal/installer, and run the chosen method with its output
// streamed to the frontend over "praimate:install" events.

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/sPROFFEs/PrAImate/internal/installer"
	"github.com/sPROFFEs/PrAImate/internal/launcher"
	"github.com/sPROFFEs/PrAImate/internal/studio"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// CLIBackend is one wrapped CLI with its detection status.
type CLIBackend struct {
	CanInstallFromFile bool   `json:"canInstallFromFile,omitempty"`
	CanRollback        bool   `json:"canRollback,omitempty"`
	SupportedVersion   string `json:"supportedVersion,omitempty"`
	Source             string `json:"source,omitempty"`
	ID                 string `json:"id"`
	Label              string `json:"label"`
	Binary             string `json:"binary"`
	Installed          bool   `json:"installed"`
	Version            string `json:"version,omitempty"`
	ProbeError         string `json:"probeError,omitempty"`
	InstallHint        string `json:"installHint,omitempty"`
}

// ListCLIBackends detects every known CLI (8s probe each, parallel via
// launcher.DetectAgents) and returns the status list for the CLIs tab.
func (a *App) ListCLIBackends() ([]CLIBackend, error) {
	refreshManagedPaths()
	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
	defer cancel()
	detected := launcher.DetectAgents(ctx)
	out := make([]CLIBackend, 0, len(detected))
	for _, ag := range detected {
		var source, supported string
		if ag.ID == launcher.AgentPraimateCode {
			supported = installer.SupportedPackageVersion(installer.ToolPraimateCode)
			if _, pkg, err := installer.CurrentManagedPackage(installer.ToolPraimateCode); err == nil && ag.Binary == installer.ActivePraimateCodePackage() {
				source = pkg.Source
			}
		}
		out = append(out, CLIBackend{
			SupportedVersion: supported, Source: source,
			CanInstallFromFile: supported != "" && installer.CanInstallLocalPackage(installer.ToolPraimateCode),
			CanRollback:        supported != "" && installer.CanRollbackManagedPackage(installer.ToolPraimateCode),
			ID:                 string(ag.ID),
			Label:              ag.Label,
			Binary:             ag.Binary,
			Installed:          ag.Available,
			Version:            ag.Version,
			ProbeError:         ag.ProbeError,
			InstallHint:        ag.InstallHint,
		})
	}
	return out, nil
}

// InstallMethod is one way to install/update a CLI on this OS.
type InstallMethod struct {
	ID             string   `json:"id"`
	Label          string   `json:"label"`
	Command        string   `json:"command"`
	Recommended    bool     `json:"recommended"`
	MissingPrereqs []string `json:"missingPrereqs,omitempty"`
}

// ListInstallMethods returns the runnable install methods for a CLI on
// the current OS, recommended first (installer.Methods ordering).
func (a *App) ListInstallMethods(cli string) ([]InstallMethod, error) {
	refreshManagedPaths()
	methods := installer.Methods(installer.AgentID(cli), installer.ActionInstall, installer.DetectOS())
	out := make([]InstallMethod, 0, len(methods))
	for _, m := range methods {
		out = append(out, InstallMethod{
			ID:             m.ID,
			Label:          m.Label,
			Command:        m.Command,
			Recommended:    m.Recommended,
			MissingPrereqs: installer.BlockingPrereqs(m, installer.RunOptions{InstallNode: true}),
		})
	}
	return out, nil
}

// installLogWriter streams installer output lines to the frontend.
type installLogWriter struct {
	ctx context.Context
	cli string
}

func (w installLogWriter) Write(p []byte) (int, error) {
	for _, line := range strings.Split(strings.TrimRight(string(p), "\n"), "\n") {
		appEvent(w.ctx, "praimate:install", map[string]string{"cli": w.cli, "line": line})
	}
	return len(p), nil
}

// InstallCLI runs the chosen install method, streaming output over
// "praimate:install". Returns when the method finishes; the frontend
// re-probes the CLI list afterwards.
func (a *App) InstallCLI(cli, methodID string) error {
	refreshManagedPaths()
	methods := installer.Methods(installer.AgentID(cli), installer.ActionInstall, installer.DetectOS())
	for _, m := range methods {
		if m.ID == methodID {
			w := installLogWriter{ctx: a.ctx, cli: cli}
			ctx, cancel := context.WithTimeout(a.ctx, 15*time.Minute)
			defer cancel()
			existingBinary := ""
			if m.ID == "npm" && m.ManagedPrefix == "" {
				if detected := launcher.DetectAgent(ctx, launcher.AgentID(cli)); detected.Available {
					existingBinary = detected.Binary
				}
			}
			err := installer.RunWithOptions(ctx, m, installer.RunOptions{InstallNode: true, ExistingBinary: existingBinary}, w, w)
			refreshManagedPaths()
			return err
		}
	}
	return errUnknownMethod(cli, methodID)
}

// refreshManagedPaths re-imports the managed install dirs into PATH so
// a tool/CLI installed seconds ago resolves without restarting the app
// (and is inherited by every CLI child the GUI spawns from now on).
// Covers both the PrAImate-managed prefixes AND the user-level dirs the
// just-finished installer might have written to (pnpm/bun/cargo/…).
var pathRefreshMu sync.Mutex

func refreshManagedPaths() {
	pathRefreshMu.Lock()
	defer pathRefreshMu.Unlock()

	installer.ImportPnpmPathIfPresent()
	installer.ImportManagedAgentsToPath()
	installer.ImportManagedToolsToPath()
	installer.ImportPraimateBinToPath()
	installer.ImportUserBinDirs()
	// Windows: pick up PATH dirs the just-finished installer wrote to
	// the registry (scoop shims, npm prefix, bun, …). No-op elsewhere.
	installer.ImportWindowsRegistryPath()
}

// RefreshPATH is the user-triggered version of refreshManagedPaths,
// exposed to the frontend so a "Re-scan" button on the CLIs tab can
// pick up tools the user installed in another terminal without
// restarting PrAImate.
func (a *App) RefreshPATH() {
	refreshManagedPaths()
}

func errUnknownMethod(cli, id string) error {
	return &installError{cli: cli, id: id}
}

type installError struct{ cli, id string }

func (e *installError) Error() string {
	return "no install method " + e.id + " for " + e.cli + " on this OS"
}

// --- managed tools -----------------------------------------------------------

// ManagedTool mirrors installer.Tool for the CLIs tab's tools section.
// praimate-code is excluded — it has its own dedicated row.
type ManagedTool struct {
	CanInstallFromFile bool   `json:"canInstallFromFile,omitempty"`
	CanRollback        bool   `json:"canRollback,omitempty"`
	MCPState           string `json:"mcpState,omitempty"`
	SupportedVersion   string `json:"supportedVersion,omitempty"`
	Source             string `json:"source,omitempty"`
	ID                 string `json:"id"`
	Label              string `json:"label"`
	Binary             string `json:"binary"`
	Installed          bool   `json:"installed"`
	Version            string `json:"version,omitempty"`
	InstallHint        string `json:"installHint,omitempty"`
	ProbeError         string `json:"probeError,omitempty"`
}

// ListManagedTools detects the PrAImate-managed helper tools.
func (a *App) ListManagedTools() ([]ManagedTool, error) {
	refreshManagedPaths()
	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
	defer cancel()
	tools := installer.DetectTools(ctx)
	out := make([]ManagedTool, 0, len(tools))
	for _, t := range tools {
		if t.ID == installer.ToolPraimateCode {
			continue
		}
		if t.ID == installer.ToolPraimateStudio {
			status, err := studio.NewManager(a.core).GetStatus(ctx)
			if err != nil {
				t.ProbeError = err.Error()
			} else {
				t.Available = status.State == studio.StateInstalled || status.State == studio.StateUpdateAvailable
				t.Binary = status.BinaryPath
				t.Version = status.Version
			}
		}
		var mcpState string
		if t.ID == installer.ToolREA || t.ID == installer.ToolScrapling {
			mcpState = "Not registered"
			if c, err := a.requireCore(); err == nil {
				if server, err := c.GetMCPServer(ctx, "praimate-"+string(t.ID)); err == nil {
					mcpState = "Disabled"
					if server.Enabled {
						mcpState = "Enabled"
					}
				}
			}
		}
		out = append(out, ManagedTool{
			SupportedVersion: installer.SupportedPackageVersion(t.ID), Source: t.Source, MCPState: mcpState,
			CanInstallFromFile: installer.CanInstallLocalPackage(t.ID), CanRollback: installer.CanRollbackManagedPackage(t.ID),
			ID: string(t.ID), Label: t.Label, Binary: t.Binary,
			Installed: t.Available, Version: t.Version, InstallHint: t.InstallHint, ProbeError: t.ProbeError,
		})
	}
	return out, nil
}

// ListToolInstallMethods returns the runnable install methods for a
// managed tool on this OS.
func (a *App) ListToolInstallMethods(tool string) ([]InstallMethod, error) {
	refreshManagedPaths()
	methods := installer.ToolMethods(installer.ToolID(tool), installer.ActionInstall, installer.DetectOS())
	out := make([]InstallMethod, 0, len(methods))
	for _, m := range methods {
		out = append(out, InstallMethod{
			ID: m.ID, Label: m.Label, Command: m.Command,
			Recommended: m.Recommended, MissingPrereqs: installer.BlockingPrereqs(m, installer.RunOptions{}),
		})
	}
	return out, nil
}

// InstallManagedTool runs the chosen method, streaming output over the
// same "praimate:install" channel the CLI installs use.
func (a *App) InstallManagedTool(tool, methodID string) error {
	refreshManagedPaths()
	methods := installer.ToolMethods(installer.ToolID(tool), installer.ActionInstall, installer.DetectOS())
	for _, m := range methods {
		if m.ID == methodID {
			if missing := installer.BlockingPrereqs(m, installer.RunOptions{}); len(missing) > 0 {
				return fmt.Errorf("%s requires %s on PATH", tool, strings.Join(missing, ", "))
			}
			w := installLogWriter{ctx: a.ctx, cli: tool}
			ctx, cancel := context.WithTimeout(a.ctx, 15*time.Minute)
			defer cancel()
			if tool == string(installer.ToolPraimateStudio) {
				_, err := studio.NewManager(a.core).Install(ctx)
				refreshManagedPaths()
				return err
			}
			if tool == string(installer.ToolREA) || tool == string(installer.ToolScrapling) {
				return a.runManagedPackageMCP(ctx, installer.ToolID(tool), w, func(opts installer.PackageOptions) error {
					return installer.RunWithOptions(ctx, m, installer.RunOptions{Package: opts}, w, w)
				})
			}
			err := installer.Run(ctx, m, w, w)
			refreshManagedPaths()
			return err
		}
	}
	return errUnknownMethod(tool, methodID)
}

func (a *App) PickToolPackage() (string, error) {
	return wruntime.OpenFileDialog(a.ctx, wruntime.OpenDialogOptions{Title: "Select a verified PrAImate tool package"})
}

func (a *App) InstallLocalToolPackage(tool string, path string) error {
	if path == "" {
		return fmt.Errorf("select a package file")
	}
	return a.manageToolPackage(installer.ToolID(tool), path, false)
}

func (a *App) RollbackToolPackage(tool string) error {
	return a.manageToolPackage(installer.ToolID(tool), "", true)
}

func (a *App) manageToolPackage(id installer.ToolID, path string, rollback bool) error {
	ctx, cancel := context.WithTimeout(a.ctx, 15*time.Minute)
	defer cancel()
	w := installLogWriter{ctx: a.ctx, cli: string(id)}
	apply := func(opts installer.PackageOptions) error {
		if rollback {
			return installer.RollbackManagedPackage(ctx, id, opts.Verify)
		}
		opts.FromFile = path
		return installer.InstallManagedPackage(ctx, id, opts, w)
	}
	if id == installer.ToolREA || id == installer.ToolScrapling {
		return a.runManagedPackageMCP(ctx, id, w, apply)
	}
	return apply(installer.PackageOptions{})
}

func (a *App) runManagedPackageMCP(ctx context.Context, id installer.ToolID, w installLogWriter, apply func(installer.PackageOptions) error) error {
	c, err := a.requireCore()
	if err != nil {
		return err
	}
	err = apply(installer.PackageOptions{Verify: func(ctx context.Context, dir string) error {
		return c.CheckManagedMCPCandidate(ctx, id, dir)
	}})
	if err != nil {
		return err
	}
	if id == installer.ToolREA {
		err = c.RegisterManagedREA(ctx)
	} else {
		err = c.RegisterManagedScrapling(ctx)
	}
	if err != nil {
		return fmt.Errorf("%s installed, but MCP registration failed: %w", id, err)
	}
	fmt.Fprintf(w, "✓ %s MCP connection verified and registered\n", id)
	return nil
}
