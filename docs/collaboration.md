# Collaboration, Sync and Server

Collaboration uses linear history: a commit has at most one parent, there is no
DAG merge, and a client must pull the latest remote state before pushing. This
is the Subversion/Perforce model, chosen to keep conflict handling predictable
for binary assets.

## Branch refs

A branch is a named pointer to a commit stored in the metadata database. In
server mode the server exposes it over HTTP:

```text
GET /v1/repos/<repo>/refs/<branch>

{
  "name": "main",
  "commit": "<sha256>",
  "rev": 7,
  "updated_at_ns": 1765000000000000000,
  "updated_by": ""
}
```

Ref updates are compare-and-swap: the client sends the revision it expects and
is rejected with `409` if the ref has moved. `expected_rev` 0 creates the
branch on a server that does not have it. A push also requires the new commits
to descend from the current head; unrelated history is rejected with `422`.

## Push

1. Commits write objects to the local `.tome/objects` cache, so creating a
   commit works while the server is unreachable. Push uploads every object the
   server is missing before the commit bundles. Uploads are idempotent;
   existing objects are skipped, and the server rejects content that does not
   hash to its key.
2. Push uploads the commit bundles between the server head and the local
   branch, oldest first. A bundle carries the commit, its manifest and the
   file indexes of chunked files; these are content addressed and immutable.
3. Push advances the branch ref with compare-and-swap.

A push is refused when the server head is not in the local history; the client
tells the user to pull first. Divergent local commits are replayed with
`tome rebase`. `tome push --dry-run` reports the commits and the missing
objects (with their byte count) a push would send, without uploading anything
or moving the ref. `--json` prints the same plan as `up_to_date`, `commits`,
`objects`, `object_bytes` and `commit`. While uploading, push prints progress
to a terminal's standard error: objects finished and bytes sent so far.

Server-side validation before accepting a ref update:

- the uploaded commits form a linear chain ending at the current head;
- every referenced file has metadata, and every whole-file or chunk object
  exists with the size the manifest declares;
- commit and manifest bytes hash to their declared ids and the bundle route
  names the commit it contains;
- the caller presents the configured bearer token.

## Fetch and pull

- `tome fetch` downloads the branch's commit chain down to the first commit it
  already has, stores the metadata locally and updates the upstream ref. It
  does not touch the work tree or the local branch. While it runs, fetch
  prints the commits received so far to a terminal's standard error.
- `tome switch <branch>` checks out a branch that exists only on the server by
  fetching its commits and creating the local ref at the fetched head.
  `tome switch <branch> --dry-run` reports the files the checkout would change,
  the local paths that would block it and the target paths another program
  holds open, without creating a local ref, touching the work tree or moving
  the current branch. `--json` returns `already_on`, `branch`, `files`,
  `conflicts`, `locked` and `commit`.
- `tome pull` fetches first, fast-forwards the local branch when the local
  head is an ancestor of the server head, and checks out the result. If the
  local branch has commits the server does not, pull refuses.
- `tome pull --dry-run` fetches like a real pull and reports the commits it
  would fast-forward, the files it would change, the local changes that would
  block the update and the target paths another program holds open. It moves
  neither the branch ref nor the work tree; `--force` previews past the
  dirty-work-tree guard. `--json` prints the same plan as `up_to_date`,
  `commits`, `files`, `conflicts`, `locked` and `commit`.
- `tome status` compares the local branch with the upstream ref and reports
  ahead, behind, diverged or up to date. It reads local metadata only and does
  not contact the server.
- `tome log` marks commits the fetched upstream ref does not reach as
  unpushed, so local work waiting for a push is visible in the history.
- `tome push` requires the server head to be in the local history; otherwise
  it tells the user to pull first.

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

Resolving a conflict completes the replay of that commit. `tome rebase`
prompts per conflicting path with local, remote, both or abort; keeping both
keeps the local file and adds the remote file with `.remote` before the
extension (a counter is appended if that name is taken). `--ours` and
`--theirs` skip the prompt and resolve every conflict with the local commit's
file or the remote head's file, reporting each path; the two flags are
mutually exclusive. Rebasing rewrites commit hashes, preserves author and
timestamps, and never rewrites blobs. The work tree is updated to the new head
after rebase, using the normal checkout rules. While it replays, rebase
reports commits replayed against the total to a terminal's standard error,
and the work tree update reports files and bytes like checkout. Aborting
leaves the branch where it was; replay commits written before the abort are
removed immediately, along with manifests only they referenced. `tome rebase --dry-run` fetches the
server head and simulates the replay without writing commits, moving the
branch or touching the work tree; it reports the commits to replay, the files
the checkout would change, the paths that would need a conflict choice, and
the local changes that block it unless `--force` is given. `--json` prints the
same plan as `up_to_date`, `commits`, `files`, `conflicts` and `blocked`.

## Server responsibilities

`tome serve --storage <dir> [--token <token>] [--acl <file>] [--audit <file>]` is a thin
coordination layer:

- compare-and-swap branch refs and linear-history validation;
- referential integrity checks (objects exist and are complete);
- bearer tokens checked on every route except `/v1/health`: the server token
  admits every repository, while an optional ACL file assigns a token to one
  repository or to `*` for repositories without their own entry;
