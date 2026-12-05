package version

// Format is the repository and wire storage format this build reads and
// writes. The server advertises it in /v1/health.
const Format = 1

var (
	Version = "dev"
	Commit  = "none"
	Date    = "unknown"
)
