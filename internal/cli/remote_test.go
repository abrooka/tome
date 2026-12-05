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

	"github.com/abrooka/tome/internal/remote"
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
	if err := runRemoteList(ctx, &out, src, false); err != nil {
		t.Fatalf("list: %v", err)
	}
	line := out.String()
	if !strings.Contains(line, "demo: 1 object, 7 bytes + ") ||
		!strings.Contains(line, "metadata bytes (limit 10 objects, 1048576 bytes)") {
		t.Errorf("list output = %q", line)
	}

	out.Reset()
	if err := runRemoteList(ctx, &out, src, true); err != nil {
		t.Fatalf("list json: %v", err)
	}
	var list remote.RepoList
	if err := json.Unmarshal(out.Bytes(), &list); err != nil {
		t.Fatalf("decode list json: %v", err)
	}
	if len(list.Repos) != 1 || list.Repos[0].Name != "demo" || list.Repos[0].Objects != 1 ||
		list.Repos[0].Bytes != 7 || list.Limits != (remote.RepoLimits{Objects: 10, Bytes: 1 << 20}) {
		t.Errorf("list json = %+v", list)
	}

	out.Reset()
	if err := runRemoteBranches(ctx, &out, src, "", false); err != nil {
		t.Fatalf("branches: %v", err)
	}
	if !strings.Contains(out.String(), "main ") {
		t.Errorf("branches output = %q", out.String())
	}

	out.Reset()
	if err := runRemoteBranches(ctx, &out, src, "", true); err != nil {
		t.Fatalf("branches json: %v", err)
	}
	var branches []remote.Branch
	if err := json.Unmarshal(out.Bytes(), &branches); err != nil {
		t.Fatalf("decode branches json: %v", err)
	}
	if len(branches) != 1 || branches[0].Name != "main" || len(branches[0].Commit) != 64 {
		t.Errorf("branches json = %+v", branches)
	}

	out.Reset()
	if err := runRemoteRemove(ctx, &out, src, "demo"); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if !strings.Contains(out.String(), "removed repository demo") {
		t.Errorf("remove output = %q", out.String())
	}

	out.Reset()
	if err := runRemoteList(ctx, &out, src, false); err != nil {
		t.Fatalf("list after remove: %v", err)
	}
	if !strings.Contains(out.String(), "no repositories") {
		t.Errorf("list after remove = %q", out.String())
	}

	out.Reset()
	if err := runRemoteList(ctx, &out, src, true); err != nil {
		t.Fatalf("list json after remove: %v", err)
	}
	if !strings.Contains(out.String(), `"repos": []`) {
		t.Errorf("empty list json = %q", out.String())
	}

	if err := runRemoteRemove(ctx, io.Discard, src, "demo"); err == nil ||
		!strings.Contains(err.Error(), "does not exist") {
		t.Errorf("second remove error = %v", err)
	}
}

func TestRemoteMigratePrintsProgress(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "work")
	remote := filepath.Join(root, "remote")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := runInit(ctx, io.Discard, work, initOptions{mode: "local", remote: remote}); err != nil {
		t.Fatalf("init: %v", err)
	}
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := repo.Open(work)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Commit(ctx, "first", repo.CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	t.Chdir(work)
	var out, progress bytes.Buffer
	cmd := newRemoteMigrateCmd()
	cmd.SetOut(&out)
	cmd.SetErr(&progress)
	cmd.SetArgs([]string{filepath.Join(root, "new-remote")})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if !strings.Contains(out.String(), "copied 1 objects (5 bytes)") {
		t.Errorf("migrate output = %q", out.String())
	}
	if !strings.Contains(progress.String(), "1/1 objects, 5 bytes copied") {
		t.Errorf("migrate progress = %q", progress.String())
	}
}

func TestRemoteMigrateDryRun(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "work")
	remote := filepath.Join(root, "remote")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := runInit(ctx, io.Discard, work, initOptions{mode: "local", remote: remote}); err != nil {
		t.Fatalf("init: %v", err)
	}
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := repo.Open(work)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Commit(ctx, "first", repo.CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	t.Chdir(work)
	dest := filepath.Join(root, "new-remote")
	var out bytes.Buffer
	cmd := newRemoteMigrateCmd()
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"--dry-run", dest})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("migrate --dry-run: %v", err)
	}
	if !strings.Contains(out.String(), "would copy 1 objects (5 bytes), 0 already present") ||
		!strings.Contains(out.String(), "metadata: would copy") {
		t.Errorf("dry-run output = %q", out.String())
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatalf("dry run touched the destination: %v", err)
	}

	out.Reset()
	cmd = newRemoteMigrateCmd()
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"--dry-run", "--json", dest})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("migrate --dry-run --json: %v", err)
	}
	var plan struct {
		Destination string `json:"destination"`
		Objects     int    `json:"objects"`
		Present     int    `json:"present"`
		Bytes       int64  `json:"bytes"`
		Metadata    bool   `json:"metadata"`
	}
	if err := json.Unmarshal(out.Bytes(), &plan); err != nil {
		t.Fatalf("decode migrate JSON: %v", err)
	}
	if plan.Destination != dest || plan.Objects != 1 || plan.Present != 0 ||
		plan.Bytes != 5 || !plan.Metadata {
		t.Errorf("plan = %+v", plan)
	}

	cmd = newRemoteMigrateCmd()
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"--json", dest})
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "--json applies to --dry-run") {
		t.Errorf("migrate --json error = %v", err)
	}
}
