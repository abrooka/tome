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

type restoreJSON struct {
	Commit    string   `json:"commit"`
	Files     []string `json:"files"`
	Unchanged []string `json:"unchanged"`
	Blocked   []string `json:"blocked"`
}

func TestRunRestore(t *testing.T) {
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
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Commit(ctx, "first", repo.CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("local"), 0o644); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := runRestore(ctx, &out, io.Discard, work, "main:a.txt", false, true, false); err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if !strings.Contains(out.String(), "would restore 0 files from ") ||
		!strings.Contains(out.String(), "1 file blocked by local changes") ||
		!strings.Contains(out.String(), "  a.txt\n") {
		t.Errorf("dry run output = %q", out.String())
	}
	data, err := os.ReadFile(filepath.Join(work, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "local" {
		t.Errorf("dry run wrote %q", data)
	}

	out.Reset()
	if err := runRestore(ctx, &out, io.Discard, work, "main:a.txt", false, true, true); err != nil {
		t.Fatalf("dry run json: %v", err)
	}
	var blocked restoreJSON
	if err := json.Unmarshal(out.Bytes(), &blocked); err != nil {
		t.Fatalf("decode: %v\n%s", err, out.String())
	}
	if len(blocked.Commit) != 64 {
		t.Errorf("commit = %q", blocked.Commit)
	}
	if blocked.Files == nil || blocked.Unchanged == nil || blocked.Blocked == nil {
		t.Errorf("slices should be non-nil: %+v", blocked)
	}
	if len(blocked.Files) != 0 || len(blocked.Unchanged) != 0 ||
		len(blocked.Blocked) != 1 || blocked.Blocked[0] != "a.txt" {
		t.Errorf("json plan = %+v", blocked)
	}

	if err := runRestore(ctx, io.Discard, io.Discard, work, "main:a.txt", false, false, false); err == nil ||
		!strings.Contains(err.Error(), "local changes") {
		t.Errorf("restore without force error = %v", err)
	}

	out.Reset()
	if err := runRestore(ctx, &out, io.Discard, work, "main:a.txt", true, true, false); err != nil {
		t.Fatalf("forced dry run: %v", err)
	}
	if !strings.Contains(out.String(), "would restore 1 file from ") ||
		!strings.Contains(out.String(), "  a.txt\n") ||
		strings.Contains(out.String(), "blocked") {
		t.Errorf("forced dry run output = %q", out.String())
	}
	data, err = os.ReadFile(filepath.Join(work, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "local" {
		t.Errorf("forced dry run wrote %q", data)
	}

	out.Reset()
	if err := runRestore(ctx, &out, io.Discard, work, "main:a.txt", true, true, true); err != nil {
		t.Fatalf("forced dry run json: %v", err)
	}
	var forced restoreJSON
	if err := json.Unmarshal(out.Bytes(), &forced); err != nil {
		t.Fatalf("decode: %v\n%s", err, out.String())
	}
	if len(forced.Files) != 1 || forced.Files[0] != "a.txt" ||
		len(forced.Blocked) != 0 || len(forced.Unchanged) != 0 {
		t.Errorf("forced json plan = %+v", forced)
	}

	out.Reset()
	var progress bytes.Buffer
	if err := runRestore(ctx, &out, &progress, work, "main:a.txt", true, false, false); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if out.String() != "restored a.txt\n" {
		t.Errorf("output = %q", out.String())
	}
	if !strings.Contains(progress.String(), "restore a.txt: 1/1 files, 3 bytes written") {
		t.Errorf("restore progress = %q", progress.String())
	}
	data, err = os.ReadFile(filepath.Join(work, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "one" {
		t.Errorf("content = %q", data)
	}

	if err := runRestore(ctx, io.Discard, io.Discard, work, "no-colon", true, false, false); err == nil ||
		!strings.Contains(err.Error(), "expected <commit>:<path>") {
		t.Errorf("bad spec error = %v", err)
	}
	if err := runRestore(ctx, io.Discard, io.Discard, work, "main:a.txt", false, false, true); err == nil ||
		!strings.Contains(err.Error(), "--json applies to --dry-run") {
		t.Errorf("json without dry-run error = %v", err)
	}
}
