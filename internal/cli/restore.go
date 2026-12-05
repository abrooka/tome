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
	var force bool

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
			return runRestore(cmd.Context(), cmd.OutOrStdout(), worktree, args[0], force)
		},
	}

	cmd.Flags().BoolVarP(&force, "force", "f", false, "overwrite local changes")
	return cmd
}

func runRestore(ctx context.Context, out io.Writer, worktree, spec string, force bool) error {
	ref, filePath, ok := strings.Cut(spec, ":")
	if !ok || ref == "" || filePath == "" {
		return errors.New("expected <commit>:<path>")
	}
	r, err := repo.Open(worktree)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()

	restored, err := r.Restore(ctx, ref, filePath, force)
	if err != nil {
		return err
	}
	for _, path := range restored {
		fmt.Fprintf(out, "restored %s\n", path)
	}
	return nil
}