- remote garbage collection;
- an optional append-only audit log of requests;
- server-side verification: `POST /v1/repos/{repo}/verify` rehashes the stored
  objects and cross-checks refs and metadata, returning the file, chunk and
  object counts plus any issues; `tome verify` uses it in server mode;
- repository administration for the server token: list repositories and delete
  one with all its objects;
- per-repository object, metadata and byte quotas on uploads and metadata
  writes.

Read routes never create a repository: GET and HEAD against an unknown
repository return 404 and leave storage untouched, while the first object,
commit or ref write creates it.

The server re-hashes each object upload and rejects content that does not match
its key, then checks existence and sizes when a ref is advanced. Commit bundles
are validated by re-encoding the commit and manifest and comparing hashes.

## Repository administration

The server token, or the ACL token for `*`, can list and delete repositories:

- `GET /v1/repos` returns each repository's usage:
  `{"repos": [{"name": "demo", "objects": 12, "bytes": 4096,
  "metadata_bytes": 163840}], "limits": {"objects": 0, "bytes": 0}}`. Zero
  limits are unlimited; `bytes` counts objects and `metadata_bytes` the `_meta`
  database.
- `GET /v1/repos/<name>/refs` lists the repository's branches (name, commit
  and revision), sorted by name.
- `DELETE /v1/repos/<name>` deletes the repository's objects and metadata.
  Repository-scoped ACL tokens are rejected with 403.

From a server-mode working copy, `tome remote list` prints each repository's
object count, byte count, metadata bytes and limits; `tome remote branches [repo]` lists
branches (of the configured repository by default); `tome remote remove
<name> --yes` deletes a repository with the configured endpoint and token.
Deletion first marks the repository as deleted, so reads and listings stop
seeing it at once and requests already streaming objects can finish; objects
and files are then removed and any cleanup blocked by open files is retried
when the server next starts. Working copies that still point at the repository
keep their local data, and a later push recreates it.

## Remote garbage collection

`tome gc` in server mode asks the server to prune metadata and objects:

1. Walk branch refs to find the commits they reach. A commit no ref reaches is
   pruned once its metadata has been on the server longer than a grace period
   (24 hours by default), so a commit that is uploaded but not yet pushed
   survives while its push is in flight.
2. Manifests and files that no remaining commit references are pruned with
   them. Metadata is removed before objects, so a crash leaves unreferenced
   objects rather than metadata pointing at missing objects.
3. Delete objects that no remaining commit references and that are older than
   the grace period. Fresh uploads are never touched, so a commit that is
   still uploading its objects is safe.
4. After the server pass the client prunes its local cache: entries no local
   ref reaches are removed, while ref-reachable content stays for checkout and
   push. `--max-size` bounds the cache instead of removing every unreferenced
   entry.
5. When the client asks with `?progress=1` (the CLI does when progress goes to
   a terminal), the server streams newline-delimited progress documents after
   each deleted object and after the metadata prune, then the usual result as
   the final line. A dry run never streams, and servers that ignore the query
   return the plain JSON result.
6. `--dry-run` reports what would be pruned and removed; `--json` returns the
   server pass and cache trim counts as data.

## Authentication and trust

- Clients compute content hashes; the server re-hashes uploads and validates
  structure, existence and sizes.
- Downloads are always hash-verified by the client before entering the cache.
- The commit `author` field is informational and can be asserted by the
  client. An authenticated identity is not recorded yet. Signed commits are
  out of scope for v1.

## Deployment and compatibility

- Client and server are one binary; `tome serve` selects the server role.
- `tome serve --storage <dir>` serves every repository directory under the
  root at `/v1/repos/<name>`. The server listens on localhost by default;
  exposing it beyond the machine requires `--token` and TLS.
- `--acl <file>` grants additional bearer tokens scoped per repository. Each
  line holds `<repo> <token>`; `*` covers repositories without their own
  entry. A repository absent from the ACL accepts only the server token. The
  file is read at startup.
- `--audit <file>` appends one line per request (time, remote address, method,
  path, status, duration) except the health check. Tokens are never logged.
  `--audit-json` writes one JSON object per line with `time`, `remote`,
  `method`, `path`, `status` and `duration_ns` instead.
- `--s3-bucket <bucket>` stores repository objects in an S3-compatible
  service instead of the storage folder; metadata stays under `--storage`.
  Credentials come from the `AWS_*` environment variables.
- A server host can also act as a client of another remote (for example,
  cloning from a second server); that is just another repository endpoint.
- `GET /v1/health` reports the server's `version` and storage `format`.
  `fetch` and `push` check the format first and refuse to exchange data when
  the server's format differs from the client's; a server that predates the
  field reports format 0 and is assumed compatible.
- `--quota-objects <n>` and `--quota-bytes <n>` bound each repository's stored
  objects and metadata. An object upload, commit bundle or branch advance that
  would exceed a limit fails with 413 before it is stored; re-uploading an
  object already present does not consume quota. Usage is counted from storage
  on the first upload in each server process and recounted after gc; metadata
  is measured whenever a limit is checked, so limits are approximate while a
  repository is open.
- Local mode relies on SQLite transactions and a single writer. A metadata
  database on an unreliable network share is not supported; use server mode
  there.

Packaging, the apt repository, system services and self-update are covered in
the [deployment guide](deployment.md).
