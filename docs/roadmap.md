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

## Known gaps

- The current branch is hardcoded to `main`. Persist per-working-copy branch
  state (for example `.tome/HEAD` or a `branch` config field) before `switch`
  lands.
- `.tomeignore` is not implemented; every regular file outside `.tome` is
  tracked.
- `commit` uploads objects but does not populate the local object cache
  (`.tome/objects`). Checkout/fetch will own that.
- File indexes live only in the `files` and `file_chunks` tables. Server mode
  still needs a transfer representation.
- No checkout journal or resumability yet (`checkouts` and `checkout_ops` are
  unused).
- Server mode, unified server API, and S3/COS/OSS adapters are not implemented.

## Next milestones

1. `log` — read the linear commit chain for a branch.
2. `switch` / checkout — verify objects, restore mtimes, delete removed
   tracked files, refuse dirty trees without `--force`, journal the operation.
3. `branch` — list and create refs.
4. `fetch` / `pull` / `push` — local-to-local first, then the server API.
5. `verify`, `gc`, `export`, `remote migrate`.
6. Object storage adapters and server mode.
