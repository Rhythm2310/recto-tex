package watcher_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Rhythm2310/recto-tex/internal/watcher"
)

func TestParseFLSInputsExcludesTexmfDistAndIncludesExternalDeps(t *testing.T) {
	projRoot := t.TempDir()
	extDir := t.TempDir()
	texRoot := t.TempDir()

	extBib := filepath.Join(extDir, "shared.bib")
	_ = os.WriteFile(extBib, []byte("@article{k, title={A}}\n"), 0o600)

	flsContent := "PWD " + projRoot + "\n" +
		"INPUT " + filepath.Join(texRoot, "texmf-dist", "tex", "latex", "base", "article.cls") + "\n" +
		"INPUT " + filepath.Join(projRoot, "main.tex") + "\n" +
		"INPUT " + extBib + "\n" +
		"OUTPUT " + filepath.Join(projRoot, ".recto", "cache", "abc", "main.aux") + "\n"

	flsPath := filepath.Join(t.TempDir(), "main.fls")
	if err := os.WriteFile(flsPath, []byte(flsContent), 0o600); err != nil {
		t.Fatal(err)
	}

	deps := watcher.ParseFLSInputs(flsPath, projRoot, texRoot)
	if len(deps) != 2 {
		t.Fatalf("expected 2 non-texmf inputs (main.tex + shared.bib), got %v", deps)
	}
}

func TestTreeWatcherWatchesNewSubdirsAndExternalFLSFiles(t *testing.T) {
	projRoot := t.TempDir()
	extDir := t.TempDir()
	extBib := filepath.Join(extDir, "global.bib")
	if err := os.WriteFile(extBib, []byte("% v1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projRoot, "main.tex"), []byte("\\documentclass{article}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	filter := watcher.NewIgnoreFilter(watcher.IgnoreOptions{
		ProjectRoot: projRoot,
		TargetPDF:   filepath.Join(projRoot, "main.pdf"),
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	events := make(chan []string, 8)
	tw, err := watcher.NewTreeWatcher(projRoot, filter, 30*time.Millisecond, func(paths []string) {
		events <- paths
	})
	if err != nil {
		t.Fatalf("NewTreeWatcher() error: %v", err)
	}
	defer func() { _ = tw.Close() }()

	flsPath := filepath.Join(t.TempDir(), "main.fls")
	_ = os.WriteFile(flsPath, []byte("INPUT "+extBib+"\n"), 0o600)
	if err := tw.SyncFLSDeps(flsPath, ""); err != nil {
		t.Fatalf("SyncFLSDeps() error: %v", err)
	}

	go tw.Run(ctx)

	// 1. Modify external .bib file -> triggers event
	if err := os.WriteFile(extBib, []byte("% v2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case batch := <-events:
		if len(batch) == 0 {
			t.Fatal("expected non-empty batch for external bib edit")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for external FLS dependency event")
	}

	// 2. Create new subdirectory and a .tex file inside it -> auto-watched
	sub := filepath.Join(projRoot, "chapters")
	if err := os.MkdirAll(sub, 0o750); err != nil {
		t.Fatal(err)
	}
	// Drain any mkdir event briefly, then write file in newly created subdir.
	select {
	case <-events:
	case <-time.After(150 * time.Millisecond):
	}
	if err := os.WriteFile(filepath.Join(sub, "ch1.tex"), []byte("\\section{1}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case batch := <-events:
		if len(batch) == 0 {
			t.Fatal("expected event for ch1.tex in newly created subdir")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for event inside newly created subdirectory")
	}
}
