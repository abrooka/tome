package server

import (
	"encoding/json"
	"net/http"
)

// Server is the coordination server. v1 only exposes a health endpoint.
type Server struct {
	version string
}

func New(version string) *Server {
	return &Server{version: version}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/health", s.health)
	return mux
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{
		"status":  "ok",
		"version": s.version,
	})
}
