package cli

import (
	"fmt"
	"io"
	"time"

	"github.com/abrooka/tome/internal/repo"
)

// progressInterval throttles checkout progress so a many-file checkout does
// not flood the terminal.
const progressInterval = 200 * time.Millisecond

// newProgressReporter adapts repo progress callbacks to one line per interval.
// A nil writer returns nil, which turns reporting off.
func newProgressReporter(w io.Writer, label string) repo.ProgressFunc {
	if w == nil {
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
