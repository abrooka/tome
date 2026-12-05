package server

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"time"

	"github.com/abrooka/tome/internal/config"
	"github.com/abrooka/tome/internal/db"
	"github.com/abrooka/tome/internal/wire"
)

const maxBundleBytes = 256 << 20

type refJSON struct {
	Name        string `json:"name"`
	Commit      string `json:"commit"`
	Rev         int64  `json:"rev"`
	UpdatedAtNS int64  `json:"updated_at_ns"`
	UpdatedBy   string `json:"updated_by"`
}

func toRefJSON(name string, ref db.Ref) refJSON {
	return refJSON{
		Name:        name,
		Commit:      ref.CommitHash,
		Rev:         ref.Rev,
		UpdatedAtNS: ref.UpdatedAtNS,
		UpdatedBy:   ref.UpdatedBy,
	}
}

// listRefs returns every branch of a repository, sorted by name.
func (s *Server) listRefs(w http.ResponseWriter, r *http.Request) {
	handle, ok := s.repoHandle(w, r)
	if !ok {
		return
	}
	refs, err := db.ListRefs(r.Context(), handle.db)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	branches := make([]refJSON, 0, len(refs))
	for _, ref := range refs {
		branches = append(branches, toRefJSON(ref.Name, ref))
	}
	writeJSON(w, http.StatusOK, map[string][]refJSON{"branches": branches})
}

func (s *Server) getRef(w http.ResponseWriter, r *http.Request) {
	handle, branch, ok := s.repoAndBranch(w, r)
	if !ok {
		return
	}
	ref, err := db.GetRef(r.Context(), handle.db, branch)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "branch "+branch+" does not exist")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, toRefJSON(branch, ref))
}

type putRefRequest struct {
	Commit      string `json:"commit"`
	ExpectedRev int64  `json:"expected_rev"`
}

