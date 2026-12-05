package server

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func (f *fixture) gc(dryRun bool, graceNS *int64) gcResponse {
	f.t.Helper()
	payload := map[string]any{"dry_run": dryRun}
	if graceNS != nil {
		payload["grace_ns"] = *graceNS
	}
	body, err := json.Marshal(payload)
	if err != nil {
		f.t.Fatalf("marshal: %v", err)
	}
	data := f.expect(f.do("POST", "/v1/repos/demo/gc", body), http.StatusOK)
	var result gcResponse
	if err := json.Unmarshal(data, &result); err != nil {
		f.t.Fatalf("decode: %v", err)
	}
	return result
}

// ageCommits rewrites receipt times so the server considers them old.
func (f *fixture) ageCommits(t *testing.T, age time.Duration) {
	t.Helper()
	handle, err := f.srv.repos.get(context.Background(), "demo")
	if err != nil {
		t.Fatalf("open repo: %v", err)
	}
	if _, err := handle.db.ExecContext(context.Background(),
		"UPDATE commits SET received_at_ns = ?", time.Now().Add(-age).UnixNano()); err != nil {
		t.Fatalf("age commits: %v", err)
	}
}

func zero() *int64 {
	var v int64
	return &v
}

func TestGCRemovesUnreachableObjects(t *testing.T) {
	f := newFixture(t, "")
	tracked := []byte("tracked")
	f.publish(t, "", map[string][]byte{"a.txt": tracked}, 0)
	trackedHash := hashOf(tracked)

	orphan := []byte("orphan")
	orphanHash := hashOf(orphan)
	f.expect(f.putObject(orphanHash, orphan), http.StatusOK)

	dry := f.gc(true, zero())
	if !dry.DryRun || dry.Objects != 1 || dry.ObjectBytes != int64(len(orphan)) {
		t.Fatalf("dry run = %+v", dry)
	}
	f.expect(f.do("GET", "/v1/repos/demo/objects/"+orphanHash, nil), http.StatusOK)

	result := f.gc(false, zero())
	if result.Objects != 1 {
		t.Fatalf("gc = %+v", result)
	}
	f.expect(f.do("GET", "/v1/repos/demo/objects/"+orphanHash, nil), http.StatusNotFound)
	f.expect(f.do("GET", "/v1/repos/demo/objects/"+trackedHash, nil), http.StatusOK)
	f.expect(f.do("GET", "/v1/repos/demo/refs/main", nil), http.StatusOK)
}

func TestGCGraceKeepsFreshObjects(t *testing.T) {
	f := newFixture(t, "")
	orphan := []byte("fresh")
	orphanHash := hashOf(orphan)
	f.expect(f.putObject(orphanHash, orphan), http.StatusOK)

	result := f.gc(false, nil)
	if result.Objects != 0 {
		t.Fatalf("gc = %+v", result)
	}
	f.expect(f.do("GET", "/v1/repos/demo/objects/"+orphanHash, nil), http.StatusOK)
}

func TestGCKeepsUnpushedCommitWithinGrace(t *testing.T) {
	f := newFixture(t, "")
	content := []byte("pending")
	b, hash := buildCommit(t, "", map[string][]byte{"p.txt": content})
	f.expect(f.putObject(hashOf(content), content), http.StatusOK)
	f.expect(f.putCommit(hash, b), http.StatusOK)

	// No ref points at the commit yet, but it arrived within the grace period.
	result := f.gc(false, nil)
	if result.Objects != 0 || result.Commits != 0 {
		t.Fatalf("gc = %+v", result)
	}
	f.expect(f.do("GET", "/v1/repos/demo/objects/"+hashOf(content), nil), http.StatusOK)
	f.expect(f.do("GET", "/v1/repos/demo/commits/"+hash, nil), http.StatusOK)
}

func TestGCSweepsUnpushedCommitAfterGrace(t *testing.T) {
	f := newFixture(t, "")
	content := []byte("pending")
	b, hash := buildCommit(t, "", map[string][]byte{"p.txt": content})
	f.expect(f.putObject(hashOf(content), content), http.StatusOK)
	f.expect(f.putCommit(hash, b), http.StatusOK)
	f.ageCommits(t, 48*time.Hour)

	result := f.gc(false, zero())
	if result.Objects != 1 || result.Commits != 1 || result.Manifests != 1 || result.Files != 1 {
		t.Fatalf("gc = %+v", result)
	}
	f.expect(f.do("GET", "/v1/repos/demo/commits/"+hash, nil), http.StatusNotFound)
	f.expect(f.do("GET", "/v1/repos/demo/objects/"+hashOf(content), nil), http.StatusNotFound)
}

func TestGCKeepsReachableMetadata(t *testing.T) {
	f := newFixture(t, "")
	first := []byte("first")
	_, hash := f.publish(t, "", map[string][]byte{"a.txt": first}, 0)

	result := f.gc(false, zero())
	if result.Commits != 0 || result.Manifests != 0 || result.Files != 0 || result.Objects != 0 {
		t.Fatalf("gc = %+v", result)
	}
	f.expect(f.do("GET", "/v1/repos/demo/commits/"+hash, nil), http.StatusOK)
	f.expect(f.do("GET", "/v1/repos/demo/objects/"+hashOf(first), nil), http.StatusOK)
}

func TestGCPrunesManifestSharedByPrunedCommit(t *testing.T) {
	f := newFixture(t, "")
	shared := []byte("shared")
	f.publish(t, "", map[string][]byte{"a.txt": shared}, 0)

	// A second commit that only adds a file shares nothing with the branch;
	// abandoning it must not touch the reachable snapshot.
	content := []byte("extra")
	b, hash := buildCommit(t, "", map[string][]byte{"b.txt": content})
	f.expect(f.putObject(hashOf(content), content), http.StatusOK)
	f.expect(f.putCommit(hash, b), http.StatusOK)
	f.ageCommits(t, 48*time.Hour)

	result := f.gc(false, zero())
	if result.Commits != 1 || result.Objects != 1 {
		t.Fatalf("gc = %+v", result)
	}
	f.expect(f.do("GET", "/v1/repos/demo/objects/"+hashOf(shared), nil), http.StatusOK)
}
