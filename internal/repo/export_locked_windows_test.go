//go:build windows

package repo

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestExportRefusesLockedTarget(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()
	writeFile(t, r, "a.txt", "alpha")
	writeFile(t, r, "b.txt", "beta")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(t.TempDir(), "out")
	if _, err := r.Export(ctx, BranchMain, out, ExportOptions{}); err != nil {
		t.Fatalf("Export: %v", err)
	}
	if err := os.WriteFile(filepath.Join(out, "b.txt"), []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}

	p, err := windows.UTF16PtrFromString(filepath.Join(out, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(p, windows.GENERIC_READ,
		windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = windows.CloseHandle(handle) }()

	if _, err := r.Export(ctx, BranchMain, out, ExportOptions{Force: true}); err == nil ||
		!strings.Contains(err.Error(), "close a.txt before exporting it") {
		t.Errorf("export error = %v", err)
	}
	if got := readDirFile(t, out, "b.txt"); got != "stale" {
		t.Errorf("export wrote b.txt before checking every target: %q", got)
	}

	if _, err := r.ExportDryRun(ctx, BranchMain, out, ExportOptions{Force: true}); err == nil ||
		!strings.Contains(err.Error(), "close a.txt before exporting it") {
		t.Errorf("dry-run error = %v", err)
	}
}
