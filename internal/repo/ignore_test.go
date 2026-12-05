package repo

import (
	"context"
	"testing"

	"github.com/abrooka/tome/internal/db"
)

func TestIgnoreExcludesFiles(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r, ".tomeignore", "*.tmp\nbuild/\n")
	writeFile(t, r, "a.txt", "alpha")
	writeFile(t, r, "scratch.tmp", "scratch")
	writeFile(t, r, "build/cache.bin", "cache")

	expectChanges(t, status(t, r), []Change{
		{Path: ".tomeignore", Kind: ChangeAdded},
		{Path: "a.txt", Kind: ChangeAdded},
	})

	if _, err := r.Commit(ctx, "tracked", CommitOptions{}); err != nil {
		t.Fatal(err)
	}

	ref, err := db.GetRef(ctx, r.repoDB, BranchMain)
	if err != nil {
		t.Fatal(err)
	}
	commit, err := db.GetCommit(ctx, r.repoDB, ref.CommitHash)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := db.ListManifestEntries(ctx, r.repoDB, commit.ManifestHash)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[0].Path != ".tomeignore" || entries[1].Path != "a.txt" {
		t.Fatalf("manifest entries = %+v", entries)
	}

	// An ignored path that was already tracked becomes invisible.
	writeFile(t, r, ".tomeignore", "*.tmp\nbuild/\na.txt\n")
	expectChanges(t, status(t, r), []Change{
		{Path: ".tomeignore", Kind: ChangeModified},
		{Path: "a.txt", Kind: ChangeDeleted},
	})
}
