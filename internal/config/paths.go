// Package config resolves Recto toolchain/data paths and loads or persists
// recto.toml and recto.lock manifests.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Paths holds the isolated user-level directories and files managed by Recto.
type Paths struct {
	DataDir           string
	TinyTeXDir        string
	TexmfVarDir       string
	CacheDir          string
	DownloadsDir      string
	BootstrapLockPath string
	ToolchainMetaPath string
}

// ResolveDefaultPaths resolves Paths for the current host OS and environment.
func ResolveDefaultPaths() (Paths, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		home = ""
	}
	return ResolvePaths(runtime.GOOS, os.Getenv, home)
}

// ResolvePaths resolves isolated Recto directories for a given OS, env lookup,
// and home directory.
func ResolvePaths(goos string, getenv func(string) string, homeDir string) (Paths, error) {
	if getenv == nil {
		getenv = func(string) string { return "" }
	}

	var dataDir string
	if override := strings.TrimSpace(getenv("RECTO_HOME")); override != "" {
		dataDir = filepath.Clean(override)
	} else {
		base, err := resolveDataBase(goos, getenv, homeDir)
		if err != nil {
			return Paths{}, err
		}
		dataDir = filepath.Join(base, "recto")
	}

	return Paths{
		DataDir:           dataDir,
		TinyTeXDir:        filepath.Join(dataDir, "tinytex"),
		TexmfVarDir:       filepath.Join(dataDir, "texmf-var"),
		CacheDir:          filepath.Join(dataDir, "cache"),
		DownloadsDir:      filepath.Join(dataDir, "downloads"),
		BootstrapLockPath: filepath.Join(dataDir, "bootstrap.lock"),
		ToolchainMetaPath: filepath.Join(dataDir, "toolchain.json"),
	}, nil
}

func resolveDataBase(goos string, getenv func(string) string, homeDir string) (string, error) {
	switch goos {
	case "windows":
		if localAppData := strings.TrimSpace(getenv("LOCALAPPDATA")); localAppData != "" {
			return filepath.Clean(localAppData), nil
		}
		if homeDir == "" {
			return "", fmt.Errorf("config: resolve windows data dir: missing LOCALAPPDATA and home directory")
		}
		return filepath.Join(homeDir, "AppData", "Local"), nil
	case "darwin":
		if homeDir == "" {
			return "", fmt.Errorf("config: resolve darwin data dir: missing home directory")
		}
		return filepath.Join(homeDir, "Library", "Application Support"), nil
	default:
		if xdg := strings.TrimSpace(getenv("XDG_DATA_HOME")); xdg != "" {
			return filepath.Clean(xdg), nil
		}
		if homeDir == "" {
			return "", fmt.Errorf("config: resolve %s data dir: missing XDG_DATA_HOME and home directory", goos)
		}
		return filepath.Join(homeDir, ".local", "share"), nil
	}
}
