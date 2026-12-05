package repo

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/abrooka/tome/internal/db"
	"github.com/abrooka/tome/internal/hash"
)

func readObject(t *testing.T, r *Repo, sum string) []byte {
	t.Helper()
	path := filepath.Join(r.RemotePath(), filepath.FromSlash(objectKey(sum)))
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read object %s: %v", sum, err)
	}
	return data
}

func TestCommitLifecycle(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()
	writeFile(t, r, "a.txt", "alpha")
	writeFile(t, r, "art/b.bin", "beta")

	first, err := r.Commit(ctx, "first", CommitOptions{})
	if err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if len(first) != 64 {
		t.Errorf("commit hash %q is not sha256", first)
	}
	expectChanges(t, status(t, r), nil)

	ref, err := db.GetRef(ctx, r.repoDB, BranchMain)
	if err != nil {
		t.Fatal(err)
	}
	if ref.CommitHash != first || ref.Rev != 1 {
		t.Errorf("ref = %+v, want head %s at rev 1", ref, first)
	}

	sum := hash.Bytes([]byte("alpha"))
	if got := readObject(t, r, sum); string(got) != "alpha" {
		t.Errorf("stored object = %q", got)
	}

	if _, err := r.Commit(ctx, "again", CommitOptions{}); !errors.Is(err, ErrNothingToCommit) {
		t.Fatalf("second commit error = %v, want ErrNothingToCommit", err)
	}
	if _, err := r.Commit(ctx, "   ", CommitOptions{}); !errors.Is(err, ErrEmptyMessage) {
		t.Fatalf("empty message error = %v, want ErrEmptyMessage", err)
	}

	writeFile(t, r, "a.txt", "ALPHA")
	second, err := r.Commit(ctx, "second", CommitOptions{})
	if err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if second == first {
		t.Fatal("second commit reused the first hash")
	}

	record, err := db.GetCommit(ctx, r.repoDB, second)
	if err != nil {
		t.Fatal(err)
	}
	if record.ParentHash != first {
		t.Errorf("parent = %s, want %s", record.ParentHash, first)
	}
	expectChanges(t, status(t, r), nil)
}

func TestCommitIgnoresMTimeOnlyChanges(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()
	writeFile(t, r, "a.txt", "alpha")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(r.Worktree, "a.txt")
	changed := time.Date(2021, 6, 7, 8, 9, 10, 0, time.UTC)
	if err := os.Chtimes(path, changed, changed); err != nil {
		t.Fatal(err)
	}

	if _, err := r.Commit(ctx, "touch", CommitOptions{}); !errors.Is(err, ErrNothingToCommit) {
		t.Fatalf("commit error = %v, want ErrNothingToCommit", err)
	}
}

func TestCommitChunksLargeFiles(t *testing.T) {
	r := newTestRepo(t)
	r.Config.Chunk.Threshold = 4
	r.Config.Chunk.Size = 4

	content := "0123456789"
	writeFile(t, r, "big.bin", content)
	sum := hash.Bytes([]byte(content))

	if _, err := r.Commit(context.Background(), "chunked", CommitOptions{}); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	var layout string
	var chunkerName sql.NullString
	var chunkSize sql.NullInt64
	var chunkCount int
	err := r.repoDB.QueryRow(`
		SELECT layout, chunker, chunk_size, chunk_count FROM files WHERE file_hash = ?`, sum).
		Scan(&layout, &chunkerName, &chunkSize, &chunkCount)
	if err != nil {
		t.Fatal(err)
	}
	if layout != "chunked" || chunkerName.String != "fixed" || chunkSize.Int64 != 4 || chunkCount != 3 {
		t.Fatalf("file row = %s %q %d %d", layout, chunkerName.String, chunkSize.Int64, chunkCount)
	}

	rows, err := r.repoDB.Query(`
		SELECT chunk_hash, chunk_size FROM file_chunks WHERE file_hash = ? ORDER BY seq`, sum)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	var rebuilt []byte
	var seq int
	for rows.Next() {
		var chunkHash string
		var size int64
		if err := rows.Scan(&chunkHash, &size); err != nil {
			t.Fatal(err)
		}
		want := hash.Bytes([]byte(content[seq*4 : min(seq*4+4, len(content))]))
		if chunkHash != want {
			t.Errorf("chunk %d hash = %s, want %s", seq, chunkHash, want)
		}
		rebuilt = append(rebuilt, readObject(t, r, chunkHash)...)
		seq++
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if string(rebuilt) != content {
		t.Errorf("rebuilt content = %q, want %q", rebuilt, content)
	}

	// The manifest must still reference the whole-file hash.
	changes := status(t, r)
	expectChanges(t, changes, nil)
}
