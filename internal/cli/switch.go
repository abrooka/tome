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
		Args:  cobra.ExactArgs(1),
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
				fmt.Fprintf(out, "already on branch %s\n", args[0])
				return nil
			case errors.Is(err, repo.ErrDirtyWorkTree):
				return errors.New("working tree has local changes; commit them or use --force")
			case err != nil:
				return err
			}
			fmt.Fprintf(out, "switched to branch %s\n", args[0])
			return nil
		},
	}

	cmd.Flags().BoolVarP(&force, "force", "f", false, "discard local changes")
	return cmd
}
