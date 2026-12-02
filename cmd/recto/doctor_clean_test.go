package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Rhythm2310/recto-tex/internal/config"
	"github.com/Rhythm2310/recto-tex/pkg/manifest"
)

func TestDoctorCommandJSONAndFix(t *testing.T) {
	projDir := t.TempDir()
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(projDir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(origWD) }()

	texRoot, envFn := buildMockTexBinDir(t, origWD, "1-pass")
	paths, err := config.ResolvePaths(runtime.GOOS, envFn, "")
	if err != nil {
		t.Fatal(err)
	}

	// Create orphaned staging dir and local cache artifact.
	staleStaging := filepath.Join(paths.DataDir, "tinytex.staging-stale")
	if err := os.MkdirAll(staleStaging, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staleStaging, "partial.bin"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	localCache := filepath.Join(projDir, ".recto", "cache", "projhash")
	if err := os.MkdirAll(localCache, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(localCache, "main.aux"), []byte("auxdata"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Seed a readable luaotfload DB under Paths.TexmfVarDir.
	fontDBDir := filepath.Join(paths.TexmfVarDir, "luatex-cache", "generic", "names")
	if err := os.MkdirAll(fontDBDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fontDBDir, "luaotfload-names.lua.gz"), []byte("fontdb"), 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. JSON check output covers all 6 checks.
	var stdout, stderr bytes.Buffer
	code := Execute(
		context.Background(),
		[]string{"doctor", "--tex-root", texRoot, "--offline", "--json", "--no-color"},
		envFn,
		strings.NewReader(""),
		&stdout,
		&stderr,
	)
	if code != manifest.ExitCodeOK {
		t.Fatalf("doctor --json exit code = %d, want 0 (stderr=%s, stdout=%s)", code, stderr.String(), stdout.String())
	}

	var report doctorReport
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("decode doctor JSON: %v\nraw: %s", err, stdout.String())
	}
	if len(report.Checks) != 6 {
		t.Fatalf("doctor check count = %d, want 6", len(report.Checks))
	}
	if report.Environment.OS != runtime.GOOS || report.Environment.Arch != runtime.GOARCH {
		t.Fatalf("unexpected environment check: %+v", report.Environment)
	}
	if filepath.Clean(report.Toolchain.Root) != filepath.Clean(texRoot) {
		t.Fatalf("toolchain root = %q, want %q", report.Toolchain.Root, texRoot)
	}
	if len(report.Binaries) < 6 {
		t.Fatalf("expected 6+ binaries inspected, got %d", len(report.Binaries))
	}
	if !report.FontDB.Present {
		t.Fatalf("expected FontDB.Present=true, got %+v", report.FontDB)
	}
	if report.DiskUsage.ProjectCacheBytes == 0 {
		t.Fatalf("expected non-zero ProjectCacheBytes, got %+v", report.DiskUsage)
	}

	// 2. --fix prunes tinytex.staging-* and emits readable table output.
	stdout.Reset()
	stderr.Reset()
	code = Execute(
		context.Background(),
		[]string{"doctor", "--tex-root", texRoot, "--offline", "--fix", "--no-color"},
		envFn,
		strings.NewReader(""),
		&stdout,
		&stderr,
	)
	if code != manifest.ExitCodeOK {
		t.Fatalf("doctor --fix exit code = %d, want 0 (stderr=%s)", code, stderr.String())
	}
	if _, err := os.Stat(staleStaging); !os.IsNotExist(err) {
		t.Fatalf("expected orphaned staging dir %q to be pruned, err=%v", staleStaging, err)
	}
	outText := stdout.String()
	for _, want := range []string{"Environment", "Toolchain", "Binaries", "Font", "Disk"} {
		if !strings.Contains(outText, want) {
			t.Fatalf("expected doctor output to contain %q, got:\n%s", want, outText)
		}
	}

	// 3. Invalid --tex-root reports unhealthy state cleanly with non-zero exit code.
	stdout.Reset()
	stderr.Reset()
	missingRoot := filepath.Join(t.TempDir(), "does-not-exist")
	code = Execute(
		context.Background(),
		[]string{"doctor", "--tex-root", missingRoot, "--offline", "--json"},
		envFn,
		strings.NewReader(""),
		&stdout,
		&stderr,
	)
	if code != manifest.ExitCodeBootstrap {
		t.Fatalf("doctor missing tex-root exit code = %d, want %d (stderr=%s)", code, manifest.ExitCodeBootstrap, stderr.String())
	}
}

func TestCleanCommandDryRunDefaultAllAndPurge(t *testing.T) {
	projDir := t.TempDir()
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(projDir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(origWD) }()

	rectoHome := filepath.Join(t.TempDir(), "recto-home")
	envFn := func(k string) string {
		if k == "RECTO_HOME" {
			return rectoHome
		}
		return ""
	}
	paths, err := config.ResolvePaths(runtime.GOOS, envFn, "")
	if err != nil {
		t.Fatal(err)
	}

	projCache := filepath.Join(projDir, ".recto", "cache", "h123")
	if err := os.MkdirAll(projCache, 0o750); err != nil {
		t.Fatal(err)
	}
	projCacheFile := filepath.Join(projCache, "main.aux")
	if err := os.WriteFile(projCacheFile, []byte("aux"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(paths.CacheDir, 0o750); err != nil {
		t.Fatal(err)
	}
	pkgIdx := filepath.Join(paths.CacheDir, "pkg-index.json")
	if err := os.WriteFile(pkgIdx, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(paths.DownloadsDir, 0o750); err != nil {
		t.Fatal(err)
	}
	dlFile := filepath.Join(paths.DownloadsDir, "tinytex.tar.gz")
	if err := os.WriteFile(dlFile, []byte("tar"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(paths.TinyTeXDir, 0o750); err != nil {
		t.Fatal(err)
	}
	tinyMarker := filepath.Join(paths.TinyTeXDir, ".recto-ready")
	if err := os.WriteFile(tinyMarker, []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. --dry-run lists project cache path without deleting it.
	var stdout, stderr bytes.Buffer
	code := Execute(context.Background(), []string{"clean", "--dry-run", "--no-color"}, envFn, strings.NewReader(""), &stdout, &stderr)
	if code != manifest.ExitCodeOK {
		t.Fatalf("clean --dry-run exit = %d, want 0 (stderr=%s)", code, stderr.String())
	}
	if _, err := os.Stat(projCacheFile); err != nil {
		t.Fatalf("expected dry-run to preserve %q: %v", projCacheFile, err)
	}
	if !strings.Contains(stdout.String(), filepath.Join(".recto", "cache")) {
		t.Fatalf("expected dry-run output to mention project cache, got %q", stdout.String())
	}

	// 2. Default clean removes <project-root>/.recto/cache/ only.
	stdout.Reset()
	stderr.Reset()
	code = Execute(context.Background(), []string{"clean", "--no-color"}, envFn, strings.NewReader(""), &stdout, &stderr)
	if code != manifest.ExitCodeOK {
		t.Fatalf("clean exit = %d, want 0 (stderr=%s)", code, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(projDir, ".recto", "cache")); !os.IsNotExist(err) {
		t.Fatalf("expected project cache to be deleted, err=%v", err)
	}
	if _, err := os.Stat(pkgIdx); err != nil {
		t.Fatalf("default clean should keep pkg-index.json: %v", err)
	}
	if _, err := os.Stat(tinyMarker); err != nil {
		t.Fatalf("default clean should keep TinyTeX: %v", err)
	}

	// 3. --all removes pkg-index.json and downloads without deleting TinyTeX.
	stdout.Reset()
	stderr.Reset()
	code = Execute(context.Background(), []string{"clean", "--all", "--no-color"}, envFn, strings.NewReader(""), &stdout, &stderr)
	if code != manifest.ExitCodeOK {
		t.Fatalf("clean --all exit = %d, want 0 (stderr=%s)", code, stderr.String())
	}
	if _, err := os.Stat(pkgIdx); !os.IsNotExist(err) {
		t.Fatalf("expected pkg-index.json deleted with --all, err=%v", err)
	}
	if _, err := os.Stat(dlFile); !os.IsNotExist(err) {
		t.Fatalf("expected downloads deleted with --all, err=%v", err)
	}
	if _, err := os.Stat(tinyMarker); err != nil {
		t.Fatalf("--all without --purge-toolchain must keep TinyTeX: %v", err)
	}

	// 4. --purge-toolchain declines on "n" and deletes on "yes".
	stdout.Reset()
	stderr.Reset()
	code = Execute(context.Background(), []string{"clean", "--purge-toolchain", "--no-color"}, envFn, strings.NewReader("n\n"), &stdout, &stderr)
	if code != manifest.ExitCodeOK {
		t.Fatalf("clean --purge-toolchain (decline) exit = %d, want 0 (stderr=%s)", code, stderr.String())
	}
	if _, err := os.Stat(tinyMarker); err != nil {
		t.Fatalf("declined purge should preserve TinyTeX: %v", err)
	}

	stdout.Reset()
	stderr.Reset()
	code = Execute(context.Background(), []string{"clean", "--purge-toolchain", "--no-color"}, envFn, strings.NewReader("yes\n"), &stdout, &stderr)
	if code != manifest.ExitCodeOK {
		t.Fatalf("clean --purge-toolchain (confirm) exit = %d, want 0 (stderr=%s)", code, stderr.String())
	}
	if _, err := os.Stat(paths.TinyTeXDir); !os.IsNotExist(err) {
		t.Fatalf("confirmed purge should remove TinyTeX dir %q, err=%v", paths.TinyTeXDir, err)
	}
}
