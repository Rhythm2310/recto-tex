//go:build e2e

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Rhythm2310/recto-tex/internal/bootstrap"
	"github.com/Rhythm2310/recto-tex/internal/config"
	"github.com/Rhythm2310/recto-tex/pkg/manifest"
)

func acquireE2ELock(t *testing.T) {
	t.Helper()
	paths, err := config.ResolveDefaultPaths()
	if err != nil {
		t.Fatalf("ResolveDefaultPaths: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	lock, err := bootstrap.AcquireLock(ctx, filepath.Join(paths.DataDir, "e2e.lock"), nil)
	if err != nil {
		t.Fatalf("AcquireLock(e2e.lock): %v", err)
	}
	t.Cleanup(func() {
		_ = lock.Close()
	})
}

func assertCleanCLISourceDir(t *testing.T, root string) {
	t.Helper()
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if d.Name() == ".recto" {
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		for _, ext := range []string{".aux", ".log", ".fls", ".toc", ".out", ".bbl", ".bcf", ".blg", ".run.xml", ".idx", ".ilg", ".ind"} {
			if strings.HasSuffix(name, ext) {
				t.Fatalf("stray TeX build artifact %q leaked into source directory %s", p, root)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk source dir %s: %v", root, err)
	}
}

func assertValidCLIPDF(t *testing.T, pdfPath string) {
	t.Helper()
	// #nosec G304 -- pdfPath is inside t.TempDir().
	f, err := os.Open(filepath.Clean(pdfPath))
	if err != nil {
		t.Fatalf("open PDF %s: %v", pdfPath, err)
	}
	defer func() { _ = f.Close() }()
	head := make([]byte, 5)
	n, readErr := io.ReadFull(f, head)
	if readErr != nil || n != 5 || !bytes.Equal(head, []byte("%PDF-")) {
		t.Fatalf("invalid PDF header in %s: %q (err=%v)", pdfPath, string(head[:n]), readErr)
	}
}

func copyCLIFixture(t *testing.T, name string) string {
	t.Helper()
	srcRoot := filepath.Join("..", "..", "testdata", "projects", name)
	dstRoot := t.TempDir()

	err := filepath.WalkDir(srcRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, relErr := filepath.Rel(srcRoot, p)
		if relErr != nil {
			return relErr
		}
		if rel == "." {
			return nil
		}
		target := filepath.Join(dstRoot, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o750)
		}
		// #nosec G304 -- copies static testdata project fixture into t.TempDir().
		in, openErr := os.Open(filepath.Clean(p))
		if openErr != nil {
			return openErr
		}
		defer func() { _ = in.Close() }()

		// #nosec G304 -- target is inside t.TempDir().
		out, createErr := os.OpenFile(filepath.Clean(target), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if createErr != nil {
			return createErr
		}
		if _, copyErr := io.Copy(out, in); copyErr != nil {
			_ = out.Close()
			return copyErr
		}
		return out.Close()
	})
	if err != nil {
		t.Fatalf("copy fixture %s: %v", name, err)
	}
	return dstRoot
}

func TestE2ECLILifecycle(t *testing.T) {
	if os.Getenv("RECTO_E2E") == "0" {
		t.Skip("RECTO_E2E=0; skipping live TinyTeX CLI E2E test")
	}
	acquireE2ELock(t)

	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	projDir := copyCLIFixture(t, "multifile")
	if err := os.Chdir(projDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chdir(origWD)
	})

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()

	// 1. recto build --json
	var stdout, stderr bytes.Buffer
	code := Execute(ctx, []string{"build", "--json"}, os.Getenv, strings.NewReader(""), &stdout, &stderr)
	if code != manifest.ExitCodeOK {
		t.Fatalf("build --json exit=%d, want 0 (stdout=%s stderr=%s)", code, stdout.String(), stderr.String())
	}
	var buildRep struct {
		Success bool   `json:"success"`
		PDFPath string `json:"pdf_path"`
		Pages   int    `json:"pages"`
		Passes  int    `json:"passes"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &buildRep); err != nil {
		t.Fatalf("decode build --json: %v\n%s", err, stdout.String())
	}
	if !buildRep.Success || buildRep.Pages < 2 || buildRep.Passes < 2 {
		t.Fatalf("unexpected build JSON report: %+v", buildRep)
	}
	pdfPath := filepath.Join(projDir, "main.pdf")
	assertValidCLIPDF(t, pdfPath)
	if _, err := os.Stat(filepath.Join(projDir, "main.synctex.gz")); err != nil {
		t.Fatalf("expected main.synctex.gz: %v", err)
	}
	assertCleanCLISourceDir(t, projDir)

	// 2. recto doctor --json
	stdout.Reset()
	stderr.Reset()
	code = Execute(ctx, []string{"doctor", "--json"}, os.Getenv, strings.NewReader(""), &stdout, &stderr)
	if code != manifest.ExitCodeOK {
		t.Fatalf("doctor --json exit=%d, want 0 (stdout=%s stderr=%s)", code, stdout.String(), stderr.String())
	}
	var docRep struct {
		Healthy bool `json:"healthy"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &docRep); err != nil {
		t.Fatalf("decode doctor --json: %v\n%s", err, stdout.String())
	}
	if !docRep.Healthy {
		t.Fatalf("expected doctor healthy=true, got:\n%s", stdout.String())
	}

	// 3. recto clean
	stdout.Reset()
	stderr.Reset()
	code = Execute(ctx, []string{"clean", "--no-color"}, os.Getenv, strings.NewReader(""), &stdout, &stderr)
	if code != manifest.ExitCodeOK {
		t.Fatalf("clean exit=%d, want 0 (stderr=%s)", code, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(projDir, ".recto", "cache")); !os.IsNotExist(err) {
		t.Fatalf("expected .recto/cache removed after clean, stat err=%v", err)
	}
}

func TestE2EInitAndBuild(t *testing.T) {
	if os.Getenv("RECTO_E2E") == "0" {
		t.Skip("RECTO_E2E=0; skipping live TinyTeX init+build E2E test")
	}
	acquireE2ELock(t)

	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	workDir := t.TempDir()
	if err := os.Chdir(workDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chdir(origWD)
	})

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()

	var stdout, stderr bytes.Buffer
	code := Execute(ctx, []string{"init", "--template", "article", "--no-color"}, os.Getenv, strings.NewReader(""), &stdout, &stderr)
	if code != manifest.ExitCodeOK {
		t.Fatalf("init exit=%d, want 0 (stderr=%s)", code, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = Execute(ctx, []string{"build", "--no-color"}, os.Getenv, strings.NewReader(""), &stdout, &stderr)
	if code != manifest.ExitCodeOK {
		t.Fatalf("build after init exit=%d, want 0 (stdout=%s stderr=%s)", code, stdout.String(), stderr.String())
	}
	assertValidCLIPDF(t, filepath.Join(workDir, "main.pdf"))
	assertCleanCLISourceDir(t, workDir)
}
