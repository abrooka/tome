package cli

import (
	"github.com/spf13/cobra"

	"github.com/abrooka/tome/internal/service"
)

func newServiceCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "service",
		Short: "Manage the TOME server as a system service",
		Long:  "Install, remove and control the TOME coordination server as a systemd unit (Linux) or a Windows service.",
	}
	cmd.AddCommand(
		newServiceInstallCmd(),
		newServiceUninstallCmd(),
		newServiceStartCmd(),
		newServiceStopCmd(),
		newServiceRestartCmd(),
		newServiceStatusCmd(),
		newServiceTokenCmd(),
		newServiceRunCmd(),
	)
	return cmd
}

func newServiceInstallCmd() *cobra.Command {
	var opts service.InstallOptions
	var noStart, asPackage bool

	cmd := &cobra.Command{
		Use:   "install",
		Short: "Install and start the server service",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			opts.Start = !noStart
			opts.Package = asPackage
			opts.Out = cmd.OutOrStdout()
			return service.Install(opts)
		},
	}

	cmd.Flags().StringVar(&opts.ConfigPath, "config", "", "server configuration file (default depends on the platform)")
	cmd.Flags().StringVar(&opts.Listen, "listen", "", "listen address for a new configuration")
	cmd.Flags().StringVar(&opts.Storage, "storage", "", "data directory for a new configuration")
	cmd.Flags().StringVar(&opts.Token, "token", "", "bearer token for a new configuration (random when empty)")
	cmd.Flags().StringVar(&opts.User, "user", "", "service user on Linux (default tome)")
	cmd.Flags().BoolVar(&noStart, "no-start", false, "install the service without starting it")
	cmd.Flags().BoolVar(&opts.Force, "force", false, "overwrite an existing configuration")
	cmd.Flags().BoolVar(&asPackage, "package", false, "non-interactive mode used by package post-install scripts")
	_ = cmd.Flags().MarkHidden("package")

	return cmd
}

func newServiceUninstallCmd() *cobra.Command {
	var purge bool
	cmd := &cobra.Command{
		Use:   "uninstall",
		Short: "Stop and remove the server service",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return service.Uninstall(purge, cmd.OutOrStdout())
		},
	}
	cmd.Flags().BoolVar(&purge, "purge", false, "also delete configuration, data and the service user")
	return cmd
}

func newServiceStartCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "start",
		Short: "Start the server service",
		Args:  cobra.NoArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return service.Start() },
	}
}

func newServiceStopCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "stop",
		Short: "Stop the server service",
		Args:  cobra.NoArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return service.Stop() },
	}
}

func newServiceRestartCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "restart",
		Short: "Restart the server service",
		Args:  cobra.NoArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return service.Restart() },
	}
}

func newServiceStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show the server service state",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return service.Status(cmd.OutOrStdout())
		},
	}
}

func newServiceTokenCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "token",
		Short: "Print the configured server token",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return service.Token(cmd.OutOrStdout())
		},
	}
}

func newServiceRunCmd() *cobra.Command {
	var configPath string
	cmd := &cobra.Command{
		Use:    "run",
		Short:  "Run the service loop (used by the Windows service manager)",
		Args:   cobra.NoArgs,
		Hidden: true,
		RunE: func(_ *cobra.Command, _ []string) error {
			return service.Run(configPath)
		},
	}
	cmd.Flags().StringVar(&configPath, "config", "", "server configuration file")
	return cmd
}
