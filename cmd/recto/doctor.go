package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Rhythm2310/recto-tex/internal/bootstrap"
	"github.com/Rhythm2310/recto-tex/internal/config"
	"github.com/Rhythm2310/recto-tex/internal/proc"
	"github.com/Rhythm2310/recto-tex/internal/resolver"
	"github.com/Rhythm2310/recto-tex/pkg/manifest"
	"github.com/spf13/cobra"
)

type doctorOptions struct {
	Fix     bool
	JSON    bool
	Offline bool
}

type doctorCheck struct {
	Name    string `json:"name"`
	Status  string `json:"status"` // "ok" | "warn" | "fail" | "skip"
	Summary string `json:"summary"`
}

type doctorEnvInfo struct {
	OS      string `json:"os"`
	Arch    string `json:"arch"`
	Libc    string `json:"libc,omitempty"`
	TTY     bool   `json:"tty"`
	Color   bool   `json:"color"`
	DataDir string `json:"data_dir"`
}

type doctorToolchainInfo struct {
	Kind        string `json:"kind,omitempty"`
	Root        string `json:"root,omitempty"`
	BinDir      string `json:"bin_dir,omitempty"`
	TexmfVarDir string `json:"texmf_var_dir,omitempty"`
	Version     string `json:"version,omitempty"`
	ReadOnly    bool   `json:"read_only"`
	Error       string `json:"error,omitempty"`
}

type doctorBinaryInfo struct {
	Name    string `json:"name"`
	Found   bool   `json:"found"`
	Path    string `json:"path,omitempty"`
	Version string `json:"version,omitempty"`
}

type doctorFontDBInfo struct {
	Path       string `json:"path,omitempty"`
	Present    bool   `json:"present"`
	Readable   bool   `json:"readable"`
	AgeSeconds int64  `json:"age_seconds"`
	Stale      bool   `json:"stale"`
	Rebuilt    bool   `json:"rebuilt"`
}

type doctorNetworkInfo struct {
	Skipped     bool   `json:"skipped"`
	GitHubOK    bool   `json:"github_ok"`
	GitHubError string `json:"github_error,omitempty"`
	MirrorURL   string `json:"mirror_url,omitempty"`
	MirrorOK    bool   `json:"mirror_ok"`
	MirrorError string `json:"mirror_error,omitempty"`
}

type doctorDiskInfo struct {
	TinyTeXBytes      int64 `json:"tinytex_bytes"`
	GlobalCacheBytes  int64 `json:"global_cache_bytes"`
	DownloadsBytes    int64 `json:"downloads_bytes"`
	ProjectCacheBytes int64 `json:"project_cache_bytes"`
}

type doctorReport struct {
	Healthy      bool                `json:"healthy"`
	Checks       []doctorCheck       `json:"checks"`
	Environment  doctorEnvInfo       `json:"environment"`
	Toolchain    doctorToolchainInfo `json:"toolchain"`
	Binaries     []doctorBinaryInfo  `json:"binaries"`
	FontDB       doctorFontDBInfo    `json:"font_db"`
	Network      doctorNetworkInfo   `json:"network"`
	DiskUsage    doctorDiskInfo      `json:"disk_usage"`
	FixesApplied []string            `json:"fixes_applied,omitempty"`
}

func newDoctorCommand(ctx context.Context, app *cliApp) *cobra.Command {
	var opts doctorOptions
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Check environment, TinyTeX, font database, and cache health",
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			return runDoctor(ctx, c, app, opts)
		},
	}
	cmd.Flags().BoolVar(&opts.Fix, "fix", false, "rebuild stale font DB and prune orphaned staging directories")
	cmd.Flags().BoolVar(&opts.JSON, "json", false, "emit diagnostics as JSON")
	cmd.Flags().BoolVar(&opts.Offline, "offline", false, "skip network reachability checks")
	return cmd
}

