# Configuration

A working copy is configured by `.tome/config.toml`. `tome init` writes the first version; edit the file for settings that have no command-line flag.

## Example

```toml
mode = "local"
branch = "main"
previous_branch = ""

[remote]
type = "file"
path = "/data/demo-remote"

[author]
name = "Dev"
email = "dev@example.com"

[chunk]
chunker = "fixed"
threshold = 67108864   # 64 MiB
size = 8388608         # 8 MiB

[index]
mode = "auto"
```

A server-mode working copy uses `remote.type = "http"` plus `endpoint`, `repo`, and `token`.

## Reference

| Key | Default | Meaning |
| --- | --- | --- |
| `mode` | `local` | `local` or `server` |
| `branch` | `main` | Currently checked-out branch |
| `previous_branch` | — | Target of `tome switch -` |
| `remote.type` | `file` / `http` | Remote adapter, fixed by the mode |
| `remote.path` | — | Remote folder in local mode |
| `remote.endpoint` | — | Server URL in server mode |
| `remote.repo` | — | Repository name on the server |
| `remote.token` | — | Bearer token sent to the server |
| `author.name` | OS user name | Author recorded in commits |
| `author.email` | — | Author email recorded in commits |
| `chunk.chunker` | `fixed` | `fixed` or `fastcdc` |
| `chunk.threshold` | 64 MiB | Files above this size are chunked |
| `chunk.size` | 8 MiB | Fixed chunk size, or target size for `fastcdc` |
| `index.mode` | `auto` | `auto`, `strict`, or `fast` |

`tome init` validates the file. An invalid mode, remote, chunker, chunk size, or branch name is rejected before the repository is used.

## Chunking

A file at or below `chunk.threshold` is stored as one object. A larger file is split into chunks stored as separate objects, with an ordered chunk list recorded in a file index. Identical chunks are stored once and uploads skip chunks the remote already has.

Choose the chunker at init time with `--chunker`:

```sh
tome init --remote ../remote --chunker fastcdc
```

- **`fixed`** cuts at fixed offsets. It deduplicates content that stays aligned between versions.
- **`fastcdc`** cuts on content-defined boundaries. If bytes are inserted or removed near the start of a large file, most following chunks remain identical and still deduplicate.

The chunker and chunk size are recorded per file, so a repository can contain both kinds of chunk lists. Changing the settings affects only future commits.

## Stat index modes

TOME keeps a stat index so `status`, `commit`, and `switch` do not re-hash unchanged files. A file is treated as unchanged only when its size, modification time, change time, and file identity match.

| Mode | Behaviour |
| --- | --- |
| `auto` | Probe the filesystem; use the stat cache only when change time and nanosecond timestamps are reliable |
| `strict` | Always hash content during status and commit; correct everywhere, slower |
| `fast` | Size and modification time only; does not detect an edit that restores both |

`tome status --deep` and `tome commit --deep` force hashing regardless of the configured mode.

## Author identity

`author.name` defaults to the operating-system user name. `author.email` is empty unless you set it. Both are informational: commits are content-addressed and the author is asserted by the client, not cryptographically verified.

## Token storage

In server mode, `remote.token` is stored in plain text in `.tome/config.toml`. Restrict the file's permissions on shared machines, and prefer repository-scoped tokens over the server token for day-to-day clients.

## Ignore rules

`.tomeignore` in the work tree root excludes paths from scanning. See [Everyday workflow](/guide/workflow) for the full syntax.

## Next

- [Integrity and maintenance](/guide/maintenance)
- [CLI reference](/reference/cli)
