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
	if err := runClone(ctx, io.Discard, io.Discard, dst, ts.URL, "demo", "", ""); err != nil {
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
	if err := runPull(ctx, &out, io.Discard, dst, false, true, false); err != nil {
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
	if err := runPull(ctx, &out, io.Discard, dst, false, true, false); err != nil {
		t.Fatalf("pull dry-run with local changes: %v", err)
	}
	if !strings.Contains(out.String(), "would be blocked by 1 local change:\n  asset.bin\n") {
		t.Errorf("blocked dry-run output = %q", out.String())
	}

	out.Reset()
	if err := runPull(ctx, &out, io.Discard, dst, false, true, true); err != nil {
		t.Fatalf("pull dry-run --json: %v", err)
	}
	var plan struct {
		UpToDate  bool     `json:"up_to_date"`
		Commits   int      `json:"commits"`
		Files     int      `json:"files"`
		Conflicts []string `json:"conflicts"`
		Locked    []string `json:"locked"`
		Commit    string   `json:"commit"`
	}
	if err := json.NewDecoder(&out).Decode(&plan); err != nil {
		t.Fatalf("decode dry-run JSON: %v", err)
	}
	if plan.Conflicts == nil || plan.Locked == nil {
		t.Errorf("json lists should be non-nil: %+v", plan)
	}
	if plan.UpToDate || plan.Commits != 1 || plan.Files != 1 || len(plan.Commit) != 64 {
		t.Errorf("JSON plan = %+v", plan)
	}
	if len(plan.Conflicts) != 1 || plan.Conflicts[0] != "asset.bin" {
		t.Errorf("JSON conflicts = %v, want asset.bin", plan.Conflicts)
	}

	if err := os.WriteFile(filepath.Join(dst, "asset.bin"), []byte("first"), 0o644); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	if err := runPull(ctx, &out, io.Discard, dst, false, false, false); err != nil {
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
	if err := runPull(ctx, &out, io.Discard, dst, false, true, true); err != nil {
		t.Fatalf("pull dry-run --json after pull: %v", err)
	}
	var done struct {
		UpToDate  bool     `json:"up_to_date"`
		Commits   int      `json:"commits"`
		Files     int      `json:"files"`
		Conflicts []string `json:"conflicts"`
		Commit    string   `json:"commit"`
	}
	if err := json.NewDecoder(&out).Decode(&done); err != nil {
		t.Fatalf("decode JSON: %v", err)
	}
	if !done.UpToDate || done.Commits != 0 || done.Files != 0 || done.Conflicts == nil ||
		len(done.Conflicts) != 0 || done.Commit == "" {
		t.Errorf("JSON after pull = %+v", done)
	}

	if err := runPull(ctx, &out, io.Discard, dst, false, false, true); err == nil ||
		!strings.Contains(err.Error(), "--json applies to --dry-run") {
		t.Errorf("pull --json error = %v", err)
	}
}
