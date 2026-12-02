package bootstrap_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Rhythm2310/recto-tex/internal/bootstrap"
	"github.com/Rhythm2310/recto-tex/pkg/manifest"
)

func TestResolveReleaseEmbeddedPinnedDigests(t *testing.T) {
	target, err := bootstrap.ResolveTarget("linux", "amd64", bootstrap.LibcGLibc, "v2026.12")
	if err != nil {
		t.Fatal(err)
	}
	asset, err := bootstrap.ResolveRelease(context.Background(), nil, target, "")
	if err != nil {
		t.Fatalf("ResolveRelease() embedded error: %v", err)
	}
	if asset.Name != "TinyTeX-1-linux-x86_64-v2026.12.tar.xz" {
		t.Fatalf("asset.Name = %q", asset.Name)
	}
	if asset.SHA256 != "9de970c52b87b7287eca8158e27d9d857e21e5a8ac1cc9fa35efa20e894a1ca4" {
		t.Fatalf("unexpected SHA256: %q", asset.SHA256)
	}
	if asset.URL != "https://github.com/rstudio/tinytex-releases/releases/download/v2026.12/TinyTeX-1-linux-x86_64-v2026.12.tar.xz" {
		t.Fatalf("unexpected URL: %q", asset.URL)
	}

	winTarget, err := bootstrap.ResolveTarget("windows", "amd64", bootstrap.LibcUnknown, "v2026.12")
	if err != nil {
		t.Fatal(err)
	}
	winAsset, err := bootstrap.ResolveRelease(context.Background(), nil, winTarget, "")
	if err != nil {
		t.Fatal(err)
	}
	if winAsset.SHA256 != "1eea6c3172de7cf93eb5ac4fb26779aeef1f337b2ca226110912c9a358cc3f6c" {
		t.Fatalf("unexpected Windows SHA256: %q", winAsset.SHA256)
	}
}

func TestResolveReleaseFromRemoteAPIMirror(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/rstudio/tinytex-releases/releases/tags/v2027.01" {
			http.NotFound(w, r)
			return
		}
		payload := map[string]any{
			"tag_name": "v2027.01",
			"assets": []map[string]any{
				{
					"name":                 "TinyTeX-v2027.01.zip",
					"digest":               "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
					"browser_download_url": "https://mirror.example/TinyTeX-v2027.01.zip",
					"size":                 12345,
				},
			},
		}
		_ = json.NewEncoder(w).Encode(payload)
	}))
	defer srv.Close()

	target, err := bootstrap.ResolveTarget("windows", "amd64", bootstrap.LibcUnknown, "v2027.01")
	if err != nil {
		t.Fatal(err)
	}
	asset, err := bootstrap.ResolveRelease(context.Background(), srv.Client(), target, srv.URL)
	if err != nil {
		t.Fatalf("ResolveRelease() mirror error: %v", err)
	}
	if asset.SHA256 != "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" {
		t.Fatalf("unexpected mirror SHA256: %q", asset.SHA256)
	}
	if asset.URL != "https://mirror.example/TinyTeX-v2027.01.zip" {
		t.Fatalf("unexpected mirror URL: %q", asset.URL)
	}

	// Missing matching asset should return ErrBootstrap
	missingTarget, _ := bootstrap.ResolveTarget("darwin", "arm64", bootstrap.LibcUnknown, "v2027.01")
	_, err = bootstrap.ResolveRelease(context.Background(), srv.Client(), missingTarget, srv.URL)
	if !errors.Is(err, manifest.ErrBootstrap) {
		t.Fatalf("expected ErrBootstrap when mirror lacks asset, got %v", err)
	}
}
