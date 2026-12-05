package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/abrooka/tome/internal/integrity"
	"github.com/abrooka/tome/internal/repo"
)

func newVerifyCmd() *cobra.Command {
	var (
		local  bool
		remote bool
		repair bool
		asJSON bool
	)

	cmd := &cobra.Command{
		Use:   "verify",
		Short: "Verify object integrity",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if local && remote {
				return errors.New("--local and --remote are mutually exclusive")
			}
			if repair && !local {
				return errors.New("--repair requires --local")
			}

			worktree, err := os.Getwd()
			if err != nil {
				return err
			}
			return runVerify(cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr(), worktree, local, repair, asJSON)
		},
	}

	cmd.Flags().BoolVar(&local, "local", false, "re-hash cached objects instead of backend content")
	cmd.Flags().BoolVar(&remote, "remote", false, "verify stored backend content (default)")
	cmd.Flags().BoolVar(&repair, "repair", false, "re-download corrupt cached objects (requires --local)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the verification report as JSON")
	return cmd
}

type verifyJSON struct {
	Mode    string            `json:"mode"`
	Files   int               `json:"files"`
	Chunks  int               `json:"chunks"`
	Objects int               `json:"objects"`
	Repairs int               `json:"repairs"`
	Issues  []integrity.Issue `json:"issues"`
}

func runVerify(ctx context.Context, out, progress io.Writer, worktree string, local, repair, asJSON bool) error {
	r, err := repo.Open(worktree)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()

	var report repo.VerifyReport
	mode := "remote"
	if local {
		mode = "local"
		r.VerifyProgress = newVerifyReporter(progress)
		report, err = r.VerifyLocal(ctx, repair)
	} else {
		report, err = r.VerifyRemote(ctx)
	}
	if err != nil {
		return err
	}

	if asJSON {
		issues := report.Issues
		if issues == nil {
			issues = []integrity.Issue{}
		}
		if err := writeJSON(out, verifyJSON{
			Mode:    mode,
			Files:   report.Files,
			Chunks:  report.Chunks,
			Objects: report.Objects,
			Repairs: report.Repairs,
			Issues:  issues,
		}); err != nil {
			return err
		}
	} else if local {
		for _, issue := range report.Issues {
			fmt.Fprintf(out, "%s\n", issue)
		}
		fmt.Fprintf(out, "verified %d cached objects, repaired %d, %d issue(s)\n",
			report.Objects, report.Repairs, len(report.Issues))
	} else {
		for _, issue := range report.Issues {
			fmt.Fprintf(out, "%s\n", issue)
		}
		fmt.Fprintf(out, "verified %d files (%d chunks), %d issue(s)\n",
			report.Files, report.Chunks, len(report.Issues))
	}

	if len(report.Issues) > 0 {
		return errors.New("verification failed")
	}
	return nil
}
