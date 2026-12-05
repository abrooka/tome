package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/abrooka/tome/internal/repo"
)

func newExportCmd() *cobra.Command {
	var force bool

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

			count, err := r.Export(cmd.Context(), args[0], args[1], repo.ExportOptions{Force: force})
			if errors.Is(err, repo.ErrExportDirNotEmpty) {
				return errors.New("export directory is not empty; use --force to overwrite")
			}
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "exported %d files to %s\n", count, args[1])
			return nil
		},
	}

	cmd.Flags().BoolVarP(&force, "force", "f", false, "export into a non-empty directory")
	return cmd
}