func runDoctor(ctx context.Context, cmd *cobra.Command, app *cliApp, opts doctorOptions) error {
	home, _ := os.UserHomeDir()
	paths, err := config.ResolvePaths(runtime.GOOS, app.getenv, home)
	if err != nil {
		return manifest.WrapCode(manifest.ErrBootstrap, "resolve Recto data paths", err)
	}
	cfg := app.project.Config

	report := doctorReport{
		Healthy: true,
		Checks:  make([]doctorCheck, 0, 6),
	}

	// Check 1: Host OS, architecture, Linux libc, and terminal capabilities.
	var libc string
	if runtime.GOOS == "linux" {
		libc = string(bootstrap.DetectLinuxLibc())
	}
	report.Environment = doctorEnvInfo{
		OS:      runtime.GOOS,
		Arch:    runtime.GOARCH,
		Libc:    libc,
		TTY:     app.theme.Interactive(),
		Color:   app.theme.ColorEnabled(),
		DataDir: paths.DataDir,
	}
	envSummary := fmt.Sprintf("%s/%s (tty=%v, color=%v)", runtime.GOOS, runtime.GOARCH, report.Environment.TTY, report.Environment.Color)
	if libc != "" {
		envSummary = fmt.Sprintf("%s/%s (%s, tty=%v, color=%v)", runtime.GOOS, runtime.GOARCH, libc, report.Environment.TTY, report.Environment.Color)
	}
	report.Checks = append(report.Checks, doctorCheck{
		Name:    "Environment",
		Status:  "ok",
		Summary: envSummary,
	})

	// Optional pre-check --fix: prune orphaned tinytex.staging-* directories.
	if opts.Fix {
		pruned := pruneOrphanedStagingDirs(paths.DataDir)
		report.FixesApplied = append(report.FixesApplied, pruned...)
	}

	// Check 2: Active TeX distribution discovery (without initiating a download).
	tc, tcErr := bootstrap.EnsureToolchain(ctx, bootstrap.EnsureOptions{
		Paths:           paths,
		Mode:            cfg.Toolchain.Mode,
		TinyTeXVersion:  cfg.Toolchain.TinyTeXVersion,
		Repository:      cfg.Toolchain.Repository,
		TeXRootOverride: app.opts.TeXRoot,
		UseSystemTeX:    app.opts.UseSystemTeX,
		Offline:         true,
		Runner:          app.runner,
		Theme:           app.theme,
		Getenv:          app.getenv,
	})
	if tcErr != nil {
		report.Healthy = false
		report.Toolchain = doctorToolchainInfo{
			Error: tcErr.Error(),
		}
		report.Checks = append(report.Checks, doctorCheck{
			Name:    "Toolchain",
			Status:  "fail",
			Summary: tcErr.Error(),
		})
	} else {
		report.Toolchain = doctorToolchainInfo{
			Kind:        tc.Kind,
			Root:        tc.Root,
			BinDir:      tc.BinDir,
			TexmfVarDir: tc.TexmfVarDir,
			Version:     tc.Version,
			ReadOnly:    tc.ReadOnly,
		}
		status := "ok"
		summary := fmt.Sprintf("%s at %s", tc.Kind, tc.Root)
		if tc.ReadOnly {
			status = "warn"
			summary += " (read-only)"
		}
		report.Checks = append(report.Checks, doctorCheck{
			Name:    "Toolchain",
			Status:  status,
			Summary: summary,
		})
	}

	// Check 3: Binary availability & versions.
	var installerEnv []string
	if tcErr == nil {
		installerEnv = resolver.NewInstaller(app.runner, tc).ToolchainEnv()
	}
	requiredTools := []string{"lualatex", "tlmgr", "luaotfload-tool", "biber", "bibtex", "makeindex"}
	missingCore := make([]string, 0)
	for _, tool := range requiredTools {
		binInfo := inspectBinary(ctx, app.runner, tc.BinDir, tool, installerEnv)
		report.Binaries = append(report.Binaries, binInfo)
		if !binInfo.Found && (tool == "lualatex" || tool == "luaotfload-tool") {
			missingCore = append(missingCore, tool)
		}
	}
	if len(missingCore) > 0 {
		report.Healthy = false
		report.Checks = append(report.Checks, doctorCheck{
			Name:    "Binaries",
			Status:  "fail",
			Summary: "missing core binaries: " + strings.Join(missingCore, ", "),
		})
	} else {
		foundCount := 0
		for _, b := range report.Binaries {
			if b.Found {
				foundCount++
			}
		}
		report.Checks = append(report.Checks, doctorCheck{
			Name:    "Binaries",
			Status:  "ok",
			Summary: fmt.Sprintf("%d/%d tools detected", foundCount, len(report.Binaries)),
		})
	}

	// Apply remaining --fix repairs if requested and toolchain is healthy.
	if opts.Fix && tcErr == nil {
		if !tc.ReadOnly && tc.TlmgrPath != "" {
			if repaired := repairTlmgrOptions(ctx, app.runner, tc.TlmgrPath, installerEnv); repaired {
				report.FixesApplied = append(report.FixesApplied, "reset tlmgr options (docfiles=0, srcfiles=0, autobackup=0)")
			}
		}
		if err := resolver.NewInstaller(app.runner, tc).RefreshFontDB(ctx); err == nil {
			report.FontDB.Rebuilt = true
			report.FixesApplied = append(report.FixesApplied, "rebuilt luaotfload font database")
		}
	}

	// Check 4: LuaTeX font database inspection.
	texmfVar := paths.TexmfVarDir
	if tcErr == nil && tc.TexmfVarDir != "" {
		texmfVar = tc.TexmfVarDir
	}
	fontDB := inspectFontDB(texmfVar)
	fontDB.Rebuilt = report.FontDB.Rebuilt
	report.FontDB = fontDB
	fontStatus := "ok"
	fontSummary := fontDB.Path
	if !fontDB.Present {
		fontStatus = "warn"
		fontSummary = "font database not found (will initialize on first build or via --fix)"
	} else if !fontDB.Readable {
		fontStatus = "fail"
		report.Healthy = false
		fontSummary = "font database unreadable: " + fontDB.Path
	} else if fontDB.Stale {
		fontStatus = "warn"
		fontSummary = fmt.Sprintf("font database older than 90 days (%s)", fontDB.Path)
	}
	report.Checks = append(report.Checks, doctorCheck{
		Name:    "Font DB",
		Status:  fontStatus,
		Summary: fontSummary,
	})

	// Check 5: Network reachability to GitHub & CTAN mirror.
	offline := opts.Offline || app.getenv("RECTO_OFFLINE") == "1"
	netInfo := checkDoctorNetwork(ctx, offline, cfg.Toolchain.Repository)
	report.Network = netInfo
	netStatus := "ok"
	netSummary := "GitHub & CTAN mirror reachable"
	if netInfo.Skipped {
		netStatus = "skip"
		netSummary = "skipped (--offline)"
	} else if !netInfo.GitHubOK || !netInfo.MirrorOK {
		netStatus = "warn"
		var parts []string
		if !netInfo.GitHubOK {
			parts = append(parts, "github: "+netInfo.GitHubError)
		}
		if !netInfo.MirrorOK {
			parts = append(parts, "mirror: "+netInfo.MirrorError)
		}
		netSummary = strings.Join(parts, "; ")
	}
	report.Checks = append(report.Checks, doctorCheck{
		Name:    "Network",
		Status:  netStatus,
		Summary: netSummary,
	})

	// Check 6: Disk usage summary across TinyTeX, global cache, downloads, and project cache.
	projCacheDir := filepath.Join(app.project.Root, ".recto", "cache")
	report.DiskUsage = doctorDiskInfo{
		TinyTeXBytes:      dirDiskUsage(paths.TinyTeXDir),
		GlobalCacheBytes:  dirDiskUsage(paths.CacheDir),
		DownloadsBytes:    dirDiskUsage(paths.DownloadsDir),
		ProjectCacheBytes: dirDiskUsage(projCacheDir),
	}
	report.Checks = append(report.Checks, doctorCheck{
		Name:   "Disk Usage",
		Status: "ok",
		Summary: fmt.Sprintf("tinytex=%s, global-cache=%s, downloads=%s, project-cache=%s",
			formatBytes(report.DiskUsage.TinyTeXBytes),
			formatBytes(report.DiskUsage.GlobalCacheBytes),
			formatBytes(report.DiskUsage.DownloadsBytes),
			formatBytes(report.DiskUsage.ProjectCacheBytes)),
	})

	if opts.JSON {
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			return fmt.Errorf("doctor: encode json: %w", err)
		}
		if !report.Healthy {
			return &renderedError{err: manifest.WrapCode(manifest.ErrBootstrap, "doctor detected unhealthy toolchain or binaries", tcErr)}
		}
		return nil
	}

	renderDoctorTable(cmd.OutOrStdout(), app, report)
	if !report.Healthy {
		return &renderedError{err: manifest.WrapCode(manifest.ErrBootstrap, "doctor detected unhealthy toolchain or binaries", tcErr)}
	}
	return nil
}

