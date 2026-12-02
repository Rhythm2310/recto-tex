// Package engine implements Recto's isolated workspace, SHA-256 convergence
// tracking, bibliography/index orchestration, and multi-pass LuaLaTeX loop.
package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/Rhythm2310/recto-tex/pkg/manifest"
)

// WorkspaceOptions configures isolated cache directory creation and output targets.
type WorkspaceOptions struct {
	ProjectRoot      string
	EntryTex         string
	OutputDir        string
	Output           string // Optional -o/--output dir or explicit .pdf path
	Jobname          string
	CacheDirOverride string
	FallbackCacheDir string
	Getenv           func(string) string
}

// Workspace holds resolved paths for an isolated build session.
type Workspace struct {
	ProjectRoot string
	EntryTex    string
	EntryRel    string
	Jobname     string
	ProjectHash string
	CacheDir    string
	TargetPDF   string
	TargetDir   string
}

// PromoteOptions controls which secondary artifacts are promoted beside the PDF.
type PromoteOptions struct {
	SyncTeX  bool
	KeepLogs bool
}

// PromotedArtifacts lists paths written into the user's output directory.
type PromotedArtifacts struct {
	PDFPath     string
	SyncTeXPath string
	LogPath     string
}

var skippedMirrorDirs = map[string]bool{
	".recto":       true,
	".git":         true,
	".hg":          true,
	".svn":         true,
	"node_modules": true,
}

// PrepareWorkspace computes the deterministic project hash, ensures an isolated
// cache directory, and mirrors ProjectRoot's subdirectory skeleton into CacheDir.
func PrepareWorkspace(opts WorkspaceOptions) (Workspace, error) {
	absRoot, err := filepath.Abs(opts.ProjectRoot)
	if err != nil {
		return Workspace{}, fmt.Errorf("engine: resolve project root %s: %w", opts.ProjectRoot, err)
	}
	absEntry, err := filepath.Abs(opts.EntryTex)
	if err != nil {
		return Workspace{}, fmt.Errorf("engine: resolve entry %s: %w", opts.EntryTex, err)
	}
	cleanEntry := filepath.Clean(absEntry)
	sum := sha256.Sum256([]byte(cleanEntry))
	projectHash := hex.EncodeToString(sum[:])[:16]

	jobname := strings.TrimSpace(opts.Jobname)
	if jobname == "" {
		base := filepath.Base(cleanEntry)
		jobname = strings.TrimSuffix(base, filepath.Ext(base))
	}

	entryRel, relErr := filepath.Rel(absRoot, cleanEntry)
	if relErr != nil || strings.HasPrefix(entryRel, "..") {
		entryRel = cleanEntry
	}

	getenv := opts.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}

	cacheBase := strings.TrimSpace(opts.CacheDirOverride)
	if cacheBase == "" {
		cacheBase = strings.TrimSpace(getenv("RECTO_CACHE_DIR"))
	}

	var cacheDir string
	if cacheBase != "" {
		cacheDir = filepath.Join(filepath.Clean(cacheBase), projectHash)
	} else {
		candidate := filepath.Join(absRoot, ".recto", "cache", projectHash)
		if err := os.MkdirAll(candidate, 0o750); err == nil && dirWritable(candidate) {
			cacheDir = candidate
		} else if opts.FallbackCacheDir != "" {
			cacheDir = filepath.Join(filepath.Clean(opts.FallbackCacheDir), projectHash)
		} else {
			return Workspace{}, fmt.Errorf("engine: create cache dir %s: %w", candidate, err)
		}
	}

	if err := os.MkdirAll(cacheDir, 0o750); err != nil {
		return Workspace{}, fmt.Errorf("engine: create cache dir %s: %w", cacheDir, err)
	}

	if err := mirrorSubdirSkeleton(absRoot, cacheDir); err != nil {
		return Workspace{}, err
	}

	targetPDF, targetDir := resolveOutputTargets(absRoot, jobname, opts.OutputDir, opts.Output)

	return Workspace{
		ProjectRoot: absRoot,
		EntryTex:    cleanEntry,
		EntryRel:    entryRel,
		Jobname:     jobname,
		ProjectHash: projectHash,
		CacheDir:    cacheDir,
		TargetPDF:   targetPDF,
		TargetDir:   targetDir,
	}, nil
}

