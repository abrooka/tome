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

func newPullCmd() *cobra.Command {
	var force, dryRun, asJSON bool

	cmd := &cobra.Command{
		Use:   "pull",
		Short: "Update the work tree to the branch head",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			worktree, err := os.Getwd()
			if err != nil {
				return err
			}
			return runPull(cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr(), worktree, force, dryRun, asJSON)
		},
	}

	cmd.Flags().BoolVarP(&force, "force", "f", false, "discard local changes")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "report what would change without updating the work tree")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the preview as JSON (requires --dry-run)")
	return cmd
}

type pullPlanJSON struct {
	UpToDate  bool     `json:"up_to_date"`
	Commits   int      `json:"commits"`
	Files     int      `json:"files"`
	Conflicts []string `json:"conflicts"`
	Locked    []string `json:"locked"`
	Commit    string   `json:"commit"`
}

func runPull(ctx context.Context, out, progress io.Writer, worktree string, force, dryRun, asJSON bool) error {
	if asJSON && !dryRun {
		return errors.New("--json applies to --dry-run previews only")
	}
	r, err := repo.Open(worktree)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()

	if !dryRun {
		r.Progress = newProgressReporter(progress, "checkout")
	}

	if dryRun {
		plan, err := r.PullDryRun(ctx, force)
		if err != nil {
			return pullError(err)
		}
		if asJSON {
			conflicts, locked := plan.Conflicts, plan.Locked
			if conflicts == nil {
				conflicts = []string{}
			}
			if locked == nil {
				locked = []string{}
			}
			return writeJSON(out, pullPlanJSON{
				UpToDate:  plan.UpToDate,
				Commits:   plan.Commits,
				Files:     plan.Files,
				Conflicts: conflicts,
				Locked:    locked,
				Commit:    plan.CommitHash,
			})
		}
		if plan.UpToDate {
			fmt.Fprintln(out, "already up to date")
			return nil
		}
		fmt.Fprintf(out, "would fast-forward %d commit%s, change %d file%s; branch would move to %s\n",
			plan.Commits, plural(plan.Commits), plan.Files, plural(plan.Files), shortHash(plan.CommitHash))
		if len(plan.Conflicts) > 0 {
			fmt.Fprintf(out, "would be blocked by %d local change%s:\n",
				len(plan.Conflicts), plural(len(plan.Conflicts)))
			for _, path := range plan.Conflicts {
				fmt.Fprintf(out, "  %s\n", path)
			}
		}
		if len(plan.Locked) > 0 {
			fmt.Fprintf(out, "%d file%s held open by another program; close them first:\n",
				len(plan.Locked), plural(len(plan.Locked)))
			for _, path := range plan.Locked {
				fmt.Fprintf(out, "  %s\n", path)
			}
		}
		return nil
	}

	result, err := r.Pull(ctx, repo.PullOptions{Force: force})
	if err != nil {
		return pullError(err)
	}
	if result.UpToDate {
		fmt.Fprintln(out, "already up to date")
		return nil
	}
	fmt.Fprintf(out, "updated to %s\n", shortHash(result.CommitHash))
	return nil
}

func pullError(err error) error {
	if errors.Is(err, repo.ErrDirtyWorkTree) {
		return errors.New("working tree has local changes; commit them or use --force")
	}
	return err
}
