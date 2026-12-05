package server

import (
	"fmt"
	"os"
	"strings"
)

// acl maps repository names to bearer tokens. The key "*" is a fallback for
// repositories without their own entry.
type acl map[string]string

func loadACL(path string) (acl, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read acl: %w", err)
	}
	a := make(acl)
	for i, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 2 {
			return nil, fmt.Errorf("%s:%d: want <repo> <token>", path, i+1)
		}
		name, token := fields[0], fields[1]
		if name != "*" && !validRepoID(name) {
			return nil, fmt.Errorf("%s:%d: invalid repository name %q", path, i+1, name)
		}
		if _, dup := a[name]; dup {
			return nil, fmt.Errorf("%s:%d: duplicate repository %q", path, i+1, name)
		}
		a[name] = token
	}
	return a, nil
}

func (a acl) lookup(repo string) (string, bool) {
	if token, ok := a[repo]; ok {
		return token, true
	}
	token, ok := a["*"]
	return token, ok
}

func (a acl) empty() bool {
	return len(a) == 0
}
