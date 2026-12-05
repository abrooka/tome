# Introduction

TOME (/toʊm/, **T**racked **O**bject **M**anifest **E**ngine) is a command-line tool for versioning large binary assets — design files, video, archives, game assets — in any directory where Git's line-based diffs stop being useful.

## Why a separate tool?

Git is a great fit for source code. Its design assumes text: history is stored as deltas, files are diffed line by line, and repositories are periodically repacked. Those assumptions are costly for binary assets.

- Binary formats cannot be merged line by line, so Git can only keep one side of a conflict.
- A single small edit can produce a new full copy of a large file.
- Checking out or cloning a large asset repository takes a long time because history must be reconstructed.
- `git gc` and repacking can rewrite the object database underneath you.

TOME is designed around the opposite constraints:

- **Snapshots, not diffs.** Every commit records the complete manifest of the tracked paths. Switching branches is a manifest lookup.
- **Immutable, content-addressed objects.** Files and chunks are named by their SHA-256 and never overwritten. Identical bytes are stored once per repository.
- **Safe transfers.** Large files are chunked and can resume; reads are verified against their hash.
- **Linear history.** There are no merge commits. When local and remote work diverge, you replay local commits with `tome rebase`.

## What you can do with it

- Track a folder of design files, video, or archives with branches and history.
- Store content in a local folder, a mounted volume, or a server backed by a folder or S3-compatible storage.
- Let several people share one repository through `tome serve` without a central Git host.
- Inspect, compare, and restore files from any commit without checking it out.
- Script read-only workflows with JSON output and preview destructive operations with `--dry-run`.

## What TOME is not

- It is not a replacement for Git for source code: it does not merge, diff text, or integrate with code-review tooling.
- It does not track symlinks, hardlinks, alternate data streams, or sparse files.
- Deduplication is scoped to one repository. Identical bytes in different repositories are stored separately.
- It is not a backup system. It versions the files you put in the work tree; it does not protect you from deleting them.

## Requirements

To build TOME you need Go 1.26.5 or newer. The resulting binary has no runtime dependencies: SQLite is embedded.

## Next steps

- [Install TOME](/guide/installation)
- [Follow the quick start](/guide/quickstart)
- [Learn the core concepts](/guide/concepts)
