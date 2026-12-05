package cli

import (
	"context"

	"github.com/spf13/cobra"
)

// Execute runs the root command.
func Execute(ctx context.Context) error {
	return newRootCmd().ExecuteContext(ctx)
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
	cmd.AddCommand(newCloneCmd())
	cmd.AddCommand(newServeCmd())
	cmd.AddCommand(newServiceCmd())
	cmd.AddCommand(newSelfUpdateCmd())
	cmd.AddCommand(newStatusCmd())
	cmd.AddCommand(newCommitCmd())
	cmd.AddCommand(newLogCmd())
	cmd.AddCommand(newShowCmd())
	cmd.AddCommand(newRestoreCmd())
	cmd.AddCommand(newLSCmd())
	cmd.AddCommand(newDiffCmd())
	cmd.AddCommand(newBranchCmd())
	cmd.AddCommand(newSwitchCmd())
	cmd.AddCommand(newExportCmd())
	cmd.AddCommand(newVerifyCmd())
	cmd.AddCommand(newPullCmd())
	cmd.AddCommand(newFetchCmd())
	cmd.AddCommand(newPushCmd())
	cmd.AddCommand(newRebaseCmd())
	cmd.AddCommand(newGCCmd())
	cmd.AddCommand(newRemoteCmd())

	return cmd
}
