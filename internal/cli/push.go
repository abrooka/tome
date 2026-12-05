package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/abrooka/tome/internal/repo"
)

func newPushCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "push",
		Short: "Upload commits and update the remote branch",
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

			result, err := r.Push(cmd.Context())
			if err != nil {
				return err
			}

			out := cmd.OutOrStdout()
			if result.UpToDate {
				fmt.Fprintln(out, "already up to date")
				return nil
			}
			if result.Uploaded > 0 {
				fmt.Fprintf(out, "uploaded %d object%s\n", result.Uploaded, plural(result.Uploaded))
			}
			fmt.Fprintf(out, "pushed %d commit%s; branch is at %s\n",
				result.Pushed, plural(result.Pushed), shortHash(result.CommitHash))
			return nil
		},
	}
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
