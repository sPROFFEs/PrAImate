package installer

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/sPROFFEs/PrAImate/internal/appdata"
)

//go:embed manifests/*.json
var toolManifests embed.FS

type managedManifest struct {
	Name           string `json:"name"`
	SchemaVersion  int    `json:"schema_version"`
	ID             ToolID `json:"id"`
	Version        string `json:"version"`
	RuntimeVersion string `json:"runtime_version"`
	Revision       int    `json:"package_revision"`
	Runtime        string `json:"runtime"`
	Source         struct {
		VendorCommit string `json:"vendor_commit"`
	} `json:"source"`
	Distribution struct {
		Repository string `json:"repository"`
		Tag        string `json:"release_tag"`
	} `json:"distribution"`
	Platforms map[string]managedAsset `json:"platforms"`
}

type managedAsset struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	Format string `json:"format"`
	Entry  string `json:"entry"`
}

type InstalledPackage struct {
	Asset   string `json:"asset,omitempty"`
	Version string `json:"version"`
	Source  string `json:"source"`
	Entry   string `json:"entry"`
}

type PackageOptions struct {
	Offline  bool
	FromFile string
	// Verify runs before promotion, while the previous active generation remains selected.
	Verify func(context.Context, string) error
}

type installedGeneration struct {
	Directory string `json:"directory"`
	InstalledPackage
}

type generationState struct {
	Current  installedGeneration  `json:"current"`
	Previous *installedGeneration `json:"previous,omitempty"`
}

const maxManagedAsset = 2 << 30

var packageComponent = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
var managedSHA256 = regexp.MustCompile(`^[0-9a-f]{64}$`)
var vendorCommitID = regexp.MustCompile(`^[0-9a-f]{40}$`)

var managedDownloadClient = &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
	if req.URL.Scheme != "https" || req.URL.User != nil || len(via) >= 10 {
		return errors.New("managed package download requires HTTPS redirects without credentials")
	}
	return nil
}}

func readManagedManifest(id ToolID) (managedManifest, error) {
	var manifest managedManifest
	if !packageComponent.MatchString(string(id)) {
		return manifest, fmt.Errorf("invalid managed tool %q", id)
	}
	data, err := toolManifests.ReadFile("manifests/" + string(id) + ".json")
	if err != nil {
		return manifest, err
	}
	err = json.Unmarshal(data, &manifest)
	if err != nil {
		return manifest, err
	}
	versionPattern := reaStableVersion
	if id == ToolGstack {
		versionPattern = gstackVersionPattern
	}
	if manifest.ID != id || manifest.SchemaVersion != 1 || manifest.Revision < 1 ||
		!versionPattern.MatchString(manifest.Version) || !versionPattern.MatchString(manifest.RuntimeVersion) ||
		!vendorCommitID.MatchString(manifest.Source.VendorCommit) || manifest.Distribution.Repository != "sPROFFEs/PrAImate" || !packageComponent.MatchString(manifest.Distribution.Tag) {
		return manifest, fmt.Errorf("invalid %s package manifest", id)
	}
	for platform, a := range manifest.Platforms {
		if !packageComponent.MatchString(platform) || !packageComponent.MatchString(a.Name) ||
			a.Size <= 0 || a.Size > maxManagedAsset || !managedSHA256.MatchString(a.SHA256) ||
			(a.Format != "binary" && a.Format != "tar.gz") || !safePackagePath(a.Entry) {
			return manifest, fmt.Errorf("invalid %s package asset for %s", id, platform)
		}
	}
	return manifest, nil
}

func SupportsManagedPackage(id ToolID) bool {
	_, err := readManagedManifest(id)
	return err == nil
}

func SupportedPackageVersion(id ToolID) string {
	m, _ := readManagedManifest(id)
	return m.RuntimeVersion
}

func CanInstallLocalPackage(id ToolID) bool {
	m, err := readManagedManifest(id)
	if err != nil {
		return false
	}
	_, err = selectManagedAsset(m, "")
	return err == nil
}

