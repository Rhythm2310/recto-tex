package scaffold_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Rhythm2310/recto-tex/internal/config"
	"github.com/Rhythm2310/recto-tex/internal/scaffold"
	"github.com/Rhythm2310/recto-tex/pkg/manifest"
)

func TestGenerateAllFourTemplatesValidatesConfigAndJSON(t *testing.T) {
	templates := []struct {
		name      string
		wantClass string
	}{
		{"article", `\documentclass[11pt]{article}`},
		{"report", `\documentclass[11pt]{report}`},
		{"thesis", `\documentclass[12pt,oneside]{book}`},
		{"beamer", `\documentclass{beamer}`},
	}

	for _, tc := range templates {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "proj-"+tc.name)
			res, err := scaffold.Generate(scaffold.Options{
				Dir:      dir,
				Template: tc.name,
			})
			if err != nil {
				t.Fatalf("Generate(%s) error: %v", tc.name, err)
			}
			if len(res.Created) < 5 {
				t.Fatalf("expected >=5 created files, got %v", res.Created)
			}

			// 1. main.tex uses expected class, fontspec, microtype, hyperref, biblatex
			// #nosec G304 -- reading generated test file inside t.TempDir().
			mainTex, err := os.ReadFile(filepath.Join(dir, "main.tex"))
			if err != nil {
				t.Fatal(err)
			}
			text := string(mainTex)
			for _, sub := range []string{tc.wantClass, "fontspec", "microtype", "hyperref", "biblatex"} {
				if !strings.Contains(text, sub) {
					t.Fatalf("template %s main.tex missing %q", tc.name, sub)
				}
			}

			// 2. recto.toml loads & validates cleanly
			loaded, err := config.LoadProject(config.LoadOptions{WorkDir: dir})
			if err != nil || !loaded.HasConfig || loaded.Config.Project.Entry != "main.tex" {
				t.Fatalf("generated recto.toml invalid: err=%v loaded=%+v", err, loaded)
			}

			// 3. .vscode/settings.json is valid JSON
			// #nosec G304 -- reading generated test file inside t.TempDir().
			vsBytes, err := os.ReadFile(filepath.Join(dir, ".vscode", "settings.json"))
			if err != nil {
				t.Fatal(err)
			}
			var parsed map[string]any
			if err := json.Unmarshal(vsBytes, &parsed); err != nil {
				t.Fatalf("invalid .vscode/settings.json: %v", err)
			}

			// 4. references.bib and .gitignore exist
			for _, f := range []string{"references.bib", ".gitignore"} {
				if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
					t.Fatalf("expected %s: %v", f, err)
				}
			}
		})
	}
}

func TestGenerateForceNoVSCodeAndInvalidTemplate(t *testing.T) {
	dir := t.TempDir()
	mainPath := filepath.Join(dir, "main.tex")
	if err := os.WriteFile(mainPath, []byte("% custom"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Without --force, existing main.tex is preserved (or fails/skips cleanly; Force=false skips existing)
	if _, err := scaffold.Generate(scaffold.Options{
		Dir:      dir,
		Template: "article",
		NoVSCode: true,
	}); err != nil {
		t.Fatalf("Generate(NoVSCode) error: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".vscode", "settings.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("did not expect .vscode/settings.json with NoVSCode=true")
	}
	// #nosec G304 -- reading file inside t.TempDir().
	got, _ := os.ReadFile(mainPath)
	if string(got) != "% custom" {
		t.Fatalf("expected existing main.tex preserved without Force, got %q", string(got))
	}

	// Force=true overwrites
	if _, err := scaffold.Generate(scaffold.Options{
		Dir:      dir,
		Template: "article",
		Force:    true,
		NoVSCode: true,
	}); err != nil {
		t.Fatal(err)
	}
	// #nosec G304 -- reading file inside t.TempDir().
	got2, _ := os.ReadFile(mainPath)
	if string(got2) == "% custom" {
		t.Fatal("expected Force=true to overwrite existing main.tex")
	}

	// Invalid template -> ErrCLI
	_, err := scaffold.Generate(scaffold.Options{Dir: t.TempDir(), Template: "unknown"})
	if !errors.Is(err, manifest.ErrCLI) {
		t.Fatalf("expected ErrCLI for unknown template, got %v", err)
	}
}
