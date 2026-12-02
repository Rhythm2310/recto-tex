//go:build e2e

package engine_test

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Rhythm2310/recto-tex/internal/bootstrap"
	"github.com/Rhythm2310/recto-tex/internal/config"
	"github.com/Rhythm2310/recto-tex/internal/engine"
	"github.com/Rhythm2310/recto-tex/internal/resolver"
	"github.com/Rhythm2310/recto-tex/pkg/manifest"
)

func ensureLiveTinyTeX(t *testing.T) (config.Paths, bootstrap.Toolchain) {
	t.Helper()
	if os.Getenv("LUNA_E2E") == "0" {
		t.Skip("LUNA_E2E=0; skipping live TinyTeX E2E test")
	}

	paths, err := config.ResolveDefaultPaths()
	if err != nil {
		t.Fatalf("ResolveDefaultPaths: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	// Serialize live TinyTeX / tlmgr operations across packages when E2E tests
	// share LUNA_HOME without `go test -p 1`.
	lock, err := bootstrap.AcquireLock(ctx, filepath.Join(paths.DataDir, "e2e.lock"), nil)
	if err != nil {
		t.Fatalf("AcquireLock(e2e.lock): %v", err)
	}
	t.Cleanup(func() {
		_ = lock.Close()
	})

	tc, err := bootstrap.EnsureToolchain(ctx, bootstrap.EnsureOptions{
		Paths:          paths,
		Mode:           manifest.ToolchainManaged,
		TinyTeXVersion: manifest.DefaultTinyTeXVersion,
	})
	if err != nil {
		t.Fatalf("EnsureToolchain: %v", err)
	}
	return paths, tc
}

func copyFixtureProject(t *testing.T, name string) string {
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

func assertCleanSourceDir(t *testing.T, root string) {
	t.Helper()
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if d.Name() == ".luna" {
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		for _, ext := range []string{".aux", ".log", ".fls", ".toc", ".out", ".bbl", ".bcf", ".blg", ".run.xml", ".idx", ".ilg", ".ind", ".nav", ".snm", ".vrb", ".lof", ".lot"} {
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

func assertValidPDFAndSyncTeX(t *testing.T, pdfPath, synctexPath string) {
	t.Helper()
	// #nosec G304 -- pdfPath is produced inside t.TempDir().
	pdfHead := make([]byte, 5)
	f, err := os.Open(filepath.Clean(pdfPath))
	if err != nil {
		t.Fatalf("open PDF %s: %v", pdfPath, err)
	}
	n, readErr := io.ReadFull(f, pdfHead)
	_ = f.Close()
	if readErr != nil || n != 5 || !bytes.Equal(pdfHead, []byte("%PDF-")) {
		t.Fatalf("invalid PDF header in %s: %q (err=%v)", pdfPath, string(pdfHead[:n]), readErr)
	}

	if synctexPath != "" {
		// #nosec G304 -- synctexPath is produced inside t.TempDir().
		gzHead := make([]byte, 2)
		sf, sErr := os.Open(filepath.Clean(synctexPath))
		if sErr != nil {
			t.Fatalf("open SyncTeX %s: %v", synctexPath, sErr)
		}
		sn, sReadErr := io.ReadFull(sf, gzHead)
		_ = sf.Close()
		if sReadErr != nil || sn != 2 || gzHead[0] != 0x1f || gzHead[1] != 0x8b {
			t.Fatalf("invalid gzip header in SyncTeX %s: %x (err=%v)", synctexPath, gzHead[:sn], sReadErr)
		}
	}
}

func TestE2EMultiFileLuaLaTeX(t *testing.T) {
	paths, tc := ensureLiveTinyTeX(t)
	root := copyFixtureProject(t, "multifile")

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	res, err := engine.Build(ctx, engine.BuildOptions{
		ProjectRoot:      root,
		EntryTex:         filepath.Join(root, "main.tex"),
		Toolchain:        tc,
		SyncTeX:          true,
		MaxPasses:        6,
		FallbackCacheDir: paths.CacheDir,
	})
	if err != nil {
		t.Fatalf("Build multifile failed: %v", err)
	}
	if res.Passes < 2 {
		t.Fatalf("expected >= 2 passes for TOC + forward ref, got %d", res.Passes)
	}
	if res.PageCount < 2 {
		t.Fatalf("expected >= 2 pages, got %d", res.PageCount)
	}
	assertValidPDFAndSyncTeX(t, res.Artifacts.PDFPath, res.Artifacts.SyncTeXPath)
	assertCleanSourceDir(t, root)

	// Warm incremental rebuild should converge quickly with cached aux state.
	warm, err := engine.Build(ctx, engine.BuildOptions{
		ProjectRoot:      root,
		EntryTex:         filepath.Join(root, "main.tex"),
		Toolchain:        tc,
		SyncTeX:          true,
		MaxPasses:        6,
		FallbackCacheDir: paths.CacheDir,
	})
	if err != nil {
		t.Fatalf("warm Build multifile failed: %v", err)
	}
	if warm.PageCount != res.PageCount {
		t.Fatalf("warm PageCount = %d, want %d", warm.PageCount, res.PageCount)
	}
	assertCleanSourceDir(t, root)
}

func TestE2EBibLaTeXBiber(t *testing.T) {
	paths, tc := ensureLiveTinyTeX(t)
	root := copyFixtureProject(t, "biblatex_biber")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	resPtr := resolver.New(resolver.Options{
		ProjectRoot:    root,
		CachePath:      filepath.Join(paths.CacheDir, "pkg-index.json"),
		TinyTeXVersion: manifest.DefaultTinyTeXVersion,
	})

	res, err := engine.Build(ctx, engine.BuildOptions{
		ProjectRoot:      root,
		EntryTex:         filepath.Join(root, "main.tex"),
		Toolchain:        tc,
		Resolver:         resPtr,
		SyncTeX:          true,
		MaxPasses:        6,
		FallbackCacheDir: paths.CacheDir,
	})
	if err != nil {
		t.Fatalf("Build biblatex_biber failed: %v", err)
	}
	if res.Passes < 2 {
		t.Fatalf("expected >= 2 passes for biblatex+biber cycle, got %d", res.Passes)
	}
	if res.PageCount < 1 {
		t.Fatalf("expected >= 1 page, got %d", res.PageCount)
	}
	assertValidPDFAndSyncTeX(t, res.Artifacts.PDFPath, res.Artifacts.SyncTeXPath)
	assertCleanSourceDir(t, root)
}

func TestE2EAutoPackageInstall(t *testing.T) {
	paths, tc := ensureLiveTinyTeX(t)
	root := copyFixtureProject(t, "auto_pkg")

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	// Ensure lipsum is removed beforehand if present so auto-install is exercised.
	inst := resolver.NewInstaller(nil, tc)
	if installed, err := inst.ListInstalled(ctx); err == nil && installed["lipsum"] {
		_ = inst.Remove(ctx, []string{"lipsum"})
	}

	resPtr := resolver.New(resolver.Options{
		ProjectRoot:    root,
		CachePath:      filepath.Join(paths.CacheDir, "pkg-index.json"),
		TinyTeXVersion: manifest.DefaultTinyTeXVersion,
	})

	res, err := engine.Build(ctx, engine.BuildOptions{
		ProjectRoot:      root,
		EntryTex:         filepath.Join(root, "main.tex"),
		Toolchain:        tc,
		Resolver:         resPtr,
		SyncTeX:          true,
		MaxPasses:        6,
		FallbackCacheDir: paths.CacheDir,
	})
	if err != nil {
		t.Fatalf("Build auto_pkg failed: %v", err)
	}
	assertValidPDFAndSyncTeX(t, res.Artifacts.PDFPath, res.Artifacts.SyncTeXPath)
	assertCleanSourceDir(t, root)

	if _, statErr := os.Stat(filepath.Join(root, "luna.lock")); statErr != nil {
		t.Fatalf("expected luna.lock to be written after auto-install: %v", statErr)
	}
}

func runTieredFixture(t *testing.T, fixture, outputDir, jobname string, maxPasses int) (string, engine.BuildResult) {
	t.Helper()
	paths, tc := ensureLiveTinyTeX(t)
	root := copyFixtureProject(t, fixture)

	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()

	resPtr := resolver.New(resolver.Options{
		ProjectRoot:    root,
		CachePath:      filepath.Join(paths.CacheDir, "pkg-index.json"),
		TinyTeXVersion: manifest.DefaultTinyTeXVersion,
	})

	res, err := engine.Build(ctx, engine.BuildOptions{
		ProjectRoot:      root,
		EntryTex:         filepath.Join(root, "main.tex"),
		OutputDir:        outputDir,
		Jobname:          jobname,
		Toolchain:        tc,
		Resolver:         resPtr,
		SyncTeX:          true,
		MaxPasses:        maxPasses,
		FallbackCacheDir: paths.CacheDir,
	})
	if err != nil {
		t.Fatalf("Build %s failed: %v", fixture, err)
	}
	assertValidPDFAndSyncTeX(t, res.Artifacts.PDFPath, res.Artifacts.SyncTeXPath)
	assertCleanSourceDir(t, root)
	return root, res
}

func TestE2ETier4BibTeXAndIndex(t *testing.T) {
	_, res := runTieredFixture(t, "tier4_bibtex_index", ".", "", 8)
	if res.Passes < 2 {
		t.Fatalf("expected >= 2 passes for BibTeX + MakeIndex convergence, got %d", res.Passes)
	}
	if res.PageCount < 2 {
		t.Fatalf("expected >= 2 pages (body + printed index), got %d", res.PageCount)
	}
}

func TestE2ETier5LuaCodeAndUnicodeMath(t *testing.T) {
	_, res := runTieredFixture(t, "tier5_lua_code", ".", "", 6)
	if res.PageCount < 1 {
		t.Fatalf("expected >= 1 page, got %d", res.PageCount)
	}
}

func TestE2ETier6BeamerPresentation(t *testing.T) {
	_, res := runTieredFixture(t, "tier6_beamer_presentation", ".", "", 6)
	if res.PageCount < 4 {
		t.Fatalf("expected >= 4 overlay slide pages, got %d", res.PageCount)
	}
}

func TestE2ETier7TikZGraphicsAndMath(t *testing.T) {
	_, res := runTieredFixture(t, "tier7_tikz_graphics_math", ".", "", 8)
	if res.PageCount < 1 {
		t.Fatalf("expected >= 1 page, got %d", res.PageCount)
	}
}

func TestE2ETier8FullMonograph(t *testing.T) {
	root, res := runTieredFixture(t, "tier8_full_monograph", "dist", "monograph", 10)
	if res.Passes < 3 {
		t.Fatalf("expected >= 3 passes for book TOC+LOF+LOT+biblatex+makeindex, got %d", res.Passes)
	}
	if res.PageCount < 5 {
		t.Fatalf("expected >= 5 pages in compiled monograph, got %d", res.PageCount)
	}
	if filepath.Base(res.Artifacts.PDFPath) != "monograph.pdf" {
		t.Fatalf("expected monograph.pdf, got %s", res.Artifacts.PDFPath)
	}
	if _, err := os.Stat(filepath.Join(root, "dist", "monograph.pdf")); err != nil {
		t.Fatalf("expected dist/monograph.pdf: %v", err)
	}
}