func CanRollbackManagedPackage(id ToolID) bool {
	if !SupportsManagedPackage(id) {
		return false
	}
	root, err := packageRoot(id)
	if err != nil {
		return false
	}
	state, err := readGeneration(root)
	if err != nil || state.Previous == nil {
		return false
	}
	_, err = checkedGenerationDir(root, *state.Previous)
	return err == nil
}

func packageRoot(id ToolID) (string, error) {
	prefix, err := ManagedToolPrefix(string(id))
	if err != nil {
		return "", err
	}
	return filepath.Join(prefix, "distribution"), nil
}

func readGeneration(root string) (generationState, error) {
	var state generationState
	data, err := os.ReadFile(filepath.Join(root, "active.json"))
	if err != nil {
		return state, err
	}
	err = json.Unmarshal(data, &state)
	return state, err
}

func checkedGenerationDir(root string, gen installedGeneration) (string, error) {
	if !strings.HasPrefix(gen.Directory, "release-") || !packageComponent.MatchString(gen.Directory) || !safePackagePath(gen.Entry) {
		return "", errors.New("invalid installed package generation")
	}
	dir := filepath.Join(root, gen.Directory)
	if !fileExists(filepath.Join(dir, filepath.FromSlash(gen.Entry))) {
		return "", errors.New("installed package entry point is missing")
	}
	return dir, nil
}

func CurrentManagedPackage(id ToolID) (string, InstalledPackage, error) {
	root, err := packageRoot(id)
	if err != nil {
		return "", InstalledPackage{}, err
	}
	state, err := readGeneration(root)
	if err != nil {
		return "", InstalledPackage{}, err
	}
	dir, err := checkedGenerationDir(root, state.Current)
	return dir, state.Current.InstalledPackage, err
}

func insideManagedPackage(id ToolID, filename string) bool {
	root, err := packageRoot(id)
	if err != nil {
		return false
	}
	relative, err := filepath.Rel(root, filename)
	return err == nil && filepath.IsLocal(relative) && strings.HasPrefix(relative, "release-")
}

func selectManagedAsset(m managedManifest, requested string) (managedAsset, error) {
	platform := runtime.GOOS + "-" + runtime.GOARCH
	if m.ID == ToolGstack {
		platform = "any"
	}
	if m.ID == ToolPraimateCode && hostNeedsBaselineBuild() {
		platform += "-baseline"
	}
	if requested != "" {
		for key, asset := range m.Platforms {
			if asset.Name == requested && (key == platform || key == platform+"-baseline") {
				return asset, nil
			}
		}
		return managedAsset{}, fmt.Errorf("asset %q for %s: %w", requested, platform, ErrNoPrebuiltAsset)
	}
	asset, ok := m.Platforms[platform]
	if !ok {
		return asset, fmt.Errorf("%s %s revision %d has no verified package for %s: %w", m.Name, m.Version, m.Revision, platform, ErrNoPrebuiltAsset)
	}
	return asset, nil
}

func InstallManagedPackage(ctx context.Context, id ToolID, opts PackageOptions, output io.Writer) error {
	return installManagedPackage(ctx, id, "", opts, output)
}

