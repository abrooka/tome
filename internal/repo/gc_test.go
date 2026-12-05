package repo

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/abrooka/tome/internal/db"
	"github.com/abrooka/tome/internal/hash"
	"github.com/abrooka/tome/internal/meta"
)

func TestGCPrunesUnreachable(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()
	r.Config.Chunk.Threshold = 4
	r.Config.Chunk.Size = 4

	writeFile(t, r, "keep.txt", "0123456789")
	if _, err := r.Commit(ctx, "keep", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	// Create a commit reachable only from a temporary ref, then drop the ref.
	orphan := "orphan"
	orphanSum := hash.Bytes([]byte(orphan))
	writeObject(t, r, orphanSum, orphan)

	manifest := meta.Manifest{
		Entries: []meta.Entry{{
			File: orphanSum, Mode: 0o644, Path: "orphan.txt", Size: int64(len(orphan)),
		}},
		Schema: meta.SchemaVersion,
	}
	_, manifestHash, err := manifest.Encode()
	if err != nil {
		t.Fatal(err)
	}
	commit := meta.Commit{
		Author:    meta.Author{Name: "Tester"},
		CreatedAt: time.Now().UTC(),
		Manifest:  manifestHash,
		Message:   "orphan",
		Schema:    meta.SchemaVersion,
	}
	_, commitHash, err := commit.Encode()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UnixNano()
	if err := db.WriteCommit(ctx, r.repoDB, db.CommitWrite{
		Hash:         commitHash,
		ManifestHash: manifestHash,
		AuthorName:   "Tester",
		Message:      "orphan",
		CreatedAtNS:  now,
		Entries: []db.ManifestEntry{{
			Path: "orphan.txt", PathFold: "orphan.txt", FileHash: orphanSum,
			Size: int64(len(orphan)), Mode: 0o644,
		}},
		Files:       []db.FileRecord{{Hash: orphanSum, Size: int64(len(orphan)), Layout: "whole"}},
		RefName:     "temp",
		UpdatedAtNS: now,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.repoDB.ExecContext(ctx, "DELETE FROM refs WHERE name = 'temp'"); err != nil {
		t.Fatal(err)
	}

	dry, err := r.GC(ctx, GCOptions{DryRun: true})
	if err != nil {
		t.Fatalf("GC dry-run: %v", err)
	}
	if !dry.DryRun || dry.Objects != 1 || dry.Commits != 1 || dry.Manifests != 1 || dry.Files != 1 {
		t.Fatalf("dry-run = %+v", dry)
	}
	if _, err := os.Stat(objectPath(r, orphanSum)); err != nil {
		t.Fatalf("dry-run removed object: %v", err)
	}
	if _, err := db.GetCommit(ctx, r.repoDB, commitHash); err != nil {
		t.Fatalf("dry-run pruned commit: %v", err)
	}

	result, err := r.GC(ctx, GCOptions{})
	if err != nil {
		t.Fatalf("GC: %v", err)
	}
	if result.DryRun || result.Objects != 1 || result.Commits != 1 || result.Manifests != 1 || result.Files != 1 {
		t.Fatalf("result = %+v", result)
	}
	if _, err := os.Stat(objectPath(r, orphanSum)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("orphan object still exists")
	}
	if _, err := db.GetCommit(ctx, r.repoDB, commitHash); !errors.Is(err, db.ErrNotFound) {
		t.Errorf("orphan commit still exists")
	}

	report, err := r.Verify(ctx)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if len(report.Issues) != 0 {
		t.Fatalf("issues after gc = %v", report.Issues)
	}
	if report.Files != 1 || report.Chunks != 3 {
		t.Errorf("report = %+v, want 1 chat file with 3 chunks", report)
	}
	out := t.TempDir()
	if _, err := r.Export(ctx, BranchMain, out, ExportOptions{}); err != nil {
		t.Fatalf("export after gc: %v", err)
	}
	if got := readDirFile(t, out, "keep.txt"); got != "0123456789" {
		t.Errorf("kept content = %q", got)
	}
	if _, err := db.GetRef(ctx, r.repoDB, BranchMain); err != nil {
		t.Errorf("main ref lost: %v", err)
	}
}

func objectPath(r *Repo, sum string) string {
	return filepath.Join(r.RemotePath(), "objects", sum[:2], sum)
}

func TestGCReportsProgress(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r, "orphan.txt", "orphan")
	if _, err := r.Commit(ctx, "orphan", CommitOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.repoDB.ExecContext(ctx, "DELETE FROM refs"); err != nil {
		t.Fatal(err)
	}

	var events []GCProgress
	r.GCProgress = func(p GCProgress) { events = append(events, p) }

	if _, err := r.GC(ctx, GCOptions{DryRun: true}); err != nil {
		t.Fatalf("GC dry-run: %v", err)
	}
	if len(events) != 0 {
		t.Fatalf("dry run reported %d progress events", len(events))
	}

	if _, err := r.GC(ctx, GCOptions{}); err != nil {
		t.Fatalf("GC: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("events = %+v, want one metadata and one object event", events)
	}
	if events[0].Stage != "metadata" || events[0].Commits != 1 ||
		events[0].Manifests != 1 || events[0].Files != 1 {
		t.Errorf("metadata event = %+v", events[0])
	}
	if events[1].Stage != "objects" || events[1].Objects != 1 || events[1].Total != 1 ||
		events[1].Bytes != int64(len("orphan")) {
		t.Errorf("object event = %+v", events[1])
	}
}

func TestGCGraceKeepsFreshObjects(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	fresh := "fresh"
	sum := hash.Bytes([]byte(fresh))
	writeObject(t, r, sum, fresh)

	result, err := r.GC(ctx, GCOptions{Grace: time.Hour})
	if err != nil {
		t.Fatalf("GC with grace: %v", err)
	}
	if result.Objects != 0 {
		t.Fatalf("result = %+v, want fresh object kept", result)
	}
	if _, err := os.Stat(objectPath(r, sum)); err != nil {
		t.Fatalf("fresh object removed: %v", err)
	}

	result, err = r.GC(ctx, GCOptions{})
	if err != nil {
		t.Fatalf("GC without grace: %v", err)
	}
	if result.Objects != 1 {
		t.Fatalf("result = %+v, want object removed", result)
	}
}
