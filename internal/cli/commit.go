package cli

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/abrooka/tome/internal/repo"
)

func newCommitCmd() *cobra.Command {
	var message string
	var deep bool

	cmd := &cobra.Command{
		Use:   "commit",
		Short: "Record a snapshot of the working tree",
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

			r.CommitProgress = newCommitReporter(cmd.ErrOrStderr())
			r.ScanProgress = newScanReporter(cmd.ErrOrStderr())
			commitHash, err := r.Commit(cmd.Context(), message, repo.CommitOptions{Deep: deep})
			switch {
			case errors.Is(err, repo.ErrNothingToCommit):
				fmt.Fprintln(cmd.OutOrStdout(), "nothing to commit, working tree clean")
				return nil
			case errors.Is(err, repo.ErrEmptyMessage):
				return errors.New("a commit message is required; use -m")
			case err != nil:
				return err
			}

			fmt.Fprintf(cmd.OutOrStdout(), "[%s %s] %s\n",
				r.Config.Branch, commitHash[:7], strings.TrimSpace(message))
			return nil
		},
	}

	cmd.Flags().StringVarP(&message, "message", "m", "", "commit message")
	cmd.Flags().BoolVar(&deep, "deep", false, "hash every file regardless of the stat index")
	return cmd
}
