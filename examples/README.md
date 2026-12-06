# Examples

`demo/` is a small, realistic work tree for manual testing and for the
documentation and VS Code extension screenshots. It holds a design project's
palette, logo, hero artwork and notes, and stays under a few kilobytes.

The setup scripts copy it into `examples/.work/demo`, initialize a local-mode
TOME repository, and build a short history with two extra branches plus a
couple of uncommitted edits:

- `main` — three commits;
- `concept` — two commits forked from the second `main` commit;
- `archive` — points at the first commit;
- working tree — `brand/palette.json` modified and `notes/review.md` added.

`examples/.work/` is ignored by Git, so it is safe to recreate at any time.

## Windows

Run these from the repository root:

```powershell
go build -o tome ./cmd/tome
.\examples\setup-demo.ps1 -Tome .\tome.exe
code .\examples\.work\demo
```

Pass `-Force` to delete an existing `examples/.work` and start over.

## Linux and macOS

Run these from the repository root:

```sh
go build -o tome ./cmd/tome
TOME_BIN="$(pwd)/tome" ./examples/setup-demo.sh
code examples/.work/demo
```

Pass `--force` to delete an existing `examples/.work` and start over.

## Screenshot profile

`screenshots/` contains a launcher that opens this demo in an isolated,
English-language VS Code with only the Tome Graph extension installed, so the
documentation screenshots are reproducible. See
[screenshots/README.md](screenshots/README.md).
