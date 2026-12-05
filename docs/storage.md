# Storage Layer and Object Design

The storage layer holds immutable objects and repository metadata. It is
accessed either directly by the client (local mode, folder-backed) or only by
the server (server mode). Every adapter exposes a capability set so the core
can choose strategies that the backend actually supports.

## Adapter capabilities

| Capability | Used for |
| --- | --- |
| atomic rename | local folder cache, staging, metadata updates |
| conditional put (`If-Match` / `If-None-Match`) | future serverless ref updates |
| multipart upload, minimum part size, maximum parts | very large single objects |
| maximum object size | deciding whether chunking is mandatory |
| checksum on put/head (SHA-256, MD5, CRC) | cheap remote verification |

Initial adapters:

- **Folder** — local directory or mounted volume. Uses atomic rename and
  provides file semantics; can host the metadata database in local mode.
- **HTTP (server mode)** — client-side adapter that streams objects to the
  coordination server, which verifies each upload against its hash. Listing
  and deletion are server-side operations and are not exposed to clients.
- **S3 / COS / OSS** — object storage through any S3-compatible service
  (AWS S3, MinIO, Tencent COS, Alibaba OSS). Requires server mode because
  the metadata database cannot live there: `tome serve --s3-bucket <bucket>`
  keeps metadata under `--storage` and writes objects to
  `<s3-prefix>/<repo>/objects/...`. Credentials come from
  `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY` and `AWS_SESSION_TOKEN`;
  `--s3-endpoint`, `--s3-region`, `--s3-path-style` and `--s3-insecure`
  select the service. Every object fits one PUT because the tool chunks
  large files itself.
- **Future adapters** — NAS/WebDAV/cloud drives. They may cap object size or
  lack multipart, which is why the tool chunks large files itself instead of
  relying on backend features.

## Hashing

- SHA-256 everywhere. Object keys are lowercase hex.
- The whole-file hash is always computed (streaming) and recorded, even for
  chunked files. It is the file's identity in manifests and the final
  integrity check after assembly.
- Downloads are verified against their key before being moved into the local
  cache. A corrupted transfer must never poison the cache.

## Chunking

Chunking happens in the tool, not in the backend, so that adapters with
different limits behave the same way.

Per-repository settings are fixed at init and recorded per file:

- `chunk_threshold` — files at or below this size are stored as one object.
- `chunk_size` — fixed chunk size for `fixed`, target average size for
  `fastcdc`.
- `chunker` — algorithm identifier, `fixed` (default) or `fastcdc`
  (content-defined). `tome init --chunker fastcdc` selects it; it is recorded
  per file so both kinds of chunk list remain readable.

Proposed defaults: threshold 64 MiB, chunk size 8 MiB. They are configurable
when the repository is created; changing them affects only future commits.

### Small files

A file at or below the threshold is stored as a single object keyed by its
whole-file hash. Semantically it is a one-chunk file, but no chunk list is
written.

### Large files

A file above the threshold is split into chunks. Chunks are stored as objects
keyed by chunk hash. The ordered chunk list is stored in a **file index**
object keyed by the whole-file hash:

```json
{
  "schema": 1,
  "file": "<sha256 of the whole file>",
  "size": 734003200,
  "chunker": "fixed",
  "chunk_size": 8388608,
  "chunks": [
    { "hash": "<sha256>", "size": 8388608 },
    { "hash": "<sha256>", "size": 8388608 }
  ]
}
```

Consequences:

- Identical chunks are stored once and shared across files and versions.
  Uploads skip chunks that already exist.
- A transfer can resume at chunk granularity. Commits upload chunks with a
  bounded pool of four workers while still streaming the file, and checkout
  prefetches chunks into the cache the same way before assembly, so a large
  file does not serialize on round trips.
- The whole-file hash still identifies the file; manifests never point at
  chunks directly.
- Fixed-size chunking only deduplicates content that stays aligned. `fastcdc`
  cuts on content-defined boundaries (gear rolling hash, minimum 1/4 and
  maximum 4x the target) so an insertion near the start of a file leaves the
  following chunks intact. Boundaries depend only on the file content and the
  target size.

## Upload flow

1. Hash the file. If the resulting object (whole file or chunk set) is
   already present, skip it.
2. For a small file: upload one object.
3. For a large file: upload missing chunks, then upload the file index.
4. Write the manifest and commit objects.
5. Update the branch ref last, so a commit is only visible after everything it
   references exists. In server mode the server records the commit when it is
   pushed and advances the ref with compare-and-swap.

Interrupted uploads leave unreachable objects. They are invisible to readers
because no ref points at them, and are removed by garbage collection.

## Atomicity

An object key must only become visible when its content is complete, so that
"exists" always means "complete".

Strategies, in order of preference:

