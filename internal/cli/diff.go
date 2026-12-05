package cli

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/abrooka/tome/internal/repo"
)

func newDiffCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "diff [<commit>] [<commit>]",
		Short: "Compare the work tree or two commit snapshots",
		Long: "Compare the work tree with the branch head by default, with <commit>\n" +
			"when one is given, or two snapshots when two are given. A commit is a\n" +
			"branch name or a commit hash prefix.",
		Args: cobra.MaximumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			worktree, err := os.Getwd()
			if err != nil {
				return err
			}
			return runDiff(cmd.Context(), cmd.OutOrStdout(), worktree, args)
		},
	}
}

func runDiff(ctx context.Context, out io.Writer, worktree string, args []string) error {
	r, err := repo.Open(worktree)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()

	left := r.Config.Branch
	right := ""
	for i, arg := range args {
		if i == 0 {
			left = arg
		} else {
			right = arg
		}
	}

	entries, err := r.Diff(ctx, left, right)
	if err != nil {
		return err
	}
	for _, e := range entries {
		switch e.Kind {
		case repo.ChangeAdded:
			fmt.Fprintf(out, "A\t%d\t%s\n", e.NewSize, e.Path)
		case repo.ChangeModified:
			fmt.Fprintf(out, "M\t%d -> %d\t%s\n", e.OldSize, e.NewSize, e.Path)
		case repo.ChangeDeleted:
			fmt.Fprintf(out, "D\t%d\t%s\n", e.OldSize, e.Path)
		}
	}
	return nil
}
