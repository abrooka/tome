package server

import (
	"fmt"
	"io"
	"net/http"
	"time"
)

// SetAudit logs one line per request, except for the health check. It must be
// called before Handler wraps the routes.
func (s *Server) SetAudit(w io.Writer) {
	s.audit = w
}

func (s *Server) audited(next http.Handler) http.Handler {
	if s.audit == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/health" {
			next.ServeHTTP(w, r)
			return
		}
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		start := time.Now()
		next.ServeHTTP(rec, r)
		fmt.Fprintf(s.audit, "%s %s %s %s %d %s\n",
			start.UTC().Format(time.RFC3339),
			r.RemoteAddr,
			r.Method,
			r.URL.Path,
			rec.status,
			time.Since(start).Round(time.Microsecond),
		)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(status int) {
	s.status = status
	s.ResponseWriter.WriteHeader(status)
}
