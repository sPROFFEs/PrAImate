package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/sPROFFEs/PrAImate/internal/workspacelink"
)

func (a *App) OpenWorkspaceLink(link workspacelink.Request) error {
	if a.detachedClient != nil {
		return a.detachedClient.rpc("workspace.open-link", link, nil)
	}
	var root string
	switch link.Kind {
	case "chat":
		c, err := a.requireCore()
		if err != nil {
			return err
		}
		chat, err := c.GetChat(a.ctx, link.ID)
		if err != nil {
			return err
		}
		root = chat.WorkspacePath
	case "workers":
		run, err := a.WorkerRunSnapshot(link.ID)
		if err != nil {
			return err
		}
		root = workspacelink.WorkerRoot(run, link)
	default:
		return errors.New("unknown workspace link context")
	}

	destination, err := workspacelink.Resolve(root, link.Target)
	if err != nil {
		return err
	}
	if destination.Directory {
		return openPathInFileManager(destination.Path)
	}
	info, err := os.Stat(destination.Path)
	if err != nil {
		return err
	}
	if !workspaceDocument(destination.Path) || info.Mode().Perm()&0111 != 0 {
		return openPathInFileManager(filepath.Dir(destination.Path))
	}
	return openWorkspaceFile(destination.Path)
}

// Only send common data and source types to the system's file associations.
// Other types are discoverable in their folder without invoking a launcher.
func workspaceDocument(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".txt", ".log", ".md", ".markdown", ".rst", ".adoc", ".pdf",
		".png", ".jpg", ".jpeg", ".gif", ".webp", ".csv", ".tsv",
		".json", ".yaml", ".yml", ".toml", ".ini", ".cfg",
		".go", ".rs", ".c", ".h", ".cc", ".cpp", ".hpp",
		".java", ".kt", ".swift", ".cs", ".tsx", ".jsx", ".svelte", ".vue", ".css":
		return true
	default:
		return false
	}
}
