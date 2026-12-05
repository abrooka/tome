package hash

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestReaderAndFile(t *testing.T) {
	data := []byte("hello tome\n")
	want := Bytes(data)

	got, n, err := Reader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("reader: %v", err)
	}
	if got != want || n != int64(len(data)) {
		t.Errorf("reader = %s, %d; want %s, %d", got, n, want, len(data))
	}

	path := filepath.Join(t.TempDir(), "input.bin")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	got, n, err = File(path)
	if err != nil {
		t.Fatalf("file: %v", err)
	}
	if got != want || n != int64(len(data)) {
		t.Errorf("file = %s, %d; want %s, %d", got, n, want, len(data))
	}
}