func (s *Server) putRef(w http.ResponseWriter, r *http.Request) {
	handle, branch, ok := s.writeRepoAndBranch(w, r)
	if !ok {
		return
	}

	var req putRefRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if !validHash(req.Commit) {
		writeError(w, http.StatusBadRequest, "commit must be a sha256 hash")
		return
	}
	if req.ExpectedRev < 0 {
		writeError(w, http.StatusBadRequest, "expected_rev must not be negative")
		return
	}

	ctx := r.Context()
	current, err := db.GetRef(ctx, handle.db, branch)
	hasCurrent := err == nil
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	currentRev := int64(0)
	if hasCurrent {
		currentRev = current.Rev
	}
	if req.ExpectedRev != currentRev {
		writeError(w, http.StatusConflict, "branch moved; fetch and retry")
		return
	}
	if hasCurrent && current.CommitHash == req.Commit {
		writeJSON(w, http.StatusOK, toRefJSON(branch, current))
		return
	}
	if _, err := db.GetCommit(ctx, handle.db, req.Commit); errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusUnprocessableEntity, "commit "+req.Commit+" is missing; upload its bundle first")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	base := ""
	if hasCurrent {
		base = current.CommitHash
	}
	commits, err := newCommits(ctx, handle.db, req.Commit, base)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if err := validateObjects(ctx, handle, commits); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if err := handle.ensureMetadataQuota(ctx, s.quota, refMetadataCost); err != nil {
		if errors.Is(err, errQuotaExceeded) {
			writeError(w, http.StatusRequestEntityTooLarge, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	ref, err := db.UpdateRefCAS(ctx, handle.db, branch, req.Commit, req.ExpectedRev, time.Now().UnixNano(), "")
	if errors.Is(err, db.ErrConflict) {
		writeError(w, http.StatusConflict, "branch moved; fetch and retry")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, toRefJSON(branch, ref))
}

// newCommits returns the commits from head down to base that the server does
// not have in its history, oldest first. An empty base requires the chain to
// start at a root commit.
func newCommits(ctx context.Context, d *sql.DB, head, base string) ([]string, error) {
	var chain []string
	cur := head
	for {
		if base != "" && cur == base {
			reverse(chain)
			return chain, nil
		}
		commit, err := db.GetCommit(ctx, d, cur)
		if errors.Is(err, db.ErrNotFound) {
			return nil, fmt.Errorf("commit %s is missing", cur)
		}
		if err != nil {
			return nil, err
		}
		chain = append(chain, cur)
		if len(chain) > 100000 {
			return nil, errors.New("history is too long")
		}
		if commit.ParentHash == "" {
			if base == "" {
				reverse(chain)
				return chain, nil
			}
			return nil, errors.New("pushed history does not contain the current head; fetch and rebase")
		}
		cur = commit.ParentHash
	}
}

func reverse(list []string) {
	for i, j := 0, len(list)-1; i < j; i, j = i+1, j-1 {
		list[i], list[j] = list[j], list[i]
	}
}

// validateObjects checks that every file referenced by the commits has
// metadata and complete objects with matching sizes.
func validateObjects(ctx context.Context, handle *repoHandle, commits []string) error {
	for _, hash := range commits {
		commit, err := db.GetCommit(ctx, handle.db, hash)
		if err != nil {
			return err
		}
		entries, err := db.ListManifestEntries(ctx, handle.db, commit.ManifestHash)
		if err != nil {
			return err
		}
		checked := make(map[string]bool, len(entries))
		for _, e := range entries {
			if checked[e.FileHash] {
				continue
			}
			checked[e.FileHash] = true

			file, err := db.GetFile(ctx, handle.db, e.FileHash)
			if errors.Is(err, db.ErrNotFound) {
				return fmt.Errorf("file metadata for %s is missing", e.FileHash)
			}
			if err != nil {
				return err
			}
			if file.Size != e.Size {
				return fmt.Errorf("file %s has size %d, manifest says %d", e.FileHash, file.Size, e.Size)
			}
			if file.Layout == "whole" {
				if err := checkObject(ctx, handle, e.FileHash, file.Size); err != nil {
					return err
				}
				continue
			}
			for _, c := range file.Chunks {
				if err := checkObject(ctx, handle, c.Hash, c.Size); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func checkObject(ctx context.Context, handle *repoHandle, hash string, size int64) error {
	info, err := handle.store.Stat(ctx, handle.objectKey(hash))
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("object %s is missing", hash)
	}
	if err != nil {
		return err
	}
	if info.Size != size {
		return fmt.Errorf("object %s has size %d, want %d", hash, info.Size, size)
	}
	return nil
}

func (s *Server) getObject(w http.ResponseWriter, r *http.Request) {
	handle, ok := s.repoHandle(w, r)
	if !ok {
		return
	}
	hash := r.PathValue("hash")
	if !validHash(hash) {
		writeError(w, http.StatusBadRequest, "object name must be a sha256 hash")
		return
	}
	info, err := handle.store.Stat(r.Context(), handle.objectKey(hash))
	if errors.Is(err, fs.ErrNotExist) {
		writeError(w, http.StatusNotFound, "object not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	rc, err := handle.store.Get(r.Context(), handle.objectKey(hash))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer func() { _ = rc.Close() }()

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", fmt.Sprint(info.Size))
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, rc)
}

func (s *Server) putObject(w http.ResponseWriter, r *http.Request) {
	handle, ok := s.writeRepoHandle(w, r)
	if !ok {
		return
	}
	hash := r.PathValue("hash")
	if !validHash(hash) {
		writeError(w, http.StatusBadRequest, "object name must be a sha256 hash")
		return
	}
	if r.ContentLength < 0 {
		writeError(w, http.StatusLengthRequired, "Content-Length is required")
		return
	}

	ctx := r.Context()
	exists := false
	var oldSize int64
	if info, err := handle.store.Stat(ctx, handle.objectKey(hash)); err == nil {
		exists = true
		oldSize = info.Size
		if info.Size == r.ContentLength {
			writeJSON(w, http.StatusOK, map[string]string{"status": "exists"})
			return
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	newObjects := int64(1)
	newBytes := r.ContentLength
	if exists {
		newObjects = 0
		newBytes -= oldSize
	}
	if err := handle.reserveQuota(ctx, s.quota, newObjects, newBytes); err != nil {
		if errors.Is(err, errQuotaExceeded) {
			writeError(w, http.StatusRequestEntityTooLarge, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	digest := sha256.New()
	body := io.TeeReader(r.Body, digest)
	if err := handle.store.Put(ctx, handle.objectKey(hash), body, r.ContentLength); err != nil {
		handle.resetQuota()
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if got := hex.EncodeToString(digest.Sum(nil)); got != hash {
		_ = handle.store.Delete(ctx, handle.objectKey(hash))
		handle.resetQuota()
		writeError(w, http.StatusBadRequest, "content hash "+got+" does not match "+hash)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "stored"})
}

func (s *Server) getCommit(w http.ResponseWriter, r *http.Request) {
	handle, ok := s.repoHandle(w, r)
	if !ok {
		return
	}
	hash := r.PathValue("hash")
	if !validHash(hash) {
		writeError(w, http.StatusBadRequest, "commit name must be a sha256 hash")
		return
	}
	bundle, err := wire.FromCommit(r.Context(), handle.db, hash)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "commit not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, bundle)
}

func (s *Server) putCommit(w http.ResponseWriter, r *http.Request) {
	handle, ok := s.writeRepoHandle(w, r)
	if !ok {
		return
	}
	hash := r.PathValue("hash")
	if !validHash(hash) {
		writeError(w, http.StatusBadRequest, "commit name must be a sha256 hash")
		return
	}

	data, err := io.ReadAll(io.LimitReader(r.Body, maxBundleBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "read body: "+err.Error())
		return
	}
	if len(data) > maxBundleBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "bundle is too large")
		return
	}
	bundle, err := wire.Decode(data)
	if err != nil {
		writeError(w, http.StatusBadRequest, "decode bundle: "+err.Error())
		return
	}
	metadata, err := bundle.Metadata()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if metadata.CommitHash != hash {
		writeError(w, http.StatusBadRequest,
			"bundle hashes to "+metadata.CommitHash+", not "+hash)
		return
	}
	if err := handle.ensureMetadataQuota(r.Context(), s.quota, int64(len(data))); err != nil {
		if errors.Is(err, errQuotaExceeded) {
			writeError(w, http.StatusRequestEntityTooLarge, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	err = db.WriteCommitMetadata(r.Context(), handle.db, db.CommitWrite{
		Hash:         metadata.CommitHash,
		ParentHash:   metadata.ParentHash,
		ManifestHash: metadata.ManifestHash,
		AuthorName:   metadata.AuthorName,
		AuthorEmail:  metadata.AuthorEmail,
		Message:      metadata.Message,
		CreatedAtNS:  metadata.CreatedAtNS,
		Entries:      metadata.Entries,
		Files:        metadata.Files,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "stored"})
}

// repoAndBranch resolves an existing repository and validates the branch name.
func (s *Server) repoAndBranch(w http.ResponseWriter, r *http.Request) (handle *repoHandle, branch string, ok bool) {
	handle, ok = s.repoHandle(w, r)
	if !ok {
		return nil, "", false
	}
	branch, ok = branchFromPath(w, r)
	if !ok {
		return nil, "", false
	}
	return handle, branch, true
}

// writeRepoAndBranch resolves the repository for a write, creating it when
// absent.
func (s *Server) writeRepoAndBranch(w http.ResponseWriter, r *http.Request) (handle *repoHandle, branch string, ok bool) {
	handle, ok = s.writeRepoHandle(w, r)
	if !ok {
		return nil, "", false
	}
	branch, ok = branchFromPath(w, r)
	if !ok {
		return nil, "", false
	}
	return handle, branch, true
}

func branchFromPath(w http.ResponseWriter, r *http.Request) (string, bool) {
	branch := r.PathValue("branch")
	if !config.ValidBranchName(branch) {
		writeError(w, http.StatusBadRequest, "invalid branch name")
		return "", false
	}
	return branch, true
}

// repoHandle opens an existing repository and returns 404 when it is absent.
func (s *Server) repoHandle(w http.ResponseWriter, r *http.Request) (*repoHandle, bool) {
	handle, err := s.repos.openExisting(r.Context(), r.PathValue("repo"))
	if errors.Is(err, errInvalidRepo) {
		writeError(w, http.StatusBadRequest, "invalid repository name")
		return nil, false
	}
	if errors.Is(err, errRepoNotFound) {
		writeError(w, http.StatusNotFound, "repository does not exist")
		return nil, false
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return nil, false
	}
	return handle, true
}

// writeRepoHandle opens a repository for a write, creating it on first use.
func (s *Server) writeRepoHandle(w http.ResponseWriter, r *http.Request) (*repoHandle, bool) {
	handle, err := s.repos.get(r.Context(), r.PathValue("repo"))
	if errors.Is(err, errInvalidRepo) {
		writeError(w, http.StatusBadRequest, "invalid repository name")
		return nil, false
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return nil, false
	}
	return handle, true
}

func validHash(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' && c < 'a' || c > 'f' {
			return false
		}
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
