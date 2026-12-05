package server

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

// byteBudget sets a byte quota that leaves extra bytes above the repository's
// current objects and metadata.
func byteBudget(t *testing.T, f *fixture, extra int64) {
	t.Helper()
	ctx := context.Background()
	h, err := f.srv.repos.get(ctx, "demo")
	if err != nil {
		t.Fatalf("open repo: %v", err)
	}
	meta, err := h.metadataBytes()
	if err != nil {
		t.Fatalf("metadata bytes: %v", err)
	}
	list, err := h.store.List(ctx, "objects/")
	if err != nil {
		t.Fatalf("list objects: %v", err)
	}
	used := meta
	for _, obj := range list {
		used += obj.Size
	}
	f.srv.SetQuota(Quota{Bytes: used + extra})
}

func TestUploadsRespectObjectQuota(t *testing.T) {
	f := newFixture(t, "")
	f.srv.SetQuota(Quota{Objects: 1})

	f.expect(f.putObject(hashOf([]byte("first")), []byte("first")), http.StatusOK)
	resp := f.putObject(hashOf([]byte("second")), []byte("second"))
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusRequestEntityTooLarge ||
		!strings.Contains(string(data), "object limit 1") {
		t.Fatalf("second upload = %d %s, want 413 quota error", resp.StatusCode, data)
	}
	f.expect(f.putObject(hashOf([]byte("first")), []byte("first")), http.StatusOK)
}

func TestUploadsRespectByteQuota(t *testing.T) {
	f := newFixture(t, "")
	f.expect(f.putObject(hashOf([]byte("seed")), []byte("seed")), http.StatusOK)
	byteBudget(t, f, 5)

	f.expect(f.putObject(hashOf([]byte("12345")), []byte("12345")), http.StatusOK)
	resp := f.putObject(hashOf([]byte("123456")), []byte("123456"))
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusRequestEntityTooLarge ||
		!strings.Contains(string(data), "byte limit") {
		t.Fatalf("upload over quota = %d %s, want 413 quota error", resp.StatusCode, data)
	}
}

func TestCommitBundlesRespectByteQuota(t *testing.T) {
	f := newFixture(t, "")
	f.expect(f.putObject(hashOf([]byte("x")), []byte("x")), http.StatusOK)

	bundle, hash := buildCommit(t, "", map[string][]byte{"a.txt": []byte("a")})
	byteBudget(t, f, 0)
	resp := f.putCommit(hash, bundle)
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusRequestEntityTooLarge ||
		!strings.Contains(string(data), "byte limit") {
		t.Fatalf("bundle over quota = %d %s, want 413 quota error", resp.StatusCode, data)
	}

	byteBudget(t, f, 1<<20)
	f.expect(f.putCommit(hash, bundle), http.StatusOK)
}

func TestFailedUploadReleasesQuota(t *testing.T) {
	f := newFixture(t, "")
	hash := hashOf([]byte("12345"))

	bad := f.putObject(hash, []byte("XXXXX"))
	_ = bad.Body.Close()
	if bad.StatusCode != http.StatusBadRequest {
		t.Fatalf("mismatched upload status = %d, want 400", bad.StatusCode)
	}

	byteBudget(t, f, 5)
	f.expect(f.putObject(hash, []byte("12345")), http.StatusOK)
}

func TestRefWritesRespectByteQuota(t *testing.T) {
	f := newFixture(t, "")
	bundle, hash := buildCommit(t, "", map[string][]byte{"a.txt": []byte("a")})
	f.expect(f.putObject(hashOf([]byte("a")), []byte("a")), http.StatusOK)
	f.expect(f.putCommit(hash, bundle), http.StatusOK)

	byteBudget(t, f, 0)
	resp := f.putRef("main", hash, 0)
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusRequestEntityTooLarge ||
		!strings.Contains(string(data), "byte limit") {
		t.Fatalf("ref over quota = %d %s, want 413 quota error", resp.StatusCode, data)
	}

	byteBudget(t, f, 1<<20)
	f.expect(f.putRef("main", hash, 0), http.StatusOK)
}
