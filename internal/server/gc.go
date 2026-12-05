package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/abrooka/tome/internal/db"
	"github.com/abrooka/tome/internal/storage"
)

const defaultObjectGrace = 24 * time.Hour

type gcResponse struct {
	DryRun      bool  `json:"dry_run"`
	Objects     int   `json:"objects"`
	ObjectBytes int64 `json:"object_bytes"`
	Commits     int   `json:"commits"`
	Manifests   int   `json:"manifests"`
	Files       int   `json:"files"`
	GraceNS     int64 `json:"grace_ns"`
}

type sweepResult struct {
	prune       db.PruneSet
	objects     int
	objectBytes int64
}

// gcProgress is one line of the opt-in gc progress stream. Stage is "objects"
// after each deleted object and "metadata" after the metadata prune; the other
// fields are zero for the stage that does not use them.
type gcProgress struct {
	Stage     string `json:"stage"`
	Objects   int    `json:"objects,omitempty"`
	Total     int    `json:"total,omitempty"`
	Bytes     int64  `json:"bytes,omitempty"`
	Commits   int    `json:"commits,omitempty"`
	Manifests int    `json:"manifests,omitempty"`
	Files     int    `json:"files,omitempty"`
}

// gcRepo removes metadata no ref reaches once it is older than the grace
// period, then removes objects no remaining commit references. Commits that
// were uploaded but never pushed stay protected until the grace period passes,
// and objects newer than the grace period are never touched, so an upload in
// flight is safe.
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

	// ?progress=1 asks for newline-delimited progress documents followed by
	// the usual result. Dry runs never stream because they delete nothing.
	streaming := r.URL.Query().Get("progress") == "1" && !req.DryRun
	var progress func(gcProgress)
	if streaming {
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		progress = func(p gcProgress) {
			_ = json.NewEncoder(w).Encode(p)
			if flusher != nil {
				flusher.Flush()
			}
		}
	}

	result, err := collectGarbage(r.Context(), handle, req.DryRun, grace, progress)
	if err != nil {
		if streaming {
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	response := gcResponse{
		DryRun:      req.DryRun,
		Objects:     result.objects,
		ObjectBytes: result.objectBytes,
		Commits:     len(result.prune.Commits),
		Manifests:   len(result.prune.Manifests),
		Files:       len(result.prune.Files),
		GraceNS:     int64(grace),
	}
	if streaming {
		_ = json.NewEncoder(w).Encode(response)
		return
	}
	writeJSON(w, http.StatusOK, response)
}

// collectGarbage sweeps the handle's storage and metadata. progress may be nil;
// when set it receives one event per deleted object and one after the metadata
// prune. Dry runs never call it.
func collectGarbage(ctx context.Context, handle *repoHandle, dryRun bool, grace time.Duration, progress func(gcProgress)) (sweepResult, error) {
	var result sweepResult
	if !dryRun {
		// Objects are deleted outside quota accounting; recount on next upload.
		defer handle.resetQuota()
	}

	cutoff := time.Now().Add(-grace).UnixNano()
	prune, keptFiles, err := unreachableMetadata(ctx, handle, cutoff)
	if err != nil {
		return result, err
	}
	result.prune = prune

	reachable, err := objectsForFiles(ctx, handle, keptFiles)
	if err != nil {
		return result, err
	}

	objects, err := handle.store.List(ctx, "objects/")
	if err != nil {
		return result, err
	}

	cutoffTime := time.Unix(0, cutoff)
	var garbage []storage.ObjectInfo
	for _, obj := range objects {
		if reachable[obj.Key] {
			continue
		}
		if !obj.ModTime.IsZero() && obj.ModTime.After(cutoffTime) {
			continue
		}
		garbage = append(garbage, obj)
		result.objects++
		result.objectBytes += obj.Size
	}

	if dryRun {
		return result, nil
	}
	var deleted int
	var deletedBytes int64
	for _, obj := range garbage {
		if err := handle.store.Delete(ctx, obj.Key); err != nil {
			return result, err
		}
		deleted++
		deletedBytes += obj.Size
		if progress != nil {
			progress(gcProgress{
				Stage:   "objects",
				Objects: deleted,
				Total:   len(garbage),
				Bytes:   deletedBytes,
			})
		}
	}
	if err := db.PruneMetadata(ctx, handle.db, prune); err != nil {
		return result, err
	}
	if progress != nil {
		progress(gcProgress{
			Stage:     "metadata",
			Commits:   len(result.prune.Commits),
			Manifests: len(result.prune.Manifests),
			Files:     len(result.prune.Files),
		})
	}
	return result, nil
}

// unreachableMetadata returns commits no ref reaches whose metadata is older
// than cutoff, together with the manifests and files that become unreferenced
// once those commits are gone.
func unreachableMetadata(ctx context.Context, handle *repoHandle, cutoff int64) (db.PruneSet, map[string]bool, error) {
	var prune db.PruneSet

	reachableCommits, err := refReachableCommits(ctx, handle)
	if err != nil {
		return prune, nil, err
	}
	receipts, err := db.ListCommitReceipts(ctx, handle.db)
	if err != nil {
		return prune, nil, err
	}

	pruned := make(map[string]bool)
	for hash, at := range receipts {
		if reachableCommits[hash] || at >= cutoff {
			continue
		}
		prune.Commits = append(prune.Commits, hash)
		pruned[hash] = true
	}

	keptFiles := make(map[string]bool)
	keptManifests := make(map[string]bool)
	for hash := range receipts {
		if pruned[hash] {
			continue
		}
		commit, err := db.GetCommit(ctx, handle.db, hash)
		if err != nil {
			return prune, nil, err
		}
		keptManifests[commit.ManifestHash] = true

		entries, err := db.ListManifestEntries(ctx, handle.db, commit.ManifestHash)
		if err != nil {
			return prune, nil, err
		}
		for _, e := range entries {
			keptFiles[e.FileHash] = true
		}
	}

	allManifests, err := db.ListManifestHashes(ctx, handle.db)
	if err != nil {
		return prune, nil, err
	}
	for _, hash := range allManifests {
		if !keptManifests[hash] {
			prune.Manifests = append(prune.Manifests, hash)
		}
	}

	allFiles, err := db.ListFileHashes(ctx, handle.db)
	if err != nil {
		return prune, nil, err
	}
	for _, hash := range allFiles {
		if !keptFiles[hash] {
			prune.Files = append(prune.Files, hash)
		}
	}
	return prune, keptFiles, nil
}

// refReachableCommits walks every branch ref down to the root.
func refReachableCommits(ctx context.Context, handle *repoHandle) (map[string]bool, error) {
	refs, err := db.ListRefs(ctx, handle.db)
	if err != nil {
		return nil, err
	}
	reachable := make(map[string]bool)
	for _, ref := range refs {
		hash := ref.CommitHash
		for hash != "" && !reachable[hash] {
			reachable[hash] = true
			commit, err := db.GetCommit(ctx, handle.db, hash)
			if errors.Is(err, db.ErrNotFound) {
				return nil, fmt.Errorf("branch %s points to missing commit %s", ref.Name, hash)
			}
			if err != nil {
				return nil, err
			}
			hash = commit.ParentHash
		}
	}
	return reachable, nil
}

// objectsForFiles marks the whole-file or chunk objects of the given files.
func objectsForFiles(ctx context.Context, handle *repoHandle, files map[string]bool) (map[string]bool, error) {
	reachable := make(map[string]bool)
	for fileHash := range files {
		file, err := db.GetFile(ctx, handle.db, fileHash)
		if errors.Is(err, db.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if file.Layout == "whole" {
			reachable[handle.objectKey(fileHash)] = true
			continue
		}
		for _, c := range file.Chunks {
			reachable[handle.objectKey(c.Hash)] = true
		}
	}
	return reachable, nil
}
