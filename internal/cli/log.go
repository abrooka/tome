package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/abrooka/tome/internal/db"
	"github.com/abrooka/tome/internal/repo"
)

func newLogCmd() *cobra.Command {
	var limit int
	var asJSON bool

	cmd := &cobra.Command{
		Use:   "log [<commit>]",
		Short: "Show commit history",
		Long: "Show commits newest first, starting at the current branch or at\n" +
			"<commit>, a branch name or commit hash prefix. In server mode a ref\n" +
			"missing locally is fetched first.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			worktree, err := os.Getwd()
			if err != nil {
				return err
			}
			ref := ""
			if len(args) == 1 {
				ref = args[0]
			}
			return runLog(cmd.Context(), cmd.OutOrStdout(), worktree, ref, limit, asJSON)
		},
	}

	cmd.Flags().IntVarP(&limit, "max-count", "n", 0, "limit the number of commits")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the history as JSON")
	return cmd
}

type logAuthorJSON struct {
	Name  string `json:"name"`
	Email string `json:"email,omitempty"`
}

type logCommitJSON struct {
	Hash     string        `json:"hash"`
	Author   logAuthorJSON `json:"author"`
	Date     string        `json:"date"`
	Message  string        `json:"message"`
	Unpushed bool          `json:"unpushed"`
}

func runLog(ctx context.Context, out io.Writer, worktree, ref string, limit int, asJSON bool) error {
	r, err := repo.Open(worktree)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()

	var commits []db.CommitRecord
	if ref == "" {
		commits, err = r.Log(ctx, limit)
	} else {
		commits, err = r.LogAt(ctx, ref, limit)
	}
	if err != nil {
		return err
	}

	markerRef := ref
	if markerRef == "" {
		markerRef = r.Config.Branch
	}
	unpushed, err := r.UnpushedCommits(ctx, markerRef)
	if err != nil {
		return err
	}

	if asJSON {
		history := make([]logCommitJSON, len(commits))
		for i, c := range commits {
			history[i] = logCommitJSON{
				Hash:     c.Hash,
				Author:   logAuthorJSON{Name: c.AuthorName, Email: c.AuthorEmail},
				Date:     time.Unix(0, c.CreatedAtNS).UTC().Format(time.RFC3339),
				Message:  c.Message,
				Unpushed: unpushed[c.Hash],
			}
		}
		return writeJSON(out, history)
	}

	if len(commits) == 0 {
		fmt.Fprintln(out, "no commits yet")
		return nil
	}
	for i, c := range commits {
		if i > 0 {
			fmt.Fprintln(out)
		}
		marker := ""
		if unpushed[c.Hash] {
			marker = " (unpushed)"
		}
		fmt.Fprintf(out, "commit %s%s\n", c.Hash, marker)
		fmt.Fprintf(out, "Author: %s", c.AuthorName)
		if c.AuthorEmail != "" {
			fmt.Fprintf(out, " <%s>", c.AuthorEmail)
		}
		fmt.Fprintln(out)
		fmt.Fprintf(out, "Date:   %s\n\n", time.Unix(0, c.CreatedAtNS).UTC().Format(time.RFC3339))
		for _, line := range strings.Split(c.Message, "\n") {
			fmt.Fprintf(out, "    %s\n", line)
		}
	}
	return nil
}
