# Working Copy, Index and Checkout

The working copy is the user's directory tree. TOME keeps a local stat index to
avoid re-hashing unchanged files, and a checkout journal so that switching
branches is resumable.

## Stat index

Purpose: decide whether a file needs to be hashed before `status`, `commit`
or `switch`.

Each entry records:

- `path`
- `size`
- `mtime_ns`
- `ctime_ns` — POSIX change time, or Windows `ChangeTime`
- `file_id` — device/inode on POSIX, volume serial/file id on Windows
- `file_hash`
- `index_written_at`

A file is considered unchanged only when size, mtime, change time and file
identity all match; otherwise it is re-hashed and the result compared with the
recorded hash.

### Detecting edits that preserve size and mtime

Changing file content without changing its size, then restoring its mtime,
must still be detected. `size` + `mtime` alone cannot do this (Git has the same
known limitation). TOME includes the change time in the signature:

- Linux/macOS: `ctime` is updated on content writes and by `utimes`; ordinary
  tools cannot restore it.
- Windows: NTFS/ReFS `ChangeTime` (`FILE_BASIC_INFO.ChangeTime`) is updated by
  writes and by `SetFileTime`; it cannot be set back through normal APIs. Use
  `ChangeTime`, not creation time.
- If the filesystem cannot expose a reliable change time, the repository
  switches to strict mode instead of silently trusting the stat cache.

Threat model: this protects against tools and backups restoring mtime. It does
not protect against root-level filesystem tampering, which is out of scope.

### Index modes

- `auto` (default) — probe the filesystem at init/reopen. Use the stat cache
  only when change time and nanosecond timestamps are reliable; otherwise use
  `strict`.
- `strict` — always hash content during status/commit. Correct on any
  filesystem, slower.
- `fast` — size and mtime only; opt-in, and documented as not detecting the
  mtime-restore case.
- `tome status --deep` and `tome commit --deep` force hashing regardless of
  mode.
- Racy timestamps: if a recorded mtime is not older than `index_written_at`,
  the file is re-hashed even if the rest of the signature matches.

## Commit flow

1. Scan the work tree, applying `.tomeignore` rules.
2. For each tracked path, update the stat index and hash when needed.
3. Build the manifest from current file hashes and metadata.
4. Write manifest, file indexes and chunks/objects to storage.
5. Update the branch ref last (local database or server).

### `.tomeignore`

A `.tomeignore` file in the work tree root excludes paths from scanning, so
ignored files are invisible to status, commit, checkout deletion and dirty
checks. The syntax is a gitignore subset:

- blank lines and `#` comments;
- `!` negation, `\#`/`\!` for literal leading characters;
- a leading `/` anchors the pattern at the work tree root;
- a trailing `/` matches directories only;
- `*` and `?` match within one path segment; a bare pattern matches that
  segment at any depth, a pattern containing `/` is root-anchored;
- `**` as a whole segment matches any number of segments;
- the last matching rule wins, and nothing below an ignored directory can be
  re-included.

`.tomeignore` is itself tracked like any other file, so ignore rules are
versioned with the content they describe.

## Checkout

1. Resolve the target manifest.
2. Ensure every required object and chunk is present in the local cache;
   download and verify the missing ones.
3. Preflight the destination. All target paths must be writable and
   replaceable; on Windows, detect open handles before touching anything,
   report every locked path, and abort. POSIX systems replace open files and
   skip this step.
4. Write each file as a temporary file in its target directory, set its times,
   then rename it over the destination. On POSIX this is an atomic rename; on
   Windows use `MoveFileEx`/`ReplaceFile` with write-through.
5. Delete tracked files that are absent from the target manifest. Untracked
   files are never deleted.
6. Record the new stat entries **after** the file times have been applied.
7. Record the target commit in `checkout_state`.

### Checkout journal

Before touching the tree, `switch` and `pull` write a `checkouts` row and one
`checkout_ops` row per planned write or delete (writes first, then deletes).
Each operation is marked `done` after it succeeds; a failure marks that
operation and the journal `failed`, and the command reports the path.

