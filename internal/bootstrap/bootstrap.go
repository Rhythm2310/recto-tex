package bootstrap

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Rhythm2310/recto-tex/internal/config"
	"github.com/Rhythm2310/recto-tex/internal/proc"
	"github.com/Rhythm2310/recto-tex/internal/ui"
	"github.com/Rhythm2310/recto-tex/pkg/manifest"
)

const sentinelFilename = ".recto-ready"

// Toolchain describes the active LuaLaTeX + tlmgr toolchain discovered or
// bootstrapped by Recto.
type Toolchain struct {
	Kind         string `json:"kind"` // "managed" | "system" | "override"
	Root         string `json:"root"`
	BinDir       string `json:"bin_dir"`
	TexmfVarDir  string `json:"texmf_var_dir"`
	Version      string `json:"version"`
	ReadOnly     bool   `json:"read_only"`
	LuaLaTeXPath string `json:"lualatex_path"`
	TlmgrPath    string `json:"tlmgr_path,omitempty"`
}

type readySentinel struct {
	Version     string `json:"version"`
	InstalledAt string `json:"installed_at"`
	Platform    string `json:"platform"`
	BinDir      string `json:"bin_dir"`
}

// EnsureOptions configures toolchain resolution and managed bootstrapping.
type EnsureOptions struct {
	Paths           config.Paths
	Mode            manifest.ToolchainMode
	TinyTeXVersion  string
	Repository      string
	TeXRootOverride string
	UseSystemTeX    bool
	Offline         bool
	MirrorAPIBase   string
	TargetOverride  *Target
	HTTPClient      *http.Client
	Runner          proc.Runner
	Theme           *ui.Theme
	Getenv          func(string) string
	LookPath        func(string) (string, error)
	IsWritable      func(string) bool
	BaseBackoff     time.Duration
}

// EnsureToolchain resolves the active TeX toolchain following SPEC.md §2.2
// precedence, bootstrapping an isolated TinyTeX distribution when needed.
func EnsureToolchain(ctx context.Context, opts EnsureOptions) (Toolchain, error) {
	if err := ctx.Err(); err != nil {
		return Toolchain{}, err
	}
	getenv := opts.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	lookPath := opts.LookPath
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	isWritable := opts.IsWritable
	if isWritable == nil {
		isWritable = isDirWritable
	}

	offline := opts.Offline || getenv("RECTO_OFFLINE") == "1"

	// 1. Explicit override: --tex-root or RECTO_TEX_ROOT
	texRoot := strings.TrimSpace(opts.TeXRootOverride)
	if texRoot == "" {
		texRoot = strings.TrimSpace(getenv("RECTO_TEX_ROOT"))
	}
	if texRoot != "" {
		return resolveFromRoot("override", texRoot, opts.Paths.TexmfVarDir, "", isWritable)
	}

	mode := opts.Mode
	if opts.UseSystemTeX {
		mode = manifest.ToolchainSystem
	}
	if mode == "" {
		mode = manifest.ToolchainManaged
	}

	// 2. System-only mode: strictly use PATH lualatex, never download.
	if mode == manifest.ToolchainSystem {
		return resolveFromPATH(lookPath, opts.Paths.TexmfVarDir, isWritable)
	}

	// 3. Auto mode: managed -> user-writable TinyTeX -> PATH -> managed bootstrap fallback.
	if mode == manifest.ToolchainAuto {
		if tc, ok := tryExistingManaged(opts.Paths, isWritable); ok {
			return tc, nil
		}
		if tc, ok := tryUserTinyTeX(getenv, opts.Paths.TexmfVarDir, isWritable); ok {
			return tc, nil
		}
		if tc, err := resolveFromPATH(lookPath, opts.Paths.TexmfVarDir, isWritable); err == nil {
			return tc, nil
		}
	}

	// 4. Managed mode (or auto fallback): fast path if .recto-ready exists.
	if tc, ok := tryExistingManaged(opts.Paths, isWritable); ok {
		return tc, nil
	}
	if offline {
		return Toolchain{}, fmt.Errorf("%w: managed TinyTeX is not installed and network access is disabled", manifest.ErrOffline)
	}

	return installManagedTinyTeX(ctx, opts, getenv, isWritable)
}

