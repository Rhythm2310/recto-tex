package resolver_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Rhythm2310/recto-tex/internal/proc"
	"github.com/Rhythm2310/recto-tex/internal/resolver"
	"github.com/Rhythm2310/recto-tex/pkg/texlog"
)

type mockProcRunner struct {
	specs   []proc.Spec
	handler func(spec proc.Spec) (proc.Result, error)
}

func (m *mockProcRunner) Run(_ context.Context, spec proc.Spec) (proc.Result, error) {
	m.specs = append(m.specs, spec)
	if m.handler != nil {
		return m.handler(spec)
	}
	return proc.Result{ExitCode: 0}, nil
}

func TestSearchDisambiguationFixtures(t *testing.T) {
	fixturesDir := filepath.Join("..", "..", "testdata", "tlmgr")

	tests := []struct {
		name     string
		fixture  string
		target   string
		kind     texlog.MissingKind
		wantPkg  string
		wantFont bool
	}{
		{
			name:     "siunitx prefers exact latex package over collection/platform/obsolete",
			fixture:  "search_siunitx.txt",
			target:   "siunitx.sty",
			kind:     texlog.MissingFile,
			wantPkg:  "siunitx",
			wantFont: false,
		},
		{
			name:     "libertinus font prefers opentype over type1 and scheme",
			fixture:  "search_font_libertinus.txt",
			target:   "Libertinus Serif",
			kind:     texlog.MissingFont,
			wantPkg:  "libertinus-fonts",
			wantFont: true,
		},
		{
			name:     "latex tree outscores generic and ignores doc-only",
			fixture:  "search_disambiguation.txt",
			target:   "foo.sty",
			kind:     texlog.MissingFile,
			wantPkg:  "foo-latex",
			wantFont: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// #nosec G304 -- reading static testdata fixture.
			raw, err := os.ReadFile(filepath.Join(fixturesDir, tc.fixture))
			if err != nil {
				t.Fatal(err)
			}
			matches := resolver.ParseSearchOutput(string(raw))
			res, ok := resolver.SelectBestPackage(matches, tc.target, tc.kind)
			if !ok {
				t.Fatalf("SelectBestPackage() returned false for %s", tc.fixture)
			}
			if res.Package != tc.wantPkg || res.Font != tc.wantFont {
				t.Fatalf("got %+v, want pkg=%q font=%v", res, tc.wantPkg, tc.wantFont)
			}
		})
	}
}

func TestSearchGlobalBuildsExactRegexQueries(t *testing.T) {
	runner := &mockProcRunner{
		handler: func(spec proc.Spec) (proc.Result, error) {
			if spec.Stdout != nil {
				_, _ = spec.Stdout.Write([]byte("pgf:\n\ttexmf-dist/tex/latex/pgf/frontendlayer/tikz.sty\n"))
			}
			return proc.Result{ExitCode: 0}, nil
		},
	}

	res, ok, err := resolver.SearchGlobal(context.Background(), runner, "/bin/tlmgr", nil, texlog.MissingFile, "tikz.sty")
	if err != nil || !ok || res.Package != "pgf" {
		t.Fatalf("SearchGlobal(file) = (%+v, %v, %v), want pgf", res, ok, err)
	}
	wantQuery := `/tikz\.sty$`
	if got := runner.specs[0].Args[len(runner.specs[0].Args)-1]; got != wantQuery {
		t.Fatalf("file query = %q, want %q", got, wantQuery)
	}
}
