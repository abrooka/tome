# Viewing and restoring files

You do not have to check out a branch to inspect it. These commands read from the object store and verify what they read.

## Refer to a commit

Most commands accept a `<commit>`:

- a branch name, such as `main`;
- a commit hash prefix of 4 to 64 hex characters, such as `9f3c2a1`.

In server mode, a branch or commit that is not present locally is fetched first, so these commands work on a fresh working copy.

## Read one file

```sh
tome show main:artwork.psd > copy.psd
```

`show` writes the file to standard output without touching the work tree. The hash is verified while streaming. Progress for large files goes to standard error, so redirecting standard output stays clean.

## List a snapshot

```sh
tome ls main
```

```text
734003200	artwork.psd
1024	notes.txt
```

Each line is `size<TAB>path`, sorted by path. `--json` returns an array of `path` and `size`.

## Compare snapshots

```sh
tome diff              # work tree vs the current branch head
tome diff main         # work tree vs main
tome diff main alt     # two snapshots
```

Output uses the same letters as `status`:

```text
A	2048	new-logo.psd
M	1048576 -> 2097152	artwork.psd
D	512	old-notes.txt
```

`--json` returns entries with `path`, `kind`, and `old_size` / `new_size` when they apply. TOME compares file hashes and sizes; it never emits a binary diff.

## Restore files

```sh
tome restore main:artwork.psd
tome restore main:assets/          # every file under a directory
```

`restore` writes files from a snapshot back into the work tree and refreshes the stat index without switching branches.

- A file that already matches is accepted.
- A file with local modifications is blocked unless you pass `--force`.
- Every target is validated before anything is written.

Preview first:

```sh
tome restore --dry-run main:artwork.psd
tome restore --dry-run --json main:artwork.psd
```

The preview classifies targets as files to write, files that already match, and files blocked by local changes. `--json` returns `commit`, `files`, `unchanged`, and `blocked`.

## Export a snapshot

```sh
tome export main ./release
```

`export` writes a snapshot into a plain directory without `.tome/`. The destination must not exist or must be empty unless you choose one of:

- `--force` — write into a non-empty directory;
- `--clean` — remove entries not in the snapshot, making the directory mirror it exactly (implies `--force`).

`tome export --dry-run main ./release` reports how many files would be written, how many already match, how many entries `--clean` would remove, and whether a non-empty directory would block the export.

Before writing or deleting anything, `export` checks every target for exclusive access, so an open file stops the operation with an error naming it.

## Next

- [Server mode](/guide/collaboration)
- [CLI reference](/reference/cli)
