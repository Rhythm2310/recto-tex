package resolver

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/Rhythm2310/recto-tex/internal/proc"
	"github.com/Rhythm2310/recto-tex/pkg/manifest"
	"github.com/Rhythm2310/recto-tex/pkg/texlog"
)

// SearchMatch represents a candidate package and its matching file paths from
// `tlmgr search --global --file`.
type SearchMatch struct {
	Package string
	Paths   []string
}

var platformPkgSuffixes = []string{
	".win32", ".windows", ".x86_64-linux", ".x86_64-linuxmusl",
	".aarch64-linux", ".universal-darwin", ".x86_64-darwin",
	".arm64-darwin", ".amd64-freebsd", ".i386-linux",
}

// SearchGlobal queries CTAN via `tlmgr search --global --file` and selects the
// highest-scoring non-collection package.
func SearchGlobal(
	ctx context.Context,
	runner proc.Runner,
	tlmgrPath string,
	env []string,
	kind texlog.MissingKind,
	target string,
) (Resolution, bool, error) {
	query := buildSearchPattern(kind, target)
	if query == "" {
		return Resolution{}, false, nil
	}

	var out bytes.Buffer
	res, err := runner.Run(ctx, proc.Spec{
		Path:   tlmgrPath,
		Args:   []string{"search", "--global", "--file", query},
		Env:    env,
		Stdout: &out,
		Stderr: &out,
	})
	if err != nil {
		return Resolution{}, false, manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("tlmgr search %s", target), err)
	}
	if res.ExitCode != 0 {
		return Resolution{}, false, fmt.Errorf("%w: tlmgr search exited with code %d: %s",
			manifest.ErrBootstrap, res.ExitCode, strings.TrimSpace(out.String()))
	}

	matches := ParseSearchOutput(out.String())
	best, ok := SelectBestPackage(matches, target, kind)
	return best, ok, nil
}

// ParseSearchOutput parses canonical indented `tlmgr search --global --file` output.
func ParseSearchOutput(output string) []SearchMatch {
	var matches []SearchMatch
	var cur *SearchMatch

	for _, line := range strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if strings.HasPrefix(line, "\t") || strings.HasPrefix(line, " ") {
			if cur != nil {
				cur.Paths = append(cur.Paths, strings.TrimSpace(line))
			}
			continue
		}
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "tlmgr:") || !strings.HasSuffix(trimmed, ":") {
			continue
		}
		pkg := strings.TrimSuffix(trimmed, ":")
		if pkg == "" {
			continue
		}
		matches = append(matches, SearchMatch{Package: pkg})
		cur = &matches[len(matches)-1]
	}
	return matches
}

// SelectBestPackage applies SPEC.md §4.2 deterministic disambiguation scoring.
func SelectBestPackage(matches []SearchMatch, target string, kind texlog.MissingKind) (Resolution, bool) {
	base := filepath.Base(strings.TrimSpace(target))
	baseStem := strings.TrimSuffix(base, filepath.Ext(base))

	type scored struct {
		pkg   string
		score int
		font  bool
	}
	var candidates []scored

	for _, m := range matches {
		if isIgnoredPackage(m.Package) {
			continue
		}

		nonDocPaths := filterRuntimePaths(m.Paths)
		if len(nonDocPaths) == 0 {
			continue
		}

		score := 0
		if strings.EqualFold(m.Package, baseStem) {
			score += 100
		}

		hasLatexPath := false
		hasOpenTypePath := false
		hasGenericOrBibPath := false
		hasObsoletePath := false
		hasFontAsset := kind == texlog.MissingFont

		for _, p := range nonDocPaths {
			lp := strings.ToLower(strings.ReplaceAll(p, "\\", "/"))
			if strings.Contains(lp, "texmf-dist/tex/lualatex/") || strings.Contains(lp, "texmf-dist/tex/latex/") {
				hasLatexPath = true
			}
			if strings.Contains(lp, "texmf-dist/fonts/opentype/") || strings.Contains(lp, "texmf-dist/fonts/truetype/") {
				hasOpenTypePath = true
				hasFontAsset = true
			}
			if strings.Contains(lp, "texmf-dist/fonts/type1/") {
				hasFontAsset = true
			}
			if strings.Contains(lp, "texmf-dist/tex/generic/") || strings.Contains(lp, "texmf-dist/bibtex/") {
				hasGenericOrBibPath = true
			}
			if strings.Contains(lp, "/obsolete/") {
				hasObsoletePath = true
			}
		}

		if hasLatexPath {
			score += 40
		}
		if kind == texlog.MissingFont && hasOpenTypePath {
			score += 35
		}
		if hasGenericOrBibPath {
			score += 20
		}
		if strings.Contains(m.Package, "-obsolete") || strings.Contains(m.Package, "-old") || hasObsoletePath {
			score -= 50
		}

		candidates = append(candidates, scored{
			pkg:   m.Package,
			score: score,
			font:  hasFontAsset,
		})
	}

	if len(candidates) == 0 {
		return Resolution{}, false
	}

	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].score != candidates[j].score {
			return candidates[i].score > candidates[j].score
		}
		if len(candidates[i].pkg) != len(candidates[j].pkg) {
			return len(candidates[i].pkg) < len(candidates[j].pkg)
		}
		return candidates[i].pkg < candidates[j].pkg
	})

	best := candidates[0]
	return Resolution{Package: best.pkg, Font: best.font}, true
}

func buildSearchPattern(kind texlog.MissingKind, target string) string {
	trimmed := strings.TrimSpace(target)
	if trimmed == "" {
		return ""
	}
	if kind == texlog.MissingFont {
		lower := strings.ToLower(trimmed)
		if strings.HasSuffix(lower, ".otf") || strings.HasSuffix(lower, ".ttf") {
			return "/" + regexp.QuoteMeta(filepath.Base(trimmed)) + "$"
		}
		tokens := strings.Fields(lower)
		if len(tokens) == 0 {
			return ""
		}
		return regexp.QuoteMeta(tokens[0]) + `.*\.(otf|ttf)$`
	}
	base := filepath.Base(trimmed)
	return "/" + regexp.QuoteMeta(base) + "$"
}

func isIgnoredPackage(pkg string) bool {
	if strings.HasPrefix(pkg, "collection-") || strings.HasPrefix(pkg, "scheme-") {
		return true
	}
	for _, suf := range platformPkgSuffixes {
		if strings.HasSuffix(pkg, suf) {
			return true
		}
	}
	return false
}

func filterRuntimePaths(paths []string) []string {
	var out []string
	for _, p := range paths {
		lp := strings.ToLower(strings.ReplaceAll(p, "\\", "/"))
		if strings.HasPrefix(lp, "texmf-dist/doc/") || strings.HasPrefix(lp, "texmf-dist/source/") ||
			strings.Contains(lp, "/texmf-dist/doc/") || strings.Contains(lp, "/texmf-dist/source/") {
			continue
		}
		out = append(out, p)
	}
	return out
}