func installManagedTinyTeX(
	ctx context.Context,
	opts EnsureOptions,
	getenv func(string) string,
	isWritable func(string) bool,
) (Toolchain, error) {
	if err := os.MkdirAll(opts.Paths.DataDir, 0o750); err != nil {
		return Toolchain{}, manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("create data dir %s", opts.Paths.DataDir), err)
	}

	lock, err := AcquireLock(ctx, opts.Paths.BootstrapLockPath, func() {
		if opts.Theme != nil && !opts.Theme.Quiet() {
			_, _ = fmt.Fprintln(opts.Theme.Out(), "Waiting for concurrent TinyTeX installation...")
		}
	})
	if err != nil {
		return Toolchain{}, err
	}
	defer func() { _ = lock.Close() }()

	// Re-check sentinel after acquiring lock in case a concurrent process finished first.
	if tc, ok := tryExistingManaged(opts.Paths, isWritable); ok {
		return tc, nil
	}

	version := strings.TrimSpace(opts.TinyTeXVersion)
	if version == "" {
		version = manifest.DefaultTinyTeXVersion
	}

	var target Target
	if opts.TargetOverride != nil {
		target = *opts.TargetOverride
	} else {
		target, err = DetectCurrentTarget(version)
		if err != nil {
			return Toolchain{}, err
		}
	}

	mirrorBase := strings.TrimSpace(opts.MirrorAPIBase)
	if mirrorBase == "" {
		mirrorBase = strings.TrimSpace(getenv("RECTO_TINYTEX_MIRROR"))
	}

	client := opts.HTTPClient
	if client == nil {
		client = NewHTTPClient()
	}

	asset, err := ResolveRelease(ctx, client, target, mirrorBase)
	if err != nil {
		return Toolchain{}, err
	}

	archivePath := filepath.Join(opts.Paths.DownloadsDir, asset.Name)
	progressLabel := fmt.Sprintf("Downloading TinyTeX %s (%s/%s)", asset.Version, target.GOOS, target.GOARCH)
	if err := Download(ctx, DownloadRequest{
		Client:       client,
		URL:          asset.URL,
		DestPath:     archivePath,
		ExpectedSHA:  asset.SHA256,
		Theme:        opts.Theme,
		ProgressText: progressLabel,
		BaseBackoff:  opts.BaseBackoff,
	}); err != nil {
		return Toolchain{}, err
	}

	stagingDir, err := os.MkdirTemp(opts.Paths.DataDir, "tinytex.staging-*")
	if err != nil {
		return Toolchain{}, manifest.WrapCode(manifest.ErrBootstrap, "create staging directory", err)
	}
	cleanupStaging := true
	defer func() {
		if cleanupStaging {
			_ = os.RemoveAll(stagingDir)
		}
	}()

	if err := Extract(ctx, archivePath, stagingDir); err != nil {
		return Toolchain{}, err
	}

	stagingBinDir, err := DiscoverBinDir(stagingDir)
	if err != nil {
		return Toolchain{}, err
	}
	relBinDir, err := filepath.Rel(stagingDir, stagingBinDir)
	if err != nil {
		return Toolchain{}, manifest.WrapCode(manifest.ErrBootstrap, "compute relative bin dir", err)
	}

	runner := opts.Runner
	if runner == nil {
		runner = proc.NewOSRunner()
	}
	if err := ProvisionTinyTeX(ctx, runner, ProvisionConfig{
		BinDir:      stagingBinDir,
		TexmfVarDir: opts.Paths.TexmfVarDir,
		Repository:  opts.Repository,
	}); err != nil {
		return Toolchain{}, err
	}

	finalBinDir := filepath.Join(opts.Paths.TinyTeXDir, relBinDir)
	sentinel := readySentinel{
		Version:     asset.Version,
		InstalledAt: time.Now().UTC().Format(time.RFC3339),
		Platform:    target.GOOS + "/" + target.GOARCH,
		BinDir:      finalBinDir,
	}
	if err := writeJSONAtomic(filepath.Join(stagingDir, sentinelFilename), sentinel); err != nil {
		return Toolchain{}, err
	}

	// Remove any incomplete previous TinyTeX directory before atomic promotion.
	if _, statErr := os.Stat(opts.Paths.TinyTeXDir); statErr == nil {
		if rmErr := os.RemoveAll(opts.Paths.TinyTeXDir); rmErr != nil {
			return Toolchain{}, manifest.WrapCode(manifest.ErrBootstrap, "remove incomplete TinyTeX directory", rmErr)
		}
	}

	if err := os.Rename(stagingDir, opts.Paths.TinyTeXDir); err != nil {
		return Toolchain{}, manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("promote TinyTeX into %s", opts.Paths.TinyTeXDir), err)
	}
	cleanupStaging = false

	tc, err := resolveFromRoot("managed", opts.Paths.TinyTeXDir, opts.Paths.TexmfVarDir, asset.Version, isWritable)
	if err != nil {
		return Toolchain{}, err
	}
	if err := writeJSONAtomic(opts.Paths.ToolchainMetaPath, tc); err != nil {
		return Toolchain{}, err
	}
	return tc, nil
}

func tryExistingManaged(paths config.Paths, isWritable func(string) bool) (Toolchain, bool) {
	sentinelPath := filepath.Join(paths.TinyTeXDir, sentinelFilename)
	// #nosec G304 -- sentinelPath is inside DataDir/tinytex.
	data, err := os.ReadFile(filepath.Clean(sentinelPath))
	if err != nil {
		return Toolchain{}, false
	}
	var sentinel readySentinel
	if err := json.Unmarshal(data, &sentinel); err != nil {
		return Toolchain{}, false
	}
	tc, err := resolveFromRoot("managed", paths.TinyTeXDir, paths.TexmfVarDir, sentinel.Version, isWritable)
	if err != nil {
		return Toolchain{}, false
	}
	return tc, true
}

