package repo

import (
	"bytes"
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/abrooka/tome/internal/server"
)

func TestShowReadsFromServer(t *testing.T) {
	srv, err := server.New("test", t.TempDir(), "", "")
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	ctx := context.Background()
	r, dir := newServerWorktree(t, ts.URL, "demo", "")
	serverWriteFile(t, dir, "asset.bin", "remote payload")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Push(ctx); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	if err := r.Show(ctx, "main", "asset.bin", &buf); err != nil {
		t.Fatalf("Show: %v", err)
	}
	if buf.String() != "remote payload" {
		t.Errorf("content = %q", buf.String())
	}
}

func TestShowStreamsFromBranchAndCommit(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r, "dir/a.txt", "hello")
	hash, err := r.Commit(ctx, "first", CommitOptions{})
	if err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	if err := r.Show(ctx, "main", "dir/a.txt", &buf); err != nil {
		t.Fatalf("Show from branch: %v", err)
	}
	if buf.String() != "hello" {
		t.Errorf("branch content = %q", buf.String())
	}

	buf.Reset()
	if err := r.Show(ctx, hash[:8], "dir/a.txt", &buf); err != nil {
		t.Fatalf("Show from prefix: %v", err)
	}
	if buf.String() != "hello" {
		t.Errorf("prefix content = %q", buf.String())
	}
}

func TestShowReassemblesChunkedFile(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()
	r.Config.Chunk.Threshold = 4
	r.Config.Chunk.Size = 4

	content := "0123456789"
	writeFile(t, r, "big.bin", content)
	if _, err := r.Commit(ctx, "chunked", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	if err := r.Show(ctx, "main", "big.bin", &buf); err != nil {
		t.Fatalf("Show: %v", err)
	}
	if buf.String() != content {
		t.Errorf("content = %q, want %q", buf.String(), content)
	}
}

func TestListFilesReturnsSortedPaths(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r, "dir/b.txt", "beta")
	writeFile(t, r, "a.txt", "alpha")
	hash, err := r.Commit(ctx, "first", CommitOptions{})
	if err != nil {
		t.Fatal(err)
	}

	for _, ref := range []string{"main", hash[:8]} {
		files, err := r.ListFiles(ctx, ref)
		if err != nil {
			t.Fatalf("ListFiles(%s): %v", ref, err)
		}
		if len(files) != 2 || files[0].Path != "a.txt" || files[1].Path != "dir/b.txt" {
			t.Fatalf("files = %+v", files)
		}
		if files[0].Size != 5 || files[1].Size != 4 {
			t.Errorf("sizes = %d, %d", files[0].Size, files[1].Size)
		}
	}
}

func TestShowFetchesMissingBranchFromServer(t *testing.T) {
	srv, err := server.New("test", t.TempDir(), "", "")
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	ctx := context.Background()
	source, dir := newServerWorktree(t, ts.URL, "demo", "")
	serverWriteFile(t, dir, "asset.bin", "remote payload")
	mainHash, err := source.Commit(ctx, "first", CommitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := source.Push(ctx); err != nil {
		t.Fatal(err)
	}
	if err := source.CreateBranch(ctx, "alt"); err != nil {
		t.Fatal(err)
	}
	if err := source.Switch(ctx, "alt", SwitchOptions{}); err != nil {
		t.Fatal(err)
	}
	serverWriteFile(t, dir, "alt.bin", "alt payload")
	if _, err := source.Commit(ctx, "alt commit", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := source.Push(ctx); err != nil {
		t.Fatal(err)
	}

	reader, _ := newServerWorktree(t, ts.URL, "demo", "")
	var buf bytes.Buffer
	if err := reader.Show(ctx, "main", "asset.bin", &buf); err != nil {
		t.Fatalf("Show main: %v", err)
	}
	if buf.String() != "remote payload" {
		t.Errorf("main content = %q", buf.String())
	}

	buf.Reset()
	if err := reader.Show(ctx, "alt", "alt.bin", &buf); err != nil {
		t.Fatalf("Show alt: %v", err)
	}
	if buf.String() != "alt payload" {
		t.Errorf("alt content = %q", buf.String())
	}

	altCommits, err := reader.LogAt(ctx, "alt", 0)
	if err != nil {
		t.Fatalf("LogAt alt: %v", err)
	}
	if len(altCommits) != 2 || altCommits[0].Message != "alt commit" {
		t.Errorf("alt log = %+v", altCommits)
	}

	buf.Reset()
	if err := reader.Show(ctx, mainHash[:8], "asset.bin", &buf); err != nil {
		t.Fatalf("Show prefix: %v", err)
	}
	if buf.String() != "remote payload" {
		t.Errorf("prefix content = %q", buf.String())
	}
}

func TestShowRejectsUnknownPathAndCommit(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r, "a.txt", "data")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	err := r.Show(ctx, "main", "missing.txt", &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), `"missing.txt" is not in commit`) {
		t.Errorf("missing path error = %v", err)
	}

	err = r.Show(ctx, "nosuchbranch", "a.txt", &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "unknown commit") {
		t.Errorf("unknown commit error = %v", err)
	}
}
