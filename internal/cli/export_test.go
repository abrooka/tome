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

	"github.com/abrooka/tome/internal/repo"
)

func TestExportDryRun(t *testing.T) {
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

	out := filepath.Join(root, "out")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "extra.txt"), []byte("extra"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Chdir(work)
	run := func(args ...string) string {
		t.Helper()
		var buf bytes.Buffer
		cmd := newExportCmd()
		cmd.SetOut(&buf)
		cmd.SetErr(io.Discard)
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			t.Fatalf("export %v: %v", args, err)
		}
		return buf.String()
	}

	got := run("--dry-run", "main", out)
	if !strings.Contains(got, "would write 1 file to "+out+" from ") {
		t.Errorf("dry-run output = %q", got)
	}
	if !strings.Contains(got, "export directory is not empty") {
		t.Errorf("blocked warning missing: %q", got)
	}
	if _, err := os.Stat(filepath.Join(out, "a.txt")); !os.IsNotExist(err) {
		t.Errorf("dry run wrote a.txt")
	}

	got = run("--dry-run", "--force", "main", out)
	if strings.Contains(got, "export directory is not empty") {
		t.Errorf("forced dry-run still blocked: %q", got)
	}

	got = run("--dry-run", "--clean", "main", out)
	if !strings.Contains(got, "1 extra file would be removed by --clean") {
		t.Errorf("clean dry-run output = %q", got)
	}
	if _, err := os.Stat(filepath.Join(out, "extra.txt")); err != nil {
		t.Errorf("clean dry run removed extra.txt: %v", err)
	}

	type exportJSON struct {
		Commit    string `json:"commit"`
		Files     int    `json:"files"`
		Unchanged int    `json:"unchanged"`
		Removed   int    `json:"removed"`
		Blocked   bool   `json:"blocked"`
	}
	got = run("--dry-run", "--json", "main", out)
	var plan exportJSON
	if err := json.Unmarshal([]byte(got), &plan); err != nil {
		t.Fatalf("decode: %v\n%s", err, got)
	}
	if len(plan.Commit) != 64 || plan.Files != 1 || plan.Unchanged != 0 ||
		plan.Removed != 0 || !plan.Blocked {
		t.Errorf("json plan = %+v", plan)
	}

	got = run("--dry-run", "--json", "--clean", "main", out)
	if err := json.Unmarshal([]byte(got), &plan); err != nil {
		t.Fatalf("decode: %v\n%s", err, got)
	}
	if plan.Removed != 1 || plan.Blocked {
		t.Errorf("clean json plan = %+v", plan)
	}

	target := filepath.Join(root, "mirror")
	var progress bytes.Buffer
	cmd := newExportCmd()
	cmd.SetOut(io.Discard)
	cmd.SetErr(&progress)
	cmd.SetArgs([]string{"main", target})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("export: %v", err)
	}
	if !strings.Contains(progress.String(), "export a.txt: 1/1 files, 5 bytes written") {
		t.Errorf("export progress = %q", progress.String())
	}

	cmd = newExportCmd()
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"--json", "main", out})
	if err := cmd.Execute(); err == nil ||
		!strings.Contains(err.Error(), "--json applies to --dry-run") {
		t.Errorf("json without dry-run error = %v", err)
	}
}
