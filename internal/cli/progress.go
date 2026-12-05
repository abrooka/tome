package cli

import (
	"fmt"
	"io"
	"os"
	"time"

	"github.com/abrooka/tome/internal/repo"
)

// progressInterval throttles checkout progress so a many-file checkout does
// not flood the terminal.
const progressInterval = 200 * time.Millisecond

// newProgressReporter adapts repo progress callbacks to one line per interval.
// A nil writer returns nil, which turns reporting off.
func newProgressReporter(w io.Writer, label string) repo.ProgressFunc {
	if !showProgress(w) {
		return nil
	}
	var last time.Time
	return func(p repo.Progress) {
		now := time.Now()
		// The final update (every file finished) always shows; the rest are
		// throttled so a many-file checkout stays readable.
		if !last.IsZero() && now.Sub(last) < progressInterval && p.Files < p.Total {
			return
		}
		last = now
		fmt.Fprintf(w, "%s %s: %d/%d files, %d bytes written\n",
			label, p.Path, p.Files, p.Total, p.Bytes)
	}
}

// showProgress reports whether w should receive progress lines. A file writer
// shows them only when it is a terminal, so redirected logs stay clean; other
// writers (tests, embedding programs) are assumed to want them.
func showProgress(w io.Writer) bool {
	if w == nil {
		return false
	}
	f, ok := w.(*os.File)
	if !ok {
		return true
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

// newUploadReporter adapts push upload callbacks to one throttled line each.
func newUploadReporter(w io.Writer) repo.UploadProgressFunc {
	if !showProgress(w) {
		return nil
	}
	var last time.Time
	return func(p repo.UploadProgress) {
		now := time.Now()
		if !last.IsZero() && now.Sub(last) < progressInterval {
			return
		}
		last = now
		fmt.Fprintf(w, "upload %d object%s, %d bytes sent\n",
			p.Objects, plural(p.Objects), p.Bytes)
	}
}

// newFetchReporter adapts fetch callbacks to one throttled line each.
func newFetchReporter(w io.Writer) repo.FetchProgressFunc {
	if !showProgress(w) {
		return nil
	}
	var last time.Time
	return func(p repo.FetchProgress) {
		now := time.Now()
		if !last.IsZero() && now.Sub(last) < progressInterval {
			return
		}
		last = now
		fmt.Fprintf(w, "fetched %d commit%s\n", p.Commits, plural(p.Commits))
	}
}

// newVerifyReporter adapts local verify callbacks to one throttled line each.
func newVerifyReporter(w io.Writer) repo.VerifyProgressFunc {
	if !showProgress(w) {
		return nil
	}
	var last time.Time
	return func(p repo.VerifyProgress) {
		now := time.Now()
		if !last.IsZero() && now.Sub(last) < progressInterval {
			return
		}
		last = now
		fmt.Fprintf(w, "verified %d cached object%s\n", p.Objects, plural(p.Objects))
	}
}

// newScanReporter adapts snapshot hashing callbacks to throttled lines. The
// last hashed file always reports.
func newScanReporter(w io.Writer) repo.ProgressFunc {
	if !showProgress(w) {
		return nil
	}
	var last time.Time
	return func(p repo.Progress) {
		now := time.Now()
		if !last.IsZero() && now.Sub(last) < progressInterval && p.Files < p.Total {
			return
		}
		last = now
		fmt.Fprintf(w, "scan %s: %d/%d files hashed, %d bytes hashed\n",
			p.Path, p.Files, p.Total, p.Bytes)
	}
}

// newCommitReporter adapts commit callbacks to throttled progress lines.
func newCommitReporter(w io.Writer) repo.CommitProgressFunc {
	if !showProgress(w) {
		return nil
	}
	var last time.Time
	return func(p repo.CommitProgress) {
		now := time.Now()
		if !last.IsZero() && now.Sub(last) < progressInterval && p.Files < p.Total {
			return
		}
		last = now
		fmt.Fprintf(w, "commit %s: %d/%d files, %d bytes staged\n",
			p.Path, p.Files, p.Total, p.Bytes)
	}
}

// streamStep is how many bytes separate two reports while a command streams
// one large object to its output.
var streamStep int64 = 64 << 20

// newStreamReporter wraps w so that every streamStep bytes written report the
// bytes streamed so far to progress. Progress is emitted only when progress is
// a terminal; otherwise w is returned unchanged.
func newStreamReporter(w, progress io.Writer, label string) io.Writer {
	if !showProgress(progress) {
		return w
	}
	return &streamReporter{w: w, progress: progress, label: label, next: streamStep}
}

type streamReporter struct {
	w        io.Writer
	progress io.Writer
	label    string
	n        int64
	next     int64
}

func (s *streamReporter) Write(p []byte) (int, error) {
	n, err := s.w.Write(p)
	s.n += int64(n)
	for s.n >= s.next {
		fmt.Fprintf(s.progress, "%s: %d bytes streamed\n", s.label, s.next)
		s.next += streamStep
	}
	return n, err
}

// newMigrateReporter adapts migration callbacks to throttled progress lines.
func newMigrateReporter(w io.Writer) repo.MigrateProgressFunc {
	if !showProgress(w) {
		return nil
	}
	var last time.Time
	return func(p repo.MigrateProgress) {
		now := time.Now()
		if !last.IsZero() && now.Sub(last) < progressInterval && p.Objects < p.Total {
			return
		}
		last = now
		fmt.Fprintf(w, "migrate %s: %d/%d objects, %d bytes copied\n",
			p.Object, p.Objects, p.Total, p.Bytes)
	}
}

// newGCReporter adapts local gc callbacks to throttled progress lines. The
// pruned metadata line always shows, and the last deleted object always
// reports.
func newGCReporter(w io.Writer) repo.GCProgressFunc {
	if !showProgress(w) {
		return nil
	}
	var last time.Time
	return func(p repo.GCProgress) {
		if p.Stage == "metadata" {
			if p.Commits == 0 && p.Manifests == 0 && p.Files == 0 {
				return
			}
			fmt.Fprintf(w, "gc: pruned %d commits, %d manifests, %d files\n",
				p.Commits, p.Manifests, p.Files)
			return
		}
		now := time.Now()
		if !last.IsZero() && now.Sub(last) < progressInterval && p.Objects < p.Total {
			return
		}
		last = now
		if p.Stage == "cache" {
			fmt.Fprintf(w, "gc: evicted %d/%d cached objects, %d bytes\n",
				p.Objects, p.Total, p.Bytes)
			return
		}
		fmt.Fprintf(w, "gc: deleted %d/%d objects, %d bytes\n",
			p.Objects, p.Total, p.Bytes)
	}
}

// newRebaseReporter adapts rebase replay callbacks to throttled lines. The
// last replayed commit always reports.
func newRebaseReporter(w io.Writer) repo.RebaseProgressFunc {
	if !showProgress(w) {
		return nil
	}
	var last time.Time
	return func(p repo.RebaseProgress) {
		now := time.Now()
		if !last.IsZero() && now.Sub(last) < progressInterval && p.Commits < p.Total {
			return
		}
		last = now
		fmt.Fprintf(w, "rebase %s: %d/%d commits replayed\n",
			shortHash(p.Commit), p.Commits, p.Total)
	}
}
