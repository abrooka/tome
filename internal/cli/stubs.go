package cli

import (
	"fmt"

	"github.com/spf13/cobra"
)

// Commands that are part of the v1 surface but not implemented yet.
var stubCommands = []struct {
	use   string
	short string
}{
	{"status", "Show working tree status"},
	{"commit", "Record a snapshot of the working tree"},
	{"log", "Show commit history"},
	{"branch", "List or create branches"},
	{"switch", "Switch to another branch"},
	{"fetch", "Update local metadata without touching the work tree"},
	{"pull", "Fetch and update the work tree"},
	{"push", "Upload commits and update the remote branch"},
	{"rebase", "Replay local commits onto the remote head"},
	{"verify", "Verify object integrity"},
	{"gc", "Remove unreachable objects"},
	{"export", "Materialize a commit into a plain directory"},
	{"remote", "Manage the remote storage"},
}

func addStubCommands(root *cobra.Command) {
	for _, s := range stubCommands {
		root.AddCommand(newStubCmd(s.use, s.short))
	}
}

func newStubCmd(use, short string) *cobra.Command {
	return &cobra.Command{
		Use:   use,
		Short: short,
		RunE: func(_ *cobra.Command, _ []string) error {
			return fmt.Errorf("%s is not implemented yet", use)
		},
	}
}
