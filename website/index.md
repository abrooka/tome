---
layout: home

hero:
  name: TOME
  text: Version large binary assets
  tagline: Git-like branches and history for design files, video, archives and game assets. Content is stored once by SHA-256 and never rewritten.
  image:
    src: /logo-padded-light.svg
    alt: TOME
  actions:
    - theme: brand
      text: Get started
      link: /guide/introduction
    - theme: alt
      text: Quick start
      link: /guide/quickstart
    - theme: alt
      text: GitHub
      link: https://github.com/abrooka/tome

features:
  - title: Content-addressed storage
    details: Every file and chunk is addressed by its SHA-256. Identical bytes are stored once per repository.
  - title: Whole-file snapshots
    details: A commit records the manifest of every tracked path. Switching branches is a lookup, not a replay of diffs.
  - title: Chunked transfers
    details: Large files split into fixed or content-defined chunks that upload in parallel and resume at chunk granularity.
  - title: Local or server mode
    details: Point a repository at a folder, or run the built-in server backed by a folder or S3-compatible storage.
  - title: Safe by default
    details: Checkouts are journalled and resumable, local changes are reported before anything is written, and reads are hash-verified.
  - title: Scriptable output
    details: Every inspection command offers JSON output, and most writing commands offer a dry-run preview.
---

## Why TOME?

Git is built for text. It stores deltas, diffs files line by line, and repacks
history to save space. For a 2 GB design file or a video project those choices
are expensive and often useless: binary formats cannot be merged, and a single
small edit produces a new full blob.

TOME takes a different path for binary assets:

- A **commit is a full snapshot** — a manifest of every tracked path.
- Content is **addressed by SHA-256** and stored once, never rewritten.
- Large files are **split into chunks** so transfers parallelize and resume.
- History is **linear**; there are no merge commits to resolve.

Start with [Introduction](/guide/introduction), or jump straight to the
[Quick start](/guide/quickstart).
