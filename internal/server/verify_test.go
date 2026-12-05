package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/abrooka/tome/internal/integrity"
)

func TestVerifyRepoRehashesObjects(t *testing.T) {
	f := newFixture(t, "token")
	data := []byte("payload")
	f.publish(t, "", map[string][]byte{"a.txt": data}, 0)

	var report integrity.Report
	body := f.expect(f.do(http.MethodPost, "/v1/repos/demo/verify", nil), http.StatusOK)
	if err := json.Unmarshal(body, &report); err != nil {
		t.Fatalf("decode report: %v", err)
	}
	if report.Files != 1 || len(report.Issues) != 0 {
		t.Fatalf("report = %+v, want one clean file", report)
	}

	hash := hashOf(data)
	path := filepath.Join(f.srv.repos.root, "demo", "objects", hash[:2], hash)
	if err := os.WriteFile(path, []byte("corrupt"), 0o644); err != nil {
		t.Fatal(err)
	}

	body = f.expect(f.do(http.MethodPost, "/v1/repos/demo/verify", nil), http.StatusOK)
	if err := json.Unmarshal(body, &report); err != nil {
		t.Fatalf("decode report: %v", err)
	}
	if len(report.Issues) == 0 {
		t.Fatalf("report after corruption = %+v, want an issue", report)
	}
}

func TestVerifyRepoMissingRepository(t *testing.T) {
	f := newFixture(t, "token")
	f.expect(f.do(http.MethodPost, "/v1/repos/ghost/verify", nil), http.StatusNotFound)
}
