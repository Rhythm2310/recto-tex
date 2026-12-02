package engine_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Rhythm2310/recto-tex/internal/engine"
)

func TestPrepareWorkspaceMirrorsSubdirsAndUsesDeterministicHash(t *testing.T) {
	root := t.TempDir()
	for _, rel := range []string{
		"chapters/intro",
		"figures",
		".git/objects",
		".recto/old",
		"node_modules/pkg",
	} {
		if err := os.MkdirAll(filepath.Join(root, rel), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	entry := filepath.Join(root, "thesis.tex")
	if err := os.WriteFile(entry, []byte(`\documentclass{article}`), 0o600); err != nil {
		t.Fatal(err)
	}

	ws1, err := engine.PrepareWorkspace(engine.WorkspaceOptions{
		ProjectRoot: root,
		EntryTex:    entry,
		OutputDir:   ".",
	})
	if err != nil {
		t.Fatalf("PrepareWorkspace() error: %v", err)
	}
	ws2, err := engine.PrepareWorkspace(engine.WorkspaceOptions{
		ProjectRoot: root,
		EntryTex:    entry,
		OutputDir:   ".",
	})
	if err != nil {
		t.Fatal(err)
	}
	if ws1.ProjectHash != ws2.ProjectHash || len(ws1.ProjectHash) != 16 {
		t.Fatalf("expected deterministic 16-char hash, got %q vs %q", ws1.ProjectHash, ws2.ProjectHash)
	}
	if ws1.Jobname != "thesis" {
		t.Fatalf("Jobname = %q, want thesis", ws1.Jobname)
	}

	// Subdirectories mirrored; VCS/.recto/node_modules skipped.
	if _, err := os.Stat(filepath.Join(ws1.CacheDir, "chapters", "intro")); err != nil {
		t.Fatalf("expected mirrored subdir chapters/intro: %v", err)
	}
	if _, err := os.Stat(filepath.Join(ws1.CacheDir, "figures")); err != nil {
		t.Fatalf("expected mirrored subdir figures: %v", err)
	}
	for _, skipped := range []string{".git", ".recto", "node_modules"} {
		if _, err := os.Stat(filepath.Join(ws1.CacheDir, skipped)); err == nil {
			t.Fatalf("did not expect %s inside CacheDir", skipped)
		}
	}

	// RECTO_CACHE_DIR override isolates cache outside projectRoot.
	customCache := t.TempDir()
	wsOverride, err := engine.PrepareWorkspace(engine.WorkspaceOptions{
		ProjectRoot: root,
		EntryTex:    entry,
		Getenv:      func(k string) string { if k == "RECTO_CACHE_DIR" { return customCache }; return "" },
	})
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(wsOverride.CacheDir) != customCache {
		t.Fatalf("expected CacheDir inside customCache %q, got %q", customCache, wsOverride.CacheDir)
	}
}

func TestPromoteArtifactsCopiesAtomicallyWithOptionalSyncTeXAndLog(t *testing.T) {
	root := t.TempDir()
	entry := filepath.Join(root, "main.tex")
	if err := os.WriteFile(entry, []byte(`\documentclass{article}`), 0o600); err != nil {
		t.Fatal(err)
	}

	ws, err := engine.PrepareWorkspace(engine.WorkspaceOptions{
		ProjectRoot: root,
		EntryTex:    entry,
		Output:      filepath.Join(root, "dist", "custom.pdf"),
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(ws.CacheDir, "main.pdf"), []byte("%PDF-1.5"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws.CacheDir, "main.synctex.gz"), []byte("GZ"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws.CacheDir, "main.log"), []byte("LOG"), 0o600); err != nil {
		t.Fatal(err)
	}

	promoted, err := engine.PromoteArtifacts(ws, engine.PromoteOptions{
		SyncTeX:  true,
		KeepLogs: false,
	})
	if err != nil {
		t.Fatalf("PromoteArtifacts() error: %v", err)
	}

	wantPDF := filepath.Join(root, "dist", "custom.pdf")
	if promoted.PDFPath != wantPDF {
		t.Fatalf("PDFPath = %q, want %q", promoted.PDFPath, wantPDF)
	}
	// #nosec G304 -- reading test output inside t.TempDir().
	if got, err := os.ReadFile(wantPDF); err != nil || string(got) != "%PDF-1.5" {
		t.Fatalf("promoted PDF mismatch: err=%v got=%q", err, string(got))
	}
	wantSyncTeX := filepath.Join(root, "dist", "main.synctex.gz")
	if _, err := os.Stat(wantSyncTeX); err != nil {
		t.Fatalf("expected promoted synctex.gz: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "dist", "main.log")); err == nil {
		t.Fatal("did not expect main.log when KeepLogs=false")
	}

	// KeepLogs=true promotes .log
	if _, err := engine.PromoteArtifacts(ws, engine.PromoteOptions{KeepLogs: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "dist", "main.log")); err != nil {
		t.Fatalf("expected main.log when KeepLogs=true: %v", err)
	}
}
