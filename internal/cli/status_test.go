package cli

import (
	"bytes"
	"context"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/abrooka/tome/internal/repo"
	"github.com/abrooka/tome/internal/server"
)

func TestRunStatusReportsUpstream(t *testing.T) {
	root := t.TempDir()
	srv, err := server.New("test", filepath.Join(root, "storage"), "", "")
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	ctx := context.Background()
	src := filepath.Join(root, "src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := runInit(ctx, io.Discard, src, initOptions{
		mode: "server", endpoint: ts.URL, repo: "demo", token: "",
	}); err != nil {
		t.Fatalf("init: %v", err)
	}
	if err := os.WriteFile(filepath.Join(src, "asset.bin"), []byte("payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := repo.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Commit(ctx, "first", repo.CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if _, err := r.Push(ctx); err != nil {
		t.Fatalf("push: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := runStatus(ctx, &out, src, false); err != nil {
		t.Fatalf("status: %v", err)
	}
	if !strings.Contains(out.String(), "nothing to commit, working tree clean") ||
		!strings.Contains(out.String(), "up to date with upstream main") {
		t.Errorf("clean status = %q", out.String())
	}

	if err := os.WriteFile(filepath.Join(src, "asset.bin"), []byte("payload2"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err = repo.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Commit(ctx, "second", repo.CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	if err := runStatus(ctx, &out, src, false); err != nil {
		t.Fatalf("status: %v", err)
	}
	if !strings.Contains(out.String(), "ahead of upstream main by 1") {
		t.Errorf("ahead status = %q", out.String())
	}
}
