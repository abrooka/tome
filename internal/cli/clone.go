package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/abrooka/tome/internal/config"
	"github.com/abrooka/tome/internal/repo"
)

func newCloneCmd() *cobra.Command {
	var token, branch string

	cmd := &cobra.Command{
		Use:   "clone <endpoint> <repo> <dir>",
		Short: "Clone a repository from a server",
		Long: "Initialize a server-mode working copy in a new directory, fetch the " +
			"branch and check it out. The directory must not exist yet.",
		Args: cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runClone(cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr(), args[2], args[0], args[1], token, branch)
		},
	}

	cmd.Flags().StringVar(&token, "token", "", "bearer token sent to the server")
	cmd.Flags().StringVarP(&branch, "branch", "b", "", "branch to check out (default main)")
	return cmd
}

func runClone(ctx context.Context, out, progress io.Writer, dir, endpoint, repoID, token, branch string) error {
	if branch != "" && !config.ValidBranchName(branch) {
		return fmt.Errorf("invalid branch name %q", branch)
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if _, err := os.Stat(abs); err == nil {
		return fmt.Errorf("destination already exists: %s", abs)
	} else if !os.IsNotExist(err) {
		return err
	}

	cleanup := func() { _ = os.RemoveAll(abs) }
	opts := initOptions{
		mode:     config.ModeServer,
		endpoint: endpoint,
		repo:     repoID,
		token:    token,
	}
	if err := runInit(ctx, io.Discard, abs, opts); err != nil {
		cleanup()
		return err
	}

	r, err := repo.Open(abs)
	if err != nil {
		cleanup()
		return err
	}
	if branch != "" {
		r.Config.Branch = branch
		if err := config.Save(filepath.Join(abs, ".tome", "config.toml"), r.Config); err != nil {
			_ = r.Close()
			cleanup()
			return err
		}
	}
	r.Progress = newProgressReporter(progress, "checkout")
	result, err := r.Pull(ctx, repo.PullOptions{})
	closeErr := r.Close()
	if err != nil {
		cleanup()
		return err
	}
	if closeErr != nil {
		return closeErr
	}

	label := strings.TrimRight(endpoint, "/") + "/" + repoID
	if branch != "" {
		label += " branch " + branch
	}
	fmt.Fprintf(out, "cloned %s at %s\n", label, shortHash(result.CommitHash))
	fmt.Fprintf(out, "work tree: %s\n", abs)
	return nil
}
