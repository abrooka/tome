package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/abrooka/tome/internal/db"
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
	if list.Repos[0].MetaBytes == 0 {
		t.Errorf("metadata usage = %+v, want a positive byte count", list.Repos[0])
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

func TestListRefs(t *testing.T) {
	f := newFixture(t, "token")
	ctx := context.Background()
	handle, err := f.srv.repos.get(ctx, "demo")
	if err != nil {
		t.Fatal(err)
	}
	commit := strings.Repeat("a", 64)
	now := time.Now().UnixNano()
	if _, err := db.SetRef(ctx, handle.db, "topic", commit, now, "tester"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SetRef(ctx, handle.db, "main", commit, now, "tester"); err != nil {
		t.Fatal(err)
	}

	data := f.expect(f.do(http.MethodGet, "/v1/repos/demo/refs", nil), http.StatusOK)
	var body struct {
		Branches []struct {
			Name   string `json:"name"`
			Commit string `json:"commit"`
			Rev    int64  `json:"rev"`
		} `json:"branches"`
	}
	if err := json.Unmarshal(data, &body); err != nil {
		t.Fatalf("decode branches: %v", err)
	}
	if len(body.Branches) != 2 || body.Branches[0].Name != "main" || body.Branches[1].Name != "topic" {
		t.Fatalf("branches = %+v, want main then topic", body.Branches)
	}
	if body.Branches[0].Commit != commit || body.Branches[0].Rev != 1 {
		t.Errorf("main branch = %+v", body.Branches[0])
	}
}

func TestReadsDoNotCreateRepos(t *testing.T) {
	f := newFixture(t, "token")
	hash := strings.Repeat("a", 64)
	paths := []string{
		"/v1/repos/ghost/refs/main",
		"/v1/repos/ghost/refs",
		"/v1/repos/ghost/objects/" + hash,
		"/v1/repos/ghost/commits/" + hash,
	}
	for _, path := range paths {
		f.expect(f.do(http.MethodGet, path, nil), http.StatusNotFound)
		f.expect(f.do(http.MethodHead, path, nil), http.StatusNotFound)
	}
	if _, err := os.Stat(filepath.Join(f.srv.repos.root, "ghost")); !os.IsNotExist(err) {
		t.Errorf("read requests created the repository: %v", err)
	}
	if list := f.repoList(); len(list.Repos) != 0 {
		t.Errorf("repos after reads = %v, want none", list.Repos)
	}

	payload := []byte("ghost payload")
	f.expect(f.do(http.MethodPut, "/v1/repos/ghost/objects/"+hashOf(payload), payload), http.StatusOK)
	if list := f.repoList(); len(list.Repos) != 1 || list.Repos[0].Name != "ghost" {
		t.Errorf("repos after upload = %v, want [ghost]", list.Repos)
	}
}

func TestDeleteLetsStreamingReadersFinish(t *testing.T) {
	f := newFixture(t, "token")
	content := []byte("streaming payload")
	hash := hashOf(content)
	f.expect(f.putObject(hash, content), http.StatusOK)

	ctx := context.Background()
	handle, err := f.srv.repos.openExisting(ctx, "demo")
	if err != nil {
		t.Fatal(err)
	}
	rc, err := handle.store.Get(ctx, handle.objectKey(hash))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rc.Close() }()

	f.expect(f.do(http.MethodDelete, "/v1/repos/demo", nil), http.StatusOK)

	data, err := io.ReadAll(rc)
	if err != nil {
		t.Fatalf("read after delete: %v", err)
	}
	if string(data) != string(content) {
		t.Errorf("streamed content = %q, want %q", data, content)
	}
	f.expect(f.do(http.MethodGet, "/v1/repos/demo/objects/"+hash, nil), http.StatusNotFound)
	if list := f.repoList(); len(list.Repos) != 0 {
		t.Errorf("repos after delete = %v, want none", list.Repos)
	}
}

func TestNewReposClearsInterruptedDeletions(t *testing.T) {
	root := t.TempDir()
	meta := filepath.Join(root, "demo", "_meta")
	if err := os.MkdirAll(meta, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(meta, "deleting"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	rs := newRepos(root)
	if err := rs.close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "demo")); !os.IsNotExist(err) {
		t.Errorf("interrupted deletion survived startup: %v", err)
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

	payload := []byte("demo")
	sum := sha256.Sum256(payload)
	req, err := http.NewRequest(http.MethodPut,
		ts.URL+"/v1/repos/demo/objects/"+hex.EncodeToString(sum[:]), strings.NewReader(string(payload)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer scoped")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("create repo status = %d, want 200", resp.StatusCode)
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

	req, err = http.NewRequest(http.MethodDelete, ts.URL+"/v1/repos/demo", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer scoped")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("scoped delete status = %d, want 403", resp.StatusCode)
	}
}
