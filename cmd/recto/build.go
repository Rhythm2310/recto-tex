package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/Rhythm2310/recto-tex/internal/bootstrap"
	"github.com/Rhythm2310/recto-tex/internal/config"
	"github.com/Rhythm2310/recto-tex/internal/diagnostics"
	"github.com/Rhythm2310/recto-tex/internal/engine"
	"github.com/Rhythm2310/recto-tex/internal/resolver"
	"github.com/Rhythm2310/recto-tex/internal/ui"
	"github.com/Rhythm2310/recto-tex/pkg/manifest"
	"github.com/Rhythm2310/recto-tex/pkg/texlog"
	"github.com/spf13/cobra"
)

type buildOptions struct {
	Output      string
	SyncTeX     bool
	KeepLogs    bool
	ShellEscape bool
	Offline     bool
	Frozen      bool
	Strict      bool
	MaxPasses   int
	JSON        bool
	NoLock      bool
}

func defaultBuildOptions() buildOptions {
	return buildOptions{
		SyncTeX:   true,
		MaxPasses: 6,
	}
}

func registerBuildFlags(cmd *cobra.Command, opts *buildOptions) {
	f := cmd.Flags()
	f.StringVarP(&opts.Output, "output", "o", "", "output directory or explicit .pdf filename")
	f.BoolVar(&opts.SyncTeX, "synctex", opts.SyncTeX, "emit <jobname>.synctex.gz beside PDF")
	f.BoolVar(&opts.KeepLogs, "keep-logs", false, "copy raw <jobname>.log beside PDF")
	f.BoolVar(&opts.ShellEscape, "shell-escape", false, "enable \\write18 shell escape")
	f.BoolVar(&opts.Offline, "offline", false, "disable all network calls")
	f.BoolVar(&opts.Frozen, "frozen", false, "require recto.lock and forbid undeclared packages")
	f.BoolVar(&opts.Strict, "strict", false, "surface box warnings and fail on unresolved warnings")
	f.IntVar(&opts.MaxPasses, "max-passes", opts.MaxPasses, "maximum compilation passes (1..15)")
	f.BoolVar(&opts.JSON, "json", false, "emit structured JSON build report to stdout")
	f.BoolVar(&opts.NoLock, "no-lock", false, "do not create or update recto.lock")
}

func newBuildCommand(ctx context.Context, app *cliApp) *cobra.Command {
	opts := defaultBuildOptions()
	cmd := &cobra.Command{
		Use:   "build [file.tex]",
		Short: "Compile a LuaLaTeX document to PDF",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			return runBuild(ctx, c, app, args, opts)
		},
	}
	registerBuildFlags(cmd, &opts)
	return cmd
}

type preparedBuild struct {
	entryTex string
	paths    config.Paths
	tc       bootstrap.Toolchain
	resPtr   *resolver.Resolver
}

func runBuild(ctx context.Context, cmd *cobra.Command, app *cliApp, args []string, opts buildOptions) error {
	prep, err := validateAndPrepareBuild(ctx, cmd, app, args, &opts)
	if err != nil {
		return err
	}
	_, err = runPreparedBuild(ctx, cmd, app, prep, opts)
	return err
}

func validateAndPrepareBuild(ctx context.Context, cmd *cobra.Command, app *cliApp, args []string, opts *buildOptions) (preparedBuild, error) {
	cfg := app.project.Config
	mergeBuildConfig(cmd, cfg.Build, opts)

	if opts.MaxPasses < manifest.MinPasses || opts.MaxPasses > manifest.MaxPasses {
		return preparedBuild{}, fmt.Errorf("%w: --max-passes=%d must be between %d and %d",
			manifest.ErrCLI, opts.MaxPasses, manifest.MinPasses, manifest.MaxPasses)
	}

	workDir, err := os.Getwd()
	if err != nil {
		return preparedBuild{}, fmt.Errorf("build: get working directory: %w", err)
	}
	explicitArg := ""
	if len(args) > 0 {
		explicitArg = args[0]
	}
	entryTex, err := config.ResolveEntry(app.project.Root, workDir, explicitArg, cfg)
	if err != nil {
		return preparedBuild{}, err
	}

	home, _ := os.UserHomeDir()
	paths, err := config.ResolvePaths(runtime.GOOS, app.getenv, home)
	if err != nil {
		return preparedBuild{}, manifest.WrapCode(manifest.ErrBootstrap, "resolve Recto data paths", err)
	}

	tc, err := bootstrap.EnsureToolchain(ctx, bootstrap.EnsureOptions{
		Paths:           paths,
		Mode:            cfg.Toolchain.Mode,
		TinyTeXVersion:  cfg.Toolchain.TinyTeXVersion,
		Repository:      cfg.Toolchain.Repository,
		TeXRootOverride: app.opts.TeXRoot,
		UseSystemTeX:    app.opts.UseSystemTeX,
		Offline:         opts.Offline,
		Runner:          app.runner,
		Theme:           app.theme,
		Getenv:          app.getenv,
	})
	if err != nil {
		if opts.JSON {
			_ = diagnostics.RenderJSON(cmd.OutOrStdout(), diagnostics.BuildReport{
				Success:     false,
				Diagnostics: []texlog.Diagnostic{diagnostics.FromError(err)},
			})
			return preparedBuild{}, &renderedError{err: err}
		}
		return preparedBuild{}, err
	}

	resPtr := resolver.New(resolver.Options{
		ProjectRoot:    app.project.Root,
		CachePath:      filepath.Join(paths.CacheDir, "pkg-index.json"),
		Runner:         app.runner,
		Offline:        opts.Offline,
		Frozen:         opts.Frozen,
		NoLock:         opts.NoLock,
		ExtraPackages:  cfg.Packages.Extra,
		TinyTeXVersion: cfg.Toolchain.TinyTeXVersion,
		Repository:     cfg.Toolchain.Repository,
		Getenv:         app.getenv,
	})

	return preparedBuild{
		entryTex: entryTex,
		paths:    paths,
		tc:       tc,
		resPtr:   resPtr,
	}, nil
}

