package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/abrooka/tome/internal/repo"
)

func newCommitCmd() *cobra.Command {
	var message string
	var deep bool
	var paths []string
	var selectionFile string

	cmd := &cobra.Command{
		Use:   "commit",
		Short: "Record a snapshot of the working tree",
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

			selected := append([]string(nil), paths...)
			if selectionFile != "" {
				fromFile, err := readSelectionFile(selectionFile)
				if err != nil {
					return err
				}
				selected = append(selected, fromFile...)
			}
			selected = normalizePaths(selected)
			partial := selectionFile != "" || cmd.Flags().Changed("path")
			if partial && len(selected) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "no files selected, nothing to commit")
				return nil
			}

			r.CommitProgress = newCommitReporter(cmd.ErrOrStderr())
			r.ScanProgress = newScanReporter(cmd.ErrOrStderr())
			commitHash, err := r.Commit(cmd.Context(), message, repo.CommitOptions{
				Deep:  deep,
				Paths: selected,
			})
			switch {
			case errors.Is(err, repo.ErrNothingToCommit):
				fmt.Fprintln(cmd.OutOrStdout(), "nothing to commit, working tree clean")
				return nil
			case errors.Is(err, repo.ErrEmptyMessage):
				return errors.New("a commit message is required; use -m")
			case err != nil:
				return err
			}

			fmt.Fprintf(cmd.OutOrStdout(), "[%s %s] %s\n",
				r.Config.Branch, commitHash[:7], strings.TrimSpace(message))
			return nil
		},
	}

	cmd.Flags().StringVarP(&message, "message", "m", "", "commit message")
	cmd.Flags().BoolVar(&deep, "deep", false, "hash every file regardless of the stat index")
	cmd.Flags().StringArrayVarP(&paths, "path", "p", nil, "commit only these paths (repeatable)")
	cmd.Flags().StringVar(&selectionFile, "selection-file", "", "read the paths to commit from a JSON selection file")
	return cmd
}

// readSelectionFile loads the extension's commit list. The file is written by
// the VS Code integration and lists paths relative to the working tree.
func readSelectionFile(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	// Windows editors may save the file with a UTF-8 BOM.
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	var payload struct {
		Selected []string `json:"selected"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return payload.Selected, nil
}

// normalizePaths trims, converts separators to slashes and removes duplicates.
func normalizePaths(paths []string) []string {
	seen := make(map[string]bool, len(paths))
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		p = strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}
