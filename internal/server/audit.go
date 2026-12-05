package server

import (
	"encoding/json"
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

// SetAuditJSON writes audit entries as one JSON object per line instead of
// space-separated fields.
func (s *Server) SetAuditJSON() {
	s.auditJSON = true
}

type auditEntry struct {
	Time       string `json:"time"`
	Remote     string `json:"remote"`
	Method     string `json:"method"`
	Path       string `json:"path"`
	Status     int    `json:"status"`
	DurationNS int64  `json:"duration_ns"`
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
		elapsed := time.Since(start)
		if s.auditJSON {
			_ = json.NewEncoder(s.audit).Encode(auditEntry{
				Time:       start.UTC().Format(time.RFC3339),
				Remote:     r.RemoteAddr,
				Method:     r.Method,
				Path:       r.URL.Path,
				Status:     rec.status,
				DurationNS: elapsed.Nanoseconds(),
			})
			return
		}
		fmt.Fprintf(s.audit, "%s %s %s %s %d %s\n",
			start.UTC().Format(time.RFC3339),
			r.RemoteAddr,
			r.Method,
			r.URL.Path,
			rec.status,
			elapsed.Round(time.Microsecond),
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
