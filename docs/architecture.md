# TOME Architecture

TOME (Tracked Object Manifest Engine) is a CLI for versioning large binary
assets. It stores immutable, content-addressed objects in a pluggable storage
layer and records snapshots ("manifests") of the working tree in commits.
History is linear: every commit has at most one parent, and clients pull the
latest remote state before pushing.

## Concepts

- **Storage layer** — the backend that holds repository data. It can be a local
  folder, a mounted volume (NAS, network drive), an object store (S3, COS, OSS,
  MinIO), or a future adapter. Adapters expose capabilities such as atomic
  rename, conditional writes, multipart upload, maximum object size and
  checksum support; the core picks strategies based on those capabilities.
- **Server** — an optional coordination program (`tome serve`). It owns the
  repository metadata and validates pushes. A server is not required for
  single-user workflows, and it is a separate role from the storage layer: the
  same repository can use any supported storage backend behind a server.
- **Work tree** — the directory containing the user's files. The adjacent
  `.tome/` directory holds local state only.
- **Object** — immutable bytes addressed by the SHA-256 of their content.
  Objects are never overwritten.
- **Chunk** — an object that is a piece of a larger file. Small files are
  stored as a single object; large files are split above a threshold.
- **File index** — for a chunked file, the ordered list of chunk hashes plus
  the whole-file hash.
- **Manifest** — a snapshot of the work tree: logical path to file hash and
  file metadata.
- **Commit** — a content-addressed immutable object containing the parent,
  author, message, timestamp and manifest hash.
- **Branch** — a named pointer to a commit.

## Operating modes

### Local mode

`tome init --mode local` uses a folder-backed storage layer. There is no server
process; the client opens the repository metadata in the storage layer
directly. This mode has zero runtime dependencies and assumes a single writer.

Local mode requires a metadata backend with file semantics: random writes,
reliable file locking and atomic rename. A local folder or a mounted volume
qualifies; object storage does not, because it cannot host a SQLite database.
Object storage is supported as a blob backend in server mode.

### Server mode

`tome init --mode server --endpoint <url> --repo <name>` keeps authoritative
metadata on the server. The working copy stores a local metadata cache in
`.tome/repo.db`, stages objects in the local `.tome/objects` cache so commits
work offline, and exchanges commit bundles with the server over `/v1`; push
uploads any objects the server is missing first. `--token` authenticates the
client if the server requires it. Clients never write the storage layer's
`_meta/` directory. The server (`tome serve --storage <dir>`) owns the storage
layer and can host many repositories under one root. `tome clone <endpoint>
<repo> <dir>` initializes such a working copy and checks out the branch in one
step.

### One binary

Client and server are the same binary; the `serve` subcommand selects the
server role. A host can act as both: run the server for one repository and
clone a different repository from another remote.

## Source of truth

- Local mode: the metadata database in the storage layer is authoritative.
- Server mode: metadata owned by the server is authoritative.
- The local `.tome/` directory is always a rebuildable cache plus working state
  (stat index, checkout journal, object cache). `tome fsck --rebuild` recreates
  it from the authoritative source.
- Local corruption or tampering must not be able to damage the remote:
  metadata updates go through the server (server mode) or through the shared
  database (local mode, single writer), and objects are immutable.

## Repository layout

Working copy:

```text
<worktree>/
├── .tome/
│   ├── config.toml    # remote, author, chunker settings, index mode
│   ├── meta.db        # working DB: stat index, journal, caches (rebuildable)
│   ├── repo.db        # server mode only: repository metadata cache
│   ├── objects/       # immutable local object cache
│   └── tmp/           # staging for atomic downloads, uploads and assembly
└── ... user files
```

Storage layer:

```text
<storage>/
├── _meta/
│   ├── format                          # format version
│   ├── refs/heads/<branch>.json        # branch pointers
│   ├── commits/<aa>/<hash>.json        # commit objects
│   ├── manifests/<aa>/<hash>.json      # snapshot manifests
│   ├── files/<aa>/<file-hash>.json     # chunk lists for chunked files
│   └── repo.db                         # metadata DB (authoritative in local
│                                       # mode; owned by the server in server
│                                       # mode, which stores it under <root>/<repo>/_meta)
├── objects/
│   ├── <aa>/<hash>                     # immutable whole files and chunks
│   └── tmp/<uuid>                      # upload staging
```

## Canonical objects

All metadata objects are UTF-8 JSON with sorted keys, LF line endings and no
insignificant whitespace. An object's hash is the SHA-256 of its canonical
bytes, so the same logical content always produces the same hash.

Commit:

```json
{
  "author": { "email": "dev@example.com", "name": "Dev" },
  "created_at": "2026-12-05T10:00:00.123456789Z",
  "manifest": "<sha256>",
  "message": "Update cover art",
  "parent": "<sha256>",
  "schema": 1
}
```

The branch name is not part of the commit; branches are pointers only.

Manifest:

```json
{
  "entries": [
    {
      "path": "logo/main.psd",
      "file": "<sha256>",
      "size": 734003200,
      "mtime": "2026-12-04T18:30:00Z",
      "mode": 420
    }
  ],
  "schema": 1
}
```

Entries are sorted by path. Change detection uses the path and file hash only;
`mtime` is preserved metadata and is restored on checkout (see
[Working Copy Design](worktree.md)).

## Data model overview

SQLite databases share one schema (see [SQLite Schema](schema.md)):

- `repo.db` — authoritative metadata: refs, commits, manifests, manifest
  entries, files and chunks. In local mode it lives in the storage layer; in
  server mode it is owned by the server and the client keeps a cache copy at
  `.tome/repo.db`.
- `.tome/meta.db` — working state for one work tree: stat index, checkout
  state and journal, object cache and pending uploads.

The working database is always rebuildable and never becomes the source of
truth.

## Paths

Paths are stored as UTF-8 with `/` separators, relative to the work tree root.
Absolute paths, `..` and backslashes are rejected. Platform-specific case
handling and Unicode normalization are described in
[Working Copy Design](worktree.md).

## Design constraints

- Commits are full snapshots; diffs are not stored.
- Small files are stored as a single object; large files are chunked above a
  configurable threshold, with fixed-size or content-defined (`fastcdc`)
  boundaries. The whole-file hash is always recorded.
- History is linear; no DAG merges.
- Objects are immutable and never overwritten.
- Code, comments, commit messages and user-facing README are written in
  English.

## Out of scope for v1

- Serverless metadata protocols on object storage.
- Signed commits and verified authorship.
- Symlinks, hardlinks and alternate data streams.
