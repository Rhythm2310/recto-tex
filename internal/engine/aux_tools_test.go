package engine_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Rhythm2310/recto-tex/internal/bootstrap"
	"github.com/Rhythm2310/recto-tex/internal/engine"
	"github.com/Rhythm2310/recto-tex/internal/proc"
)

type spyRunner struct {
	specs []proc.Spec
	code  int
}

func (s *spyRunner) Run(_ context.Context, spec proc.Spec) (proc.Result, error) {
	s.specs = append(s.specs, spec)
	return proc.Result{ExitCode: s.code}, nil
}

func TestBiberTriggerChangeGuardAndErrorParsing(t *testing.T) {
	root := t.TempDir()
	cacheDir := filepath.Join(root, ".recto", "cache", "h")
	binDir := filepath.Join(t.TempDir(), "bin")
	_ = os.MkdirAll(cacheDir, 0o750)
	_ = os.MkdirAll(binDir, 0o750)
	_ = os.WriteFile(filepath.Join(binDir, "biber"), []byte(""), 0o600)
	_ = os.WriteFile(filepath.Join(root, "refs.bib"), []byte("@article{k, title={A}}\n"), 0o600)
	_ = os.WriteFile(filepath.Join(cacheDir, "paper.bcf"), []byte(`<bcf:bibdata><bcf:datasource type="file">refs.bib</bcf:datasource></bcf:bibdata><bcf:citekey>k</bcf:citekey>`), 0o600)

	ws := engine.Workspace{ProjectRoot: root, CacheDir: cacheDir, Jobname: "paper"}
	tc := bootstrap.Toolchain{BinDir: binDir}
	state := &engine.AuxToolState{}
	runner := &spyRunner{}

	// First run triggers biber
	ran, diags, err := engine.RunBibToolIfNeeded(context.Background(), runner, ws, tc, state, nil)
	if err != nil || !ran || len(diags) != 0 {
		t.Fatalf("first biber run = (ran=%v, diags=%v, err=%v)", ran, diags, err)
	}
	if len(runner.specs) != 1 || filepath.Base(runner.specs[0].Path) != "biber" {
		t.Fatalf("expected biber invocation, got %+v", runner.specs)
	}
	wantArgs := []string{"--input-directory=" + root, "--output-directory=" + cacheDir, "paper"}
	if !slices.Equal(runner.specs[0].Args, wantArgs) {
		t.Fatalf("biber args = %v, want %v", runner.specs[0].Args, wantArgs)
	}

	// Second run with unchanged .bcf and .bib skips biber
	ran2, _, err := engine.RunBibToolIfNeeded(context.Background(), runner, ws, tc, state, nil)
	if err != nil || ran2 || len(runner.specs) != 1 {
		t.Fatalf("expected second biber run skipped, ran=%v specs=%d err=%v", ran2, len(runner.specs), err)
	}

	// Modifying refs.bib triggers biber again
	_ = os.WriteFile(filepath.Join(root, "refs.bib"), []byte("@article{k, title={B}}\n"), 0o600)
	ran3, _, err := engine.RunBibToolIfNeeded(context.Background(), runner, ws, tc, state, nil)
	if err != nil || !ran3 || len(runner.specs) != 2 {
		t.Fatalf("expected biber re-run after refs.bib edit, ran=%v specs=%d err=%v", ran3, len(runner.specs), err)
	}

	// Non-zero biber exit parses .blg into E0410
	_ = os.WriteFile(filepath.Join(root, "refs.bib"), []byte("broken\n"), 0o600)
	_ = os.WriteFile(filepath.Join(cacheDir, "paper.blg"), []byte("ERROR - BibTeX subsystem: syntax error in refs.bib line 1\n"), 0o600)
	runner.code = 2
	ran4, diags4, err := engine.RunBibToolIfNeeded(context.Background(), runner, ws, tc, state, nil)
	if err == nil || !ran4 || len(diags4) == 0 || diags4[0].Code != "E0410" {
		t.Fatalf("expected E0410 on biber failure, got ran=%v diags=%+v err=%v", ran4, diags4, err)
	}
}

func TestBibtexAndMakeindexTriggersAndChangeGuards(t *testing.T) {
	root := t.TempDir()
	cacheDir := filepath.Join(root, ".recto", "cache", "h")
	binDir := filepath.Join(t.TempDir(), "bin")
	_ = os.MkdirAll(cacheDir, 0o750)
	_ = os.MkdirAll(binDir, 0o750)
	_ = os.WriteFile(filepath.Join(binDir, "bibtex"), []byte(""), 0o600)
	_ = os.WriteFile(filepath.Join(binDir, "makeindex"), []byte(""), 0o600)
	_ = os.WriteFile(filepath.Join(root, "refs.bib"), []byte("@book{b1, title={Book}}\n"), 0o600)
	_ = os.WriteFile(filepath.Join(cacheDir, "main.aux"), []byte("\\citation{b1}\n\\bibdata{refs}\n\\bibstyle{plain}\n"), 0o600)
	_ = os.WriteFile(filepath.Join(cacheDir, "main.idx"), []byte("\\indexentry{TeX}{1}\n"), 0o600)

	ws := engine.Workspace{ProjectRoot: root, CacheDir: cacheDir, Jobname: "main"}
	tc := bootstrap.Toolchain{BinDir: binDir}
	state := &engine.AuxToolState{}
	runner := &spyRunner{}

	ranBib, _, err := engine.RunBibToolIfNeeded(context.Background(), runner, ws, tc, state, nil)
	if err != nil || !ranBib || filepath.Base(runner.specs[0].Path) != "bibtex" {
		t.Fatalf("expected bibtex run, got ran=%v err=%v specs=%+v", ranBib, err, runner.specs)
	}
	if runner.specs[0].Dir != cacheDir {
		t.Fatalf("bibtex Dir = %q, want %q", runner.specs[0].Dir, cacheDir)
	}

	// Unchanged .aux/.bib skips bibtex
	ranBib2, _, err := engine.RunBibToolIfNeeded(context.Background(), runner, ws, tc, state, nil)
	if err != nil || ranBib2 {
		t.Fatalf("expected unchanged bibtex skipped, ran=%v err=%v", ranBib2, err)
	}

	// MakeIndex runs once then skips when .idx unchanged
	ranIdx, _, err := engine.RunIndexIfNeeded(context.Background(), runner, ws, tc, state)
	if err != nil || !ranIdx || filepath.Base(runner.specs[1].Path) != "makeindex" {
		t.Fatalf("expected makeindex run, got ran=%v err=%v specs=%+v", ranIdx, err, runner.specs)
	}
	ranIdx2, _, err := engine.RunIndexIfNeeded(context.Background(), runner, ws, tc, state)
	if err != nil || ranIdx2 {
		t.Fatalf("expected unchanged makeindex skipped, ran=%v err=%v", ranIdx2, err)
	}
}
