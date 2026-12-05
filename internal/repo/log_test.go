package repo

import (
	"context"
	"strings"
	"testing"
)

func TestLog(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	commits, err := r.Log(ctx, 0)
	if err != nil {
		t.Fatalf("Log: %v", err)
	}
	if len(commits) != 0 {
		t.Fatalf("empty repository returned %d commits", len(commits))
	}

	writeFile(t, r, "a.txt", "alpha")
	first, err := r.Commit(ctx, "first", CommitOptions{})
	if err != nil {
		t.Fatal(err)
	}

	writeFile(t, r, "a.txt", "beta")
	second, err := r.Commit(ctx, "second", CommitOptions{})
	if err != nil {
		t.Fatal(err)
	}

	commits, err = r.Log(ctx, 0)
	if err != nil {
		t.Fatalf("Log: %v", err)
	}
	if len(commits) != 2 {
		t.Fatalf("got %d commits, want 2", len(commits))
	}
	if commits[0].Hash != second || commits[0].Message != "second" {
		t.Errorf("head = %+v", commits[0])
	}
	if commits[0].ParentHash != first {
		t.Errorf("head parent = %s, want %s", commits[0].ParentHash, first)
	}
	if commits[1].Hash != first || commits[1].ParentHash != "" {
		t.Errorf("root = %+v", commits[1])
	}

	limited, err := r.Log(ctx, 1)
	if err != nil {
		t.Fatalf("Log: %v", err)
	}
	if len(limited) != 1 || limited[0].Hash != second {
		t.Errorf("limited log = %+v", limited)
	}
}

func TestLogAtResolvesBranchAndPrefix(t *testing.T) {
	r := newTestRepo(t)
	ctx := context.Background()

	writeFile(t, r, "a.txt", "alpha")
	first, err := r.Commit(ctx, "first", CommitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, r, "a.txt", "beta")
	second, err := r.Commit(ctx, "second", CommitOptions{})
	if err != nil {
		t.Fatal(err)
	}

	commits, err := r.LogAt(ctx, "main", 1)
	if err != nil {
		t.Fatalf("LogAt main: %v", err)
	}
	if len(commits) != 1 || commits[0].Hash != second {
		t.Errorf("main log = %+v", commits)
	}

	commits, err = r.LogAt(ctx, first[:8], 0)
	if err != nil {
		t.Fatalf("LogAt prefix: %v", err)
	}
	if len(commits) != 1 || commits[0].Hash != first {
		t.Errorf("prefix log = %+v", commits)
	}

	if _, err := r.LogAt(ctx, "nosuchbranch", 0); err == nil ||
		!strings.Contains(err.Error(), "unknown commit") {
		t.Errorf("missing ref error = %v", err)
	}
}
