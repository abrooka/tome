# Roadmap and Open Work

Internal tracking for implementation status. This file is not part of the user
manual and can be rewritten as items land.

## Implemented

- `init` in local mode: working copy, folder storage layer, `repo.db` and
  `.tome/meta.db`, default config.
- Canonical commit, manifest and file index encoding with content hashing.
- Reliable stat signature: size, mtime, change time and file identity, with
  `auto`, `strict`, `fast` and `--deep` modes.
- Work tree scanning: NFC paths, case-fold collision detection, Windows
  reserved names, symlink rejection, root `.tome` exclusion.
- `status` with stat-index reuse and change detection against the branch head.
- `commit`: threshold chunking, object upload, manifest/commit/ref written in
  one transaction.
- `log` over the linear commit chain, starting at the current branch or at a
  branch name or commit prefix.
- Current branch persisted in `config.toml` (`branch`, default `main`);
  `commit`, `status` and `log` follow it.
- `branch`: list refs, create a branch at the current head, delete a branch
  (`--delete`) or rename one (`--move`, following the checkout when it is the
  current branch).
- `switch`: checkout a snapshot with object hash verification, mtime restore,
  removal of tracked files missing from the target, and a dirty-tree guard
  (`--force` overrides). `switch -` returns to the previously checked-out
  branch; renames follow that setting too.
- `verify`: re-hash every stored file object (whole or assembled chunks) and
  cross-check refs, commits, manifests and file metadata; `--local` checks
  only the object cache, and `--repair` re-downloads corrupt cached objects.
- `export`: materialize a branch or commit prefix into a plain directory,
  refusing non-empty targets unless `--force`.
- Checkout state (`checkout_state`) recorded after `commit`, `switch` and
  `pull`; dirty detection diffs against it instead of the branch head.
- `pull`: fast-forward the work tree to the branch head with a dirty guard
  (`--force` overrides).
- `gc`: prune commits, manifests and files unreachable from refs, then delete
  their storage objects; objects newer than `--grace` (default 1h) stay, which
  protects a concurrent commit still uploading. `--dry-run` reports counts.
- `.tomeignore`: gitignore-style ignore file in the work tree root, applied to
  scanning so ignored paths are invisible to status, commit and dirty checks.
- Resumable checkout: `switch` and `pull` journal each planned write and delete
  in `checkouts`/`checkout_ops`, resume an open journal before retrying, and
  `commit` refuses while one is open.
- Local object cache: reads prefer `.tome/objects`, remote reads fill it while
  streaming, hash mismatches evict the entry, and `gc` prunes unreachable
  cached objects.
- Server: `tome serve --storage <dir> [--token <token>]` exposes `/v1` refs
  (compare-and-swap), hash-verified objects and commit bundles for any
  repository under the storage root.
- Server mode: `init --mode server --endpoint <url> --repo <name> [--token]`
  keeps repository metadata in a local `.tome/repo.db` cache and uploads
  objects while commits are created. `fetch` downloads a branch's commit
  chain, `push` uploads bundles and advances the ref, and `pull` fast-forwards
  the local branch and work tree.
- `rebase`: fetch the server head, replay divergent local commits with a
  per-path three-way merge, and prompt for local/remote/both on conflicts.
  Aborting leaves the branch unmoved.
- Per-repository authorization: `tome serve --acl <file>` adds tokens scoped to
  one repository or to `*`, alongside the server-wide `--token`.
- Audit log: `tome serve --audit <file>` appends one line per request with its
  status and duration; the health check and tokens are never logged.
- S3/COS/OSS adapters: `tome serve --s3-bucket <bucket>` gives each repository
  a key prefix in an S3-compatible bucket while metadata stays on disk;
  endpoint, region, path-style and plain HTTP are configurable.
- Server-side `gc`: `tome gc` in server mode prunes commits no ref reaches
  once their metadata is older than a 24h grace period, then the manifests and
  files they leave unreferenced, then objects nothing references; unpushed
  uploads are safe and `--dry-run` reports counts.
- Content-defined chunking: `tome init --chunker fastcdc` selects a gear-hash
  chunker (minimum target/4, maximum target/4x, boundaries depend only on
  content) alongside the default `fixed` chunker; the chunker id is recorded
  per file so both kinds of chunk list stay readable.
- Remote migration: `tome remote migrate <path>` copies every object and the
  repository metadata to a new local remote, re-hashing objects already there
  so interrupted migrations resume, then repoints `config.toml`; the old
  remote is left untouched.