func tryUserTinyTeX(getenv func(string) string, texmfVarDir string, isWritable func(string) bool) (Toolchain, bool) {
	home, _ := os.UserHomeDir()
	var candidates []string
	if home != "" {
		candidates = append(candidates,
			filepath.Join(home, ".TinyTeX"),
			filepath.Join(home, "Library", "TinyTeX"),
		)
	}
	if appData := strings.TrimSpace(getenv("APPDATA")); appData != "" {
		candidates = append(candidates, filepath.Join(appData, "TinyTeX"))
	}
	for _, root := range candidates {
		if tc, err := resolveFromRoot("system", root, texmfVarDir, "", isWritable); err == nil {
			return tc, true
		}
	}
	return Toolchain{}, false
}

func resolveFromRoot(kind, root, texmfVarDir, version string, isWritable func(string) bool) (Toolchain, error) {
	cleanRoot := filepath.Clean(root)
	binDir, err := DiscoverBinDir(cleanRoot)
	if err != nil {
		// Allow --tex-root pointing directly at a bin directory or a root with bin/
		if _, directErr := resolveToolBinary(cleanRoot, "lualatex", "lualatex.exe"); directErr == nil {
			binDir = cleanRoot
		} else {
			return Toolchain{}, err
		}
	}
	lualatexPath, err := resolveToolBinary(binDir, "lualatex", "lualatex.exe")
	if err != nil {
		return Toolchain{}, err
	}
	tlmgrPath, _ := resolveToolBinary(binDir, "tlmgr", "tlmgr.bat", "tlmgr.exe")

	return Toolchain{
		Kind:         kind,
		Root:         cleanRoot,
		BinDir:       binDir,
		TexmfVarDir:  texmfVarDir,
		Version:      version,
		ReadOnly:     !isWritable(cleanRoot),
		LuaLaTeXPath: lualatexPath,
		TlmgrPath:    tlmgrPath,
	}, nil
}

func resolveFromPATH(lookPath func(string) (string, error), texmfVarDir string, isWritable func(string) bool) (Toolchain, error) {
	lualatexPath, err := lookPath("lualatex")
	if err != nil {
		return Toolchain{}, manifest.WrapCode(manifest.ErrBootstrap, "locate lualatex on PATH", err)
	}
	binDir := filepath.Dir(lualatexPath)
	root := filepath.Dir(filepath.Dir(binDir))
	tlmgrPath, _ := resolveToolBinary(binDir, "tlmgr", "tlmgr.bat", "tlmgr.exe")

	return Toolchain{
		Kind:         "system",
		Root:         root,
		BinDir:       binDir,
		TexmfVarDir:  texmfVarDir,
		ReadOnly:     !isWritable(root),
		LuaLaTeXPath: lualatexPath,
		TlmgrPath:    tlmgrPath,
	}, nil
}

func isDirWritable(dir string) bool {
	tmp, err := os.CreateTemp(dir, ".recto-write-probe-*")
	if err != nil {
		return false
	}
	name := tmp.Name()
	_ = tmp.Close()
	_ = os.Remove(name)
	return true
}

func writeJSONAtomic(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("marshal %s", path), err)
	}
	data = append(data, '\n')

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("create dir %s", dir), err)
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".recto-tmp-*")
	if err != nil {
		return manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("create temp %s", path), err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("write %s", tmpPath), err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("sync %s", tmpPath), err)
	}
	if err := tmp.Close(); err != nil {
		return manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("close %s", tmpPath), err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("rename %s", path), err)
	}
	cleanup = false
	return nil
}

type fileLock struct {
	file *os.File
}

func (l *fileLock) Close() error {
	if l == nil || l.file == nil {
		return nil
	}
	unlockErr := unlockFile(l.file)
	closeErr := l.file.Close()
	l.file = nil
	if unlockErr != nil {
		return unlockErr
	}
	return closeErr
}

// AcquireLock opens lockPath and acquires an exclusive OS advisory/byte lock,
// invoking onWait once if another process currently holds the lock.
func AcquireLock(ctx context.Context, lockPath string, onWait func()) (io.Closer, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o750); err != nil {
		return nil, manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("create lock directory for %s", lockPath), err)
	}

	// #nosec G304 -- lockPath is DataDir/bootstrap.lock.
	f, err := os.OpenFile(filepath.Clean(lockPath), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("open lock file %s", lockPath), err)
	}

	waited := false
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()

	for {
		locked, lockErr := tryLockFile(f)
		if lockErr != nil {
			_ = f.Close()
			return nil, manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("lock %s", lockPath), lockErr)
		}
		if locked {
			return &fileLock{file: f}, nil
		}
		if !waited {
			waited = true
			if onWait != nil {
				onWait()
			}
		}
		select {
		case <-ctx.Done():
			_ = f.Close()
			return nil, ctx.Err()
		case <-ticker.C:
		}
	}
}
