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
	var dryRun, asJSON bool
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
			return runGC(cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr(),
				worktree, dryRun, grace, maxSize, asJSON)
		},
	}

	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "report what would be removed")
	cmd.Flags().DurationVar(&grace, "grace", time.Hour,
		"keep unreachable objects newer than this (local mode)")
	cmd.Flags().Int64Var(&maxSize, "max-size", 0,
		"evict unreferenced cached objects, oldest first, until the local cache is at most this many bytes")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the results as JSON")
	return cmd
}

type gcPruneJSON struct {
	Objects     int   `json:"objects"`
	ObjectBytes int64 `json:"object_bytes"`
	Commits     int   `json:"commits"`
	Manifests   int   `json:"manifests"`
	Files       int   `json:"files"`
}

type gcCacheJSON struct {
	Removed        int   `json:"removed"`
	RemovedBytes   int64 `json:"removed_bytes"`
	Remaining      int   `json:"remaining"`
	RemainingBytes int64 `json:"remaining_bytes"`
}

type gcJSON struct {
	DryRun bool         `json:"dry_run"`
	Server *gcPruneJSON `json:"server,omitempty"`
	Prune  gcPruneJSON  `json:"prune"`
	Cache  gcCacheJSON  `json:"cache"`
}

func runGC(ctx context.Context, out, progress io.Writer, worktree string, dryRun bool, grace time.Duration, maxSize int64, asJSON bool) error {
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
	r.GCProgress = newGCReporter(progress)

	if r.Config.Mode == config.ModeServer {
		result, err := r.RemoteGC(ctx, dryRun)
		if err != nil {
			return err
		}
		trim, err := r.TrimCache(ctx, maxSize, dryRun)
		if err != nil {
			return err
		}
		if asJSON {
			return writeJSON(out, gcJSON{
				DryRun: dryRun,
				Server: &gcPruneJSON{
					Objects:     result.Objects,
					ObjectBytes: result.ObjectBytes,
					Commits:     result.Commits,
					Manifests:   result.Manifests,
					Files:       result.Files,
				},
				Cache: cacheJSON(trim),
			})
		}
		fmt.Fprintf(out, "%s %d objects (%d bytes) on the server\n",
			verb, result.Objects, result.ObjectBytes)
		fmt.Fprintf(out, "pruned %d commits, %d manifests, %d files\n",
			result.Commits, result.Manifests, result.Files)
		printCacheTrim(out, trim)
		return nil
	}

	result, err := r.GC(ctx, repo.GCOptions{DryRun: dryRun, Grace: grace, CacheMaxBytes: maxSize})
	if err != nil {
		return err
	}
	trim := repo.CacheTrim{
		DryRun:         result.DryRun,
		Removed:        result.CacheObjects,
		RemovedBytes:   result.CacheBytes,
		Remaining:      result.CacheRemaining,
		RemainingBytes: result.CacheRemainingBytes,
	}
	if asJSON {
		return writeJSON(out, gcJSON{
			DryRun: dryRun,
			Prune: gcPruneJSON{
				Objects:     result.Objects,
				ObjectBytes: result.ObjectBytes,
				Commits:     result.Commits,
				Manifests:   result.Manifests,
				Files:       result.Files,
			},
			Cache: cacheJSON(trim),
		})
	}

	fmt.Fprintf(out, "%s %d objects (%d bytes)\n", verb, result.Objects, result.ObjectBytes)
	fmt.Fprintf(out, "pruned %d commits, %d manifests, %d files\n",
		result.Commits, result.Manifests, result.Files)
	printCacheTrim(out, trim)
	return nil
}

func cacheJSON(trim repo.CacheTrim) gcCacheJSON {
	return gcCacheJSON{
		Removed:        trim.Removed,
		RemovedBytes:   trim.RemovedBytes,
		Remaining:      trim.Remaining,
		RemainingBytes: trim.RemainingBytes,
	}
}

func printCacheTrim(out io.Writer, trim repo.CacheTrim) {
	verb := "removed"
	if trim.DryRun {
		verb = "would remove"
	}
	fmt.Fprintf(out, "%s %d cached objects (%d bytes), %d remain (%d bytes)\n",
		verb, trim.Removed, trim.RemovedBytes, trim.Remaining, trim.RemainingBytes)
}
