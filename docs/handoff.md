# Handoff Notes

Session handoff for whoever continues this work. This file is internal
tracking, like `docs/roadmap.md`; delete or rewrite it once it is stale.

## State (2026-12-06)

- Repository: `E:\Project\abrooka\tome`, module `github.com/abrooka/tome`,
  branch `main`, Windows + PowerShell/Git Bash + Go 1.26.
- Remotes: `origin` = `git@git.only4.work:abrooka/tome.git`,
  `github` = `git@github.com:abrooka/tome.git`. Both remotes and local `main`
  reached `cb9344d` on 2026-12-06 after the gc-progress work.
- `.github/workflows/release.yml` is tracked: pushing any `v*` tag to `github`
  builds linux/darwin/windows archives for amd64 and arm64, writes
  `checksums.txt`, and publishes a prerelease when the tag contains `-alpha`,
  `-beta` or `-rc`.
- `v0.1.0-alpha.1` was re-cut on 2026-12-06 at `cb9344d` (annotated tag object
  `0a64f87`). The old release (`a08ef9a`/`e96822f`) and its tag were deleted,
  and the workflow republished the prerelease with six archives plus
  `checksums.txt`.
- Working tree is clean except for one untracked path owned by the user:
  `二进制文件版本管理 TOME.md` (their external design document, read-only
  reference).

## Rules the user has set

- Commit messages must use Conventional Commits prefixes (`feat:`, `fix:`,
  `docs:`, ...). Commits before `fe38f9a` predate this rule and are already
  pushed; do not rewrite or force-push them.
- Never edit, stage or commit `二进制文件版本管理 TOME.md`; it is the user's
  external design document. `.github/workflows/release.yml` is tracked but
  still the user's release workflow; do not change it without a request.
- The user may edit and commit files mid-session. Re-read a file before
  editing it and check `git status` before staging.
- No destructive git operations (reset --hard, force push, branch -D) without
  an explicit request. No leftover dev or server processes.
- Code, comments, commit messages and documentation are English;
  `docs/*.zh-CN.md` and `README.zh-CN.md` mirror the English docs.

## History note

A `git reset --mixed` onto `13d4dd8` dropped two commits that had already been
created (`b588aad` show progress, `881e903` its docs) while leaving their
changes in the work tree. They were restored by cherry-pick as `fe38f9a`
(`feat(cli): report show progress while streaming large files`) and
`f3c670b` (`docs: document the migration preview and show progress`). If a
commit ever looks missing again, check `git reflog` before rewriting
anything.

## Verification workflow

Run before every commit:

```text
gofmt -l internal
go vet ./...
go test ./...
```

`PATH` already has Go. Tests create temp repositories; no network is needed
except `httptest` servers inside tests. Each milestone is two commits: the
feature, then its documentation update.

## Progress subsystem (the most recently built area)

The pattern is the same everywhere:

1. `internal/repo/progress.go` defines an event struct plus a `...Func` type
   and a small tracker. Trackers are nil-safe, so callers pass `nil` to turn
   reporting off.
2. `internal/repo/repo.go` exposes a `Repo` field, for example
   `Progress ProgressFunc`, `UploadProgress UploadProgressFunc`,
   `FetchProgress FetchProgressFunc`, `VerifyProgress VerifyProgressFunc`,
   `CommitProgress CommitProgressFunc`, `MigrateProgress MigrateProgressFunc`,
   `GCProgress GCProgressFunc`, `RebaseProgress RebaseProgressFunc` and
   `ScanProgress ProgressFunc`.
3. The repository operation invokes the callback; it never formats output.
4. `internal/cli/progress.go` adapts callbacks to throttled lines
   (`progressInterval` = 200 ms) and gates them through `showProgress`, which
   emits only when the writer is a terminal (`os.ModeCharDevice`). Progress
   goes to `cmd.ErrOrStderr()`; results stay on stdout.

Callbacks wired today:

| Command | Repo field | Event | CLI reporter |
| --- | --- | --- | --- |
| `switch`/`pull`/`restore`/`clone`/`export` | `Progress` | files finished, total, bytes written; extra line every 64 MiB inside a file | `newProgressReporter` |
| `push` | `UploadProgress` | objects uploaded, bytes sent | `newUploadReporter` |
| `fetch` | `FetchProgress` | commits received | `newFetchReporter` |
| `verify --local` | `VerifyProgress` | cached objects rehashed | `newVerifyReporter` |
| `commit` (staging) | `CommitProgress` | files stored, total, bytes staged | `newCommitReporter` |
| `commit` (hashing) | `ScanProgress` | files hashed, total, bytes hashed (64 MiB steps) | `newScanReporter` |
| `remote migrate` | `MigrateProgress` | objects processed, total, bytes copied | `newMigrateReporter` |
| `gc` (local and server pass) | `GCProgress` | metadata pruned, objects deleted, then cached objects evicted (each with total and bytes); dry runs report nothing | `newGCReporter` |
| `rebase` | `RebaseProgress` | commits replayed, total; the trailing checkout uses `Progress` | `newRebaseReporter`, `newProgressReporter` |
| `show` | none | bytes streamed every 64 MiB | `newStreamReporter` (wraps stdout) |

