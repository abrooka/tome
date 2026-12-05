package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/abrooka/tome/internal/repo"
)

func newExportCmd() *cobra.Command {
	var force, clean, dryRun bool

	cmd := &cobra.Command{
		Use:   "export <commit|branch> <dir>",
		Short: "Materialize a commit into a plain directory",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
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
	return cmd
}
