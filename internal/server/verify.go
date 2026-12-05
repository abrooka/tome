package server

import (
	"net/http"

	"github.com/abrooka/tome/internal/integrity"
)

// verifyRepo rehashes the repository's objects on the server and cross-checks
// refs and metadata.
func (s *Server) verifyRepo(w http.ResponseWriter, r *http.Request) {
	handle, ok := s.repoHandle(w, r)
	if !ok {
		return
	}
	report, err := integrity.Verify(r.Context(), handle.db, handle.store)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, report)
}
