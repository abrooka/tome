package chunker

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func chunkMap(content []byte, chunks []Chunk) map[string][]byte {
	m := make(map[string][]byte, len(chunks))
	off := 0
	for _, c := range chunks {
		m[c.Hash] = append([]byte(nil), content[off:off+int(c.Size)]...)
		off += int(c.Size)
	}
	return m
}

func fetcher(m map[string][]byte) func(string) (io.ReadCloser, error) {
	return func(h string) (io.ReadCloser, error) {
		b, ok := m[h]
		if !ok {
			return nil, errors.New("missing chunk")
		}
		return io.NopCloser(bytes.NewReader(b)), nil
	}
}

func TestSplitAndAssemble(t *testing.T) {
	content := []byte("0123456789")
	chunks, err := Split(bytes.NewReader(content), 4)
	if err != nil {
		t.Fatalf("split: %v", err)
	}
	if len(chunks) != 3 {
		t.Fatalf("got %d chunks, want 3", len(chunks))
	}
	wantSizes := []int64{4, 4, 2}
	for i, c := range chunks {
		if c.Size != wantSizes[i] {
			t.Errorf("chunk %d size = %d, want %d", i, c.Size, wantSizes[i])
		}
	}

	var out bytes.Buffer
	total, err := Assemble(&out, chunks, fetcher(chunkMap(content, chunks)))
	if err != nil {
		t.Fatalf("assemble: %v", err)
	}
	if total != int64(len(content)) {
		t.Errorf("total = %d, want %d", total, len(content))
	}
	if !bytes.Equal(out.Bytes(), content) {
		t.Errorf("assembled = %q, want %q", out.Bytes(), content)
	}
}

func TestSplitFile(t *testing.T) {
	content := []byte("abcdefghijklm")
	path := filepath.Join(t.TempDir(), "input.bin")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}

	chunks, err := SplitFile(path, 5)
	if err != nil {
		t.Fatalf("split file: %v", err)
	}
	if len(chunks) != 3 {
		t.Fatalf("got %d chunks, want 3", len(chunks))
	}
}

func TestSplitEmpty(t *testing.T) {
	chunks, err := Split(bytes.NewReader(nil), 4)
	if err != nil {
		t.Fatalf("split: %v", err)
	}
	if len(chunks) != 0 {
		t.Errorf("got %d chunks, want 0", len(chunks))
	}
}

func TestSplitInvalidChunkSize(t *testing.T) {
	if _, err := Split(bytes.NewReader(nil), 0); err == nil {
		t.Error("expected error for zero chunk size")
	}
}

func TestAssembleRejectsCorruption(t *testing.T) {
	content := []byte("01234567")
	chunks, err := Split(bytes.NewReader(content), 4)
	if err != nil {
		t.Fatal(err)
	}
	m := chunkMap(content, chunks)
	m[chunks[1].Hash] = []byte("XXXX")

	var out bytes.Buffer
	if _, err := Assemble(&out, chunks, fetcher(m)); err == nil {
		t.Error("expected hash mismatch error")
	}
}

func TestAssembleRejectsSizeMismatch(t *testing.T) {
	content := []byte("01234567")
	chunks, err := Split(bytes.NewReader(content), 4)
	if err != nil {
		t.Fatal(err)
	}
	m := chunkMap(content, chunks)
	m[chunks[0].Hash] = []byte("012")

	var out bytes.Buffer
	if _, err := Assemble(&out, chunks, fetcher(m)); err == nil {
		t.Error("expected size mismatch error")
	}
}
