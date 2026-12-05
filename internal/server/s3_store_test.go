package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/abrooka/tome/internal/storage"
	"github.com/abrooka/tome/internal/storage/s3"
	"github.com/abrooka/tome/internal/storage/s3/s3test"
)

func newS3Fixture(t *testing.T) (*fixture, *s3test.Server) {
	t.Helper()
	fake := s3test.New("assets")
	ts := httptest.NewServer(fake)
	t.Cleanup(ts.Close)
	f := newFixtureWith(t, "", func(repoID, _ string) (storage.Store, error) {
		return s3.New(s3.Config{
			Endpoint:  ts.URL,
			Region:    "us-east-1",
			Bucket:    "assets",
			Prefix:    "tome/" + repoID,
			AccessKey: "key",
			SecretKey: "secret",
			PathStyle: true,
		})
	})
	return f, fake
}

func TestS3BackedObjects(t *testing.T) {
	f, fake := newS3Fixture(t)

	data := []byte("alpha")
	hash := hashOf(data)
	f.expect(f.putObject(hash, data), http.StatusOK)
	if got := f.expect(f.do("GET", "/v1/repos/demo/objects/"+hash, nil), http.StatusOK); string(got) != "alpha" {
		t.Fatalf("object = %q", got)
	}

	key := "tome/demo/objects/" + hash[:2] + "/" + hash
	if got, ok := fake.Object(key); !ok || string(got) != "alpha" {
		t.Errorf("bucket object %s = %q, %v", key, got, ok)
	}
}

func TestS3BackedRepoDelete(t *testing.T) {
	f, fake := newS3Fixture(t)

	data := []byte("beta")
	hash := hashOf(data)
	f.expect(f.putObject(hash, data), http.StatusOK)

	f.expect(f.do(http.MethodDelete, "/v1/repos/demo", nil), http.StatusOK)

	key := "tome/demo/objects/" + hash[:2] + "/" + hash
	if _, ok := fake.Object(key); ok {
		t.Error("object survived repository deletion")
	}
	f.expect(f.do("GET", "/v1/repos/demo/objects/"+hash, nil), http.StatusNotFound)
}

func TestS3BackedGC(t *testing.T) {
	f, fake := newS3Fixture(t)

	tracked := []byte("tracked")
	f.publish(t, "", map[string][]byte{"a.txt": tracked}, 0)
	orphan := []byte("orphan")
	orphanHash := hashOf(orphan)
	f.expect(f.putObject(orphanHash, orphan), http.StatusOK)

	result := f.gc(false, zero())
	if result.Objects != 1 {
		t.Fatalf("gc = %+v", result)
	}

	if _, ok := fake.Object("tome/demo/objects/" + orphanHash[:2] + "/" + orphanHash); ok {
		t.Error("orphan still in bucket")
	}
	trackedHash := hashOf(tracked)
	if _, ok := fake.Object("tome/demo/objects/" + trackedHash[:2] + "/" + trackedHash); !ok {
		t.Error("tracked object was removed")
	}
}