func installManagedPackage(ctx context.Context, id ToolID, requested string, opts PackageOptions, output io.Writer) error {
	if id == ToolGstack && opts.Offline {
		return errors.New("gstack setup needs network access to install Bun dependencies")
	}
	m, err := readManagedManifest(id)
	if err != nil {
		return err
	}
	a, err := selectManagedAsset(m, requested)
	if err != nil {
		return err
	}
	root, err := packageRoot(id)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	unlock, err := lockManagedPackage(ctx, root)
	if err != nil {
		return err
	}
	defer unlock()
	state, err := readGeneration(root)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read installed %s state: %w", id, err)
	}

	pkg, source, err := resolveManagedPackage(ctx, m, a, opts, output)
	if err != nil {
		return err
	}
	defer pkg.Close()
	dir, err := os.MkdirTemp(root, "release-")
	if err != nil {
		return err
	}
	retain := false
	defer func() {
		if !retain {
			_ = os.RemoveAll(dir)
		}
	}()
	switch a.Format {
	case "binary":
		err = writePackageFile(ctx, dir, a.Entry, pkg, a.Size, 0755)
	case "tar.gz":
		err = extractManagedTar(ctx, pkg, dir)
	}
	if err != nil {
		return fmt.Errorf("unpack %s: %w", a.Name, err)
	}
	entry := filepath.Join(dir, filepath.FromSlash(a.Entry))
	if !fileExists(entry) {
		return fmt.Errorf("%s package does not contain %s", id, a.Entry)
	}
	if a.Format == "tar.gz" {
		if err := verifyArchiveIdentity(m, a, dir); err != nil {
			return err
		}
	}
	if err := verifyManagedRuntime(ctx, m, dir, entry, output); err != nil {
		return err
	}
	if opts.Verify != nil {
		if err := opts.Verify(ctx, dir); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if id == ToolGstack {
		// Upstream setup may have linked a host's skills before another host
		// fails. Retain the verified source in that case, as those links use it.
		retain = true
		update := state.Current.Directory != "" || legacyManagedGstack(filepath.Dir(root))
		if err := configureGstack(ctx, dir, update, output); err != nil {
			return err
		}
	}

	next := generationState{Current: installedGeneration{
		Directory:        filepath.Base(dir),
		InstalledPackage: InstalledPackage{Version: m.RuntimeVersion, Source: source, Entry: a.Entry, Asset: a.Name},
	}}
	if state.Current.Directory != "" {
		next.Previous = &state.Current
	}
	if err := saveGeneration(root, next); err != nil {
		return err
	}
	retain = true
	fmt.Fprintf(output, "✓ %s %s installed from %s\n", m.Name, m.RuntimeVersion, source)
	return nil
}

func verifyArchiveIdentity(m managedManifest, a managedAsset, dir string) error {
	file, err := os.Open(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return fmt.Errorf("open %s package manifest: %w", m.ID, err)
	}
	defer file.Close()
	var identity struct {
		SchemaVersion int    `json:"schema_version"`
		ID            ToolID `json:"id"`
		Version       string `json:"version"`
		Revision      int    `json:"package_revision"`
		VendorCommit  string `json:"vendor_commit"`
		Platform      string `json:"platform"`
		Entry         string `json:"entry"`
	}
	decoder := json.NewDecoder(io.LimitReader(file, 16384))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&identity); err != nil {
		return fmt.Errorf("decode %s package manifest: %w", m.ID, err)
	}
	platform := runtime.GOOS + "-" + runtime.GOARCH
	if m.ID == ToolGstack {
		platform = "any"
	}
	if identity.SchemaVersion != m.SchemaVersion || identity.ID != m.ID || identity.Version != m.Version ||
		identity.Revision != m.Revision || identity.VendorCommit != m.Source.VendorCommit ||
		identity.Platform != platform || identity.Entry != a.Entry {
		return fmt.Errorf("package manifest does not match the pinned %s generation", m.ID)
	}
	return nil
}

func verifyManagedRuntime(ctx context.Context, m managedManifest, dir, entry string, output io.Writer) error {
	var args []string
	switch m.ID {
	case ToolGstack:
		version, err := os.ReadFile(filepath.Join(filepath.Dir(entry), "VERSION"))
		if err != nil || strings.TrimSpace(string(version)) != m.RuntimeVersion {
			return fmt.Errorf("gstack package does not contain version %s", m.RuntimeVersion)
		}
		return nil
	case ToolREA:
		args = []string{reaCLI(dir)}
	case ToolScrapling:
		var err error
		entry, err = prepareScraplingRuntime(ctx, dir, entry, output)
		if err != nil {
			return err
		}
		args = []string{"-I", scraplingLauncherPath(dir)}
	}
	v, err := probeToolVersion(ctx, entry, args...)
	if err != nil {
		return fmt.Errorf("verify %s runtime: %w", m.Name, err)
	}
	if !strings.Contains(v, m.RuntimeVersion) {
		return fmt.Errorf("verify %s: expected %s, got %q", m.Name, m.RuntimeVersion, v)
	}
	return nil
}

