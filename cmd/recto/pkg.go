package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/Rhythm2310/recto-tex/internal/bootstrap"
	"github.com/Rhythm2310/recto-tex/internal/config"
	"github.com/Rhythm2310/recto-tex/internal/proc"
	"github.com/Rhythm2310/recto-tex/internal/resolver"
	"github.com/Rhythm2310/recto-tex/pkg/manifest"
	"github.com/spf13/cobra"
)

func newPkgCommand(ctx context.Context, app *cliApp) *cobra.Command {
	pkgCmd := &cobra.Command{
		Use:   "pkg",
		Short: "Manage TeX Live packages and recto.lock",
	}

	var listLock bool
	listCmd := &cobra.Command{
		Use:   "list",
		Short: "List installed TinyTeX packages or locked dependencies",
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			return runPkgList(ctx, c, app, listLock)
		},
	}
	listCmd.Flags().BoolVar(&listLock, "lock", false, "list packages pinned in recto.lock")

	pkgCmd.AddCommand(
		&cobra.Command{
			Use:   "install <pkg...>",
			Short: "Install TeX Live packages and update recto.lock",
			Args:  cobra.MinimumNArgs(1),
			RunE: func(c *cobra.Command, args []string) error {
				return runPkgInstall(ctx, c, app, args)
			},
		},
		&cobra.Command{
			Use:   "remove <pkg...>",
			Short: "Remove TeX Live packages and prune recto.lock",
			Args:  cobra.MinimumNArgs(1),
			RunE: func(c *cobra.Command, args []string) error {
				return runPkgRemove(ctx, c, app, args)
			},
		},
		listCmd,
		&cobra.Command{
			Use:   "search <query>",
			Short: "Search CTAN packages and files via tlmgr",
			Args:  cobra.ExactArgs(1),
			RunE: func(c *cobra.Command, args []string) error {
				return runPkgSearch(ctx, c, app, args[0])
			},
		},
		&cobra.Command{
			Use:   "sync",
			Short: "Install all packages pinned in recto.lock and [packages].extra",
			Args:  cobra.NoArgs,
			RunE: func(c *cobra.Command, _ []string) error {
				return runPkgSync(ctx, c, app)
			},
		},
		&cobra.Command{
			Use:   "update",
			Short: "Update tlmgr, installed packages, and the font database",
			Args:  cobra.NoArgs,
			RunE: func(c *cobra.Command, _ []string) error {
				return runPkgUpdate(ctx, c, app)
			},
		},
	)

	return pkgCmd
}

func resolvePkgContext(ctx context.Context, app *cliApp, offline bool) (config.Paths, bootstrap.Toolchain, error) {
	home, _ := os.UserHomeDir()
	paths, err := config.ResolvePaths(runtime.GOOS, app.getenv, home)
	if err != nil {
		return config.Paths{}, bootstrap.Toolchain{}, manifest.WrapCode(manifest.ErrBootstrap, "resolve Recto data paths", err)
	}
	cfg := app.project.Config
	tc, err := bootstrap.EnsureToolchain(ctx, bootstrap.EnsureOptions{
		Paths:           paths,
		Mode:            cfg.Toolchain.Mode,
		TinyTeXVersion:  cfg.Toolchain.TinyTeXVersion,
		Repository:      cfg.Toolchain.Repository,
		TeXRootOverride: app.opts.TeXRoot,
		UseSystemTeX:    app.opts.UseSystemTeX,
		Offline:         offline,
		Runner:          app.runner,
		Theme:           app.theme,
		Getenv:          app.getenv,
	})
	return paths, tc, err
}

func projectHasLockOrManifest(root string, loaded config.LoadedProject) bool {
	if loaded.HasConfig {
		return true
	}
	info, err := os.Stat(filepath.Join(root, config.LockfileFilename))
	return err == nil && !info.IsDir()
}

func runPkgInstall(ctx context.Context, cmd *cobra.Command, app *cliApp, pkgs []string) error {
	_, tc, err := resolvePkgContext(ctx, app, false)
	if err != nil {
		return err
	}
	inst := resolver.NewInstaller(app.runner, tc)
	metaList, fontUpdated, err := inst.Install(ctx, pkgs, false)
	if err != nil {
		return err
	}

	if projectHasLockOrManifest(app.project.Root, app.project) {
		lockPath := filepath.Join(app.project.Root, config.LockfileFilename)
		lf, _, err := config.LoadLockfile(lockPath)
		if err != nil {
			return err
		}
		for _, m := range metaList {
			config.UpsertLockedPackage(&lf, manifest.LockedPackage{
				Name:     m.Name,
				Revision: m.Revision,
				Reason:   "manual",
				Font:     m.Font,
			})
		}
		if err := config.SaveLockfile(lockPath, lf); err != nil {
			return err
		}
	}

	if !app.opts.Quiet {
		names := make([]string, len(metaList))
		for i, m := range metaList {
			names[i] = m.Name
		}
		_, _ = fmt.Fprintln(cmd.OutOrStdout(), app.theme.FormatInstallNotice(names, fontUpdated))
	}
	return nil
}

