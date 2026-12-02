package bootstrap_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Rhythm2310/recto-tex/internal/bootstrap"
	"github.com/Rhythm2310/recto-tex/internal/proc"
	"github.com/Rhythm2310/recto-tex/pkg/manifest"
)

type fakeRunner struct {
	specs   []proc.Spec
	handler func(spec proc.Spec) (proc.Result, error)
}

func (f *fakeRunner) Run(_ context.Context, spec proc.Spec) (proc.Result, error) {
	f.specs = append(f.specs, spec)
	if f.handler != nil {
		return f.handler(spec)
	}
	return proc.Result{ExitCode: 0}, nil
}

func TestProvisionTinyTeXRunsExpectedCommandsAndEnv(t *testing.T) {
	binDir := filepath.Join(t.TempDir(), "bin", "x86_64-linux")
	if err := os.MkdirAll(binDir, 0o750); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"tlmgr", "luaotfload-tool"} {
		if err := os.WriteFile(filepath.Join(binDir, name), []byte(""), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	texmfVar := filepath.Join(t.TempDir(), "texmf-var")

	runner := &fakeRunner{}
	err := bootstrap.ProvisionTinyTeX(context.Background(), runner, bootstrap.ProvisionConfig{
		BinDir:      binDir,
		TexmfVarDir: texmfVar,
	})
	if err != nil {
		t.Fatalf("ProvisionTinyTeX() error: %v", err)
	}

	var cmds []string
	var sawTexmfVar bool
	for _, sp := range runner.specs {
		cmds = append(cmds, filepath.Base(sp.Path)+" "+strings.Join(sp.Args, " "))
		if filepath.Base(sp.Path) == "luaotfload-tool" {
			for _, e := range sp.Env {
				if e == "TEXMFVAR="+texmfVar {
					sawTexmfVar = true
				}
			}
		}
	}

	wantSubstrings := []string{
		"tlmgr option docfiles 0",
		"tlmgr option srcfiles 0",
		"tlmgr option autobackup 0",
		"tlmgr update --list",
		"tlmgr install luatex lualatex-math luatexbase fontspec luaotfload microtype unicode-math amsmath graphics hyperref xcolor etoolbox",
		"luaotfload-tool --update --quiet",
	}
	joined := strings.Join(cmds, "\n")
	for _, want := range wantSubstrings {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing command %q in:\n%s", want, joined)
		}
	}
	if !sawTexmfVar {
		t.Fatalf("expected TEXMFVAR=%s in luaotfload-tool env", texmfVar)
	}
}

func TestProvisionTinyTeXSwitchesToHistoricMirrorOnYearMismatch(t *testing.T) {
	binDir := filepath.Join(t.TempDir(), "bin", "windows")
	if err := os.MkdirAll(binDir, 0o750); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"tlmgr.bat", "luaotfload-tool.exe"} {
		if err := os.WriteFile(filepath.Join(binDir, name), []byte(""), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	runner := &fakeRunner{
		handler: func(spec proc.Spec) (proc.Result, error) {
			if len(spec.Args) >= 2 && spec.Args[0] == "update" && spec.Args[1] == "--list" {
				if spec.Stderr != nil {
					_, _ = spec.Stderr.Write([]byte("tlmgr: Remote repository is newer than local (2025 < 2026)\n"))
				}
				return proc.Result{ExitCode: 2}, nil
			}
			return proc.Result{ExitCode: 0}, nil
		},
	}

	err := bootstrap.ProvisionTinyTeX(context.Background(), runner, bootstrap.ProvisionConfig{
		BinDir:      binDir,
		TexmfVarDir: filepath.Join(t.TempDir(), "texmf-var"),
	})
	if err != nil {
		t.Fatalf("ProvisionTinyTeX() historic fallback error: %v", err)
	}

	var cmds []string
	for _, sp := range runner.specs {
		cmds = append(cmds, filepath.Base(sp.Path)+" "+strings.Join(sp.Args, " "))
	}
	joined := strings.Join(cmds, "\n")
	if !strings.Contains(joined, "option repository https://ftp.math.utah.edu/pub/tex/historic/systems/texlive/2025/tlnet-final") {
		t.Fatalf("expected historic repository switch in:\n%s", joined)
	}
}

func TestProvisionTinyTeXReturnsBootstrapErrorOnInstallFailure(t *testing.T) {
	binDir := filepath.Join(t.TempDir(), "bin", "x86_64-linux")
	if err := os.MkdirAll(binDir, 0o750); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(binDir, "tlmgr"), []byte(""), 0o600)

	runner := &fakeRunner{
		handler: func(spec proc.Spec) (proc.Result, error) {
			if len(spec.Args) > 0 && spec.Args[0] == "install" {
				return proc.Result{ExitCode: 1}, nil
			}
			return proc.Result{ExitCode: 0}, nil
		},
	}

	err := bootstrap.ProvisionTinyTeX(context.Background(), runner, bootstrap.ProvisionConfig{
		BinDir:      binDir,
		TexmfVarDir: filepath.Join(t.TempDir(), "texmf-var"),
	})
	if !errors.Is(err, manifest.ErrBootstrap) {
		t.Fatalf("expected ErrBootstrap on install failure, got %v", err)
	}
}
