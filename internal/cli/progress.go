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
