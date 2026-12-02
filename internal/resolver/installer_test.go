package resolver_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Rhythm2310/recto-tex/internal/bootstrap"
	"github.com/Rhythm2310/recto-tex/internal/proc"
	"github.com/Rhythm2310/recto-tex/internal/resolver"
)

func TestInstallerBatchedInstallDetectsFontAndRunsLuaotfload(t *testing.T) {
	binDir := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(binDir, 0o750); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"tlmgr", "luaotfload-tool"} {
		if err := os.WriteFile(filepath.Join(binDir, name), []byte(""), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// #nosec G304 -- reading static testdata fixture.
	infoFixture, err := os.ReadFile(filepath.Join("..", "..", "testdata", "tlmgr", "info_libertinus.txt"))
	if err != nil {
		t.Fatal(err)
	}
	// #nosec G304 -- reading static testdata fixture.
	listFixture, err := os.ReadFile(filepath.Join("..", "..", "testdata", "tlmgr", "list_installed.txt"))
	if err != nil {
		t.Fatal(err)
	}

	runner := &mockProcRunner{
		handler: func(spec proc.Spec) (proc.Result, error) {
			base := filepath.Base(spec.Path)
			if base == "tlmgr" && len(spec.Args) >= 1 && spec.Args[0] == "info" {
				if spec.Stdout != nil {
					_, _ = spec.Stdout.Write(infoFixture)
				}
			}
			if base == "tlmgr" && len(spec.Args) >= 1 && spec.Args[0] == "list" {
				if spec.Stdout != nil {
					_, _ = spec.Stdout.Write(listFixture)
				}
			}
			return proc.Result{ExitCode: 0}, nil
		},
	}

	texmfVar := filepath.Join(t.TempDir(), "texmf-var")
	inst := resolver.NewInstaller(runner, bootstrap.Toolchain{
		Kind:        "managed",
		BinDir:      binDir,
		TexmfVarDir: texmfVar,
	})

	installedMap, err := inst.ListInstalled(context.Background())
	if err != nil || !installedMap["pgf"] || !installedMap["biblatex"] || installedMap["unknown"] {
		t.Fatalf("unexpected ListInstalled: map=%v err=%v", installedMap, err)
	}

	// Installing a package whose tlmgr info reveals fonts/opentype/ must trigger luaotfload-tool --update --quiet.
	results, fontUpdated, err := inst.Install(context.Background(), []string{"libertinus-fonts"}, false)
	if err != nil {
		t.Fatalf("Install() error: %v", err)
	}
	if !fontUpdated {
		t.Fatal("expected fontUpdated=true when tlmgr info lists fonts/opentype/")
	}
	if len(results) != 1 || results[0].Revision != 71804 || !results[0].Font {
		t.Fatalf("unexpected install result metadata: %+v", results)
	}

	var sawLuaotfload bool
	var sawTexmfVar bool
	for _, sp := range runner.specs {
		if filepath.Base(sp.Path) == "luaotfload-tool" && slices.Equal(sp.Args, []string{"--update", "--quiet"}) {
			sawLuaotfload = true
			for _, kv := range sp.Env {
				if kv == "TEXMFVAR="+texmfVar {
					sawTexmfVar = true
				}
			}
		}
		if filepath.Base(sp.Path) == "tlmgr" && len(sp.Args) >= 2 && sp.Args[0] == "install" {
			if !strings.Contains(strings.Join(sp.Args, " "), "libertinus-fonts") {
				t.Fatalf("unexpected install args: %v", sp.Args)
			}
		}
	}
	if !sawLuaotfload || !sawTexmfVar {
		t.Fatalf("expected luaotfload-tool --update --quiet with TEXMFVAR=%s (sawLua=%v, sawVar=%v)", texmfVar, sawLuaotfload, sawTexmfVar)
	}
}
