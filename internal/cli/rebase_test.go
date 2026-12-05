package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/abrooka/tome/internal/db"
	"github.com/abrooka/tome/internal/repo"
)

func TestPromptResolver(t *testing.T) {
	ours := &db.ManifestEntry{Path: "a.txt", FileHash: strings.Repeat("a", 64), Size: 3}
	theirs := &db.ManifestEntry{Path: "a.txt", FileHash: strings.Repeat("b", 64), Size: 4}
	conflict := repo.Conflict{Path: "a.txt", Ours: ours, Theirs: theirs}

	cases := map[string]repo.ConflictChoice{
		"l\n": repo.KeepLocal,
		"R\n": repo.TakeRemote,
		"b\n": repo.KeepBoth,
	}
	for input, want := range cases {
		var out bytes.Buffer
		got, err := promptResolver(strings.NewReader(input), &out)(conflict)
		if err != nil {
			t.Fatalf("%q: %v", input, err)
		}
		if got != want {
			t.Errorf("%q: choice = %d, want %d", input, got, want)
		}
		if !strings.Contains(out.String(), "a.txt") {
			t.Errorf("%q: prompt output = %q", input, out.String())
		}
	}

	var out bytes.Buffer
	_, err := promptResolver(strings.NewReader("x\na\n"), &out)(conflict)
	if err != repo.ErrRebaseAborted {
		t.Fatalf("abort error = %v", err)
	}
	if !strings.Contains(out.String(), "please answer") {
		t.Errorf("retry hint missing: %q", out.String())
	}
}
