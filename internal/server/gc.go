package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/abrooka/tome/internal/db"
)

const defaultObjectGrace = 24 * time.Hour

type gcResponse struct {
	DryRun      bool  `json:"dry_run"`
	Objects     int   `json:"objects"`
	ObjectBytes int64 `json:"object_bytes"`
	GraceNS     int64 `json:"grace_ns"`
}

// gcRepo removes objects referenced by no commit metadata. Commit bundles are
// kept, so commits a client has uploaded but not pushed still protect their
// objects. New objects are ignored until the grace period passes, so a commit
// that is still uploading its objects is safe.
func (s *Server) gcRepo(w http.ResponseWriter, r *http.Request) {
	handle, ok := s.repoHandle(w, r)
	if !ok {
		return
	}

	var req struct {
		DryRun  bool   `json:"dry_run"`
		GraceNS *int64 `json:"grace_ns"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	grace := defaultObjectGrace
	if req.GraceNS != nil {
		if *req.GraceNS < 0 {
			writeError(w, http.StatusBadRequest, "grace_ns must not be negative")
			return
		}
		grace = time.Duration(*req.GraceNS)
	}

	objects, bytes, err := collectGarbage(r.Context(), handle, req.DryRun, grace)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, gcResponse{
		DryRun:      req.DryRun,
		Objects:     objects,
		ObjectBytes: bytes,
		GraceNS:     int64(grace),
	})
}

func collectGarbage(ctx context.Context, handle *repoHandle, dryRun bool, grace time.Duration) (int, int64, error) {
	reachable, err := reachableObjects(ctx, handle)
	if err != nil {
		return 0, 0, err
	}

	cutoff := time.Now().Add(-grace)
	objects, err := handle.store.List(ctx, "objects/")
	if err != nil {
		return 0, 0, err
	}

	var count int
	var bytes int64
	for _, obj := range objects {
		if reachable[obj.Key] {
			continue
		}
		if !obj.ModTime.IsZero() && obj.ModTime.After(cutoff) {
			continue
		}
		count++
		bytes += obj.Size
		if dryRun {
			continue
		}
		if err := handle.store.Delete(ctx, obj.Key); err != nil {
			return count, bytes, err
		}
	}
	return count, bytes, nil
}

// reachableObjects marks every object referenced by any commit bundle in the
// database, whether or not a ref points at the commit.
func reachableObjects(ctx context.Context, handle *repoHandle) (map[string]bool, error) {
	commits, err := db.ListCommitHashes(ctx, handle.db)
	if err != nil {
		return nil, err
	}

	reachable := make(map[string]bool)
	seenManifests := make(map[string]bool)
	seenFiles := make(map[string]bool)
	for _, hash := range commits {
		commit, err := db.GetCommit(ctx, handle.db, hash)
		if err != nil {
			return nil, err
		}
		if seenManifests[commit.ManifestHash] {
			continue
		}
		seenManifests[commit.ManifestHash] = true

		entries, err := db.ListManifestEntries(ctx, handle.db, commit.ManifestHash)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if seenFiles[e.FileHash] {
				continue
			}
			seenFiles[e.FileHash] = true

			file, err := db.GetFile(ctx, handle.db, e.FileHash)
			if errors.Is(err, db.ErrNotFound) {
				continue
			}
			if err != nil {
				return nil, err
			}
			if file.Layout == "whole" {
				reachable[handle.objectKey(e.FileHash)] = true
				continue
			}
			for _, c := range file.Chunks {
				reachable[handle.objectKey(c.Hash)] = true
			}
		}
	}
	return reachable, nil
}