func saveGeneration(root string, state generationState) error {
	body, err := json.Marshal(state)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(root, ".active-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(body)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(root, "active.json"))
}

func RollbackManagedPackage(ctx context.Context, id ToolID, verify func(context.Context, string) error) error {
	if _, err := readManagedManifest(id); err != nil {
		return err
	}
	root, err := packageRoot(id)
	if err != nil {
		return err
	}
	unlock, err := lockManagedPackage(ctx, root)
	if err != nil {
		return err
	}
	defer unlock()
	state, err := readGeneration(root)
	if err != nil {
		return err
	}
	if state.Previous == nil {
		return fmt.Errorf("no previous verified installation of %s is available", id)
	}
	dir, err := checkedGenerationDir(root, *state.Previous)
	if err != nil {
		return err
	}
	if verify != nil {
		if err := verify(ctx, dir); err != nil {
			return err
		}
	}
	if id == ToolGstack {
		if err := configureGstack(ctx, dir, true, io.Discard); err != nil {
			return err
		}
	}
	return saveGeneration(root, generationState{Current: *state.Previous, Previous: &state.Current})
}

func resolveManagedPackage(ctx context.Context, m managedManifest, a managedAsset, opts PackageOptions, output io.Writer) (*os.File, string, error) {
	if exe, err := os.Executable(); opts.FromFile == "" && err == nil {
		// Prefer a complete package bundled with the local distribution.
		name := filepath.Join(filepath.Dir(exe), "managed-tools", a.Name)
		if f, err := openVerifiedPackage(ctx, name, a); !errors.Is(err, os.ErrNotExist) {
			return f, "bundled package", err
		}
	}
	data, err := appdata.Root()
	if err != nil {
		return nil, "", err
	}
	cache := filepath.Join(data, "cache", "managed-tools", string(m.ID), m.Version, a.SHA256)
	filename := filepath.Join(cache, a.Name)
	if opts.FromFile != "" {
		f, err := importManagedPackage(ctx, opts.FromFile, filename, a)
		return f, "local package", err
	}
	if f, err := openVerifiedPackage(ctx, filename, a); err == nil {
		return f, "verified cache", nil
	} else if opts.Offline {
		return nil, "", fmt.Errorf("offline install could not verify cached %s: %w", a.Name, err)
	}
	if err := os.MkdirAll(cache, 0700); err != nil {
		return nil, "", err
	}
	pending, err := os.CreateTemp(cache, ".download-")
	if err != nil {
		return nil, "", err
	}
	pending.Close()
	defer os.Remove(pending.Name())

	target := "https://github.com/" + m.Distribution.Repository + "/releases/download/" + m.Distribution.Tag + "/" + a.Name
	origins := []string{target}
	if mirror := strings.TrimSpace(os.Getenv("PRAIMATE_MANAGED_TOOL_MIRROR")); mirror != "" {
		u, err := url.Parse(mirror)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return nil, "", errors.New("PRAIMATE_MANAGED_TOOL_MIRROR must be an HTTPS base URL without credentials or query parameters")
		}
		origins = append(origins, u.JoinPath(m.Distribution.Tag, a.Name).String())
	}
	var failures []error
	for i, origin := range origins {
		fmt.Fprintf(output, "→ downloading %s (%s, release %s)\n", a.Name, humanSize(a.Size), m.Distribution.Tag)
		if err := downloadToWithClient(ctx, managedDownloadClient, origin, pending.Name(), a.Size); err != nil {
			failures = append(failures, err)
			continue
		}
		f, err := openVerifiedPackage(ctx, pending.Name(), a)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		// Close before replacing on Windows. Recheck the version placed in cache.
		f.Close()
		if err := os.Rename(pending.Name(), filename); err != nil {
			return nil, "", err
		}
		f, err = openVerifiedPackage(ctx, filename, a)
		source := "PrAImate release " + m.Distribution.Tag
		if i > 0 {
			source = "verified mirror"
		}
		return f, source, err
	}
	return nil, "", fmt.Errorf("obtain pinned %s package: %w", a.Name, errors.Join(failures...))
}

