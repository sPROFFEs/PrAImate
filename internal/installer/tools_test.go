package installer

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/sPROFFEs/PrAImate/internal/version"
)

func TestToolCatalog_GraphifyShape(t *testing.T) {
	for _, o := range []OS{OSMacOS, OSLinux, OSWSL, OSWindows} {
		for _, act := range []Action{ActionInstall, ActionUpdate} {
			got := allToolMethods(ToolGraphify, act, o)
			// Two methods now: the bundled standalone download
			// (recommended) and the pinned uv install.
			var uv *Method
			for i := range got {
				if got[i].ID == "uv" {
					uv = &got[i]
				}
			}
			if uv == nil {
				t.Fatalf("graphify %s/%s: no uv method in %d methods", o, act, len(got))
			}
			if uv.ManagedPrefix != "graphify" {
				t.Errorf("graphify %s/%s: ManagedPrefix=%q", o, act, uv.ManagedPrefix)
			}
			if !strings.Contains(uv.ManagedPrefixPkg, "graphifyy[openai]==") {
				t.Errorf("graphify %s/%s: pkg not pinned with openai extra: %q", o, act, uv.ManagedPrefixPkg)
			}
			if !strings.Contains(uv.Command, "--index-url=https://pypi.org/simple/") {
				t.Errorf("graphify %s/%s: missing --index-url in command %q", o, act, uv.Command)
			}
			if strings.Contains(uv.Command, " -g ") {
				t.Errorf("graphify %s/%s: should not use -g, got %q", o, act, uv.Command)
			}
		}
	}
}

// On a platform where the bundled asset ships, the recommended graphify
// method downloads our prebuilt standalone from the release.
func TestToolCatalog_GraphifyBundledMethod(t *testing.T) {
	if !graphifyAssetShipped() {
		t.Skip("no bundled graphify asset for this host platform")
	}
	got := allToolMethods(ToolGraphify, ActionInstall, DetectOS())
	var bundled *Method
	for i := range got {
		if strings.Contains(got[i].Command, "praimate-graphify") {
			bundled = &got[i]
		}
	}
	if bundled == nil {
		t.Fatal("no bundled download method on a platform that ships the asset")
	}
	if !bundled.Recommended {
		t.Error("bundled method should be recommended")
	}
	// Both release discovery and asset downloads use the canonical GitHub
	// repository configured by the version package.
	if !strings.Contains(bundled.Command, version.RepoURL) ||
		!strings.Contains(bundled.Command, "releases/download/") {
		t.Errorf("bundled command not a release download: %q", bundled.Command)
	}
}

func TestToolCatalog_GstackShape(t *testing.T) {
	methods := ToolMethods(ToolGstack, ActionInstall, DetectOS())
	if len(methods) != 1 || methods[0].ID != "package" || methods[0].ManagedPrefix != "gstack" {
		t.Fatalf("expected the verified gstack package method, got %+v", methods)
	}
	for _, tool := range []string{"bash", "bun"} {
		if !containsString(methods[0].Prereqs, tool) {
			t.Errorf("missing gstack prerequisite %s", tool)
		}
	}
	if len(allToolMethods(ToolID("scrapegraph"), ActionInstall, OSLinux)) > 0 {
		t.Fatal("ScrapeGraph is still offered for installation")
	}
}

func TestManagedToolPrefix_PathShape(t *testing.T) {
	prefix, err := ManagedToolPrefix("graphify")
	if err != nil {
		t.Fatalf("ManagedToolPrefix: %v", err)
	}
	if !strings.HasSuffix(filepath.ToSlash(prefix), "praimate/tools/graphify") {
		t.Errorf("prefix = %q, want it to end with praimate/tools/graphify", prefix)
	}
	binDir, err := ManagedToolBinDir("graphify")
	if err != nil {
		t.Fatalf("ManagedToolBinDir: %v", err)
	}
	if !strings.HasSuffix(filepath.ToSlash(binDir), "praimate/tools/graphify/bin") {
		t.Errorf("binDir = %q, want .../praimate/tools/graphify/bin", binDir)
	}
}

func TestKnownTools_AllExpectedPresent(t *testing.T) {
	got := KnownTools()
	if len(got) == 0 {
		t.Fatal("KnownTools returned empty catalog")
	}
	want := map[ToolID]string{
		ToolGraphify: "graphify",
		ToolGstack:   "gstack",
	}
	for _, x := range got {
		bin, ok := want[x.ID]
		if !ok {
			continue
		}
		if x.Binary != bin {
			t.Errorf("%s Binary = %q, want %q", x.ID, x.Binary, bin)
		}
		delete(want, x.ID)
	}
	for id := range want {
		t.Errorf("%s not in KnownTools catalog", id)
	}
}

func containsString(xs []string, want string) bool {
	for _, x := range xs {
		if x == want {
			return true
		}
	}
	return false
}

func TestPraimateCodeMethods_PresentPerOS(t *testing.T) {
	// Every OS gets the native download method (bundled copy + release
	// asset fetch, handled in-process — no curl/PowerShell shell-out).
	unix := allToolMethods(ToolPraimateCode, ActionInstall, OSLinux)
	if len(unix) != 1 || unix[0].ID != "download" {
		t.Fatalf("linux praimate-code methods = %+v", unix)
	}
	if !strings.Contains(unix[0].DownloadAsset, "praimate-code-") {
		t.Fatalf("method missing download asset: %+v", unix[0])
	}
	if !strings.Contains(unix[0].Command, "praimate-code-") {
		t.Fatalf("display command missing asset name: %q", unix[0].Command)
	}
	win := allToolMethods(ToolPraimateCode, ActionInstall, OSWindows)
	if len(win) != 1 || win[0].ID != "download" {
		t.Fatalf("windows praimate-code methods = %+v", win)
	}
	if !strings.HasSuffix(win[0].DownloadDest, "praimate-code.exe") {
		t.Fatalf("windows dest should be praimate-code.exe: %+v", win[0])
	}
}

func TestPraimateCLIMethods_PresentPerOS(t *testing.T) {
	for _, platform := range []OS{OSLinux, OSWSL, OSWindows} {
		methods := praimateCLIMethods(platform)
		if len(methods) != 1 || !methods[0].Recommended || !methods[0].VerifyRun || !strings.HasPrefix(methods[0].DownloadAsset, "praimate-cli-") {
			t.Fatalf("native methods for %v: %+v", platform, methods)
		}
		if platform == OSWindows && !strings.HasSuffix(methods[0].DownloadDest, "praimate-cli.exe") {
			t.Fatal("missing Windows executable suffix")
		}
	}
}

func TestKnownTools_ExcludesPraimateCode(t *testing.T) {
	// PrAImate Code is a CLI surfaced in the CLIs browser, not a
	// companion tool — it must NOT appear in the Tools catalog.
	for _, tl := range KnownTools() {
		if tl.ID == ToolPraimateCode {
			t.Fatal("praimate-code should not be in KnownTools (it's a CLI)")
		}
	}
}
