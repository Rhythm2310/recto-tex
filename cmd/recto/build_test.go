package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Rhythm2310/recto-tex/pkg/manifest"
)

func buildMockTexBinDir(t *testing.T, repoSubdir, scenario string) (texRoot string, envFn func(string) string) {
	t.Helper()
	texRoot = t.TempDir()
	binDir := filepath.Join(texRoot, "bin", "mock")
	if err := os.MkdirAll(binDir, 0o750); err != nil {
		t.Fatal(err)
	}
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	lualatexOut := filepath.Join(binDir, "lualatex"+ext)
	// #nosec G204 -- compiles local testdata mocktex helper into t.TempDir().
	cmd := exec.Command("go", "build", "-o", lualatexOut, "../../internal/engine/testdata/mocktex")
	cmd.Dir = repoSubdir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build mocktex: %v\n%s", err, string(out))
	}

	stateDir := t.TempDir()
	rectoHome := filepath.Join(t.TempDir(), "recto-home")
	t.Setenv("RECTO_MOCK_SCENARIO", scenario)
	t.Setenv("RECTO_MOCK_STATE_DIR", stateDir)

	return texRoot, func(k string) string {
		switch k {
		case "RECTO_HOME":
			return rectoHome
		default:
			return ""
		}
	}
}

func TestBuildCommandSuccessJSONAndErrors(t *testing.T) {
	projDir := t.TempDir()
	entry := filepath.Join(projDir, "main.tex")
	if err := os.WriteFile(entry, []byte("\\documentclass{article}\n\\begin{document}\n\\badcmd\n\\end{document}\n"), 0o600); err != nil {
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

	// 1. Happy path build prints single-line Pressroom Lunar success summary.
	texRoot, envFn := buildMockTexBinDir(t, origWD, "1-pass")
	var stdout, stderr bytes.Buffer
	code := Execute(context.Background(), []string{"build", "--tex-root", texRoot, "--no-color"}, envFn, strings.NewReader(""), &stdout, &stderr)
	if code != manifest.ExitCodeOK {
		t.Fatalf("build exit code = %d, want 0 (stderr=%s)", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Built main.pdf (1 page, 1 pass,") {
		t.Fatalf("expected single-line build summary, got %q", stdout.String())
	}
	if _, err := os.Stat(filepath.Join(projDir, "main.pdf")); err != nil {
		t.Fatalf("expected main.pdf in project dir: %v", err)
	}

	// 2. --json emits valid JSON BuildReport to stdout.
	stdout.Reset()
	stderr.Reset()
	texRoot2, envFn2 := buildMockTexBinDir(t, origWD, "3-pass-toc")
	code = Execute(context.Background(), []string{"build", "--tex-root", texRoot2, "--json", "--output", "dist/out.pdf"}, envFn2, strings.NewReader(""), &stdout, &stderr)
	if code != manifest.ExitCodeOK {
		t.Fatalf("build --json exit code = %d, want 0 (stderr=%s)", code, stderr.String())
	}
	var report map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("invalid build --json output: %v\n%s", err, stdout.String())
	}
	if report["success"] != true || report["passes"] != float64(3) || report["pages"] != float64(1) {
		t.Fatalf("unexpected JSON report: %+v", report)
	}

	// 3. Compilation error renders Rust diagnostic card and exits 1.
	stdout.Reset()
	stderr.Reset()
	texRootErr, envFnErr := buildMockTexBinDir(t, origWD, "tex-error")
	code = Execute(context.Background(), []string{"build", "--tex-root", texRootErr, "--no-color"}, envFnErr, strings.NewReader(""), &stdout, &stderr)
	if code != manifest.ExitCodeCompile {
		t.Fatalf("tex-error exit code = %d, want %d", code, manifest.ExitCodeCompile)
	}
	if !strings.Contains(stderr.String(), "error[E0101]:") {
		t.Fatalf("expected error[E0101] diagnostic card on stderr, got:\n%s", stderr.String())
	}

	// 4. --strict promotes overfull box warning to exit 1.
	stdout.Reset()
	stderr.Reset()
	texRootStrict, envFnStrict := buildMockTexBinDir(t, origWD, "strict-warning")
	code = Execute(context.Background(), []string{"build", "--tex-root", texRootStrict, "--strict", "--no-color"}, envFnStrict, strings.NewReader(""), &stdout, &stderr)
	if code != manifest.ExitCodeCompile {
		t.Fatalf("--strict exit code = %d, want %d (stderr=%s)", code, manifest.ExitCodeCompile, stderr.String())
	}

	// 5. Oscillation exits 4.
	stdout.Reset()
	stderr.Reset()
	texRootOsc, envFnOsc := buildMockTexBinDir(t, origWD, "oscillate")
	code = Execute(context.Background(), []string{"build", "--tex-root", texRootOsc, "--no-color"}, envFnOsc, strings.NewReader(""), &stdout, &stderr)
	if code != manifest.ExitCodeConvergence {
		t.Fatalf("oscillate exit code = %d, want %d (stderr=%s)", code, manifest.ExitCodeConvergence, stderr.String())
	}
}
