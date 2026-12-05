package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/abrooka/tome/internal/repo"
)

func newSwitchCmd() *cobra.Command {
	var force, dryRun bool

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
			return runSwitch(cmd.Context(), cmd.OutOrStdout(), worktree, args[0], force, dryRun)
		},
	}

	cmd.Flags().BoolVarP(&force, "force", "f", false, "discard local changes")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "report what would change without switching")
	return cmd
}

func runSwitch(ctx context.Context, out io.Writer, worktree, name string, force, dryRun bool) error {
	r, err := repo.Open(worktree)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()

	if dryRun {
		plan, err := r.SwitchDryRun(ctx, name, force)
		if errors.Is(err, repo.ErrNoPrevious) {
			return errors.New("no previous branch; switch to another branch first")
		}
		if err != nil {
			return err
		}
		if plan.AlreadyOn {
			fmt.Fprintf(out, "already on branch %s\n", plan.Branch)
			return nil
		}
		fmt.Fprintf(out, "would switch to branch %s, change %d file%s; checkout at %s\n",
			plan.Branch, plan.Files, plural(plan.Files), shortHash(plan.CommitHash))
		if len(plan.Conflicts) > 0 {
			fmt.Fprintf(out, "would be blocked by %d local change%s:\n",
				len(plan.Conflicts), plural(len(plan.Conflicts)))
			for _, path := range plan.Conflicts {
				fmt.Fprintf(out, "  %s\n", path)
			}
		}
		return nil
	}

	err = r.Switch(ctx, name, repo.SwitchOptions{Force: force})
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
}
