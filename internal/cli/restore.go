package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/abrooka/tome/internal/repo"
)

func newRestoreCmd() *cobra.Command {
	var force, dryRun, asJSON bool

	cmd := &cobra.Command{
		Use:   "restore <commit>:<path>",
		Short: "Restore files from a commit into the work tree",
		Long: "Write one file, or every file below a directory, from a commit back\n" +
			"into the work tree and update the stat entries. <commit> is a branch\n" +
			"name or a commit hash prefix. Files whose current content differs are\n" +
			"only replaced with --force.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			worktree, err := os.Getwd()
			if err != nil {
				return err
			}
			return runRestore(cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr(), worktree, args[0], force, dryRun, asJSON)
		},
	}

	cmd.Flags().BoolVarP(&force, "force", "f", false, "overwrite local changes")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "report what would be written without restoring")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the preview as JSON (requires --dry-run)")
	return cmd
}

type restorePlanJSON struct {
	Commit    string   `json:"commit"`
	Files     []string `json:"files"`
	Unchanged []string `json:"unchanged"`
	Blocked   []string `json:"blocked"`
}

func runRestore(ctx context.Context, out, progress io.Writer, worktree, spec string, force, dryRun, asJSON bool) error {
	if asJSON && !dryRun {
		return errors.New("--json applies to --dry-run previews only")
	}
	ref, filePath, ok := strings.Cut(spec, ":")
	if !ok || ref == "" || filePath == "" {
		return errors.New("expected <commit>:<path>")
	}
	r, err := repo.Open(worktree)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()

	if !dryRun {
		r.Progress = newProgressReporter(progress, "restore")
	}

	if dryRun {
		plan, err := r.RestoreDryRun(ctx, ref, filePath, force)
		if err != nil {
			return err
		}
		if asJSON {
			files, unchanged, blocked := plan.Files, plan.Unchanged, plan.Blocked
			if files == nil {
				files = []string{}
			}
			if unchanged == nil {
				unchanged = []string{}
			}
			if blocked == nil {
				blocked = []string{}
			}
			return writeJSON(out, restorePlanJSON{
				Commit:    plan.CommitHash,
				Files:     files,
				Unchanged: unchanged,
				Blocked:   blocked,
			})
		}
		fmt.Fprintf(out, "would restore %d file%s from %s\n",
			len(plan.Files), plural(len(plan.Files)), shortHash(plan.CommitHash))
		for _, path := range plan.Files {
			fmt.Fprintf(out, "  %s\n", path)
		}
		if len(plan.Unchanged) > 0 {
			fmt.Fprintf(out, "%d file%s already match\n",
				len(plan.Unchanged), plural(len(plan.Unchanged)))
		}
		if len(plan.Blocked) > 0 {
			fmt.Fprintf(out, "%d file%s blocked by local changes; use --force to overwrite:\n",
				len(plan.Blocked), plural(len(plan.Blocked)))
			for _, path := range plan.Blocked {
				fmt.Fprintf(out, "  %s\n", path)
			}
		}
		return nil
	}

	restored, err := r.Restore(ctx, ref, filePath, force)
	if err != nil {
		return err
	}
	for _, path := range restored {
		fmt.Fprintf(out, "restored %s\n", path)
	}
	return nil
}
