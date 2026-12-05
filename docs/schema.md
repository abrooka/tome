# SQLite Schema

TOME uses SQLite databases built from the same schema:

- **Repository database** (`repo.db`) — authoritative metadata. In local mode
  it lives in the storage layer and the client opens it directly. In server
  mode it is owned by the server.
- **Local repository cache** (`.tome/repo.db`) — server mode only: the
  repository tables fetched from the server.
- **Working database** (`.tome/meta.db`) — local state for one working copy:
  stat index, checkout journal, object cache and pending uploads.

Repository tables may be empty or partial in the local cache (for example,
commits that have not been fetched yet), so there are **no foreign keys**;
referential rules are enforced in code and by the server. Working-state tables
are unused in a repository database.

## Conventions

- `STRICT` tables; SQLite 3.37 or newer.
- Hashes are lowercase hex SHA-256 in `TEXT` (64 characters). Binary encoding
  can be introduced later with a schema migration.
- Times are Unix epoch nanoseconds in `INTEGER` (UTC). Canonical metadata
  objects use RFC 3339 with nanoseconds; conversion happens in code.
- Paths are UTF-8 in NFC with `/` separators. `path_fold` is the NFC case-folded
  path, computed in Go; it prevents case-only collisions that would be
  impossible to check out on Windows or macOS.
- The same schema version is tracked with `PRAGMA user_version`; migrations
  are forward-only.

Database open pragmas:

```sql
PRAGMA journal_mode = WAL;
PRAGMA synchronous = NORMAL;
PRAGMA foreign_keys = OFF;
PRAGMA busy_timeout = 5000;
PRAGMA application_id = 0x544F4D45;  -- "TOME"
PRAGMA user_version = 3;  -- latest embedded migration
```

WAL requires a local filesystem. A repository database on an unreliable
network share is not supported; use server mode there.

## Repository tables

```sql
CREATE TABLE repo (
    id              INTEGER PRIMARY KEY CHECK (id = 1),
    repo_id         TEXT NOT NULL,             -- random UUID, stable identity
    hash_algo       TEXT NOT NULL DEFAULT 'sha256',
    chunker         TEXT NOT NULL DEFAULT 'fixed',
    chunk_threshold INTEGER NOT NULL,          -- bytes
    chunk_size      INTEGER NOT NULL,          -- bytes
    format_version  INTEGER NOT NULL,
    created_at_ns   INTEGER NOT NULL
) STRICT;

-- Branch pointers. In server mode a client's refs track local heads;
-- the server's refs are authoritative.
CREATE TABLE refs (
    name          TEXT PRIMARY KEY,            -- branch name, e.g. 'main'
    commit_hash   TEXT NOT NULL,
    rev           INTEGER NOT NULL DEFAULT 0 CHECK (rev >= 0),
    updated_at_ns INTEGER NOT NULL,
    updated_by    TEXT
) STRICT, WITHOUT ROWID;

CREATE TABLE commits (
    hash           TEXT PRIMARY KEY,
    parent_hash    TEXT,                       -- NULL for the root commit
    manifest_hash  TEXT NOT NULL,
    author_name    TEXT NOT NULL,
    author_email   TEXT,
    message        TEXT NOT NULL,
    created_at_ns  INTEGER NOT NULL,           -- author timestamp
    received_at_ns INTEGER NOT NULL            -- when this database received it
) STRICT;

CREATE INDEX commits_parent   ON commits(parent_hash);
CREATE INDEX commits_created  ON commits(created_at_ns);
CREATE INDEX commits_manifest ON commits(manifest_hash);
CREATE INDEX commits_received ON commits(received_at_ns);

CREATE TABLE manifests (
    hash        TEXT PRIMARY KEY,
    entry_count INTEGER NOT NULL
) STRICT;

-- One row per file in one manifest. Manifests are deduplicated: commits that
-- contain the same snapshot share a manifest hash.
CREATE TABLE manifest_entries (
    manifest_hash TEXT NOT NULL,
    path          TEXT NOT NULL,
    path_fold     TEXT NOT NULL,
    file_hash     TEXT NOT NULL,               -- whole-file SHA-256
    size          INTEGER NOT NULL,
    mtime_ns      INTEGER,                     -- NULL when unknown
    mode          INTEGER NOT NULL DEFAULT 420,
    PRIMARY KEY (manifest_hash, path),
    UNIQUE (manifest_hash, path_fold)
) STRICT, WITHOUT ROWID;

CREATE INDEX manifest_entries_path ON manifest_entries(path);
CREATE INDEX manifest_entries_file ON manifest_entries(file_hash);

-- Content identity of every file. Chunk metadata is recorded here so that
-- whole files and chunked files share one identity space.
CREATE TABLE files (
    file_hash   TEXT PRIMARY KEY,
    size        INTEGER NOT NULL,
    layout      TEXT NOT NULL CHECK (layout IN ('whole', 'chunked')),
    chunker     TEXT,                          -- NULL for whole files
    chunk_size  INTEGER,                       -- NULL for whole files
    chunk_count INTEGER NOT NULL DEFAULT 0
) STRICT;

CREATE TABLE file_chunks (
    file_hash  TEXT NOT NULL,
    seq        INTEGER NOT NULL,               -- 0-based, contiguous
    chunk_hash TEXT NOT NULL,
    chunk_size INTEGER NOT NULL,
    PRIMARY KEY (file_hash, seq)
) STRICT, WITHOUT ROWID;

CREATE INDEX file_chunks_hash ON file_chunks(chunk_hash);
```

