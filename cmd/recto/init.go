package main

import (
	"github.com/spf13/cobra"
)

type initOptions struct {
	Template string
	Force    bool
	NoVSCode bool
}

func newInitCommand(_ *cliApp) *cobra.Command {
	opts := initOptions{
		Template: "article",
	}
	cmd := &cobra.Command{
		Use:   "init [dir]",
		Short: "Scaffold a modern LuaLaTeX workspace",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, _ []string) error {
			return unimplementedNotice("init", "Epic 6")
		},
	}
	cmd.Flags().StringVar(&opts.Template, "template", opts.Template, "project template (article|report|thesis|beamer)")
	cmd.Flags().BoolVar(&opts.Force, "force", false, "overwrite existing files")
	cmd.Flags().BoolVar(&opts.NoVSCode, "no-vscode", false, "skip generating .vscode/settings.json")
	return cmd
}
