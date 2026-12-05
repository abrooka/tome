package repo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/abrooka/tome/internal/config"
	"github.com/abrooka/tome/internal/integrity"
)

// VerifyIssue describes one integrity problem.
type VerifyIssue = integrity.Issue

// VerifyReport summarizes object integrity checks.
type VerifyReport = integrity.Report

// Verify checks stored objects against the file metadata and refs.
func (r *Repo) Verify(ctx context.Context) (VerifyReport, error) {
	return integrity.Verify(ctx, r.repoDB, r.store)
}

// VerifyRemote checks the server's stored content in server mode instead of
// downloading every object. Local mode verifies the backend directly.
func (r *Repo) VerifyRemote(ctx context.Context) (VerifyReport, error) {
	if r.Config.Mode != config.ModeServer {
		return r.Verify(ctx)
	}
	report, err := r.remoteClient().VerifyRepo(ctx)
	if err != nil {
		return VerifyReport{}, err
	}
	issues := make([]VerifyIssue, len(report.Issues))
	for i, issue := range report.Issues {
		issues[i] = VerifyIssue{Object: issue.Object, Path: issue.Path, Problem: issue.Problem}
	}
	return VerifyReport{
		Files:   report.Files,
		Chunks:  report.Chunks,
		Objects: report.Objects,
		Issues:  issues,
	}, nil
}

// VerifyLocal rehashes the objects in the local cache. With repair, a corrupt
// entry is evicted and downloaded again from the remote.
func (r *Repo) VerifyLocal(ctx context.Context, repair bool) (VerifyReport, error) {
	var report VerifyReport
	root := filepath.Join(r.Worktree, ".tome", "objects")
	buckets, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return report, nil
	}
	if err != nil {
		return report, err
	}

	for _, bucket := range buckets {
		if !bucket.IsDir() {
			continue
		}
		files, err := os.ReadDir(filepath.Join(root, bucket.Name()))
		if err != nil {
			return report, err
		}
		for _, entry := range files {
			sum := entry.Name()
			if entry.IsDir() || !validObjectName(sum) {
				continue
			}
			report.Objects++
			if r.VerifyProgress != nil {
				r.VerifyProgress(VerifyProgress{Object: sum, Objects: report.Objects})
			}

			corrupt, problem, err := hashCachedObject(filepath.Join(root, bucket.Name(), sum), sum)
			if err == nil && !corrupt {
				continue
			}
			if !repair {
				report.Issues = append(report.Issues, VerifyIssue{Object: sum, Problem: problem})
				continue
			}

			r.evictFromCache(sum)
			if err := r.refetchObject(ctx, sum); err != nil {
				report.Issues = append(report.Issues, VerifyIssue{Object: sum, Problem: "repair failed: " + err.Error()})
				continue
			}
			report.Repairs++
		}
	}
	return report, nil
}

// hashCachedObject reports whether the file's contents do not match sum.
func hashCachedObject(path, sum string) (bool, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err.Error(), err
	}
	defer func() { _ = f.Close() }()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return false, err.Error(), err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != sum {
		return true, "cached object hash " + got, nil
	}
	return false, "", nil
}

// refetchObject downloads an evicted object from the remote, re-verifying it
// and filling the cache.
func (r *Repo) refetchObject(ctx context.Context, sum string) error {
	rc, err := r.openObject(ctx, sum)
	if err != nil {
		return err
	}
	h := sha256.New()
	_, readErr := io.Copy(h, rc)
	closeErr := rc.Close()
	if readErr != nil {
		r.evictFromCache(sum)
		return readErr
	}
	if closeErr != nil {
		r.evictFromCache(sum)
		return closeErr
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != sum {
		r.evictFromCache(sum)
		return fmt.Errorf("remote object hash %s", got)
	}
	return nil
}

func validObjectName(name string) bool {
	if len(name) != 64 {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if c < '0' || c > '9' && c < 'a' || c > 'f' {
			return false
		}
	}
	return true
}
