# Roadmap and Open Work

Internal tracking for implementation status. This file is not part of the user
manual and can be rewritten as items land.

## Implemented

- `init` in local mode: working copy, folder storage layer, `repo.db` and
  `.tome/meta.db`, default config.
- Canonical commit, manifest and file index encoding with content hashing.
- Reliable stat signature: size, mtime, change time and file identity, with
  `auto`, `strict`, `fast` and `--deep` modes.
- Work tree scanning: NFC paths, case-fold collision detection, Windows
  reserved names, symlink rejection, root `.tome` exclusion.
- `status` with stat-index reuse and change detection against the branch head.
- `commit`: threshold chunking, object upload, manifest/commit/ref written in
  one transaction.
- `log` over the linear commit chain.
- Current branch persisted in `config.toml` (`branch`, default `main`);
  `commit`, `status` and `log` follow it.
- `branch`: list refs, create a branch at the current head, delete a branch
  (`--delete`) or rename one (`--move`, following the checkout when it is the
  current branch).
- `switch`: checkout a snapshot with object hash verification, mtime restore,
  removal of tracked files missing from the target, and a dirty-tree guard
  (`--force` overrides).
- `verify`: rehash every stored file object (whole or assembled chunks) and
  cross-check refs, commits, manifests and file metadata.
- `export`: materialize a branch or commit prefix into a plain directory,
  refusing non-empty targets unless `--force`.
- Checkout state (`checkout_state`) recorded after `commit`, `switch` and
  `pull`; dirty detection diffs against it instead of the branch head.
- `pull`: fast-forward the work tree to the branch head with a dirty guard
  (`--force` overrides).
- `gc`: prune commits, manifests and files unreachable from refs, then delete
  their storage objects; `--dry-run` reports counts without changes.
- `.tomeignore`: gitignore-style ignore file in the work tree root, applied to
  scanning so ignored paths are invisible to status, commit and dirty checks.
- Resumable checkout: `switch` and `pull` journal each planned write and delete
  in `checkouts`/`checkout_ops`, resume an open journal before retrying, and
  `commit` refuses while one is open.
- Local object cache: reads prefer `.tome/objects`, remote reads fill it while
  streaming, hash mismatches evict the entry, and `gc` prunes unreachable
  cached objects.
- Server: `tome serve --storage <dir> [--token <token>]` exposes `/v1` refs
  (compare-and-swap), hash-verified objects and commit bundles for any
  repository under the storage root.
- Server mode: `init --mode server --endpoint <url> --repo <name> [--token]`
  keeps repository metadata in a local `.tome/repo.db` cache and uploads
  objects while commits are created. `fetch` downloads a branch's commit
  chain, `push` uploads bundles and advances the ref, and `pull` fast-forwards
  the local branch and work tree.
- `rebase`: fetch the server head, replay divergent local commits with a
  per-path three-way merge, and prompt for local/remote/both on conflicts.
  Aborting leaves the branch unmoved.
- Per-repository authorization: `tome serve --acl <file>` adds tokens scoped to
  one repository or to `*`, alongside the server-wide `--token`.
- Audit log: `tome serve --audit <file>` appends one line per request with its
  status and duration; the health check and tokens are never logged.
- S3/COS/OSS adapters: `tome serve --s3-bucket <bucket>` gives each repository
  a key prefix in an S3-compatible bucket while metadata stays on disk;
  endpoint, region, path-style and plain HTTP are configurable.
- Server-side `gc`: `tome gc` in server mode marks objects referenced by any
  commit in the server database (so unpushed uploads are safe) and deletes
  unreferenced objects older than a 24h grace period; `--dry-run` reports
  counts.

## Known gaps

- `gc` has no lock against a concurrent commit that has uploaded objects but
  not yet updated its ref.
- A working copy with no recorded checkout (never committed, switched or
  pulled) cannot fast-forward; `pull --force` populates it.
- `export --force` overwrites tracked paths but leaves unrelated files in the
  target directory.
- Untracked files count as pending additions, so `switch` and `pull` refuse
  unless `--force`; `.tomeignore` is the way to exclude scratch files.
- A commit in server mode uploads its objects immediately, so it fails while
  the server is unreachable; there is no offline queue.
- Rebase has no scripted conflict policy: every conflict is answered on the
  terminal. Replays written before an abort stay in local metadata until gc.
- Server `gc` only sweeps objects: commit, manifest and file metadata is never
  pruned, so deleted branches and abandoned pushes still cost metadata space.
- Local mode rejects `fetch` and `push`; they belong to server mode.

## Next milestones

1. Prune server commit, manifest and file metadata unreachable from any
   commit.
2. Guard local `gc` against a commit that has uploaded objects but not yet
   updated its ref.
