package main

import (
	"fmt"

	"github.com/Rhythm2310/recto-tex/internal/scaffold"
	"github.com/spf13/cobra"
)

type initOptions struct {
	Template string
	Force    bool
	NoVSCode bool
}

func newInitCommand(app *cliApp) *cobra.Command {
	opts := initOptions{
		Template: "article",
	}
	cmd := &cobra.Command{
		Use:   "init [dir]",
		Short: "Scaffold a modern LuaLaTeX workspace",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			dir := ""
			if len(args) > 0 {
				dir = args[0]
			}
			res, err := scaffold.Generate(scaffold.Options{
				Dir:      dir,
				Template: opts.Template,
				Force:    opts.Force,
				NoVSCode: opts.NoVSCode,
			})
			if err != nil {
				return err
			}
			if !app.opts.Quiet {
				glyph := app.theme.Render(app.theme.Success, app.theme.SuccessGlyph())
				for _, path := range res.Created {
					_, _ = fmt.Fprintf(c.OutOrStdout(), "%s Created %s\n", glyph, path)
				}
				for _, path := range res.Skipped {
					_, _ = fmt.Fprintf(c.OutOrStdout(), "%s\n", app.theme.FormatWarning("Skipped "+path+" (already exists; use --force to overwrite)"))
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&opts.Template, "template", opts.Template, "project template (article|report|thesis|beamer)")
	cmd.Flags().BoolVar(&opts.Force, "force", false, "overwrite existing files")
	cmd.Flags().BoolVar(&opts.NoVSCode, "no-vscode", false, "skip generating .vscode/settings.json")
	return cmd
}
