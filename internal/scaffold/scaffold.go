// Package scaffold generates idiomatic LuaLaTeX starter workspaces for `recto init`.
package scaffold

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Rhythm2310/recto-tex/pkg/manifest"
)

//go:embed templates/*
var templateFS embed.FS

var validTemplates = map[string]string{
	"article": "templates/article.tex",
	"report":  "templates/report.tex",
	"thesis":  "templates/thesis.tex",
	"beamer":  "templates/beamer.tex",
}

// Options configures `recto init` workspace scaffolding.
type Options struct {
	Dir      string
	Template string
	Force    bool
	NoVSCode bool
}

// Result lists files created or skipped during scaffolding.
type Result struct {
	Created []string
	Skipped []string
}

// Generate creates starter LuaLaTeX workspace files inside opts.Dir.
func Generate(opts Options) (Result, error) {
	tmplName := strings.ToLower(strings.TrimSpace(opts.Template))
	if tmplName == "" {
		tmplName = "article"
	}
	texTemplatePath, ok := validTemplates[tmplName]
	if !ok {
		return Result{}, fmt.Errorf("%w: unknown template %q (valid: article, report, thesis, beamer)", manifest.ErrCLI, opts.Template)
	}

	dir := opts.Dir
	if dir == "" {
		var err error
		dir, err = os.Getwd()
		if err != nil {
			return Result{}, fmt.Errorf("scaffold: get working directory: %w", err)
		}
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return Result{}, fmt.Errorf("scaffold: resolve %s: %w", dir, err)
	}
	if err := os.MkdirAll(absDir, 0o750); err != nil {
		return Result{}, fmt.Errorf("scaffold: create directory %s: %w", absDir, err)
	}

	files := []struct {
		rel  string
		src  string
		skip bool
	}{
		{rel: "main.tex", src: texTemplatePath},
		{rel: "references.bib", src: "templates/references.bib"},
		{rel: "recto.toml", src: "templates/recto.toml"},
		{rel: ".gitignore", src: "templates/gitignore"},
		{rel: filepath.Join(".vscode", "settings.json"), src: "templates/vscode_settings.json", skip: opts.NoVSCode},
	}

	var res Result
	for _, f := range files {
		if f.skip {
			continue
		}
		dst := filepath.Join(absDir, f.rel)
		if !opts.Force {
			if _, statErr := os.Stat(dst); statErr == nil {
				res.Skipped = append(res.Skipped, f.rel)
				continue
			}
		}

		content, readErr := templateFS.ReadFile(f.src)
		if readErr != nil {
			return res, fmt.Errorf("scaffold: read embedded %s: %w", f.src, readErr)
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
			return res, fmt.Errorf("scaffold: create parent dir for %s: %w", dst, err)
		}
		// #nosec G304,G703 -- dst is a fixed template path inside resolved target directory.
		if err := os.WriteFile(filepath.Clean(dst), content, 0o600); err != nil {
			return res, fmt.Errorf("scaffold: write %s: %w", dst, err)
		}
		res.Created = append(res.Created, f.rel)
	}

	return res, nil
}
