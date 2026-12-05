package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/spf13/cobra"

	"github.com/abrooka/tome/internal/server"
	"github.com/abrooka/tome/internal/version"
)

func newServeCmd() *cobra.Command {
	var listen, storageRoot, token string

	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Run the coordination server",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if storageRoot == "" {
				return errors.New("--storage is required")
			}
			return runServe(cmd.Context(), listen, storageRoot, token, cmd.OutOrStdout())
		},
	}

	cmd.Flags().StringVar(&listen, "listen", "127.0.0.1:8080", "listen address")
	cmd.Flags().StringVar(&storageRoot, "storage", "", "directory holding server repositories (required)")
	cmd.Flags().StringVar(&token, "token", "", "bearer token required on every request except health")

	return cmd
}

func runServe(ctx context.Context, listen, storageRoot, token string, out io.Writer) error {
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		return err
	}

	srv := server.New(version.Version, storageRoot, token)
	defer func() { _ = srv.Close() }()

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
