package server

import (
	"bytes"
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

// gcStreamDoc is one line of the opt-in progress stream: a progress document
// when Stage is set, otherwise the final result.
type gcStreamDoc struct {
	Stage       string `json:"stage"`
	Objects     int    `json:"objects"`
	Total       int    `json:"total"`
	Bytes       int64  `json:"bytes"`
	Commits     int    `json:"commits"`
	Manifests   int    `json:"manifests"`
	Files       int    `json:"files"`
	DryRun      bool   `json:"dry_run"`
	ObjectBytes int64  `json:"object_bytes"`
	Error       string `json:"error"`
	GraceNS     int64  `json:"grace_ns"`
}

func TestGCStreamsProgress(t *testing.T) {
	f := newFixture(t, "")
	tracked := []byte("tracked")
	f.publish(t, "", map[string][]byte{"a.txt": tracked}, 0)

	orphan := []byte("orphan")
	f.expect(f.putObject(hashOf(orphan), orphan), http.StatusOK)

	payload := map[string]any{"dry_run": false, "grace_ns": int64(0)}
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	data := f.expect(f.do("POST", "/v1/repos/demo/gc?progress=1", body), http.StatusOK)

	lines := bytes.Split(bytes.TrimSpace(data), []byte("\n"))
	if len(lines) < 2 {
		t.Fatalf("stream = %q, want progress lines plus a result", data)
	}
	var sawObjects, sawMetadata bool
	for i, line := range lines {
		var doc gcStreamDoc
		if err := json.Unmarshal(line, &doc); err != nil {
			t.Fatalf("decode line %d: %v", i, err)
		}
		if doc.Error != "" {
			t.Fatalf("stream error: %s", doc.Error)
		}
		switch doc.Stage {
		case "objects":
			sawObjects = true
			if doc.Objects != 1 || doc.Total != 1 || doc.Bytes != int64(len(orphan)) {
				t.Errorf("objects progress = %+v", doc)
			}
		case "metadata":
			sawMetadata = true
		case "":
			if i != len(lines)-1 {
				t.Errorf("result line at %d of %d", i, len(lines))
			}
			if doc.DryRun || doc.Objects != 1 || doc.ObjectBytes != int64(len(orphan)) {
				t.Errorf("result = %+v", doc)
			}
		default:
			t.Errorf("unknown stage %q", doc.Stage)
		}
	}
	if !sawObjects || !sawMetadata {
		t.Errorf("stream saw objects=%v metadata=%v", sawObjects, sawMetadata)
	}
	f.expect(f.do("GET", "/v1/repos/demo/objects/"+hashOf(orphan), nil), http.StatusNotFound)
}

func TestGCDryRunDoesNotStream(t *testing.T) {
	f := newFixture(t, "")
	orphan := []byte("orphan")
	f.expect(f.putObject(hashOf(orphan), orphan), http.StatusOK)

	payload := map[string]any{"dry_run": true, "grace_ns": int64(0)}
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	data := f.expect(f.do("POST", "/v1/repos/demo/gc?progress=1", body), http.StatusOK)
	if bytes.Contains(data, []byte(`"stage"`)) {
		t.Fatalf("dry run streamed progress: %q", data)
	}
	var result gcResponse
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !result.DryRun || result.Objects != 1 {
		t.Fatalf("dry run = %+v", result)
	}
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
