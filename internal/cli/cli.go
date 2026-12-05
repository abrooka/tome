package cli

import (
	"github.com/spf13/cobra"
)

// Execute runs the root command.
func Execute() error {
	return newRootCmd().Execute()
}

func newRootCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:           "tome",
		Short:         "Tracked Object Manifest Engine",
		Long:          "TOME versions large binary assets using immutable, content-addressed storage.",
		SilenceUsage:  true,
		SilenceErrors: true,
	}

	cmd.AddCommand(newVersionCmd())
	cmd.AddCommand(newInitCmd())
	addStubCommands(cmd)

	return cmd
}
