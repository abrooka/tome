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

## Known gaps

- `gc` has no lock against a concurrent commit that has uploaded objects but
  not yet updated its ref.
- A working copy with no recorded checkout (never committed, switched or
  pulled) cannot fast-forward; `pull --force` populates it.
- `export --force` overwrites tracked paths but leaves unrelated files in the
  target directory.
- Untracked files count as pending additions, so `switch` and `pull` refuse
  unless `--force`; `.tomeignore` is the way to exclude scratch files.
- File indexes live only in the `files` and `file_chunks` tables. Server mode
  still needs a transfer representation.
- Local mode writes the authoritative `repo.db` directly, so `fetch` and
  `push` are inert there; they belong to server mode.
- Server mode, unified server API, and S3/COS/OSS adapters are not implemented.

## Next milestones

1. `fetch` / `push` against the server API.
2. Object storage adapters and server mode.
