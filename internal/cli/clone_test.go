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

func TestRunClone(t *testing.T) {
	root := t.TempDir()
	srv, err := server.New("test", filepath.Join(root, "storage"), "token", "")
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
	initOpts := initOptions{
		mode: "server", endpoint: ts.URL, repo: "demo", token: "token",
	}
	if err := runInit(ctx, io.Discard, src, initOpts); err != nil {
		t.Fatalf("init source: %v", err)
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
	if err := r.CreateBranch(ctx, "alt"); err != nil {
		t.Fatalf("create branch: %v", err)
	}
	if err := r.Switch(ctx, "alt", repo.SwitchOptions{}); err != nil {
		t.Fatalf("switch: %v", err)
	}
	if err := os.WriteFile(filepath.Join(src, "asset.bin"), []byte("payload2"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Commit(ctx, "alt work", repo.CommitOptions{}); err != nil {
		t.Fatalf("commit alt: %v", err)
	}
	if _, err := r.Push(ctx); err != nil {
		t.Fatalf("push alt: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	dst := filepath.Join(root, "clone")
	var out, progress bytes.Buffer
	if err := runClone(ctx, &out, &progress, dst, ts.URL, "demo", "token", ""); err != nil {
		t.Fatalf("clone: %v", err)
	}
	if !strings.Contains(out.String(), "cloned "+ts.URL+"/demo at ") {
		t.Errorf("output = %q", out.String())
	}
	if !strings.Contains(progress.String(), "checkout asset.bin: 1/1 files, 7 bytes written") {
		t.Errorf("clone progress = %q", progress.String())
	}
	data, err := os.ReadFile(filepath.Join(dst, "asset.bin"))
	if err != nil {
		t.Fatalf("read cloned file: %v", err)
	}
	if string(data) != "payload" {
		t.Errorf("cloned content = %q", data)
	}

	alt := filepath.Join(root, "clone-alt")
	out.Reset()
	if err := runClone(ctx, &out, io.Discard, alt, ts.URL, "demo", "token", "alt"); err != nil {
		t.Fatalf("clone alt: %v", err)
	}
	if !strings.Contains(out.String(), "cloned "+ts.URL+"/demo branch alt at ") {
		t.Errorf("alt output = %q", out.String())
	}
	data, err = os.ReadFile(filepath.Join(alt, "asset.bin"))
	if err != nil {
		t.Fatalf("read alt file: %v", err)
	}
	if string(data) != "payload2" {
		t.Errorf("alt content = %q", data)
	}

	missingBranch := filepath.Join(root, "clone-missing-branch")
	if err := runClone(ctx, io.Discard, io.Discard, missingBranch, ts.URL, "demo", "token", "nope"); err == nil {
		t.Fatal("clone of a missing branch succeeded")
	}
	if _, err := os.Stat(missingBranch); !os.IsNotExist(err) {
		t.Errorf("failed branch clone left the destination behind: %v", err)
	}

	if err := runClone(ctx, io.Discard, io.Discard, dst, ts.URL, "demo", "token", ""); err == nil ||
		!strings.Contains(err.Error(), "already exists") {
		t.Errorf("second clone error = %v", err)
	}

	missing := filepath.Join(root, "missing")
	if err := runClone(ctx, io.Discard, io.Discard, missing, ts.URL, "nope", "token", ""); err == nil {
		t.Fatal("clone of a missing repository succeeded")
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Errorf("failed clone left the destination behind: %v", err)
	}
}
