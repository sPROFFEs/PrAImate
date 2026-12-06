package installer

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func testPackage(t *testing.T, name string, typ byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	h := &tar.Header{Name: name, Typeflag: typ, Mode: 0755}
	if typ == tar.TypeReg {
		h.Size = 3
	}
	if err := tw.WriteHeader(h); err != nil {
		t.Fatal(err)
	}
	if h.Size > 0 {
		if _, err := tw.Write([]byte("abc")); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestManagedPackageExtractionRejectsUnsafeEntries(t *testing.T) {
	for _, name := range []string{"../outside", "/absolute", "safe/../../outside", "C:/escape", `bin\escape`, "node.exe:alternate", "bin/COM1", "bin/trailing."} {
		t.Run(name, func(t *testing.T) {
			if err := extractManagedTar(t.Context(), bytes.NewReader(testPackage(t, name, tar.TypeReg)), t.TempDir()); err == nil {
				t.Fatal("unsafe name accepted")
			}
		})
	}
	for _, typ := range []byte{tar.TypeSymlink, tar.TypeLink} {
		if err := extractManagedTar(t.Context(), bytes.NewReader(testPackage(t, "escape", typ)), t.TempDir()); err == nil {
			t.Fatal("link accepted")
		}
	}
}

func TestManagedPackageExtractionAndCancellation(t *testing.T) {
	body := testPackage(t, "bin/tool", tar.TypeReg)
	dest := t.TempDir()
	if err := extractManagedTar(t.Context(), bytes.NewReader(body), dest); err != nil {
		t.Fatal(err)
	}
	found, err := os.ReadFile(filepath.Join(dest, "bin", "tool"))
	if err != nil || string(found) != "abc" {
		t.Fatalf("extracted %q, err=%v", found, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := extractManagedTar(ctx, bytes.NewReader(body), t.TempDir()); err == nil {
		t.Fatal("cancelled extraction succeeded")
	}
}

func TestManagedPackageManifestSelectsPinnedPlatforms(t *testing.T) {
	for _, id := range []ToolID{ToolPraimateCode, ToolGraphify, ToolREA, ToolScrapling, ToolGstack} {
		m, err := readManagedManifest(id)
		if err != nil {
			t.Fatal(err)
		}
		if m.Distribution.Tag == "latest" || m.Source.VendorCommit == "" || SupportedPackageVersion(id) == "" {
			t.Fatalf("missing immutable pin for %s", id)
		}
	}
	if !CanInstallLocalPackage(ToolGstack) {
		t.Fatal("portable gstack package is missing for this host")
	}
	m, _ := readManagedManifest(ToolGraphify)
	if _, err := selectManagedAsset(m, "praimate-graphify-plan9-mips"); err == nil {
		t.Fatal("package selected for an unrelated platform")
	}
}

func TestManagedPackageImportUsesVerifiedPrivateCache(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "local-package")
	data := []byte("valid package")
	hash := sha256.Sum256(data)
	asset := managedAsset{Name: "verified", SHA256: hex.EncodeToString(hash[:]), Size: int64(len(data))}
	if err := os.WriteFile(filename, data, 0600); err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(t.TempDir(), "cached")
	f, err := importManagedPackage(t.Context(), filename, cache, asset)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	if err := os.WriteFile(filename, bytes.Repeat([]byte{0}, len(data)), 0600); err != nil {
		t.Fatal(err)
	}
	if f, err := importManagedPackage(t.Context(), filename, cache, asset); err == nil {
		f.Close()
		t.Fatal("corrupt local package accepted")
	}
	f, err = openVerifiedPackage(t.Context(), cache, asset)
	if err != nil {
		t.Fatalf("valid cache was overwritten: %v", err)
	}
	f.Close()
}

func TestManagedPackageRollbackValidatesBeforeChangingSelection(t *testing.T) {
	t.Setenv("PRAIMATE_HOME", t.TempDir())
	root, err := packageRoot(ToolREA)
	if err != nil {
		t.Fatal(err)
	}
	current := installedGeneration{Directory: "release-current", InstalledPackage: InstalledPackage{Version: "6.10.1", Entry: "tool"}}
	previous := installedGeneration{Directory: "release-previous", InstalledPackage: InstalledPackage{Version: "6.10.1", Entry: "tool"}}
	for _, gen := range []installedGeneration{current, previous} {
		dir := filepath.Join(root, gen.Directory)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "tool"), []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := saveGeneration(root, generationState{Current: current, Previous: &previous}); err != nil {
		t.Fatal(err)
	}
	broken := func(context.Context, string) error { return errors.New("candidate no longer works") }
	if err := RollbackManagedPackage(t.Context(), ToolREA, broken); err == nil {
		t.Fatal("rollback accepted a broken runtime")
	}
	if dir, _, err := CurrentManagedPackage(ToolREA); err != nil || dir != filepath.Join(root, current.Directory) {
		t.Fatalf("active package was changed after failure: %s %v", dir, err)
	}
	if err := RollbackManagedPackage(t.Context(), ToolREA, nil); err != nil {
		t.Fatal(err)
	}
	if dir, _, err := CurrentManagedPackage(ToolREA); err != nil || dir != filepath.Join(root, previous.Directory) {
		t.Fatalf("previous package was not restored: %s %v", dir, err)
	}
}
