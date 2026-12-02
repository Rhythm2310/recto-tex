package resolver

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Rhythm2310/recto-tex/internal/bootstrap"
	"github.com/Rhythm2310/recto-tex/internal/proc"
	"github.com/Rhythm2310/recto-tex/pkg/manifest"
)

// InstalledPackage describes a package installed in TinyTeX/TeX Live.
type InstalledPackage struct {
	Name     string
	Revision int
	Font     bool
}

// Installer executes batched tlmgr package operations and luaotfload refreshes.
type Installer struct {
	runner proc.Runner
	tc     bootstrap.Toolchain
}

// NewInstaller creates an Installer bound to runner and tc.
func NewInstaller(runner proc.Runner, tc bootstrap.Toolchain) *Installer {
	if runner == nil {
		runner = proc.NewOSRunner()
	}
	return &Installer{runner: runner, tc: tc}
}

// ToolchainEnv builds the subprocess environment with BinDir on PATH and TEXMFVAR set.
func (in *Installer) ToolchainEnv() []string {
	base := os.Environ()
	out := make([]string, 0, len(base)+2)
	pathSet := false
	varSet := false
	sep := string(os.PathListSeparator)

	for _, kv := range base {
		switch {
		case in.tc.BinDir != "" && strings.HasPrefix(strings.ToUpper(kv), "PATH="):
			key, val, _ := strings.Cut(kv, "=")
			out = append(out, key+"="+in.tc.BinDir+sep+val)
			pathSet = true
		case in.tc.TexmfVarDir != "" && strings.HasPrefix(kv, "TEXMFVAR="):
			out = append(out, "TEXMFVAR="+in.tc.TexmfVarDir)
			varSet = true
		default:
			out = append(out, kv)
		}
	}
	if in.tc.BinDir != "" && !pathSet {
		out = append(out, "PATH="+in.tc.BinDir)
	}
	if in.tc.TexmfVarDir != "" && !varSet {
		out = append(out, "TEXMFVAR="+in.tc.TexmfVarDir)
	}
	return out
}

// TlmgrPath locates the tlmgr executable in the active toolchain.
func (in *Installer) TlmgrPath() (string, error) {
	if in.tc.TlmgrPath != "" {
		return in.tc.TlmgrPath, nil
	}
	return in.findBinary("tlmgr", "tlmgr.bat", "tlmgr.exe")
}

// ListInstalled queries `tlmgr list --only-installed` and returns installed package names.
func (in *Installer) ListInstalled(ctx context.Context) (map[string]bool, error) {
	tlmgrPath, err := in.TlmgrPath()
	if err != nil {
		return nil, err
	}
	out, err := in.runChecked(ctx, tlmgrPath, []string{"list", "--only-installed"})
	if err != nil {
		return nil, err
	}
	installed := make(map[string]bool)
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "i ") {
			continue
		}
		rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "i "))
		name, _, _ := strings.Cut(rest, ":")
		name = strings.TrimSpace(name)
		if name != "" {
			installed[name] = true
		}
	}
	return installed, nil
}

// InspectPackage queries `tlmgr info --list --only-installed <pkg>` for revision
// and whether the package installs font files.
func (in *Installer) InspectPackage(ctx context.Context, pkg string) (InstalledPackage, error) {
	info := InstalledPackage{Name: pkg}
	tlmgrPath, err := in.TlmgrPath()
	if err != nil {
		return info, err
	}
	out, err := in.runChecked(ctx, tlmgrPath, []string{"info", "--list", "--only-installed", pkg})
	if err != nil {
		return info, err
	}
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "revision:") {
			revStr := strings.TrimSpace(strings.TrimPrefix(trimmed, "revision:"))
			if rev, convErr := strconv.Atoi(revStr); convErr == nil {
				info.Revision = rev
			}
		}
		lower := strings.ToLower(strings.ReplaceAll(trimmed, "\\", "/"))
		if strings.Contains(lower, "fonts/opentype/") ||
			strings.Contains(lower, "fonts/truetype/") ||
			strings.Contains(lower, "fonts/type1/") {
			info.Font = true
		}
	}
	return info, nil
}

