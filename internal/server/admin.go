package server

import (
	"net/http"
	"strings"
)

func bearerToken(r *http.Request) string {
	return strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
}

// adminAllowed reports whether the token may list and delete repositories. An
// open server admits every caller; otherwise administration needs the server
// token or the ACL token that covers "*".
func (s *Server) adminAllowed(token string) bool {
	if s.token == "" && s.acl.empty() {
		return true
	}
	if s.token != "" && equalToken(token, s.token) {
		return true
	}
	wildcard, ok := s.acl["*"]
	return ok && equalToken(token, wildcard)
}

func (s *Server) listRepos(w http.ResponseWriter, r *http.Request) {
	if !s.adminAllowed(bearerToken(r)) {
		writeError(w, http.StatusForbidden, "repository administration requires the server token")
		return
	}
	names, err := s.repos.list()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string][]string{"repos": names})
}

// deleteRepo removes a repository's objects and metadata. It is not
// coordinated with concurrent requests on the same repository.
func (s *Server) deleteRepo(w http.ResponseWriter, r *http.Request) {
	if !s.adminAllowed(bearerToken(r)) {
		writeError(w, http.StatusForbidden, "repository administration requires the server token")
		return
	}
	id := r.PathValue("repo")
	if !validRepoID(id) {
		writeError(w, http.StatusBadRequest, "invalid repository name")
		return
	}
	found, err := s.repos.remove(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "repository "+id+" does not exist")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}
