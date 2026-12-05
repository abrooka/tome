package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/abrooka/tome/internal/repo"
)

func newSwitchCmd() *cobra.Command {
	var force bool

	cmd := &cobra.Command{
		Use:   "switch <branch>",
		Short: "Switch to another branch",
		Long: "Check out another branch. A branch of \"-\" switches back to the\n" +
			"previously checked-out branch.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			worktree, err := os.Getwd()
			if err != nil {
				return err
			}
			r, err := repo.Open(worktree)
			if err != nil {
				return err
			}
			defer func() { _ = r.Close() }()

			err = r.Switch(cmd.Context(), args[0], repo.SwitchOptions{Force: force})
			out := cmd.OutOrStdout()
			switch {
			case errors.Is(err, repo.ErrAlreadyOnBranch):
				fmt.Fprintf(out, "already on branch %s\n", r.Config.Branch)
				return nil
			case errors.Is(err, repo.ErrNoPrevious):
				return errors.New("no previous branch; switch to another branch first")
			case errors.Is(err, repo.ErrDirtyWorkTree):
				return errors.New("working tree has local changes; commit them or use --force")
			case err != nil:
				return err
			}
			fmt.Fprintf(out, "switched to branch %s\n", r.Config.Branch)
			return nil
		},
	}

	cmd.Flags().BoolVarP(&force, "force", "f", false, "discard local changes")
	return cmd
}
