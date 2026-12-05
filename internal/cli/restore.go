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
		Short: "Restore one file from a commit into the work tree",
		Long: "Write one file from a commit back into the work tree and update its\n" +
			"stat entry. <commit> is a branch name or a commit hash prefix. A file\n" +
			"whose current content differs is only replaced with --force.",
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

	if err := r.Restore(ctx, ref, filePath, force); err != nil {
		return err
	}
	fmt.Fprintf(out, "restored %s\n", filePath)
	return nil
}
