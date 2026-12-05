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
