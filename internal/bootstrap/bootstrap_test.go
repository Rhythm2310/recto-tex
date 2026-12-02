package bootstrap_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Rhythm2310/recto-tex/internal/bootstrap"
	"github.com/Rhythm2310/recto-tex/internal/config"
	"github.com/Rhythm2310/recto-tex/pkg/manifest"
)

func TestEnsureToolchainHappyPathsTarGzTarXzZipAndWarmCache(t *testing.T) {
	formats := []struct {
		name       string
		assetName  string
		binSubdir  string
		lualatex   string
		tlmgr      string
		luaotfload string
		build      func(t *testing.T, dir, name string, entries []tarEntrySpec) string
		zipOnly    bool
	}{
		{
			name:       "tar.gz",
			assetName:  "TinyTeX-v2027.01.tar.gz",
			binSubdir:  "x86_64-linux",
			lualatex:   "lualatex",
			tlmgr:      "tlmgr",
			luaotfload: "luaotfload-tool",
			build:      makeTarGzFile,
		},
		{
			name:       "tar.xz",
			assetName:  "TinyTeX-1-linux-x86_64-v2027.01.tar.xz",
			binSubdir:  "x86_64-linux",
			lualatex:   "lualatex",
			tlmgr:      "tlmgr",
			luaotfload: "luaotfload-tool",
			build:      makeTarXzFile,
		},
		{
			name:       "zip",
			assetName:  "TinyTeX-v2027.01.zip",
			binSubdir:  "windows",
			lualatex:   "lualatex.exe",
			tlmgr:      "tlmgr.bat",
			luaotfload: "luaotfload-tool.exe",
			zipOnly:    true,
		},
	}

	for _, tc := range formats {
		t.Run(tc.name, func(t *testing.T) {
			archiveSrc := t.TempDir()
			var archivePath string
			if tc.zipOnly {
				archivePath = makeZipFile(t, archiveSrc, tc.assetName, map[string]string{
					"TinyTeX/bin/" + tc.binSubdir + "/" + tc.lualatex:   "bin",
					"TinyTeX/bin/" + tc.binSubdir + "/" + tc.tlmgr:      "bin",
					"TinyTeX/bin/" + tc.binSubdir + "/" + tc.luaotfload: "bin",
				})
			} else {
				archivePath = tc.build(t, archiveSrc, tc.assetName, []tarEntrySpec{
					{name: ".TinyTeX/bin/" + tc.binSubdir + "/" + tc.lualatex, body: "bin", mode: 0o755},
					{name: ".TinyTeX/bin/" + tc.binSubdir + "/" + tc.tlmgr, body: "bin", mode: 0o755},
					{name: ".TinyTeX/bin/" + tc.binSubdir + "/" + tc.luaotfload, body: "bin", mode: 0o755},
				})
			}
			// #nosec G304 -- archivePath is inside t.TempDir().
			archiveBytes, err := os.ReadFile(archivePath)
			if err != nil {
				t.Fatal(err)
			}
			digest := sha256Hex(archiveBytes)

			var apiHits atomic.Int32
			var srv *httptest.Server
			srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/repos/rstudio/tinytex-releases/releases/tags/v2027.01":
					apiHits.Add(1)
					_ = json.NewEncoder(w).Encode(map[string]any{
						"tag_name": "v2027.01",
						"assets": []map[string]any{
							{
								"name":                 tc.assetName,
								"digest":               "sha256:" + digest,
								"browser_download_url": srv.URL + "/download/" + tc.assetName,
								"size":                 len(archiveBytes),
							},
						},
					})
				case "/download/" + tc.assetName:
					_, _ = w.Write(archiveBytes)
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()

			dataDir := filepath.Join(t.TempDir(), "recto-data")
			paths, err := config.ResolvePaths("linux", func(k string) string {
				if k == "RECTO_HOME" {
					return dataDir
				}
				return ""
			}, "")
			if err != nil {
				t.Fatal(err)
			}

			runner := &fakeRunner{}
			opts := bootstrap.EnsureOptions{
				Paths:          paths,
				Mode:           manifest.ToolchainManaged,
				TinyTeXVersion: "v2027.01",
				MirrorAPIBase:  srv.URL,
				TargetOverride: &bootstrap.Target{
					GOOS:           "linux",
					GOARCH:         "amd64",
					Libc:           bootstrap.LibcGLibc,
					Version:        "v2027.01",
					AssetNames:     []string{tc.assetName},
					ExpectedBinDir: tc.binSubdir,
				},
				HTTPClient:  srv.Client(),
				Runner:      runner,
				BaseBackoff: 5 * time.Millisecond,
			}

			got, err := bootstrap.EnsureToolchain(context.Background(), opts)
			if err != nil {
				t.Fatalf("EnsureToolchain() error: %v", err)
			}
			if got.Kind != "managed" {
				t.Fatalf("Kind = %q, want managed", got.Kind)
			}
			if _, err := os.Stat(filepath.Join(paths.TinyTeXDir, ".recto-ready")); err != nil {
				t.Fatalf("expected .recto-ready sentinel: %v", err)
			}
			if _, err := os.Stat(paths.ToolchainMetaPath); err != nil {
				t.Fatalf("expected toolchain.json metadata: %v", err)
			}

			// Second call must hit local sentinel without calling server or runner.
			hitsBefore := apiHits.Load()
			cmdsBefore := len(runner.specs)
			got2, err := bootstrap.EnsureToolchain(context.Background(), opts)
			if err != nil {
				t.Fatalf("EnsureToolchain() second call error: %v", err)
			}
			if apiHits.Load() != hitsBefore || len(runner.specs) != cmdsBefore {
				t.Fatal("expected second EnsureToolchain call to reuse cached .recto-ready installation")
			}
			if got2.BinDir != got.BinDir {
				t.Fatalf("BinDir mismatch on cached load: %q vs %q", got2.BinDir, got.BinDir)
			}
		})
	}
}

