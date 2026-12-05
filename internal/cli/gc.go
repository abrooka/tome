package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/abrooka/tome/internal/config"
	"github.com/abrooka/tome/internal/repo"
)

func newGCCmd() *cobra.Command {
	var dryRun bool
	var grace time.Duration
	var maxSize int64

	cmd := &cobra.Command{
		Use:   "gc",
		Short: "Remove unreachable objects",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			worktree, err := os.Getwd()
			if err != nil {
				return err
			}
			return runGC(cmd.Context(), cmd.OutOrStdout(), worktree, dryRun, grace, maxSize)
		},
	}

	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "report what would be removed")
	cmd.Flags().DurationVar(&grace, "grace", time.Hour,
		"keep unreachable objects newer than this (local mode)")
	cmd.Flags().Int64Var(&maxSize, "max-size", 0,
		"evict unreferenced cached objects, oldest first, until the local cache is at most this many bytes")
	return cmd
}

func runGC(ctx context.Context, out io.Writer, worktree string, dryRun bool, grace time.Duration, maxSize int64) error {
	if maxSize < 0 {
		return errors.New("--max-size must not be negative")
	}

	r, err := repo.Open(worktree)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()

	verb := "removed"
	if dryRun {
		verb = "would remove"
	}

	if r.Config.Mode == config.ModeServer {
		result, err := r.RemoteGC(ctx, dryRun)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "%s %d objects (%d bytes) on the server\n",
			verb, result.Objects, result.ObjectBytes)
		fmt.Fprintf(out, "pruned %d commits, %d manifests, %d files\n",
			result.Commits, result.Manifests, result.Files)
		if maxSize > 0 {
			trim, err := r.TrimCache(ctx, maxSize, dryRun)
			if err != nil {
				return err
			}
			printCacheTrim(out, trim)
		}
		return nil
	}

	result, err := r.GC(ctx, repo.GCOptions{DryRun: dryRun, Grace: grace, CacheMaxBytes: maxSize})
	if err != nil {
		return err
	}

	fmt.Fprintf(out, "%s %d objects (%d bytes)\n", verb, result.Objects, result.ObjectBytes)
	fmt.Fprintf(out, "pruned %d commits, %d manifests, %d files\n",
		result.Commits, result.Manifests, result.Files)
	printCacheTrim(out, repo.CacheTrim{
		DryRun:         result.DryRun,
		Removed:        result.CacheObjects,
		RemovedBytes:   result.CacheBytes,
		Remaining:      result.CacheRemaining,
		RemainingBytes: result.CacheRemainingBytes,
	})
	return nil
}

func printCacheTrim(out io.Writer, trim repo.CacheTrim) {
	verb := "removed"
	if trim.DryRun {
		verb = "would remove"
	}
	fmt.Fprintf(out, "%s %d cached objects (%d bytes), %d remain (%d bytes)\n",
		verb, trim.Removed, trim.RemovedBytes, trim.Remaining, trim.RemainingBytes)
}
