package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/abrooka/tome/internal/update"
	"github.com/abrooka/tome/internal/version"
)

func newSelfUpdateCmd() *cobra.Command {
	var check, prerelease, force bool
	var repo string

	cmd := &cobra.Command{
		Use:   "self-update",
		Short: "Replace this binary with the latest GitHub release",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if repo == "" {
				repo = os.Getenv("TOME_UPDATE_REPO")
			}
			opts := update.Options{
				Repo:       repo,
				Prerelease: prerelease,
				Current:    version.Version,
				APIBase:    os.Getenv("TOME_UPDATE_API"),
				Force:      force,
			}
			ctx := cmd.Context()
			release, err := update.Latest(ctx, opts)
			if err != nil {
				return err
			}
			latest := release.Version()
			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "current: %s\nlatest:  %s\n", version.Version, latest)
			if check {
				return nil
			}
			if version.Version == latest && !force {
				fmt.Fprintln(out, "already up to date")
				return nil
			}

			exe, err := os.Executable()
			if err != nil {
				return err
			}
			if manager := update.PackageManager(exe); manager != "" && !force {
				return fmt.Errorf("tome is installed by %s; upgrade it with the package manager instead (use --force to replace the binary)", manager)
			}
			if err := update.Install(ctx, opts, release); err != nil {
				return err
			}
			fmt.Fprintf(out, "updated to %s\n", latest)
			return nil
		},
	}

	cmd.Flags().BoolVar(&check, "check", false, "report the latest release without installing it")
	cmd.Flags().BoolVar(&prerelease, "prerelease", false, "include alpha, beta and rc releases")
	cmd.Flags().BoolVar(&force, "force", false, "reinstall even when up to date or managed by a package manager")
	cmd.Flags().StringVar(&repo, "repo", update.DefaultRepo, "GitHub repository that publishes releases")

	return cmd
}
