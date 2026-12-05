package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path"
	"time"

	"github.com/spf13/cobra"

	"github.com/abrooka/tome/internal/server"
	"github.com/abrooka/tome/internal/storage"
	"github.com/abrooka/tome/internal/storage/s3"
	"github.com/abrooka/tome/internal/version"
)

type serveOptions struct {
	listen      string
	storageRoot string
	token       string
	aclPath     string
	auditPath   string
	auditJSON   bool
	quota       server.Quota
	s3          s3Options
}

type s3Options struct {
	bucket    string
	endpoint  string
	region    string
	prefix    string
	pathStyle bool
	insecure  bool
}

func newServeCmd() *cobra.Command {
	var opts serveOptions

	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Run the coordination server",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if opts.storageRoot == "" {
				return errors.New("--storage is required")
			}
			if opts.quota.Objects < 0 || opts.quota.Bytes < 0 {
				return errors.New("quota limits must not be negative")
			}
			if opts.auditJSON && opts.auditPath == "" {
				return errors.New("--audit-json requires --audit")
			}
			return runServe(cmd.Context(), opts, cmd.OutOrStdout())
		},
	}

	cmd.Flags().StringVar(&opts.listen, "listen", "127.0.0.1:8080", "listen address")
	cmd.Flags().StringVar(&opts.storageRoot, "storage", "", "directory holding server repositories and metadata (required)")
	cmd.Flags().StringVar(&opts.token, "token", "", "bearer token required on every request except health")
	cmd.Flags().StringVar(&opts.aclPath, "acl", "", "file mapping repository names to bearer tokens")
	cmd.Flags().StringVar(&opts.auditPath, "audit", "", "append a line per request to this file")
	cmd.Flags().BoolVar(&opts.auditJSON, "audit-json", false, "write audit entries as JSON lines (requires --audit)")
	cmd.Flags().Int64Var(&opts.quota.Objects, "quota-objects", 0, "maximum stored objects per repository (0 = unlimited)")
	cmd.Flags().Int64Var(&opts.quota.Bytes, "quota-bytes", 0, "maximum stored object and metadata bytes per repository (0 = unlimited)")

	cmd.Flags().StringVar(&opts.s3.bucket, "s3-bucket", "", "store objects in this S3-compatible bucket")
	cmd.Flags().StringVar(&opts.s3.endpoint, "s3-endpoint", "s3.amazonaws.com", "S3-compatible endpoint host")
	cmd.Flags().StringVar(&opts.s3.region, "s3-region", "us-east-1", "S3 region")
	cmd.Flags().StringVar(&opts.s3.prefix, "s3-prefix", "", "key prefix shared by all repositories")
	cmd.Flags().BoolVar(&opts.s3.pathStyle, "s3-path-style", false, "address buckets by path instead of host")
	cmd.Flags().BoolVar(&opts.s3.insecure, "s3-insecure", false, "talk to the object store over plain HTTP")

	return cmd
}

func runServe(ctx context.Context, opts serveOptions, out io.Writer) error {
	ln, err := net.Listen("tcp", opts.listen)
	if err != nil {
		return err
	}

	srv, err := server.New(version.Version, opts.storageRoot, opts.token, opts.aclPath)
	if err != nil {
		_ = ln.Close()
		return err
	}
	defer func() { _ = srv.Close() }()

	if opts.s3.bucket != "" {
		factory, err := s3Factory(opts.s3)
		if err != nil {
			_ = ln.Close()
			return err
		}
		srv.SetStoreFactory(factory)
	}
	srv.SetQuota(opts.quota)

	if opts.auditPath != "" {
		audit, err := os.OpenFile(opts.auditPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			_ = ln.Close()
			return err
		}
		defer func() { _ = audit.Close() }()
		srv.SetAudit(audit)
		if opts.auditJSON {
			srv.SetAuditJSON()
		}
	}

	httpSrv := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	if _, err := fmt.Fprintf(out, "TOME server listening on %s\n", ln.Addr()); err != nil {
		_ = ln.Close()
		return err
	}

	errCh := make(chan error, 1)
	go func() { errCh <- httpSrv.Serve(ln) }()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return httpSrv.Shutdown(shutdownCtx)
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

// s3Factory gives each repository its own key prefix in the shared bucket.
// Credentials come from AWS_ACCESS_KEY_ID, AWS_SECRET_ACCESS_KEY and
// AWS_SESSION_TOKEN.
func s3Factory(opts s3Options) (func(repoID, dir string) (storage.Store, error), error) {
	base := s3.Config{
		Endpoint:   opts.endpoint,
		Region:     opts.region,
		Bucket:     opts.bucket,
		Prefix:     opts.prefix,
		AccessKey:  os.Getenv("AWS_ACCESS_KEY_ID"),
		SecretKey:  os.Getenv("AWS_SECRET_ACCESS_KEY"),
		SessionKey: os.Getenv("AWS_SESSION_TOKEN"),
		PathStyle:  opts.pathStyle,
		Insecure:   opts.insecure,
	}
	if _, err := s3.New(base); err != nil {
		return nil, err
	}
	return func(repoID, _ string) (storage.Store, error) {
		cfg := base
		cfg.Prefix = path.Join(opts.prefix, repoID)
		return s3.New(cfg)
	}, nil
}
