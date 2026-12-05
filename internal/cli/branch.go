package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/abrooka/tome/internal/repo"
)

func newBranchCmd() *cobra.Command {
	var deleteFlag, moveFlag, force, dryRun, asJSON bool

	cmd := &cobra.Command{
		Use:   "branch [name] [<commit>]",
		Short: "List, create, delete or rename branches",
		Long: "Without arguments, list branches. A single name creates a branch\n" +
			"at the current HEAD; a second argument creates it at that commit.",
		Args: cobra.MaximumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if deleteFlag && moveFlag {
				return errors.New("--delete and --move are mutually exclusive")
			}
			if force && !deleteFlag {
				return errors.New("--force requires --delete")
			}
			if dryRun && !deleteFlag {
				return errors.New("--dry-run requires --delete")
			}
			if deleteFlag && len(args) != 1 {
				return errors.New("usage: tome branch --delete <name>")
			}
			if moveFlag && len(args) != 2 {
				return errors.New("usage: tome branch --move <old> <new>")
			}
			listing := !deleteFlag && !moveFlag && len(args) == 0
			if asJSON && !listing && !(deleteFlag && dryRun) {
				return errors.New("--json applies to the branch listing and the delete preview only")
			}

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
			switch {
			case deleteFlag:
				if dryRun {
					plan, err := r.BranchDeleteDryRun(cmd.Context(), args[0])
					if err != nil {
						return err
					}
					if asJSON {
						return writeJSON(out, branchDeleteJSON{
							Branch:  plan.Branch,
							Blocked: plan.Blocked,
							Commit:  plan.CommitHash,
						})
					}
					if plan.Blocked {
						fmt.Fprintf(out, "branch %s has commits no other branch reaches; use --force to delete it\n", plan.Branch)
					} else {
						fmt.Fprintf(out, "would delete branch %s\n", plan.Branch)
					}
					return nil
				}
				if err := r.DeleteBranch(cmd.Context(), args[0], force); err != nil {
					return err
				}
				fmt.Fprintf(out, "deleted branch %s\n", args[0])
				return nil
			case moveFlag:
				if err := r.RenameBranch(cmd.Context(), args[0], args[1]); err != nil {
					return err
				}
				fmt.Fprintf(out, "renamed branch %s to %s\n", args[0], args[1])
				return nil
			case len(args) >= 1:
				if len(args) == 2 {
					if err := r.CreateBranchAt(cmd.Context(), args[0], args[1]); err != nil {
						return err
					}
					fmt.Fprintf(out, "created branch %s at %s\n", args[0], args[1])
					return nil
				}
				if err := r.CreateBranch(cmd.Context(), args[0]); err != nil {
					return err
				}
				fmt.Fprintf(out, "created branch %s\n", args[0])
				return nil
			}

			return listBranches(cmd.Context(), out, r, asJSON)
		},
	}

	cmd.Flags().BoolVarP(&deleteFlag, "delete", "d", false, "delete a branch")
	cmd.Flags().BoolVarP(&moveFlag, "move", "m", false, "rename a branch")
	cmd.Flags().BoolVarP(&force, "force", "f", false, "delete a branch whose commits no other branch reaches")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "report whether the branch can be deleted")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the branch listing or delete preview as JSON")
	return cmd
}

type branchJSON struct {
	Name      string `json:"name"`
	Commit    string `json:"commit"`
	UpdatedAt string `json:"updated_at,omitempty"`
	Current   bool   `json:"current"`
}

type branchDeleteJSON struct {
	Branch  string `json:"branch"`
	Blocked bool   `json:"blocked"`
	Commit  string `json:"commit"`
}

func listBranches(ctx context.Context, out io.Writer, r *repo.Repo, asJSON bool) error {
	refs, err := r.Branches(ctx)
	if err != nil {
		return err
	}

	if asJSON {
		branches := make([]branchJSON, len(refs))
		for i, ref := range refs {
			entry := branchJSON{
				Name:    ref.Name,
				Commit:  ref.CommitHash,
				Current: ref.Name == r.Config.Branch,
			}
			if ref.UpdatedAtNS != 0 {
				entry.UpdatedAt = time.Unix(0, ref.UpdatedAtNS).UTC().Format(time.RFC3339)
			}
			branches[i] = entry
		}
		return writeJSON(out, branches)
	}

	if len(refs) == 0 {
		fmt.Fprintln(out, "no branches yet")
		return nil
	}
	for _, ref := range refs {
		marker := "  "
		if ref.Name == r.Config.Branch {
			marker = "* "
		}
		var notes []string
		if ref.UpdatedAtNS != 0 {
			notes = append(notes, "updated "+time.Unix(0, ref.UpdatedAtNS).UTC().Format("2006-01-02 15:04:05"))
		}
		line := fmt.Sprintf("%s%s", marker, ref.Name)
		if len(notes) > 0 {
			line += "  (" + strings.Join(notes, ", ") + ")"
		}
		fmt.Fprintln(out, line)
	}
	return nil
}
