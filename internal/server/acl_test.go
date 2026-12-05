package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func writeACL(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "acl.txt")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write acl: %v", err)
	}
	return path
}

func getWithToken(t *testing.T, url, path, token string) int {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, url+path, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("get %s: %v", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	return resp.StatusCode
}

func TestACLParsesEntriesAndComments(t *testing.T) {
	a, err := loadACL(writeACL(t, "# tokens\n\ndemo  secret-a\nassets secret-b\n* fallback\n"))
	if err != nil {
		t.Fatalf("load acl: %v", err)
	}
	if got, ok := a.lookup("demo"); !ok || got != "secret-a" {
		t.Errorf("demo = %q, %v", got, ok)
	}
	if got, ok := a.lookup("assets"); !ok || got != "secret-b" {
		t.Errorf("assets = %q, %v", got, ok)
	}
	if got, ok := a.lookup("other"); !ok || got != "fallback" {
		t.Errorf("other falls back to %q, %v", got, ok)
	}
}

func TestACLRejectsMalformedFiles(t *testing.T) {
	cases := map[string]string{
		"one field":      "demo\n",
		"three fields":   "demo token extra\n",
		"bad repo":       ".hidden token\n",
		"duplicate repo": "demo a\ndemo b\n",
	}
	for name, content := range cases {
		if _, err := loadACL(writeACL(t, content)); err == nil {
			t.Errorf("%s: load succeeded, want error", name)
		}
	}
}

func TestACLScopesTokensToRepositories(t *testing.T) {
	srv, err := New("test", t.TempDir(), "", writeACL(t, "demo tok-demo\nassets tok-assets\n"))
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	cases := []struct {
		path, token string
		want        int
	}{
		{"/v1/repos/demo/refs/main", "tok-demo", http.StatusNotFound},
		{"/v1/repos/demo/refs/main", "", http.StatusUnauthorized},
		{"/v1/repos/demo/refs/main", "tok-assets", http.StatusUnauthorized},
		{"/v1/repos/assets/refs/main", "tok-assets", http.StatusNotFound},
		{"/v1/repos/assets/refs/main", "tok-demo", http.StatusUnauthorized},
		{"/v1/repos/unlisted/refs/main", "tok-demo", http.StatusUnauthorized},
		{"/v1/repos/unlisted/refs/main", "", http.StatusUnauthorized},
	}
	for _, c := range cases {
		if got := getWithToken(t, ts.URL, c.path, c.token); got != c.want {
			t.Errorf("GET %s token %q = %d, want %d", c.path, c.token, got, c.want)
		}
	}
}

func TestACLWildcardCoversUnlistedRepos(t *testing.T) {
	srv, err := New("test", t.TempDir(), "", writeACL(t, "* tok-any\n"))
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	if got := getWithToken(t, ts.URL, "/v1/repos/anything/refs/main", "tok-any"); got != http.StatusNotFound {
		t.Errorf("wildcard token = %d, want 404", got)
	}
	if got := getWithToken(t, ts.URL, "/v1/repos/anything/refs/main", "wrong"); got != http.StatusUnauthorized {
		t.Errorf("wrong token = %d, want 401", got)
	}
}

func TestACLAcceptsServerTokenEverywhere(t *testing.T) {
	srv, err := New("test", t.TempDir(), "admin", writeACL(t, "demo tok-demo\n"))
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	for _, path := range []string{"/v1/repos/demo/refs/main", "/v1/repos/other/refs/main"} {
		if got := getWithToken(t, ts.URL, path, "admin"); got != http.StatusNotFound {
			t.Errorf("GET %s as admin = %d, want 404", path, got)
		}
	}
	if got := getWithToken(t, ts.URL, "/v1/repos/other/refs/main", "tok-demo"); got != http.StatusUnauthorized {
		t.Errorf("GET other as demo token = %d, want 401", got)
	}
}
