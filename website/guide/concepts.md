# Core concepts

A few terms explain how TOME differs from Git. You do not need to know the storage layout to use the tool, but these concepts make the commands predictable.

## Work tree and repository

The **work tree** is the directory where you keep your files and run `tome` commands. It contains a `.tome/` directory with local state:

```text
demo/
├── .tome/            # local state, never tracked
│   ├── config.toml   # remote, branch, author and chunking settings
│   ├── meta.db       # stat index and checkout journal
│   ├── objects/      # local object cache
│   └── repo.db       # server mode cache of repository metadata
└── ... your files
```

The **repository** is the authoritative history. In local mode it lives in the folder given to `tome init --remote`. In server mode it lives on the server. `.tome/` is a cache plus working state; the object cache can be deleted and rebuilt at any time.

## Snapshots and commits

A commit is a **full snapshot** of the work tree, not a diff. It records:

- the author name and email from `.tome/config.toml`;
- a timestamp and commit message;
- the manifest of every tracked path;
- a parent commit.

Because the snapshot is complete, switching to a branch is a manifest lookup followed by writing the files that differ. TOME never diffs binary content.

History is **linear**: each commit has at most one parent and there are no merges. When two lines of work diverge, you replay local commits onto the remote head with `tome rebase`.

## Objects and content addressing

Every file is hashed with SHA-256. That hash is the file's identity and its storage key. Objects are immutable: once written they are never modified or overwritten.

- Identical bytes are stored once per repository, across files and across commits.
- Files above the chunk threshold are split into **chunks**, which are themselves content-addressed objects. Chunks shared between versions are uploaded once.
- A **file index** records the ordered chunk list for a large file. Manifests always reference the whole file, so the final integrity check is always the whole-file hash.

## Manifests

A manifest maps each tracked path to its file hash, size, modification time, and file mode. It is the snapshot's directory listing. The manifest is what makes branch switching cheap: both branches store a list of paths and hashes, and the checkout only touches paths that differ.

## Branches

A branch is a named pointer to a commit. Creating a branch records the current head; switching branches changes what is checked out.

```sh
tome branch alt      # create a pointer at the current head
tome switch alt      # check it out
```

The branch name is not part of the commit, so renaming or deleting a branch never rewrites history.

## Local and server modes

| | Local mode | Server mode |
| --- | --- | --- |
| Metadata | SQLite in the remote folder | Owned by `tome serve` |
| Clients | One writer | Many, over HTTP |
| Storage | Local folder or mounted volume | Server folder or S3-compatible store |
| Setup | `tome init --remote <dir>` | `tome init --mode server` or `tome clone` |
| Sync commands | Not needed | `fetch`, `pull`, `push`, `rebase` |

Local mode has zero runtime dependencies but requires a filesystem with file semantics and a single writer. Server mode is the right choice when several machines or people share a repository, or when the content lives in object storage.

## What gets tracked

- Every regular file under the work tree, sorted by path.
- The root `.tome/` directory is always skipped.
- `.tomeignore` excludes paths, and is itself tracked so ignore rules are versioned.
- Symlinks and other non-regular files are reported as errors rather than followed.

## Next

- [Everyday workflow](/guide/workflow)
- [Server mode](/guide/collaboration)
- [How TOME works](/advanced/architecture)
