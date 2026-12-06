English | [简体中文](README.zh-CN.md)

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="website/public/logo-tight-dark.svg">
    <img src="website/public/logo-tight-light.svg" width="128" alt="TOME logo">
  </picture>
</p>

<h1 align="center">TOME</h1>

<p align="center">
  <strong>Tracked Object Manifest Engine</strong><br>
  Version large binary assets with Git-like branches and history.
</p>

<p align="center">
  <a href="https://github.com/abrooka/tome/releases"><img src="https://img.shields.io/github/v/release/abrooka/tome" alt="Latest release"></a>
  <img src="https://img.shields.io/badge/Go-1.26.5%2B-00ADD8?logo=go&logoColor=white" alt="Go 1.26.5+">
  <img src="https://img.shields.io/badge/platform-Linux%20%7C%20macOS%20%7C%20Windows-lightgrey" alt="Platforms">
  <img src="https://img.shields.io/badge/license-BSD%203--Clause-blue" alt="License">
</p>

TOME (pronounced /toʊm/, like "home" with a T) versions large binary
assets -- design files, video, archives, game assets -- with Git-like
branches and history. Commits are full snapshots;
content is stored once by SHA-256 and never rewritten.

- **Content-addressed storage.** Every file is hashed with SHA-256. Identical
  bytes, whole files or chunks, are stored once per repository.
- **Whole-file snapshots.** A commit records the manifest of every tracked
  path, so switching branches is a lookup, not a replay of diffs. Binary
  formats are never diffed.
- **Chunked transfers.** Files above a threshold are split into chunks
  (`fixed` or content-defined `fastcdc`) that upload and download in parallel
  and can be resumed at chunk granularity.
- **Local or server mode.** Point the repository at a folder, or run the
  built-in coordination server backed by a folder or any S3-compatible store
  (AWS S3, MinIO, Tencent COS, Alibaba OSS).
- **Safe by default.** Checkouts are journalled and resumable, files that are
  open or locally modified are reported before anything changes, and every
  read is hash-verified.

## Install

