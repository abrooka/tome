// Package server implements the coordination server: branch refs, immutable
// objects and commit metadata over HTTP.
package server

import (
	"crypto/subtle"
	"io"
	"net/http"
	"strings"

	"github.com/abrooka/tome/internal/storage"
	"github.com/abrooka/tome/internal/version"
)

type Server struct {
	version   string
	token     string
	acl       acl
	audit     io.Writer
	auditJSON bool
	repos     *repos
	quota     Quota
}

// New returns a server storing repositories under root. A non-empty token is
// required on every request except the health check. An optional ACL file
// grants further tokens, scoped to one repository or to "*" for any
// repository without its own entry.
func New(version, root, token, aclPath string) (*Server, error) {
	s := &Server{
		version: version,
		token:   token,
		repos:   newRepos(root),
	}
	if aclPath != "" {
		a, err := loadACL(aclPath)
		if err != nil {
			return nil, err
		}
		s.acl = a
	}
	return s, nil
}

// SetStoreFactory replaces the folder store that holds objects, so a server
// can keep metadata under the storage root and objects in object storage. It
// must be called before Handler.
func (s *Server) SetStoreFactory(f func(repoID, dir string) (storage.Store, error)) {
	s.repos.newStore = f
}

// SetQuota bounds each repository independently. Zero fields are unlimited.
// It must be called before Handler.
func (s *Server) SetQuota(q Quota) {
	s.quota = q
}

// Close releases the open repository databases.
func (s *Server) Close() error {
	return s.repos.close()
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/health", s.health)

	mux.HandleFunc("GET /v1/repos", s.listRepos)
	mux.HandleFunc("DELETE /v1/repos/{repo}", s.deleteRepo)

	mux.HandleFunc("GET /v1/repos/{repo}/refs", s.listRefs)
	mux.HandleFunc("GET /v1/repos/{repo}/refs/{branch...}", s.getRef)
	mux.HandleFunc("PUT /v1/repos/{repo}/refs/{branch...}", s.putRef)

	mux.HandleFunc("GET /v1/repos/{repo}/objects/{hash}", s.getObject)
	mux.HandleFunc("PUT /v1/repos/{repo}/objects/{hash}", s.putObject)

	mux.HandleFunc("GET /v1/repos/{repo}/commits/{hash}", s.getCommit)
	mux.HandleFunc("PUT /v1/repos/{repo}/commits/{hash}", s.putCommit)

	mux.HandleFunc("POST /v1/repos/{repo}/gc", s.gcRepo)
	mux.HandleFunc("POST /v1/repos/{repo}/verify", s.verifyRepo)

	return s.audited(s.authorized(mux))
}

func (s *Server) authorized(next http.Handler) http.Handler {
	if s.token == "" && s.acl.empty() {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/health" {
			next.ServeHTTP(w, r)
			return
		}
		got := bearerToken(r)
		if s.tokenAllowed(got, r.URL.Path) || s.adminAllowed(got) {
			next.ServeHTTP(w, r)
			return
		}
		writeError(w, http.StatusUnauthorized, "invalid or missing token")
	})
}

// tokenAllowed reports whether got is the server token or the token the ACL
// assigns to the repository in the request path. A repository listed neither
// in the ACL nor under "*" accepts only the server token.
func (s *Server) tokenAllowed(got, path string) bool {
	if s.token != "" && equalToken(got, s.token) {
		return true
	}
	repo, ok := repoFromPath(path)
	if !ok {
		return false
	}
	token, ok := s.acl.lookup(repo)
	return ok && equalToken(got, token)
}

func equalToken(got, want string) bool {
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

func repoFromPath(path string) (string, bool) {
	rest, ok := strings.CutPrefix(path, "/v1/repos/")
	if !ok {
		return "", false
	}
	repo, _, _ := strings.Cut(rest, "/")
	return repo, repo != ""
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"version": s.version,
		"format":  version.Format,
	})
}
