package installer

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"runtime"
)

const ToolScrapling ToolID = "scrapling"

func scraplingLauncherPath(dir string) string {
	return filepath.Join(dir, "praimate-mcp.py")
}

func scraplingPython(dir string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(dir, "venv", "Scripts", "python.exe")
	}
	return filepath.Join(dir, "venv", "bin", "python")
}

func prepareScraplingRuntime(ctx context.Context, dir, python string, output io.Writer) (string, error) {
	launcher := scraplingLauncherPath(dir)
	if !fileExists(launcher) {
		return "", fmt.Errorf("Scrapling package is missing its MCP launcher")
	}
	// The venv is created at its permanent path, then installed without a network index.
	if err := runToolCommand(ctx, output, output, dir, nil, python, "-I", "-m", "venv", "--without-pip", "--copies", filepath.Join(dir, "venv")); err != nil {
		return "", fmt.Errorf("create Scrapling virtual environment: %w", err)
	}
	venv := scraplingPython(dir)
	if err := runToolCommand(ctx, output, output, dir, nil, python,
		"-I", "-m", "pip", "--isolated", "--disable-pip-version-check", "--python", venv,
		"install", "--no-index", "--only-binary=:all:", "--require-hashes",
		"--find-links", filepath.Join(dir, "wheels"), "-r", filepath.Join(dir, "requirements.lock")); err != nil {
		return "", fmt.Errorf("install Scrapling from the package wheelhouse: %w", err)
	}
	if err := runToolCommand(ctx, output, output, dir, nil, venv, "-I", launcher, "--check"); err != nil {
		return "", fmt.Errorf("check Scrapling and its bundled Chromium: %w", err)
	}
	return venv, nil
}

func ScraplingMCPCommand() (string, []string, error) {
	dir, _, err := CurrentManagedPackage(ToolScrapling)
	if err != nil {
		return "", nil, fmt.Errorf("resolve managed Scrapling: %w", err)
	}
	return PackagedMCPCommand(ToolScrapling, dir)
}

// PackagedMCPCommand also accepts a candidate generation for pre-promotion probes.
func PackagedMCPCommand(id ToolID, dir string) (string, []string, error) {
	switch id {
	case ToolScrapling:
		python, launcher := scraplingPython(dir), scraplingLauncherPath(dir)
		if fileExists(python) && fileExists(launcher) {
			return python, []string{"-I", launcher}, nil
		}
	case ToolREA:
		manifest, err := readManagedManifest(id)
		if err != nil {
			return "", nil, err
		}
		asset, err := selectManagedAsset(manifest, "")
		if err != nil {
			return "", nil, err
		}
		node := filepath.Join(dir, filepath.FromSlash(asset.Entry))
		launcher := filepath.Join(dir, "praimate-mcp.mjs")
		if fileExists(launcher) && fileExists(node) && fileExists(reaCLI(dir)) {
			return node, []string{launcher}, nil
		}
	}
	return "", nil, fmt.Errorf("%s package is missing its MCP runtime or launcher", id)
}

func IsManagedMCPCommand(id ToolID, args []string) bool {
	switch id {
	case ToolScrapling:
		return len(args) == 2 && args[0] == "-I" && filepath.Base(args[1]) == "praimate-mcp.py" && insideManagedPackage(id, args[1])
	case ToolREA:
		if len(args) != 1 || filepath.Base(args[0]) != "praimate-mcp.mjs" {
			return false
		}
		dir, err := reaDirectory()
		return (err == nil && args[0] == filepath.Join(dir, "praimate-mcp.mjs")) || insideManagedPackage(id, args[0])
	}
	return false
}

func detectPackagedMCP(ctx context.Context, tool *Tool, dir string, pkg InstalledPackage) {
	entry, args, err := PackagedMCPCommand(tool.ID, dir)
	if err == nil {
		if tool.ID == ToolREA {
			args = []string{reaCLI(dir)}
		}
		tool.Version, err = probeToolVersion(ctx, entry, args...)
	}
	if err != nil {
		tool.ProbeError = err.Error()
		return
	}
	tool.Available, tool.Binary, tool.Source = true, entry, pkg.Source
}
