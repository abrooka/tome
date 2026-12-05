package meta

import (
	"strings"
	"testing"
	"time"
)

var (
	hashA = strings.Repeat("a", 64)
	hashB = strings.Repeat("b", 64)
	hashC = strings.Repeat("c", 64)
)

func TestCommitEncode(t *testing.T) {
	created := time.Date(2026, 12, 5, 10, 0, 0, 123456789, time.UTC)
	c := Commit{
		Author:    Author{Email: "dev@example.com", Name: "Dev"},
		CreatedAt: created,
		Manifest:  hashA,
		Message:   "Update cover art",
		Parent:    hashB,
		Schema:    1,
	}

	data, sum, err := c.Encode()
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	want := `{"author":{"email":"dev@example.com","name":"Dev"},"created_at":"2026-12-05T10:00:00.123456789Z","manifest":"` +
		hashA + `","message":"Update cover art","parent":"` + hashB + `","schema":1}`
	if string(data) != want {
		t.Errorf("bytes\n got: %s\nwant: %s", data, want)
	}
	if sum == "" || len(sum) != 64 {
		t.Errorf("hash %q is not a sha256 hex digest", sum)
	}
}

func TestCommitRootHasEmptyParent(t *testing.T) {
	c := Commit{
		Author:    Author{Name: "Dev"},
		CreatedAt: time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC),
		Manifest:  hashA,
		Message:   "Initial",
		Schema:    1,
	}
	data, _, err := c.Encode()
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if !strings.Contains(string(data), `"parent":""`) {
		t.Errorf("root commit should encode an empty parent: %s", data)
	}
}

func TestCommitTimeIsNormalizedToUTC(t *testing.T) {
	zone := time.FixedZone("UTC+8", 8*3600)
	local := time.Date(2026, 12, 5, 18, 0, 0, 123456789, zone)
	utc := local.UTC()

	base := Commit{Author: Author{Name: "Dev"}, Manifest: hashA, Message: "m", Schema: 1}

	localCommit := base
	localCommit.CreatedAt = local
	a, sumA, err := localCommit.Encode()
	if err != nil {
		t.Fatal(err)
	}

	utcCommit := base
	utcCommit.CreatedAt = utc
	b, sumB, err := utcCommit.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if string(a) != string(b) || sumA != sumB {
		t.Fatalf("same instant produced different bytes:\n%s\n%s", a, b)
	}
	if !strings.Contains(string(a), `"created_at":"2026-12-05T10:00:00.123456789Z"`) {
		t.Fatalf("created_at not in UTC: %s", a)
	}
}

func TestManifestEncodeSortsEntries(t *testing.T) {
	mtime := time.Date(2026, 12, 4, 18, 30, 0, 0, time.UTC)
	entries := []Entry{
		{File: hashB, Mode: 420, MTime: &mtime, Path: "logo/main.psd", Size: 734003200},
		{File: hashA, Mode: 420, Path: "a.txt", Size: 0},
	}

	data, sum, err := Manifest{Entries: entries, Schema: 1}.Encode()
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	want := `{"entries":[{"file":"` + hashA + `","mode":420,"mtime":null,"path":"a.txt","size":0},` +
		`{"file":"` + hashB + `","mode":420,"mtime":"2026-12-04T18:30:00Z","path":"logo/main.psd","size":734003200}],"schema":1}`
	if string(data) != want {
		t.Errorf("bytes\n got: %s\nwant: %s", data, want)
	}

	reversed, sum2, err := Manifest{Entries: []Entry{entries[1], entries[0]}, Schema: 1}.Encode()
	if err != nil {
		t.Fatalf("Encode reversed: %v", err)
	}
	if string(reversed) != string(data) || sum2 != sum {
		t.Errorf("entry order changed the canonical form")
	}
}

func TestEmptyManifest(t *testing.T) {
	data, _, err := Manifest{Schema: 1}.Encode()
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if want := `{"entries":[],"schema":1}`; string(data) != want {
		t.Errorf("got %s, want %s", data, want)
	}
}

func TestManifestKeepsLargeIntegers(t *testing.T) {
	const size = int64(9007199254740993) // 2^53 + 1
	data, _, err := Manifest{Entries: []Entry{{File: hashA, Mode: 420, Path: "big.bin", Size: size}}, Schema: 1}.Encode()
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if !strings.Contains(string(data), `"size":9007199254740993`) {
		t.Errorf("size lost precision: %s", data)
	}
}

