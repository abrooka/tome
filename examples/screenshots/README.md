# Screenshot profile

`launch.ps1` (Windows) and `launch.sh` (Linux and macOS) open the demo work tree
in an isolated VS Code instance that is set up for documentation screenshots:

- a private user data dir and extensions dir under `examples/.screenshots/`, so
  your normal editor settings, themes and extensions are untouched;
- only the Tome Graph extension is installed, built from `integrations/vscode`;
- English UI (`--locale=en`);
- the built-in Git and GitHub extensions are disabled, so the Source Control
  view shows Tome on its own;
- the `tome` CLI is built into `examples/.screenshots/bin` and put on `PATH`.

The demo repository is created by `../setup-demo.ps1` or `../setup-demo.sh` when
it is missing. Pass `-RefreshDemo` (`--refresh-demo`) to rebuild it.

All generated state lives in `examples/.screenshots/` and is ignored by Git.
The profile is recreated on every launch, so close the previous screenshot
window before running the launcher again.

Requirements: Go (to build the CLI), Node.js and npm (to build and package the
extension), and the `code` CLI on `PATH` (or set `CODE_BIN` for `launch.sh`).

## Windows

```powershell
.\examples\screenshots\launch.ps1
.\examples\screenshots\launch.ps1 -RefreshDemo
```

## Linux and macOS

```sh
./examples/screenshots/launch.sh
./examples/screenshots/launch.sh --refresh-demo
```

The window opens on `tome-shots.code-workspace`, which pins the title, hides the
Welcome page and uses the default dark theme. Open the graph from the Tome
status bar item, or run **Tome: Show Repository Graph** in the Command Palette.

To change the screenshots, edit `integrations/vscode` and rerun the launcher; the
extension is repackaged and reinstalled into the isolated profile each time.