func runPreparedBuild(ctx context.Context, cmd *cobra.Command, app *cliApp, prep preparedBuild, opts buildOptions) (engine.BuildResult, error) {
	cfg := app.project.Config
	var sp *ui.Spinner
	if !opts.JSON && !app.opts.Quiet {
		sp = ui.NewSpinner(app.theme, "preparing workspace")
		sp.Start()
	}

	res, buildErr := engine.Build(ctx, engine.BuildOptions{
		ProjectRoot:      app.project.Root,
		EntryTex:         prep.entryTex,
		OutputDir:        cfg.Project.OutputDir,
		Output:           opts.Output,
		Jobname:          cfg.Project.Jobname,
		Toolchain:        prep.tc,
		Runner:           app.runner,
		Resolver:         prep.resPtr,
		SyncTeX:          opts.SyncTeX,
		KeepLogs:         opts.KeepLogs,
		ShellEscape:      opts.ShellEscape,
		Strict:           opts.Strict,
		Verbose:          app.opts.Verbose,
		Quiet:            app.opts.Quiet,
		Offline:          opts.Offline,
		Frozen:           opts.Frozen,
		MaxPasses:        opts.MaxPasses,
		FontDirs:         cfg.Fonts.Dirs,
		FallbackCacheDir: prep.paths.CacheDir,
		VerboseWriter:    cmd.ErrOrStderr(),
		Getenv:           app.getenv,
		OnStatus: func(msg string) {
			if sp != nil {
				sp.Update(msg)
			}
		},
	})
	if sp != nil {
		sp.Stop("")
	}

	if opts.JSON {
		report := diagnostics.BuildReport{
			Success:           buildErr == nil,
			PDFPath:           res.Artifacts.PDFPath,
			Pages:             res.PageCount,
			Passes:            res.Passes,
			DurationMs:        res.Duration.Milliseconds(),
			InstalledPackages: res.InstalledPackages,
			Diagnostics:       flattenFiltered(res.Filtered),
		}
		if jsonErr := diagnostics.RenderJSON(cmd.OutOrStdout(), report); jsonErr != nil {
			return res, jsonErr
		}
		if buildErr != nil {
			return res, &renderedError{err: buildErr}
		}
		return res, nil
	}

	if buildErr != nil {
		if ctx.Err() != nil {
			return res, buildErr
		}
		filtered := res.Filtered
		if len(filtered.Errors) == 0 && !filtered.StrictFailed {
			filtered.Errors = append(filtered.Errors, diagnostics.FromError(buildErr))
		}
		diagnostics.Render(cmd.ErrOrStderr(), app.theme, app.project.Root, filtered)
		return res, &renderedError{err: buildErr}
	}

	if !app.opts.Quiet {
		if len(res.Filtered.Warnings) > 0 || len(res.Filtered.BoxWarnings) > 0 || res.Filtered.SuppressedWarnings > 0 {
			diagnostics.Render(cmd.ErrOrStderr(), app.theme, app.project.Root, res.Filtered)
		}
		if len(res.InstalledPackages) > 0 {
			_, _ = fmt.Fprintln(cmd.OutOrStdout(), app.theme.FormatInstallNotice(res.InstalledPackages, prep.resPtr.FontUpdated()))
		}
		_, _ = fmt.Fprintln(cmd.OutOrStdout(), app.theme.FormatBuildSuccess(
			filepath.Base(res.Artifacts.PDFPath),
			res.PageCount,
			res.Passes,
			res.Duration,
		))
	}
	return res, nil
}

func mergeBuildConfig(cmd *cobra.Command, b manifest.BuildSection, opts *buildOptions) {
	f := cmd.Flags()
	if !f.Changed("synctex") {
		opts.SyncTeX = b.SyncTeX
	}
	if !f.Changed("keep-logs") {
		opts.KeepLogs = b.KeepLogs
	}
	if !f.Changed("shell-escape") {
		opts.ShellEscape = b.ShellEscape
	}
	if !f.Changed("strict") {
		opts.Strict = b.Strict
	}
	if !f.Changed("max-passes") && b.MaxPasses > 0 {
		opts.MaxPasses = b.MaxPasses
	}
}

func flattenFiltered(f diagnostics.FilteredResult) []texlog.Diagnostic {
	out := make([]texlog.Diagnostic, 0, len(f.Errors)+len(f.Warnings)+len(f.BoxWarnings))
	out = append(out, f.Errors...)
	out = append(out, f.Warnings...)
	out = append(out, f.BoxWarnings...)
	return out
}
