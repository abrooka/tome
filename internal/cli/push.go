package cli

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/abrooka/tome/internal/repo"
)

func newPushCmd() *cobra.Command {
	var dryRun bool

	cmd := &cobra.Command{
		Use:   "push",
		Short: "Upload commits and update the remote branch",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			worktree, err := os.Getwd()
			if err != nil {
				return err
			}
			return runPush(cmd.Context(), cmd.OutOrStdout(), worktree, dryRun)
		},
	}

	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "report what a push would send without uploading")
	return cmd
}

func runPush(ctx context.Context, out io.Writer, worktree string, dryRun bool) error {
	r, err := repo.Open(worktree)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()

	if dryRun {
		plan, err := r.PushDryRun(ctx)
		if err != nil {
			return err
		}
		if plan.UpToDate {
			fmt.Fprintln(out, "already up to date")
			return nil
		}
		if plan.Objects > 0 {
			fmt.Fprintf(out, "would upload %d object%s (%d bytes)\n",
				plan.Objects, plural(plan.Objects), plan.ObjectBytes)
		}
		fmt.Fprintf(out, "would push %d commit%s; branch would move to %s\n",
			plan.Commits, plural(plan.Commits), shortHash(plan.CommitHash))
		return nil
	}

	result, err := r.Push(ctx)
	if err != nil {
		return err
	}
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
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
