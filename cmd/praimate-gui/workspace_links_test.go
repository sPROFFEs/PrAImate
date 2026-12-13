package main

import "testing"

func TestWorkspaceLinksOnlySendDocumentsToSystemAssociations(t *testing.T) {
	for _, file := range []string{"notes.MD", "main.go", "config.json", "report.pdf"} {
		if !workspaceDocument(file) {
			t.Errorf("document %q was rejected", file)
		}
	}
	for _, file := range []string{"program", "example.ps1", "shortcut.lnk", "program.desktop", "example.command"} {
		if workspaceDocument(file) {
			t.Errorf("non-document %q would invoke a system file association", file)
		}
	}
}
