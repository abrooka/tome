package remote

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestVerifyRepo(t *testing.T) {
	var path string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.Method + " " + r.URL.Path
		_, _ = w.Write([]byte(`{"files":2,"chunks":3,"objects":5,"issues":[{"object":"abc","problem":"hash mismatch"}]}`))
	}))
	defer ts.Close()

	report, err := New(ts.URL, "demo", "").VerifyRepo(context.Background())
	if err != nil {
		t.Fatalf("VerifyRepo: %v", err)
	}
	if path != "POST /v1/repos/demo/verify" {
		t.Errorf("request = %q", path)
	}
	if report.Files != 2 || report.Chunks != 3 || report.Objects != 5 {
		t.Errorf("report = %+v", report)
	}
	if len(report.Issues) != 1 || report.Issues[0].Problem != "hash mismatch" {
		t.Errorf("issues = %+v", report.Issues)
	}
}

func TestHealth(t *testing.T) {
	var gotToken string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/health" {
			http.NotFound(w, r)
			return
		}
		gotToken = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"status":"ok","version":"v1.2.3","format":2}`))
	}))
	defer ts.Close()

	health, err := New(ts.URL, "demo", "secret").Health(context.Background())
	if err != nil {
		t.Fatalf("Health: %v", err)
	}
	if health.Version != "v1.2.3" || health.Format != 2 {
		t.Errorf("health = %+v", health)
	}
	if gotToken != "Bearer secret" {
		t.Errorf("authorization = %q", gotToken)
	}
}

func TestPutObjectEmptySendsContentLength(t *testing.T) {
	const emptyHash = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	var contentLength int64
	var body []byte
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/v1/repos/demo/objects/"+emptyHash {
			http.NotFound(w, r)
			return
		}
		contentLength = r.ContentLength
		body, _ = io.ReadAll(r.Body)
		_, _ = w.Write([]byte(`{"status":"stored"}`))
	}))
	defer ts.Close()

	if err := New(ts.URL, "demo", "").PutObject(context.Background(), emptyHash, strings.NewReader(""), 0); err != nil {
		t.Fatalf("PutObject: %v", err)
	}
	if contentLength != 0 {
		t.Errorf("content length = %d, want 0", contentLength)
	}
	if len(body) != 0 {
		t.Errorf("body = %q, want empty", body)
	}
}
