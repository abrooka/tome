package repo

import (
	"context"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/abrooka/tome/internal/server"
	"github.com/abrooka/tome/internal/storage"
)

// trackingStore records the peak number of concurrent Get or Put calls.
type trackingStore struct {
	storage.Store
	putDelay time.Duration
	getDelay time.Duration

	mu        sync.Mutex
	putActive int
	putPeak   int
	getActive int
	getPeak   int
}

func (s *trackingStore) Put(ctx context.Context, key string, r io.Reader, size int64) error {
	s.mu.Lock()
	s.putActive++
	if s.putActive > s.putPeak {
		s.putPeak = s.putActive
	}
	s.mu.Unlock()

	time.Sleep(s.putDelay)
	err := s.Store.Put(ctx, key, r, size)

	s.mu.Lock()
	s.putActive--
	s.mu.Unlock()
	return err
}

func (s *trackingStore) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	s.mu.Lock()
	s.getActive++
	if s.getActive > s.getPeak {
		s.getPeak = s.getActive
	}
	s.mu.Unlock()

	time.Sleep(s.getDelay)
	rc, err := s.Store.Get(ctx, key)

	s.mu.Lock()
	s.getActive--
	s.mu.Unlock()
	return rc, err
}

func (s *trackingStore) peaks() (int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.putPeak, s.getPeak
}

func TestCommitUploadsChunksConcurrently(t *testing.T) {
	r := newTestRepo(t)
	r.Config.Chunk.Threshold = 1
	r.Config.Chunk.Size = 4

	tracked := &trackingStore{Store: r.store, putDelay: 5 * time.Millisecond}
	r.store = tracked

	content := make([]byte, 32*4)
	for i := range content {
		content[i] = byte(i)
	}
	writeFile(t, r, "big.bin", string(content))
	if _, err := r.Commit(context.Background(), "chunked", CommitOptions{}); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	putPeak, _ := tracked.peaks()
	if putPeak < 2 {
		t.Errorf("peak concurrent uploads = %d, want at least 2", putPeak)
	}
}

func TestPullPrefetchesChunksConcurrently(t *testing.T) {
	srv, err := server.New("test", t.TempDir(), "", "")
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	ctx := context.Background()
	a, aDir := newServerWorktree(t, ts.URL, "demo", "")
	a.Config.Chunk.Threshold = 16
	a.Config.Chunk.Size = 16

	content := make([]byte, 64*16)
	for i := range content {
		content[i] = byte(i)
	}
	serverWriteFile(t, aDir, "big.bin", string(content))
	if _, err := a.Commit(ctx, "chunked", CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if _, err := a.Push(ctx); err != nil {
		t.Fatalf("push: %v", err)
	}

	b, bDir := newServerWorktree(t, ts.URL, "demo", "")
	tracked := &trackingStore{Store: b.store, getDelay: 2 * time.Millisecond}
	b.store = tracked
	if _, err := b.Pull(ctx, PullOptions{}); err != nil {
		t.Fatalf("pull: %v", err)
	}

	_, getPeak := tracked.peaks()
	if getPeak < 2 {
		t.Errorf("peak concurrent downloads = %d, want at least 2", getPeak)
	}
	data, err := os.ReadFile(filepath.Join(bDir, "big.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(content) {
		t.Error("pulled content differs")
	}
}