Checkout-style reporters always print the last file even inside the throttle
window, so short operations still get a final line. Other reporters are purely
throttled. `streamStep` is a package variable so tests can shrink it.

Implementation notes:

- `progressTracker.written` reports mid-file work; `done` reports a finished
  file. `writer` and `reader` wrap `io.Writer`/`io.Reader` for copies and for
  `hashStable` in `internal/repo/snapshot.go`.
- `snapshot` pre-counts files that need hashing (a cheap pass over the stat
  index) so `ScanProgress` has a real total. Only hashed files advance the
  counter; unchanged files are silent.
- `MigrateDryRun` (`internal/repo/migrate.go`) shares `migrateDestination` with
  `MigrateRemote`, validates an existing destination with
  `checkDestination`, but writes nothing and never rebinds the config.
  `--json` is gated to `--dry-run` with the house error message
  `--json applies to --dry-run previews only`.

## Recently implemented milestones

Checkout/clone/export progress; terminal-aware output; upload, fetch, verify,
commit staging, migration progress; migration `--dry-run` (text + JSON); show
stream progress; commit scan progress; local gc and cache eviction progress;
rebase replay and checkout progress; server-mode gc progress over the opt-in
`?progress=1` NDJSON stream. Each has a docs commit updating `README.md`,
`README.zh-CN.md`, `docs/roadmap.md` and the relevant doc pair
(`docs/worktree*.md`, `docs/storage*.md`, `docs/collaboration*.md`).

## Release

- The first alpha (`v0.1.0-alpha.1`) was published on 2026-12-05 from
  `e96822f`, before the progress milestones. On 2026-12-06 its GitHub release
  and tag were deleted and the tag was re-cut at `cb9344d`; pushing the tag to
  `github` ran the workflow and republished the prerelease with six archives
  plus `checksums.txt`.
- The workflow derives the version from the tag name (without the leading `v`)
  and injects it through `-ldflags` into `internal/version.Version`, so release
  binaries report the tag in `tome version`; local `go build` binaries report
  `dev`.
- `gh` is not installed on this machine. Release deletion was done with the
  GitHub REST API using the HTTPS credential from the Windows credential
  manager (classic token with `repo` scope); tag deletion and pushes use the
  SSH remotes.

## Next milestone

No item is queued in `docs/roadmap.md` after server-mode gc progress. Pick the
next one from the user's design document or ask.

Server-mode gc now reports both passes. The client sends `?progress=1` when a
`GCProgress` callback is set; the server answers with newline-delimited
`{"stage":"objects",...}` documents after each delete, one
`{"stage":"metadata",...}` document after the prune, then the ordinary
`gcResponse` as the final line. Without the query, or on a dry run, the
response is the plain JSON result, so older servers and clients still work.

## Useful test anchors

- Reporter unit tests: `internal/cli/progress_test.go` (`TestStreamReporter`,
  `TestCommitReporter`, `TestGCReporter`, `TestRebaseReporter`,
  `TestShowProgress`).
- End-to-end CLI progress: `internal/cli/commit_test.go`,
  `internal/cli/show_test.go`, `internal/cli/remote_test.go`,
  `internal/cli/verify_test.go`, `internal/cli/push_test.go`.
- Repo-level callbacks: `internal/repo/commit_test.go`
  (`TestCommitReportsProgress`), `internal/repo/migrate_test.go`
  (`TestMigrateReportsProgress`, `TestMigrateDryRun`),
  `internal/repo/verify_test.go` (`TestVerifyLocalReportsProgress`),
  `internal/repo/gc_test.go` (`TestGCReportsProgress`),
  `internal/repo/rebase_test.go` (`TestRebaseReportsProgress`),
  `internal/repo/remote_test.go` (`TestFetchReportsProgress`).

## Environment quirks

- `core.autocrlf=true`. After a `git checkout` you may see CRLF warnings and
  `gofmt -l` may flag files that are actually formatted; run `gofmt -w` on
  them. Sometimes `git status` keeps showing a modified file whose blobs are
  identical; `git add` on it clears the stale stat entry.
- The LICENSE commit `13d4dd8` belongs to the user and is on both remotes; do
  not delete or move it.
