package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newQuotaServer(t *testing.T, q Quota) string {
	t.Helper()
	srv, err := New("test", t.TempDir(), "", "")
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	srv.SetQuota(q)
	t.Cleanup(func() { _ = srv.Close() })
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts.URL
}

func putObject(t *testing.T, base, content string) *http.Response {
	t.Helper()
	sum := sha256.Sum256([]byte(content))
	resp, err := http.NewRequest(http.MethodPut,
		base+"/v1/repos/demo/objects/"+hex.EncodeToString(sum[:]), bytes.NewReader([]byte(content)))
	if err != nil {
		t.Fatal(err)
	}
	out, err := http.DefaultClient.Do(resp)
	if err != nil {
		t.Fatalf("put object: %v", err)
	}
	t.Cleanup(func() { _ = out.Body.Close() })
	return out
}

func TestUploadsRespectObjectQuota(t *testing.T) {
	base := newQuotaServer(t, Quota{Objects: 1})

	if resp := putObject(t, base, "first"); resp.StatusCode != http.StatusOK {
		t.Fatalf("first upload status = %d", resp.StatusCode)
	}
	resp := putObject(t, base, "second")
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusRequestEntityTooLarge ||
		!strings.Contains(string(data), "object limit 1") {
		t.Fatalf("second upload = %d %s, want 413 quota error", resp.StatusCode, data)
	}
	if resp := putObject(t, base, "first"); resp.StatusCode != http.StatusOK {
		t.Errorf("re-upload of an existing object status = %d", resp.StatusCode)
	}
}

func TestUploadsRespectByteQuota(t *testing.T) {
	base := newQuotaServer(t, Quota{Bytes: 5})

	if resp := putObject(t, base, "12345"); resp.StatusCode != http.StatusOK {
		t.Fatalf("upload within quota status = %d", resp.StatusCode)
	}
	resp := putObject(t, base, "123456")
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusRequestEntityTooLarge ||
		!strings.Contains(string(data), "byte limit 5") {
		t.Fatalf("upload over quota = %d %s, want 413 quota error", resp.StatusCode, data)
	}
}

func TestFailedUploadReleasesQuota(t *testing.T) {
	base := newQuotaServer(t, Quota{Bytes: 5})
	sum := sha256.Sum256([]byte("12345"))
	hash := hex.EncodeToString(sum[:])

	resp, err := http.NewRequest(http.MethodPut, base+"/v1/repos/demo/objects/"+hash,
		bytes.NewReader([]byte("XXXXX")))
	if err != nil {
		t.Fatal(err)
	}
	bad, err := http.DefaultClient.Do(resp)
	if err != nil {
		t.Fatal(err)
	}
	_ = bad.Body.Close()
	if bad.StatusCode != http.StatusBadRequest {
		t.Fatalf("mismatched upload status = %d, want 400", bad.StatusCode)
	}

	if resp := putObject(t, base, "12345"); resp.StatusCode != http.StatusOK {
		t.Errorf("upload after a failed one status = %d, want quota released", resp.StatusCode)
	}
}
