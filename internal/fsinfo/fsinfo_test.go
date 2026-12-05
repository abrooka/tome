package fsinfo

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStatBasics(t *testing.T) {
	path := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(path, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	info, err := Stat(path)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if info.Size != 5 {
		t.Errorf("size %d, want 5", info.Size)
	}
	if info.MTimeNS == 0 {
		t.Error("mtime is zero")
	}
	if info.FileID == "" {
		t.Error("file id is empty")
	}
}

func TestStatDetectsEditWithRestoredMTime(t *testing.T) {
	path := filepath.Join(t.TempDir(), "note.txt")
	old := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)

	if err := os.WriteFile(path, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}

	before, err := Stat(path)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if !before.Reliable() {
		t.Skip("filesystem does not expose a change time")
	}

	time.Sleep(20 * time.Millisecond)
	if err := os.WriteFile(path, []byte("world"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}

	after, err := Stat(path)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}

	if before.Size != after.Size {
		t.Fatalf("test setup changed the size: %d -> %d", before.Size, after.Size)
	}
	if before.MTimeNS != after.MTimeNS {
		t.Fatalf("test setup did not restore mtime")
	}
	if before.CTimeNS == after.CTimeNS && before.FileID == after.FileID {
		t.Fatal("signature did not change after an edit with restored mtime")
	}
}
