package cli

import (
	"errors"

	"github.com/spf13/cobra"

	"github.com/abrooka/tome/internal/config"
	"github.com/abrooka/tome/internal/serve"
)

type serveOptions struct {
	configPath string
	listen     string
	storage    string
	token      string
	aclPath    string
	auditPath  string
	auditJSON  bool
	quota      struct {
		objects int64
		bytes   int64
	}
	s3 struct {
		bucket    string
		endpoint  string
		region    string
		prefix    string
		pathStyle bool
		insecure  bool
	}
}

func newServeCmd() *cobra.Command {
	var opts serveOptions

	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Run the coordination server",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg := config.DefaultServe()
			if opts.configPath != "" {
				loaded, err := config.LoadServe(opts.configPath)
				if err != nil {
					return err
				}
				cfg = loaded
			}
			applyServeFlags(cmd, cfg, opts)
			if cfg.Storage == "" {
				return errors.New("--storage is required")
			}
			if err := cfg.Validate(); err != nil {
				return err
			}
			return serve.Run(cmd.Context(), cfg, cmd.OutOrStdout())
		},
	}

	cmd.Flags().StringVar(&opts.configPath, "config", "", "TOML server configuration file (flags override its values)")
	cmd.Flags().StringVar(&opts.listen, "listen", config.DefaultListen, "listen address")
	cmd.Flags().StringVar(&opts.storage, "storage", "", "directory holding server repositories and metadata (required)")
	cmd.Flags().StringVar(&opts.token, "token", "", "bearer token required on every request except health")
	cmd.Flags().StringVar(&opts.aclPath, "acl", "", "file mapping repository names to bearer tokens")
	cmd.Flags().StringVar(&opts.auditPath, "audit", "", "append a line per request to this file")
	cmd.Flags().BoolVar(&opts.auditJSON, "audit-json", false, "write audit entries as JSON lines (requires --audit)")
	cmd.Flags().Int64Var(&opts.quota.objects, "quota-objects", 0, "maximum stored objects per repository (0 = unlimited)")
	cmd.Flags().Int64Var(&opts.quota.bytes, "quota-bytes", 0, "maximum stored object and metadata bytes per repository (0 = unlimited)")

	cmd.Flags().StringVar(&opts.s3.bucket, "s3-bucket", "", "store objects in this S3-compatible bucket")
	cmd.Flags().StringVar(&opts.s3.endpoint, "s3-endpoint", config.DefaultS3Endpoint, "S3-compatible endpoint host")
	cmd.Flags().StringVar(&opts.s3.region, "s3-region", config.DefaultS3Region, "S3 region")
	cmd.Flags().StringVar(&opts.s3.prefix, "s3-prefix", "", "key prefix shared by all repositories")
	cmd.Flags().BoolVar(&opts.s3.pathStyle, "s3-path-style", false, "address buckets by path instead of host")
	cmd.Flags().BoolVar(&opts.s3.insecure, "s3-insecure", false, "talk to the object store over plain HTTP")

	return cmd
}

// applyServeFlags overlays the flags the user set on top of the file values.
func applyServeFlags(cmd *cobra.Command, cfg *config.Serve, opts serveOptions) {
	flags := cmd.Flags()
	if flags.Changed("listen") {
		cfg.Listen = opts.listen
	}
	if flags.Changed("storage") {
		cfg.Storage = opts.storage
	}
	if flags.Changed("token") {
		cfg.Token = opts.token
	}
	if flags.Changed("acl") {
		cfg.ACL = opts.aclPath
	}
	if flags.Changed("audit") {
		cfg.Audit = opts.auditPath
	}
	if flags.Changed("audit-json") {
		cfg.AuditJSON = opts.auditJSON
	}
	if flags.Changed("quota-objects") {
		cfg.QuotaObjects = opts.quota.objects
	}
	if flags.Changed("quota-bytes") {
		cfg.QuotaBytes = opts.quota.bytes
	}
	if flags.Changed("s3-bucket") {
		cfg.S3.Bucket = opts.s3.bucket
	}
	if flags.Changed("s3-endpoint") {
		cfg.S3.Endpoint = opts.s3.endpoint
	}
	if flags.Changed("s3-region") {
		cfg.S3.Region = opts.s3.region
	}
	if flags.Changed("s3-prefix") {
		cfg.S3.Prefix = opts.s3.prefix
	}
	if flags.Changed("s3-path-style") {
		cfg.S3.PathStyle = opts.s3.pathStyle
	}
	if flags.Changed("s3-insecure") {
		cfg.S3.Insecure = opts.s3.insecure
	}
}
