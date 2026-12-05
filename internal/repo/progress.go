package repo

import "io"

// Progress reports checkout work finished so far. Path names the file last
// written or deleted, Files counts the files finished, Total is how many files
// the operation will write or delete, and Bytes counts the bytes written.
type Progress struct {
	Path  string
	Files int
	Total int
	Bytes int64
}

// ProgressFunc receives checkout updates. A nil func disables reporting.
type ProgressFunc func(Progress)

// progressStep is how many bytes separate two mid-file reports.
const progressStep = 64 << 20

// progressTracker accumulates one checkout's counters and reports them at
// file boundaries and every progressStep bytes.
type progressTracker struct {
	fn    ProgressFunc
	files int
	total int
	bytes int64
	next  int64
}

func newProgressTracker(fn ProgressFunc, total int) *progressTracker {
	return &progressTracker{fn: fn, total: total, next: progressStep}
}

func (t *progressTracker) written(path string, n int64) {
	if t == nil {
		return
	}
	t.bytes += n
	for t.fn != nil && t.bytes >= t.next {
		t.fn(Progress{Path: path, Files: t.files, Total: t.total, Bytes: t.bytes})
		t.next += progressStep
	}
}

func (t *progressTracker) done(path string) {
	if t == nil {
		return
	}
	t.files++
	if t.fn != nil {
		t.fn(Progress{Path: path, Files: t.files, Total: t.total, Bytes: t.bytes})
	}
}

// writer wraps w so bytes written through it reach the tracker. A nil tracker
// returns w unchanged.
func (t *progressTracker) writer(w io.Writer, path string) io.Writer {
	if t == nil || t.fn == nil {
		return w
	}
	return &progressWriter{w: w, tracker: t, path: path}
}

type progressWriter struct {
	w       io.Writer
	tracker *progressTracker
	path    string
}

func (p *progressWriter) Write(b []byte) (int, error) {
	n, err := p.w.Write(b)
	if n > 0 {
		p.tracker.written(p.path, int64(n))
	}
	return n, err
}

// reader wraps r so bytes read through it reach the tracker. A nil tracker
// returns r unchanged.
func (t *progressTracker) reader(r io.Reader, path string) io.Reader {
	if t == nil || t.fn == nil {
		return r
	}
	return &progressReader{r: r, tracker: t, path: path}
}

type progressReader struct {
	r       io.Reader
	tracker *progressTracker
	path    string
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	if n > 0 {
		p.tracker.written(p.path, int64(n))
	}
	return n, err
}

// UploadProgress reports push uploads finished so far. Object names the
// object just uploaded, Objects counts uploads and Bytes counts object bytes.
type UploadProgress struct {
	Object  string
	Objects int
	Bytes   int64
}

// UploadProgressFunc receives push upload updates. A nil func disables them.
type UploadProgressFunc func(UploadProgress)

// uploadTracker counts uploaded objects and reports each finished upload.
type uploadTracker struct {
	fn      UploadProgressFunc
	objects int
	bytes   int64
}

func newUploadTracker(fn UploadProgressFunc) *uploadTracker {
	return &uploadTracker{fn: fn}
}

func (t *uploadTracker) done(object string, size int64) {
	if t == nil {
		return
	}
	t.objects++
	t.bytes += size
	if t.fn != nil {
		t.fn(UploadProgress{Object: object, Objects: t.objects, Bytes: t.bytes})
	}
}

// FetchProgress reports commit metadata downloads finished so far. Commit
// names the commit just stored and Commits counts them.
type FetchProgress struct {
	Commit  string
	Commits int
}

// FetchProgressFunc receives fetch updates. A nil func disables them.
type FetchProgressFunc func(FetchProgress)

// VerifyProgress reports cached objects rehashed so far. Object names the
// object just checked and Objects counts the objects checked.
type VerifyProgress struct {
	Object  string
	Objects int
}

// VerifyProgressFunc receives local verify updates. A nil func disables them.
type VerifyProgressFunc func(VerifyProgress)

// CommitProgress reports snapshot files stored so far. Path names the file
// just stored, Files counts the files stored, Total is how many files the
// snapshot holds, and Bytes counts the file bytes staged.
type CommitProgress struct {
	Path  string
	Files int
	Total int
	Bytes int64
}

// CommitProgressFunc receives commit updates. A nil func disables them.
type CommitProgressFunc func(CommitProgress)

// commitTracker counts staged files and reports each finished file.
type commitTracker struct {
	fn    CommitProgressFunc
	files int
	total int
	bytes int64
}

func newCommitTracker(fn CommitProgressFunc, total int) *commitTracker {
	return &commitTracker{fn: fn, total: total}
}

