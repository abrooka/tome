package repo

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/abrooka/tome/internal/server"
)

func TestUpstreamStatusTracksAheadAndBehind(t *testing.T) {
	srv, err := server.New("test", t.TempDir(), "", "")
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	ctx := context.Background()
	source, dir := newServerWorktree(t, ts.URL, "demo", "")
	serverWriteFile(t, dir, "a.txt", "one")
	if _, err := source.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := source.Push(ctx); err != nil {
		t.Fatal(err)
	}

	status, ok, err := source.UpstreamStatus(ctx)
	if err != nil {
		t.Fatalf("UpstreamStatus: %v", err)
	}
	if !ok || status.Ahead != 0 || status.Behind != 0 {
		t.Fatalf("fresh push status = %+v, ok = %v", status, ok)
	}

	writer, writerDir := newServerWorktree(t, ts.URL, "demo", "")
	if _, err := writer.Pull(ctx, PullOptions{}); err != nil {
		t.Fatalf("writer pull: %v", err)
	}
	serverWriteFile(t, writerDir, "b.txt", "two")
	if _, err := writer.Commit(ctx, "second", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Push(ctx); err != nil {
		t.Fatal(err)
	}

	if _, err := source.Fetch(ctx); err != nil {
		t.Fatalf("source fetch: %v", err)
	}
	status, ok, err = source.UpstreamStatus(ctx)
	if err != nil || !ok {
		t.Fatalf("UpstreamStatus: %v, ok = %v", err, ok)
	}
	if status.Ahead != 0 || status.Behind != 1 {
		t.Errorf("behind status = %+v", status)
	}

	if _, err := source.Pull(ctx, PullOptions{}); err != nil {
		t.Fatalf("source pull: %v", err)
	}
	serverWriteFile(t, dir, "c.txt", "three")
	if _, err := source.Commit(ctx, "third", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := source.Fetch(ctx); err != nil {
		t.Fatalf("source fetch: %v", err)
	}
	status, _, err = source.UpstreamStatus(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if status.Ahead != 1 || status.Behind != 0 {
		t.Errorf("ahead status = %+v", status)
	}

	serverWriteFile(t, writerDir, "d.txt", "four")
	if _, err := writer.Commit(ctx, "fourth", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Push(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := source.Fetch(ctx); err != nil {
		t.Fatalf("source fetch: %v", err)
	}
	status, _, err = source.UpstreamStatus(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if status.Ahead != 1 || status.Behind != 1 {
		t.Errorf("diverged status = %+v", status)
	}
}

func TestUpstreamStatusLocalMode(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r, "a.txt", "one")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := r.UpstreamStatus(ctx); ok || err != nil {
		t.Errorf("local mode status ok = %v, err = %v", ok, err)
	}
}

func TestUnpushedCommits(t *testing.T) {
	srv, err := server.New("test", t.TempDir(), "", "")
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	ctx := context.Background()
	source, dir := newServerWorktree(t, ts.URL, "demo", "")
	serverWriteFile(t, dir, "a.txt", "one")
	if _, err := source.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := source.Push(ctx); err != nil {
		t.Fatal(err)
	}

	unpushed, err := source.UnpushedCommits(ctx, "main")
	if err != nil {
		t.Fatalf("UnpushedCommits: %v", err)
	}
	if len(unpushed) != 0 {
		t.Errorf("unpushed after push = %v", unpushed)
	}

	serverWriteFile(t, dir, "b.txt", "two")
	second, err := source.Commit(ctx, "second", CommitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	unpushed, err = source.UnpushedCommits(ctx, "main")
	if err != nil {
		t.Fatal(err)
	}
	if len(unpushed) != 1 || !unpushed[second] {
		t.Errorf("unpushed = %v, want only %s", unpushed, second)
	}

	if _, err := source.Push(ctx); err != nil {
		t.Fatal(err)
	}
	unpushed, err = source.UnpushedCommits(ctx, "main")
	if err != nil {
		t.Fatal(err)
	}
	if len(unpushed) != 0 {
		t.Errorf("unpushed after second push = %v", unpushed)
	}

	if err := source.CreateBranch(ctx, "alt"); err != nil {
		t.Fatal(err)
	}
	unpushed, err = source.UnpushedCommits(ctx, "alt")
	if err != nil {
		t.Fatal(err)
	}
	if len(unpushed) != 0 {
		t.Errorf("branch without upstream = %v", unpushed)
	}
}
