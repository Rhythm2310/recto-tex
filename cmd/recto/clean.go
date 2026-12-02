package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Rhythm2310/recto-tex/internal/config"
	"github.com/Rhythm2310/recto-tex/pkg/manifest"
	"github.com/spf13/cobra"
)

type cleanOptions struct {
	All            bool
	DryRun         bool
	PurgeToolchain bool
}

func newCleanCommand(ctx context.Context, app *cliApp) *cobra.Command {
	var opts cleanOptions
	cmd := &cobra.Command{
		Use:   "clean",
		Short: "Remove cached intermediate build artifacts",
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			return runClean(ctx, c, app, opts)
		},
	}
	cmd.Flags().BoolVar(&opts.All, "all", false, "also remove global package search cache and orphaned downloads")
	cmd.Flags().BoolVar(&opts.DryRun, "dry-run", false, "print files that would be removed without deleting")
	cmd.Flags().BoolVar(&opts.PurgeToolchain, "purge-toolchain", false, "remove managed TinyTeX installation")
	return cmd
}

type cleanTarget struct {
	label string
	path  string
}

func runClean(ctx context.Context, cmd *cobra.Command, app *cliApp, opts cleanOptions) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	home, _ := os.UserHomeDir()
	paths, err := config.ResolvePaths(runtime.GOOS, app.getenv, home)
	if err != nil {
		return manifest.WrapCode(manifest.ErrBootstrap, "resolve Recto data paths", err)
	}

	out := cmd.OutOrStdout()
	targets := []cleanTarget{
		{
			label: "project cache",
			path:  filepath.Join(app.project.Root, ".recto", "cache"),
		},
	}
	if opts.All {
		targets = append(targets,
			cleanTarget{
				label: "package index cache",
				path:  filepath.Join(paths.CacheDir, "pkg-index.json"),
			},
			cleanTarget{
				label: "downloaded archives",
				path:  paths.DownloadsDir,
			},
		)
	}

	if opts.PurgeToolchain {
		purgePath := paths.TinyTeXDir
		if _, statErr := os.Stat(filepath.Clean(purgePath)); statErr == nil {
			if opts.DryRun {
				targets = append(targets, cleanTarget{label: "managed TinyTeX", path: purgePath})
			} else {
				confirmed, confirmErr := confirmPurge(cmd.InOrStdin(), out, purgePath)
				if confirmErr != nil {
					return fmt.Errorf("clean: read confirmation: %w", confirmErr)
				}
				if confirmed {
					targets = append(targets, cleanTarget{label: "managed TinyTeX", path: purgePath})
				} else {
					_, _ = fmt.Fprintln(out, "Aborted TinyTeX removal.")
				}
			}
		}
	}

	var existing []cleanTarget
	for _, tgt := range targets {
		if _, statErr := os.Stat(filepath.Clean(tgt.path)); statErr == nil {
			existing = append(existing, tgt)
		}
	}

	if len(existing) == 0 {
		if !app.opts.Quiet {
			_, _ = fmt.Fprintln(out, app.theme.Render(app.theme.Muted, "Nothing to clean."))
		}
		return nil
	}

	for _, tgt := range existing {
		if err := ctx.Err(); err != nil {
			return err
		}
		if opts.DryRun {
			_, _ = fmt.Fprintf(out, "would remove %s: %s\n", tgt.label, tgt.path)
			continue
		}
		// #nosec G703 -- removes known Recto cache/download/toolchain paths resolved from config.Paths and project Root.
		if err := os.RemoveAll(filepath.Clean(tgt.path)); err != nil {
			return fmt.Errorf("clean %s (%s): %w", tgt.label, tgt.path, err)
		}
		if !app.opts.Quiet {
			_, _ = fmt.Fprintf(out, "%s Removed %s: %s\n",
				app.theme.Render(app.theme.Success, app.theme.SuccessGlyph()), tgt.label, tgt.path)
		}
	}
	return nil
}

func confirmPurge(in io.Reader, out io.Writer, target string) (bool, error) {
	_, _ = fmt.Fprintf(out, "Remove managed TinyTeX at %s? [y/N]: ", target)
	reader := bufio.NewReader(in)
	line, err := reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	ans := strings.ToLower(strings.TrimSpace(line))
	return ans == "y" || ans == "yes", nil
}
