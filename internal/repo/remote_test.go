package repo

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/abrooka/tome/internal/config"
	"github.com/abrooka/tome/internal/server"
)

func newServerWorktree(t *testing.T, endpoint, repoID, token string) (*Repo, string) {
	t.Helper()
	dir := t.TempDir()
	for _, sub := range []string{"objects", "tmp"} {
		if err := os.MkdirAll(filepath.Join(dir, ".tome", sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cfg := config.Default(config.ModeServer, "")
	cfg.Remote.Endpoint = endpoint
	cfg.Remote.Repo = repoID
	cfg.Remote.Token = token
	cfg.Author.Name = "Tester"
	if err := config.Save(filepath.Join(dir, ".tome", "config.toml"), cfg); err != nil {
		t.Fatal(err)
	}
	r, err := Open(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r, dir
}

func serverWriteFile(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func serverReadFile(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return string(data)
}

func TestServerModePushAndPull(t *testing.T) {
	srv, err := server.New("test", t.TempDir(), "token", "")
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	ctx := context.Background()
	a, aDir := newServerWorktree(t, ts.URL, "demo", "token")
	serverWriteFile(t, aDir, "a.txt", "alpha")
	if _, err := a.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	result, err := a.Push(ctx)
	if err != nil {
		t.Fatalf("push: %v", err)
	}
	if result.Pushed != 1 {
		t.Fatalf("pushed = %d", result.Pushed)
	}
	again, err := a.Push(ctx)
	if err != nil || !again.UpToDate {
		t.Fatalf("second push = %+v, %v", again, err)
	}

	b, bDir := newServerWorktree(t, ts.URL, "demo", "token")
	pulled, err := b.Pull(ctx, PullOptions{})
	if err != nil {
		t.Fatalf("pull: %v", err)
	}
	if pulled.UpToDate {
		t.Fatal("fresh clone reported up to date")
	}
	if got := serverReadFile(t, bDir, "a.txt"); got != "alpha" {
		t.Fatalf("a.txt = %q", got)
	}
	fetched, err := b.Fetch(ctx)
	if err != nil || !fetched.UpToDate {
		t.Fatalf("fetch = %+v, %v", fetched, err)
	}

	serverWriteFile(t, aDir, "a.txt", "beta")
	if _, err := a.Commit(ctx, "second", CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if _, err := a.Push(ctx); err != nil {
		t.Fatalf("push: %v", err)
	}

	pulled, err = b.Pull(ctx, PullOptions{})
	if err != nil {
		t.Fatalf("pull: %v", err)
	}
	if pulled.UpToDate {
		t.Fatal("pull after remote commit reported up to date")
	}
	if got := serverReadFile(t, bDir, "a.txt"); got != "beta" {
		t.Fatalf("a.txt = %q", got)
	}
}

func TestServerModeRejectsDivergedBranches(t *testing.T) {
	srv, err := server.New("test", t.TempDir(), "", "")
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	ctx := context.Background()
	a, aDir := newServerWorktree(t, ts.URL, "demo", "")
	serverWriteFile(t, aDir, "a.txt", "alpha")
	if _, err := a.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if _, err := a.Push(ctx); err != nil {
		t.Fatalf("push: %v", err)
	}

	b, bDir := newServerWorktree(t, ts.URL, "demo", "")
	if _, err := b.Pull(ctx, PullOptions{}); err != nil {
		t.Fatalf("pull: %v", err)
	}

	// B commits without pulling A's next commit.
	serverWriteFile(t, bDir, "b.txt", "local")
	if _, err := b.Commit(ctx, "local work", CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	serverWriteFile(t, aDir, "a.txt", "bravo")
	if _, err := a.Commit(ctx, "remote work", CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if _, err := a.Push(ctx); err != nil {
		t.Fatalf("push: %v", err)
	}

	if _, err := b.Pull(ctx, PullOptions{}); err == nil ||
		!strings.Contains(err.Error(), "has commits the server does not") {
		t.Fatalf("pull error = %v", err)
	}
	if _, err := b.Push(ctx); err == nil ||
		!strings.Contains(err.Error(), "run tome pull first") {
		t.Fatalf("push error = %v", err)
	}
}

func TestServerModeGuards(t *testing.T) {
	srv, err := server.New("test", t.TempDir(), "", "")
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	r, _ := newServerWorktree(t, ts.URL, "demo", "")
	if _, err := r.GC(context.Background(), GCOptions{}); err == nil ||
		!strings.Contains(err.Error(), "gc runs on the server") {
		t.Fatalf("gc error = %v", err)
	}
	if _, err := r.Fetch(context.Background()); !errors.Is(err, ErrRemoteBranchMissing) {
		t.Fatalf("fetch error = %v", err)
	}
}

func TestLocalModeFetchAndPushRejected(t *testing.T) {
	r := newTestRepo(t)
	if _, err := r.Fetch(context.Background()); err == nil ||
		!strings.Contains(err.Error(), "requires server mode") {
		t.Fatalf("fetch error = %v", err)
	}
	if _, err := r.Push(context.Background()); err == nil ||
		!strings.Contains(err.Error(), "requires server mode") {
		t.Fatalf("push error = %v", err)
	}
}