func importManagedPackage(ctx context.Context, source, cache string, a managedAsset) (*os.File, error) {
	file, err := os.Open(source)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() != a.Size {
		return nil, fmt.Errorf("%s must be a regular file of %d bytes", a.Name, a.Size)
	}
	if err := os.MkdirAll(filepath.Dir(cache), 0700); err != nil {
		return nil, err
	}
	stage, err := os.CreateTemp(filepath.Dir(cache), ".import-")
	if err != nil {
		return nil, err
	}
	defer os.Remove(stage.Name())
	_, err = io.Copy(stage, io.LimitReader(packageReader{ctx, file}, a.Size+1))
	if closeErr := stage.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return nil, err
	}
	f, err := openVerifiedPackage(ctx, stage.Name(), a)
	if err != nil {
		return nil, err
	}
	f.Close()
	if err := os.Rename(stage.Name(), cache); err != nil {
		return nil, err
	}
	return openVerifiedPackage(ctx, cache, a)
}

func openVerifiedPackage(ctx context.Context, filename string, a managedAsset) (*os.File, error) {
	f, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*os.File, error) {
		f.Close()
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		return fail(err)
	}
	if !info.Mode().IsRegular() || info.Size() != a.Size {
		return fail(fmt.Errorf("%s must be a regular file of %d bytes", a.Name, a.Size))
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(packageReader{ctx, f}, a.Size+1))
	if err != nil {
		return fail(err)
	}
	if n != a.Size || hex.EncodeToString(h.Sum(nil)) != a.SHA256 {
		return fail(fmt.Errorf("%s failed the pinned SHA-256 check", a.Name))
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return fail(err)
	}
	return f, nil
}

type packageReader struct {
	ctx context.Context
	io.Reader
}

func (r packageReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(p)
}

func safePackagePath(name string) bool {
	if !fs.ValidPath(name) || name == "." || !filepath.IsLocal(name) || strings.ContainsAny(name, "\\:\x00") || len(name) > 1024 {
		return false
	}
	for _, r := range name {
		if r < 32 || r == 127 {
			return false
		}
	}
	for _, component := range strings.Split(name, "/") {
		if strings.TrimRight(component, ". ") != component || strings.ContainsAny(component, `<>"|?*`) {
			return false
		}
		device, _, _ := strings.Cut(strings.ToUpper(component), ".")
		if device == "CON" || device == "PRN" || device == "AUX" || device == "NUL" ||
			((strings.HasPrefix(device, "COM") || strings.HasPrefix(device, "LPT")) &&
				strings.Contains("123456789¹²³", device[3:]) && device[3:] != "") {
			return false
		}
	}
	return true
}

