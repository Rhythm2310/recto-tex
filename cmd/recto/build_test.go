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
	// #nosec G304 -- copies compiled mocktex helper into t.TempDir().
	binBytes, err := os.ReadFile(filepath.Clean(lualatexOut))
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"tlmgr", "luaotfload-tool", "biber", "bibtex", "makeindex"} {
		dst := filepath.Join(binDir, tool+ext)
		// #nosec G306,G703 -- mock test executable requires 0750 inside t.TempDir().
		if err := os.WriteFile(filepath.Clean(dst), binBytes, 0o750); err != nil {
			t.Fatal(err)
		}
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

func TestBuildAutoResolvesPackagesFontsAndGuardsOfflineFrozen(t *testing.T) {
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	// 1. Missing tikz.sty -> auto-installs pgf, retries, updates recto.lock
	proj1 := t.TempDir()
	_ = os.WriteFile(filepath.Join(proj1, "main.tex"), []byte("\\documentclass{article}\n\\usepackage{tikz}\n\\begin{document}x\\end{document}\n"), 0o600)
	if err := os.Chdir(proj1); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(origWD) }()

	texRoot1, envFn1 := buildMockTexBinDir(t, origWD, "missing-sty")
	var stdout, stderr bytes.Buffer
	code := Execute(context.Background(), []string{"build", "--tex-root", texRoot1, "--no-color"}, envFn1, strings.NewReader(""), &stdout, &stderr)
	if code != manifest.ExitCodeOK {
		t.Fatalf("missing-sty build exit code = %d, want 0 (stdout=%s stderr=%s)", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), "Installed pgf") || !strings.Contains(stdout.String(), "Built main.pdf") {
		t.Fatalf("expected install notice and build summary, got %q", stdout.String())
	}
	if _, err := os.Stat(filepath.Join(proj1, "recto.lock")); err != nil {
		t.Fatalf("expected recto.lock written after auto-install: %v", err)
	}

	// 2. Missing fontspec font -> auto-installs libertinus-fonts + runs luaotfload-tool --update
	proj2 := t.TempDir()
	_ = os.WriteFile(filepath.Join(proj2, "main.tex"), []byte("\\documentclass{article}\n\\setmainfont{Libertinus Serif}\n"), 0o600)
	if err := os.Chdir(proj2); err != nil {
		t.Fatal(err)
	}
	texRoot2, envFn2 := buildMockTexBinDir(t, origWD, "missing-font")
	stdout.Reset()
	stderr.Reset()
	code = Execute(context.Background(), []string{"build", "--tex-root", texRoot2, "--no-color"}, envFn2, strings.NewReader(""), &stdout, &stderr)
	if code != manifest.ExitCodeOK {
		t.Fatalf("missing-font build exit code = %d, want 0 (stdout=%s stderr=%s)", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), "libertinus-fonts") || !strings.Contains(stdout.String(), "updated font index") {
		t.Fatalf("expected font install & font index update notice, got %q", stdout.String())
	}

	// 3. Unresolvable typo -> exit 3 (E0302)
	texRootTypo, envFnTypo := buildMockTexBinDir(t, origWD, "missing-typo")
	stdout.Reset()
	stderr.Reset()
	code = Execute(context.Background(), []string{"build", "--tex-root", texRootTypo, "--no-color"}, envFnTypo, strings.NewReader(""), &stdout, &stderr)
	if code != manifest.ExitCodeBootstrap {
		t.Fatalf("missing-typo exit code = %d, want %d (stderr=%s)", code, manifest.ExitCodeBootstrap, stderr.String())
	}

	// 4. --offline -> exit 3 (E0301)
	texRootOff, envFnOff := buildMockTexBinDir(t, origWD, "missing-sty")
	stdout.Reset()
	stderr.Reset()
	code = Execute(context.Background(), []string{"build", "--tex-root", texRootOff, "--offline", "--no-color"}, envFnOff, strings.NewReader(""), &stdout, &stderr)
	if code != manifest.ExitCodeBootstrap {
		t.Fatalf("--offline exit code = %d, want %d (stderr=%s)", code, manifest.ExitCodeBootstrap, stderr.String())
	}

	// 5. --frozen -> exit 3 (E0303)
	_ = os.WriteFile(filepath.Join(proj2, "recto.lock"), []byte("schema = 1\ntinytex_version = \"v2026.12\"\ntexlive_year = 2026\nrepository = \"https://mirror.ctan.org/systems/texlive/tlnet\"\n"), 0o600)
	texRootFrz, envFnFrz := buildMockTexBinDir(t, origWD, "missing-sty")
	stdout.Reset()
	stderr.Reset()
	code = Execute(context.Background(), []string{"build", "--tex-root", texRootFrz, "--frozen", "--no-color"}, envFnFrz, strings.NewReader(""), &stdout, &stderr)
	if code != manifest.ExitCodeBootstrap {
		t.Fatalf("--frozen exit code = %d, want %d (stderr=%s)", code, manifest.ExitCodeBootstrap, stderr.String())
	}
}
