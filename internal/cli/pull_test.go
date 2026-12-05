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

func TestRunPullDryRun(t *testing.T) {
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
		mode: "server", endpoint: ts.URL, repo: "demo",
	}); err != nil {
		t.Fatalf("init: %v", err)
	}
	if err := os.WriteFile(filepath.Join(src, "asset.bin"), []byte("first"), 0o644); err != nil {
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

	dst := filepath.Join(root, "clone")
	if err := runClone(ctx, io.Discard, dst, ts.URL, "demo", "", ""); err != nil {
		t.Fatalf("clone: %v", err)
	}

	if err := os.WriteFile(filepath.Join(src, "asset.bin"), []byte("second"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Commit(ctx, "second", repo.CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if _, err := r.Push(ctx); err != nil {
		t.Fatalf("push: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := runPull(ctx, &out, dst, false, true); err != nil {
		t.Fatalf("pull dry-run: %v", err)
	}
	if !strings.Contains(out.String(), "would fast-forward 1 commit, change 1 file; branch would move to ") {
		t.Errorf("dry-run output = %q", out.String())
	}
	data, err := os.ReadFile(filepath.Join(dst, "asset.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "first" {
		t.Errorf("asset.bin = %q after a dry run, want first", data)
	}

	if err := os.WriteFile(filepath.Join(dst, "asset.bin"), []byte("local"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := runPull(ctx, &out, dst, false, true); err != nil {
		t.Fatalf("pull dry-run with local changes: %v", err)
	}
	if !strings.Contains(out.String(), "would be blocked by 1 local change:\n  asset.bin\n") {
		t.Errorf("blocked dry-run output = %q", out.String())
	}
	if err := os.WriteFile(filepath.Join(dst, "asset.bin"), []byte("first"), 0o644); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	if err := runPull(ctx, &out, dst, false, false); err != nil {
		t.Fatalf("pull: %v", err)
	}
	if !strings.HasPrefix(out.String(), "updated to ") {
		t.Errorf("pull output = %q", out.String())
	}
	data, err = os.ReadFile(filepath.Join(dst, "asset.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "second" {
		t.Errorf("asset.bin = %q, want second", data)
	}

	out.Reset()
	if err := runPull(ctx, &out, dst, false, true); err != nil {
		t.Fatalf("pull dry-run after pull: %v", err)
	}
	if strings.TrimSpace(out.String()) != "already up to date" {
		t.Errorf("dry-run after pull = %q", out.String())
	}
}
