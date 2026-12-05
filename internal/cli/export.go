package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/abrooka/tome/internal/repo"
)

func newExportCmd() *cobra.Command {
	var force, clean, dryRun, asJSON bool

	cmd := &cobra.Command{
		Use:   "export <commit|branch> <dir>",
		Short: "Materialize a commit into a plain directory",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if asJSON && !dryRun {
				return errors.New("--json applies to --dry-run previews only")
			}
			worktree, err := os.Getwd()
			if err != nil {
				return err
			}
			r, err := repo.Open(worktree)
			if err != nil {
				return err
			}
			defer func() { _ = r.Close() }()

			if dryRun {
				plan, err := r.ExportDryRun(cmd.Context(), args[0], args[1], repo.ExportOptions{
					Force: force,
					Clean: clean,
				})
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd.OutOrStdout(), exportPlanJSON{
						Commit:    plan.CommitHash,
						Files:     plan.Files,
						Unchanged: plan.Unchanged,
						Removed:   plan.Removed,
						Blocked:   plan.Blocked,
					})
				}
				out := cmd.OutOrStdout()
				fmt.Fprintf(out, "would write %d file%s to %s from %s\n",
					plan.Files, plural(plan.Files), args[1], shortHash(plan.CommitHash))
				if plan.Unchanged > 0 {
					fmt.Fprintf(out, "%d file%s already match\n",
						plan.Unchanged, plural(plan.Unchanged))
				}
				if plan.Removed > 0 {
					fmt.Fprintf(out, "%d extra file%s would be removed by --clean\n",
						plan.Removed, plural(plan.Removed))
				}
				if plan.Blocked {
					fmt.Fprintln(out,
						"export directory is not empty; use --force to overwrite or --clean to mirror the snapshot")
				}
				return nil
			}

			if !dryRun {
				r.Progress = newProgressReporter(cmd.ErrOrStderr(), "export")
			}

			count, err := r.Export(cmd.Context(), args[0], args[1], repo.ExportOptions{
				Force: force,
				Clean: clean,
			})
			if errors.Is(err, repo.ErrExportDirNotEmpty) {
				return errors.New("export directory is not empty; use --force to overwrite or --clean to mirror the snapshot")
			}
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "exported %d files to %s\n", count, args[1])
			return nil
		},
	}

	cmd.Flags().BoolVarP(&force, "force", "f", false, "export into a non-empty directory")
	cmd.Flags().BoolVar(&clean, "clean", false, "remove entries not in the snapshot (implies --force)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "report what would be written without exporting")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the preview as JSON (requires --dry-run)")
	return cmd
}

type exportPlanJSON struct {
	Commit    string `json:"commit"`
	Files     int    `json:"files"`
	Unchanged int    `json:"unchanged"`
	Removed   int    `json:"removed"`
	Blocked   bool   `json:"blocked"`
}
