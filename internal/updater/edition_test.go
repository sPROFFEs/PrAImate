package updater

import (
	"encoding/json"
	"io"
	"net/http"
	"runtime"
	"strings"
	"testing"

	"github.com/sPROFFEs/PrAImate/internal/version"
)

type releaseTransport func(*http.Request) (*http.Response, error)

func (f releaseTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestEditionDoesNotSelectAnotherEditionsArchive(t *testing.T) {
	other := "praimate-server"
	if version.Edition == "server" {
		other = "praimate"
	}
	rel := &Release{TagName: version.ReleaseTagPrefix + "1.3.0", Assets: []Asset{
		{Name: other + "-linux-amd64.tar.gz"},
		{Name: version.AssetPrefix + "-linux-amd64.tar.gz"},
	}}
	asset, err := assetForPlatform(rel, "linux", "amd64")
	if err != nil || asset.Name != version.AssetPrefix+"-linux-amd64.tar.gz" {
		t.Fatalf("selected another edition: %#v, %v", asset, err)
	}
	rel.Assets = rel.Assets[:1]
	if _, err := assetForPlatform(rel, "linux", "amd64"); err == nil {
		t.Fatal("accepted another edition when the matching archive was absent")
	}
}

func TestFetchLatestStaysInEdition(t *testing.T) {
	previous := httpClient
	t.Cleanup(func() { httpClient = previous })
	httpClient = &http.Client{Transport: releaseTransport(func(req *http.Request) (*http.Response, error) {
		var payload any
		if version.Edition == "server" {
			if !strings.HasSuffix(req.URL.Path, "/releases") {
				t.Fatalf("wrong channel: %s", req.URL)
			}
			ext := ".tar.gz"
			if runtime.GOOS == "windows" {
				ext = ".zip"
			}
			bundle := "praimate-server-" + runtime.GOOS + "-" + runtime.GOARCH + ext
			payload = []map[string]any{
				{"tag_name": "v99.0.0", "assets": []map[string]string{{"name": "praimate-server-linux-unknown.tar.gz"}}},
				{"tag_name": "v98.0.0", "prerelease": true, "assets": []map[string]string{{"name": bundle}}},
				{"tag_name": "server-v1.4.0", "draft": true},
				{"tag_name": "server-v1.2.0", "prerelease": true},
				{"tag_name": "server-v1.3.0", "prerelease": true},
				{"tag_name": "v1.3.1", "assets": []map[string]string{{"name": bundle}}},
			}
		} else {
			if !strings.HasSuffix(req.URL.Path, "/releases/latest") {
				t.Fatalf("wrong channel: %s", req.URL)
			}
			payload = map[string]any{"tag_name": "v1.3.0"}
		}
		raw, _ := json.Marshal(payload)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(raw))), Header: make(http.Header)}, nil
	})}
	release, err := FetchLatest()
	want := version.ReleaseTagPrefix + "1.3.0"
	if version.Edition == "server" {
		want = "v1.3.1"
	}
	if err != nil || release.TagName != want {
		t.Fatalf("wrong release: %#v, %v", release, err)
	}
	if !IsNewer(version.ReleaseTagPrefix+"1.3.0", "1.2.26") {
		t.Fatal("edition tag was not compared as a version")
	}
}

func TestWebFallbackSelectsOnlyTheInstalledEdition(t *testing.T) {
	previous := httpClient
	t.Cleanup(func() { httpClient = previous })
	ext := ".tar.gz"
	if runtime.GOOS == "windows" {
		ext = ".zip"
	}
	bundle := version.AssetPrefix + "-" + runtime.GOOS + "-" + runtime.GOARCH + ext
	for _, available := range []bool{true, false} {
		httpClient = &http.Client{Transport: releaseTransport(func(req *http.Request) (*http.Response, error) {
			res := &http.Response{Header: make(http.Header), Body: http.NoBody, Request: req}
			switch {
			case req.URL.Host == "api.github.com":
				res.StatusCode = http.StatusForbidden
			case req.Method == http.MethodGet && req.URL.String() == version.RepoURL+"/releases/latest":
				res.StatusCode = http.StatusFound
				res.Header.Set("Location", version.RepoURL+"/releases/tag/v1.3.12")
			case version.Edition == "server" && req.Method == http.MethodHead && req.URL.String() == version.RepoURL+"/releases/download/v1.3.12/"+bundle:
				res.StatusCode = http.StatusNotFound
				if available {
					res.StatusCode = http.StatusFound
					res.Header.Set("Location", "https://release-assets.githubusercontent.com/server-bundle")
				}
			default:
				t.Fatalf("unexpected request %s %s", req.Method, req.URL)
			}
			return res, nil
		})}
		release, err := FetchLatest()
		if !available && version.Edition == "server" {
			if err == nil {
				t.Fatal("server accepted a desktop-only release")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		asset, err := AssetForHost(release)
		if err != nil || asset.Name != bundle {
			t.Fatalf("web fallback selected %#v, %v", asset, err)
		}
	}
}
