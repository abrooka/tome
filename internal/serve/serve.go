// Package serve runs the TOME coordination server from a resolved
// configuration.
package serve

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

	"github.com/abrooka/tome/internal/config"
	"github.com/abrooka/tome/internal/server"
	"github.com/abrooka/tome/internal/storage"
	"github.com/abrooka/tome/internal/storage/s3"
	"github.com/abrooka/tome/internal/version"
)

// Run listens on cfg.Listen and serves until ctx is canceled.
func Run(ctx context.Context, cfg *config.Serve, out io.Writer) error {
	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return err
	}
	return RunListener(ctx, cfg, ln, out)
}

// RunListener serves on an already open listener. Service hosts that must
// report readiness before serving can bind the listener themselves.
func RunListener(ctx context.Context, cfg *config.Serve, ln net.Listener, out io.Writer) error {
	srv, err := server.New(version.Version, cfg.Storage, cfg.Token, cfg.ACL)
	if err != nil {
		_ = ln.Close()
		return err
	}
	defer func() { _ = srv.Close() }()

	if cfg.S3.Bucket != "" {
		factory, err := s3Factory(cfg.S3)
		if err != nil {
			_ = ln.Close()
			return err
		}
		srv.SetStoreFactory(factory)
	}
	srv.SetQuota(server.Quota{Objects: cfg.QuotaObjects, Bytes: cfg.QuotaBytes})

	if cfg.Audit != "" {
		audit, err := os.OpenFile(cfg.Audit, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			_ = ln.Close()
			return err
		}
		defer func() { _ = audit.Close() }()
		srv.SetAudit(audit)
		if cfg.AuditJSON {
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
func s3Factory(cfg config.ServeS3) (func(repoID, dir string) (storage.Store, error), error) {
	base := s3.Config{
		Endpoint:   cfg.Endpoint,
		Region:     cfg.Region,
		Bucket:     cfg.Bucket,
		Prefix:     cfg.Prefix,
		AccessKey:  os.Getenv("AWS_ACCESS_KEY_ID"),
		SecretKey:  os.Getenv("AWS_SECRET_ACCESS_KEY"),
		SessionKey: os.Getenv("AWS_SESSION_TOKEN"),
		PathStyle:  cfg.PathStyle,
		Insecure:   cfg.Insecure,
	}
	if _, err := s3.New(base); err != nil {
		return nil, err
	}
	return func(repoID, _ string) (storage.Store, error) {
		scoped := base
		scoped.Prefix = path.Join(cfg.Prefix, repoID)
		return s3.New(scoped)
	}, nil
}
