# CLI reference

All commands run inside a work tree and read `.tome/config.toml` from the current directory.

Where a command accepts a **`<commit>`**, you can use a branch name or a commit hash prefix of 4 to 64 hex characters. In server mode, a ref that is not present locally is fetched first.

## Common conventions

- **Standard output** carries command results; **standard error** carries progress. Redirecting output keeps logs clean.
- **`--dry-run`** previews a writing command without changing anything. With `--json`, the preview is machine-readable. Some commands only accept `--json` together with `--dry-run`.
- **`--json`** on inspection commands returns structured data instead of text.

## init

```text
tome init [flags]
```

Creates a repository in the current directory. Refuses if `.tome/config.toml` already exists.

| Flag | Default | Meaning |
| --- | --- | --- |
| `--mode` | `local` | `local` or `server` |
| `--remote` | — | Remote folder, required in local mode |
| `--endpoint` | — | Server URL, required in server mode |
| `--repo` | — | Repository name, required in server mode |
| `--token` | — | Bearer token for the server |
| `--chunker` | `fixed` | `fixed` or `fastcdc` |

The default branch is `main`.

## clone

```text
tome clone <endpoint> <repo> <dir>
```

Initializes a server-mode working copy in `<dir>`, fetches the branch, and checks it out. The destination must not exist.

| Flag | Meaning |
| --- | --- |
| `--token` | Bearer token sent to the server |
| `--branch`, `-b` | Branch to check out (default `main`) |

## serve

```text
tome serve --storage <dir> [flags]
```

Runs the coordination server. `--storage` is required.

| Flag | Default | Meaning |
| --- | --- | --- |
| `--listen` | `127.0.0.1:8080` | Listen address |
| `--token` | — | Bearer token required on every route except health |
| `--acl` | — | File mapping repository names to tokens |
| `--audit` | — | Append one line per request to this file |
| `--audit-json` | `false` | Write audit entries as JSON lines |
| `--quota-objects` | `0` | Maximum objects per repository, `0` = unlimited |
| `--quota-bytes` | `0` | Maximum object and metadata bytes per repository, `0` = unlimited |
| `--s3-bucket` | — | Store objects in this S3-compatible bucket |
| `--s3-endpoint` | `s3.amazonaws.com` | S3-compatible endpoint host |
| `--s3-region` | `us-east-1` | Bucket region |
| `--s3-prefix` | — | Key prefix shared by all repositories |
| `--s3-path-style` | `false` | Address buckets by path instead of host |
| `--s3-insecure` | `false` | Use plain HTTP for the object store |

## status

```text
tome status [flags]
```

Shows work-tree changes as `A`, `M`, and `D`, and in server mode the ahead/behind state against the last fetched upstream.

| Flag | Meaning |
| --- | --- |
| `--deep` | Hash every file regardless of the stat index |
| `--json` | Print `branch`, `changes`, and `upstream` |

## commit

```text
tome commit -m <message> [flags]
```

Records a snapshot of every tracked file, or only the selected paths when one of
the selection flags is given. Selected paths take their current working tree
state and every other tracked file keeps its `HEAD` version. A selected tracked
path that no longer exists is recorded as a deletion; a selected path that was
never tracked is ignored, so a stale list still commits the rest.

| Flag | Meaning |
| --- | --- |
| `--message`, `-m` | Commit message (required) |
| `--deep` | Hash every file regardless of the stat index |
| `--path`, `-p` | Commit only these paths (repeatable) |
| `--selection-file` | Read the paths to commit from a JSON file with a `selected` array |

Prints `[<branch> <short-hash>] <message>` on success and `nothing to commit, working tree clean` when unchanged. Refuses while a checkout journal is open.

## log

```text
tome log [<commit>] [flags]
```

Shows history newest first from the current branch or from `<commit>`.

| Flag | Meaning |
| --- | --- |
| `--max-count`, `-n` | Limit the number of commits |
| `--json` | Print `hash`, `author`, `date`, `message`, `unpushed` |

In server mode, commits the fetched upstream does not reach are marked `(unpushed)`.

## show

```text
tome show <commit>:<path>
```

Writes one file from a snapshot to standard output without touching the work tree. Content is hash-verified while streaming.

## ls

```text
tome ls <commit> [flags]
```

Lists each path in a snapshot as `size<TAB>path`, sorted by path.

| Flag | Meaning |
| --- | --- |
| `--json` | Print entries with `path` and `size` |

## diff

```text
tome diff [<commit>] [<commit>] [flags]
```

With no arguments, compares the work tree with the branch head. With one commit, compares the work tree with that commit. With two, compares the snapshots.

| Flag | Meaning |
| --- | --- |
| `--json` | Print entries with `path`, `kind`, `old_size`, `new_size` |

Text output is `A<TAB>size<TAB>path`, `M<TAB>old -> new<TAB>path`, or `D<TAB>size<TAB>path`.

## restore

```text
tome restore <commit>:<path> [flags]
```

Writes one file, or every file below a directory, from a snapshot back into the work tree and refreshes the stat index.

