# Collaboration, Sync and Server

Collaboration uses linear history: a commit has at most one parent, there is no
DAG merge, and a client must pull the latest remote state before pushing. This
is the Subversion/Perforce model, chosen to keep conflict handling predictable
for binary assets.

## Branch refs

A branch is a pointer stored at `_meta/refs/heads/<branch>.json`:

```json
{
  "commit": "<sha256>",
  "rev": 7,
  "updated_at": "2026-12-05T10:00:00Z",
  "updated_by": "dev@example.com"
}
```

Ref updates are compare-and-swap: the writer sends the revision it expects,
and the update is rejected if the ref has moved. In local mode this is a
database transaction; in server mode it is a server-side atomic operation.
Conditional object writes (`If-Match`) could support future serverless refs.

## Push

1. Upload missing chunks and objects. Uploads are idempotent; existing objects
   are skipped.
2. Upload manifests, file indexes and commit objects. These are content
   addressed and immutable, so re-uploading is harmless.
3. Update the branch ref with compare-and-swap.

A push is rejected when the local commit's parent is not the current remote
head. The client then offers `tome rebase`.

Server-side validation before accepting a ref update:

- the new commits form a linear chain ending at the current head;
- every referenced manifest, file index and chunk exists, with matching sizes
  and, where available, checksums;
- commit and manifest bytes hash to their declared ids;
- the caller is authenticated and authorized for the repository.

## Fetch and pull

- `tome fetch` updates local metadata (refs, commits, manifests) without
  touching the work tree.
- `tome pull` fast-forwards the work tree when the local head is an ancestor
  of the remote head. Otherwise it instructs the user to rebase.
- `tome push` requires the local head to be the remote head; anything else is
  rejected and the user is told to pull and rebase.

## Rebase

Rebase replays each local commit onto the new base. Because commits are full
snapshots, each replay is a three-way merge per path:

- base — the manifest of the local commit's old parent;
- ours — the manifest of the local commit;
- theirs — the manifest of the new base (current remote head).

Conflict detection only needs manifests, so hashes are compared without
downloading blobs.

| base | ours | theirs | result |
| --- | --- | --- | --- |
| unchanged | unchanged | changed | take theirs |
| unchanged | changed | unchanged | take ours |
| unchanged | changed to X | changed to X | keep either |
| unchanged | deleted | unchanged | delete |
| unchanged | deleted | modified | conflict |
| unchanged | modified | deleted | conflict |
| unchanged | deleted | deleted | delete |
| unchanged | changed to X | changed to Y | conflict if X != Y |

Conflict choices:

- **keep local** — keep the replayed commit's file;
- **take remote** — use the current head's file;
- **keep both** — keep the local file and add the remote file under a
  deterministic name (append `.remote` before the extension; the replay keeps
  the local file under its original path).

Resolving a conflict completes the replay of that commit. Rebasing rewrites
commit hashes, preserves author and timestamps, and never rewrites blobs. The
work tree is updated to the new head after rebase, using the normal checkout
rules.

## Server responsibilities

`tome serve` is a thin coordination layer:

- compare-and-swap branch refs and linear-history validation;
- referential integrity checks (objects exist and are complete);
- authentication, per-repository authorization and an audit log;
- presigned URL issuance, or proxying, so clients need no storage credentials;
- remote garbage collection;
- repository registry and quotas;
- API version negotiation.

The server does not re-hash uploaded content in v1. It validates existence,
size and, when the backend stores checksums, the checksum reported by a HEAD
request. Full integrity checks are available through `tome verify`.

## Remote garbage collection

Mark and sweep:

1. Mark from all branch refs through commits, manifests, file indexes and
   chunks.
2. Sweep unreachable objects after a grace period, so interrupted pushes and
   deleted branches can be recovered temporarily.
3. Incomplete multipart uploads and `objects/tmp/` entries are removed by the
   lifecycle rule or by the same sweep.

Commits reachable from any ref are immutable and never removed.

## Authentication and trust

- Clients compute content hashes; the server validates structure, existence
  and sizes.
- Downloads are always hash-verified by the client before entering the cache.
- The commit `author` field is informational and can be asserted by the
  client. The authenticated identity is recorded by the server alongside the
  push. Signed commits are out of scope for v1.

## Deployment and compatibility

- Client and server are one binary; `tome serve` selects the server role.
- The server listens on localhost by default. Exposing it beyond the machine
  requires a token and TLS.
- A server host can also act as a client of another remote (for example,
  cloning from a second server); that is just another repository endpoint.
- The HTTP API is versioned (`/v1`) with a minimum supported client version.
- The on-disk format is versioned by `_meta/format`; both client and server
  refuse to operate on an unsupported format and offer migration.
- Local mode relies on SQLite transactions and a single writer. A metadata
  database on an unreliable network share is not supported; use server mode
  there.
