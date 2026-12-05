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
	var token string

	cmd := &cobra.Command{
		Use:   "clone <endpoint> <repo> <dir>",
		Short: "Clone a repository from a server",
		Long: "Initialize a server-mode working copy in a new directory, fetch the " +
			"branch and check it out. The directory must not exist yet.",
		Args: cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runClone(cmd.Context(), cmd.OutOrStdout(), args[2], args[0], args[1], token)
		},
	}

	cmd.Flags().StringVar(&token, "token", "", "bearer token sent to the server")
	return cmd
}

func runClone(ctx context.Context, out io.Writer, dir, endpoint, repoID, token string) error {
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
	result, err := r.Pull(ctx, repo.PullOptions{})
	closeErr := r.Close()
	if err != nil {
		cleanup()
		return err
	}
	if closeErr != nil {
		return closeErr
	}

	fmt.Fprintf(out, "cloned %s/%s at %s\n",
		strings.TrimRight(endpoint, "/"), repoID, shortHash(result.CommitHash))
	fmt.Fprintf(out, "work tree: %s\n", abs)
	return nil
}
