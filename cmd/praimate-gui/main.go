// praimate-gui is the Wails desktop shell around internal/core. It is
// a separate Go module from the root so `go build ./...` at the repo
// root never needs webkit2gtk headers; build this binary with:
//
//	cd cmd/praimate-gui
//	(cd frontend && pnpm install && pnpm build)
//	go build -tags desktop,production,webkit2_41 -o praimate-gui .
//
// On Windows the webkit2_41 tag is ignored; on Linux it selects
// webkit2gtk-4.1 (modern distros no longer ship 4.0). macOS builds natively.
package main

import (
	"bytes"
	"context"
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"

	"github.com/sPROFFEs/PrAImate/internal/installer"
)

//go:embed all:frontend/dist
var assets embed.FS

// appIcon is the window/taskbar icon. On Linux Wails sets it at
// runtime via linux.Options.Icon; on Windows the icon comes from the
// exe's embedded resources (rsrc_windows_*.syso, generated with
// go-winres from this same PNG — see build.sh).
//
//go:embed frontend/src/assets/monke-icon.png
var appIcon []byte

func main() {
	if handled, code := editionCommand(os.Args[1:]); handled {
		os.Exit(code)
	}
	if !supportedDesktopOS(runtime.GOOS) {
		fmt.Fprintln(os.Stderr, "PrAImate supports Linux, Windows and macOS")
		os.Exit(1)
	}

	// Hidden mode: when claude spawns this same binary as the MCP
	// approval shim (`praimate-gui --mcp-approve <url> --mcp-token <tok>`),
	// run the stdio server and exit WITHOUT touching Wails — no window,
	// no webview, just stdin/stdout JSON-RPC.
	if len(os.Args) >= 3 && (os.Args[1] == "--mcp-approve" || os.Args[1] == "-mcp-approve") {
		endpoint := os.Args[2]
		token := ""
		for i := 3; i+1 < len(os.Args); i++ {
			if os.Args[i] == "--mcp-token" || os.Args[i] == "-mcp-token" {
				token = os.Args[i+1]
			}
		}
		os.Exit(runApprovalShim(os.Stdin, os.Stdout, endpoint, token))
	}

	// Hidden mode: when a CLI spawns this same binary as the MCP
	// skills provider (`praimate-gui --mcp-skills <url> --mcp-token <tok>`),
	// run the stdio server and exit WITHOUT touching Wails.
	if len(os.Args) >= 3 && (os.Args[1] == "--mcp-skills" || os.Args[1] == "-mcp-skills") {
		endpoint := os.Args[2]
		token := ""
		for i := 3; i+1 < len(os.Args); i++ {
			if os.Args[i] == "--mcp-token" || os.Args[i] == "-mcp-token" {
				token = os.Args[i+1]
			}
		}
		os.Exit(runSkillsShim(os.Stdin, os.Stdout, endpoint, token))
	}
	// WebKitGTK's DMABUF renderer fails to initialize on systems without direct
	// DRI2/3 hardware acceleration (e.g. VMs, Nvidia on Wayland, software rasterizers),
	// producing an empty/black window. Disable DMABUF renderer on Linux for reliable rendering.
	// Note: Do NOT set WEBKIT_DISABLE_COMPOSITING_MODE=1 as Wayland requires compositing.
	if runtime.GOOS == "linux" {
		if os.Getenv("WEBKIT_DISABLE_DMABUF_RENDERER") == "" {
			_ = os.Setenv("WEBKIT_DISABLE_DMABUF_RENDERER", "1")
		}
	}

	// PATH hydration — when launched from a desktop shortcut / dock /
	// Start menu, the process PATH is the desktop session's, not the
	// user's shell. Eagerly prepend every known PrAImate-managed and
	// user-level CLI install dir so exec.LookPath finds bun, pnpm,
	// cargo, deno, claude, etc., without a shell relog.
	installer.ImportPnpmPathIfPresent()
	installer.ImportManagedAgentsToPath()
	installer.ImportManagedToolsToPath()
	installer.ImportPraimateBinToPath()
	installer.ImportUserBinDirs()

	if runtime.GOOS == "linux" && len(appIcon) > 0 {
		ensureLinuxDesktopIcon()
	}

	// Studio mode: `praimate-gui --editor <folder> --editor-chat <id>`
	// opens the document-studio window instead of the main app (Wails
	// v2 has one window per process — see editor_window.go).
	title := "PrAImate"
	if len(os.Args) >= 2 && (os.Args[1] == "--detached-window" || os.Args[1] == "-detached-window") {
		detachedProcessMode = detachedModeFromEnvironment()
		if !detachedProcessMode.active {
			fmt.Fprintln(os.Stderr, "invalid detached-window environment")
			os.Exit(2)
		}
		title = "PrAImate — " + detachedProcessMode.title
	}
	if len(os.Args) >= 3 && (os.Args[1] == "--editor" || os.Args[1] == "-editor") {
		editorFolder = os.Args[2]
		for i := 3; i+1 < len(os.Args); i++ {
			if os.Args[i] == "--editor-chat" || os.Args[i] == "-editor-chat" {
				editorChatID = os.Args[i+1]
			}
		}
		title = "PrAImate Studio — " + editorFolder
	}

	windowIcon := appIcon
	if runtime.GOOS == "linux" {
		windowIcon = desktopWindowIcon(appIcon)
	}
	app := NewApp()
	if runtime.GOOS == "linux" {
		runtime.LockOSThread()
	}
	prepareDesktopIdentity()
	prepareVoiceEnvironment()

	window := &options.App{
		Title:     title,
		Width:     1280,
		Height:    820,
		MinWidth:  760,
		MinHeight: 540,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 16, G: 18, B: 24, A: 255},
		OnStartup: func(ctx context.Context) {
			setDesktopIcon(appIcon)
			prepareVoiceCapture()
			app.startup(ctx)
		},
		OnDomReady:    func(context.Context) { prepareVoiceCapture() },
		OnShutdown:    app.shutdown,
		OnBeforeClose: app.beforeClose,
		Bind: []interface{}{
			app,
		},
		Linux: &linux.Options{
			ProgramName: "praimate",
			Icon:        windowIcon,
		},
	}
	if runtime.GOOS == "linux" {
		// In Wails GTK, zero sets a maximum from the monitor at startup.
		// Keep the window resizable after a VM display grows or the window
		// moves to a larger monitor. Stay within X11’s signed coordinate range.
		window.MaxWidth, window.MaxHeight = 32767, 32767
	}
	if err := wails.Run(window); err != nil {
		panic(err)
	}
}

func supportedDesktopOS(goos string) bool {
	return goos == "linux" || goos == "windows" || goos == "darwin"
}

func ensureLinuxDesktopIcon() {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return
	}
	dataHome := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(dataHome) {
		dataHome = filepath.Join(home, ".local", "share")
	}
	iconDirs := []string{
		filepath.Join(dataHome, "icons", "hicolor", "512x512", "apps"),
		filepath.Join(dataHome, "pixmaps"),
		filepath.Join(dataHome, "icons"),
	}
	for _, dir := range iconDirs {
		_ = os.MkdirAll(dir, 0755)
		target := filepath.Join(dir, "praimate.png")
		if existing, err := os.ReadFile(target); err != nil || !bytes.Equal(existing, appIcon) {
			_ = os.WriteFile(target, appIcon, 0644)
		}
	}
}
