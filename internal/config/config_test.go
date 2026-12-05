package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSaveLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".tome", "config.toml")
	c := Default(ModeLocal, "/srv/tome")
	c.Author = Author{Name: "Dev", Email: "dev@example.com"}

	if err := Save(path, c); err != nil {
		t.Fatalf("save: %v", err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}

	if got.Mode != ModeLocal || got.Remote.Path != "/srv/tome" {
		t.Errorf("remote = %q %q", got.Mode, got.Remote.Path)
	}
	if got.Author.Name != "Dev" {
		t.Errorf("author = %+v", got.Author)
	}
	if got.Chunk.Threshold != DefaultChunkThreshold || got.Chunk.Size != DefaultChunkSize {
		t.Errorf("chunk = %+v", got.Chunk)
	}
	if got.Index.Mode != IndexAuto {
		t.Errorf("index mode = %q", got.Index.Mode)
	}
}

func TestLoadAppliesDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	body := `
mode = "local"

[remote]
type = "file"
path = "/srv/tome"
`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if got.Chunk.Threshold != DefaultChunkThreshold || got.Chunk.Size != DefaultChunkSize {
		t.Errorf("chunk defaults not applied: %+v", got.Chunk)
	}
	if got.Index.Mode != IndexAuto {
		t.Errorf("index default not applied: %q", got.Index.Mode)
	}
}

func TestValidate(t *testing.T) {
	c := Default(ModeLocal, "")
	if err := c.Validate(); err == nil {
		t.Error("expected missing remote.path error")
	}

	c = Default(ModeServer, "")
	if err := c.Validate(); err == nil {
		t.Error("expected missing endpoint error")
	}
	c.Remote.Endpoint = "https://example.com"
	if err := c.Validate(); err == nil {
		t.Error("expected missing repo error")
	}
	c.Remote.Repo = "demo"
	if err := c.Validate(); err != nil {
		t.Errorf("valid server config rejected: %v", err)
	}
}

func TestChunkerDefaultsAndValidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	body := `
mode = "local"

[remote]
type = "file"
path = "/srv/tome"
`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if got.Chunk.Chunker != "fixed" {
		t.Errorf("default chunker = %q, want fixed", got.Chunk.Chunker)
	}

	got.Chunk.Chunker = "bogus"
	if err := got.Validate(); err == nil {
		t.Error("expected unknown chunker error")
	}

	got.Chunk.Chunker = "fastcdc"
	if err := got.Validate(); err != nil {
		t.Errorf("fastcdc rejected: %v", err)
	}
}
