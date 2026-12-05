package cli

import (
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/abrooka/tome/internal/config"
	"github.com/abrooka/tome/internal/repo"
)

func newGCCmd() *cobra.Command {
	var dryRun bool
	var grace time.Duration

	cmd := &cobra.Command{
		Use:   "gc",
		Short: "Remove unreachable objects",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			worktree, err := os.Getwd()
			if err != nil {
				return err
			}
			r, err := repo.Open(worktree)
			if err != nil {
				return err
			}
			defer func() { _ = r.Close() }()

			out := cmd.OutOrStdout()
			if r.Config.Mode == config.ModeServer {
				result, err := r.RemoteGC(cmd.Context(), dryRun)
				if err != nil {
					return err
				}
				verb := "removed"
				if result.DryRun {
					verb = "would remove"
				}
				fmt.Fprintf(out, "%s %d objects (%d bytes) on the server\n",
					verb, result.Objects, result.ObjectBytes)
				fmt.Fprintf(out, "pruned %d commits, %d manifests, %d files\n",
					result.Commits, result.Manifests, result.Files)
				return nil
			}

			result, err := r.GC(cmd.Context(), repo.GCOptions{DryRun: dryRun, Grace: grace})
			if err != nil {
				return err
			}

			verb := "removed"
			if result.DryRun {
				verb = "would remove"
			}
			fmt.Fprintf(out, "%s %d objects (%d bytes), %d cached objects\n",
				verb, result.Objects, result.ObjectBytes, result.CacheObjects)
			fmt.Fprintf(out, "pruned %d commits, %d manifests, %d files\n",
				result.Commits, result.Manifests, result.Files)
			return nil
		},
	}

	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "report what would be removed")
	cmd.Flags().DurationVar(&grace, "grace", time.Hour,
		"keep unreachable objects newer than this (local mode)")
	return cmd
}
