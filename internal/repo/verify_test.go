package repo

import (
	"context"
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
