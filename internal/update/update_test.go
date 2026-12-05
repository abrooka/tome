package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestAssetName(t *testing.T) {
	cases := []struct {
		version, goos, goarch, want string
	}{
		{"0.1.0", "linux", "amd64", "tome_0.1.0_linux_amd64.tar.gz"},
		{"0.1.0-alpha.1", "windows", "arm64", "tome_0.1.0-alpha.1_windows_arm64.zip"},
		{"0.1.0", "darwin", "arm64", "tome_0.1.0_darwin_arm64.tar.gz"},
	}
	for _, c := range cases {
		if got := AssetName(c.version, c.goos, c.goarch); got != c.want {
			t.Errorf("AssetName(%q, %q, %q) = %q, want %q", c.version, c.goos, c.goarch, got, c.want)
		}
	}
}

func TestLatestStableSkipsPrerelease(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/abrooka/tome/releases" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode([]Release{
			{TagName: "v0.2.0-alpha.1", Prerelease: true},
			{TagName: "v0.2.0", Prerelease: false},
		})
	}))
	defer server.Close()

	release, err := Latest(context.Background(), Options{APIBase: server.URL, Client: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	if release.TagName != "v0.2.0" {
		t.Fatalf("tag = %q, want v0.2.0", release.TagName)
	}

	release, err = Latest(context.Background(), Options{APIBase: server.URL, Client: server.Client(), Prerelease: true})
	if err != nil {
		t.Fatal(err)
	}
	if release.TagName != "v0.2.0-alpha.1" {
		t.Fatalf("prerelease tag = %q, want v0.2.0-alpha.1", release.TagName)
	}
}

func TestInstallVerifiesChecksum(t *testing.T) {
	body := []byte("new tome binary")
	archive := tarGz(t, "tome", body)
	sum := sha256.Sum256(archive)
	name := "tome_0.2.0_linux_amd64.tar.gz"

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/archive":
			_, _ = w.Write(archive)
		case "/checksums":
			fmt.Fprintf(w, "%s  %s\n", hex.EncodeToString(sum[:]), name)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	target := filepath.Join(t.TempDir(), "tome")
	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	release := &Release{
		TagName: "v0.2.0",
		Assets: []Asset{
			{Name: name, URL: server.URL + "/archive"},
			{Name: "checksums.txt", URL: server.URL + "/checksums"},
		},
	}
	opts := Options{GOOS: "linux", GOARCH: "amd64", Target: target, Client: server.Client()}
	if err := Install(context.Background(), opts, release); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, body) {
		t.Fatalf("target = %q, want %q", got, body)
	}
}

func TestInstallRejectsBadChecksum(t *testing.T) {
	archive := tarGz(t, "tome", []byte("binary"))
	name := "tome_0.2.0_linux_amd64.tar.gz"

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/archive":
			_, _ = w.Write(archive)
		case "/checksums":
			fmt.Fprintf(w, "%s  %s\n", "deadbeef", name)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	target := filepath.Join(t.TempDir(), "tome")
	release := &Release{
		TagName: "v0.2.0",
		Assets: []Asset{
			{Name: name, URL: server.URL + "/archive"},
			{Name: "checksums.txt", URL: server.URL + "/checksums"},
		},
	}
	opts := Options{GOOS: "linux", GOARCH: "amd64", Target: target, Client: server.Client()}
	if err := Install(context.Background(), opts, release); err == nil {
		t.Fatal("Install accepted a bad checksum")
	}
}

func tarGz(t *testing.T, name string, body []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