- Offline commits in server mode: commits stage objects in the local
  `.tome/objects` cache instead of uploading them, so they succeed while the
  server is unreachable. `push` uploads every object the server is missing
  before the bundles and reports how many it sent.
- `clone`: `tome clone <endpoint> <repo> <dir>` initializes a server-mode
  working copy, pulls the branch and checks it out; a failed clone removes the
  destination it created.
- Parallel chunk transfer: commits upload chunks with four workers while the
  chunker keeps streaming the file, and checkout prefetches chunks into the
  cache with the same bound before sequential assembly.
- Repository administration: `GET /v1/repos` lists repositories and `DELETE
  /v1/repos/{repo}` deletes one with its objects and metadata; both require
  the server token (or the ACL `*` token) and are exposed as `tome remote
  list` and `tome remote remove <repo> --yes`.
- Wire-compatibility checks: `/v1/health` advertises the storage format, and
  `fetch` and `push` reject servers whose format differs from the client's.
  Servers without the field report format 0 and are assumed compatible.
- Per-repository quotas: `tome serve --quota-objects N --quota-bytes N` rejects
  uploads that would exceed either limit with 413; the byte limit covers
  objects plus metadata, including a small constant reserved for ref writes.
  Usage is counted from storage on the first upload per process, and recounted
  after gc. `tome remote list` reports each repository's object and byte usage
  against the limits.
- Branch inventory: `GET /v1/repos/{repo}/refs` returns the repository's
  branches with their commits and revisions; `tome remote branches [repo]`
  prints them.
- Read-only server routes open an existing repository only: a missing
  repository makes GET and HEAD fail with 404 instead of creating empty
  metadata, while object, commit and ref writes still create it on first use.
- Cooperative repository deletion: `DELETE /v1/repos/{repo}` marks the
  repository deleted first, so reads and listings stop seeing it immediately
  and in-flight object readers can finish; object and file removal follows,
  and cleanup blocked by open files is retried at server startup.
- Scripted rebase conflicts: `tome rebase --ours` and `--theirs` resolve every
  conflict with the local commit's file or the remote head's file, reporting
  each path, instead of prompting; the flags are mutually exclusive.
- Mirroring export: `tome export --clean` removes tracked and untracked entries
  that the exported snapshot does not contain, so the target directory matches
  it exactly; `--force` still only overwrites tracked paths.
- Usage reporting covers metadata: `GET /v1/repos` returns `metadata_bytes`
  for the `_meta` database and `tome remote list` prints it alongside object
  bytes.
- Server-side verification: `POST /v1/repos/{repo}/verify` rehashes the
  server's objects and cross-checks refs and metadata; `tome verify` uses it
  in server mode instead of downloading every object.
- Untracked files no longer block `switch` and `pull` on their own: the dirty
  guard refuses only when an untracked path collides with a path the target
  snapshot writes, and leaves other untracked files in place. `rebase` keeps
  the stricter all-untracked check.
- Untracked collisions compare content: a file whose hash and mode already
  match the target manifest entry is accepted by `switch` and `pull` instead
  of requiring `--force`.
- `pull` without a recorded checkout compares the work tree with an empty
  baseline, so a fresh working copy (for example after `fetch`) fast-forwards
  instead of reporting every target file as a local deletion.
- Byte quotas cover metadata: object reservations count the `_meta` directory
  and commit bundles are rejected with 413 when the bundle would push objects
  plus metadata past `--quota-bytes`.
- Aborted rebases discard written replays immediately: commits and manifests
  the stopped replay created are removed unless a branch reaches them, instead
  of waiting for gc.
- Checkout preflight on Windows: before journalling, every planned write and
  delete is tried for exclusive access, and every locked path is reported
  before anything changes. POSIX needs no preflight and skips it.
- `show`: `tome show <commit>:<path>` writes one file from a branch name or
  commit hash prefix to stdout, reading through the object cache and verifying
  the hash without touching the work tree.
- `ls`: `tome ls <commit>` lists a snapshot's paths sorted by path as size and
  path, with the same branch-or-prefix resolution as `show`.
- `diff`: `tome diff [<commit>] [<commit>]` prints added, modified (with old
  and new size) and deleted paths sorted by path; default compares the work
  tree with the branch head.
- Lookup fetches on demand: `show`, `ls`, `diff` and `log` resolve a branch or
  commit prefix against upstream refs, and in server mode fetch the missing
  branch (or the current branch for a bare prefix) before failing.
- `restore`: `tome restore <commit>:<path>` writes one file, or every file
  below a directory, back into the work tree and refreshes the stat entries
  without switching branches; differing content needs `--force`, every target
  is validated before anything is written, and matching files are accepted as
  is.

