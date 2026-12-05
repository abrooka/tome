# FAQ

## Is TOME a replacement for Git?

No. TOME is for large binary assets. It does not merge branches, diff text, run hooks, or integrate with code-review tools. Use Git for source code and TOME for the assets that do not belong in Git.

## Why does TOME not support merges?

Binary files cannot be merged line by line. Instead of producing conflict markers nobody can resolve, TOME keeps history linear and asks you to replay local commits with `tome rebase`. When the same path changed on both sides, you explicitly choose the local file, the remote file, or both.

## Can I version source code with TOME?

It will store any regular file, but you lose the things that make Git useful for code: textual diffs, merges, and the surrounding ecosystem. TOME is optimized for whole-file snapshots, not line-level collaboration.

## Why does the work tree use about twice the disk space?

Checked-out files are copies of objects in `.tome/objects`. The cache must stay immutable so you can switch back, work offline, and verify content. `tome gc --max-size <bytes>` bounds the cache while keeping everything reachable from a local branch.

## Can I delete `.tome/`?

Do not delete the whole directory: it holds `config.toml` and the local metadata database. You can safely delete `.tome/objects`; it is a cache and is rebuilt on demand.

## What happens if a file is open in another application?

On Windows, a checkout or export checks every target for exclusive access first and aborts with the list of locked paths. Close those files and retry. On POSIX systems, replacing an open file is allowed.

## Does TOME track symlinks, hardlinks, or alternate data streams?

No. They are out of scope for this version and are reported as unsupported instead of being followed silently.

## Can multiple people share a local-mode repository?

No. Local mode assumes a single writer and a filesystem with file semantics and locking. Use server mode when more than one machine or person needs access.

## Can I store content in S3 without a server?

No. The metadata database needs file semantics, so object storage is supported behind `tome serve` with `--s3-bucket`. Metadata stays on the server filesystem; objects go to the bucket.

## Can I change the chunker or chunk size later?

Yes. The settings apply to future commits. Existing files keep the chunk list they were recorded with, so both kinds can coexist. Changing the chunker does not rewrite history.

## How do I move a local remote to another folder?

```sh
tome remote migrate /new/remote/path
```

This copies and verifies every object and the repository metadata, then points the working copy at the new location. The old folder is left untouched. `--dry-run` previews the copy.

## How do I delete a repository from a server?

```sh
tome remote remove demo --yes
```

This requires the server token. Working copies that still point at the repository keep their local data; a later push recreates it.

## Where can I report a problem?

Open an issue at [github.com/abrooka/tome](https://github.com/abrooka/tome/issues). Include the `tome version` output and the command that failed.
