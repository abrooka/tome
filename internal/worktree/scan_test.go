package worktree

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/abrooka/tome/internal/ignore"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestScan(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "z.txt"), "z")
	write(t, filepath.Join(root, "a", "b", "c.bin"), "abc")
	write(t, filepath.Join(root, ".tome", "meta.db"), "ignored")
	write(t, filepath.Join(root, ".tome", "objects", "aa", "bb"), "ignored")
	write(t, filepath.Join(root, "sub", ".tome", "kept.txt"), "kept")

	files, err := Scan(root, nil)
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}

	want := []string{"a/b/c.bin", "sub/.tome/kept.txt", "z.txt"}
	if len(files) != len(want) {
		t.Fatalf("got %d files: %+v", len(files), files)
	}
	for i, path := range want {
		if files[i].Path != path {
			t.Errorf("file %d = %q, want %q", i, files[i].Path, path)
		}
	}

	if files[2].Size != 1 {
		t.Errorf("z.txt size = %d, want 1", files[2].Size)
	}
	if files[2].Mode != 0o644 {
		t.Errorf("z.txt mode = %o, want 644", files[2].Mode)
	}
	if files[2].MTimeNS == 0 {
		t.Error("z.txt mtime is zero")
	}
	if files[2].FileID == "" {
		t.Error("z.txt file id is empty")
	}
	if files[2].PathFold != "z.txt" {
		t.Errorf("z.txt fold = %q", files[2].PathFold)
	}
}

func TestScanNormalizesToNFC(t *testing.T) {
	root := t.TempDir()
	decomposed := "e\u0301.txt"
	write(t, filepath.Join(root, decomposed), "x")

	files, err := Scan(root, nil)
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if len(files) != 1 {
		t.Fatalf("got %d files", len(files))
	}
	if files[0].Path != "\u00e9.txt" {
		t.Errorf("path = %q, want NFC form", files[0].Path)
	}
}

func TestScanRejectsCaseCollisions(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "A.txt"), "a")
	write(t, filepath.Join(root, "a.txt"), "b")

	first, err := os.Stat(filepath.Join(root, "A.txt"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := os.Stat(filepath.Join(root, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if os.SameFile(first, second) {
		t.Skip("filesystem is case-insensitive")
	}

	if _, err := Scan(root, nil); err == nil {
		t.Fatal("expected a case collision error")
	}
}

func TestFoldPath(t *testing.T) {
	if FoldPath("A.TXT") != FoldPath("a.txt") {
		t.Error("case folding does not ignore case")
	}
	if FoldPath("e\u0301") != FoldPath("\u00e9") {
		t.Error("case folding does not normalize NFC")
	}
	if FoldPath("a/b.txt") == FoldPath("a/c.txt") {
		t.Error("distinct paths folded to the same value")
	}
}

func TestCheckWindowsPath(t *testing.T) {
	bad := []string{"CON", "dir/nul.txt", "aux", "com1", "lpt9", "a.", "a ", "a:b", "a<b", "a\u0001b"}
	for _, path := range bad {
		if err := checkWindowsPath(path); err == nil {
			t.Errorf("%q was accepted", path)
		}
	}

	good := []string{"console.txt", "com0", "a/b.txt", "legit name.txt"}
	for _, path := range good {
		if err := checkWindowsPath(path); err != nil {
			t.Errorf("%q was rejected: %v", path, err)
		}
	}
}

func TestScanRejectsSymlink(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "target.txt"), "x")
	if err := os.Symlink("target.txt", filepath.Join(root, "link.txt")); err != nil {
		t.Skipf("cannot create symlink: %v", err)
	}
	if _, err := Scan(root, nil); err == nil {
		t.Fatal("expected a symlink error")
	}
}

func TestScanHonorsIgnoreMatcher(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, ".tomeignore"), "*.tmp\nbuild/\n")
	write(t, filepath.Join(root, "keep.txt"), "k")
	write(t, filepath.Join(root, "scratch.tmp"), "s")
	write(t, filepath.Join(root, "build", "cache.bin"), "c")

	matcher, err := ignore.Load(filepath.Join(root, ".tomeignore"))
	if err != nil {
		t.Fatal(err)
	}
	files, err := Scan(root, matcher)
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}

	want := []string{".tomeignore", "keep.txt"}
	if len(files) != len(want) {
		t.Fatalf("got %d files: %+v", len(files), files)
	}
	for i, path := range want {
		if files[i].Path != path {
			t.Errorf("file %d = %q, want %q", i, files[i].Path, path)
		}
	}
}
