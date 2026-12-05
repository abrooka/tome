# Installation

## Install with Go

If you have Go 1.26.5 or newer:

```sh
go install github.com/abrooka/tome/cmd/tome@latest
```

The binary is placed in `$(go env GOPATH)/bin` or `$GOBIN`. Make sure that directory is on your `PATH`.

## Build from source

```sh
git clone https://github.com/abrooka/tome.git
cd tome
go build -o tome ./cmd/tome
```

Move `tome` wherever you keep executables, or run it from the repository.

## Verify the installation

```sh
tome version
```

The output includes the version, commit, build date, and Go runtime:

```text
tome 0.1.0-alpha.1 (commit abc1234, built 2026-12-06, go1.26.5)
```

## Platform notes

- **Windows, Linux and macOS** are supported. Your files are stored with UTF-8 `/` paths and converted at the filesystem boundary.
- On Windows, TOME detects files held open by another application before a checkout and reports them instead of failing halfway through.
- No database server or daemon is required in local mode. The embedded SQLite database lives inside the repository.

## Next

- [Quick start](/guide/quickstart)
- [Core concepts](/guide/concepts)