// PromoteArtifacts atomically copies the compiled PDF (and optional SyncTeX and
// raw .log) from CacheDir into TargetDir.
func PromoteArtifacts(ws Workspace, opts PromoteOptions) (PromotedArtifacts, error) {
	srcPDF := filepath.Join(ws.CacheDir, ws.Jobname+".pdf")
	if _, err := os.Stat(srcPDF); err != nil {
		return PromotedArtifacts{}, manifest.WrapCode(manifest.ErrCompilationFailed, fmt.Sprintf("missing compiled PDF %s", srcPDF), err)
	}

	if err := copyFileAtomic(srcPDF, ws.TargetPDF); err != nil {
		return PromotedArtifacts{}, fmt.Errorf("engine: promote PDF: %w", err)
	}
	out := PromotedArtifacts{
		PDFPath: ws.TargetPDF,
	}

	if opts.SyncTeX {
		srcSync := filepath.Join(ws.CacheDir, ws.Jobname+".synctex.gz")
		if _, err := os.Stat(srcSync); err == nil {
			dstSync := filepath.Join(ws.TargetDir, ws.Jobname+".synctex.gz")
			if err := copyFileAtomic(srcSync, dstSync); err != nil {
				return out, fmt.Errorf("engine: promote synctex: %w", err)
			}
			out.SyncTeXPath = dstSync
		}
	}

	if opts.KeepLogs {
		srcLog := filepath.Join(ws.CacheDir, ws.Jobname+".log")
		if _, err := os.Stat(srcLog); err == nil {
			dstLog := filepath.Join(ws.TargetDir, ws.Jobname+".log")
			if err := copyFileAtomic(srcLog, dstLog); err != nil {
				return out, fmt.Errorf("engine: promote log: %w", err)
			}
			out.LogPath = dstLog
		}
	}

	return out, nil
}

func mirrorSubdirSkeleton(absRoot, cacheDir string) error {
	return filepath.WalkDir(absRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == absRoot || !d.IsDir() {
			return nil
		}
		if skippedMirrorDirs[d.Name()] {
			return filepath.SkipDir
		}
		if d.Type()&os.ModeSymlink != 0 {
			resolved, evalErr := filepath.EvalSymlinks(p)
			if evalErr != nil || !isPathInside(absRoot, resolved) {
				return filepath.SkipDir
			}
		}
		rel, relErr := filepath.Rel(absRoot, p)
		if relErr != nil || rel == "." || strings.HasPrefix(rel, "..") {
			return filepath.SkipDir
		}
		return os.MkdirAll(filepath.Join(cacheDir, rel), 0o750)
	})
}

func resolveOutputTargets(projectRoot, jobname, outputDir, outputFlag string) (targetPDF, targetDir string) {
	resolveBase := func(p string) string {
		if filepath.IsAbs(p) {
			return filepath.Clean(p)
		}
		return filepath.Join(projectRoot, p)
	}

	if strings.TrimSpace(outputFlag) != "" {
		resolved := resolveBase(strings.TrimSpace(outputFlag))
		if strings.EqualFold(filepath.Ext(resolved), ".pdf") {
			return resolved, filepath.Dir(resolved)
		}
		return filepath.Join(resolved, jobname+".pdf"), resolved
	}

	dir := projectRoot
	if strings.TrimSpace(outputDir) != "" && strings.TrimSpace(outputDir) != "." {
		dir = resolveBase(strings.TrimSpace(outputDir))
	}
	return filepath.Join(dir, jobname+".pdf"), dir
}

func isPathInside(root, candidate string) bool {
	rel, err := filepath.Rel(root, candidate)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func dirWritable(dir string) bool {
	tmp, err := os.CreateTemp(dir, ".recto-probe-*")
	if err != nil {
		return false
	}
	name := tmp.Name()
	_ = tmp.Close()
	_ = os.Remove(name)
	return true
}

func copyFileAtomic(srcPath, dstPath string) error {
	dstDir := filepath.Dir(dstPath)
	if err := os.MkdirAll(dstDir, 0o750); err != nil {
		return fmt.Errorf("create target directory %s: %w", dstDir, err)
	}

	// #nosec G304 -- srcPath is inside Recto's isolated CacheDir.
	src, err := os.Open(filepath.Clean(srcPath))
	if err != nil {
		return fmt.Errorf("open source %s: %w", srcPath, err)
	}
	defer func() { _ = src.Close() }()

	tmpPattern := fmt.Sprintf(".%s.recto-tmp-%d-*", filepath.Base(dstPath), os.Getpid())
	tmp, err := os.CreateTemp(dstDir, tmpPattern)
	if err != nil {
		return fmt.Errorf("create temp file in %s: %w", dstDir, err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := io.Copy(tmp, src); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("copy %s to %s: %w", srcPath, tmpPath, err)
	}
	if err := tmp.Chmod(0o644); err != nil && !errors.Is(err, os.ErrPermission) {
		_ = tmp.Close()
		return fmt.Errorf("chmod %s: %w", tmpPath, err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync %s: %w", tmpPath, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close %s: %w", tmpPath, err)
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		return fmt.Errorf("rename %s to %s: %w", tmpPath, dstPath, err)
	}
	cleanup = false
	return nil
}