- `switch` to an upstream-only branch: in server mode a branch with no local
  ref is fetched (or the fetched upstream ref is reused) and the local ref is
  created at that commit before checkout.
- Upstream status: `tome status` compares the local branch with the fetched
  upstream ref and reports ahead, behind, diverged or up to date without
  contacting the server. `tome log` marks commits that ref does not reach as
  unpushed.
- User-facing README: what TOME is, install steps, local and server quick
  starts, a command overview, the storage model and links to the design docs.
- Chinese README: `README.zh-CN.md` mirrors the English README and links to the
  Chinese design docs.
- Scripting output: `status`, `ls` and `diff` accept `--json` and print the
  same paths, kinds and sizes as their text output.
- Bounded object cache: `tome gc --max-size <bytes>` evicts unreferenced
  cached objects, oldest first, until the local cache fits; content any local
  ref reaches is always kept, so unpushed commits remain pushable. gc reports
  the bytes removed and the cache size after the trim.
- History and branch listings as JSON: `tome log --json` prints commits with
  author, date, message and an `unpushed` flag; `tome branch --json` prints
  each ref with its commit, update time and whether it is checked out.
- Administration output as JSON: `tome remote list --json` returns repository
  usage and limits, and `tome verify --json` returns the verification counts,
  repairs and issues for local and server modes.
- Remote branch listing as JSON: `tome remote branches --json` returns each
  branch with its full commit hash and revision.
- Push preview: `tome push --dry-run` lists the commits and the objects the
  server is missing, with their byte count, without uploading or moving the
  ref.
- Server-mode cache cleanup: `tome gc` prunes unreferenced local cache entries
  after the server pass in both modes, keeping ref-reachable content so
  unpushed commits stay pushable; `--max-size` bounds the cache.
- Branch selection on clone: `tome clone --branch <name>` checks out a branch
  other than the default; a missing branch fails and removes the new
  directory.
- Pull preview: `tome pull --dry-run` fetches like a real pull and reports the
  commits it would fast-forward, the files it would change and the local
  paths that would block the update, without moving the branch ref or
  touching the work tree.
- Pull preview as JSON: `tome pull --dry-run --json` returns `up_to_date`,
  `commits`, `files`, `conflicts` and `commit` for scripts.
- Push preview as JSON: `tome push --dry-run --json` returns `up_to_date`,
  `commits`, `objects`, `object_bytes` and `commit`.
- Garbage collection as JSON: `tome gc --json` returns the pruned counts, the
  server pass in server mode, and the cache trim totals.
- JSON audit log: `tome serve --audit-json` writes one JSON object per request
  with time, remote, method, path, status and duration.
- Switch preview: `tome switch <branch> --dry-run` reports the files the
  checkout would change and the local paths that would block it, without
  creating a local ref or touching the work tree.
- Switch preview as JSON: `tome switch <branch> --dry-run --json` returns
  `already_on`, `branch`, `files`, `conflicts` and `commit`.
- Restore preview: `tome restore <commit>:<path> --dry-run` reports the files
  it would write, the files that already match, and the files blocked by
  local changes, without writing anything.
- Restore preview as JSON: `tome restore <commit>:<path> --dry-run --json`
  returns the commit and the target paths split into `files`, `unchanged`
  and `blocked`.
- Rebase preview: `tome rebase --dry-run` fetches the server head and
  simulates the replay without writing commits, moving the branch or touching
  the work tree; it reports the commits to replay, the files the checkout
  would change, the paths that would need a conflict choice, and the local
  changes that block it unless `--force` is given.
- Rebase preview as JSON: `tome rebase --dry-run --json` returns
  `up_to_date`, `commits`, `files`, `conflicts` and `blocked`.
- Export preview: `tome export <commit> <dir> --dry-run` classifies the
  entries against the target directory as files to write, files already
  matching and entries `--clean` would remove, and reports a non-empty
  directory that would block the export, without touching the directory.
- Export preview as JSON: `tome export <commit> <dir> --dry-run --json`
  returns `commit`, `files`, `unchanged`, `removed` and `blocked`.
- Export preflight: `tome export` checks every target, and every entry
  `--clean` would remove, for exclusive access before deleting or writing
  anything, so an open file stops the export instead of failing halfway.
- Open-file previews: `tome pull --dry-run` and `tome switch --dry-run` list
  the target paths another program holds open (`locked` in JSON), matching
  the checkout preflight.
- Branch delete guard: `tome branch --delete` refuses to remove a branch
  whose head no other local ref or fetched upstream reaches; `--force`
  overrides.