Prebuilt archives, a Debian package, a Windows installer and a macOS package
are on the [releases page](https://github.com/abrooka/tome/releases). The
[deployment guide](docs/deployment.md) covers apt sources, system services and
self-update.

```sh
go install github.com/abrooka/tome/cmd/tome@latest
```

Or build from source with Go 1.26.5 or newer:

```sh
git clone https://github.com/abrooka/tome.git
cd tome
go build -o tome ./cmd/tome
```

## Quick start (local mode)

```sh
mkdir demo && cd demo
tome init --remote ../demo-remote      # folder-backed remote

# create or copy files into the directory
tome status
tome commit -m "first snapshot"
tome log

tome branch alt                        # branch at the current head
tome branch old <commit>               # branch at an earlier commit
tome switch --dry-run alt              # report the files a switch would change
tome switch alt
# ... edit files ...
tome commit -m "alt work"
tome switch -                          # back to the previous branch

tome show main:asset.psd > copy.psd   # read without checking out
tome ls main                          # size and path per snapshot entry
tome diff                             # work tree vs branch head
tome restore --dry-run main:asset.psd # report what a restore would write
tome restore --force main:asset.psd   # one file back into the work tree
```

`tome branch --delete` refuses to remove a branch whose commits no other
branch or fetched upstream reaches; add `--force` to delete it anyway.
`tome branch --delete <name> --dry-run` reports the same verdict without
deleting anything.

`switch`, `pull`, `restore`, `clone` and `export` print progress to a
terminal's standard error while they write files, `commit` for snapshot files
hashed and staged, `push` for uploads, `fetch` for commits received,
`verify --local` for cached objects rehashed, `remote migrate` for copied
objects, `gc` for commits pruned, objects deleted locally or on the server and
cached objects evicted, `rebase` for commits replayed and the checkout that
follows, and `show` for bytes streamed; command results stay on standard
output.

`--chunker fastcdc` selects content-defined chunking at init time, which
keeps deduplication working when bytes shift near the start of a large file.

## Quick start (server mode)

```sh
# on the server
tome serve --storage ./storage --listen 0.0.0.0:8080 --token secret

# on each client
mkdir demo && cd demo
tome init --mode server --endpoint http://server:8080 --repo demo --token secret

tome commit -m "first snapshot"
tome push
```

Other machines can start from a clone:

```sh
tome clone http://server:8080 demo ./demo --token secret
```

Add `--branch` to check out a branch other than the default.

Day to day in server mode:

```sh
tome status        # includes ahead/behind against the fetched upstream
tome fetch         # download branch metadata without touching the work tree
tome pull          # fast-forward the branch and check it out
tome pull --dry-run # report the commits, files and blockers a pull would change
tome rebase        # replay local commits onto the server head
tome rebase --dry-run # report the replay and conflicts without rebasing
tome push --dry-run # report what a push would upload
tome log           # unpushed commits are marked
```

`tome serve` also accepts `--acl` for per-repository tokens, `--audit` for a
request log (`--audit-json` for JSON lines), `--quota-objects` /
`--quota-bytes` for per-repository limits, and `--s3-bucket` to keep objects
in an S3-compatible store.

## Commands

| Command | Purpose |
| --- | --- |
| `init` | Create a repository in the current directory |
| `status` | Show work tree changes and upstream divergence |
| `commit` | Record a snapshot of the work tree |
| `log [<commit>]` | Show history from a branch or commit prefix |
| `show <commit>:<path>` | Write one file to stdout |
| `ls <commit>` | List the paths in a snapshot |
| `diff [<commit>] [<commit>]` | Compare snapshots or the work tree with a head |
| `restore <commit>:<path>` | Write files back into the work tree |
| `branch [name]` | List, create, delete or rename branches |
| `switch <branch>` | Check out a branch (`-` returns to the previous one) |
| `export <commit> <dir>` | Materialize a snapshot as a plain directory |
| `verify` | Re-hash stored objects and cross-check metadata |
| `gc` | Prune unreachable metadata and objects |
| `fetch`, `pull`, `push`, `rebase` | Server-mode synchronization |
| `clone` | Initialize and check out a server repository |
| `remote` | List repositories/branches, migrate, remove |
| `serve` | Run the coordination server |
| `service` | Install and control the server system service |
| `self-update` | Replace the binary from a GitHub release |

`<commit>` is a branch name or a 4-64 character commit hash prefix.
`status`, `ls`, `diff`, `log`, the `branch`, `remote list` and `remote branches`
listings, `branch --delete --dry-run`, `verify`, `gc`, `pull --dry-run`,
`push --dry-run`, `switch --dry-run`, `rebase --dry-run`, `restore --dry-run`,
`export --dry-run` and `remote migrate --dry-run` accept `--json` for
machine-readable output.

## How data is stored

A repository has two SQLite databases: `repo.db` holds commits, manifests,
file metadata and refs, while `meta.db` holds the local stat index and
checkout journal. Large files are split into chunks recorded in a *file
index* keyed by the whole-file hash; manifests only reference whole files, so
the final integrity check is always the whole-file hash.

Objects live in `objects/<aa>/<hash>` with the same layout locally and on the
server. Reads go through a local cache under `.tome/objects` and are verified
on use. See the design docs for the full model.

## Repository layout

- `cmd/tome`, `internal/` -- the Go CLI and coordination server.
- `integrations/` -- first-party integrations that run inside another product,
  one directory per integration (`vscode` today).
- `website/` -- user documentation site (VitePress), published from `main`.
- `docs/` -- internal engineering docs: architecture, storage, deployment and
  roadmap. User-facing content belongs in `website/`.
- `packaging/` -- apt, Debian, macOS and Windows packaging inputs.
- `examples/` -- demo repositories and screenshot tooling.

Standalone client applications will live in `apps/`; reusable Go libraries for
external consumers will live in `pkg/`.

Releases are independent: the CLI uses `v*` tags and the VS Code extension uses
`vscode-v*` tags. The documentation site deploys from `main`.

## Documentation

- [Architecture](docs/architecture.md)
- [Storage layer and object design](docs/storage.md)
- [Work tree, stat index and checkout](docs/worktree.md)
- [Collaboration, server mode and quotas](docs/collaboration.md)
- [Deployment and packaging](docs/deployment.md)
- [Metadata schema](docs/schema.md)
- [Roadmap and open work](docs/roadmap.md)

## Integrations

- [Tome Graph for VS Code](integrations/vscode/README.md) renders local branches,
  commit history, working tree changes and server-mode remote branches inside
  VS Code, and adds a Tome source control provider to the Source Control view.

## Status

The tool is usable end to end in both local and server mode. The roadmap
lists implemented features, known gaps and next milestones.
