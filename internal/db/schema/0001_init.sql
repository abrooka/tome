-- Repository tables.

CREATE TABLE repo (
    id              INTEGER PRIMARY KEY CHECK (id = 1),
    repo_id         TEXT NOT NULL,
    hash_algo       TEXT NOT NULL DEFAULT 'sha256',
    chunker         TEXT NOT NULL DEFAULT 'fixed',
    chunk_threshold INTEGER NOT NULL,
    chunk_size      INTEGER NOT NULL,
    format_version  INTEGER NOT NULL,
    created_at_ns   INTEGER NOT NULL
) STRICT;

CREATE TABLE refs (
    name          TEXT PRIMARY KEY,
    commit_hash   TEXT NOT NULL,
    rev           INTEGER NOT NULL DEFAULT 0 CHECK (rev >= 0),
    updated_at_ns INTEGER NOT NULL,
    updated_by    TEXT
) STRICT, WITHOUT ROWID;

CREATE TABLE commits (
    hash          TEXT PRIMARY KEY,
    parent_hash   TEXT,
    manifest_hash TEXT NOT NULL,
    author_name   TEXT NOT NULL,
    author_email  TEXT,
    message       TEXT NOT NULL,
    created_at_ns INTEGER NOT NULL
) STRICT;

CREATE INDEX commits_parent   ON commits(parent_hash);
CREATE INDEX commits_created  ON commits(created_at_ns);
CREATE INDEX commits_manifest ON commits(manifest_hash);

CREATE TABLE manifests (
    hash        TEXT PRIMARY KEY,
    entry_count INTEGER NOT NULL
) STRICT;

CREATE TABLE manifest_entries (
    manifest_hash TEXT NOT NULL,
    path          TEXT NOT NULL,
    path_fold     TEXT NOT NULL,
    file_hash     TEXT NOT NULL,
    size          INTEGER NOT NULL,
    mtime_ns      INTEGER,
    mode          INTEGER NOT NULL DEFAULT 420,
    PRIMARY KEY (manifest_hash, path),
    UNIQUE (manifest_hash, path_fold)
) STRICT, WITHOUT ROWID;

CREATE INDEX manifest_entries_path ON manifest_entries(path);
CREATE INDEX manifest_entries_file ON manifest_entries(file_hash);

CREATE TABLE files (
    file_hash   TEXT PRIMARY KEY,
    size        INTEGER NOT NULL,
    layout      TEXT NOT NULL CHECK (layout IN ('whole', 'chunked')),
    chunker     TEXT,
    chunk_size  INTEGER,
    chunk_count INTEGER NOT NULL DEFAULT 0
) STRICT;

CREATE TABLE file_chunks (
    file_hash  TEXT NOT NULL,
    seq        INTEGER NOT NULL,
    chunk_hash TEXT NOT NULL,
    chunk_size INTEGER NOT NULL,
    PRIMARY KEY (file_hash, seq)
) STRICT, WITHOUT ROWID;

CREATE INDEX file_chunks_hash ON file_chunks(chunk_hash);

-- Working-state tables.

CREATE TABLE work_index (
    path          TEXT PRIMARY KEY,
    path_fold     TEXT NOT NULL,
    size          INTEGER NOT NULL,
    mtime_ns      INTEGER,
    ctime_ns      INTEGER,
    file_id       TEXT,
    mode          INTEGER NOT NULL,
    file_hash     TEXT NOT NULL,
    indexed_at_ns INTEGER NOT NULL
) STRICT;

CREATE INDEX work_index_fold ON work_index(path_fold);

CREATE TABLE upstream_refs (
    name          TEXT PRIMARY KEY,
    commit_hash   TEXT NOT NULL,
    rev           INTEGER NOT NULL CHECK (rev >= 0),
    fetched_at_ns INTEGER NOT NULL
) STRICT, WITHOUT ROWID;

CREATE TABLE checkouts (
    id             TEXT PRIMARY KEY,
    target_commit  TEXT NOT NULL,
    state          TEXT NOT NULL CHECK (state IN ('running', 'done', 'failed', 'aborted')),
    started_at_ns  INTEGER NOT NULL,
    finished_at_ns INTEGER
) STRICT;

CREATE TABLE checkout_ops (
    id            TEXT PRIMARY KEY,
    checkout_id   TEXT NOT NULL,
    seq           INTEGER NOT NULL,
    path          TEXT NOT NULL,
    action        TEXT NOT NULL CHECK (action IN ('write', 'delete')),
    file_hash     TEXT,
    temp_path     TEXT,
    state         TEXT NOT NULL CHECK (state IN ('pending', 'done', 'failed')),
    error         TEXT,
    updated_at_ns INTEGER NOT NULL,
    UNIQUE (checkout_id, seq)
) STRICT;

CREATE INDEX checkout_ops_pending ON checkout_ops(checkout_id, state);

CREATE TABLE local_objects (
    hash         TEXT PRIMARY KEY,
    size         INTEGER NOT NULL,
    last_used_ns INTEGER NOT NULL
) STRICT;

CREATE INDEX local_objects_lru ON local_objects(last_used_ns);

CREATE TABLE pending_uploads (
    id            TEXT PRIMARY KEY,
    object_hash   TEXT NOT NULL,
    backend       TEXT NOT NULL,
    upload_id     TEXT NOT NULL,
    created_at_ns INTEGER NOT NULL,
    updated_at_ns INTEGER NOT NULL
) STRICT;