The next `switch` or `pull` resumes an open journal first: operations recorded
as `done` are skipped, pending and failed ones are replayed, the work index is
refreshed and `checkout_state` is updated. Temp files use deterministic names
(`.tome-checkout-<id>-<seq>`) so a resumed run can remove leftovers from an
interrupted write. If the journal's target commit no longer exists, the
journal is marked `aborted` and the dirty guard decides whether the partial
tree can be replaced.

`commit` refuses while a journal is open, so an interrupted checkout can never
be snapshotted as a mixed tree.

### Progress

`switch`, `pull`, `restore` and `clone` report progress on standard error
while they write files, so a slow large asset does not look hung. Each line names the
file being written, the files finished against the total and the bytes written
so far. Lines are throttled to five per second, the last file always reports,
and a file larger than 64 MiB reports every 64 MiB as it streams. Progress is
silent when standard error is not a terminal, so redirected logs stay clean.
Results stay on standard output, so scripts that read it are unaffected.
`commit` reports in the same style while it stores snapshot files, naming the
file, the files stored against the total and the bytes staged. Before staging,
it also reports the files hashed against the total and the bytes hashed, with
a separate line every 64 MiB read from one file.

### Pull

`pull` fast-forwards the work tree to the current branch head. Dirty detection
compares the work tree with `checkout_state`, so files that are merely stale
after an external commit are updated instead of being reported as local
changes. A working copy with no recorded checkout is compared against an empty
baseline, so `pull` populates an empty or already matching tree; untracked
content that differs from the target still blocks.

### Copy, not move, and never hardlink

Files are materialized from the local object cache as copies. This keeps the
immutable cache intact for switching back, offline use, verification and
rollback; the cost is roughly twice the disk space for checked-out files.

- Try a copy-on-write clone first (`clonefile` on APFS, `FICLONE` on
  btrfs/XFS, block cloning on ReFS); fall back to a normal copy.
- Never hardlink: in-place edits by applications would corrupt the immutable
  object.
- `tome gc --max-size` bounds the cache instead of trading correctness for
  space.

### Dirty work tree

`switch` and `pull` refuse to overwrite tracked files that have local
modifications unless `--force` is given. Untracked files never block on their
own: the command refuses only when an untracked path collides with a path the
target snapshot writes and its content or mode differs, and leaves other
untracked files in place. An untracked file that already matches the target is
accepted as is. `rebase` keeps the stricter check and treats every untracked
file as blocking, because replayed commits can write paths that are not yet
known. The default is to refuse rather than discard work.

`tome restore <commit>:<path>` writes one file back from a snapshot, or every
file below a directory, and refreshes the stat entries without switching
branches. Every target is validated before anything is written; a file whose
current bytes differ from the snapshot is only replaced with `--force`, and a
file that already matches is accepted as is. `--dry-run` reports the same
classification -- files to write, files that already match, and files blocked
by local changes -- without writing anything; with `--json` it returns the
commit and the same three lists.

### Restoring file times

Unlike Git, TOME restores file timestamps on checkout:

- `mtime` is taken from the manifest and applied to the materialized file
  (UTC, nanosecond precision where the filesystem allows).
- Creation time is best effort: it can be set on Windows; Linux does not allow
  setting it from user space.
- Applying times changes `ctime`/`ChangeTime`, so the stat entry is recorded
  after this step.

## Windows specifics

- Open files: preflight by attempting an exclusive open of each target path.
  Collect all locked paths and abort before modifying anything; support retry.
  This is a normal case for the target audience (for example, an open PSD).
- Long paths: enable long path awareness and use `\\?\` prefixes.
- Case-insensitive filesystems: detect case-only path collisions at commit
  time, since both cannot coexist on disk.
- Reserved names and characters: report and refuse.
- Replacing files: `MoveFileEx`/`ReplaceFile` with write-through; failures due
  to antivirus or open handles are retried or reported with the path list.

## Paths and Unicode

- Stored as UTF-8 with `/` separators; converted at the filesystem boundary.
- Reject `\`, absolute paths and `..`.
- Normalize to NFC for comparison; macOS may return NFD from the filesystem.
- Symlinks, hardlinks, alternate data streams and sparse files are out of
  scope for v1 and reported as unsupported rather than silently followed.
