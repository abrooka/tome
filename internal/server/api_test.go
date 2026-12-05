package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/abrooka/tome/internal/db"
	"github.com/abrooka/tome/internal/meta"
	"github.com/abrooka/tome/internal/storage"
	"github.com/abrooka/tome/internal/wire"
)

type fixture struct {
	t     *testing.T
	url   string
	token string
	srv   *Server
}

func newFixture(t *testing.T, token string) *fixture {
	t.Helper()
	return newFixtureWith(t, token, nil)
}

func newFixtureWith(t *testing.T, token string,
	storeFactory func(repoID, dir string) (storage.Store, error),
) *fixture {
	t.Helper()
	srv, err := New("test", t.TempDir(), token, "")
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	if storeFactory != nil {
		srv.SetStoreFactory(storeFactory)
	}
	t.Cleanup(func() { _ = srv.Close() })
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return &fixture{t: t, url: ts.URL, token: token, srv: srv}
}

func (f *fixture) do(method, path string, body []byte) *http.Response {
	f.t.Helper()
	req, err := http.NewRequest(method, f.url+path, bytes.NewReader(body))
	if err != nil {
		f.t.Fatalf("new request: %v", err)
	}
	if f.token != "" {
		req.Header.Set("Authorization", "Bearer "+f.token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		f.t.Fatalf("%s %s: %v", method, path, err)
	}
	f.t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func (f *fixture) expect(resp *http.Response, status int) []byte {
	f.t.Helper()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		f.t.Fatalf("read body: %v", err)
	}
	if resp.StatusCode != status {
		f.t.Fatalf("status = %d, want %d: %s", resp.StatusCode, status, data)
	}
	return data
}

func hashOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (f *fixture) putObject(hash string, data []byte) *http.Response {
	return f.do("PUT", "/v1/repos/demo/objects/"+hash, data)
}

func (f *fixture) putCommit(hash string, b wire.Bundle) *http.Response {
	data, err := b.Encode()
	if err != nil {
		f.t.Fatalf("encode bundle: %v", err)
	}
	return f.do("PUT", "/v1/repos/demo/commits/"+hash, data)
}

func (f *fixture) putRef(branch, commit string, rev int64) *http.Response {
	body, err := json.Marshal(map[string]any{"commit": commit, "expected_rev": rev})
	if err != nil {
		f.t.Fatalf("marshal: %v", err)
	}
	return f.do("PUT", "/v1/repos/demo/refs/"+branch, body)
}

// buildCommit returns a whole-file commit for the given contents.
func buildCommit(t *testing.T, parent string, files map[string][]byte) (wire.Bundle, string) {
	t.Helper()
	manifest := meta.Manifest{Schema: meta.SchemaVersion}
	for path, data := range files {
		manifest.Entries = append(manifest.Entries, meta.Entry{
			File: hashOf(data),
			Mode: 0o644,
			Path: path,
			Size: int64(len(data)),
		})
	}
	_, manifestHash, err := manifest.Encode()
	if err != nil {
		t.Fatalf("encode manifest: %v", err)
	}
	commit := meta.Commit{
		Author:    meta.Author{Email: "a@example.com", Name: "A"},
		CreatedAt: time.Unix(1700000000, 0).UTC(),
		Manifest:  manifestHash,
		Message:   "test commit",
		Parent:    parent,
		Schema:    meta.SchemaVersion,
	}
	_, commitHash, err := commit.Encode()
	if err != nil {
		t.Fatalf("encode commit: %v", err)
	}
	return wire.Bundle{Commit: commit, Manifest: manifest}, commitHash
}

func (f *fixture) publish(t *testing.T, parent string, files map[string][]byte, rev int64) (wire.Bundle, string) {
	t.Helper()
	b, hash := buildCommit(t, parent, files)
	for _, data := range files {
		f.expect(f.putObject(hashOf(data), data), http.StatusOK)
	}
	f.expect(f.putCommit(hash, b), http.StatusOK)
	f.expect(f.putRef("main", hash, rev), http.StatusOK)
	return b, hash
}

func TestObjectAndRefFlow(t *testing.T) {
	f := newFixture(t, "")

	data := []byte("alpha")
	hash := hashOf(data)
	f.expect(f.putObject(hash, data), http.StatusOK)
	// Uploading the same object again is idempotent.
	f.expect(f.putObject(hash, data), http.StatusOK)

	got := f.expect(f.do("GET", "/v1/repos/demo/objects/"+hash, nil), http.StatusOK)
	if string(got) != "alpha" {
		t.Fatalf("object = %q", got)
	}

	first, firstHash := f.publish(t, "", map[string][]byte{"alpha.txt": data}, 0)

	var ref refJSON
	json.Unmarshal(f.expect(f.do("GET", "/v1/repos/demo/refs/main", nil), http.StatusOK), &ref)
	if ref.Commit != firstHash || ref.Rev != 1 {
		t.Fatalf("ref = %+v", ref)
	}

	bundle := f.expect(f.do("GET", "/v1/repos/demo/commits/"+firstHash, nil), http.StatusOK)
	decoded, err := wire.Decode(bundle)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if decoded.Commit.Message != first.Commit.Message || len(decoded.Manifest.Entries) != 1 {
		t.Fatalf("bundle = %+v", decoded)
	}

	// The same expected_rev that produced the current head is a no-op.
	f.expect(f.putRef("main", firstHash, 1), http.StatusOK)
	// Replaying the original create loses the compare-and-swap.
	f.expect(f.putRef("main", firstHash, 0), http.StatusConflict)

	_, secondHash := f.publish(t, firstHash, map[string][]byte{
		"alpha.txt": data,
		"beta.txt":  []byte("beta"),
	}, 1)
	json.Unmarshal(f.expect(f.do("GET", "/v1/repos/demo/refs/main", nil), http.StatusOK), &ref)
	if ref.Commit != secondHash || ref.Rev != 2 {
		t.Fatalf("ref = %+v", ref)
	}
}

func TestObjectPutVerifiesHash(t *testing.T) {
	f := newFixture(t, "")
	f.expect(f.putObject(hashOf([]byte("want")), []byte("other")), http.StatusBadRequest)
	// The mismatched upload is removed, not left behind.
	f.expect(f.do("GET", "/v1/repos/demo/objects/"+hashOf([]byte("want")), nil), http.StatusNotFound)
}

func TestCommitPutVerifiesHash(t *testing.T) {
	f := newFixture(t, "")
	b, _ := buildCommit(t, "", map[string][]byte{"a.txt": []byte("a")})
	f.expect(f.putObject(hashOf([]byte("a")), []byte("a")), http.StatusOK)
	// Route hash names a different commit than the bundle content.
	f.expect(f.putCommit(hashOf([]byte("not the commit")), b), http.StatusBadRequest)
}

func TestRefRejectsMissingObject(t *testing.T) {
	f := newFixture(t, "")
	b, hash := buildCommit(t, "", map[string][]byte{"a.txt": []byte("a")})
	f.expect(f.putCommit(hash, b), http.StatusOK)
	f.expect(f.putRef("main", hash, 0), http.StatusUnprocessableEntity)

	f.expect(f.do("GET", "/v1/repos/demo/refs/main", nil), http.StatusNotFound)
}

func TestRefRejectsNonFastForward(t *testing.T) {
	f := newFixture(t, "")
	_, head := f.publish(t, "", map[string][]byte{"a.txt": []byte("a")}, 0)

	// A root commit whose history does not contain the current head.
	_, orphan := buildCommit(t, "", map[string][]byte{"b.txt": []byte("b")})
	f.expect(f.putObject(hashOf([]byte("b")), []byte("b")), http.StatusOK)
	f.expect(f.putRef("main", orphan, 1), http.StatusUnprocessableEntity)

	var ref refJSON
	json.Unmarshal(f.expect(f.do("GET", "/v1/repos/demo/refs/main", nil), http.StatusOK), &ref)
	if ref.Commit != head {
		t.Fatalf("ref moved to %s", ref.Commit)
	}
}

func TestChunkedBundleNeedsChunkObjects(t *testing.T) {
	f := newFixture(t, "")
	content := []byte("abcd")
	chunks := [][]byte{content[:2], content[2:]}
	manifest := meta.Manifest{
		Schema: meta.SchemaVersion,
		Entries: []meta.Entry{{
			File: hashOf(content), Mode: 0o644, Path: "c.bin", Size: int64(len(content)),
		}},
	}
	_, manifestHash, err := manifest.Encode()
	if err != nil {
		t.Fatalf("encode manifest: %v", err)
	}
	commit := meta.Commit{
		Author:    meta.Author{Name: "A"},
		CreatedAt: time.Unix(1700000000, 0).UTC(),
		Manifest:  manifestHash,
		Message:   "chunked",
		Schema:    meta.SchemaVersion,
	}
	_, commitHash, err := commit.Encode()
	if err != nil {
		t.Fatalf("encode commit: %v", err)
	}
	index := meta.FileIndex{
		ChunkSize: 2,
		Chunker:   "fixed",
		File:      hashOf(content),
		Schema:    meta.SchemaVersion,
		Size:      int64(len(content)),
	}
	for _, c := range chunks {
		index.Chunks = append(index.Chunks, meta.Chunk{Hash: hashOf(c), Size: int64(len(c))})
	}
	bundle := wire.Bundle{Commit: commit, Manifest: manifest, Files: []meta.FileIndex{index}}

	f.expect(f.putCommit(commitHash, bundle), http.StatusOK)
	f.expect(f.putObject(hashOf(chunks[0]), chunks[0]), http.StatusOK)
	f.expect(f.putRef("main", commitHash, 0), http.StatusUnprocessableEntity)

	f.expect(f.putObject(hashOf(chunks[1]), chunks[1]), http.StatusOK)
	f.expect(f.putRef("main", commitHash, 0), http.StatusOK)
}

func TestAuth(t *testing.T) {
	f := newFixture(t, "s3cret")

	req, err := http.NewRequest("GET", f.url+"/v1/repos/demo/refs/main", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}

	f.expect(f.do("GET", "/v1/health", nil), http.StatusOK)
	f.expect(f.do("GET", "/v1/repos/demo/refs/main", nil), http.StatusNotFound)
}

func TestInvalidRepositoryName(t *testing.T) {
	f := newFixture(t, "")
	resp := f.do("GET", "/v1/repos/..%2Fescape/refs/main", nil)
	if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusNotFound {
		// Path cleaning may normalize the URL away from the route; either
		// rejection is acceptable, acceptance is not.
		t.Fatalf("status = %d", resp.StatusCode)
	}
}

// TestServerDBUsable guards the records the handlers write: the ref and commit
// must round-trip through the repository database.
func TestServerDBUsable(t *testing.T) {
	f := newFixture(t, "")
	_, hash := f.publish(t, "", map[string][]byte{"a.txt": []byte("a")}, 0)

	handle, err := f.srv.repos.get(context.Background(), "demo")
	if err != nil {
		t.Fatalf("get repo: %v", err)
	}
	ref, err := db.GetRef(context.Background(), handle.db, "main")
	if err != nil {
		t.Fatalf("get ref: %v", err)
	}
	if ref.CommitHash != hash {
		t.Fatalf("ref = %+v", ref)
	}
	commit, err := db.GetCommit(context.Background(), handle.db, hash)
	if err != nil {
		t.Fatalf("get commit: %v", err)
	}
	if commit.Message != "test commit" {
		t.Fatalf("commit = %+v", commit)
	}
}
