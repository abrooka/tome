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
- `branch`: list refs and create a branch at the current head.
- `switch`: checkout a snapshot with object hash verification, mtime restore,
  removal of tracked files missing from the target, and a dirty-tree guard
  (`--force` overrides).

## Known gaps

- `switch` has no checkout journal; an interrupted switch leaves a partially
  materialized tree (`checkouts` and `checkout_ops` are unused).
- Untracked files count as pending additions, so `switch` refuses unless
  `--force`. `.tomeignore` will relax this.
- `branch` cannot delete, rename or move a branch yet.
- `.tomeignore` is not implemented; every regular file outside `.tome` is
  tracked.
- `commit` uploads objects but does not populate the local object cache
  (`.tome/objects`). Checkout/fetch will own that.
- File indexes live only in the `files` and `file_chunks` tables. Server mode
  still needs a transfer representation.
- Server mode, unified server API, and S3/COS/OSS adapters are not implemented.

## Next milestones

1. `fetch` / `pull` / `push` — local-to-local first, then the server API.
2. `verify`, `gc`, `export`, `remote migrate`.
3. Object storage adapters and server mode.
