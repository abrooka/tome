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

	"github.com/abrooka/tome/internal/db"
	"github.com/abrooka/tome/internal/repo"
	"github.com/abrooka/tome/internal/server"
)

func TestAutoResolver(t *testing.T) {
	cases := []struct {
		choice repo.ConflictChoice
		side   string
	}{
		{repo.KeepLocal, "local"},
		{repo.TakeRemote, "remote"},
	}
	for _, tc := range cases {
		var out bytes.Buffer
		got, err := autoResolver(tc.choice, tc.side, &out)(repo.Conflict{Path: "a.txt"})
		if err != nil {
			t.Fatalf("%s: %v", tc.side, err)
		}
		if got != tc.choice {
			t.Errorf("%s: choice = %d, want %d", tc.side, got, tc.choice)
		}
		want := "conflict: a.txt (kept " + tc.side + ")"
		if !strings.Contains(out.String(), want) {
			t.Errorf("%s: output = %q, want %q", tc.side, out.String(), want)
		}
	}
}

func TestRebaseRejectsConflictingPolicies(t *testing.T) {
	cmd := newRebaseCmd()
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"--ours", "--theirs"})
	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "none of the others can be") &&
		!strings.Contains(err.Error(), "mutually exclusive") {
		t.Fatalf("error = %v, want mutually exclusive flags", err)
	}
}

func TestPromptResolver(t *testing.T) {
	ours := &db.ManifestEntry{Path: "a.txt", FileHash: strings.Repeat("a", 64), Size: 3}
	theirs := &db.ManifestEntry{Path: "a.txt", FileHash: strings.Repeat("b", 64), Size: 4}
	conflict := repo.Conflict{Path: "a.txt", Ours: ours, Theirs: theirs}

	cases := map[string]repo.ConflictChoice{
		"l\n": repo.KeepLocal,
		"R\n": repo.TakeRemote,
		"b\n": repo.KeepBoth,
	}
	for input, want := range cases {
		var out bytes.Buffer
		got, err := promptResolver(strings.NewReader(input), &out)(conflict)
		if err != nil {
			t.Fatalf("%q: %v", input, err)
		}
		if got != want {
			t.Errorf("%q: choice = %d, want %d", input, got, want)
		}
		if !strings.Contains(out.String(), "a.txt") {
			t.Errorf("%q: prompt output = %q", input, out.String())
		}
	}

	var out bytes.Buffer
	_, err := promptResolver(strings.NewReader("x\na\n"), &out)(conflict)
	if err != repo.ErrRebaseAborted {
		t.Fatalf("abort error = %v", err)
	}
	if !strings.Contains(out.String(), "please answer") {
		t.Errorf("retry hint missing: %q", out.String())
	}
}

func TestRebaseDryRun(t *testing.T) {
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
	if err := os.WriteFile(filepath.Join(src, "base.txt"), []byte("base"), 0o644); err != nil {
		t.Fatal(err)
	}
	a, err := repo.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Commit(ctx, "base", repo.CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if _, err := a.Push(ctx); err != nil {
		t.Fatalf("push: %v", err)
	}

	dst := filepath.Join(root, "clone")
	if err := runClone(ctx, io.Discard, io.Discard, dst, ts.URL, "demo", "", ""); err != nil {
		t.Fatalf("clone: %v", err)
	}

	if err := os.WriteFile(filepath.Join(src, "remote.txt"), []byte("remote"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Commit(ctx, "remote", repo.CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if _, err := a.Push(ctx); err != nil {
		t.Fatalf("push: %v", err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dst, "local.txt"), []byte("local"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := repo.Open(dst)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Commit(ctx, "local", repo.CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dst, "dirty.txt"), []byte("dirty"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}

	t.Chdir(dst)
	var out bytes.Buffer
	cmd := newRebaseCmd()
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"--dry-run"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("rebase dry-run: %v", err)
	}
	if !strings.Contains(out.String(), "would replay 1 commit onto the server head, change 1 file") {
		t.Errorf("dry-run output = %q", out.String())
	}
	if !strings.Contains(out.String(), "1 file blocked by local changes; use --force:") ||
		!strings.Contains(out.String(), "  dirty.txt\n") {
		t.Errorf("blocked output = %q", out.String())
	}
	if _, err := os.Stat(filepath.Join(dst, "remote.txt")); !os.IsNotExist(err) {
		t.Errorf("dry run wrote remote.txt")
	}

	type rebaseJSON struct {
		UpToDate  bool     `json:"up_to_date"`
		Commits   int      `json:"commits"`
		Files     int      `json:"files"`
		Conflicts []string `json:"conflicts"`
		Blocked   []string `json:"blocked"`
	}
	out.Reset()
	cmd = newRebaseCmd()
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"--dry-run", "--json"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("rebase dry-run json: %v", err)
	}
	var plan rebaseJSON
	if err := json.Unmarshal(out.Bytes(), &plan); err != nil {
		t.Fatalf("decode: %v\n%s", err, out.String())
	}
	if plan.UpToDate || plan.Commits != 1 || plan.Files != 1 {
		t.Errorf("json plan = %+v", plan)
	}
	if plan.Conflicts == nil || plan.Blocked == nil {
		t.Errorf("json slices should be non-nil: %+v", plan)
	}
	if len(plan.Conflicts) != 0 || len(plan.Blocked) != 1 || plan.Blocked[0] != "dirty.txt" {
		t.Errorf("json plan = %+v", plan)
	}

	out.Reset()
	cmd = newRebaseCmd()
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"--dry-run", "--json", "--force"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("forced rebase dry-run json: %v", err)
	}
	if err := json.Unmarshal(out.Bytes(), &plan); err != nil {
		t.Fatalf("decode: %v\n%s", err, out.String())
	}
	if plan.Blocked == nil || len(plan.Blocked) != 0 {
		t.Errorf("forced json plan = %+v", plan)
	}

	cmd = newRebaseCmd()
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"--json"})
	if err := cmd.Execute(); err == nil ||
		!strings.Contains(err.Error(), "--json applies to --dry-run") {
		t.Errorf("json without dry-run error = %v", err)
	}
}
