package main

import (
	"github.com/spf13/cobra"
)

type doctorOptions struct {
	Fix  bool
	JSON bool
}

func newDoctorCommand(_ *cliApp) *cobra.Command {
	var opts doctorOptions
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Check environment, TinyTeX, font database, and cache health",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return unimplementedNotice("doctor", "Epic 6")
		},
	}
	cmd.Flags().BoolVar(&opts.Fix, "fix", false, "rebuild stale font DB and prune orphaned staging directories")
	cmd.Flags().BoolVar(&opts.JSON, "json", false, "emit diagnostics as JSON")
	return cmd
}
