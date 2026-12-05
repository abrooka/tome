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
	{"rebase", "Replay local commits onto the remote head"},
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
