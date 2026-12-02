package main

import (
	"time"

	"github.com/spf13/cobra"
)

type watchOptions struct {
	buildOptions
	Debounce time.Duration
	Clear    bool
}

func newWatchCommand(_ *cliApp) *cobra.Command {
	opts := watchOptions{
		buildOptions: defaultBuildOptions(),
		Debounce:     150 * time.Millisecond,
	}
	cmd := &cobra.Command{
		Use:   "watch [file.tex]",
		Short: "Watch project files and rebuild incrementally on save",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, _ []string) error {
			return unimplementedNotice("watch", "Epic 6")
		},
	}
	registerBuildFlags(cmd, &opts.buildOptions)
	cmd.Flags().DurationVar(&opts.Debounce, "debounce", opts.Debounce, "filesystem trailing-edge debounce duration")
	cmd.Flags().BoolVar(&opts.Clear, "clear", false, "clear terminal before each rebuild")
	return cmd
}
