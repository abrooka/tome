package cli

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/abrooka/tome/internal/repo"
)

func newShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show <commit>:<path>",
		Short: "Write one file from a commit to stdout",
		Long: "Write one file from a commit to stdout without touching the work tree.\n" +
			"<commit> is a branch name or a commit hash prefix.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			worktree, err := os.Getwd()
			if err != nil {
				return err
			}
			return runShow(cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr(), worktree, args[0])
		},
	}
}

func runShow(ctx context.Context, out, progress io.Writer, worktree, spec string) error {
	ref, filePath, ok := strings.Cut(spec, ":")
	if !ok || ref == "" || filePath == "" {
		return errors.New("expected <commit>:<path>")
	}
	r, err := repo.Open(worktree)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()
	return r.Show(ctx, ref, filePath, newStreamReporter(out, progress, "show "+spec))
}
