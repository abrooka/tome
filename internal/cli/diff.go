package cli

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/abrooka/tome/internal/repo"
)

func newDiffCmd() *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:   "diff [<commit>] [<commit>]",
		Short: "Compare the work tree or two commit snapshots",
		Long: "Compare the work tree with the branch head by default, with <commit>\n" +
			"when one is given, or two snapshots when two are given. A commit is a\n" +
			"branch name or a commit hash prefix.",
		Args: cobra.MaximumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			worktree, err := os.Getwd()
			if err != nil {
				return err
			}
			return runDiff(cmd.Context(), cmd.OutOrStdout(), worktree, args, asJSON)
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "print the differences as JSON")
	return cmd
}

type diffEntryJSON struct {
	Path    string `json:"path"`
	Kind    string `json:"kind"`
	OldSize *int64 `json:"old_size,omitempty"`
	NewSize *int64 `json:"new_size,omitempty"`
}

func runDiff(ctx context.Context, out io.Writer, worktree string, args []string, asJSON bool) error {
	r, err := repo.Open(worktree)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()

	left := r.Config.Branch
	right := ""
	for i, arg := range args {
		if i == 0 {
			left = arg
		} else {
			right = arg
		}
	}

	entries, err := r.Diff(ctx, left, right)
	if err != nil {
		return err
	}

	if asJSON {
		report := make([]diffEntryJSON, len(entries))
		for i, e := range entries {
			report[i] = diffEntryJSON{Path: e.Path, Kind: string(e.Kind)}
			switch e.Kind {
			case repo.ChangeAdded:
				report[i].NewSize = &e.NewSize
			case repo.ChangeModified:
				report[i].OldSize = &e.OldSize
				report[i].NewSize = &e.NewSize
			case repo.ChangeDeleted:
				report[i].OldSize = &e.OldSize
			}
		}
		return writeJSON(out, report)
	}

	for _, e := range entries {
		switch e.Kind {
		case repo.ChangeAdded:
			fmt.Fprintf(out, "A\t%d\t%s\n", e.NewSize, e.Path)
		case repo.ChangeModified:
			fmt.Fprintf(out, "M\t%d -> %d\t%s\n", e.OldSize, e.NewSize, e.Path)
		case repo.ChangeDeleted:
			fmt.Fprintf(out, "D\t%d\t%s\n", e.OldSize, e.Path)
		}
	}
	return nil
}
