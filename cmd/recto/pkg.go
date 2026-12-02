package main

import (
	"github.com/spf13/cobra"
)

func newPkgCommand(_ *cliApp) *cobra.Command {
	pkgCmd := &cobra.Command{
		Use:   "pkg",
		Short: "Manage TeX Live packages and recto.lock",
	}

	var listLock bool
	listCmd := &cobra.Command{
		Use:   "list",
		Short: "List installed TinyTeX packages or locked dependencies",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return unimplementedNotice("pkg list", "Epic 5")
		},
	}
	listCmd.Flags().BoolVar(&listLock, "lock", false, "list packages pinned in recto.lock")

	pkgCmd.AddCommand(
		&cobra.Command{
			Use:   "install <pkg...>",
			Short: "Install TeX Live packages and update recto.lock",
			Args:  cobra.MinimumNArgs(1),
			RunE: func(_ *cobra.Command, _ []string) error {
				return unimplementedNotice("pkg install", "Epic 5")
			},
		},
		&cobra.Command{
			Use:   "remove <pkg...>",
			Short: "Remove TeX Live packages and prune recto.lock",
			Args:  cobra.MinimumNArgs(1),
			RunE: func(_ *cobra.Command, _ []string) error {
				return unimplementedNotice("pkg remove", "Epic 5")
			},
		},
		listCmd,
		&cobra.Command{
			Use:   "search <query>",
			Short: "Search CTAN packages and files via tlmgr",
			Args:  cobra.ExactArgs(1),
			RunE: func(_ *cobra.Command, _ []string) error {
				return unimplementedNotice("pkg search", "Epic 5")
			},
		},
		&cobra.Command{
			Use:   "sync",
			Short: "Install all packages pinned in recto.lock and [packages].extra",
			Args:  cobra.NoArgs,
			RunE: func(_ *cobra.Command, _ []string) error {
				return unimplementedNotice("pkg sync", "Epic 5")
			},
		},
		&cobra.Command{
			Use:   "update",
			Short: "Update tlmgr, installed packages, and the font database",
			Args:  cobra.NoArgs,
			RunE: func(_ *cobra.Command, _ []string) error {
				return unimplementedNotice("pkg update", "Epic 5")
			},
		},
	)

	return pkgCmd
}
