# Everyday workflow

The core loop is small: see what changed, commit a snapshot, review history. Branching and synchronization build on it.

## Check status

```sh
tome status
```

`status` prints one line per changed path using Git-style letters:

```text
A artwork.psd
M notes.txt
D old-cover.psd
```

Useful variants:

- `tome status --deep` hashes every file even if the stat index says it is unchanged.
- `tome status --json` returns `branch`, `changes`, and, in server mode, `upstream` with `ahead` and `behind` counts.

In server mode, `status` compares the local branch with the last fetched upstream ref. It reads local metadata only and does not contact the server.

## Commit a snapshot

```sh
tome commit -m "add title screen"
```

```text
[main 9f3c2a1] add title screen
```

Every tracked file is included by default. Pass `--path <path>` (repeatable) or
`--selection-file <file>` to record only part of the working tree: the selected
paths take their current state and everything else keeps its `HEAD` version.
Selected paths that no longer exist are recorded as deletions when they were
tracked, and ignored when they were never tracked. A commit is refused while a
previous checkout is still journalled, so an interrupted checkout can never be
recorded as a mixed snapshot. If nothing changed, the command prints
`nothing to commit, working tree clean`.

- `--deep` hashes every file instead of trusting the stat index.
- Progress while hashing and storing files goes to standard error; the result stays on standard output.
- Commits can be created offline in server mode and pushed later.

## Review history

```sh
tome log
tome log -n 5
tome log alt
tome log 9f3c2a1
```

`log` accepts a branch name or a commit hash prefix. In server mode, commits that the fetched upstream does not reach are marked `(unpushed)`. `--json` returns an array of `hash`, `author`, `date`, `message`, and `unpushed`.

## Exclude files with `.tomeignore`

Create a `.tomeignore` file in the work tree root. It uses a subset of gitignore syntax:

```text
# scratch files
*.tmp
*.bak

# build output
build/
cache/

# keep this tracked exception
!build/keep.txt
```

- Blank lines and `#` comments are ignored.
- `!` negates a previous rule; `\#` and `\!` match a literal leading character.
- A leading `/` anchors the pattern at the work tree root.
- A trailing `/` matches directories only.
- `*` and `?` match inside one path segment; `**` matches any number of segments.
- The last matching rule wins, and nothing inside an ignored directory can be re-included.

`.tomeignore` is tracked like any other file, so ignore rules are versioned with the content they describe.

## A typical day

```sh
tome pull                      # server mode: pick up remote work
tome status
# ... edit assets ...
tome commit -m "tune lighting"
tome switch --dry-run alt      # preview a branch change
tome switch alt
# ... edit more ...
tome commit -m "alt lighting"
tome switch -
tome push                      # server mode: share commits
```

## Machine-readable output

Commands that only inspect state support `--json`: `status`, `ls`, `diff`, `log`, the branch listing, `verify`, `gc`, and the `remote` listings. Writing commands return JSON only with `--dry-run`, which makes them safe to use in scripts before applying a change.

## Next

- [Branches and switching](/guide/branches)
- [Viewing and restoring files](/guide/viewing)
- [Configuration](/guide/configuration)
