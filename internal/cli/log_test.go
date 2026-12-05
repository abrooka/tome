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
	"time"

	"github.com/abrooka/tome/internal/repo"
	"github.com/abrooka/tome/internal/server"
)

func TestRunLogAtCommit(t *testing.T) {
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
	r, err := repo.Open(work)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha"), 0o644); err != nil {
		t.Fatal(err)
	}
	first, err := r.Commit(ctx, "first", repo.CommitOptions{})
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("beta"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Commit(ctx, "second", repo.CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := runLog(ctx, &out, work, "", 1, false); err != nil {
		t.Fatalf("log: %v", err)
	}
	if !strings.Contains(out.String(), "second") || strings.Contains(out.String(), "first") {
		t.Errorf("limited log = %q", out.String())
	}

	out.Reset()
	if err := runLog(ctx, &out, work, "", 0, true); err != nil {
		t.Fatalf("log json: %v", err)
	}
	var history []logCommitJSON
	if err := json.Unmarshal(out.Bytes(), &history); err != nil {
		t.Fatalf("decode log json: %v", err)
	}
	if len(history) != 2 || history[0].Message != "second" || history[1].Message != "first" ||
		history[0].Hash == "" || history[0].Unpushed {
		t.Errorf("json history = %+v", history)
	}
	if _, err := time.Parse(time.RFC3339, history[0].Date); err != nil {
		t.Errorf("date %q: %v", history[0].Date, err)
	}

	out.Reset()
	if err := runLog(ctx, &out, work, first[:8], 0, false); err != nil {
		t.Fatalf("log at commit: %v", err)
	}
	if !strings.Contains(out.String(), "first") || strings.Contains(out.String(), "second") {
		t.Errorf("log at prefix = %q", out.String())
	}

	if err := runLog(ctx, io.Discard, work, "nosuchbranch", 0, false); err == nil ||
		!strings.Contains(err.Error(), "unknown commit") {
		t.Errorf("missing ref error = %v", err)
	}
}

func TestRunLogMarksUnpushedCommits(t *testing.T) {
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
	if _, err := r.Push(ctx); err != nil {
		t.Fatalf("push: %v", err)
	}
	if err := os.WriteFile(filepath.Join(src, "asset.bin"), []byte("payload2"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Commit(ctx, "second", repo.CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := runLog(ctx, &out, src, "", 0, false); err != nil {
		t.Fatalf("log: %v", err)
	}
	if got := strings.Count(out.String(), " (unpushed)"); got != 1 {
		t.Errorf("unpushed markers = %d in %q", got, out.String())
	}
	if !strings.Contains(out.String(), "    second") || !strings.Contains(out.String(), "    first") {
		t.Errorf("log output = %q", out.String())
	}

	out.Reset()
	if err := runLog(ctx, &out, src, "", 0, true); err != nil {
		t.Fatalf("log json: %v", err)
	}
	var history []logCommitJSON
	if err := json.Unmarshal(out.Bytes(), &history); err != nil {
		t.Fatalf("decode log json: %v", err)
	}
	if len(history) != 2 || !history[0].Unpushed || history[1].Unpushed {
		t.Errorf("json history = %+v", history)
	}
}