### Notes

- `commits` has no branch column. Branches are pointers; rebasing rewrites
  commit hashes without touching manifests.
- `received_at_ns` is when the metadata reached this database, not when the
  commit was authored. The server prunes commits that no ref reaches once
  this timestamp is older than the garbage-collection grace period.
- `refs.rev` is the compare-and-swap revision. Local mode updates it in a
  transaction; server mode performs the same check server-side.
- `manifests` and `manifest_entries` are shared by every commit with the same
  snapshot, so row growth follows distinct snapshots, not commit count.
- `files` exists for both layouts: a whole file has `layout = 'whole'` and no
  `file_chunks` rows, so its object is addressed by `file_hash`. A chunked file
  has `chunker`, `chunk_size`, and its ordered chunks in `file_chunks`. The
  whole-file hash always identifies the file; the chunk list is an
  implementation detail of storage.
- `manifest_entries.size` mirrors the canonical manifest; `files.size` is the
  authoritative size of the content. They must agree.
- `mode` stores POSIX permission bits; Windows uses the default `0644`.

## Working-state tables

These tables live only in the working database. In server mode the client
keeps repository tables in `.tome/repo.db`, a cache of the server state.

```sql
-- Stat cache. A file is unchanged only when the whole signature matches.
CREATE TABLE work_index (
    path          TEXT PRIMARY KEY,
    path_fold     TEXT NOT NULL,
    size          INTEGER NOT NULL,
    mtime_ns      INTEGER,
    ctime_ns      INTEGER,                     -- POSIX ctime / Windows ChangeTime
    file_id       TEXT,                        -- "dev:ino" or "volume:fileid"
    mode          INTEGER NOT NULL,
    file_hash     TEXT NOT NULL,
    indexed_at_ns INTEGER NOT NULL             -- when this signature was recorded
) STRICT;

CREATE INDEX work_index_fold ON work_index(path_fold);

-- The commit the work tree last matched. Empty before the first commit.
CREATE TABLE checkout_state (
    id            INTEGER PRIMARY KEY CHECK (id = 1),
    commit_hash   TEXT NOT NULL,
    updated_at_ns INTEGER NOT NULL
) STRICT;

-- Cached view of the server's refs. Unused in local mode.
CREATE TABLE upstream_refs (
    name          TEXT PRIMARY KEY,
    commit_hash   TEXT NOT NULL,
    rev           INTEGER NOT NULL CHECK (rev >= 0),
    fetched_at_ns INTEGER NOT NULL
) STRICT, WITHOUT ROWID;

-- Resumable checkout runs.
CREATE TABLE checkouts (
    id             TEXT PRIMARY KEY,           -- UUID
    target_commit  TEXT NOT NULL,
    state          TEXT NOT NULL CHECK (state IN ('running', 'done', 'failed', 'aborted')),
    started_at_ns  INTEGER NOT NULL,
    finished_at_ns INTEGER
) STRICT;

CREATE TABLE checkout_ops (
    id            TEXT PRIMARY KEY,            -- UUID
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

-- Local immutable object cache, evicted by LRU or gc.
CREATE TABLE local_objects (
    hash         TEXT PRIMARY KEY,
    size         INTEGER NOT NULL,
    last_used_ns INTEGER NOT NULL
) STRICT;

CREATE INDEX local_objects_lru ON local_objects(last_used_ns);

-- Multipart uploads that can be resumed on backends that support them.
CREATE TABLE pending_uploads (
    id            TEXT PRIMARY KEY,            -- UUID
    object_hash   TEXT NOT NULL,
    backend       TEXT NOT NULL,
    upload_id     TEXT NOT NULL,
    created_at_ns INTEGER NOT NULL,
    updated_at_ns INTEGER NOT NULL
) STRICT;

INSERT INTO repo (id, repo_id, chunk_threshold, chunk_size, format_version, created_at_ns)
VALUES (1, lower(hex(randomblob(16))), 67108864, 8388608, 1, unixepoch() * 1000000000);
```

