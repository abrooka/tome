package s3

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/abrooka/tome/internal/storage/s3/s3test"
)

func newFakeS3(t *testing.T) (*s3test.Server, *httptest.Server) {
	t.Helper()
	fake := s3test.New("assets")
	ts := httptest.NewServer(fake)
	t.Cleanup(ts.Close)
	return fake, ts
}

func newStore(t *testing.T, endpoint, prefix string) *Store {
	t.Helper()
	store, err := New(Config{
		Endpoint:  endpoint,
		Region:    "us-east-1",
		Bucket:    "assets",
		Prefix:    prefix,
		AccessKey: "key",
		SecretKey: "secret",
		PathStyle: true,
	})
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	return store
}

func TestPutGetStatDelete(t *testing.T) {
	fake, ts := newFakeS3(t)
	store := newStore(t, ts.URL, "")
	ctx := context.Background()

	content := []byte("hello object")
	if err := store.Put(ctx, "objects/aa/hash", bytes.NewReader(content), int64(len(content))); err != nil {
		t.Fatalf("put: %v", err)
	}
	if got, ok := fake.Object("objects/aa/hash"); !ok || !bytes.Equal(got, content) {
		t.Errorf("stored = %q, %v", got, ok)
	}

	info, err := store.Stat(ctx, "objects/aa/hash")
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if info.Key != "objects/aa/hash" || info.Size != int64(len(content)) || info.ModTime.IsZero() {
		t.Errorf("stat = %+v", info)
	}

	rc, err := store.Get(ctx, "objects/aa/hash")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	got, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil || !bytes.Equal(got, content) {
		t.Errorf("get = %q, %v", got, err)
	}

	if err := store.Delete(ctx, "objects/aa/hash"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := store.Stat(ctx, "objects/aa/hash"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("stat after delete = %v", err)
	}
	if err := store.Delete(ctx, "objects/aa/hash"); err != nil {
		t.Errorf("second delete = %v", err)
	}
}

func TestMissingObject(t *testing.T) {
	_, ts := newFakeS3(t)
	store := newStore(t, ts.URL, "")
	ctx := context.Background()

	if _, err := store.Get(ctx, "objects/bb/missing"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("get missing = %v", err)
	}
	if _, err := store.Stat(ctx, "objects/bb/missing"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("stat missing = %v", err)
	}
}

func TestPrefixScopesObjects(t *testing.T) {
	fake, ts := newFakeS3(t)
	ctx := context.Background()
	first := newStore(t, ts.URL, "tome/one")
	second := newStore(t, ts.URL, "tome/two")

	if err := first.Put(ctx, "objects/aa/a", strings.NewReader("a"), 1); err != nil {
		t.Fatalf("put first: %v", err)
	}
	if err := second.Put(ctx, "objects/aa/b", strings.NewReader("bb"), 2); err != nil {
		t.Fatalf("put second: %v", err)
	}
	if _, ok := fake.Object("tome/one/objects/aa/a"); !ok {
		t.Error("first prefix not applied")
	}

	objects, err := first.List(ctx, "objects/")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(objects) != 1 || objects[0].Key != "objects/aa/a" || objects[0].Size != 1 {
		t.Errorf("list = %+v", objects)
	}
}

func TestPutRejectsInvalidKey(t *testing.T) {
	_, ts := newFakeS3(t)
	store := newStore(t, ts.URL, "")
	if err := store.Put(context.Background(), "../escape", strings.NewReader("x"), 1); err == nil {
		t.Error("put ../escape succeeded")
	}
}

func TestParseEndpoint(t *testing.T) {
	cases := []struct {
		in     string
		host   string
		secure bool
	}{
		{"s3.amazonaws.com", "s3.amazonaws.com", true},
		{"http://localhost:9000", "localhost:9000", false},
		{"https://cos.example.com", "cos.example.com", true},
	}
	for _, c := range cases {
		host, secure, err := parseEndpoint(c.in, false)
		if err != nil {
			t.Errorf("%s: %v", c.in, err)
			continue
		}
		if host != c.host || secure != c.secure {
			t.Errorf("%s = %s, %v", c.in, host, secure)
		}
	}
	if _, _, err := parseEndpoint("", false); err == nil {
		t.Error("empty endpoint accepted")
	}
	if _, _, err := parseEndpoint("http://", false); err == nil {
		t.Error("endpoint without host accepted")
	}
}
