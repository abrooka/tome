// Package server implements the coordination server: branch refs, immutable
// objects and commit metadata over HTTP.
package server

import (
	"crypto/subtle"
	"net/http"
	"strings"
)

type Server struct {
	version string
	token   string
	repos   *repos
}

// New returns a server storing repositories under root. A non-empty token is
// required on every request except the health check.
func New(version, root, token string) *Server {
	return &Server{
		version: version,
		token:   token,
		repos:   newRepos(root),
	}
}

// Close releases the open repository databases.
func (s *Server) Close() error {
	return s.repos.close()
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/health", s.health)

	mux.HandleFunc("GET /v1/repos/{repo}/refs/{branch...}", s.getRef)
	mux.HandleFunc("PUT /v1/repos/{repo}/refs/{branch...}", s.putRef)

	mux.HandleFunc("GET /v1/repos/{repo}/objects/{hash}", s.getObject)
	mux.HandleFunc("PUT /v1/repos/{repo}/objects/{hash}", s.putObject)

	mux.HandleFunc("GET /v1/repos/{repo}/commits/{hash}", s.getCommit)
	mux.HandleFunc("PUT /v1/repos/{repo}/commits/{hash}", s.putCommit)

	mux.HandleFunc("POST /v1/repos/{repo}/gc", s.gcRepo)

	return s.authorized(mux)
}

func (s *Server) authorized(next http.Handler) http.Handler {
	if s.token == "" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/health" {
			next.ServeHTTP(w, r)
			return
		}
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) != 1 {
			writeError(w, http.StatusUnauthorized, "invalid or missing token")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status":  "ok",
		"version": s.version,
	})
}