func runPkgRemove(ctx context.Context, cmd *cobra.Command, app *cliApp, pkgs []string) error {
	_, tc, err := resolvePkgContext(ctx, app, true)
	if err != nil {
		return err
	}
	inst := resolver.NewInstaller(app.runner, tc)
	if err := inst.Remove(ctx, pkgs); err != nil {
		return err
	}

	lockPath := filepath.Join(app.project.Root, config.LockfileFilename)
	lf, ok, err := config.LoadLockfile(lockPath)
	if err != nil {
		return err
	}
	if ok {
		config.RemoveLockedPackages(&lf, pkgs)
		if err := config.SaveLockfile(lockPath, lf); err != nil {
			return err
		}
	}

	if !app.opts.Quiet {
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "%s Removed %s\n", app.theme.Render(app.theme.Success, app.theme.SuccessGlyph()), strings.Join(pkgs, ", "))
	}
	return nil
}

func runPkgList(ctx context.Context, cmd *cobra.Command, app *cliApp, lockOnly bool) error {
	if lockOnly {
		lockPath := filepath.Join(app.project.Root, config.LockfileFilename)
		lf, ok, err := config.LoadLockfile(lockPath)
		if err != nil {
			return err
		}
		if !ok || len(lf.Packages) == 0 {
			_, _ = fmt.Fprintln(cmd.OutOrStdout(), "No packages pinned in recto.lock.")
			return nil
		}
		for _, p := range lf.Packages {
			fontTag := ""
			if p.Font {
				fontTag = " [font]"
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "%s (rev %d, reason: %s)%s\n", p.Name, p.Revision, p.Reason, fontTag)
		}
		return nil
	}

	_, tc, err := resolvePkgContext(ctx, app, true)
	if err != nil {
		return err
	}
	inst := resolver.NewInstaller(app.runner, tc)
	installedMap, err := inst.ListInstalled(ctx)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(installedMap))
	for k := range installedMap {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, n := range names {
		_, _ = fmt.Fprintln(cmd.OutOrStdout(), n)
	}
	return nil
}

func runPkgSearch(ctx context.Context, cmd *cobra.Command, app *cliApp, query string) error {
	_, tc, err := resolvePkgContext(ctx, app, false)
	if err != nil {
		return err
	}
	inst := resolver.NewInstaller(app.runner, tc)
	tlmgrPath, err := inst.TlmgrPath()
	if err != nil {
		return err
	}
	var out bytes.Buffer
	res, runErr := app.runner.Run(ctx, proc.Spec{
		Path:   tlmgrPath,
		Args:   []string{"search", "--global", query},
		Env:    inst.ToolchainEnv(),
		Stdout: &out,
		Stderr: &out,
	})
	if runErr != nil {
		return manifest.WrapCode(manifest.ErrBootstrap, "tlmgr search", runErr)
	}
	if res.ExitCode != 0 {
		return fmt.Errorf("%w: tlmgr search exited with code %d: %s",
			manifest.ErrBootstrap, res.ExitCode, strings.TrimSpace(out.String()))
	}
	_, _ = fmt.Fprint(cmd.OutOrStdout(), out.String())
	return nil
}

func runPkgSync(ctx context.Context, cmd *cobra.Command, app *cliApp) error {
	paths, tc, err := resolvePkgContext(ctx, app, false)
	if err != nil {
		return err
	}
	res := resolver.New(resolver.Options{
		ProjectRoot:    app.project.Root,
		CachePath:      filepath.Join(paths.CacheDir, "pkg-index.json"),
		Runner:         app.runner,
		ExtraPackages:  app.project.Config.Packages.Extra,
		TinyTeXVersion: app.project.Config.Toolchain.TinyTeXVersion,
		Repository:     app.project.Config.Toolchain.Repository,
		Getenv:         app.getenv,
	})
	installed, err := res.SyncLockfile(ctx, tc)
	if err != nil {
		return err
	}
	if !app.opts.Quiet {
		if len(installed) == 0 {
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "%s All locked packages are already installed.\n", app.theme.Render(app.theme.Success, app.theme.SuccessGlyph()))
		} else {
			_, _ = fmt.Fprintln(cmd.OutOrStdout(), app.theme.FormatInstallNotice(installed, res.FontUpdated()))
		}
	}
	return nil
}

func runPkgUpdate(ctx context.Context, cmd *cobra.Command, app *cliApp) error {
	_, tc, err := resolvePkgContext(ctx, app, false)
	if err != nil {
		return err
	}
	inst := resolver.NewInstaller(app.runner, tc)
	if err := inst.UpdateAll(ctx); err != nil {
		return err
	}
	if !app.opts.Quiet {
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "%s Updated TinyTeX packages and font index.\n", app.theme.Render(app.theme.Success, app.theme.SuccessGlyph()))
	}
	return nil
}
