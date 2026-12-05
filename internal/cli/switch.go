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
	var force, dryRun, asJSON bool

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
			return runSwitch(cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr(), worktree, args[0], force, dryRun, asJSON)
		},
	}

	cmd.Flags().BoolVarP(&force, "force", "f", false, "discard local changes")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "report what would change without switching")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the preview as JSON (requires --dry-run)")
	return cmd
}

type switchPlanJSON struct {
	AlreadyOn bool     `json:"already_on"`
	Branch    string   `json:"branch"`
	Files     int      `json:"files"`
	Conflicts []string `json:"conflicts"`
	Locked    []string `json:"locked"`
	Commit    string   `json:"commit"`
}

func runSwitch(ctx context.Context, out, progress io.Writer, worktree, name string, force, dryRun, asJSON bool) error {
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
		plan, err := r.SwitchDryRun(ctx, name, force)
		if errors.Is(err, repo.ErrNoPrevious) {
			return errors.New("no previous branch; switch to another branch first")
		}
		if err != nil {
			return err
		}
		if asJSON {
			conflicts, locked := plan.Conflicts, plan.Locked
			if conflicts == nil {
				conflicts = []string{}
			}
			if locked == nil {
				locked = []string{}
			}
			return writeJSON(out, switchPlanJSON{
				AlreadyOn: plan.AlreadyOn,
				Branch:    plan.Branch,
				Files:     plan.Files,
				Conflicts: conflicts,
				Locked:    locked,
				Commit:    plan.CommitHash,
			})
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
		if len(plan.Locked) > 0 {
			fmt.Fprintf(out, "%d file%s held open by another program; close them first:\n",
				len(plan.Locked), plural(len(plan.Locked)))
			for _, path := range plan.Locked {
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
