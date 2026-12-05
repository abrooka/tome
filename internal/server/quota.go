package server

import (
	"context"
	"errors"
	"fmt"
)

var errQuotaExceeded = errors.New("repository quota exceeded")

// Quota bounds one repository's stored objects. A zero field is unlimited.
type Quota struct {
	Objects int64 `json:"objects"`
	Bytes   int64 `json:"bytes"`
}

func (q Quota) enabled() bool {
	return q.Objects > 0 || q.Bytes > 0
}

// reserveQuota counts the objects already stored on first use, then reserves
// the change before the upload so concurrent uploads see each other.
func (h *repoHandle) reserveQuota(ctx context.Context, q Quota, objects, bytes int64) error {
	if !q.enabled() {
		return nil
	}

	h.quotaMu.Lock()
	defer h.quotaMu.Unlock()
	if !h.quotaLoaded {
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
	}

	if q.Objects > 0 && h.objectCount+objects > q.Objects {
		return fmt.Errorf("%w: object limit %d reached (used %d)",
			errQuotaExceeded, q.Objects, h.objectCount)
	}
	if q.Bytes > 0 && h.objectBytes+bytes > q.Bytes {
		return fmt.Errorf("%w: byte limit %d reached (used %d)",
			errQuotaExceeded, q.Bytes, h.objectBytes)
	}
	h.objectCount += objects
	h.objectBytes += bytes
	return nil
}

// resetQuota forces the next reservation to recount storage. It is used after
// failures and deletions that bypass reservation.
func (h *repoHandle) resetQuota() {
	h.quotaMu.Lock()
	h.quotaLoaded = false
	h.quotaMu.Unlock()
}
