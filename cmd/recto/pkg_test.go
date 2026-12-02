package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Rhythm2310/recto-tex/internal/config"
	"github.com/Rhythm2310/recto-tex/pkg/manifest"
)

func TestPkgSubcommandsInstallListSearchSyncRemoveUpdate(t *testing.T) {
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	projDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(projDir, "recto.toml"), []byte("schema = 1\n[packages]\nextra = [\"booktabs\"]\n"), 0o600)
	if err := os.Chdir(projDir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(origWD) }()

	texRoot, envFn := buildMockTexBinDir(t, origWD, "1-pass")
	var stdout, stderr bytes.Buffer

	// 1. pkg install pgf libertinus-fonts -> installs & updates recto.lock
	code := Execute(context.Background(), []string{"pkg", "--tex-root", texRoot, "--no-color", "install", "pgf", "libertinus-fonts"}, envFn, strings.NewReader(""), &stdout, &stderr)
	if code != manifest.ExitCodeOK {
		t.Fatalf("pkg install exit code = %d, want 0 (stderr=%s)", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Installed pgf, libertinus-fonts (updated font index)") {
		t.Fatalf("unexpected pkg install output: %q", stdout.String())
	}

	// 2. pkg list --lock -> lists locked packages
	stdout.Reset()
	stderr.Reset()
	code = Execute(context.Background(), []string{"pkg", "--tex-root", texRoot, "--no-color", "list", "--lock"}, envFn, strings.NewReader(""), &stdout, &stderr)
	if code != manifest.ExitCodeOK || !strings.Contains(stdout.String(), "pgf") || !strings.Contains(stdout.String(), "libertinus-fonts") {
		t.Fatalf("pkg list --lock failed: code=%d out=%q err=%q", code, stdout.String(), stderr.String())
	}

	// 3. pkg list (installed)
	stdout.Reset()
	stderr.Reset()
	code = Execute(context.Background(), []string{"pkg", "--tex-root", texRoot, "--no-color", "list"}, envFn, strings.NewReader(""), &stdout, &stderr)
	if code != manifest.ExitCodeOK || !strings.Contains(stdout.String(), "pgf") {
		t.Fatalf("pkg list failed: code=%d out=%q err=%q", code, stdout.String(), stderr.String())
	}

	// 4. pkg search siunitx
	stdout.Reset()
	stderr.Reset()
	code = Execute(context.Background(), []string{"pkg", "--tex-root", texRoot, "--no-color", "search", "siunitx"}, envFn, strings.NewReader(""), &stdout, &stderr)
	if code != manifest.ExitCodeOK || !strings.Contains(stdout.String(), "siunitx") {
		t.Fatalf("pkg search failed: code=%d out=%q err=%q", code, stdout.String(), stderr.String())
	}

	// 5. pkg sync -> installs extra package booktabs from recto.toml
	stdout.Reset()
	stderr.Reset()
	code = Execute(context.Background(), []string{"pkg", "--tex-root", texRoot, "--no-color", "sync"}, envFn, strings.NewReader(""), &stdout, &stderr)
	if code != manifest.ExitCodeOK || !strings.Contains(stdout.String(), "booktabs") {
		t.Fatalf("pkg sync failed: code=%d out=%q err=%q", code, stdout.String(), stderr.String())
	}

	// 6. pkg remove libertinus-fonts -> removes from tlmgr & prunes recto.lock
	stdout.Reset()
	stderr.Reset()
	code = Execute(context.Background(), []string{"pkg", "--tex-root", texRoot, "--no-color", "remove", "libertinus-fonts"}, envFn, strings.NewReader(""), &stdout, &stderr)
	if code != manifest.ExitCodeOK {
		t.Fatalf("pkg remove failed: code=%d err=%q", code, stderr.String())
	}
	lf, ok, err := config.LoadLockfile(filepath.Join(projDir, "recto.lock"))
	if err != nil || !ok || len(lf.Packages) != 1 || lf.Packages[0].Name != "pgf" {
		t.Fatalf("expected libertinus-fonts pruned from recto.lock, got %+v (ok=%v err=%v)", lf.Packages, ok, err)
	}

	// 7. pkg update
	stdout.Reset()
	stderr.Reset()
	code = Execute(context.Background(), []string{"pkg", "--tex-root", texRoot, "--no-color", "update"}, envFn, strings.NewReader(""), &stdout, &stderr)
	if code != manifest.ExitCodeOK {
		t.Fatalf("pkg update failed: code=%d err=%q", code, stderr.String())
	}
}
