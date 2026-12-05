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

func TestRunSwitchDryRun(t *testing.T) {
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
	if err := os.WriteFile(filepath.Join(work, "asset.bin"), []byte("v1"), 0o644); err != nil {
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
		t.Fatalf("create branch: %v", err)
	}
	if err := r.Switch(ctx, "alt", repo.SwitchOptions{}); err != nil {
		t.Fatalf("switch: %v", err)
	}
	if err := os.WriteFile(filepath.Join(work, "asset.bin"), []byte("v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Commit(ctx, "second", repo.CommitOptions{}); err != nil {
		t.Fatalf("commit alt: %v", err)
	}
	if err := r.Switch(ctx, "main", repo.SwitchOptions{}); err != nil {
		t.Fatalf("switch main: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := runSwitch(ctx, &out, io.Discard, work, "alt", false, true, false); err != nil {
		t.Fatalf("switch dry-run: %v", err)
	}
	if !strings.Contains(out.String(), "would switch to branch alt, change 1 file; checkout at ") {
		t.Errorf("dry-run output = %q", out.String())
	}
	data, err := os.ReadFile(filepath.Join(work, "asset.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "v1" {
		t.Errorf("asset.bin = %q after a dry run, want v1", data)
	}

	if err := os.WriteFile(filepath.Join(work, "asset.bin"), []byte("local"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := runSwitch(ctx, &out, io.Discard, work, "alt", false, true, false); err != nil {
		t.Fatalf("switch dry-run with local changes: %v", err)
	}
	if !strings.Contains(out.String(), "would be blocked by 1 local change:\n  asset.bin\n") {
		t.Errorf("blocked dry-run output = %q", out.String())
	}

	out.Reset()
	if err := runSwitch(ctx, &out, io.Discard, work, "alt", false, true, true); err != nil {
		t.Fatalf("switch dry-run --json: %v", err)
	}
	var plan struct {
		AlreadyOn bool     `json:"already_on"`
		Branch    string   `json:"branch"`
		Files     int      `json:"files"`
		Conflicts []string `json:"conflicts"`
		Locked    []string `json:"locked"`
		Commit    string   `json:"commit"`
	}
	if err := json.NewDecoder(&out).Decode(&plan); err != nil {
		t.Fatalf("decode switch JSON: %v", err)
	}
	if plan.Conflicts == nil || plan.Locked == nil {
		t.Errorf("json lists should be non-nil: %+v", plan)
	}
	if plan.AlreadyOn || plan.Branch != "alt" || plan.Files != 1 || len(plan.Commit) != 64 ||
		len(plan.Conflicts) != 1 || plan.Conflicts[0] != "asset.bin" {
		t.Errorf("JSON plan = %+v", plan)
	}

	if err := os.WriteFile(filepath.Join(work, "asset.bin"), []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	var progress bytes.Buffer
	if err := runSwitch(ctx, &out, &progress, work, "alt", false, false, false); err != nil {
		t.Fatalf("switch: %v", err)
	}
	if strings.TrimSpace(out.String()) != "switched to branch alt" {
		t.Errorf("switch output = %q", out.String())
	}
	if !strings.Contains(progress.String(), "checkout asset.bin: 1/1 files, 2 bytes written") {
		t.Errorf("switch progress = %q", progress.String())
	}
	data, err = os.ReadFile(filepath.Join(work, "asset.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "v2" {
		t.Errorf("asset.bin = %q, want v2", data)
	}

	out.Reset()
	if err := runSwitch(ctx, &out, io.Discard, work, "alt", false, true, false); err != nil {
		t.Fatalf("switch dry-run on the current branch: %v", err)
	}
	if strings.TrimSpace(out.String()) != "already on branch alt" {
		t.Errorf("current-branch dry-run = %q", out.String())
	}

	out.Reset()
	if err := runSwitch(ctx, &out, io.Discard, work, "alt", false, true, true); err != nil {
		t.Fatalf("switch dry-run --json on the current branch: %v", err)
	}
	var same struct {
		AlreadyOn bool     `json:"already_on"`
		Branch    string   `json:"branch"`
		Conflicts []string `json:"conflicts"`
	}
	if err := json.NewDecoder(&out).Decode(&same); err != nil {
		t.Fatalf("decode switch JSON: %v", err)
	}
	if !same.AlreadyOn || same.Branch != "alt" || same.Conflicts == nil || len(same.Conflicts) != 0 {
		t.Errorf("current-branch JSON = %+v", same)
	}

	if err := runSwitch(ctx, &out, io.Discard, work, "alt", false, false, true); err == nil ||
		!strings.Contains(err.Error(), "--json applies to --dry-run") {
		t.Errorf("switch --json error = %v", err)
	}
}
