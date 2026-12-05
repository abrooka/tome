# How TOME works

This page summarizes the design. The full engineering documents live in the repository under [`docs/`](https://github.com/abrooka/tome/tree/main/docs).

## Objects

Every file is hashed with SHA-256. That hash is the object key. Objects are immutable: once written, they are never modified or overwritten.

Files above the chunk threshold are split into chunks, which are objects too. An ordered chunk list, the **file index**, is stored under the whole-file hash. Manifests reference whole files only, so the final integrity check is always the whole-file hash.

## Commits and manifests

A commit records the parent, author, message, timestamp, and manifest hash. A manifest lists every tracked path with its file hash, size, modification time, and mode.

Because a commit is a full snapshot, checking out a branch means comparing the current manifest with the target manifest and writing the paths that differ. No binary diff is ever computed.

History is linear: a commit has at most one parent, and clients pull before pushing. Divergence is resolved by replaying local commits onto the remote head.

## Repository layout

A working copy:

```text
<worktree>/
├── .tome/
│   ├── config.toml    # mode, remote, author, chunking, index mode
│   ├── meta.db        # stat index and checkout journal (rebuildable)
│   ├── objects/       # immutable local object cache
│   ├── repo.db        # server mode only: cached repository metadata
│   └── tmp/           # staging for atomic writes
└── ... user files
```

A storage layer:

```text
<storage>/
├── _meta/
│   ├── format
│   ├── refs/heads/<branch>.json
│   ├── commits/<aa>/<hash>.json
│   ├── manifests/<aa>/<hash>.json
│   ├── files/<aa>/<file-hash>.json
│   └── repo.db
└── objects/
    ├── <aa>/<hash>
    └── tmp/<uuid>
```

## Metadata databases

A repository uses two SQLite databases:

- **`repo.db`** holds authoritative metadata: refs, commits, manifests, file metadata, file indexes, and chunk lists. In local mode it lives in the remote folder. In server mode the server owns it and the client keeps a cache at `.tome/repo.db`.
- **`.tome/meta.db`** holds working state for one work tree: the stat index, checkout journal, object cache entries, and pending uploads. It is always rebuildable and never authoritative.

## Checkout journal

Before a `switch`, `pull`, or `rebase` updates the work tree, it writes a journal describing every planned write and delete. Each operation is marked done after it succeeds. If the process is interrupted, the next checkout resumes the remaining operations instead of starting over. `commit` refuses while a journal is open, so a mixed tree cannot be snapshotted.

## Trust model

- Clients compute hashes; the server re-hashes uploads and validates structure, existence, and sizes.
- Downloads are hash-verified before they enter the cache. A corrupted transfer cannot poison the cache.
- The commit author is informational and asserted by the client. Signed commits and verified identity are not implemented.
- The server rejects unrelated history and ref updates that would overwrite a branch the client has not fetched.

## Further reading

- [Architecture](https://github.com/abrooka/tome/blob/main/docs/architecture.md)
- [Storage layer and object design](https://github.com/abrooka/tome/blob/main/docs/storage.md)
- [Work tree, stat index and checkout](https://github.com/abrooka/tome/blob/main/docs/worktree.md)
- [Collaboration, server mode and quotas](https://github.com/abrooka/tome/blob/main/docs/collaboration.md)
- [Metadata schema](https://github.com/abrooka/tome/blob/main/docs/schema.md)
