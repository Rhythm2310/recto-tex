package engine_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Rhythm2310/recto-tex/internal/bootstrap"
	"github.com/Rhythm2310/recto-tex/internal/engine"
	"github.com/Rhythm2310/recto-tex/pkg/manifest"
)

var compiledMockTexBin string

func TestMain(m *testing.M) {
	tmpDir, err := os.MkdirTemp("", "recto-mocktex-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "create temp dir: %v\n", err)
		os.Exit(1)
	}
	binName := "mocktex"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	compiledMockTexBin = filepath.Join(tmpDir, binName)
	// #nosec G204 -- compiles local testdata mocktex helper once in TestMain.
	cmd := exec.Command("go", "build", "-o", compiledMockTexBin, "./testdata/mocktex")
	if out, buildErr := cmd.CombinedOutput(); buildErr != nil {
		fmt.Fprintf(os.Stderr, "build mocktex: %v\n%s\n", buildErr, string(out))
		_ = os.RemoveAll(tmpDir)
		os.Exit(1)
	}

	code := m.Run()
	_ = os.RemoveAll(tmpDir)
	os.Exit(code)
}

func installMockToolchain(t *testing.T, scenario string) (bootstrap.Toolchain, string) {
	t.Helper()
	binDir := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(binDir, 0o750); err != nil {
		t.Fatal(err)
	}
	// #nosec G304 -- copies compiled test binary from TestMain temp dir.
	binBytes, err := os.ReadFile(filepath.Clean(compiledMockTexBin))
	if err != nil {
		t.Fatal(err)
	}
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	for _, tool := range []string{"lualatex", "biber", "bibtex", "makeindex"} {
		dst := filepath.Join(binDir, tool+ext)
		// #nosec G306 -- mock test executable requires 0750 permissions on Unix.
		if err := os.WriteFile(dst, binBytes, 0o750); err != nil {
			t.Fatal(err)
		}
	}

	stateDir := t.TempDir()
	t.Setenv("RECTO_MOCK_SCENARIO", scenario)
	t.Setenv("RECTO_MOCK_STATE_DIR", stateDir)

	return bootstrap.Toolchain{
		Kind:         "managed",
		Root:         filepath.Dir(binDir),
		BinDir:       binDir,
		TexmfVarDir:  t.TempDir(),
		LuaLaTeXPath: filepath.Join(binDir, "lualatex"+ext),
	}, stateDir
}

func copyFile(src, dst string) error {
	// #nosec G304 -- helper for copying static mock binary.
	in, err := os.Open(filepath.Clean(src))
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	// #nosec G304 -- dst is inside t.TempDir().
	out, err := os.OpenFile(filepath.Clean(dst), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o750)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

var _ = copyFile

func TestEngineMultiPassScenarios(t *testing.T) {
	tests := []struct {
		name       string
		scenario   string
		maxPasses  int
		wantPasses int
		wantPages  int
		wantErr    error
		setup      func(t *testing.T, root string)
	}{
		{
			name:       "1-pass simple build",
			scenario:   "1-pass",
			maxPasses:  6,
			wantPasses: 1,
			wantPages:  1,
		},
		{
			name:       "3-pass TOC convergence",
			scenario:   "3-pass-toc",
			maxPasses:  6,
			wantPasses: 3,
			wantPages:  1,
		},
		{
			name:       "biblatex and biber cycle",
			scenario:   "biber-cycle",
			maxPasses:  6,
			wantPasses: 3,
			wantPages:  3,
			setup: func(t *testing.T, root string) {
				_ = os.WriteFile(filepath.Join(root, "refs.bib"), []byte("@article{k1, title={A}}\n"), 0o600)
			},
		},
		{
			name:       "classic bibtex cycle",
			scenario:   "bibtex-cycle",
			maxPasses:  6,
			wantPasses: 3,
			wantPages:  1,
			setup: func(t *testing.T, root string) {
				_ = os.WriteFile(filepath.Join(root, "refs.bib"), []byte("@article{k1, title={A}}\n"), 0o600)
			},
		},
		{
			name:       "makeindex cycle",
			scenario:   "makeindex-cycle",
			maxPasses:  6,
			wantPasses: 3,
			wantPages:  1,
		},
		{
			name:       "subdir include skeleton mirroring",
			scenario:   "subdir-include",
			maxPasses:  6,
			wantPasses: 1,
			wantPages:  1,
			setup: func(t *testing.T, root string) {
				_ = os.MkdirAll(filepath.Join(root, "chapters"), 0o750)
				_ = os.WriteFile(filepath.Join(root, "chapters", "a.tex"), []byte("\\section{A}\n"), 0o600)
			},
		},
		{
			name:      "period-2 oscillation detected E0402",
			scenario:  "oscillate",
			maxPasses: 6,
			wantErr:   manifest.ErrOscillation,
		},
		{
			name:      "max_passes exceeded E0401",
			scenario:  "never-converge",
			maxPasses: 3,
			wantErr:   manifest.ErrNonConvergence,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			entry := filepath.Join(root, "main.tex")
			if err := os.WriteFile(entry, []byte("\\documentclass{article}\n\\begin{document}Hi\\end{document}\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if tc.setup != nil {
				tc.setup(t, root)
			}

			tcBin, _ := installMockToolchain(t, tc.scenario)
			res, err := engine.Build(context.Background(), engine.BuildOptions{
				ProjectRoot: root,
				EntryTex:    entry,
				Toolchain:   tcBin,
				SyncTeX:     true,
				MaxPasses:   tc.maxPasses,
			})

			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("expected error %v, got %v", tc.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Build() unexpected error: %v", err)
			}
			if res.Passes != tc.wantPasses {
				t.Fatalf("Passes = %d, want %d", res.Passes, tc.wantPasses)
			}
			if res.PageCount != tc.wantPages {
				t.Fatalf("PageCount = %d, want %d", res.PageCount, tc.wantPages)
			}
			if _, err := os.Stat(res.Artifacts.PDFPath); err != nil {
				t.Fatalf("expected promoted PDF: %v", err)
			}
			if _, err := os.Stat(res.Artifacts.SyncTeXPath); err != nil {
				t.Fatalf("expected promoted SyncTeX: %v", err)
			}

			// Clean workspace invariant: zero stray aux/log/fls files in source dir.
			entries, err := os.ReadDir(root)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range entries {
				name := e.Name()
				for _, ext := range []string{".aux", ".log", ".fls", ".toc", ".out", ".bbl", ".bcf", ".idx", ".ind", ".blg"} {
					if strings.HasSuffix(name, ext) {
						t.Fatalf("stray build artifact %q leaked into source directory", name)
					}
				}
			}
		})
	}
}

func TestEngineBuildCancelTerminatesSubprocessPromptly(t *testing.T) {
	root := t.TempDir()
	entry := filepath.Join(root, "main.tex")
	_ = os.WriteFile(entry, []byte("\\documentclass{article}\n"), 0o600)

	tcBin, _ := installMockToolchain(t, "sleep")
	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := engine.Build(ctx, engine.BuildOptions{
		ProjectRoot: root,
		EntryTex:    entry,
		Toolchain:   tcBin,
		MaxPasses:   6,
	})
	elapsed := time.Since(start)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded, got %v", err)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("cancellation took too long: %v", elapsed)
	}
}
