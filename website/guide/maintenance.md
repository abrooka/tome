# Integrity and maintenance

TOME verifies content on use: downloads are hash-checked before entering the cache, chunk reads are verified, and every checkout verifies the whole-file hash. Two commands cover deeper checks and cleanup.

## Verify stored content

```sh
tome verify                # verify the authoritative backend
tome verify --local        # re-hash only the local cache
tome verify --local --repair
```

- **Default / `--remote`** verifies the stored backend content. In server mode the server rehashes its objects and cross-checks refs, commits, manifests, and file metadata, so nothing is downloaded. In local mode the backend directory is read directly.
- **`--local`** re-hashes the objects in `.tome/objects`. Progress is reported on standard error.
- **`--repair`** evicts corrupt cached objects and downloads fresh copies. It requires `--local`.

`--local` and `--remote` are mutually exclusive. The command exits with an error when any issue is found. `--json` returns:

```json
{
  "mode": "remote",
  "files": 128,
  "chunks": 512,
  "objects": 640,
  "repairs": 0,
  "issues": []
}
```

## Garbage collection

```sh
tome gc
tome gc --dry-run
tome gc --max-size 21474836480   # keep the local cache at most 20 GiB
```

Reachability is `refs → commits → manifests → file indexes → chunks`. `gc` prunes metadata and objects that no branch reaches, then trims the local object cache.

- **Grace period.** Unreachable objects newer than the grace period are kept, so a commit that has uploaded objects but not yet advanced its ref is safe. Server mode uses a 24-hour grace period; local mode defaults to `--grace 1h`.
- **`--dry-run`** reports what would be pruned and removed without deleting anything.
- **`--max-size`** bounds the cache instead of removing every unreferenced entry: entries are evicted oldest first while objects reachable from a local ref are always kept, so unpushed commits keep their content.
- **`--json`** returns the server pass, the prune counts, and the cache trim totals as data.

In server mode, `tome gc` asks the server to prune, then trims the local cache. When progress is written to a terminal, the server streams incremental progress lines before the final result.

## The object cache

`.tome/objects` is a content-addressed cache. It is safe to delete; objects are fetched again when needed. Deleting it does not delete history.

Checked-out files are copies, not hardlinks, because an in-place edit through a hardlink would corrupt the immutable object. Expect the work tree and the cache to use roughly twice the size of the checked-out content. Use `tome gc --max-size` to bound the cache.

## Interrupted operations

- `switch` and `pull` write a checkout journal before touching the tree. Re-running the command resumes pending writes and deletes; completed operations are skipped.
- `commit` refuses while a checkout journal is open, so a partially checked-out tree is never snapshotted.
- Interrupted uploads leave unreachable objects that no ref points at. They are invisible to readers and are removed by the next `gc` after the grace period.
- An interrupted `tome remote migrate` resumes because objects already present at the destination are re-hashed instead of copied.

## Recovering a corrupt cache

If `tome verify --local` reports issues:

```sh
tome verify --local --repair
```

Corrupt entries are evicted and downloaded again on next use. If the authoritative backend itself reports issues, treat it as a storage incident: stop writing, inspect the server or remote folder, and restore from a backup or another clone.

## Next

- [Configuration](/guide/configuration)
- [FAQ](/guide/faq)
