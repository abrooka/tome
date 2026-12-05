package folder

import (
	"bytes"
	"context"
	"io"
	"testing"
)

func TestPutGetStatListDelete(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	data := []byte("hello tome")
	if err := s.Put(ctx, "objects/ab/cdef", bytes.NewReader(data), int64(len(data))); err != nil {
		t.Fatalf("put: %v", err)
	}
	if err := s.Put(ctx, "objects/ab/other", bytes.NewReader([]byte("x")), 1); err != nil {
		t.Fatalf("put: %v", err)
	}

	rc, err := s.Get(ctx, "objects/ab/cdef")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	got, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, data) {
		t.Errorf("get = %q, want %q", got, data)
	}

	info, err := s.Stat(ctx, "objects/ab/cdef")
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if info.Size != int64(len(data)) {
		t.Errorf("size = %d, want %d", info.Size, len(data))
	}

	listed, err := s.List(ctx, "objects/ab/")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(listed) != 2 {
		t.Fatalf("listed %d objects, want 2", len(listed))
	}

	if err := s.Delete(ctx, "objects/ab/cdef"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := s.Delete(ctx, "objects/ab/cdef"); err != nil {
		t.Fatalf("idempotent delete: %v", err)
	}
	if _, err := s.Stat(ctx, "objects/ab/cdef"); err == nil {
		t.Error("expected stat to fail after delete")
	}
}

func TestPutReplacesExistingObject(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	if err := s.Put(ctx, "objects/aa/bb", bytes.NewReader([]byte("old")), 3); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(ctx, "objects/aa/bb", bytes.NewReader([]byte("new")), 3); err != nil {
		t.Fatal(err)
	}

	rc, err := s.Get(ctx, "objects/aa/bb")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(got) != "new" {
		t.Errorf("content = %q, want %q", got, "new")
	}
}

func TestPutSizeMismatch(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	if err := s.Put(ctx, "objects/aa/bb", bytes.NewReader([]byte("abc")), 10); err == nil {
		t.Error("expected size mismatch error")
	}
	if _, err := s.Stat(ctx, "objects/aa/bb"); err == nil {
		t.Error("object should not exist after a failed put")
	}
}

func TestInvalidKeys(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	for _, key := range []string{"", "/abs", "../escape", "a//b", "a/./b", `a\b`} {
		if err := s.Put(ctx, key, bytes.NewReader(nil), 0); err == nil {
			t.Errorf("key %q was accepted", key)
		}
	}
}

func TestConcurrentPutOfSameKey(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	data := bytes.Repeat([]byte("tome"), 64)

	const writers = 8
	errs := make(chan error, writers)
	for i := 0; i < writers; i++ {
		go func() {
			errs <- s.Put(ctx, "objects/ab/same", bytes.NewReader(data), int64(len(data)))
		}()
	}
	for i := 0; i < writers; i++ {
		if err := <-errs; err != nil {
			t.Fatalf("concurrent put %d: %v", i, err)
		}
	}

	rc, err := s.Get(ctx, "objects/ab/same")
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, data) {
		t.Errorf("stored object differs from the written content")
	}
}
