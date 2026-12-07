package repo

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/abrooka/tome/internal/chunker"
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

func TestCommitPartialPaths(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()
	writeFile(t, r, "a.txt", "alpha")
	writeFile(t, r, "b.txt", "beta")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	writeFile(t, r, "a.txt", "ALPHA")
	writeFile(t, r, "b.txt", "BETA")
	writeFile(t, r, "c.txt", "gamma")
	writeFile(t, r, "d.txt", "delta")

	second, err := r.Commit(ctx, "partial", CommitOptions{Paths: []string{"a.txt", "c.txt"}})
	if err != nil {
		t.Fatalf("Commit partial: %v", err)
	}

	head, err := r.commitEntries(ctx, second)
	if err != nil {
		t.Fatal(err)
	}
	if got := head["a.txt"].FileHash; got != hash.Bytes([]byte("ALPHA")) {
		t.Errorf("a.txt = %s, want the selected content", got)
	}
	if got := head["b.txt"].FileHash; got != hash.Bytes([]byte("beta")) {
		t.Errorf("b.txt = %s, want the HEAD version", got)
	}
	if got := head["c.txt"].FileHash; got != hash.Bytes([]byte("gamma")) {
		t.Errorf("c.txt = %s, want the selected new file", got)
	}
	if _, ok := head["d.txt"]; ok {
		t.Error("d.txt was committed even though it was not selected")
	}

	expectChanges(t, status(t, r), []Change{
		{Path: "b.txt", Kind: ChangeModified},
		{Path: "d.txt", Kind: ChangeAdded},
	})
}

func TestCommitPartialDeletesSelectedFile(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()
	writeFile(t, r, "a.txt", "alpha")
	writeFile(t, r, "b.txt", "beta")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(r.Worktree, "b.txt")); err != nil {
		t.Fatal(err)
	}

	if _, err := r.Commit(ctx, "drop b", CommitOptions{Paths: []string{"b.txt"}}); err != nil {
		t.Fatalf("Commit partial delete: %v", err)
	}
	expectChanges(t, status(t, r), nil)
}

func TestCommitPartialValidation(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()
	writeFile(t, r, "a.txt", "alpha")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	if _, err := r.Commit(ctx, "bad", CommitOptions{Paths: []string{"../escape"}}); err == nil {
		t.Fatal("commit with an invalid path succeeded")
	}

	// A stale selection (a new file added to the commit list and then deleted)
	// is ignored instead of failing the whole commit.
	writeFile(t, r, "gone.txt", "temporary")
	if err := os.Remove(filepath.Join(r.Worktree, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, r, "a.txt", "ALPHA")
	if _, err := r.Commit(ctx, "partial", CommitOptions{Paths: []string{"gone.txt", "a.txt"}}); err != nil {
		t.Fatalf("Commit partial with a stale path: %v", err)
	}
	expectChanges(t, status(t, r), nil)

	if _, err := r.Commit(ctx, "again", CommitOptions{Paths: []string{"a.txt"}}); !errors.Is(err, ErrNothingToCommit) {
		t.Fatalf("second partial commit error = %v, want ErrNothingToCommit", err)
	}
	if _, err := r.Commit(ctx, "stale", CommitOptions{Paths: []string{"gone.txt"}}); !errors.Is(err, ErrNothingToCommit) {
		t.Fatalf("stale-only partial commit error = %v, want ErrNothingToCommit", err)
	}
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

func TestCommitFastCDCChunks(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()
	r.Config.Chunk.Chunker = chunker.FastCDC
	r.Config.Chunk.Threshold = 16
	r.Config.Chunk.Size = 16

	content := make([]byte, 4096)
	x := uint64(7)
	for i := range content {
		x ^= x << 13
		x ^= x >> 7
		x ^= x << 17
		content[i] = byte(x)
	}
	writeFile(t, r, "big.bin", string(content))
	sum := hash.Bytes(content)

	if _, err := r.Commit(ctx, "fastcdc", CommitOptions{}); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	var layout string
	var chunkerName string
	var chunkSize, chunkCount int64
	err := r.repoDB.QueryRow(`
		SELECT layout, chunker, chunk_size, chunk_count FROM files WHERE file_hash = ?`, sum).
		Scan(&layout, &chunkerName, &chunkSize, &chunkCount)
	if err != nil {
		t.Fatal(err)
	}
	if layout != "chunked" || chunkerName != chunker.FastCDC || chunkSize != 16 || chunkCount < 2 {
		t.Fatalf("file row = %s %q %d %d", layout, chunkerName, chunkSize, chunkCount)
	}

	rows, err := r.repoDB.Query(`
		SELECT chunk_hash, chunk_size FROM file_chunks WHERE file_hash = ? ORDER BY seq`, sum)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	var rebuilt []byte
	for rows.Next() {
		var chunkHash string
		var size int64
		if err := rows.Scan(&chunkHash, &size); err != nil {
			t.Fatal(err)
		}
		data := readObject(t, r, chunkHash)
		if int64(len(data)) != size {
			t.Fatalf("chunk object size %d, want %d", len(data), size)
		}
		rebuilt = append(rebuilt, data...)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(rebuilt, content) {
		t.Error("rebuilt content differs from source")
	}

	report, err := r.Verify(ctx)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if len(report.Issues) != 0 {
		t.Fatalf("issues = %v", report.Issues)
	}
}

func TestCommitReportsProgress(t *testing.T) {
	r := newTestRepo(t)
	writeFile(t, r, "a.txt", "alpha")
	writeFile(t, r, "b.txt", "beta!")

	var updates []CommitProgress
	var scans []Progress
	r.CommitProgress = func(p CommitProgress) { updates = append(updates, p) }
	r.ScanProgress = func(p Progress) { scans = append(scans, p) }
	if _, err := r.Commit(context.Background(), "first", CommitOptions{}); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if len(scans) != 2 || scans[0].Files != 1 || scans[1].Files != 2 ||
		scans[1].Total != 2 || scans[1].Bytes != 10 {
		t.Errorf("scan updates = %+v, want two hashed files and 10 bytes", scans)
	}
	if len(updates) != 2 {
		t.Fatalf("updates = %+v, want one per file", updates)
	}
	last := updates[len(updates)-1]
	if updates[0].Files != 1 || last.Files != 2 || last.Total != 2 || last.Bytes != 10 {
		t.Errorf("updates = %+v, want two files and 10 staged bytes", updates)
	}
	seen := map[string]bool{updates[0].Path: true, last.Path: true}
	if !seen["a.txt"] || !seen["b.txt"] {
		t.Errorf("updates = %+v, want both paths", updates)
	}
}