func pruneOrphanedStagingDirs(dataDir string) []string {
	if dataDir == "" {
		return nil
	}
	entries, err := os.ReadDir(filepath.Clean(dataDir))
	if err != nil {
		return nil
	}
	var pruned []string
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), "tinytex.staging-") {
			target := filepath.Join(dataDir, entry.Name())
			if err := os.RemoveAll(filepath.Clean(target)); err == nil {
				pruned = append(pruned, "pruned orphaned staging dir "+target)
			}
		}
	}
	return pruned
}

func inspectBinary(ctx context.Context, runner proc.Runner, binDir, name string, env []string) doctorBinaryInfo {
	candidates := []string{name}
	if runtime.GOOS == "windows" {
		candidates = []string{name + ".exe", name + ".bat", name + ".cmd", name}
	}

	var binPath string
	if binDir != "" {
		for _, cand := range candidates {
			p := filepath.Join(binDir, cand)
			if info, err := os.Stat(filepath.Clean(p)); err == nil && !info.IsDir() {
				binPath = p
				break
			}
		}
	}
	if binPath == "" {
		if found, err := exec.LookPath(name); err == nil {
			binPath = found
		}
	}
	if binPath == "" {
		return doctorBinaryInfo{Name: name, Found: false}
	}

	vCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var stdout, stderr bytes.Buffer
	_, _ = runner.Run(vCtx, proc.Spec{
		Path:   binPath,
		Args:   []string{"--version"},
		Env:    env,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	ver := firstNonEmptyLine(stdout.String())
	if ver == "" {
		ver = firstNonEmptyLine(stderr.String())
	}
	return doctorBinaryInfo{
		Name:    name,
		Found:   true,
		Path:    binPath,
		Version: ver,
	}
}

func firstNonEmptyLine(s string) string {
	for _, line := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func repairTlmgrOptions(ctx context.Context, runner proc.Runner, tlmgrPath string, env []string) bool {
	pairs := [][2]string{
		{"docfiles", "0"},
		{"srcfiles", "0"},
		{"autobackup", "0"},
	}
	allOK := true
	for _, kv := range pairs {
		var stdout, stderr bytes.Buffer
		_, err := runner.Run(ctx, proc.Spec{
			Path:   tlmgrPath,
			Args:   []string{"option", kv[0], kv[1]},
			Env:    env,
			Stdout: &stdout,
			Stderr: &stderr,
		})
		if err != nil {
			allOK = false
		}
	}
	return allOK
}

func inspectFontDB(texmfVarDir string) doctorFontDBInfo {
	if texmfVarDir == "" {
		return doctorFontDBInfo{}
	}
	namesDir := filepath.Join(texmfVarDir, "luatex-cache", "generic", "names")
	for _, cand := range []string{"luaotfload-names.lua.gz", "luaotfload-names.luc", "luaotfload-names.lua"} {
		p := filepath.Join(namesDir, cand)
		info, err := os.Stat(filepath.Clean(p))
		if err != nil || info.IsDir() {
			continue
		}
		readable := false
		// #nosec G304 -- verifies readability of known luaotfload cache filename under TexmfVarDir.
		if f, openErr := os.Open(filepath.Clean(p)); openErr == nil {
			_ = f.Close()
			readable = true
		}
		age := time.Since(info.ModTime())
		return doctorFontDBInfo{
			Path:       p,
			Present:    true,
			Readable:   readable,
			AgeSeconds: int64(age.Seconds()),
			Stale:      age > 90*24*time.Hour,
		}
	}
	return doctorFontDBInfo{Path: namesDir}
}

func checkDoctorNetwork(ctx context.Context, offline bool, repository string) doctorNetworkInfo {
	mirror := strings.TrimSpace(repository)
	if mirror == "" {
		mirror = "https://mirror.ctan.org/systems/texlive/tlnet"
	}
	if offline {
		return doctorNetworkInfo{
			Skipped:   true,
			MirrorURL: mirror,
		}
	}

	client := bootstrap.NewHTTPClient()
	ghOK, ghErr := probeHTTP(ctx, client, "https://api.github.com/repos/rstudio/tinytex-releases/releases?per_page=1")
	mOK, mErr := probeHTTP(ctx, client, mirror)
	return doctorNetworkInfo{
		GitHubOK:    ghOK,
		GitHubError: ghErr,
		MirrorURL:   mirror,
		MirrorOK:    mOK,
		MirrorError: mErr,
	}
}

func probeHTTP(ctx context.Context, client *http.Client, url string) (bool, string) {
	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodHead, url, nil)
	if err != nil {
		return false, err.Error()
	}
	req.Header.Set("User-Agent", "recto-doctor")
	// #nosec G704 -- probes configured CTAN repository or hardcoded GitHub releases URL.
	resp, err := client.Do(req)
	if err != nil {
		return false, err.Error()
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 400 {
		return false, fmt.Sprintf("HTTP %d", resp.StatusCode)
	}
	return true, ""
}

func dirDiskUsage(root string) int64 {
	if root == "" {
		return 0
	}
	cleanRoot := filepath.Clean(root)
	if _, err := os.Stat(cleanRoot); err != nil {
		return 0
	}
	var total int64
	_ = filepath.WalkDir(cleanRoot, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return fs.SkipDir
		}
		if d == nil || d.IsDir() {
			return nil
		}
		if info, statErr := d.Info(); statErr == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}

func formatBytes(n int64) string {
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case n >= gb:
		return fmt.Sprintf("%.2f GiB", float64(n)/float64(gb))
	case n >= mb:
		return fmt.Sprintf("%.1f MiB", float64(n)/float64(mb))
	case n >= kb:
		return fmt.Sprintf("%.1f KiB", float64(n)/float64(kb))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

func renderDoctorTable(w interface{ Write([]byte) (int, error) }, app *cliApp, report doctorReport) {
	okLine := func(msg string) string {
		return fmt.Sprintf("%s %s", app.theme.Render(app.theme.Success, app.theme.SuccessGlyph()), msg)
	}
	for _, chk := range report.Checks {
		var line string
		switch chk.Status {
		case "ok":
			line = okLine(fmt.Sprintf("%-11s %s", chk.Name, chk.Summary))
		case "warn", "skip":
			line = app.theme.FormatWarning(fmt.Sprintf("%-11s %s", chk.Name, chk.Summary))
		default:
			line = app.theme.FormatError(fmt.Sprintf("%-11s %s", chk.Name, chk.Summary))
		}
		_, _ = fmt.Fprintln(w, line)
	}
	for _, fix := range report.FixesApplied {
		_, _ = fmt.Fprintln(w, okLine("fixed: "+fix))
	}
}