// Install performs a single batched `tlmgr install <pkgs...>` and refreshes
// luaotfload when any installed package is font-bearing.
func (in *Installer) Install(ctx context.Context, pkgs []string, knownFont bool) (installed []InstalledPackage, fontUpdated bool, err error) {
	if len(pkgs) == 0 {
		return nil, false, nil
	}
	if in.tc.ReadOnly {
		return nil, false, fmt.Errorf("%w: active TeX installation at %s is read-only; cannot install %s (use managed TinyTeX or install via OS package manager)",
			manifest.ErrBootstrap, in.tc.Root, strings.Join(pkgs, ", "))
	}
	tlmgrPath, err := in.TlmgrPath()
	if err != nil {
		return nil, false, err
	}

	args := append([]string{"install"}, pkgs...)
	if _, err := in.runChecked(ctx, tlmgrPath, args); err != nil {
		return nil, false, err
	}

	needFontRefresh := knownFont
	for _, pkg := range pkgs {
		meta, inspectErr := in.InspectPackage(ctx, pkg)
		if inspectErr == nil {
			if meta.Font {
				needFontRefresh = true
			}
			installed = append(installed, meta)
		} else {
			installed = append(installed, InstalledPackage{Name: pkg, Font: knownFont})
		}
	}

	if needFontRefresh {
		if err := in.RefreshFontDB(ctx); err != nil {
			return installed, false, err
		}
		fontUpdated = true
	}
	return installed, fontUpdated, nil
}

// Remove uninstalls pkgs via `tlmgr remove`.
func (in *Installer) Remove(ctx context.Context, pkgs []string) error {
	if len(pkgs) == 0 {
		return nil
	}
	if in.tc.ReadOnly {
		return fmt.Errorf("%w: active TeX installation at %s is read-only; cannot remove %s",
			manifest.ErrBootstrap, in.tc.Root, strings.Join(pkgs, ", "))
	}
	tlmgrPath, err := in.TlmgrPath()
	if err != nil {
		return err
	}
	args := append([]string{"remove"}, pkgs...)
	_, err = in.runChecked(ctx, tlmgrPath, args)
	return err
}

// UpdateAll updates tlmgr and all installed packages, then refreshes luaotfload.
func (in *Installer) UpdateAll(ctx context.Context) error {
	if in.tc.ReadOnly {
		return fmt.Errorf("%w: active TeX installation at %s is read-only; cannot update via tlmgr",
			manifest.ErrBootstrap, in.tc.Root)
	}
	tlmgrPath, err := in.TlmgrPath()
	if err != nil {
		return err
	}
	if _, err := in.runChecked(ctx, tlmgrPath, []string{"update", "--self", "--all"}); err != nil {
		return err
	}
	return in.RefreshFontDB(ctx)
}

// RefreshFontDB runs `luaotfload-tool --update --quiet` into isolated TEXMFVAR.
func (in *Installer) RefreshFontDB(ctx context.Context) error {
	if in.tc.TexmfVarDir != "" {
		if err := os.MkdirAll(in.tc.TexmfVarDir, 0o750); err != nil {
			return manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("create TEXMFVAR %s", in.tc.TexmfVarDir), err)
		}
	}
	luaotfloadPath, err := in.findBinary("luaotfload-tool", "luaotfload-tool.exe", "luaotfload-tool.bat")
	if err != nil {
		return err
	}
	_, err = in.runChecked(ctx, luaotfloadPath, []string{"--update", "--quiet"})
	return err
}

func (in *Installer) findBinary(names ...string) (string, error) {
	if in.tc.BinDir != "" {
		for _, n := range names {
			p := filepath.Join(in.tc.BinDir, n)
			if info, err := os.Stat(p); err == nil && !info.IsDir() {
				return p, nil
			}
		}
	}
	if in.tc.Kind == "system" || in.tc.BinDir == "" {
		for _, n := range names {
			if p, err := exec.LookPath(n); err == nil {
				return p, nil
			}
		}
	}
	return "", fmt.Errorf("%w: could not find %s in %s", manifest.ErrBootstrap, strings.Join(names, "/"), in.tc.BinDir)
}

func (in *Installer) runChecked(ctx context.Context, binPath string, args []string) (string, error) {
	var out bytes.Buffer
	res, err := in.runner.Run(ctx, proc.Spec{
		Path:   binPath,
		Args:   args,
		Env:    in.ToolchainEnv(),
		Stdout: &out,
		Stderr: &out,
	})
	if err != nil {
		return out.String(), manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("run %s", filepath.Base(binPath)), err)
	}
	if res.ExitCode != 0 {
		return out.String(), fmt.Errorf("%w: %s %s exited with status %d: %s",
			manifest.ErrBootstrap, filepath.Base(binPath), strings.Join(args, " "), res.ExitCode, strings.TrimSpace(out.String()))
	}
	return out.String(), nil
}
