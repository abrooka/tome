package ignore

import (
	"strings"
	"testing"
)

func TestMatch(t *testing.T) {
	matcher, err := Parse(strings.NewReader(`
# comment
*.tmp
build/
!keep.tmp
doc/*.md
/root-only.txt
logs/**/*.log
cache
file?.txt
`))
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		path  string
		isDir bool
		want  bool
	}{
		{"a.tmp", false, true},
		{"sub/a.tmp", false, true},
		{"keep.tmp", false, false},
		{"sub/keep.tmp", false, false},
		{"build", true, true},
		{"build/x.txt", false, true},
		{"src/build/x.txt", false, true},
		{"doc/a.md", false, true},
		{"doc/sub/a.md", false, false},
		{"root-only.txt", false, true},
		{"sub/root-only.txt", false, false},
		{"logs/a.log", false, true},
		{"logs/x/y/a.log", false, true},
		{"cache", true, true},
		{"cache/file.bin", false, true},
		{"src/cache/file.bin", false, true},
		{"file1.txt", false, true},
		{"file12.txt", false, false},
		{"normal.txt", false, false},
	}
	for _, c := range cases {
		if got := matcher.Match(c.path, c.isDir); got != c.want {
			t.Errorf("Match(%q, %v) = %v, want %v", c.path, c.isDir, got, c.want)
		}
	}
}

func TestNegationCannotEscapeIgnoredDirectory(t *testing.T) {
	matcher, err := Parse(strings.NewReader("build/\n!build/keep.txt\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !matcher.Match("build/keep.txt", false) {
		t.Error("file under an ignored directory was re-included")
	}
	if !matcher.Match("build", true) {
		t.Error("directory was not ignored")
	}
}

func TestEscapedMarkersAreLiteral(t *testing.T) {
	matcher, err := Parse(strings.NewReader("\\#hash.txt\n\\!bang.txt\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !matcher.Match("#hash.txt", false) {
		t.Error("#hash.txt should be ignored")
	}
	if !matcher.Match("!bang.txt", false) {
		t.Error("!bang.txt should be ignored")
	}
}

func TestEmptyMatcher(t *testing.T) {
	matcher, err := Parse(strings.NewReader("\n# only comments\n"))
	if err != nil {
		t.Fatal(err)
	}
	if matcher.Match("anything.txt", false) {
		t.Error("empty matcher ignored a path")
	}
}
