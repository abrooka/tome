package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/abrooka/tome/internal/db"
	"github.com/abrooka/tome/internal/repo"
)

func newRebaseCmd() *cobra.Command {
	var force, ours, theirs, dryRun, asJSON bool

	cmd := &cobra.Command{
		Use:   "rebase",
		Short: "Replay local commits onto the remote head",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if asJSON && !dryRun {
				return errors.New("--json applies to --dry-run previews only")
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
			if dryRun {
				plan, err := r.RebaseDryRun(cmd.Context(), force)
				if err != nil {
					return err
				}
				if plan.UpToDate {
					if asJSON {
						return writeJSON(out, rebasePlanJSON{
							UpToDate:  true,
							Conflicts: []string{},
							Blocked:   []string{},
						})
					}
					fmt.Fprintln(out, "nothing to rebase")
					return nil
				}
				if asJSON {
					conflicts, blocked := plan.Conflicts, plan.Blocked
					if conflicts == nil {
						conflicts = []string{}
					}
					if blocked == nil {
						blocked = []string{}
					}
					return writeJSON(out, rebasePlanJSON{
						UpToDate:  plan.UpToDate,
						Commits:   plan.Commits,
						Files:     plan.Files,
						Conflicts: conflicts,
						Blocked:   blocked,
					})
				}
				fmt.Fprintf(out, "would replay %d commit%s onto the server head, change %d file%s\n",
					plan.Commits, plural(plan.Commits), plan.Files, plural(plan.Files))
				if len(plan.Conflicts) > 0 {
					verb := "need"
					if len(plan.Conflicts) == 1 {
						verb = "needs"
					}
					fmt.Fprintf(out, "%d path%s %s a conflict choice:\n",
						len(plan.Conflicts), plural(len(plan.Conflicts)), verb)
					for _, p := range plan.Conflicts {
						fmt.Fprintf(out, "  %s\n", p)
					}
				}
				if len(plan.Blocked) > 0 {
					fmt.Fprintf(out, "%d file%s blocked by local changes; use --force:\n",
						len(plan.Blocked), plural(len(plan.Blocked)))
					for _, p := range plan.Blocked {
						fmt.Fprintf(out, "  %s\n", p)
					}
				}
				return nil
			}

			var resolve func(repo.Conflict) (repo.ConflictChoice, error)
			switch {
			case ours:
				resolve = autoResolver(repo.KeepLocal, "local", out)
			case theirs:
				resolve = autoResolver(repo.TakeRemote, "remote", out)
			default:
				resolve = promptResolver(cmd.InOrStdin(), out)
			}

			r.Progress = newProgressReporter(cmd.ErrOrStderr(), "checkout")
			r.RebaseProgress = newRebaseReporter(cmd.ErrOrStderr())
			result, err := r.Rebase(cmd.Context(), repo.RebaseOptions{
				Force:   force,
				Resolve: resolve,
			})
			if errors.Is(err, repo.ErrDirtyWorkTree) {
				return errors.New("working tree has local changes; commit them or use --force")
			}
			if errors.Is(err, repo.ErrRebaseAborted) {
				return errors.New("rebase aborted; the branch was not moved")
			}
			if err != nil {
				return err
			}

			if result.UpToDate {
				fmt.Fprintln(out, "nothing to rebase")
				return nil
			}
			fmt.Fprintf(out, "replayed %d commit%s; branch is at %s\n",
				result.Replayed, plural(result.Replayed), shortHash(result.CommitHash))
			return nil
		},
	}

	cmd.Flags().BoolVarP(&force, "force", "f", false, "discard local changes")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "report what would be replayed without rebasing")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the preview as JSON (requires --dry-run)")
	cmd.Flags().BoolVar(&ours, "ours", false, "resolve every conflict with the local commit's file")
	cmd.Flags().BoolVar(&theirs, "theirs", false, "resolve every conflict with the remote head's file")
	cmd.MarkFlagsMutuallyExclusive("ours", "theirs")
	return cmd
}

type rebasePlanJSON struct {
	UpToDate  bool     `json:"up_to_date"`
	Commits   int      `json:"commits"`
	Files     int      `json:"files"`
	Conflicts []string `json:"conflicts"`
	Blocked   []string `json:"blocked"`
}

// autoResolver resolves every conflict the same way and reports each path.
func autoResolver(choice repo.ConflictChoice, side string, out io.Writer) func(repo.Conflict) (repo.ConflictChoice, error) {
	return func(c repo.Conflict) (repo.ConflictChoice, error) {
		fmt.Fprintf(out, "conflict: %s (kept %s)\n", c.Path, side)
		return choice, nil
	}
}

func promptResolver(in io.Reader, out io.Writer) func(repo.Conflict) (repo.ConflictChoice, error) {
	scanner := bufio.NewScanner(in)
	return func(c repo.Conflict) (repo.ConflictChoice, error) {
		fmt.Fprintf(out, "conflict: %s\n", c.Path)
		fmt.Fprintf(out, "  local:  %s\n", describeEntry(c.Ours))
		fmt.Fprintf(out, "  remote: %s\n", describeEntry(c.Theirs))
		for {
			fmt.Fprint(out, "choose (l)ocal, (r)emote, (b)oth, (a)bort: ")
			if !scanner.Scan() {
				return 0, repo.ErrRebaseAborted
			}
			switch strings.ToLower(strings.TrimSpace(scanner.Text())) {
			case "l", "local":
				return repo.KeepLocal, nil
			case "r", "remote":
				return repo.TakeRemote, nil
			case "b", "both":
				return repo.KeepBoth, nil
			case "a", "abort":
				return 0, repo.ErrRebaseAborted
			}
			fmt.Fprintln(out, "please answer l, r, b or a")
		}
	}
}

func describeEntry(e *db.ManifestEntry) string {
	if e == nil {
		return "deleted"
	}
	return fmt.Sprintf("changed (%s, %d bytes)", shortHash(e.FileHash), e.Size)
}