1. Atomic single PUT with a checksum (most object stores, local folder).
2. Upload to `objects/tmp/<uuid>`, then a server-side copy to the final key.
3. Multipart upload completed explicitly; object is invisible until
   `CompleteMultipartUpload`. Abort incomplete multipart uploads on failure.

Staging keys and incomplete multipart uploads are cleaned by a lifecycle rule
when the backend supports one (for example, delete `objects/tmp/` after seven
days).

## Download and local cache

- Objects are cached under `.tome/objects/<aa>/<hash>`, mirroring the remote
  layout. Reads prefer the cache and fall back to the backend.
- On a remote read the bytes are streamed to the destination and to a temp file
  in the cache directory, which is renamed into place at end of stream. Cache
  writes are best effort and never fail a checkout.
- Verification happens on use: chunk reads verify each chunk hash and every
  checkout verifies the whole-file hash. A failed check evicts the cached
  object so the next attempt fetches it from the backend again.
- The cache is content-addressed and rebuildable: it is safe to delete at any
  time. `tome gc` also prunes cached objects not reachable from any ref.
  `tome gc --max-size <bytes>` bounds the cache instead: unreferenced entries
  are evicted oldest first until the cache fits, while objects any local ref
  reaches are always kept, so unpushed commits keep their content.

## Deduplication

- Identical bytes are stored once, whether as a whole file or as a chunk.
- Deduplication is scoped to one repository's storage layer. Cross-repository
  deduplication is not planned.

## Garbage collection and verification

Reachability: refs → commits → manifests → file indexes → chunks.

- `tome gc [--grace 1h]` prunes commits, manifests and files unreachable from
  local branches, then removes objects nothing references. Objects newer than
  the grace period are kept, so a concurrent commit that has uploaded objects
  but not written its ref yet is safe. A terminal's standard error reports the
  pruned metadata, the objects deleted and, with `--max-size`, the cached
  objects evicted as the pass runs. In server mode the client requests the
  same reporting with `?progress=1`; the server streams newline-delimited
  progress documents before its result, and servers that ignore the query
  return the plain JSON result.
  `--dry-run` reports counts; `--json` returns the same counts plus the cache
  trim totals.
- `tome verify [--local] [--remote] [--repair]`:
  - default or `--remote`: in server mode the server rehashes its stored
    objects and cross-checks refs, commits, manifests and file metadata, so
    nothing is downloaded; in local mode the backend directory is read
    directly.
  - `--local`: re-hash only the objects present in the local cache;
    `--repair` evicts corrupt entries and downloads fresh copies. Progress
    lines on standard error count the cached objects rehashed so far.

## Reading stored content

- `tome show <commit>:<path>` writes one file from a branch name or commit hash
  prefix to stdout without touching the work tree. Content is read through the
  local object cache (downloaded on demand in server mode) and its hash is
  verified while streaming. Every 64 MiB it reports the bytes streamed so far
  to a terminal's standard error.
- `tome ls <commit>` prints each path a commit snapshot records, sorted by
  path, as its size and path. `<commit>` accepts a branch name or commit hash
  prefix, like `show`.
- `tome diff [<commit>] [<commit>]` prints added, modified and deleted paths
  between two snapshots as `A`, `M` (old and new size) and `D`, sorted by path.
  With no arguments it compares the work tree against the branch head.
- In server mode a branch or commit these commands cannot resolve locally is
  fetched from the server first, so they work on a fresh working copy without
  an explicit `tome pull` or checkout.

## Export and migration

- `tome export` materializes a branch or commit into a plain directory without
  `.tome/`. `--force` writes into a non-empty directory; `--clean` also removes
  tracked and untracked entries that the snapshot does not contain, so the
  directory mirrors it exactly. `--dry-run` classifies the entries against the
  target directory -- files to write, files already matching, entries `--clean`
  would remove -- and reports a non-empty directory that would block the
  export, without touching the directory. `--json` prints the same plan as
  `commit`, `files`, `unchanged`, `removed` and `blocked`. Before removing or
  writing anything, `tome export` checks every target for exclusive access, so
  an open file stops the export with an error naming it. While it writes,
  export reports files and bytes to a terminal's standard error, like
  checkout.
- `tome remote migrate <path>` copies every object and the repository metadata
  to a new local remote, hashing each object as it goes. Objects already
  present at the destination are re-hashed instead of copied, so an interrupted
  migration resumes. While it copies, it reports objects processed against the
  total and bytes copied to a terminal's standard error. The working copy
  configuration moves to the new remote; the old remote stays untouched until
  the user removes it. `--dry-run` reports the objects to copy and the bytes
  total, the objects already present and whether the metadata would be copied,
  without writing or moving the configuration; `--json` returns `destination`,
  `objects`, `present`, `bytes` and `metadata`.
