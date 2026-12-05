package server

import (
	"context"
	"errors"
	"fmt"
)

var errQuotaExceeded = errors.New("repository quota exceeded")

// refMetadataCost bounds the growth one ref row can add to the metadata
// database, so ref writes are checked against the byte limit too.
const refMetadataCost = 256

// Quota bounds one repository's stored objects and metadata. A zero field is
// unlimited.
type Quota struct {
	Objects int64 `json:"objects"`
	Bytes   int64 `json:"bytes"`
}

func (q Quota) enabled() bool {
	return q.Objects > 0 || q.Bytes > 0
}

// reserveQuota counts the objects already stored on first use, then reserves
// the change before the upload so concurrent uploads see each other. The byte
// limit covers stored objects plus the repository metadata.
func (h *repoHandle) reserveQuota(ctx context.Context, q Quota, objects, bytes int64) error {
	if !q.enabled() {
		return nil
	}

	h.quotaMu.Lock()
	defer h.quotaMu.Unlock()
	if err := h.loadQuota(ctx); err != nil {
		return err
	}

	if q.Objects > 0 && h.objectCount+objects > q.Objects {
		return fmt.Errorf("%w: object limit %d reached (used %d)",
			errQuotaExceeded, q.Objects, h.objectCount)
	}
	if q.Bytes > 0 {
		meta, err := h.metadataBytes()
		if err != nil {
			return err
		}
		used := h.objectBytes + meta
		if used+bytes > q.Bytes {
			return fmt.Errorf("%w: byte limit %d reached (used %d)",
				errQuotaExceeded, q.Bytes, used)
		}
	}
	h.objectCount += objects
	h.objectBytes += bytes
	return nil
}

// ensureMetadataQuota rejects a metadata write that would push the repository
// past the byte limit. The incoming document size bounds the rows it stores.
func (h *repoHandle) ensureMetadataQuota(ctx context.Context, q Quota, extra int64) error {
	if q.Bytes <= 0 {
		return nil
	}

	h.quotaMu.Lock()
	defer h.quotaMu.Unlock()
	if err := h.loadQuota(ctx); err != nil {
		return err
	}
	meta, err := h.metadataBytes()
	if err != nil {
		return err
	}
	if used := h.objectBytes + meta; used+extra > q.Bytes {
		return fmt.Errorf("%w: byte limit %d reached (used %d)",
			errQuotaExceeded, q.Bytes, used)
	}
	return nil
}

// loadQuota counts stored objects on first use. The caller holds quotaMu.
func (h *repoHandle) loadQuota(ctx context.Context) error {
	if h.quotaLoaded {
		return nil
	}
	list, err := h.store.List(ctx, "objects/")
	if err != nil {
		return err
	}
	h.objectCount = 0
	h.objectBytes = 0
	for _, obj := range list {
		h.objectCount++
		h.objectBytes += obj.Size
	}
	h.quotaLoaded = true
	return nil
}

// resetQuota forces the next reservation to recount storage. It is used after
// failures and deletions that bypass reservation.
func (h *repoHandle) resetQuota() {
	h.quotaMu.Lock()
	h.quotaLoaded = false
	h.quotaMu.Unlock()
}
