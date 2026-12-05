package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/abrooka/tome/internal/repo"
)

func newPullCmd() *cobra.Command {
	var force bool

	cmd := &cobra.Command{
		Use:   "pull",
		Short: "Update the work tree to the branch head",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			worktree, err := os.Getwd()
			if err != nil {
				return err
			}
			r, err := repo.Open(worktree)
			if err != nil {
				return err
			}
			defer func() { _ = r.Close() }()

			result, err := r.Pull(cmd.Context(), repo.PullOptions{Force: force})
			if errors.Is(err, repo.ErrDirtyWorkTree) {
				return errors.New("working tree has local changes; commit them or use --force")
			}
			if err != nil {
				return err
			}

			out := cmd.OutOrStdout()
			if result.UpToDate {
				fmt.Fprintln(out, "already up to date")
				return nil
			}
			hash := result.CommitHash
			if len(hash) > 7 {
				hash = hash[:7]
			}
			fmt.Fprintf(out, "updated to %s\n", hash)
			return nil
		},
	}

	cmd.Flags().BoolVarP(&force, "force", "f", false, "discard local changes")
	return cmd
}
