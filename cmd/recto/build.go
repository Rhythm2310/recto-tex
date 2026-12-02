package main

import (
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

func newBuildCommand(_ *cliApp) *cobra.Command {
	opts := defaultBuildOptions()
	cmd := &cobra.Command{
		Use:   "build [file.tex]",
		Short: "Compile a LuaLaTeX document to PDF",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, _ []string) error {
			return unimplementedNotice("build", "Epic 4")
		},
	}
	registerBuildFlags(cmd, &opts)
	return cmd
}
