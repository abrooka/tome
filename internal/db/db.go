package db

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"net/url"
	"path/filepath"
	"sort"
	"strings"

	_ "modernc.org/sqlite"
)

//go:embed schema/*.sql
var schemaFS embed.FS

// SchemaVersion is the latest embedded schema version.
const SchemaVersion = 1

// Open opens a SQLite database with the pragmas required by TOME.
func Open(path string) (*sql.DB, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}

	p := filepath.ToSlash(abs)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	u := url.URL{Scheme: "file", Path: p}
	q := u.Query()
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "synchronous(NORMAL)")
	q.Add("_pragma", "foreign_keys(0)")
	u.RawQuery = q.Encode()

	d, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	return d, nil
}

// Migrate applies embedded migrations up to SchemaVersion.
func Migrate(ctx context.Context, d *sql.DB) error {
	var current int
	if err := d.QueryRowContext(ctx, "PRAGMA user_version").Scan(&current); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}

	names, err := fs.Glob(schemaFS, "schema/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)

	for i, name := range names {
		version := i + 1
		if version <= current {
			continue
		}

		body, err := schemaFS.ReadFile(name)
		if err != nil {
			return err
		}

		tx, err := d.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, string(body)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("apply %s: %w", name, err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", version)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("set schema version: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// RepoOptions configures the single repo row.
type RepoOptions struct {
	RepoID         string
	Chunker        string
	ChunkThreshold int64
	ChunkSize      int64
	FormatVersion  int
	CreatedAtNS    int64
}

// InitRepo inserts the repo row if it does not exist yet.
func InitRepo(ctx context.Context, d *sql.DB, opts RepoOptions) error {
	_, err := d.ExecContext(ctx, `
		INSERT OR IGNORE INTO repo
			(id, repo_id, chunker, chunk_threshold, chunk_size, format_version, created_at_ns)
		VALUES (1, ?, ?, ?, ?, ?, ?)`,
		opts.RepoID, opts.Chunker, opts.ChunkThreshold, opts.ChunkSize,
		opts.FormatVersion, opts.CreatedAtNS)
	return err
}
