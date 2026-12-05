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

func TestRemoteListAndRemove(t *testing.T) {
	root := t.TempDir()
	srv, err := server.New("test", filepath.Join(root, "storage"), "token", "")
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	srv.SetQuota(server.Quota{Objects: 10, Bytes: 1 << 20})
	t.Cleanup(func() { _ = srv.Close() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	ctx := context.Background()
	src := filepath.Join(root, "src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	initOpts := initOptions{mode: "server", endpoint: ts.URL, repo: "demo", token: "token"}
	if err := runInit(ctx, io.Discard, src, initOpts); err != nil {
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
	if err := runRemoteList(ctx, &out, src); err != nil {
		t.Fatalf("list: %v", err)
	}
	line := out.String()
	if !strings.Contains(line, "demo: 1 object, 7 bytes + ") ||
		!strings.Contains(line, "metadata bytes (limit 10 objects, 1048576 bytes)") {
		t.Errorf("list output = %q", line)
	}

	out.Reset()
	if err := runRemoteBranches(ctx, &out, src, ""); err != nil {
		t.Fatalf("branches: %v", err)
	}
	if !strings.Contains(out.String(), "main ") {
		t.Errorf("branches output = %q", out.String())
	}

	out.Reset()
	if err := runRemoteRemove(ctx, &out, src, "demo"); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if !strings.Contains(out.String(), "removed repository demo") {
		t.Errorf("remove output = %q", out.String())
	}

	out.Reset()
	if err := runRemoteList(ctx, &out, src); err != nil {
		t.Fatalf("list after remove: %v", err)
	}
	if !strings.Contains(out.String(), "no repositories") {
		t.Errorf("list after remove = %q", out.String())
	}

	if err := runRemoteRemove(ctx, io.Discard, src, "demo"); err == nil ||
		!strings.Contains(err.Error(), "does not exist") {
		t.Errorf("second remove error = %v", err)
	}
}