func TestEnsureToolchainCancelCleansStagingAndOfflineFailsFast(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "recto-data")
	paths, err := config.ResolvePaths("linux", func(k string) string {
		if k == "RECTO_HOME" {
			return dataDir
		}
		return ""
	}, "")
	if err != nil {
		t.Fatal(err)
	}

	// Offline mode fails immediately with ErrOffline
	_, err = bootstrap.EnsureToolchain(context.Background(), bootstrap.EnsureOptions{
		Paths:   paths,
		Mode:    manifest.ToolchainManaged,
		Offline: true,
	})
	if !errors.Is(err, manifest.ErrOffline) {
		t.Fatalf("expected ErrOffline in offline mode, got %v", err)
	}

	// Context cancellation mid-download leaves no tinytex.staging-* directories
	started := make(chan struct{})
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/repos/") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "v2027.01",
				"assets": []map[string]any{
					{
						"name":                 "TinyTeX-v2027.01.tar.gz",
						"digest":               "sha256:" + strings.Repeat("a", 64),
						"browser_download_url": srv.URL + "/download/TinyTeX-v2027.01.tar.gz",
					},
				},
			})
			return
		}
		close(started)
		<-r.Context().Done()
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-started
		cancel()
	}()

	_, err = bootstrap.EnsureToolchain(ctx, bootstrap.EnsureOptions{
		Paths:          paths,
		Mode:           manifest.ToolchainManaged,
		TinyTeXVersion: "v2027.01",
		MirrorAPIBase:  srv.URL,
		TargetOverride: &bootstrap.Target{
			GOOS:       "linux",
			GOARCH:     "amd64",
			Version:    "v2027.01",
			AssetNames: []string{"TinyTeX-v2027.01.tar.gz"},
		},
		HTTPClient:  srv.Client(),
		BaseBackoff: 5 * time.Millisecond,
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	matches, _ := filepath.Glob(filepath.Join(dataDir, "tinytex.staging-*"))
	if len(matches) != 0 {
		t.Fatalf("expected zero leftover staging dirs, found %v", matches)
	}
}

func TestEnsureToolchainOverrideAndSystemDetection(t *testing.T) {
	sysRoot := t.TempDir()
	binDir := filepath.Join(sysRoot, "bin", "x86_64-linux")
	if err := os.MkdirAll(binDir, 0o750); err != nil {
		t.Fatal(err)
	}
	lualatex := filepath.Join(binDir, "lualatex")
	if err := os.WriteFile(lualatex, []byte("#!/bin/sh\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	paths, err := config.ResolvePaths("linux", func(k string) string {
		if k == "RECTO_HOME" {
			return filepath.Join(t.TempDir(), "data")
		}
		return ""
	}, "")
	if err != nil {
		t.Fatal(err)
	}

	// 1. RECTO_TEX_ROOT override
	tc, err := bootstrap.EnsureToolchain(context.Background(), bootstrap.EnsureOptions{
		Paths:  paths,
		Mode:   manifest.ToolchainManaged,
		Getenv: func(k string) string { if k == "RECTO_TEX_ROOT" { return sysRoot }; return "" },
	})
	if err != nil {
		t.Fatalf("EnsureToolchain(RECTO_TEX_ROOT) error: %v", err)
	}
	if tc.Kind != "override" || tc.BinDir != binDir {
		t.Fatalf("unexpected override toolchain: %+v", tc)
	}

	// 2. System mode with LookPath + ReadOnlyCheck hook
	tcSys, err := bootstrap.EnsureToolchain(context.Background(), bootstrap.EnsureOptions{
		Paths:        paths,
		Mode:         manifest.ToolchainSystem,
		UseSystemTeX: true,
		LookPath:     func(name string) (string, error) { return lualatex, nil },
		IsWritable:   func(string) bool { return false },
	})
	if err != nil {
		t.Fatalf("EnsureToolchain(system) error: %v", err)
	}
	if tcSys.Kind != "system" || !tcSys.ReadOnly {
		t.Fatalf("expected system read-only toolchain, got %+v", tcSys)
	}
}
