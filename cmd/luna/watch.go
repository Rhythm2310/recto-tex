package main

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"github.com/Rhythm2310/recto-tex/internal/engine"
	"github.com/Rhythm2310/recto-tex/internal/watcher"
	"github.com/spf13/cobra"
)

type watchOptions struct {
	buildOptions
	Debounce time.Duration
	Clear    bool
}

func newWatchCommand(ctx context.Context, app *cliApp) *cobra.Command {
	opts := watchOptions{
		buildOptions: defaultBuildOptions(),
		Debounce:     150 * time.Millisecond,
	}
	cmd := &cobra.Command{
		Use:   "watch [file.tex]",
		Short: "Watch project files and rebuild incrementally on save",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			return runWatch(ctx, c, app, args, opts)
		},
	}
	registerBuildFlags(cmd, &opts.buildOptions)
	cmd.Flags().DurationVar(&opts.Debounce, "debounce", opts.Debounce, "filesystem trailing-edge debounce duration")
	cmd.Flags().BoolVar(&opts.Clear, "clear", false, "clear terminal before each rebuild")
	return cmd
}

func runWatch(ctx context.Context, cmd *cobra.Command, app *cliApp, args []string, opts watchOptions) error {
	prep, err := validateAndPrepareBuild(ctx, cmd, app, args, &opts.buildOptions)
	if err != nil {
		return err
	}

	debounce := opts.Debounce
	if !cmd.Flags().Changed("debounce") && app.project.Config.Watch.DebounceMs > 0 {
		debounce = time.Duration(app.project.Config.Watch.DebounceMs) * time.Millisecond
	}

	wsPreview, err := engine.PrepareWorkspace(engine.WorkspaceOptions{
		ProjectRoot:      app.project.Root,
		EntryTex:         prep.entryTex,
		OutputDir:        app.project.Config.Project.OutputDir,
		Output:           opts.Output,
		Jobname:          app.project.Config.Project.Jobname,
		FallbackCacheDir: prep.paths.CacheDir,
		Getenv:           app.getenv,
	})
	if err != nil {
		return err
	}

	filter := watcher.NewIgnoreFilter(watcher.IgnoreOptions{
		ProjectRoot:    app.project.Root,
		TargetPDF:      wsPreview.TargetPDF,
		GitignoreLines: watcher.LoadGitignoreLines(app.project.Root),
		ConfigIgnores:  app.project.Config.Watch.Ignore,
	})

	events := make(chan []string, 8)
	tw, err := watcher.NewTreeWatcher(app.project.Root, filter, debounce, func(paths []string) {
		select {
		case events <- paths:
		default:
		}
	})
	if err != nil {
		return err
	}

	watchCtx, cancelWatch := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		tw.Run(watchCtx)
	}()
	defer func() {
		cancelWatch()
		_ = tw.Close()
		wg.Wait()
	}()

	if !app.opts.Quiet && !opts.JSON {
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "%s Watching %s\n",
			app.theme.Render(app.theme.Accent, app.theme.Mark()), app.project.Root)
	}

	return watcher.RunSession(ctx, watcher.SessionConfig{
		Events:      events,
		ClearScreen: opts.Clear,
		Out:         cmd.OutOrStdout(),
		Theme:       app.theme,
		BuildFunc: func(bctx context.Context, _ []string) error {
			res, buildErr := runPreparedBuild(bctx, cmd, app, prep, opts.buildOptions)
			if res.Workspace.CacheDir != "" {
				flsPath := filepath.Join(res.Workspace.CacheDir, res.Workspace.Jobname+".fls")
				_ = tw.SyncFLSDeps(flsPath, prep.tc.Root)
			}
			return buildErr
		},
	})
}
