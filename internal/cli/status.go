package cli

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/abrooka/tome/internal/repo"
)

func newStatusCmd() *cobra.Command {
	var deep bool
	var asJSON bool

	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show working tree status",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			worktree, err := os.Getwd()
			if err != nil {
				return err
			}
			return runStatus(cmd.Context(), cmd.OutOrStdout(), worktree, deep, asJSON)
		},
	}

	cmd.Flags().BoolVar(&deep, "deep", false, "hash every file regardless of the stat index")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the status as JSON")
	return cmd
}

type statusChangeJSON struct {
	Path string `json:"path"`
	Kind string `json:"kind"`
}

type statusUpstreamJSON struct {
	Branch string `json:"branch"`
	Ahead  int    `json:"ahead"`
	Behind int    `json:"behind"`
}

type statusJSON struct {
	Branch   string              `json:"branch"`
	Changes  []statusChangeJSON  `json:"changes"`
	Upstream *statusUpstreamJSON `json:"upstream,omitempty"`
}

func runStatus(ctx context.Context, out io.Writer, worktree string, deep, asJSON bool) error {
	r, err := repo.Open(worktree)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()

	changes, err := r.Status(ctx, repo.StatusOptions{Deep: deep})
	if err != nil {
		return err
	}

	upstream, ok, err := r.UpstreamStatus(ctx)
	if err != nil {
		return err
	}

	if asJSON {
		report := statusJSON{Branch: r.Config.Branch, Changes: make([]statusChangeJSON, len(changes))}
		for i, change := range changes {
			report.Changes[i] = statusChangeJSON{Path: change.Path, Kind: string(change.Kind)}
		}
		if ok {
			report.Upstream = &statusUpstreamJSON{
				Branch: upstream.Branch,
				Ahead:  upstream.Ahead,
				Behind: upstream.Behind,
			}
		}
		return writeJSON(out, report)
	}

	if len(changes) == 0 {
		fmt.Fprintln(out, "nothing to commit, working tree clean")
	} else {
		for _, change := range changes {
			fmt.Fprintf(out, "%c %s\n", changeLetter(change.Kind), change.Path)
		}
	}

	if !ok {
		return nil
	}
	switch {
	case upstream.Ahead == 0 && upstream.Behind == 0:
		fmt.Fprintf(out, "up to date with upstream %s\n", upstream.Branch)
	case upstream.Behind == 0:
		fmt.Fprintf(out, "ahead of upstream %s by %d\n", upstream.Branch, upstream.Ahead)
	case upstream.Ahead == 0:
		fmt.Fprintf(out, "behind upstream %s by %d\n", upstream.Branch, upstream.Behind)
	default:
		fmt.Fprintf(out, "diverged from upstream %s: %d ahead, %d behind\n",
			upstream.Branch, upstream.Ahead, upstream.Behind)
	}
	return nil
}

func changeLetter(kind repo.ChangeKind) byte {
	switch kind {
	case repo.ChangeAdded:
		return 'A'
	case repo.ChangeModified:
		return 'M'
	case repo.ChangeDeleted:
		return 'D'
	default:
		return '?'
	}
}
