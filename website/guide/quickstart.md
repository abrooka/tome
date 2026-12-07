# Quick start

This page walks through a complete local workflow, then shows the server-mode equivalent. Every command runs inside the work tree — the directory holding the files you want to track.

## Local mode

Local mode stores the repository in a folder. It has no server process and assumes a single writer.

### 1. Create a repository

```sh
mkdir demo
cd demo
tome init --remote ../demo-remote
```

`--remote` is required in local mode. The folder is created if it does not exist. `tome init` sets up:

- `.tome/` in the work tree, holding local state and the object cache;
- `_meta/` and `objects/` in the remote folder, holding the authoritative repository.

The default branch is `main`.

### 2. Add files and commit

Copy or create the files you want to version, then inspect and commit:

```sh
tome status
tome commit -m "first snapshot"
```

```text
$ tome status
A artwork.psd
A notes.txt

$ tome commit -m "first snapshot"
[main 1a2b3c4] first snapshot
```

`tome commit` snapshots every tracked file by default, so `.tomeignore` controls what is excluded. Add `--path <path>` (repeatable) or `--selection-file <file>` to record only part of the working tree.

### 3. Review history

```sh
tome log
tome log -n 1
tome log main
```

### 4. Work on a branch

```sh
tome branch alt
tome switch alt
# ... edit files ...
tome commit -m "alt work"
tome switch -          # back to the previous branch
```

Before a large switch, preview it:

```sh
tome switch --dry-run alt
```

### 5. Read files without checking out

```sh
tome show main:artwork.psd > copy.psd
tome ls main
tome diff
tome diff main alt
```

### 6. Restore or export

```sh
tome restore --dry-run main:artwork.psd
tome restore --force main:artwork.psd
tome export main ./exported
```

`restore` writes back into the work tree and refuses to overwrite local modifications unless you pass `--force`. `export` materializes a snapshot into a plain directory without `.tome/`.

## Server mode

Server mode keeps authoritative metadata on a coordination server and lets several clients share one repository.

### 1. Start the server

```sh
tome serve --storage ./storage --listen 0.0.0.0:8080 --token secret
```

### 2. Create a working copy

On a client machine:

```sh
mkdir demo
cd demo
tome init --mode server \
  --endpoint http://server:8080 \
  --repo demo \
  --token secret
```

Or clone an existing repository in one step:

```sh
tome clone http://server:8080 demo ./demo --token secret
```

### 3. Commit and share

```sh
tome status
tome commit -m "first snapshot"
tome push

tome fetch          # download branch metadata
tome pull           # fast-forward and check out
tome rebase         # replay local commits onto the server head
```

Commits work offline: pushing is a separate step. See [Server mode](/guide/collaboration) for authentication, quotas, S3 storage, and conflict handling.

## Next

- [Core concepts](/guide/concepts)
- [Everyday workflow](/guide/workflow)
- [CLI reference](/reference/cli)