- Branch delete preview: `tome branch --delete <name> --dry-run` reports
  whether the branch can be removed or needs `--force`, without deleting
  anything.
- Branch delete preview as JSON: `tome branch --delete <name> --dry-run
  --json` returns `branch`, `blocked` and `commit`.
- Checkout progress: `switch`, `pull` and `restore` print progress lines to
  standard error while they write files (throttled to five per second, every
  64 MiB for a large file, and always on the last file), naming the file and
  reporting files finished against the total and bytes written so far.
- Terminal-aware progress: progress lines appear only when standard error is
  a terminal, so redirected logs and pipes stay clean.
- Clone progress: `tome clone` shows the same file and byte progress while it
  materializes the working copy.
- Export progress: `tome export` reports the same file and byte progress while
  it materializes a snapshot.
- Upload progress: `tome push` reports objects finished and bytes sent while
  it uploads, throttled like checkout progress.
- Fetch progress: `tome fetch` reports commits received while it downloads
  metadata from the server.
- Verification progress: `tome verify --local` reports cached objects rehashed
  while it checks the local cache, throttled like the other progress lines.
- Commit progress: `tome commit` reports the snapshot files stored against
  the total and the bytes staged, throttled like checkout progress.
- Migration progress: `tome remote migrate` reports objects processed against
  the total and bytes copied while it moves a remote.
- Migration preview: `tome remote migrate --dry-run` reports the objects and
  bytes it would copy, the objects the destination already holds and whether
  the metadata would be copied, without writing or moving the configuration;
  `--json` returns `destination`, `objects`, `present`, `bytes` and `metadata`.
- Show progress: `tome show` reports the bytes streamed every 64 MiB, so a
  large asset does not look hung while it is written to stdout.
- Scan progress: `tome commit` reports files hashed against the total and
  bytes hashed while it builds the snapshot, before staging begins; a large
  file reports every 64 MiB read.
- GC progress: `tome gc` reports the metadata it prunes, the objects it
  deletes and the cached objects `--max-size` evicts as the local pass runs,
  throttled like the other progress lines.
- Server-mode GC progress: in server mode the client asks the server for
  progress with `?progress=1`. The server streams newline-delimited progress
  documents before the usual result, so its metadata prune and object
  deletions report through the same lines ahead of the local cache trim;
  servers that ignore the query still return the plain JSON result.
- Rebase progress: `tome rebase` reports commits replayed against the total,
  and the work tree update that follows reports files and bytes like a
  checkout, both on a terminal's standard error.
- Visual repository graph: `integrations/vscode` contains the Tome Graph extension.
  Its webview draws one lane per local branch over the commit history, marks
  unpushed commits and branch heads, lists working tree changes and commit
  files, and shows server-mode remote branches including heads that are not
  fetched yet. It reads everything through the existing `--json` CLI output,
  refreshes on save, offers a status bar entry, and registers a Tome source
  control provider with the working tree changes, a commit message box, and
  graph, refresh, push and fetch actions.
- Branch creation at a commit: `tome branch <name> [<commit>]` creates a new
  branch at the current head or at the given commit. The VS Code graph exposes
  it through "Create Branch Here\u2026", and its commit and branch context menus
  also switch, rename, delete and copy hashes.
- Server configuration file: `tome serve --config <file>` reads listener,
  storage, token, ACL, audit, quota and S3 settings from TOML; explicit flags
  override the file.
- Server service management: `tome service install`, `uninstall`, `start`,
  `stop`, `restart`, `status` and `token` register a hardened systemd unit on
  Linux (dedicated user, `/etc/tome`, `/var/lib/tome`) or a Windows service,
  generating a random token when a configuration does not exist yet.
- Self-update: `tome self-update` reads GitHub releases, verifies the archive
  against `checksums.txt` and replaces the binary; `--check` previews,
  `--prerelease` follows alpha/beta/rc releases, and Debian installs are
  protected from accidental binary replacement.
- Release packaging: the tag workflow produces Debian packages, Windows Inno
  Setup installers and macOS packages, publishes them beside the archives, and
  can push a GPG-signed apt repository to S3-compatible object storage.
- VS Code localization: the Tome Graph extension follows the display language.
  Manifest strings use `package.nls.json`, extension-host messages and the
  graph webview use `l10n/bundle.l10n.<locale>.json`, and Simplified Chinese
  translations are included.

## Known gaps

- Local mode rejects `fetch` and `push`; they belong to server mode.
- Service registration covers systemd on Linux and the Windows SCM; other
  init systems need manual supervision.
- Windows installers and macOS packages are not code-signed, so SmartScreen
  and Gatekeeper show their default warnings.