func TestFileIndexEncode(t *testing.T) {
	f := FileIndex{
		ChunkSize: 8388608,
		Chunker:   "fixed",
		Chunks:    []Chunk{{Hash: hashB, Size: 8388608}, {Hash: hashC, Size: 100}},
		File:      hashA,
		Schema:    1,
		Size:      8388708,
	}
	data, _, err := f.Encode()
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	want := `{"chunk_size":8388608,"chunker":"fixed","chunks":[{"hash":"` + hashB + `","size":8388608},` +
		`{"hash":"` + hashC + `","size":100}],"file":"` + hashA + `","schema":1,"size":8388708}`
	if string(data) != want {
		t.Errorf("bytes\n got: %s\nwant: %s", data, want)
	}
}

func TestValidationErrors(t *testing.T) {
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	zero := time.Time{}
	validCommit := Commit{Author: Author{Name: "Dev"}, CreatedAt: now, Manifest: hashA, Schema: 1}
	validEntry := Entry{File: hashA, Mode: 420, Path: "a.txt"}
	validChunk := Chunk{Hash: hashB, Size: 8}

	tests := []struct {
		name string
		run  func() error
	}{
		{"commit schema", func() error {
			c := validCommit
			c.Schema = 0
			_, _, err := c.Encode()
			return err
		}},
		{"commit manifest hash", func() error {
			c := validCommit
			c.Manifest = "nope"
			_, _, err := c.Encode()
			return err
		}},
		{"commit parent hash", func() error {
			c := validCommit
			c.Parent = "NOPE"
			_, _, err := c.Encode()
			return err
		}},
		{"commit author", func() error {
			c := validCommit
			c.Author.Name = " "
			_, _, err := c.Encode()
			return err
		}},
		{"commit time", func() error {
			c := validCommit
			c.CreatedAt = zero
			_, _, err := c.Encode()
			return err
		}},
		{"manifest schema", func() error {
			_, _, err := (Manifest{Schema: 2}).Encode()
			return err
		}},
		{"manifest duplicate path", func() error {
			_, _, err := (Manifest{Entries: []Entry{validEntry, validEntry}, Schema: 1}).Encode()
			return err
		}},
		{"manifest absolute path", func() error {
			e := validEntry
			e.Path = "/etc/passwd"
			_, _, err := (Manifest{Entries: []Entry{e}, Schema: 1}).Encode()
			return err
		}},
		{"manifest escaping path", func() error {
			e := validEntry
			e.Path = "a/../../b"
			_, _, err := (Manifest{Entries: []Entry{e}, Schema: 1}).Encode()
			return err
		}},
		{"manifest backslash path", func() error {
			e := validEntry
			e.Path = `a\b`
			_, _, err := (Manifest{Entries: []Entry{e}, Schema: 1}).Encode()
			return err
		}},
		{"manifest mode", func() error {
			e := validEntry
			e.Mode = 0o1000
			_, _, err := (Manifest{Entries: []Entry{e}, Schema: 1}).Encode()
			return err
		}},
		{"manifest zero mtime", func() error {
			e := validEntry
			e.MTime = &zero
			_, _, err := (Manifest{Entries: []Entry{e}, Schema: 1}).Encode()
			return err
		}},
		{"file index schema", func() error {
			f := FileIndex{ChunkSize: 8, Chunker: "fixed", Chunks: []Chunk{validChunk}, File: hashA, Size: 8}
			_, _, err := f.Encode()
			return err
		}},
		{"file index no chunks", func() error {
			f := FileIndex{ChunkSize: 8, Chunker: "fixed", File: hashA, Schema: 1}
			_, _, err := f.Encode()
			return err
		}},
		{"file index sum", func() error {
			f := FileIndex{ChunkSize: 8, Chunker: "fixed", Chunks: []Chunk{validChunk}, File: hashA, Schema: 1, Size: 9}
			_, _, err := f.Encode()
			return err
		}},
		{"file index short middle chunk", func() error {
			f := FileIndex{ChunkSize: 8, Chunker: "fixed", Chunks: []Chunk{validChunk, {Hash: hashC, Size: 4}, validChunk}, File: hashA, Schema: 1, Size: 20}
			_, _, err := f.Encode()
			return err
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.run(); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}
