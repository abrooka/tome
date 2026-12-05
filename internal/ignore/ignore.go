// Package ignore implements the gitignore-style subset used by .tomeignore.
//
// Supported syntax: blank lines and # comments, ! negation, leading / to
// anchor at the work tree root, a trailing / to match directories only, * and
// ? within a path segment, and ** as a whole segment. Patterns without a slash
// match a path segment at any depth. The last matching rule wins, and nothing
// below an ignored directory can be re-included.
package ignore

import (
	"bufio"
	"errors"
	"io"
	"io/fs"
	"os"
	"strings"
)

type Matcher struct {
	rules []rule
}

type rule struct {
	pattern  string
	negate   bool
	dirOnly  bool
	anchored bool
}

// Load reads a .tomeignore file. A missing file yields an empty matcher.
func Load(path string) (*Matcher, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return &Matcher{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return Parse(f)
}

// Parse builds a matcher from ignore-file content.
func Parse(r io.Reader) (*Matcher, error) {
	m := &Matcher{}
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		line := scanner.Text()
		if r, ok := parseLine(line); ok {
			m.rules = append(m.rules, r)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return m, nil
}

func parseLine(line string) (rule, bool) {
	line = strings.TrimSuffix(line, "\r")
	line = strings.TrimRight(line, " \t")
	if line == "" || strings.HasPrefix(line, "#") {
		return rule{}, false
	}

	var r rule
	if strings.HasPrefix(line, `\#`) || strings.HasPrefix(line, `\!`) {
		line = line[1:]
	} else if strings.HasPrefix(line, "!") {
		r.negate = true
		line = line[1:]
	}
	if line == "" {
		return rule{}, false
	}
	if strings.HasSuffix(line, "/") {
		r.dirOnly = true
		line = strings.TrimSuffix(line, "/")
	}
	if strings.HasPrefix(line, "/") {
		r.anchored = true
		line = strings.TrimPrefix(line, "/")
	}
	if line == "" {
		return rule{}, false
	}
	r.pattern = line
	return r, true
}

// Match reports whether the slash-separated relative path is ignored.
func (m *Matcher) Match(rel string, isDir bool) bool {
	if rel == "" || rel == "." || len(m.rules) == 0 {
		return false
	}

	parts := strings.Split(rel, "/")
	prefix := ""
	ignored := false
	for i, part := range parts {
		if prefix == "" {
			prefix = part
		} else {
			prefix += "/" + part
		}
		last := i == len(parts)-1

		for _, r := range m.rules {
			if r.dirOnly && last && !isDir {
				continue
			}
			if r.match(prefix) {
				ignored = !r.negate
			}
		}
		if ignored && !last {
			return true
		}
	}
	return ignored
}

func (r rule) match(prefix string) bool {
	if r.anchored || strings.Contains(r.pattern, "/") {
		return matchSegments(r.pattern, prefix)
	}
	base := prefix
	if i := strings.LastIndex(prefix, "/"); i >= 0 {
		base = prefix[i+1:]
	}
	return matchSegments(r.pattern, base)
}

func matchSegments(pattern, path string) bool {
	return matchParts(strings.Split(pattern, "/"), strings.Split(path, "/"))
}

func matchParts(pattern, path []string) bool {
	for len(pattern) > 0 {
		if pattern[0] == "**" {
			if len(pattern) == 1 {
				return true
			}
			for i := 0; i <= len(path); i++ {
				if matchParts(pattern[1:], path[i:]) {
					return true
				}
			}
			return false
		}
		if len(path) == 0 || !matchSegment(pattern[0], path[0]) {
			return false
		}
		pattern, path = pattern[1:], path[1:]
	}
	return len(path) == 0
}

// matchSegment matches one path segment with * and ? wildcards.
func matchSegment(pattern, name string) bool {
	p := []rune(pattern)
	n := []rune(name)
	pi, ni := 0, 0
	star, starName := -1, 0
	for ni < len(n) {
		switch {
		case pi < len(p) && p[pi] == '*':
			star = pi
			starName = ni
			pi++
		case pi < len(p) && (p[pi] == '?' || p[pi] == n[ni]):
			pi++
			ni++
		case star >= 0:
			pi = star + 1
			starName++
			ni = starName
		default:
			return false
		}
	}
	for pi < len(p) && p[pi] == '*' {
		pi++
	}
	return pi == len(p)
}
