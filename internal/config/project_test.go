package config_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Rhythm2310/recto-tex/internal/config"
	"github.com/Rhythm2310/recto-tex/pkg/manifest"
)

func TestDiscoverProjectRootAndLoadProject(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "chapters", "sec1")
	if err := os.MkdirAll(sub, 0o750); err != nil {
		t.Fatal(err)
	}

	tomlBody := `
schema = 1

[project]
entry = "thesis.tex"
output_dir = "dist"
jobname = "paper"

[build]
synctex = false
shell_escape = true
keep_logs = true
strict = true
max_passes = 8

[toolchain]
mode = "auto"
tinytex_version = "v2026.12"
repository = "https://example.org/tlnet"

[fonts]
dirs = ["./fonts"]

[packages]
extra = ["microtype", "booktabs"]

[watch]
debounce_ms = 250
ignore = ["dist/**"]
`
	if err := os.WriteFile(filepath.Join(root, "recto.toml"), []byte(tomlBody), 0o600); err != nil {
		t.Fatal(err)
	}

	loaded, err := config.LoadProject(config.LoadOptions{WorkDir: sub})
	if err != nil {
		t.Fatalf("LoadProject() unexpected error: %v", err)
	}
	if !loaded.HasConfig {
		t.Fatal("expected HasConfig=true")
	}
	if loaded.Root != root {
		t.Fatalf("Root = %q, want %q", loaded.Root, root)
	}
	if loaded.Config.Project.Entry != "thesis.tex" || loaded.Config.Project.OutputDir != "dist" || loaded.Config.Project.Jobname != "paper" {
		t.Fatalf("unexpected project section: %+v", loaded.Config.Project)
	}
	if loaded.Config.Build.SyncTeX || !loaded.Config.Build.ShellEscape || !loaded.Config.Build.KeepLogs || !loaded.Config.Build.Strict || loaded.Config.Build.MaxPasses != 8 {
		t.Fatalf("unexpected build section: %+v", loaded.Config.Build)
	}
	if loaded.Config.Toolchain.Mode != manifest.ToolchainAuto || loaded.Config.Watch.DebounceMs != 250 {
		t.Fatalf("unexpected toolchain/watch: %+v %+v", loaded.Config.Toolchain, loaded.Config.Watch)
	}
}

func TestLoadProjectDefaultsAndValidationErrors(t *testing.T) {
	emptyDir := t.TempDir()
	loaded, err := config.LoadProject(config.LoadOptions{WorkDir: emptyDir})
	if err != nil {
		t.Fatalf("LoadProject() on empty dir unexpected error: %v", err)
	}
	if loaded.HasConfig {
		t.Fatal("expected HasConfig=false when recto.toml is absent")
	}
	if loaded.Config.Build.MaxPasses != 6 || !loaded.Config.Build.SyncTeX {
		t.Fatalf("expected default build config, got %+v", loaded.Config.Build)
	}

	// Missing explicit --config must fail with ErrInvalidConfig
	_, err = config.LoadProject(config.LoadOptions{
		WorkDir:    emptyDir,
		ConfigPath: filepath.Join(emptyDir, "missing.toml"),
	})
	if !errors.Is(err, manifest.ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for missing explicit config, got %v", err)
	}

	// Unknown TOML key must fail validation
	badToml := filepath.Join(emptyDir, "bad.toml")
	if err := os.WriteFile(badToml, []byte("schema = 1\nunknown_field = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = config.LoadProject(config.LoadOptions{WorkDir: emptyDir, ConfigPath: badToml})
	if !errors.Is(err, manifest.ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for unknown TOML field, got %v", err)
	}
}

func TestSaveProjectRoundTrip(t *testing.T) {
	dir := t.TempDir()
	cfg := manifest.DefaultProjectConfig()
	cfg.Project.Entry = "main.tex"
	cfg.Packages.Extra = []string{"booktabs"}

	path := filepath.Join(dir, "recto.toml")
	if err := config.SaveProject(path, cfg); err != nil {
		t.Fatalf("SaveProject() error: %v", err)
	}
	reloaded, err := config.LoadProject(config.LoadOptions{WorkDir: dir})
	if err != nil {
		t.Fatalf("LoadProject() after SaveProject error: %v", err)
	}
	if reloaded.Config.Project.Entry != "main.tex" || len(reloaded.Config.Packages.Extra) != 1 || reloaded.Config.Packages.Extra[0] != "booktabs" {
		t.Fatalf("round-trip mismatch: %+v", reloaded.Config)
	}
}

func TestResolveEntryPrecedence(t *testing.T) {
	dir := t.TempDir()
	mainTex := filepath.Join(dir, "main.tex")
	altTex := filepath.Join(dir, "alt.tex")
	includeTex := filepath.Join(dir, "chapter.tex")

	if err := os.WriteFile(mainTex, []byte(`\documentclass{article}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(altTex, []byte(`\documentclass{report}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(includeTex, []byte(`\section{Intro}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. Explicit positional arg wins over config and auto-discovery
	cfg := manifest.DefaultProjectConfig()
	cfg.Project.Entry = "main.tex"
	got, err := config.ResolveEntry(dir, dir, "alt.tex", cfg)
	if err != nil || got != altTex {
		t.Fatalf("ResolveEntry explicit = (%q, %v), want %q", got, err, altTex)
	}

	// 2. Config entry wins over ambiguous auto-discovery
	got, err = config.ResolveEntry(dir, dir, "", cfg)
	if err != nil || got != mainTex {
		t.Fatalf("ResolveEntry config = (%q, %v), want %q", got, err, mainTex)
	}

	// 3. Ambiguous auto-discovery without config entry fails listing candidates
	cfg.Project.Entry = ""
	_, err = config.ResolveEntry(dir, dir, "", cfg)
	if !errors.Is(err, manifest.ErrEntryNotFound) {
		t.Fatalf("expected ErrEntryNotFound for ambiguous candidates, got %v", err)
	}
	if !strings.Contains(err.Error(), "main.tex") || !strings.Contains(err.Error(), "alt.tex") {
		t.Fatalf("expected candidate filenames in error message, got %v", err)
	}

	// 4. Single documentclass file succeeds (ignores chapter.tex)
	if err := os.Remove(altTex); err != nil {
		t.Fatal(err)
	}
	got, err = config.ResolveEntry(dir, dir, "", cfg)
	if err != nil || got != mainTex {
		t.Fatalf("ResolveEntry auto = (%q, %v), want %q", got, err, mainTex)
	}
}
