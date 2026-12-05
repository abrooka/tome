# Branches and switching

A branch is a named pointer to a commit. Creating, switching, renaming and deleting branches never rewrites content.

## List branches

```sh
tome branch
```

```text
* main  (updated 2026-12-06 10:12:04)
  alt
```

The star marks the current branch. `tome branch --json` returns `name`, `commit`, `updated_at`, and `current` for each branch.

## Create a branch

```sh
tome branch alt
```

The new branch points at the current head. It is not checked out automatically; use `tome switch alt` when you are ready.

## Switch branches

```sh
tome switch alt
tome switch -        # return to the previously checked-out branch
```

Switching applies the target manifest: it writes files that differ, deletes tracked files that are absent from the target, and leaves untracked files alone.

Safety rules:

- A tracked file with local modifications blocks the switch. Commit the work or pass `--force` to discard it.
- An untracked file only blocks when the target snapshot would write that path with different content or mode.
- On Windows, files held open by another application are detected before anything is written, and every locked path is reported.
- Interrupted checkouts are journalled. The next `switch` or `pull` resumes the remaining work.

Preview a switch before running it:

```sh
tome switch --dry-run alt
tome switch --dry-run --json alt
```

The preview reports the number of files that would change, local changes that would block it, and locked paths, without creating a local ref or touching the work tree. In server mode, a branch that exists only on the server is fetched first.

## Rename a branch

```sh
tome branch --move alt alt-2
```

## Delete a branch

```sh
tome branch --delete alt
```

Deletion is refused when the branch's commits cannot be reached from another branch or from the fetched upstream — that content would become unreachable. Override the check with `--force` when you really mean it.

Preview the verdict without deleting:

```sh
tome branch --delete --dry-run alt
tome branch --delete --dry-run --json alt
```

`--delete` and `--move` are mutually exclusive, and `--force` and `--dry-run` only apply to `--delete`.

## How a checkout stays safe

TOME treats a checkout as a small transaction:

1. Resolve the target manifest and make sure every required object is cached and verified.
2. Preflight the destination so locked or unwritable paths are reported before anything changes.
3. Write each file as a temporary file in its target directory, restore its modification time, then rename it into place.
4. Delete tracked files that the target snapshot does not contain.
5. Record the new checkout state only after the files are in place.

Files are copied out of the object cache, never hardlinked. That keeps the immutable cache intact for switching back, offline use and verification, at the cost of roughly twice the disk space for checked-out files.

## Next

- [Viewing and restoring files](/guide/viewing)
- [Server mode](/guide/collaboration)
