package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/abrooka/tome/internal/repo"
)

func TestListBranchesJSON(t *testing.T) {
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
	head, err := r.Commit(ctx, "first", repo.CommitOptions{})
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := r.CreateBranch(ctx, "alt"); err != nil {
		t.Fatalf("create branch: %v", err)
	}

	var out bytes.Buffer
	if err := listBranches(ctx, &out, r, true); err != nil {
		t.Fatalf("list json: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	var branches []branchJSON
	if err := json.Unmarshal(out.Bytes(), &branches); err != nil {
		t.Fatalf("decode branches json: %v", err)
	}
	if len(branches) != 2 || branches[0].Name != "alt" || branches[1].Name != "main" {
		t.Fatalf("branches = %+v", branches)
	}
	if branches[0].Current || !branches[1].Current || branches[1].Commit != head {
		t.Errorf("branches = %+v", branches)
	}
	for _, b := range branches {
		if _, err := time.Parse(time.RFC3339, b.UpdatedAt); err != nil {
			t.Errorf("branch %s updated_at %q: %v", b.Name, b.UpdatedAt, err)
		}
	}
}

func TestBranchDeleteDryRun(t *testing.T) {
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
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := repo.Open(work)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Commit(ctx, "first", repo.CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := r.CreateBranch(ctx, "alt"); err != nil {
		t.Fatal(err)
	}
	if err := r.Switch(ctx, "alt", repo.SwitchOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Commit(ctx, "second", repo.CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := r.Switch(ctx, "main", repo.SwitchOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	t.Chdir(work)
	var out bytes.Buffer
	cmd := newBranchCmd()
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"--delete", "alt", "--dry-run"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("delete dry-run: %v", err)
	}
	if !strings.Contains(out.String(),
		"branch alt has commits no other branch reaches; use --force to delete it") {
		t.Errorf("dry-run output = %q", out.String())
	}

	out.Reset()
	cmd = newBranchCmd()
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"--delete", "alt", "--dry-run", "--json"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("delete dry-run json: %v", err)
	}
	var plan branchDeleteJSON
	if err := json.Unmarshal(out.Bytes(), &plan); err != nil {
		t.Fatalf("decode delete json: %v (%q)", err, out.String())
	}
	if plan.Branch != "alt" || !plan.Blocked || len(plan.Commit) != 64 {
		t.Errorf("delete json = %+v", plan)
	}

	cmd = newBranchCmd()
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"--delete", "alt"})
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "use --force") {
		t.Errorf("delete error = %v", err)
	}

	out.Reset()
	cmd = newBranchCmd()
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"--delete", "alt", "--force"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("forced delete: %v", err)
	}
	if out.String() != "deleted branch alt\n" {
		t.Errorf("forced delete output = %q", out.String())
	}

	cmd = newBranchCmd()
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"safe"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("create branch: %v", err)
	}

	out.Reset()
	cmd = newBranchCmd()
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"--delete", "safe", "--dry-run", "--json"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("safe delete dry-run json: %v", err)
	}
	plan = branchDeleteJSON{}
	if err := json.Unmarshal(out.Bytes(), &plan); err != nil {
		t.Fatalf("decode delete json: %v (%q)", err, out.String())
	}
	if plan.Branch != "safe" || plan.Blocked || len(plan.Commit) != 64 {
		t.Errorf("safe delete json = %+v", plan)
	}

	cmd = newBranchCmd()
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"--delete", "safe", "--json"})
	if err := cmd.Execute(); err == nil ||
		!strings.Contains(err.Error(), "--json applies") {
		t.Errorf("json with real delete error = %v", err)
	}

	cmd = newBranchCmd()
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"--dry-run", "alt"})
	if err := cmd.Execute(); err == nil ||
		!strings.Contains(err.Error(), "--dry-run requires --delete") {
		t.Errorf("dry-run without delete error = %v", err)
	}
}

func TestCreateBranchAtCommit(t *testing.T) {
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
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := repo.Open(work)
	if err != nil {
		t.Fatal(err)
	}
	first, err := r.Commit(ctx, "first", repo.CommitOptions{})
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	second, err := r.Commit(ctx, "second", repo.CommitOptions{})
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	t.Chdir(work)
	var out bytes.Buffer
	cmd := newBranchCmd()
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"old", first})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("create branch at commit: %v", err)
	}
	if !strings.Contains(out.String(), "created branch old at "+first) {
		t.Errorf("output = %q", out.String())
	}

	r, err = repo.Open(work)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	refs, err := r.Branches(ctx)
	if err != nil {
		t.Fatal(err)
	}
	commits := make(map[string]string, len(refs))
	for _, ref := range refs {
		commits[ref.Name] = ref.CommitHash
	}
	if commits["old"] != first {
		t.Errorf("branch old = %q, want %q", commits["old"], first)
	}
	if commits["main"] != second {
		t.Errorf("branch main = %q, want %q", commits["main"], second)
	}

	cmd = newBranchCmd()
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"missing", strings.Repeat("0", 64)})
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Errorf("unknown commit error = %v", err)
	}
}
