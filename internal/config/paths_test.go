package config_test

import (
	"strings"
	"testing"

	"github.com/Rhythm2310/recto-tex/internal/config"
)

func normSlash(p string) string {
	return strings.ReplaceAll(p, "\\", "/")
}

func TestResolvePathsCrossPlatform(t *testing.T) {
	tests := []struct {
		name        string
		goos        string
		homeDir     string
		env         map[string]string
		wantDataDir string
	}{
		{
			name:        "linux default without XDG_DATA_HOME",
			goos:        "linux",
			homeDir:     "/home/alice",
			env:         map[string]string{},
			wantDataDir: "/home/alice/.local/share/recto",
		},
		{
			name:        "linux with XDG_DATA_HOME",
			goos:        "linux",
			homeDir:     "/home/alice",
			env:         map[string]string{"XDG_DATA_HOME": "/var/lib/xdg"},
			wantDataDir: "/var/lib/xdg/recto",
		},
		{
			name:        "darwin default",
			goos:        "darwin",
			homeDir:     "/Users/alice",
			env:         map[string]string{},
			wantDataDir: "/Users/alice/Library/Application Support/recto",
		},
		{
			name:        "windows with LOCALAPPDATA",
			goos:        "windows",
			homeDir:     `C:\Users\alice`,
			env:         map[string]string{"LOCALAPPDATA": `C:\Users\alice\AppData\Local`},
			wantDataDir: "C:/Users/alice/AppData/Local/recto",
		},
		{
			name:        "windows fallback without LOCALAPPDATA",
			goos:        "windows",
			homeDir:     `C:\Users\alice`,
			env:         map[string]string{},
			wantDataDir: "C:/Users/alice/AppData/Local/recto",
		},
		{
			name:        "RECTO_HOME overrides all platforms",
			goos:        "linux",
			homeDir:     "/home/alice",
			env:         map[string]string{"RECTO_HOME": "/tmp/custom-recto-home", "XDG_DATA_HOME": "/var/lib/xdg"},
			wantDataDir: "/tmp/custom-recto-home",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			getenv := func(k string) string { return tc.env[k] }
			p, err := config.ResolvePaths(tc.goos, getenv, tc.homeDir)
			if err != nil {
				t.Fatalf("ResolvePaths() unexpected error: %v", err)
			}
			if got := normSlash(p.DataDir); got != tc.wantDataDir {
				t.Fatalf("DataDir = %q, want %q", got, tc.wantDataDir)
			}
			if got := normSlash(p.TinyTeXDir); got != tc.wantDataDir+"/tinytex" {
				t.Fatalf("TinyTeXDir = %q, want %q", got, tc.wantDataDir+"/tinytex")
			}
			if got := normSlash(p.TexmfVarDir); got != tc.wantDataDir+"/texmf-var" {
				t.Fatalf("TexmfVarDir = %q, want %q", got, tc.wantDataDir+"/texmf-var")
			}
			if got := normSlash(p.CacheDir); got != tc.wantDataDir+"/cache" {
				t.Fatalf("CacheDir = %q, want %q", got, tc.wantDataDir+"/cache")
			}
			if got := normSlash(p.DownloadsDir); got != tc.wantDataDir+"/downloads" {
				t.Fatalf("DownloadsDir = %q, want %q", got, tc.wantDataDir+"/downloads")
			}
			if got := normSlash(p.BootstrapLockPath); got != tc.wantDataDir+"/bootstrap.lock" {
				t.Fatalf("BootstrapLockPath = %q, want %q", got, tc.wantDataDir+"/bootstrap.lock")
			}
			if got := normSlash(p.ToolchainMetaPath); got != tc.wantDataDir+"/toolchain.json" {
				t.Fatalf("ToolchainMetaPath = %q, want %q", got, tc.wantDataDir+"/toolchain.json")
			}
		})
	}
}
