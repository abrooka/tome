package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/abrooka/tome/internal/repo"
	"github.com/abrooka/tome/internal/server"
)

func TestRunPushDryRun(t *testing.T) {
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
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := runPush(ctx, &out, io.Discard, src, true, false); err != nil {
		t.Fatalf("push dry-run: %v", err)
	}
	if !strings.Contains(out.String(), "would upload 1 object (7 bytes)") ||
		!strings.Contains(out.String(), "would push 1 commit; branch would move to ") {
		t.Errorf("dry-run output = %q", out.String())
	}

	out.Reset()
	if err := runPush(ctx, &out, io.Discard, src, true, true); err != nil {
		t.Fatalf("push dry-run --json: %v", err)
	}
	var plan struct {
		UpToDate    bool   `json:"up_to_date"`
		Commits     int    `json:"commits"`
		Objects     int    `json:"objects"`
		ObjectBytes int64  `json:"object_bytes"`
		Commit      string `json:"commit"`
	}
	if err := json.NewDecoder(&out).Decode(&plan); err != nil {
		t.Fatalf("decode push JSON: %v", err)
	}
	if plan.UpToDate || plan.Commits != 1 || plan.Objects != 1 || plan.ObjectBytes != 7 ||
		len(plan.Commit) != 64 {
		t.Errorf("JSON plan = %+v", plan)
	}

	out.Reset()
	var progress bytes.Buffer
	if err := runPush(ctx, &out, &progress, src, false, false); err != nil {
		t.Fatalf("push: %v", err)
	}
	if !strings.Contains(out.String(), "uploaded 1 object") ||
		!strings.Contains(out.String(), "pushed 1 commit; branch is at ") {
		t.Errorf("push output = %q, want the dry run to have uploaded nothing", out.String())
	}
	if !strings.Contains(progress.String(), "upload 1 object, 7 bytes sent") {
		t.Errorf("push progress = %q", progress.String())
	}

	out.Reset()
	if err := runPush(ctx, &out, io.Discard, src, true, false); err != nil {
		t.Fatalf("push dry-run after push: %v", err)
	}
	if !strings.Contains(out.String(), "already up to date") {
		t.Errorf("dry-run after push = %q", out.String())
	}

	out.Reset()
	if err := runPush(ctx, &out, io.Discard, src, true, true); err != nil {
		t.Fatalf("push dry-run --json after push: %v", err)
	}
	var done struct {
		UpToDate    bool   `json:"up_to_date"`
		Commits     int    `json:"commits"`
		Objects     int    `json:"objects"`
		ObjectBytes int64  `json:"object_bytes"`
		Commit      string `json:"commit"`
	}
	if err := json.NewDecoder(&out).Decode(&done); err != nil {
		t.Fatalf("decode push JSON: %v", err)
	}
	if !done.UpToDate || done.Commits != 0 || done.Objects != 0 || done.Commit == "" {
		t.Errorf("JSON after push = %+v", done)
	}

	if err := runPush(ctx, &out, io.Discard, src, false, true); err == nil ||
		!strings.Contains(err.Error(), "--json applies to --dry-run") {
		t.Errorf("push --json error = %v", err)
	}
}

func TestFetchPrintsProgress(t *testing.T) {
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
	r, err := repo.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "a.txt"), []byte("alpha"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Commit(ctx, "first", repo.CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := os.WriteFile(filepath.Join(src, "a.txt"), []byte("beta"), 0o644); err != nil {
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

	dst := filepath.Join(root, "dst")
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := runInit(ctx, io.Discard, dst, initOptions{
		mode: "server", endpoint: ts.URL, repo: "demo",
	}); err != nil {
		t.Fatalf("init dst: %v", err)
	}

	t.Chdir(dst)
	var out, progress bytes.Buffer
	cmd := newFetchCmd()
	cmd.SetOut(&out)
	cmd.SetErr(&progress)
	cmd.SetArgs(nil)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if !strings.Contains(out.String(), "fetched ") {
		t.Errorf("fetch output = %q", out.String())
	}
	if !strings.Contains(progress.String(), "fetched 1 commit") {
		t.Errorf("fetch progress = %q", progress.String())
	}
}
