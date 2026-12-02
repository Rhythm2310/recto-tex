package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"runtime"

	"github.com/Rhythm2310/recto-tex/internal/config"
	"github.com/Rhythm2310/recto-tex/internal/proc"
	"github.com/Rhythm2310/recto-tex/internal/ui"
	"github.com/Rhythm2310/recto-tex/pkg/manifest"
	"github.com/spf13/cobra"
)

// Build metadata injected at release time via -ldflags.
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

type globalOptions struct {
	Verbose      bool
	Quiet        bool
	NoColor      bool
	TeXRoot      string
	UseSystemTeX bool
	ConfigPath   string
	ShowVersion  bool
}

type cliApp struct {
	opts    globalOptions
	getenv  func(string) string
	theme   *ui.Theme
	project config.LoadedProject
	runner  proc.Runner
}

// Execute runs the Recto CLI with the provided context, arguments, and I/O
// streams and returns a deterministic exit code per SPEC.md §6.1.
func Execute(
	ctx context.Context,
	args []string,
	getenv func(string) string,
	stdin io.Reader,
	stdout, stderr io.Writer,
) int {
	if getenv == nil {
		getenv = func(string) string { return "" }
	}

	app := &cliApp{
		getenv: getenv,
		runner: proc.NewOSRunner(),
	}
	rootCmd := newRootCommand(ctx, app, stdout, stderr)
	rootCmd.SetArgs(args)
	rootCmd.SetIn(stdin)
	rootCmd.SetOut(stdout)
	rootCmd.SetErr(stderr)

	err := rootCmd.ExecuteContext(ctx)
	if err == nil {
		return manifest.ExitCodeOK
	}

	if ctx.Err() != nil || errors.Is(err, context.Canceled) {
		return manifest.ExitCodeInterrupted
	}

	if app.theme == nil {
		app.theme = ui.NewTheme(ui.ThemeOptions{
			Out:     stdout,
			ErrOut:  stderr,
			NoColor: app.opts.NoColor,
			Quiet:   app.opts.Quiet,
			Verbose: app.opts.Verbose,
			Getenv:  getenv,
		})
	}
	var rendered *renderedError
	if !errors.As(err, &rendered) {
		_, _ = fmt.Fprintln(stderr, app.theme.FormatError(err.Error()))
	}

	var coded *manifest.CodedError
	if errors.As(err, &coded) {
		return coded.Code
	}
	// Cobra argument/flag/unknown-command errors map to ExitCodeUsage (2).
	return manifest.ExitCodeUsage
}

type renderedError struct {
	err error
}

func (e *renderedError) Error() string { return e.err.Error() }
func (e *renderedError) Unwrap() error { return e.err }

func newRootCommand(ctx context.Context, app *cliApp, stdout, stderr io.Writer) *cobra.Command {
	rootCmd := &cobra.Command{
		Use:           "recto",
		Short:         "LuaLaTeX power. Tectonic simplicity.",
		Long:          "Recto is a zero-configuration LuaLaTeX build tool with isolated TinyTeX bootstrapping, auto-package resolution, and Rust-style diagnostics.",
		SilenceErrors: true,
		SilenceUsage:  true,
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			if err := cmd.Context().Err(); err != nil {
				return err
			}
			app.theme = ui.NewTheme(ui.ThemeOptions{
				Out:     stdout,
				ErrOut:  stderr,
				NoColor: app.opts.NoColor,
				Quiet:   app.opts.Quiet,
				Verbose: app.opts.Verbose,
				Getenv:  app.getenv,
			})
			if app.opts.ShowVersion || cmd.Name() == "help" {
				return nil
			}
			// Root with no subcommand prints help without requiring config.
			if cmd == cmd.Root() {
				return nil
			}
			loaded, err := config.LoadProject(config.LoadOptions{
				ConfigPath: app.opts.ConfigPath,
			})
			if err != nil {
				return err
			}
			app.project = loaded
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			if app.opts.ShowVersion {
				_, _ = fmt.Fprintf(stdout, "recto %s (commit %s, built %s, %s, tinytex %s)\n",
					version, commit, date, runtime.Version(), manifest.DefaultTinyTeXVersion)
				return nil
			}
			return cmd.Help()
		},
	}

	pf := rootCmd.PersistentFlags()
	pf.BoolVarP(&app.opts.Verbose, "verbose", "v", false, "show pass timings, subprocess commands, and suppressed warnings")
	pf.BoolVarP(&app.opts.Quiet, "quiet", "q", false, "suppress progress and warnings; emit only errors")
	pf.BoolVar(&app.opts.NoColor, "no-color", false, "disable ANSI colors")
	pf.StringVar(&app.opts.TeXRoot, "tex-root", "", "override TeX Live / TinyTeX root directory")
	pf.BoolVar(&app.opts.UseSystemTeX, "use-system-tex", false, "force system PATH TeX Live instead of managed TinyTeX")
	pf.StringVar(&app.opts.ConfigPath, "config", "", "explicit path to recto.toml")
	rootCmd.Flags().BoolVar(&app.opts.ShowVersion, "version", false, "print version and toolchain metadata")

	rootCmd.AddCommand(
		newBuildCommand(ctx, app),
		newWatchCommand(app),
		newInitCommand(app),
		newDoctorCommand(app),
		newCleanCommand(app),
		newPkgCommand(ctx, app),
	)

	return rootCmd
}

func unimplementedNotice(subcommand, epic string) error {
	return manifest.WrapCode(manifest.ErrNotImplemented, fmt.Sprintf("`recto %s` is scheduled for %s", subcommand, epic), nil)
}