### Notes

- `work_index` is disposable: it can be rebuilt by scanning the work tree and
  hashing files.
- `ctime_ns` and `file_id` are nullable for filesystems that cannot provide
  them; when they are unreliable, the repository uses strict hashing instead of
  the stat cache.
- `indexed_at_ns` supports the racy-timestamp rule: a file whose mtime is not
  older than this value is re-hashed.
- `checkout_state` records the last commit the work tree matched. `switch` and
  `pull` diff the work tree against it (not the branch head) to distinguish
  local edits from files left stale by an external commit. It is updated after
  `commit`, `switch` and `pull`.
- `checkouts` and `checkout_ops` are the checkout journal. One `checkouts` row
  per `switch` or `pull` records the target commit and state; one
  `checkout_ops` row per planned write or delete records progress, so an open
  journal can be resumed.
- `upstream_refs` is what push uses for compare-and-swap; local `refs` remain
  the user's branch heads and may be ahead of the server.
- `gc` walks refs through their commit parents and manifests, prunes
  unreachable commits, manifests, files and chunks, then deletes their storage
  objects. It refuses while a checkout journal is open.

## Example queries

Status of the current branch (modified, added, deleted):

```sql
WITH target AS (
    SELECT manifest_hash FROM commits
    WHERE hash = (SELECT commit_hash FROM refs WHERE name = :branch)
)
SELECT 'modified' AS state, w.path
FROM work_index w
JOIN manifest_entries m
  ON m.manifest_hash = (SELECT manifest_hash FROM target)
 AND m.path = w.path
WHERE w.file_hash <> m.file_hash
UNION ALL
SELECT 'added', w.path
FROM work_index w
WHERE NOT EXISTS (
    SELECT 1 FROM manifest_entries m
    WHERE m.manifest_hash = (SELECT manifest_hash FROM target)
      AND m.path = w.path
)
UNION ALL
SELECT 'deleted', m.path
FROM manifest_entries m
WHERE m.manifest_hash = (SELECT manifest_hash FROM target)
  AND NOT EXISTS (SELECT 1 FROM work_index w WHERE w.path = m.path);
```

History of one path:

```sql
SELECT c.hash, c.created_at_ns, c.message
FROM commits c
JOIN manifest_entries m ON m.manifest_hash = c.manifest_hash
WHERE m.path = :path
ORDER BY c.created_at_ns DESC;
```

Reachable physical objects for garbage collection (sketch):

```sql
WITH RECURSIVE
reachable_commits(hash) AS (
    SELECT commit_hash FROM refs
    UNION
    SELECT commit_hash FROM upstream_refs
    UNION
    SELECT c.parent_hash
    FROM commits c
    JOIN reachable_commits r ON c.hash = r.hash
    WHERE c.parent_hash IS NOT NULL
),
reachable_manifests(hash) AS (
    SELECT DISTINCT manifest_hash
    FROM commits
    WHERE hash IN (SELECT hash FROM reachable_commits)
),
reachable_files(hash) AS (
    SELECT DISTINCT file_hash
    FROM manifest_entries
    WHERE manifest_hash IN (SELECT hash FROM reachable_manifests)
)
SELECT file_hash AS object_hash FROM files
WHERE layout = 'whole' AND file_hash IN (SELECT hash FROM reachable_files)
UNION
SELECT chunk_hash FROM file_chunks
WHERE file_hash IN (SELECT hash FROM reachable_files);
```

## Migration policy

- Schema version lives in `PRAGMA user_version`.
- Migrations are ordered, forward-only SQL files applied inside a transaction.
- The object format has its own version (`repo.format_version` and
  `_meta/format`); database and object format versions are validated
  independently.
- A working database is always rebuildable, so a client that fails to migrate
  can delete it and re-clone. Repository databases require a backup before
  migration.
