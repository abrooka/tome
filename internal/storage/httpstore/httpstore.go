// Package httpstore adapts the coordination server to the storage.Store
// interface. Objects are read and written over HTTP; listing and deletion are
// server-side operations and unsupported here.
package httpstore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"

	"github.com/abrooka/tome/internal/remote"
	"github.com/abrooka/tome/internal/storage"
)

// Store is a remote object store.
type Store struct {
	client *remote.Client
}

// New returns a store for one repository on the server at endpoint.
func New(endpoint, repo, token string) *Store {
	return &Store{client: remote.New(endpoint, repo, token)}
}

func (s *Store) Capabilities() storage.Capabilities {
	return storage.Capabilities{}
}

func (s *Store) Put(ctx context.Context, key string, r io.Reader, size int64) error {
	hash, err := hashFromKey(key)
	if err != nil {
		return err
	}
	if size < 0 {
		return errors.New("object size is required")
	}
	return s.client.PutObject(ctx, hash, r, size)
}

func (s *Store) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	hash, err := hashFromKey(key)
	if err != nil {
		return nil, err
	}
	rc, err := s.client.GetObject(ctx, hash)
	if errors.Is(err, remote.ErrObjectNotFound) {
		return nil, fmt.Errorf("%s: %w", key, fs.ErrNotExist)
	}
	return rc, err
}

func (s *Store) Stat(ctx context.Context, key string) (storage.ObjectInfo, error) {
	hash, err := hashFromKey(key)
	if err != nil {
		return storage.ObjectInfo{}, err
	}
	size, err := s.client.StatObject(ctx, hash)
	if errors.Is(err, remote.ErrObjectNotFound) {
		return storage.ObjectInfo{}, fmt.Errorf("%s: %w", key, fs.ErrNotExist)
	}
	if err != nil {
		return storage.ObjectInfo{}, err
	}
	return storage.ObjectInfo{Key: key, Size: size}, nil
}

func (s *Store) Delete(context.Context, string) error {
	return errors.New("delete is not supported by the server API")
}

func (s *Store) List(context.Context, string) ([]storage.ObjectInfo, error) {
	return nil, errors.New("list is not supported by the server API")
}

func hashFromKey(key string) (string, error) {
	if err := storage.ValidateKey(key); err != nil {
		return "", err
	}
	if !strings.HasPrefix(key, "objects/") {
		return "", fmt.Errorf("key %q is not an object", key)
	}
	hash := path.Base(key)
	if len(hash) != 64 {
		return "", fmt.Errorf("key %q does not name an object", key)
	}
	return hash, nil
}