| Flag | Meaning |
| --- | --- |
| `--force`, `-f` | Overwrite local modifications |
| `--dry-run` | Classify targets without writing |
| `--json` | Print `commit`, `files`, `unchanged`, `blocked` (requires `--dry-run`) |

## branch

```text
tome branch [name]
tome branch --delete <name> [--force] [--dry-run]
tome branch --move <old> <new> [flags]
```

With no arguments, lists branches. With a name, creates a branch at the current head.

| Flag | Meaning |
| --- | --- |
| `--delete`, `-d` | Delete a branch |
| `--move`, `-m` | Rename a branch |
| `--force`, `-f` | Delete even when no other branch reaches its commits |
| `--dry-run` | Report whether the branch can be deleted |
| `--json` | Print the branch listing or delete preview |

`--delete` is refused when the branch's commits are unreachable from every other branch and the fetched upstream. `--force` and `--dry-run` apply only to `--delete`; `--delete` and `--move` are mutually exclusive.

## switch

```text
tome switch <branch> [flags]
```

Checks out a branch. A branch of `-` returns to the previously checked-out branch.

| Flag | Meaning |
| --- | --- |
| `--force`, `-f` | Discard local changes |
| `--dry-run` | Report files, blockers, and locked paths without switching |
| `--json` | Print the preview as JSON (requires `--dry-run`) |

## export

```text
tome export <commit|branch> <dir> [flags]
```

Materializes a snapshot into a plain directory without `.tome/`.

| Flag | Meaning |
| --- | --- |
| `--force`, `-f` | Export into a non-empty directory |
| `--clean` | Remove entries not in the snapshot; implies `--force` |
| `--dry-run` | Report what would be written or removed |
| `--json` | Print `commit`, `files`, `unchanged`, `removed`, `blocked` (requires `--dry-run`) |

## verify

```text
tome verify [flags]
```

Verifies object integrity and cross-checks metadata.

| Flag | Meaning |
| --- | --- |
| `--remote` | Verify stored backend content (default) |
| `--local` | Re-hash the local object cache |
| `--repair` | Re-download corrupt cached objects (requires `--local`) |
| `--json` | Print `mode`, `files`, `chunks`, `objects`, `repairs`, `issues` |

The command exits with an error when issues are found.

## gc

```text
tome gc [flags]
```

Prunes metadata and objects unreachable from any branch, then trims the local cache.

| Flag | Meaning |
| --- | --- |
| `--dry-run` | Report what would be removed |
| `--grace` | Keep unreachable objects newer than this duration (local mode, default `1h`) |
| `--max-size` | Evict unreferenced cached objects, oldest first, until the cache is at most this many bytes |
| `--json` | Print prune and cache-trim counts |

## fetch

```text
tome fetch
```

Downloads branch metadata down to the first commit already present. Updates the upstream ref; does not touch the work tree or the local branch. Server mode only.

## pull

```text
tome pull [flags]
```

Fetches, fast-forwards the local branch when possible, and checks out the result.

| Flag | Meaning |
| --- | --- |
| `--force`, `-f` | Discard local changes |
| `--dry-run` | Fetch and report commits, files, blockers, and locked paths without updating |
| `--json` | Print the preview as JSON (requires `--dry-run`) |

## push

```text
tome push [flags]
```

Uploads missing objects, then commit bundles, then advances the branch ref.

| Flag | Meaning |
| --- | --- |
| `--dry-run` | Report commits and missing objects without uploading |
| `--json` | Print the preview as JSON (requires `--dry-run`) |

## rebase

```text
tome rebase [flags]
```

Replays local commits onto the server head. Each replay is a three-way merge per path.

| Flag | Meaning |
| --- | --- |
| `--force`, `-f` | Discard local changes |
| `--ours` | Resolve every conflict with the local commit's file |
| `--theirs` | Resolve every conflict with the remote head's file |
| `--dry-run` | Report the replay and conflicts without writing |
| `--json` | Print the preview as JSON (requires `--dry-run`) |

Without `--ours` or `--theirs`, the command prompts per conflicting path with local, remote, both, or abort. Aborting leaves the branch where it was.

## remote

```text
tome remote migrate <path> [--dry-run] [--json]
tome remote list [--json]
tome remote branches [repo] [--json]
tome remote remove <repo> --yes
```

- `migrate` copies and verifies every object and the metadata to a new local remote, then points the working copy at it. Local mode only.
- `list` prints repositories with object count, bytes, metadata bytes, and limits. Requires the server token.
- `branches` lists branches of the configured repository, or of `<repo>`.
- `remove` deletes a repository and its objects. Requires the server token and `--yes`.

## version

```text
tome version
```

Prints the version, commit, build date, and Go runtime.

## JSON output

`--json` is available on:

- inspection commands: `status`, `ls`, `diff`, `log`, `branch` listing, `verify`, `gc`, `remote list`, `remote branches`, and `branch --delete --dry-run`;
- dry-run previews: `pull`, `push`, `switch`, `rebase`, `restore`, `export`, and `remote migrate`.

Writing commands that change state accept `--json` only with `--dry-run`.
