package cli

import (
	"bytes"
	"io"
	"os"
	"testing"

	"github.com/abrooka/tome/internal/repo"
)

func TestShowProgress(t *testing.T) {
	if showProgress(nil) {
		t.Error("nil writer should not show progress")
	}
	if !showProgress(io.Discard) {
		t.Error("a non-file writer should show progress")
	}
	f, err := os.CreateTemp(t.TempDir(), "progress")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if showProgress(f) {
		t.Error("a regular file should not show progress")
	}
	if newProgressReporter(f, "checkout") != nil {
		t.Error("a regular file should not get a reporter")
	}
}

func TestCommitReporter(t *testing.T) {
	var out bytes.Buffer
	report := newCommitReporter(&out)
	if report == nil {
		t.Fatal("buffer writer should get a reporter")
	}
	report(repo.CommitProgress{Path: "a.txt", Files: 1, Total: 2, Bytes: 5})
	report(repo.CommitProgress{Path: "b.txt", Files: 2, Total: 2, Bytes: 10})
	want := "commit a.txt: 1/2 files, 5 bytes staged\ncommit b.txt: 2/2 files, 10 bytes staged\n"
	if out.String() != want {
		t.Errorf("progress = %q, want %q", out.String(), want)
	}
}

func TestGCReporter(t *testing.T) {
	var out bytes.Buffer
	report := newGCReporter(&out)
	if report == nil {
		t.Fatal("buffer writer should get a reporter")
	}
	report(repo.GCProgress{Stage: "metadata", Commits: 2, Manifests: 1, Files: 3})
	report(repo.GCProgress{Stage: "objects", Objects: 1, Total: 2, Bytes: 10})
	report(repo.GCProgress{Stage: "objects", Objects: 2, Total: 2, Bytes: 30})
	report(repo.GCProgress{Stage: "cache", Objects: 1, Total: 1, Bytes: 5})
	want := "gc: pruned 2 commits, 1 manifests, 3 files\n" +
		"gc: deleted 1/2 objects, 10 bytes\n" +
		"gc: deleted 2/2 objects, 30 bytes\n" +
		"gc: evicted 1/1 cached objects, 5 bytes\n"
	if out.String() != want {
		t.Errorf("progress = %q, want %q", out.String(), want)
	}
}

func TestRebaseReporter(t *testing.T) {
	var out bytes.Buffer
	report := newRebaseReporter(&out)
	if report == nil {
		t.Fatal("buffer writer should get a reporter")
	}
	commit := "0123456789abcdef"
	report(repo.RebaseProgress{Commit: commit, Commits: 1, Total: 2})
	report(repo.RebaseProgress{Commit: commit, Commits: 2, Total: 2})
	want := "rebase 0123456: 1/2 commits replayed\n" +
		"rebase 0123456: 2/2 commits replayed\n"
	if out.String() != want {
		t.Errorf("progress = %q, want %q", out.String(), want)
	}
}

func TestStreamReporter(t *testing.T) {
	old := streamStep
	streamStep = 4
	defer func() { streamStep = old }()

	var out, progress bytes.Buffer
	w := newStreamReporter(&out, &progress, "show a.bin")
	if _, err := w.Write([]byte("abcdefghij")); err != nil {
		t.Fatal(err)
	}
	if out.String() != "abcdefghij" {
		t.Errorf("output = %q", out.String())
	}
	want := "show a.bin: 4 bytes streamed\nshow a.bin: 8 bytes streamed\n"
	if progress.String() != want {
		t.Errorf("progress = %q, want %q", progress.String(), want)
	}
}
