package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func (f *fixture) tokenRequest(method, path, token string) *http.Response {
	f.t.Helper()
	req, err := http.NewRequest(method, f.url+path, nil)
	if err != nil {
		f.t.Fatalf("new request: %v", err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		f.t.Fatalf("%s %s: %v", method, path, err)
	}
	f.t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

type repoListBody struct {
	Repos  []repoStatus `json:"repos"`
	Limits Quota        `json:"limits"`
}

func (f *fixture) repoList() repoListBody {
	f.t.Helper()
	resp := f.do(http.MethodGet, "/v1/repos", nil)
	data := f.expect(resp, http.StatusOK)
	var body repoListBody
	if err := json.Unmarshal(data, &body); err != nil {
		f.t.Fatalf("decode repos: %v", err)
	}
	return body
}

func TestAdminListAndDeleteRepo(t *testing.T) {
	f := newFixture(t, "token")
	if list := f.repoList(); len(list.Repos) != 0 {
		t.Fatalf("initial repos = %v, want none", list.Repos)
	}

	f.expect(f.do(http.MethodGet, "/v1/repos/demo/refs/main", nil), http.StatusNotFound)
	payload := []byte("payload")
	sum := sha256.Sum256(payload)
	hash := hex.EncodeToString(sum[:])
	f.expect(f.do(http.MethodPut, "/v1/repos/demo/objects/"+hash, payload), http.StatusOK)

	list := f.repoList()
	if len(list.Repos) != 1 || list.Repos[0].Name != "demo" {
		t.Fatalf("repos = %v, want [demo]", list.Repos)
	}
	if list.Repos[0].Objects != 1 || list.Repos[0].Bytes != int64(len(payload)) {
		t.Errorf("usage = %+v, want one object of %d bytes", list.Repos[0], len(payload))
	}

	dir := filepath.Join(f.srv.repos.root, "demo")
	f.expect(f.do(http.MethodDelete, "/v1/repos/demo", nil), http.StatusOK)
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("repository directory still exists: %v", err)
	}
	if list := f.repoList(); len(list.Repos) != 0 {
		t.Errorf("repos after delete = %v, want none", list.Repos)
	}

	f.expect(f.do(http.MethodDelete, "/v1/repos/demo", nil), http.StatusNotFound)
	f.expect(f.do(http.MethodDelete, "/v1/repos/.hidden", nil), http.StatusBadRequest)
}

func TestRepoListReportsQuota(t *testing.T) {
	f := newFixture(t, "")
	f.srv.SetQuota(Quota{Objects: 3, Bytes: 100})
	list := f.repoList()
	if list.Limits.Objects != 3 || list.Limits.Bytes != 100 {
		t.Errorf("limits = %+v, want 3 objects and 100 bytes", list.Limits)
	}
}

func TestAdminRequiresServerToken(t *testing.T) {
	f := newFixture(t, "token")
	f.expect(f.tokenRequest(http.MethodGet, "/v1/repos", ""), http.StatusUnauthorized)
	f.expect(f.tokenRequest(http.MethodGet, "/v1/repos", "wrong"), http.StatusUnauthorized)

	srv, err := New("test", t.TempDir(), "admin", writeACL(t, "demo scoped\n"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	if status := getWithToken(t, ts.URL, "/v1/repos/demo/refs/main", "scoped"); status != http.StatusNotFound {
		t.Fatalf("create repo status = %d", status)
	}
	if status := getWithToken(t, ts.URL, "/v1/repos", ""); status != http.StatusUnauthorized {
		t.Errorf("anonymous list status = %d, want 401", status)
	}
	if status := getWithToken(t, ts.URL, "/v1/repos", "scoped"); status != http.StatusUnauthorized {
		t.Errorf("scoped list status = %d, want 401", status)
	}
	if status := getWithToken(t, ts.URL, "/v1/repos", "admin"); status != http.StatusOK {
		t.Errorf("admin list status = %d, want 200", status)
	}

	req, err := http.NewRequest(http.MethodDelete, ts.URL+"/v1/repos/demo", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer scoped")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("scoped delete status = %d, want 403", resp.StatusCode)
	}
}
