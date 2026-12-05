package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/abrooka/tome/internal/repo"
)

func newRemoteCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "remote",
		Short: "Manage the remote storage",
	}
	cmd.AddCommand(newRemoteMigrateCmd())
	return cmd
}

func newRemoteMigrateCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "migrate <path>",
		Short: "Copy objects and metadata to a new local remote",
		Long: "Copy every object and the repository metadata to a new local remote, " +
			"verifying each object hash, then point this working copy at it. " +
			"The old remote is left untouched.",
		Args: cobra.ExactArgs(1),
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

			result, err := r.MigrateRemote(cmd.Context(), args[0])
			if err != nil {
				return err
			}

			metadata := "metadata: already present"
			if result.MetadataCopied {
				metadata = "metadata: copied"
			}
			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "copied %d objects (%d bytes), %d already present\n",
				result.Copied, result.Bytes, result.Skipped)
			fmt.Fprintf(out, "%s\nremote: %s\n", metadata, r.RemotePath())
			return nil
		},
	}
}
