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

func TestRunVerifyLocalJSON(t *testing.T) {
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
	if err := r.Show(ctx, "main", "a.txt", io.Discard); err != nil {
		t.Fatalf("show: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := runVerify(ctx, &out, io.Discard, work, true, false, true); err != nil {
		t.Fatalf("verify json: %v", err)
	}
	var report verifyJSON
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatalf("decode verify json: %v", err)
	}
	if report.Mode != "local" || report.Objects != 1 || report.Files != 0 ||
		report.Repairs != 0 || report.Issues == nil || len(report.Issues) != 0 {
		t.Errorf("verify json = %+v", report)
	}

	out.Reset()
	var progress bytes.Buffer
	if err := runVerify(ctx, &out, &progress, work, true, false, false); err != nil {
		t.Fatalf("verify text: %v", err)
	}
	if !strings.Contains(out.String(), "verified 1 cached objects, repaired 0, 0 issue(s)") {
		t.Errorf("verify output = %q", out.String())
	}
	if !strings.Contains(progress.String(), "verified 1 cached object\n") {
		t.Errorf("verify progress = %q", progress.String())
	}
}
