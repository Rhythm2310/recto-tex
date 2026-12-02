package engine_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Rhythm2310/recto-tex/internal/engine"
	"github.com/Rhythm2310/recto-tex/pkg/manifest"
	"github.com/Rhythm2310/recto-tex/pkg/texlog"
)

func TestTrackerSinglePassAndMultiPassConvergence(t *testing.T) {
	cacheDir := t.TempDir()
	auxPath := filepath.Join(cacheDir, "main.aux")
	flsPath := filepath.Join(cacheDir, "main.fls")

	// 1-pass simple document: minimal .aux without forward-ref markers.
	if err := os.WriteFile(auxPath, []byte("\\relax \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(flsPath, []byte("OUTPUT "+auxPath+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	tr := engine.NewTracker(6)
	res, err := tr.Evaluate(1, cacheDir, "main", texlog.ParseResult{}, false)
	if err != nil {
		t.Fatalf("pass 1 simple evaluate error: %v", err)
	}
	if !res.Converged {
		t.Fatal("expected simple document without forward refs to converge in 1 pass")
	}

	// Multi-pass document with \newlabel and .toc changing on pass 2 then stabilizing on pass 3.
	cache2 := t.TempDir()
	aux2 := filepath.Join(cache2, "main.aux")
	toc2 := filepath.Join(cache2, "main.toc")
	fls2 := filepath.Join(cache2, "main.fls")
	_ = os.WriteFile(fls2, []byte("OUTPUT "+aux2+"\nOUTPUT "+toc2+"\n"), 0o600)

	tr2 := engine.NewTracker(6)
	_ = os.WriteFile(aux2, []byte("\\relax \n\\newlabel{sec:a}{{1}{1}}\n"), 0o600)
	_ = os.WriteFile(toc2, []byte("\\contentsline {section}{Intro}{1}{}\n"), 0o600)
	r1, err := tr2.Evaluate(1, cache2, "main", texlog.ParseResult{}, false)
	if err != nil || r1.Converged {
		t.Fatalf("expected pass 1 not converged for TOC doc, got converged=%v err=%v", r1.Converged, err)
	}

	// Pass 2 updates .toc page number
	_ = os.WriteFile(toc2, []byte("\\contentsline {section}{Intro}{2}{}\n"), 0o600)
	r2, err := tr2.Evaluate(2, cache2, "main", texlog.ParseResult{}, false)
	if err != nil || r2.Converged {
		t.Fatalf("expected pass 2 not converged when .toc changed, got converged=%v err=%v", r2.Converged, err)
	}

	// Pass 3 stabilizes
	r3, err := tr2.Evaluate(3, cache2, "main", texlog.ParseResult{}, false)
	if err != nil || !r3.Converged {
		t.Fatalf("expected pass 3 converged, got converged=%v err=%v", r3.Converged, err)
	}
}

func TestTrackerDetectsOscillationAndMaxPasses(t *testing.T) {
	cacheDir := t.TempDir()
	auxPath := filepath.Join(cacheDir, "main.aux")
	flsPath := filepath.Join(cacheDir, "main.fls")
	_ = os.WriteFile(flsPath, []byte("OUTPUT "+auxPath+"\n"), 0o600)

	tr := engine.NewTracker(6)
	_ = os.WriteFile(auxPath, []byte("\\newlabel{a}{{1}{1}}\n"), 0o600)
	if _, err := tr.Evaluate(1, cacheDir, "main", texlog.ParseResult{}, false); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(auxPath, []byte("\\newlabel{a}{{1}{2}}\n"), 0o600)
	if _, err := tr.Evaluate(2, cacheDir, "main", texlog.ParseResult{}, false); err != nil {
		t.Fatal(err)
	}
	// Pass 3 ping-pongs back to Pass 1 state -> E0402 oscillation
	_ = os.WriteFile(auxPath, []byte("\\newlabel{a}{{1}{1}}\n"), 0o600)
	_, err := tr.Evaluate(3, cacheDir, "main", texlog.ParseResult{}, false)
	if !errors.Is(err, manifest.ErrOscillation) {
		t.Fatalf("expected ErrOscillation (E0402), got %v", err)
	}
	if !strings.Contains(err.Error(), "main.aux") {
		t.Fatalf("expected oscillating filename in error, got %v", err)
	}

	// Max passes cap -> E0401
	trCap := engine.NewTracker(2)
	_ = os.WriteFile(auxPath, []byte("\\newlabel{a}{{1}{1}}\n"), 0o600)
	if _, err := trCap.Evaluate(1, cacheDir, "main", texlog.ParseResult{}, false); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(auxPath, []byte("\\newlabel{a}{{1}{2}}\n"), 0o600)
	_, err = trCap.Evaluate(2, cacheDir, "main", texlog.ParseResult{}, false)
	if !errors.Is(err, manifest.ErrNonConvergence) {
		t.Fatalf("expected ErrNonConvergence (E0401), got %v", err)
	}
}
