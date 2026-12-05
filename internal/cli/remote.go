package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/abrooka/tome/internal/remote"
	"github.com/abrooka/tome/internal/repo"
)

func newRemoteCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "remote",
		Short: "Manage the remote storage",
	}
	cmd.AddCommand(newRemoteMigrateCmd())
	cmd.AddCommand(newRemoteListCmd())
	cmd.AddCommand(newRemoteBranchesCmd())
	cmd.AddCommand(newRemoteRemoveCmd())
	return cmd
}

func newRemoteMigrateCmd() *cobra.Command {
	var dryRun, asJSON bool

	cmd := &cobra.Command{
		Use:   "migrate <path>",
		Short: "Copy objects and metadata to a new local remote",
		Long: "Copy every object and the repository metadata to a new local remote, " +
			"verifying each object hash, then point this working copy at it. " +
			"The old remote is left untouched.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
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
				plan, err := r.MigrateDryRun(cmd.Context(), args[0])
				if err != nil {
					return err
				}
				metadata := "metadata: already present"
				if plan.Metadata {
					metadata = "metadata: would copy"
				}
				if asJSON {
					return writeJSON(out, migratePlanJSON{
						Destination: plan.Destination,
						Objects:     plan.Objects,
						Present:     plan.Present,
						Bytes:       plan.Bytes,
						Metadata:    plan.Metadata,
					})
				}
				fmt.Fprintf(out, "would copy %d objects (%d bytes), %d already present\n",
					plan.Objects, plan.Bytes, plan.Present)
				fmt.Fprintf(out, "%s\nremote: %s\n", metadata, plan.Destination)
				return nil
			}

			r.MigrateProgress = newMigrateReporter(cmd.ErrOrStderr())
			result, err := r.MigrateRemote(cmd.Context(), args[0])
			if err != nil {
				return err
			}

			metadata := "metadata: already present"
			if result.MetadataCopied {
				metadata = "metadata: copied"
			}
			fmt.Fprintf(out, "copied %d objects (%d bytes), %d already present\n",
				result.Copied, result.Bytes, result.Skipped)
			fmt.Fprintf(out, "%s\nremote: %s\n", metadata, r.RemotePath())
			return nil
		},
	}

	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "report what migration would copy without writing")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the migration preview as JSON")
	return cmd
}

type migratePlanJSON struct {
	Destination string `json:"destination"`
	Objects     int    `json:"objects"`
	Present     int    `json:"present"`
	Bytes       int64  `json:"bytes"`
	Metadata    bool   `json:"metadata"`
}

func newRemoteListCmd() *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:   "list",
		Short: "List repositories on the server",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			worktree, err := os.Getwd()
			if err != nil {
				return err
			}
			return runRemoteList(cmd.Context(), cmd.OutOrStdout(), worktree, asJSON)
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "print the repository list as JSON")
	return cmd
}

func runRemoteList(ctx context.Context, out io.Writer, worktree string, asJSON bool) error {
	r, err := repo.Open(worktree)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()

	list, err := r.ListRemoteRepos(ctx)
	if err != nil {
		return err
	}

	if asJSON {
		if list.Repos == nil {
			list.Repos = []remote.RepoInfo{}
		}
		return writeJSON(out, list)
	}

	if len(list.Repos) == 0 {
		fmt.Fprintln(out, "no repositories")
		return nil
	}
	suffix := quotaSuffix(list.Limits)
	for _, repo := range list.Repos {
		fmt.Fprintf(out, "%s: %d object%s, %d bytes + %d metadata bytes%s\n",
			repo.Name, repo.Objects, plural(int(repo.Objects)), repo.Bytes, repo.MetaBytes, suffix)
	}
	return nil
}

func quotaSuffix(limits remote.RepoLimits) string {
	var parts []string
	if limits.Objects > 0 {
		parts = append(parts, fmt.Sprintf("%d objects", limits.Objects))
	}
	if limits.Bytes > 0 {
		parts = append(parts, fmt.Sprintf("%d bytes", limits.Bytes))
	}
	if len(parts) == 0 {
		return ""
	}
	return " (limit " + strings.Join(parts, ", ") + ")"
}

func newRemoteBranchesCmd() *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:   "branches [repo]",
		Short: "List branches on the server",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			worktree, err := os.Getwd()
			if err != nil {
				return err
			}
			name := ""
			if len(args) == 1 {
				name = args[0]
			}
			return runRemoteBranches(cmd.Context(), cmd.OutOrStdout(), worktree, name, asJSON)
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "print the branch list as JSON")
	return cmd
}

func runRemoteBranches(ctx context.Context, out io.Writer, worktree, repoName string, asJSON bool) error {
	r, err := repo.Open(worktree)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()

	branches, err := r.ListRemoteBranches(ctx, repoName)
	if err != nil {
		return err
	}

	if asJSON {
		if branches == nil {
			branches = []remote.Branch{}
		}
		return writeJSON(out, branches)
	}

	if len(branches) == 0 {
		fmt.Fprintln(out, "no branches")
		return nil
	}
	for _, branch := range branches {
		fmt.Fprintf(out, "%s %s\n", branch.Name, shortHash(branch.Commit))
	}
	return nil
}

func newRemoteRemoveCmd() *cobra.Command {
	var confirmed bool

	cmd := &cobra.Command{
		Use:   "remove <repo>",
		Short: "Delete a repository from the server",
		Long: "Delete a repository's objects, commits and metadata from the server. " +
			"Working copies that still point at it keep their local data.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !confirmed {
				return errors.New("removing a repository deletes its objects and history; use --yes")
			}
			worktree, err := os.Getwd()
			if err != nil {
				return err
			}
			return runRemoteRemove(cmd.Context(), cmd.OutOrStdout(), worktree, args[0])
		},
	}

	cmd.Flags().BoolVar(&confirmed, "yes", false, "confirm deletion")
	return cmd
}

func runRemoteRemove(ctx context.Context, out io.Writer, worktree, name string) error {
	r, err := repo.Open(worktree)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()

	if err := r.DeleteRemoteRepo(ctx, name); err != nil {
		return err
	}
	fmt.Fprintf(out, "removed repository %s\n", name)
	return nil
}
