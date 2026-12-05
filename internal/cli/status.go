package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/abrooka/tome/internal/repo"
)

func newStatusCmd() *cobra.Command {
	var deep bool

	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show working tree status",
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

			changes, err := r.Status(cmd.Context(), repo.StatusOptions{Deep: deep})
			if err != nil {
				return err
			}

			out := cmd.OutOrStdout()
			if len(changes) == 0 {
				fmt.Fprintln(out, "nothing to commit, working tree clean")
				return nil
			}
			for _, change := range changes {
				fmt.Fprintf(out, "%c %s\n", changeLetter(change.Kind), change.Path)
			}
			return nil
		},
	}

	cmd.Flags().BoolVar(&deep, "deep", false, "hash every file regardless of the stat index")
	return cmd
}

func changeLetter(kind repo.ChangeKind) byte {
	switch kind {
	case repo.ChangeAdded:
		return 'A'
	case repo.ChangeModified:
		return 'M'
	case repo.ChangeDeleted:
		return 'D'
	default:
		return '?'
	}
}
