package main

import (
	"github.com/spf13/cobra"
)

type cleanOptions struct {
	All            bool
	DryRun         bool
	PurgeToolchain bool
}

func newCleanCommand(_ *cliApp) *cobra.Command {
	var opts cleanOptions
	cmd := &cobra.Command{
		Use:   "clean",
		Short: "Remove cached intermediate build artifacts",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return unimplementedNotice("clean", "Epic 6")
		},
	}
	cmd.Flags().BoolVar(&opts.All, "all", false, "also remove global package search cache and orphaned downloads")
	cmd.Flags().BoolVar(&opts.DryRun, "dry-run", false, "print files that would be removed without deleting")
	cmd.Flags().BoolVar(&opts.PurgeToolchain, "purge-toolchain", false, "remove managed TinyTeX installation")
	return cmd
}
