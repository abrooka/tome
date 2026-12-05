package cli

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/abrooka/tome/internal/repo"
)

func newBranchCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "branch [name]",
		Short: "List or create branches",
		Args:  cobra.MaximumNArgs(1),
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

			out := cmd.OutOrStdout()
			if len(args) == 1 {
				if err := r.CreateBranch(cmd.Context(), args[0]); err != nil {
					return err
				}
				fmt.Fprintf(out, "created branch %s\n", args[0])
				return nil
			}

			refs, err := r.Branches(cmd.Context())
			if err != nil {
				return err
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
		},
	}
}
