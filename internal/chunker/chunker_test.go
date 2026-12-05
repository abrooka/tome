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

func randomContent(seed uint64, n int) []byte {
	b := make([]byte, n)
	x := seed
	for i := range b {
		x ^= x << 13
		x ^= x >> 7
		x ^= x << 17
		b[i] = byte(x)
	}
	return b
}

func TestFastCDCChunksReassemble(t *testing.T) {
	content := randomContent(1, 1<<20)
	chunks, err := SplitWith(bytes.NewReader(content), FastCDC, 4096)
	if err != nil {
		t.Fatalf("split: %v", err)
	}
	if len(chunks) < 4 {
		t.Fatalf("got %d chunks, want several", len(chunks))
	}
	var total int64
	for i, c := range chunks {
		total += c.Size
		if c.Size > 4*4096 {
			t.Errorf("chunk %d size %d exceeds maximum", i, c.Size)
		}
		if i < len(chunks)-1 && c.Size < 4096/4 {
			t.Errorf("chunk %d size %d below minimum", i, c.Size)
		}
	}
	if total != int64(len(content)) {
		t.Errorf("chunks total %d, want %d", total, len(content))
	}

	var out bytes.Buffer
	if _, err := Assemble(&out, chunks, fetcher(chunkMap(content, chunks))); err != nil {
		t.Fatalf("assemble: %v", err)
	}
	if !bytes.Equal(out.Bytes(), content) {
		t.Error("assembled content differs")
	}
}

func TestFastCDCDeterministic(t *testing.T) {
	content := randomContent(2, 200<<10)
	a, err := SplitWith(bytes.NewReader(content), FastCDC, 2048)
	if err != nil {
		t.Fatal(err)
	}
	b, err := SplitWith(bytes.NewReader(content), FastCDC, 2048)
	if err != nil {
		t.Fatal(err)
	}
	if len(a) != len(b) {
		t.Fatalf("chunk counts differ: %d vs %d", len(a), len(b))
	}
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("chunk %d differs between runs", i)
		}
	}
}

func TestFastCDCResyncsAfterInsertion(t *testing.T) {
	content := randomContent(3, 1<<20)
	original, err := SplitWith(bytes.NewReader(content), FastCDC, 4096)
	if err != nil {
		t.Fatal(err)
	}

	shifted := append([]byte("inserted bytes!"), content...)
	modified, err := SplitWith(bytes.NewReader(shifted), FastCDC, 4096)
	if err != nil {
		t.Fatal(err)
	}

	seen := make(map[string]bool, len(original))
	for _, c := range original {
		seen[c.Hash] = true
	}
	shared := 0
	for _, c := range modified {
		if seen[c.Hash] {
			shared++
		}
	}
	if shared < len(original)/2 {
		t.Errorf("only %d of %d chunks shared after insertion", shared, len(original))
	}
}

func TestIterateRejectsUnknownChunker(t *testing.T) {
	if _, err := SplitWith(bytes.NewReader(nil), "bogus", 4); err == nil {
		t.Error("expected unknown chunker error")
	}
}
