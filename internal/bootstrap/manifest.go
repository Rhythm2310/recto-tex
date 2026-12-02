package bootstrap

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Rhythm2310/recto-tex/pkg/manifest"
)

const (
	defaultGitHubAPIBase     = "https://api.github.com"
	defaultReleaseDownload   = "https://github.com/rstudio/tinytex-releases/releases/download"
	maxReleaseMetadataBytes  = 2 << 20 // 2 MiB safety cap for GitHub Releases API JSON
)

// ReleaseAsset describes a downloadable TinyTeX archive and its SHA-256 digest.
type ReleaseAsset struct {
	Version string
	Name    string
	URL     string
	SHA256  string
	Size    int64
}

// Pinned v2026.12 digests verified from github.com/rstudio/tinytex-releases/releases/tag/v2026.12.
var pinnedV202612Digests = map[string]string{
	"TinyTeX-1-darwin-v2026.12.tar.xz":           "5ef214c3e1fc5de02f8300c766e480a11c1853e51062a80800eeb931cf88a632",
	"TinyTeX-1-linux-x86_64-v2026.12.tar.xz":     "9de970c52b87b7287eca8158e27d9d857e21e5a8ac1cc9fa35efa20e894a1ca4",
	"TinyTeX-1-linux-arm64-v2026.12.tar.xz":      "90f049d49e2cbfe27ac1abe616f1b58e4fefd9d7e2204ce78a51ed1fc74fe795",
	"TinyTeX-1-linuxmusl-x86_64-v2026.12.tar.xz": "c2f30b5c86c3113052354cd2ccee44db44b54f41ea8e88ad2269373544007557",
	"TinyTeX-v2026.12.zip":                       "1eea6c3172de7cf93eb5ac4fb26779aeef1f337b2ca226110912c9a358cc3f6c",
	"TinyTeX-v2026.12.tgz":                       "d69882896b30ecb1e80ffb50f0a7bdd99cfe4b4b5867ffc1d6ee2e326a9aded5",
	"TinyTeX-v2026.12.tar.gz":                    "90a7a124ddbe896ab0fb1149364df2a903e33155d56c54b3be7f6ff95893f120",
}

// ResolveRelease resolves the matching ReleaseAsset for target. For the pinned
// DefaultTinyTeXVersion without a mirror override, it uses the embedded table;
// otherwise it queries the GitHub Releases API (or apiBase override).
func ResolveRelease(ctx context.Context, client *http.Client, target Target, apiBase string) (ReleaseAsset, error) {
	if target.Version == manifest.DefaultTinyTeXVersion && strings.TrimSpace(apiBase) == "" {
		for _, candidate := range target.AssetNames {
			if digest, ok := pinnedV202612Digests[candidate]; ok {
				return ReleaseAsset{
					Version: target.Version,
					Name:    candidate,
					URL:     fmt.Sprintf("%s/%s/%s", defaultReleaseDownload, target.Version, candidate),
					SHA256:  digest,
				}, nil
			}
		}
		return ReleaseAsset{}, fmt.Errorf("%w: no pinned TinyTeX asset for %s/%s", manifest.ErrBootstrap, target.GOOS, target.GOARCH)
	}

	if client == nil {
		client = NewHTTPClient()
	}
	base := strings.TrimRight(strings.TrimSpace(apiBase), "/")
	if base == "" {
		base = defaultGitHubAPIBase
	}

	endpoint := fmt.Sprintf("%s/repos/rstudio/tinytex-releases/releases/tags/%s", base, url.PathEscape(target.Version))
	parsedURL, err := url.Parse(endpoint)
	if err != nil || (parsedURL.Scheme != "https" && parsedURL.Scheme != "http") {
		return ReleaseAsset{}, fmt.Errorf("%w: invalid release API URL %q", manifest.ErrBootstrap, endpoint)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsedURL.String(), nil)
	if err != nil {
		return ReleaseAsset{}, manifest.WrapCode(manifest.ErrBootstrap, "build release metadata request", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "recto-bootstrap")

	// #nosec G704 -- URL is constructed from a validated GitHub API or user-configured mirror base.
	resp, err := client.Do(req)
	if err != nil {
		return ReleaseAsset{}, manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("fetch release %s", target.Version), err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return ReleaseAsset{}, fmt.Errorf("%w: release API returned HTTP %d for %s", manifest.ErrBootstrap, resp.StatusCode, target.Version)
	}

	var release struct {
		TagName string `json:"tag_name"`
		Assets  []struct {
			Name               string `json:"name"`
			Digest             string `json:"digest"`
			BrowserDownloadURL string `json:"browser_download_url"`
			Size               int64  `json:"size"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxReleaseMetadataBytes)).Decode(&release); err != nil {
		return ReleaseAsset{}, manifest.WrapCode(manifest.ErrBootstrap, "decode release metadata", err)
	}

	byName := make(map[string]ReleaseAsset, len(release.Assets))
	for _, a := range release.Assets {
		sha := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(a.Digest)), "sha256:")
		byName[a.Name] = ReleaseAsset{
			Version: target.Version,
			Name:    a.Name,
			URL:     a.BrowserDownloadURL,
			SHA256:  sha,
			Size:    a.Size,
		}
	}

	for _, candidate := range target.AssetNames {
		if asset, ok := byName[candidate]; ok {
			if asset.SHA256 == "" {
				return ReleaseAsset{}, fmt.Errorf("%w: release asset %s missing sha256 digest", manifest.ErrBootstrap, candidate)
			}
			return asset, nil
		}
	}
	return ReleaseAsset{}, fmt.Errorf("%w: release %s has no matching asset among %v", manifest.ErrBootstrap, target.Version, target.AssetNames)
}

// NewHTTPClient returns an HTTP client configured per SPEC.md §2.3:
// TLS 1.2+, 15s connect timeout, 30s response header timeout, 60s idle timeout,
// and no global request timeout so cancellation flows strictly via context.
func NewHTTPClient() *http.Client {
	dialer := &net.Dialer{
		Timeout:   15 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          10,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
		},
	}
	return &http.Client{
		Transport: transport,
	}
}
