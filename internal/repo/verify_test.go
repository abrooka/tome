package repo

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/abrooka/tome/internal/hash"
)

func TestVerifyCleanRepository(t *testing.T) {
	r := newTestRepo(t)
	r.Config.Chunk.Threshold = 4
	r.Config.Chunk.Size = 4

	writeFile(t, r, "a.txt", "alpha")
	writeFile(t, r, "big.bin", "0123456789")
	if _, err := r.Commit(context.Background(), "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	report, err := r.Verify(context.Background())
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if len(report.Issues) != 0 {
		t.Fatalf("issues = %v", report.Issues)
	}
	if report.Files != 2 {
		t.Errorf("files = %d, want 2", report.Files)
	}
	if report.Chunks != 5 {
		t.Errorf("chunks = %d, want 5", report.Chunks)
	}
}

func TestVerifyDetectsCorruptObject(t *testing.T) {
	r := newTestRepo(t)
	writeFile(t, r, "a.txt", "alpha")
	if _, err := r.Commit(context.Background(), "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	sum := hash.Bytes([]byte("alpha"))
	writeObject(t, r, sum, "XXXXX")

	report, err := r.Verify(context.Background())
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if len(report.Issues) == 0 {
		t.Fatal("expected an integrity issue")
	}
	if !hasIssue(report.Issues, sum, "hash mismatch") {
		t.Errorf("issues = %v, want hash mismatch for %s", report.Issues, sum)
	}
}

func TestVerifyDetectsMissingChunk(t *testing.T) {
	r := newTestRepo(t)
	r.Config.Chunk.Threshold = 4
	r.Config.Chunk.Size = 4

	writeFile(t, r, "big.bin", "0123456789")
	if _, err := r.Commit(context.Background(), "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	chunk := hash.Bytes([]byte("0123"))
	path := filepath.Join(r.RemotePath(), "objects", chunk[:2], chunk)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	report, err := r.Verify(context.Background())
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	whole := hash.Bytes([]byte("0123456789"))
	if !hasIssue(report.Issues, whole, "chunk 0") {
		t.Errorf("issues = %v, want a chunk 0 error for %s", report.Issues, whole)
	}
}

func TestVerifyLocalEmptyCache(t *testing.T) {
	r := newTestRepo(t)
	writeFile(t, r, "a.txt", "alpha")
	if _, err := r.Commit(context.Background(), "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	report, err := r.VerifyLocal(context.Background(), false)
	if err != nil {
		t.Fatalf("VerifyLocal: %v", err)
	}
	if report.Objects != 0 || len(report.Issues) != 0 {
		t.Fatalf("report = %+v, want an empty cache", report)
	}
}

func TestVerifyLocalRepairsCorruptCache(t *testing.T) {
	r := newTestRepo(t)
	writeFile(t, r, "a.txt", "alpha")
	if _, err := r.Commit(context.Background(), "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	sum := hash.Bytes([]byte("alpha"))
	rc, err := r.openObject(ctx, sum)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(io.Discard, rc); err != nil {
		t.Fatal(err)
	}
	if err := rc.Close(); err != nil {
		t.Fatal(err)
	}

	cachePath := r.cachePath(sum)
	if err := os.WriteFile(cachePath, []byte("bad"), 0o644); err != nil {
		t.Fatal(err)
	}

	report, err := r.VerifyLocal(ctx, false)
	if err != nil {
		t.Fatalf("VerifyLocal: %v", err)
	}
	if report.Objects != 1 {
		t.Errorf("objects = %d, want 1", report.Objects)
	}
	if !hasIssue(report.Issues, sum, "cached object hash") {
		t.Errorf("issues = %v, want a cached hash mismatch for %s", report.Issues, sum)
	}

	report, err = r.VerifyLocal(ctx, true)
	if err != nil {
		t.Fatalf("VerifyLocal repair: %v", err)
	}
	if report.Repairs != 1 || len(report.Issues) != 0 {
		t.Fatalf("report = %+v, want one repair and no issues", report)
	}
	content, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "alpha" {
		t.Errorf("repaired cache = %q, want %q", content, "alpha")
	}
}

func TestVerifyLocalReportsProgress(t *testing.T) {
	r := newTestRepo(t)
	writeFile(t, r, "a.txt", "alpha")
	writeFile(t, r, "b.txt", "beta")
	ctx := context.Background()
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.txt", "b.txt"} {
		if err := r.Show(ctx, BranchMain, name, io.Discard); err != nil {
			t.Fatal(err)
		}
	}

	var updates []VerifyProgress
	r.VerifyProgress = func(p VerifyProgress) { updates = append(updates, p) }
	if _, err := r.VerifyLocal(ctx, false); err != nil {
		t.Fatalf("VerifyLocal: %v", err)
	}
	if len(updates) != 2 || updates[0].Objects != 1 || updates[1].Objects != 2 {
		t.Fatalf("updates = %+v, want two objects counted in order", updates)
	}
	seen := map[string]bool{updates[0].Object: true, updates[1].Object: true}
	for _, data := range []string{"alpha", "beta"} {
		if !seen[hash.Bytes([]byte(data))] {
			t.Errorf("updates = %+v, want object %s", updates, hash.Bytes([]byte(data)))
		}
	}
}

func hasIssue(issues []VerifyIssue, object, problem string) bool {
	for _, issue := range issues {
		if issue.Object == object && strings.Contains(issue.Problem, problem) {
			return true
		}
	}
	return false
}

func writeObject(t *testing.T, r *Repo, sum, content string) {
	t.Helper()
	dir := filepath.Join(r.RemotePath(), "objects", sum[:2])
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, sum), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
