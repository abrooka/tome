package cli

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/abrooka/tome/internal/repo"
)

func newLSCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "ls <commit>",
		Short: "List the paths in a commit snapshot",
		Long: "List the paths in a commit snapshot, one per line as size and path.\n" +
			"<commit> is a branch name or a commit hash prefix.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			worktree, err := os.Getwd()
			if err != nil {
				return err
			}
			return runLS(cmd.Context(), cmd.OutOrStdout(), worktree, args[0])
		},
	}
}

func runLS(ctx context.Context, out io.Writer, worktree, ref string) error {
	r, err := repo.Open(worktree)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()

	files, err := r.ListFiles(ctx, ref)
	if err != nil {
		return err
	}
	for _, f := range files {
		fmt.Fprintf(out, "%d\t%s\n", f.Size, f.Path)
	}
	return nil
}
