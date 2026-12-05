package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAuditLogsRequestsButNotHealth(t *testing.T) {
	srv, err := New("test", t.TempDir(), "tok", "")
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	var log bytes.Buffer
	srv.SetAudit(&log)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	if got := getWithToken(t, ts.URL, "/v1/health", ""); got != http.StatusOK {
		t.Fatalf("health = %d", got)
	}
	if got := getWithToken(t, ts.URL, "/v1/repos/demo/refs/main", "wrong"); got != http.StatusUnauthorized {
		t.Fatalf("unauthorized ref = %d", got)
	}
	if got := getWithToken(t, ts.URL, "/v1/repos/demo/refs/main", "tok"); got != http.StatusNotFound {
		t.Fatalf("authorized ref = %d", got)
	}

	lines := strings.Split(strings.TrimSpace(log.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("logged %d lines:\n%s", len(lines), log.String())
	}
	if !strings.Contains(lines[0], "GET /v1/repos/demo/refs/main 401 ") {
		t.Errorf("first line = %q", lines[0])
	}
	if !strings.Contains(lines[1], "GET /v1/repos/demo/refs/main 404 ") {
		t.Errorf("second line = %q", lines[1])
	}
	if strings.Contains(log.String(), "/v1/health") {
		t.Errorf("health check was logged:\n%s", log.String())
	}
}

func TestAuditJSONLines(t *testing.T) {
	srv, err := New("test", t.TempDir(), "tok", "")
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	var log bytes.Buffer
	srv.SetAudit(&log)
	srv.SetAuditJSON()
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	if got := getWithToken(t, ts.URL, "/v1/health", ""); got != http.StatusOK {
		t.Fatalf("health = %d", got)
	}
	if got := getWithToken(t, ts.URL, "/v1/repos/demo/refs/main", "tok"); got != http.StatusNotFound {
		t.Fatalf("authorized ref = %d", got)
	}

	lines := strings.Split(strings.TrimSpace(log.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("logged %d lines:\n%s", len(lines), log.String())
	}
	var entry struct {
		Time       string `json:"time"`
		Remote     string `json:"remote"`
		Method     string `json:"method"`
		Path       string `json:"path"`
		Status     int    `json:"status"`
		DurationNS int64  `json:"duration_ns"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &entry); err != nil {
		t.Fatalf("decode audit line %q: %v", lines[0], err)
	}
	if entry.Method != "GET" || entry.Path != "/v1/repos/demo/refs/main" ||
		entry.Status != http.StatusNotFound || entry.Time == "" || entry.Remote == "" ||
		entry.DurationNS < 0 {
		t.Errorf("audit entry = %+v", entry)
	}
	if strings.Contains(log.String(), "/v1/health") {
		t.Errorf("health check was logged:\n%s", log.String())
	}
}
