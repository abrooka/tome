# Server mode

Local mode is enough for one person and one writer. Use server mode when several people or machines share a repository, when clients are on different networks, or when content should live in S3-compatible object storage.

Server mode keeps authoritative metadata on a coordination server and lets each client work with a local cache.

## Start the server

```sh
tome serve --storage ./storage --listen 0.0.0.0:8080 --token secret
```

- The client and server are the same binary. `tome serve` selects the server role.
- `--storage` is required. Every repository lives under this root.
- The server listens on `127.0.0.1:8080` by default. Exposing it beyond the machine should use `--token`, and TLS should be terminated by a reverse proxy.
- `GET /v1/health` is unauthenticated and reports the server version and storage format.

## Create a working copy

Initialize an empty directory:

```sh
mkdir demo
cd demo
tome init --mode server \
  --endpoint http://server:8080 \
  --repo demo \
  --token secret
```

Or clone an existing repository:

```sh
tome clone http://server:8080 demo ./demo --token secret
tome clone http://server:8080 demo ./demo --branch alt --token secret
```

The destination directory must not exist. `clone` initializes the working copy, fetches the branch, and checks it out in one step.

## Synchronize

```sh
tome status        # ahead/behind the last fetched upstream
tome fetch         # download branch metadata only
tome pull          # fast-forward the branch and check it out
tome push          # upload missing objects, then commits
```

- **`fetch`** downloads commits down to the first one the client already has. It updates the upstream ref and leaves the work tree and local branch alone.
- **`pull`** fetches, fast-forwards the local branch when the local head is an ancestor of the server head, and checks out the result. It refuses when the local branch has commits the server does not.
- **`push`** uploads every object the server is missing, then the commit bundles, and finally advances the branch ref. It refuses when the server head is not in the local history and tells you to pull first.
- **`commit`** works offline. Creating a commit writes objects to the local cache; `push` shares them later.

Preview the expensive ones:

```sh
tome pull --dry-run
tome push --dry-run
```

`pull --dry-run` fetches like a real pull and reports the commits it would apply, the files it would change, local changes that would block it, and locked paths. `push --dry-run` reports the commits and missing objects (with their byte count). Both accept `--json`.

## When histories diverge

History is linear. If the server moves while you have local commits, `push` is refused. Replay your work with rebase:

```sh
tome rebase            # prompt per conflicting path
tome rebase --ours     # keep the local file for every conflict
tome rebase --theirs   # keep the remote file for every conflict
tome rebase --dry-run  # report conflicts without writing
```

Because commits are full snapshots, each replay is a three-way merge per path between the local commit's old parent, the local commit, and the new base. Only manifests are compared, so conflict detection does not download blobs.

When a path conflicts, you can choose to:

- keep the local file;
- take the remote file;
- keep both — the local file stays at its path and the remote file is added with `.remote` before the extension;
- abort, leaving the branch exactly where it was.

Rebase rewrites commit hashes, preserves author and timestamps, and never rewrites blobs. Aborting removes replay commits written before the abort and leaves the branch untouched.

## Authentication and access

- `--token <token>` requires a bearer token on every route except health.
- `--acl <file>` assigns additional tokens per repository. Each line is `<repo> <token>`; `*` covers repositories without their own entry. A repository absent from the file accepts only the server token. The file is read at startup.
- The server token, or the `*` ACL token, can administer the server: list repositories, list branches, and delete a repository.
- `--audit <file>` appends one line per request (time, remote address, method, path, status, duration). Tokens are never logged. `--audit-json` writes JSON lines instead.

Repository-scoped tokens cannot delete repositories.

## Quotas

```sh
tome serve --storage ./storage --quota-objects 100000 --quota-bytes 1099511627776
```

Limits apply per repository. An upload, commit bundle, or ref advance that would exceed a limit fails with `413` before it is stored. Re-uploading an object that already exists does not consume quota. Usage is counted from storage when a repository is first used in a server process and recounted after garbage collection, so limits are approximate while a repository is open.

## S3-compatible storage

Keep metadata on the server's filesystem and store objects in a bucket:

```sh
export AWS_ACCESS_KEY_ID=...
export AWS_SECRET_ACCESS_KEY=...

tome serve --storage ./storage \
  --s3-bucket my-bucket \
  --s3-endpoint s3.us-east-1.amazonaws.com \
  --s3-region us-east-1
```

Relevant flags:

| Flag | Purpose |
| --- | --- |
| `--s3-bucket` | Store objects in this bucket instead of the storage folder |
| `--s3-endpoint` | S3-compatible endpoint host |
| `--s3-region` | Bucket region |
| `--s3-prefix` | Key prefix shared by all repositories |
| `--s3-path-style` | Address buckets by path instead of host (MinIO and similar) |
| `--s3-insecure` | Use plain HTTP |

Credentials come from `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, and `AWS_SESSION_TOKEN`. TOME chunks large files itself, so every object fits in one PUT.

## Administration

From any server-mode working copy:

```sh
tome remote list                 # repositories with usage and limits
tome remote branches             # branches of the configured repository
tome remote branches demo        # branches of another repository
tome remote remove demo --yes    # delete a repository and its objects
```

`tome remote remove` requires the server token. Working copies that still point at the deleted repository keep their local data; a later push recreates it.

`tome remote migrate <path>` is available in **local mode** only. It copies every object and the repository metadata to a new local remote, verifies each object, and points the working copy at the new location. The old remote is left untouched.

## Compatibility

`fetch` and `push` check the server's storage format first and refuse to exchange data when it differs from the client's. A server that predates the format field reports format `0` and is treated as compatible.

## Next

- [Integrity and maintenance](/guide/maintenance)
- [CLI reference](/reference/cli)
