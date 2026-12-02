package bootstrap

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Rhythm2310/recto-tex/internal/proc"
	"github.com/Rhythm2310/recto-tex/pkg/manifest"
)

var coreLuaLaTeXPackages = []string{
	"luatex",
	"lualatex-math",
	"luatexbase",
	"fontspec",
	"luaotfload",
	"microtype",
	"unicode-math",
	"amsmath",
	"graphics",
	"hyperref",
	"xcolor",
	"etoolbox",
}

// ProvisionConfig configures post-extract TinyTeX tlmgr and font DB setup.
type ProvisionConfig struct {
	BinDir      string
	TexmfVarDir string
	Repository  string
}

// ProvisionTinyTeX configures tlmgr options, handles annual TeX Live freeze
// mismatches, installs the core LuaLaTeX package baseline, and initializes the
// isolated luaotfload font cache in TexmfVarDir.
func ProvisionTinyTeX(ctx context.Context, runner proc.Runner, cfg ProvisionConfig) error {
	if runner == nil {
		runner = proc.NewOSRunner()
	}
	if cfg.TexmfVarDir != "" {
		if err := os.MkdirAll(cfg.TexmfVarDir, 0o750); err != nil {
			return manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("create TEXMFVAR %s", cfg.TexmfVarDir), err)
		}
	}

	tlmgrPath, err := resolveToolBinary(cfg.BinDir, "tlmgr", "tlmgr.bat", "tlmgr.exe")
	if err != nil {
		return err
	}
	env := buildToolchainEnv(cfg.BinDir, cfg.TexmfVarDir)

	optionPairs := [][2]string{
		{"docfiles", "0"},
		{"srcfiles", "0"},
		{"autobackup", "0"},
	}
	if repo := strings.TrimSpace(cfg.Repository); repo != "" {
		optionPairs = append(optionPairs, [2]string{"repository", repo})
	}
	for _, opt := range optionPairs {
		if _, err := runToolChecked(ctx, runner, tlmgrPath, []string{"option", opt[0], opt[1]}, env); err != nil {
			return err
		}
	}

	// Probe CTAN reachability and detect TeX Live spring freeze mismatch.
	probeOut, probeRes, probeErr := runToolCapture(ctx, runner, tlmgrPath, []string{"update", "--list"}, env)
	if probeErr != nil {
		return probeErr
	}
	if probeRes.ExitCode != 0 && strings.Contains(probeOut, "Remote repository is newer than local") && strings.TrimSpace(cfg.Repository) == "" {
		year := extractLocalTeXLiveYear(probeOut)
		historicURL := fmt.Sprintf("https://ftp.math.utah.edu/pub/tex/historic/systems/texlive/%d/tlnet-final", year)
		if _, err := runToolChecked(ctx, runner, tlmgrPath, []string{"option", "repository", historicURL}, env); err != nil {
			return err
		}
	}

	installArgs := append([]string{"install"}, coreLuaLaTeXPackages...)
	if _, err := runToolChecked(ctx, runner, tlmgrPath, installArgs, env); err != nil {
		return err
	}

	luaotfloadPath, err := resolveToolBinary(cfg.BinDir, "luaotfload-tool", "luaotfload-tool.exe", "luaotfload-tool.bat")
	if err != nil {
		return err
	}
	if _, err := runToolChecked(ctx, runner, luaotfloadPath, []string{"--update", "--quiet"}, env); err != nil {
		return err
	}
	return nil
}

func resolveToolBinary(binDir string, candidates ...string) (string, error) {
	for _, name := range candidates {
		p := filepath.Join(binDir, name)
		info, err := os.Stat(p)
		if err == nil && !info.IsDir() {
			return p, nil
		}
	}
	return "", fmt.Errorf("%w: could not find %s in %s", manifest.ErrBootstrap, strings.Join(candidates, "/"), binDir)
}

func buildToolchainEnv(binDir, texmfVarDir string) []string {
	base := os.Environ()
	out := make([]string, 0, len(base)+2)
	pathSet := false
	texmfSet := false

	for _, kv := range base {
		switch {
		case strings.HasPrefix(strings.ToUpper(kv), "PATH="):
			key, val, _ := strings.Cut(kv, "=")
			out = append(out, key+"="+binDir+string(os.PathListSeparator)+val)
			pathSet = true
		case texmfVarDir != "" && strings.HasPrefix(kv, "TEXMFVAR="):
			out = append(out, "TEXMFVAR="+texmfVarDir)
			texmfSet = true
		default:
			out = append(out, kv)
		}
	}
	if !pathSet {
		out = append(out, "PATH="+binDir)
	}
	if texmfVarDir != "" && !texmfSet {
		out = append(out, "TEXMFVAR="+texmfVarDir)
	}
	return out
}

func runToolChecked(ctx context.Context, runner proc.Runner, binPath string, args, env []string) (string, error) {
	out, res, err := runToolCapture(ctx, runner, binPath, args, env)
	if err != nil {
		return out, err
	}
	if res.ExitCode != 0 {
		return out, fmt.Errorf("%w: %s %s exited with status %d: %s",
			manifest.ErrBootstrap, filepath.Base(binPath), strings.Join(args, " "), res.ExitCode, strings.TrimSpace(out))
	}
	return out, nil
}

func runToolCapture(ctx context.Context, runner proc.Runner, binPath string, args, env []string) (string, proc.Result, error) {
	var combined bytes.Buffer
	res, err := runner.Run(ctx, proc.Spec{
		Path:   binPath,
		Args:   args,
		Env:    env,
		Stdout: &combined,
		Stderr: &combined,
	})
	if err != nil {
		return combined.String(), res, manifest.WrapCode(manifest.ErrBootstrap, fmt.Sprintf("run %s", filepath.Base(binPath)), err)
	}
	return combined.String(), res, nil
}

func extractLocalTeXLiveYear(msg string) int {
	idx := strings.Index(msg, "(")
	if idx >= 0 {
		rest := msg[idx+1:]
		fields := strings.Fields(rest)
		if len(fields) > 0 {
			if y, err := strconv.Atoi(strings.Trim(fields[0], "()<>:,")); err == nil && y >= 2020 && y <= 2100 {
				return y
			}
		}
	}
	return manifest.DefaultTeXLiveYear
}
