package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/abrooka/tome/internal/storage"
	"github.com/abrooka/tome/internal/storage/folder"
)

func TestStoreFactorySeparatesObjectsFromMetadata(t *testing.T) {
	metaRoot := t.TempDir()
	objectRoot := t.TempDir()

	rs := newRepos(metaRoot)
	defer func() { _ = rs.close() }()
	rs.newStore = func(repoID, _ string) (storage.Store, error) {
		return folder.New(filepath.Join(objectRoot, repoID))
	}

	ctx := context.Background()
	h, err := rs.get(ctx, "demo")
	if err != nil {
		t.Fatalf("open repo: %v", err)
	}

	if err := h.store.Put(ctx, "objects/aa/x", strings.NewReader("payload"), 7); err != nil {
		t.Fatalf("put object: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(objectRoot, "demo", "objects", "aa", "x"))
	if err != nil {
		t.Fatalf("read object: %v", err)
	}
	if string(data) != "payload" {
		t.Errorf("object = %q", data)
	}

	if _, err := os.Stat(filepath.Join(metaRoot, "demo", "_meta", "repo.db")); err != nil {
		t.Errorf("metadata database: %v", err)
	}
	if _, err := os.Stat(filepath.Join(metaRoot, "demo", "objects")); !os.IsNotExist(err) {
		t.Errorf("folder objects created despite factory: %v", err)
	}
}
