package cli

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/abrooka/tome/internal/db"
	"github.com/abrooka/tome/internal/repo"
)

func TestAutoResolver(t *testing.T) {
	cases := []struct {
		choice repo.ConflictChoice
		side   string
	}{
		{repo.KeepLocal, "local"},
		{repo.TakeRemote, "remote"},
	}
	for _, tc := range cases {
		var out bytes.Buffer
		got, err := autoResolver(tc.choice, tc.side, &out)(repo.Conflict{Path: "a.txt"})
		if err != nil {
			t.Fatalf("%s: %v", tc.side, err)
		}
		if got != tc.choice {
			t.Errorf("%s: choice = %d, want %d", tc.side, got, tc.choice)
		}
		want := "conflict: a.txt (kept " + tc.side + ")"
		if !strings.Contains(out.String(), want) {
			t.Errorf("%s: output = %q, want %q", tc.side, out.String(), want)
		}
	}
}

func TestRebaseRejectsConflictingPolicies(t *testing.T) {
	cmd := newRebaseCmd()
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"--ours", "--theirs"})
	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "none of the others can be") &&
		!strings.Contains(err.Error(), "mutually exclusive") {
		t.Fatalf("error = %v, want mutually exclusive flags", err)
	}
}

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