func extractManagedTar(ctx context.Context, body io.Reader, dest string) error {
	gz, err := gzip.NewReader(packageReader{ctx, body})
	if err != nil {
		return err
	}
	defer gz.Close()
	reader := tar.NewReader(gz)
	const maxExpanded = 5 << 30
	const maxEntries = 250000
	var expanded int64
	entries := make(map[string]string)
	for i := 0; ; i++ {
		h, err := reader.Next()
		if err == io.EOF {
			padding, err := io.ReadAll(io.LimitReader(gz, 65537))
			if err != nil {
				return err
			}
			if len(padding) > 65536 || strings.Trim(string(padding), "\x00") != "" {
				return errors.New("invalid data following package archive")
			}
			return ctx.Err()
		}
		if err != nil {
			return err
		}
		name := strings.TrimSuffix(h.Name, "/")
		if i >= maxEntries || h.Size < 0 || h.Size > maxExpanded-expanded || !safePackagePath(name) {
			return fmt.Errorf("invalid or oversized package entry %q", h.Name)
		}
		for p := name; p != "."; p = path.Dir(p) {
			fold := strings.ToLower(p)
			if old, ok := entries[fold]; ok && old != p {
				return fmt.Errorf("case-colliding package entry %q", p)
			}
			entries[fold] = p
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(filepath.Join(dest, filepath.FromSlash(name)), 0755); err != nil {
				return err
			}
		case tar.TypeReg:
			expanded += h.Size
			if err := writePackageFile(ctx, dest, name, reader, h.Size, 0600|fs.FileMode(h.Mode&0155)); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unsupported package entry type for %q", h.Name)
		}
	}
}

func writePackageFile(ctx context.Context, dest, name string, body io.Reader, n int64, mode os.FileMode) error {
	file := filepath.Join(dest, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
		return err
	}
	f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = io.CopyN(f, packageReader{ctx, body}, n)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}

func pinnedBinaryTool(asset string) ToolID {
	switch {
	case strings.HasPrefix(asset, "praimate-code-"):
		return ToolPraimateCode
	case strings.HasPrefix(asset, "praimate-graphify-"):
		return ToolGraphify
	}
	return ""
}

func managedPackageMethod(id ToolID) Method {
	return Method{
		ID: "package", Label: "Install the verified PrAImate package",
		Command:       "praimate --install-tool " + string(id),
		ManagedPrefix: string(id), Recommended: true,
	}
}

func installPinnedBinary(ctx context.Context, id ToolID, method Method, opts PackageOptions, output io.Writer) error {
	if opts.FromFile == "" {
		// Sidecars shipped inside the installed edition can differ from the
		// pinned standalones when the application itself has been rebuilt.
		if path := compatibleBundledBinary(ctx, id, method); path != "" {
			fmt.Fprintf(output, "✓ using %s bundled with this installation at %s\n", id, path)
			return nil
		}
	}
	err := installManagedPackage(ctx, id, method.DownloadAsset, opts, output)
	if err != nil && errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("install %s: %w", id, err)
	}
	if err != nil && method.FallbackAsset != "" && opts.FromFile == "" && IsIllegalInstruction(err) {
		return installManagedPackage(ctx, id, method.FallbackAsset, opts, output)
	}
	return err
}

func compatibleBundledBinary(ctx context.Context, id ToolID, method Method) string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	for _, name := range sidecarNames(method) {
		if id == ToolPraimateCode && hostNeedsBaselineBuild() {
			name = praimateCodeBaselineAssetName()
		}
		binary := filepath.Join(filepath.Dir(exe), name)
		if fileExists(binary) {
			if v, err := probeToolVersion(ctx, binary); err == nil && strings.Contains(v, SupportedPackageVersion(id)) {
				return binary
			}
		}
	}
	return ""
}

// ActivePraimateCodePackage is shared by the terminal and headless launchers.
// A package from before an application upgrade cannot shadow the new bundled build.
func ActivePraimateCodePackage() string {
	dir, pkg, err := CurrentManagedPackage(ToolPraimateCode)
	if err != nil || pkg.Version != SupportedPackageVersion(ToolPraimateCode) ||
		hostNeedsBaselineBuild() && pkg.Asset != praimateCodeBaselineAssetName() {
		return ""
	}
	return filepath.Join(dir, filepath.FromSlash(pkg.Entry))
}

// BundledPraimateCodePackage gives terminals the same CPU-compatible default
// sidecar that the headless adapter resolves next to the app.
func BundledPraimateCodePackage() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	name := "praimate-code"
	if hostNeedsBaselineBuild() {
		name += "-baseline"
	}
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	candidate := filepath.Join(filepath.Dir(exe), name)
	if fileExists(candidate) {
		return candidate
	}
	return ""
}
