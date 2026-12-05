package server

import (
	"encoding/json"
	"net/http"
	"testing"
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

func TestGCKeepsObjectsOfUnpushedCommits(t *testing.T) {
	f := newFixture(t, "")
	content := []byte("pending")
	b, hash := buildCommit(t, "", map[string][]byte{"p.txt": content})
	f.expect(f.putObject(hashOf(content), content), http.StatusOK)
	f.expect(f.putCommit(hash, b), http.StatusOK)

	// No ref points at the commit yet.
	result := f.gc(false, zero())
	if result.Objects != 0 {
		t.Fatalf("gc = %+v", result)
	}
	f.expect(f.do("GET", "/v1/repos/demo/objects/"+hashOf(content), nil), http.StatusOK)
}
