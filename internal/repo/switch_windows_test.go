//go:build windows

package repo

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestSwitchPreflightReportsLockedFiles(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r, "a.txt", "one")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := r.CreateBranch(ctx, "alt"); err != nil {
		t.Fatal(err)
	}
	if err := r.Switch(ctx, "alt", SwitchOptions{}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, r, "a.txt", "two")
	if _, err := r.Commit(ctx, "second", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	path, err := windows.UTF16PtrFromString(filepath.Join(r.Worktree, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(path, windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING,
		windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatalf("hold open: %v", err)
	}

	err = r.Switch(ctx, BranchMain, SwitchOptions{})
	_ = windows.CloseHandle(handle)
	if err == nil || !strings.Contains(err.Error(), "close these files before checkout: a.txt") {
		t.Fatalf("switch error = %v, want a locked-file report", err)
	}
	if got := readWorkFile(t, r, "a.txt"); got != "two" {
		t.Errorf("a.txt = %q, want two", got)
	}
	if r.Config.Branch != "alt" {
		t.Errorf("branch = %q, want alt", r.Config.Branch)
	}

	if err := r.Switch(ctx, BranchMain, SwitchOptions{}); err != nil {
		t.Fatalf("switch after closing the handle: %v", err)
	}
	if got := readWorkFile(t, r, "a.txt"); got != "one" {
		t.Errorf("a.txt = %q, want one", got)
	}
}
