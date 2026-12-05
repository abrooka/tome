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

func TestRunStatusReportsUpstream(t *testing.T) {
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
		mode: "server", endpoint: ts.URL, repo: "demo", token: "",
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
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := runStatus(ctx, &out, src, false, false); err != nil {
		t.Fatalf("status: %v", err)
	}
	if !strings.Contains(out.String(), "nothing to commit, working tree clean") ||
		!strings.Contains(out.String(), "up to date with upstream main") {
		t.Errorf("clean status = %q", out.String())
	}

	out.Reset()
	if err := runStatus(ctx, &out, src, false, true); err != nil {
		t.Fatalf("status json: %v", err)
	}
	var clean statusJSON
	if err := json.Unmarshal(out.Bytes(), &clean); err != nil {
		t.Fatalf("decode status json: %v", err)
	}
	if clean.Branch != "main" || len(clean.Changes) != 0 || clean.Upstream == nil ||
		*clean.Upstream != (statusUpstreamJSON{Branch: "main"}) {
		t.Errorf("clean json = %+v", clean)
	}

	if err := os.WriteFile(filepath.Join(src, "asset.bin"), []byte("payload2"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err = repo.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Commit(ctx, "second", repo.CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	if err := runStatus(ctx, &out, src, false, false); err != nil {
		t.Fatalf("status: %v", err)
	}
	if !strings.Contains(out.String(), "ahead of upstream main by 1") {
		t.Errorf("ahead status = %q", out.String())
	}

	out.Reset()
	if err := runStatus(ctx, &out, src, false, true); err != nil {
		t.Fatalf("status json: %v", err)
	}
	var ahead statusJSON
	if err := json.Unmarshal(out.Bytes(), &ahead); err != nil {
		t.Fatalf("decode status json: %v", err)
	}
	if ahead.Changes == nil || len(ahead.Changes) != 0 || ahead.Upstream == nil ||
		ahead.Upstream.Ahead != 1 || ahead.Upstream.Behind != 0 {
		t.Errorf("ahead json = %+v", ahead)
	}

	if err := os.WriteFile(filepath.Join(src, "asset.bin"), []byte("payload3"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := runStatus(ctx, &out, src, false, true); err != nil {
		t.Fatalf("dirty status json: %v", err)
	}
	var dirty statusJSON
	if err := json.Unmarshal(out.Bytes(), &dirty); err != nil {
		t.Fatalf("decode dirty status json: %v", err)
	}
	if len(dirty.Changes) != 1 || dirty.Changes[0] != (statusChangeJSON{Path: "asset.bin", Kind: "modified"}) {
		t.Errorf("dirty json = %+v", dirty)
	}
}
