package repo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/abrooka/tome/internal/config"
	"github.com/abrooka/tome/internal/hash"
	"github.com/abrooka/tome/internal/server"
)

func newServerWorktree(t *testing.T, endpoint, repoID, token string) (*Repo, string) {
	t.Helper()
	dir := t.TempDir()
	for _, sub := range []string{"objects", "tmp"} {
		if err := os.MkdirAll(filepath.Join(dir, ".tome", sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cfg := config.Default(config.ModeServer, "")
	cfg.Remote.Endpoint = endpoint
	cfg.Remote.Repo = repoID
	cfg.Remote.Token = token
	cfg.Author.Name = "Tester"
	if err := config.Save(filepath.Join(dir, ".tome", "config.toml"), cfg); err != nil {
		t.Fatal(err)
	}
	r, err := Open(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r, dir
}

func serverWriteFile(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func serverReadFile(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return string(data)
}

func TestFetchRejectsIncompatibleServerFormat(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/health" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"status":"ok","version":"future","format":99}`))
	}))
	defer ts.Close()

	ctx := context.Background()
	r, _ := newServerWorktree(t, ts.URL, "demo", "token")
	if _, err := r.Fetch(ctx); err == nil || !strings.Contains(err.Error(), "storage format 99") {
		t.Errorf("fetch error = %v, want a format rejection", err)
	}
	if _, err := r.Push(ctx); err == nil || !strings.Contains(err.Error(), "storage format 99") {
		t.Errorf("push error = %v, want a format rejection", err)
	}
}

func TestServerModePushAndPull(t *testing.T) {
	srv, err := server.New("test", t.TempDir(), "token", "")
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	ctx := context.Background()
	a, aDir := newServerWorktree(t, ts.URL, "demo", "token")
	serverWriteFile(t, aDir, "a.txt", "alpha")
	if _, err := a.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	result, err := a.Push(ctx)
	if err != nil {
		t.Fatalf("push: %v", err)
	}
	if result.Pushed != 1 {
		t.Fatalf("pushed = %d", result.Pushed)
	}
	again, err := a.Push(ctx)
	if err != nil || !again.UpToDate {
		t.Fatalf("second push = %+v, %v", again, err)
	}

	b, bDir := newServerWorktree(t, ts.URL, "demo", "token")
	pulled, err := b.Pull(ctx, PullOptions{})
	if err != nil {
		t.Fatalf("pull: %v", err)
	}
	if pulled.UpToDate {
		t.Fatal("fresh clone reported up to date")
	}
	if got := serverReadFile(t, bDir, "a.txt"); got != "alpha" {
		t.Fatalf("a.txt = %q", got)
	}
	fetched, err := b.Fetch(ctx)
	if err != nil || !fetched.UpToDate {
		t.Fatalf("fetch = %+v, %v", fetched, err)
	}

	serverWriteFile(t, aDir, "a.txt", "beta")
	if _, err := a.Commit(ctx, "second", CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if _, err := a.Push(ctx); err != nil {
		t.Fatalf("push: %v", err)
	}

	pulled, err = b.Pull(ctx, PullOptions{})
	if err != nil {
		t.Fatalf("pull: %v", err)
	}
	if pulled.UpToDate {
		t.Fatal("pull after remote commit reported up to date")
	}
	if got := serverReadFile(t, bDir, "a.txt"); got != "beta" {
		t.Fatalf("a.txt = %q", got)
	}
}

func TestPullDryRunOnServer(t *testing.T) {
	srv, err := server.New("test", t.TempDir(), "token", "")
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	ctx := context.Background()
	a, aDir := newServerWorktree(t, ts.URL, "demo", "token")
	serverWriteFile(t, aDir, "a.txt", "alpha")
	serverWriteFile(t, aDir, "b.txt", "beta")
	if _, err := a.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if _, err := a.Push(ctx); err != nil {
		t.Fatalf("push: %v", err)
	}

	b, bDir := newServerWorktree(t, ts.URL, "demo", "token")
	plan, err := b.PullDryRun(ctx, false)
	if err != nil {
		t.Fatalf("PullDryRun: %v", err)
	}
	if plan.UpToDate || plan.Commits != 1 || plan.Files != 2 || len(plan.CommitHash) != 64 {
		t.Fatalf("plan = %+v, want 1 commit and 2 files", plan)
	}
	if _, err := os.Stat(filepath.Join(bDir, "a.txt")); !os.IsNotExist(err) {
		t.Fatalf("dry run created a.txt: %v", err)
	}
	if _, err := b.Pull(ctx, PullOptions{}); err != nil {
		t.Fatalf("pull: %v", err)
	}
	plan, err = b.PullDryRun(ctx, false)
	if err != nil {
		t.Fatalf("PullDryRun after pull: %v", err)
	}
	if !plan.UpToDate {
		t.Errorf("plan after pull = %+v, want up to date", plan)
	}
}

func TestServerModeRejectsDivergedBranches(t *testing.T) {
	srv, err := server.New("test", t.TempDir(), "", "")
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	ctx := context.Background()
	a, aDir := newServerWorktree(t, ts.URL, "demo", "")
	serverWriteFile(t, aDir, "a.txt", "alpha")
	if _, err := a.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if _, err := a.Push(ctx); err != nil {
		t.Fatalf("push: %v", err)
	}

	b, bDir := newServerWorktree(t, ts.URL, "demo", "")
	if _, err := b.Pull(ctx, PullOptions{}); err != nil {
		t.Fatalf("pull: %v", err)
	}

	// B commits without pulling A's next commit.
	serverWriteFile(t, bDir, "b.txt", "local")
	if _, err := b.Commit(ctx, "local work", CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	serverWriteFile(t, aDir, "a.txt", "bravo")
	if _, err := a.Commit(ctx, "remote work", CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if _, err := a.Push(ctx); err != nil {
		t.Fatalf("push: %v", err)
	}

	if _, err := b.Pull(ctx, PullOptions{}); err == nil ||
		!strings.Contains(err.Error(), "has commits the server does not") {
		t.Fatalf("pull error = %v", err)
	}
	if _, err := b.Push(ctx); err == nil ||
		!strings.Contains(err.Error(), "run tome pull first") {
		t.Fatalf("push error = %v", err)
	}
}

func TestServerModeGuards(t *testing.T) {
	srv, err := server.New("test", t.TempDir(), "", "")
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	r, _ := newServerWorktree(t, ts.URL, "demo", "")
	if _, err := r.GC(context.Background(), GCOptions{}); err == nil ||
		!strings.Contains(err.Error(), "gc runs on the server") {
		t.Fatalf("gc error = %v", err)
	}
	if _, err := r.Fetch(context.Background()); !errors.Is(err, ErrRemoteBranchMissing) {
		t.Fatalf("fetch error = %v", err)
	}
}

func TestLocalModeFetchAndPushRejected(t *testing.T) {
	r := newTestRepo(t)
	if _, err := r.Fetch(context.Background()); err == nil ||
		!strings.Contains(err.Error(), "requires server mode") {
		t.Fatalf("fetch error = %v", err)
	}
	if _, err := r.Push(context.Background()); err == nil ||
		!strings.Contains(err.Error(), "requires server mode") {
		t.Fatalf("push error = %v", err)
	}
}

func TestServerModeCommitStagesObjects(t *testing.T) {
	storageRoot := t.TempDir()
	srv, err := server.New("test", storageRoot, "", "")
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	ctx := context.Background()
	a, aDir := newServerWorktree(t, ts.URL, "demo", "")
	serverWriteFile(t, aDir, "a.txt", "alpha")
	if _, err := a.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}

	sum := hash.Bytes([]byte("alpha"))
	serverPath := filepath.Join(storageRoot, "demo", "objects", sum[:2], sum)
	if _, err := os.Stat(serverPath); !os.IsNotExist(err) {
		t.Fatalf("object reached the server before push: %v", err)
	}
	cachePath := filepath.Join(aDir, ".tome", "objects", sum[:2], sum)
	if _, err := os.Stat(cachePath); err != nil {
		t.Fatalf("object not staged in the cache: %v", err)
	}

	var uploads []UploadProgress
	a.UploadProgress = func(p UploadProgress) { uploads = append(uploads, p) }
	result, err := a.Push(ctx)
	if err != nil {
		t.Fatalf("push: %v", err)
	}
	if result.Uploaded != 1 {
		t.Errorf("uploaded = %d, want 1", result.Uploaded)
	}
	if len(uploads) != 1 || uploads[0].Object != sum || uploads[0].Objects != 1 || uploads[0].Bytes != 5 {
		t.Errorf("upload progress = %+v", uploads)
	}
	if _, err := os.Stat(serverPath); err != nil {
		t.Fatalf("push did not upload the object: %v", err)
	}

	b, bDir := newServerWorktree(t, ts.URL, "demo", "")
	if _, err := b.Pull(ctx, PullOptions{}); err != nil {
		t.Fatalf("pull: %v", err)
	}
	if got := serverReadFile(t, bDir, "a.txt"); got != "alpha" {
		t.Errorf("a.txt = %q", got)
	}
}

func TestServerModeOfflineCommit(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close()

	ctx := context.Background()
	a, aDir := newServerWorktree(t, "http://"+addr, "demo", "")
	serverWriteFile(t, aDir, "offline.txt", "queued")
	if _, err := a.Commit(ctx, "offline", CommitOptions{}); err != nil {
		t.Fatalf("offline commit: %v", err)
	}

	sum := hash.Bytes([]byte("queued"))
	if _, err := os.Stat(filepath.Join(aDir, ".tome", "objects", sum[:2], sum)); err != nil {
		t.Fatalf("offline commit did not stage the object: %v", err)
	}
	expectChanges(t, status(t, a), nil)

	if _, err := a.Push(ctx); err == nil {
		t.Fatal("push to an unreachable server succeeded")
	}
}

func TestServerModePushRequiresCachedObjects(t *testing.T) {
	srv, err := server.New("test", t.TempDir(), "", "")
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	ctx := context.Background()
	a, aDir := newServerWorktree(t, ts.URL, "demo", "")
	serverWriteFile(t, aDir, "a.txt", "alpha")
	if _, err := a.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}

	sum := hash.Bytes([]byte("alpha"))
	if err := os.Remove(filepath.Join(aDir, ".tome", "objects", sum[:2], sum)); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Push(ctx); err == nil || !strings.Contains(err.Error(), "not in the local cache") {
		t.Fatalf("push error = %v", err)
	}
}

func TestVerifyRemoteUsesServerAudit(t *testing.T) {
	srv, err := server.New("test", t.TempDir(), "", "")
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	ctx := context.Background()
	a, aDir := newServerWorktree(t, ts.URL, "demo", "")
	serverWriteFile(t, aDir, "a.txt", "alpha")
	if _, err := a.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if _, err := a.Push(ctx); err != nil {
		t.Fatalf("push: %v", err)
	}

	b, _ := newServerWorktree(t, ts.URL, "demo", "")
	tracked := &trackingStore{Store: b.store}
	b.store = tracked

	report, err := b.VerifyRemote(ctx)
	if err != nil {
		t.Fatalf("VerifyRemote: %v", err)
	}
	if report.Files != 1 || len(report.Issues) != 0 {
		t.Errorf("report = %+v, want one clean file", report)
	}
	if _, getPeak := tracked.peaks(); getPeak != 0 {
		t.Errorf("client downloaded %d objects during verify, want none", getPeak)
	}
}

func TestPushDryRunReportsWithoutUploading(t *testing.T) {
	srv, err := server.New("test", t.TempDir(), "token", "")
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	ctx := context.Background()
	a, aDir := newServerWorktree(t, ts.URL, "demo", "token")
	serverWriteFile(t, aDir, "a.txt", "alpha")
	if _, err := a.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}

	plan, err := a.PushDryRun(ctx)
	if err != nil {
		t.Fatalf("push dry-run: %v", err)
	}
	if plan.UpToDate || plan.Commits != 1 || plan.Objects != 1 || plan.ObjectBytes != 5 ||
		len(plan.CommitHash) != 64 {
		t.Fatalf("plan = %+v", plan)
	}
	if _, err := a.Fetch(ctx); !errors.Is(err, ErrRemoteBranchMissing) {
		t.Fatalf("fetch after dry run = %v, want the branch to be absent", err)
	}

	result, err := a.Push(ctx)
	if err != nil {
		t.Fatalf("push: %v", err)
	}
	if result.Uploaded != 1 || result.Pushed != 1 {
		t.Fatalf("push = %+v, want the dry run to have uploaded nothing", result)
	}

	plan, err = a.PushDryRun(ctx)
	if err != nil {
		t.Fatalf("push dry-run after push: %v", err)
	}
	if !plan.UpToDate || plan.Commits != 0 || plan.Objects != 0 {
		t.Fatalf("plan after push = %+v", plan)
	}

	serverWriteFile(t, aDir, "b.txt", "beta")
	if _, err := a.Commit(ctx, "second", CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	plan, err = a.PushDryRun(ctx)
	if err != nil {
		t.Fatalf("push dry-run for second commit: %v", err)
	}
	if plan.Commits != 1 || plan.Objects != 1 || plan.ObjectBytes != 4 {
		t.Fatalf("second plan = %+v", plan)
	}
}

func TestFetchReportsProgress(t *testing.T) {
	storageRoot := t.TempDir()
	srv, err := server.New("test", storageRoot, "", "")
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	ctx := context.Background()
	a, aDir := newServerWorktree(t, ts.URL, "demo", "")
	serverWriteFile(t, aDir, "a.txt", "alpha")
	first, err := a.Commit(ctx, "first", CommitOptions{})
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	serverWriteFile(t, aDir, "a.txt", "beta")
	second, err := a.Commit(ctx, "second", CommitOptions{})
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	if _, err := a.Push(ctx); err != nil {
		t.Fatalf("push: %v", err)
	}

	b, _ := newServerWorktree(t, ts.URL, "demo", "")
	var updates []FetchProgress
	b.FetchProgress = func(p FetchProgress) { updates = append(updates, p) }
	result, err := b.Fetch(ctx)
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if result.UpToDate {
		t.Fatal("fresh fetch reported up to date")
	}
	if len(updates) != 2 || updates[0].Commit != second || updates[0].Commits != 1 ||
		updates[1].Commit != first || updates[1].Commits != 2 {
		t.Fatalf("fetch progress = %+v", updates)
	}
}

func TestRemoteGCReportsProgress(t *testing.T) {
	storageRoot := t.TempDir()
	srv, err := server.New("test", storageRoot, "", "")
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	ctx := context.Background()
	r, dir := newServerWorktree(t, ts.URL, "demo", "")
	serverWriteFile(t, dir, "a.txt", "alpha")
	if _, err := r.Commit(ctx, "first", CommitOptions{}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if _, err := r.Push(ctx); err != nil {
		t.Fatalf("push: %v", err)
	}

	// An old object no commit references is garbage the server may delete.
	orphan := []byte("orphan")
	sum := sha256.Sum256(orphan)
	hash := hex.EncodeToString(sum[:])
	path := filepath.Join(storageRoot, "demo", "objects", hash[:2], hash)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, orphan, 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}

	var events []GCProgress
	r.GCProgress = func(p GCProgress) { events = append(events, p) }
	result, err := r.RemoteGC(ctx, false)
	if err != nil {
		t.Fatalf("remote gc: %v", err)
	}
	if result.Objects != 1 || result.ObjectBytes != int64(len(orphan)) {
		t.Fatalf("remote gc = %+v", result)
	}
	var sawObjects, sawMetadata bool
	for _, event := range events {
		switch event.Stage {
		case "objects":
			sawObjects = true
			if event.Objects != 1 || event.Total != 1 || event.Bytes != int64(len(orphan)) {
				t.Errorf("objects progress = %+v", event)
			}
		case "metadata":
			sawMetadata = true
		default:
			t.Errorf("unexpected stage %q", event.Stage)
		}
	}
	if !sawObjects || !sawMetadata {
		t.Fatalf("gc progress = %+v", events)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("orphan object still exists")
	}
}
