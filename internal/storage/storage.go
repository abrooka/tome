package storage

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"
)

// Capabilities describes what a storage backend can do.
type Capabilities struct {
	AtomicRename   bool
	ConditionalPut bool
	Multipart      bool
	MinPartSize    int64
	MaxObjectSize  int64 // 0 means unlimited
}

// ObjectInfo describes a stored object. ModTime is zero when the backend does
// not report it.
type ObjectInfo struct {
	Key     string
	Size    int64
	ModTime time.Time
}

// Store is an immutable object store. Keys use forward slashes.
type Store interface {
	Capabilities() Capabilities
	Put(ctx context.Context, key string, r io.Reader, size int64) error
	Get(ctx context.Context, key string) (io.ReadCloser, error)
	Stat(ctx context.Context, key string) (ObjectInfo, error)
	Delete(ctx context.Context, key string) error
	List(ctx context.Context, prefix string) ([]ObjectInfo, error)
}

// ValidateKey rejects keys that could escape the store root.
func ValidateKey(key string) error {
	if key == "" {
		return fmt.Errorf("empty key")
	}
	if strings.HasPrefix(key, "/") || strings.Contains(key, `\`) {
		return fmt.Errorf("invalid key %q", key)
	}
	for _, part := range strings.Split(key, "/") {
		switch part {
		case "", ".", "..":
			return fmt.Errorf("invalid key %q", key)
		}
	}
	return nil
}
