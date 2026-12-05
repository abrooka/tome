package cli

import (
	"io"
	"os"
	"testing"
)

func TestShowProgress(t *testing.T) {
	if showProgress(nil) {
		t.Error("nil writer should not show progress")
	}
	if !showProgress(io.Discard) {
		t.Error("a non-file writer should show progress")
	}
	f, err := os.CreateTemp(t.TempDir(), "progress")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if showProgress(f) {
		t.Error("a regular file should not show progress")
	}
	if newProgressReporter(f, "checkout") != nil {
		t.Error("a regular file should not get a reporter")
	}
}
