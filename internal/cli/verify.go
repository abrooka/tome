package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/abrooka/tome/internal/repo"
)

func newVerifyCmd() *cobra.Command {
	var (
		local  bool
		remote bool
		repair bool
	)

	cmd := &cobra.Command{
		Use:   "verify",
		Short: "Verify object integrity",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if local && remote {
				return errors.New("--local and --remote are mutually exclusive")
			}
			if repair && !local {
				return errors.New("--repair requires --local")
			}

			worktree, err := os.Getwd()
			if err != nil {
				return err
			}
			r, err := repo.Open(worktree)
			if err != nil {
				return err
			}
			defer func() { _ = r.Close() }()

			out := cmd.OutOrStdout()
			if local {
				report, err := r.VerifyLocal(cmd.Context(), repair)
				if err != nil {
					return err
				}
				for _, issue := range report.Issues {
					fmt.Fprintf(out, "%s\n", issue)
				}
				fmt.Fprintf(out, "verified %d cached objects, repaired %d, %d issue(s)\n",
					report.Objects, report.Repairs, len(report.Issues))
				if len(report.Issues) > 0 {
					return errors.New("verification failed")
				}
				return nil
			}

			report, err := r.VerifyRemote(cmd.Context())
			if err != nil {
				return err
			}
			for _, issue := range report.Issues {
				fmt.Fprintf(out, "%s\n", issue)
			}
			fmt.Fprintf(out, "verified %d files (%d chunks), %d issue(s)\n",
				report.Files, report.Chunks, len(report.Issues))
			if len(report.Issues) > 0 {
				return errors.New("verification failed")
			}
			return nil
		},
	}

	cmd.Flags().BoolVar(&local, "local", false, "re-hash cached objects instead of backend content")
	cmd.Flags().BoolVar(&remote, "remote", false, "verify stored backend content (default)")
	cmd.Flags().BoolVar(&repair, "repair", false, "re-download corrupt cached objects (requires --local)")
	return cmd
}
