package resolver_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Rhythm2310/recto-tex/internal/bootstrap"
	"github.com/Rhythm2310/recto-tex/internal/config"
	"github.com/Rhythm2310/recto-tex/internal/proc"
	"github.com/Rhythm2310/recto-tex/internal/resolver"
	"github.com/Rhythm2310/recto-tex/pkg/manifest"
	"github.com/Rhythm2310/recto-tex/pkg/texlog"
)

func setupMockTlmgrToolchain(t *testing.T, handler func(proc.Spec) (proc.Result, error)) (bootstrap.Toolchain, *mockProcRunner) {
	t.Helper()
	binDir := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(binDir, 0o750); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"tlmgr", "luaotfload-tool"} {
		if err := os.WriteFile(filepath.Join(binDir, n), []byte(""), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	runner := &mockProcRunner{handler: handler}
	return bootstrap.Toolchain{
		Kind:        "managed",
		Root:        filepath.Dir(binDir),
		BinDir:      binDir,
		TexmfVarDir: filepath.Join(t.TempDir(), "texmf-var"),
	}, runner
}

func TestResolverMissingStyAndFontUpdatesLockfileAndDeduplicates(t *testing.T) {
	projRoot := t.TempDir()
	cachePath := filepath.Join(t.TempDir(), "cache", "pkg-index.json")
	tc, runner := setupMockTlmgrToolchain(t, func(spec proc.Spec) (proc.Result, error) {
		if filepath.Base(spec.Path) == "tlmgr" && len(spec.Args) >= 1 && spec.Args[0] == "info" {
			pkg := spec.Args[len(spec.Args)-1]
			if spec.Stdout != nil {
				if pkg == "libertinus-fonts" {
					_, _ = spec.Stdout.Write([]byte("revision: 71804\n  texmf-dist/fonts/opentype/libertinus/L.otf\n"))
				} else {
					_, _ = spec.Stdout.Write([]byte("revision: 73501\n  texmf-dist/tex/latex/pgf/tikz.sty\n"))
				}
			}
		}
		return proc.Result{ExitCode: 0}, nil
	})

	res := resolver.New(resolver.Options{
		ProjectRoot: projRoot,
		CachePath:   cachePath,
		Runner:      runner,
	})

	// 1. Missing tikz.sty -> Tier 1 pgf -> install + write recto.lock
	installed, retry, err := res.ResolveMissing(context.Background(), tc, []texlog.MissingResource{
		{Kind: texlog.MissingFile, Target: "tikz.sty"},
	})
	if err != nil || !retry || len(installed) != 1 || installed[0] != "pgf" {
		t.Fatalf("ResolveMissing(tikz.sty) = (%v, %v, %v)", installed, retry, err)
	}

	// Same missing target a second time in the same build must NOT retry infinitely.
	installed2, retry2, err2 := res.ResolveMissing(context.Background(), tc, []texlog.MissingResource{
		{Kind: texlog.MissingFile, Target: "tikz.sty"},
	})
	if err2 != nil || retry2 || len(installed2) != 0 {
		t.Fatalf("expected dedup no-retry on repeat missing target, got (%v, %v, %v)", installed2, retry2, err2)
	}

	// 2. Missing fontspec font -> libertinus-fonts + luaotfload-tool --update
	installedF, retryF, errF := res.ResolveMissing(context.Background(), tc, []texlog.MissingResource{
		{Kind: texlog.MissingFont, Target: "Libertinus Serif"},
	})
	if errF != nil || !retryF || len(installedF) != 1 || installedF[0] != "libertinus-fonts" {
		t.Fatalf("ResolveMissing(font) = (%v, %v, %v)", installedF, retryF, errF)
	}

	// Verify recto.lock sorted and recorded both packages
	lf, ok, err := config.LoadLockfile(filepath.Join(projRoot, "recto.lock"))
	if err != nil || !ok {
		t.Fatalf("LoadLockfile() = (%v, %v)", ok, err)
	}
	if len(lf.Packages) != 2 || lf.Packages[0].Name != "libertinus-fonts" || !lf.Packages[0].Font || lf.Packages[1].Name != "pgf" {
		t.Fatalf("unexpected recto.lock packages: %+v", lf.Packages)
	}
}

func TestResolverOfflineFrozenAndUnresolvableErrors(t *testing.T) {
	projRoot := t.TempDir()
	tc, runner := setupMockTlmgrToolchain(t, func(spec proc.Spec) (proc.Result, error) {
		// tlmgr search returns empty (not found on CTAN)
		return proc.Result{ExitCode: 0}, nil
	})

	// Offline mode fails with ErrOffline naming exact package & command when known
	offlineRes := resolver.New(resolver.Options{
		ProjectRoot: projRoot,
		Runner:      runner,
		Offline:     true,
	})
	_, _, err := offlineRes.ResolveMissing(context.Background(), tc, []texlog.MissingResource{
		{Kind: texlog.MissingFile, Target: "tikz.sty"},
	})
	if !errors.Is(err, manifest.ErrOffline) || !strings.Contains(err.Error(), "recto pkg install pgf") {
		t.Fatalf("expected ErrOffline with install hint, got %v", err)
	}

	// Frozen mode fails with ErrFrozenLockfile when package is absent from recto.lock
	_ = config.SaveLockfile(filepath.Join(projRoot, "recto.lock"), manifest.DefaultLockfile())
	frozenRes := resolver.New(resolver.Options{
		ProjectRoot: projRoot,
		Runner:      runner,
		Frozen:      true,
	})
	_, _, err = frozenRes.ResolveMissing(context.Background(), tc, []texlog.MissingResource{
		{Kind: texlog.MissingFile, Target: "tikz.sty"},
	})
	if !errors.Is(err, manifest.ErrFrozenLockfile) {
		t.Fatalf("expected ErrFrozenLockfile, got %v", err)
	}

	// Unresolvable typo fails with ErrUnresolvablePkg after 1 search
	onlineRes := resolver.New(resolver.Options{
		ProjectRoot: projRoot,
		Runner:      runner,
	})
	_, _, err = onlineRes.ResolveMissing(context.Background(), tc, []texlog.MissingResource{
		{Kind: texlog.MissingFile, Target: "nonexistent_typo_pkg.sty"},
	})
	if !errors.Is(err, manifest.ErrUnresolvablePkg) {
		t.Fatalf("expected ErrUnresolvablePkg, got %v", err)
	}
}

func TestResolverColdCISyncLockfileSingleBatch(t *testing.T) {
	projRoot := t.TempDir()
	lf := manifest.DefaultLockfile()
	lf.Packages = []manifest.LockedPackage{
		{Name: "amsmath", Revision: 1, Reason: "amsmath.sty", Font: false},
		{Name: "biblatex", Revision: 2, Reason: "biblatex.sty", Font: false},
		{Name: "libertinus-fonts", Revision: 3, Reason: "font:Libertinus Serif", Font: true},
	}
	if err := config.SaveLockfile(filepath.Join(projRoot, "recto.lock"), lf); err != nil {
		t.Fatal(err)
	}

	tc, runner := setupMockTlmgrToolchain(t, func(spec proc.Spec) (proc.Result, error) {
		if filepath.Base(spec.Path) == "tlmgr" && len(spec.Args) >= 1 && spec.Args[0] == "list" {
			// amsmath already installed; biblatex and libertinus-fonts missing
			if spec.Stdout != nil {
				_, _ = spec.Stdout.Write([]byte("i amsmath: AMS math\n"))
			}
		}
		return proc.Result{ExitCode: 0}, nil
	})

	res := resolver.New(resolver.Options{
		ProjectRoot:   projRoot,
		Runner:        runner,
		ExtraPackages: []string{"booktabs"},
	})
	installed, err := res.SyncLockfile(context.Background(), tc)
	if err != nil {
		t.Fatalf("SyncLockfile() error: %v", err)
	}
	if len(installed) != 3 {
		t.Fatalf("expected 3 batched packages installed (biblatex, booktabs, libertinus-fonts), got %v", installed)
	}

	installCalls := 0
	luaotfloadCalls := 0
	for _, sp := range runner.specs {
		if filepath.Base(sp.Path) == "tlmgr" && len(sp.Args) > 0 && sp.Args[0] == "install" {
			installCalls++
		}
		if filepath.Base(sp.Path) == "luaotfload-tool" {
			luaotfloadCalls++
		}
	}
	if installCalls != 1 || luaotfloadCalls != 1 {
		t.Fatalf("expected single-batch install=1 and luaotfload=1, got install=%d luaotfload=%d", installCalls, luaotfloadCalls)
	}
}