func (t *commitTracker) done(path string, size int64) {
	if t == nil {
		return
	}
	t.files++
	t.bytes += size
	if t.fn != nil {
		t.fn(CommitProgress{Path: path, Files: t.files, Total: t.total, Bytes: t.bytes})
	}
}

// MigrateProgress reports remote objects copied so far. Object names the
// object just processed, Objects counts the objects processed, Total is how
// many the remote holds, and Bytes counts the bytes copied (objects already
// present add nothing).
type MigrateProgress struct {
	Object  string
	Objects int
	Total   int
	Bytes   int64
}

// MigrateProgressFunc receives migration updates. A nil func disables them.
type MigrateProgressFunc func(MigrateProgress)

// migrateTracker counts processed objects and reports each one.
type migrateTracker struct {
	fn      MigrateProgressFunc
	objects int
	total   int
	bytes   int64
}

func newMigrateTracker(fn MigrateProgressFunc, total int) *migrateTracker {
	return &migrateTracker{fn: fn, total: total}
}

func (t *migrateTracker) done(object string, copied int64) {
	if t == nil {
		return
	}
	t.objects++
	t.bytes += copied
	if t.fn != nil {
		t.fn(MigrateProgress{Object: object, Objects: t.objects, Total: t.total, Bytes: t.bytes})
	}
}

// GCProgress reports garbage collection work finished. Stage is "metadata"
// after the unreachable commits, manifests and files are pruned, "objects"
// after each storage object is deleted, or "cache" after each unreferenced
// cached object is evicted. Server-mode gc reports the first two stages from
// the server's stream. Commits, Manifests and Files count pruned metadata;
// Objects counts deleted or evicted objects, Total is how many that stage will
// process and Bytes counts the bytes removed.
type GCProgress struct {
	Stage     string
	Commits   int
	Manifests int
	Files     int
	Objects   int
	Total     int
	Bytes     int64
}

// GCProgressFunc receives gc updates. A nil func disables them.
type GCProgressFunc func(GCProgress)

// gcTracker counts pruned metadata and deleted objects.
type gcTracker struct {
	fn        GCProgressFunc
	commits   int
	manifests int
	files     int
	objects   int
	total     int
	bytes     int64
}

func newGCTracker(fn GCProgressFunc, total int) *gcTracker {
	return &gcTracker{fn: fn, total: total}
}

func (t *gcTracker) metadata(commits, manifests, files int) {
	if t == nil {
		return
	}
	t.commits, t.manifests, t.files = commits, manifests, files
	if t.fn != nil {
		t.fn(GCProgress{
			Stage:     "metadata",
			Commits:   t.commits,
			Manifests: t.manifests,
			Files:     t.files,
			Objects:   t.objects,
			Total:     t.total,
			Bytes:     t.bytes,
		})
	}
}

func (t *gcTracker) deleted(size int64) {
	if t == nil {
		return
	}
	t.objects++
	t.bytes += size
	if t.fn != nil {
		t.fn(GCProgress{
			Stage:     "objects",
			Commits:   t.commits,
			Manifests: t.manifests,
			Files:     t.files,
			Objects:   t.objects,
			Total:     t.total,
			Bytes:     t.bytes,
		})
	}
}

// cacheTracker counts evicted cache entries and reports each one, tagged as
// the "cache" stage of gc progress.
type cacheTracker struct {
	fn      GCProgressFunc
	entries int
	total   int
	bytes   int64
}

func newCacheTracker(fn GCProgressFunc, total int) *cacheTracker {
	return &cacheTracker{fn: fn, total: total}
}

func (t *cacheTracker) evicted(size int64) {
	if t == nil {
		return
	}
	t.entries++
	t.bytes += size
	if t.fn != nil {
		t.fn(GCProgress{Stage: "cache", Objects: t.entries, Total: t.total, Bytes: t.bytes})
	}
}

// RebaseProgress reports replay work finished. Commit names the local commit
// just replayed, Commits counts the commits replayed and Total is how many
// the rebase will replay.
type RebaseProgress struct {
	Commit  string
	Commits int
	Total   int
}

// RebaseProgressFunc receives rebase updates. A nil func disables them.
type RebaseProgressFunc func(RebaseProgress)

// rebaseTracker counts replayed commits and reports each one.
type rebaseTracker struct {
	fn      RebaseProgressFunc
	commits int
	total   int
}

func newRebaseTracker(fn RebaseProgressFunc, total int) *rebaseTracker {
	return &rebaseTracker{fn: fn, total: total}
}

func (t *rebaseTracker) done(commit string) {
	if t == nil {
		return
	}
	t.commits++
	if t.fn != nil {
		t.fn(RebaseProgress{Commit: commit, Commits: t.commits, Total: t.total})
	}
}
