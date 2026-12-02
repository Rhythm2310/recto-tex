package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Rhythm2310/recto-tex/pkg/manifest"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}

func TestInitCommandTemplatesFlagsAndValidation(t *testing.T) {
	targetDir := filepath.Join(t.TempDir(), "my-thesis")
	var stdout, stderr bytes.Buffer

	// 1. Scaffold thesis template into explicit directory.
	code := Execute(
		context.Background(),
		[]string{"init", targetDir, "--template", "thesis", "--no-color"},
		func(string) string { return "" },
		strings.NewReader(""),
		&stdout,
		&stderr,
	)
	if code != manifest.ExitCodeOK {
		t.Fatalf("init --template thesis exit = %d, want 0 (stderr=%s)", code, stderr.String())
	}
	for _, rel := range []string{"main.tex", "references.bib", "recto.toml", ".gitignore", filepath.Join(".vscode", "settings.json")} {
		if _, err := os.Stat(filepath.Join(targetDir, rel)); err != nil {
			t.Fatalf("expected scaffolded file %q: %v", rel, err)
		}
	}

	// 2. Re-running without --force preserves existing files and reports skipped items.
	stdout.Reset()
	stderr.Reset()
	code = Execute(
		context.Background(),
		[]string{"init", targetDir, "--template", "beamer", "--no-color"},
		func(string) string { return "" },
		strings.NewReader(""),
		&stdout,
		&stderr,
	)
	if code != manifest.ExitCodeOK {
		t.Fatalf("init existing dir without --force exit = %d, want 0 (stderr=%s)", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Skipped main.tex") {
		t.Fatalf("expected Skipped main.tex notice, got:\n%s", stdout.String())
	}
	// #nosec G304 -- reads main.tex inside t.TempDir().
	beforeForce, err := os.ReadFile(filepath.Join(targetDir, "main.tex"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(beforeForce), "beamer") {
		t.Fatalf("expected non-forced init to preserve existing thesis main.tex")
	}

	// 3. --force --no-vscode overwrites main.tex cleanly.
	stdout.Reset()
	stderr.Reset()
	code = Execute(
		context.Background(),
		[]string{"init", targetDir, "--template", "beamer", "--force", "--no-vscode", "--no-color"},
		func(string) string { return "" },
		strings.NewReader(""),
		&stdout,
		&stderr,
	)
	if code != manifest.ExitCodeOK {
		t.Fatalf("init --force --no-vscode exit = %d, want 0 (stderr=%s)", code, stderr.String())
	}
	// #nosec G304 -- reads main.tex inside t.TempDir().
	texBytes, err := os.ReadFile(filepath.Join(targetDir, "main.tex"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(texBytes), `\documentclass`) || !strings.Contains(string(texBytes), `beamer`) {
		t.Fatalf("expected overwritten beamer main.tex, got:\n%s", string(texBytes))
	}

	// 4. Invalid template returns ExitCodeUsage (2).
	stdout.Reset()
	stderr.Reset()
	code = Execute(
		context.Background(),
		[]string{"init", t.TempDir(), "--template", "unknown", "--no-color"},
		func(string) string { return "" },
		strings.NewReader(""),
		&stdout,
		&stderr,
	)
	if code != manifest.ExitCodeUsage {
		t.Fatalf("init invalid template exit = %d, want %d", code, manifest.ExitCodeUsage)
	}
}

func TestWatchCommandInitialBuildRebuildOnSaveAndCancel(t *testing.T) {
	projDir := t.TempDir()
	mainTex := filepath.Join(projDir, "main.tex")
	if err := os.WriteFile(mainTex, []byte("\\documentclass{article}\n\\begin{document}\nHello 1\n\\end{document}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(projDir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(origWD) }()

	texRoot, envFn := buildMockTexBinDir(t, origWD, "1-pass")

	watchCtx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var stdout, stderr syncBuffer
	doneCh := make(chan int, 1)
	go func() {
		doneCh <- Execute(
			watchCtx,
			[]string{"watch", "--tex-root", texRoot, "--debounce", "25ms", "--no-color"},
			envFn,
			strings.NewReader(""),
			&stdout,
			&stderr,
		)
	}()

	waitForBuiltCount := func(want int) {
		t.Helper()
		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			if strings.Count(stdout.String(), "Built main.pdf") >= want {
				return
			}
			select {
			case code := <-doneCh:
				t.Fatalf("watch exited early with code %d (stdout=%s, stderr=%s)", code, stdout.String(), stderr.String())
			case <-time.After(20 * time.Millisecond):
			}
		}
		t.Fatalf("timed out waiting for %d Built main.pdf lines (stdout=%s, stderr=%s)", want, stdout.String(), stderr.String())
	}

	// Wait for initial build.
	waitForBuiltCount(1)

	// Trigger a real filesystem modification to main.tex to exercise fsnotify + debouncer + rebuild.
	if err := os.WriteFile(mainTex, []byte("\\documentclass{article}\n\\begin{document}\nHello 2\n\\end{document}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	waitForBuiltCount(2)

	cancel()
	select {
	case code := <-doneCh:
		if code != manifest.ExitCodeInterrupted {
			t.Fatalf("watch exit code on cancel = %d, want %d (stderr=%s)", code, manifest.ExitCodeInterrupted, stderr.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for watch to shut down on cancel")
	}
}
