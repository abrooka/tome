# VS Code extension

Tome Graph brings a TOME working copy into VS Code. You can read branch history as a graph, inspect what a commit contains, create and switch branches, and commit working tree changes without leaving the editor.

The extension is in the `integrations/vscode` folder of the TOME repository. It calls the `tome` CLI, so it uses the same repository, refs and object store as your terminal.

## Before you start

- VS Code 1.85 or newer.
- A TOME working copy: a folder containing `.tome/config.toml`.
- A `tome` CLI on your `PATH`, or a full path configured later.

The **Create Branch Here…** action needs a CLI that supports `tome branch <name> <commit>`. Run `tome version` to see what you have.

## Install

The extension is not on the Marketplace yet. Build and install it from source:

```sh
cd integrations/vscode
npm install
npm run compile
npx @vscode/vsce package
code --install-extension tome-graph-0.1.0.vsix
```

Reload the window after installing.

To work on the extension itself, open `integrations/vscode` in VS Code and press `F5`. Use the Extension Development Host window that opens; the source window does not run the extension.

## Language

The extension follows the VS Code display language. English and Simplified
Chinese (`zh-cn`) are included. Switch the language with **Configure Display
Language** in the Command Palette, then reload the window.

## Open a repository

Open the working copy as a folder. The extension looks for `.tome/config.toml` at the workspace root and in its ancestors.

If the working copy is somewhere else, point the extension at it:

```json
{
  "tomeGraph.repositoryPath": "D:/assets/design-repo"
}
```

If `tome` is not on `PATH`, give it a full path:

```json
{
  "tomeGraph.binaryPath": "C:/tools/tome.exe"
}
```

## Open the graph

There are three entry points:

- the `Tome: <branch>` item in the status bar;
- **Tome: Show Repository Graph** in the Command Palette;
- the graph button in the Source Control view title.

The panel refreshes when you save a file or focus the window, and when you press **Refresh**.

## Read the graph

![Tome Graph: branches, commits, working tree changes and remote state](/guide/vscode/graph.png)

The history pane draws one lane per local branch:

- branch badges sit on the commit each branch points to;
- the current branch and commits not yet pushed are marked;
- commits shared by several branches converge onto a common lane.

Click a commit to open its details: message, author, date, full hash, parent, and the files that changed relative to its parent. The first commit lists its snapshot instead.

![Commit details: message, author, date, hash and changed files](/guide/vscode/commit-details.png)

The working tree section lists added, modified and deleted paths. Click a path to open it in the editor. In the Source Control view the same changes are split into **Commit List** and **Local Changes**: use the inline `+`/`−` buttons (or the group header actions) to move paths between them, and the commit action records only the commit list. The list is stored in `.tome/selection.json`, so every editor window sees the same selection and a change to an already listed path is committed with its latest content.

In server mode the remote section lists branches from the server and whether each one is synced, ahead, behind or not fetched. Remote heads that are not local yet appear as outlined commits; they carry metadata only until you fetch them. **Push** uploads the commits of the current branch and advances the server branch; **Fetch** downloads remote branch metadata without touching your refs. The commit and current-branch context menus also offer Push, Pull and Fetch, so you can push right after committing.

## Work with commits and branches

Right-click a commit row:

| Action | What it does |
| --- | --- |
| **Create Branch Here…** | Asks for a name and runs `tome branch <name> <commit>`. |
| **Switch to `<branch>`** | Shown for every local branch at that commit except the current one. |
| **Push Current Branch** | Server mode only; runs `tome push`. |
| **Pull Current Branch** | Server mode only; runs `tome pull` to fast-forward and check out the current branch. |
| **Fetch Remote** | Server mode only; runs `tome fetch`. |
| **Restore Files from This Commit…** | Asks for a path and runs `tome restore <commit>:<path>`, offering to overwrite local changes when needed. |
| **Copy Commit Message** | Copies the full commit message. |
| **Copy Commit Hash** | Copies the full hash. |

Right-click a branch in the Branches section:

| Action | What it does |
| --- | --- |
| **Push Branch** | Current branch in server mode only; runs `tome push`. |
| **Pull Branch** | Current branch in server mode only; runs `tome pull`. |
| **Switch** | Switches the working tree to that branch. |
| **Rename** | Renames the branch; the current branch is kept. |
| **Delete** | Asks for confirmation, and offers a force delete when the CLI reports commits no other branch reaches. |

Switching refuses to overwrite modified files. Commit or revert them first, as you would on the command line.

## Commit from Source Control

Tome registers itself as a source control provider, so it appears next to Git in the Source Control view:

- the **Changes** group lists the working tree;
- type a message in the input box and press `Ctrl+Enter`, or click the check button in the Tome repository header;
- **Graph**, **Refresh** and, in server mode, **Push** and **Fetch** sit in the same toolbar.

![Tome in the Source Control view: changes, message input and toolbar actions](/guide/vscode/source-control.png)

The commit button only appears while there are working tree changes. VS Code does not allow a third-party extension to place a button inside its input box, so the button lives in the provider header; the placeholder text points to it.

## Settings

| Setting | Default | Description |
| --- | --- | --- |
| `tomeGraph.binaryPath` | `tome` | Path to the CLI. A bare name is resolved from `PATH`. |
| `tomeGraph.repositoryPath` | empty | Working copy to open. Relative paths start at the first workspace folder; empty auto-detects. |
| `tomeGraph.logLimit` | `300` | Maximum commits loaded per branch (10–5000). |
| `tomeGraph.refreshOnSave` | `true` | Refresh after a save or when the window regains focus. |

## Troubleshooting

| Symptom | Fix |
| --- | --- |
| No status bar item or empty graph | Open a folder containing `.tome/config.toml`, or set `tomeGraph.repositoryPath`. |
| `tome CLI not found` | Set `tomeGraph.binaryPath` to the executable. |
| **Create Branch Here…** fails with a usage error | The CLI is older than the extension; upgrade `tome`. |
| Remote branches are missing or stale | Use **Fetch**. |
| **Push** is rejected | The server only accepts fast-forward updates. **Fetch**, reconcile the branch, then push again. |
| Commit button is not shown | The working tree is clean, or the state has not loaded yet. Press **Refresh**. |
| Changes do not appear after upgrading | Reload the window. |

## Limitations

- TOME compares hashes and sizes; the extension never shows a text diff, and binary assets have no line-level view.
- Remote history is only available after a fetch; unfetched heads are metadata-only.
- The graph reads state through the CLI. Very large repositories can take a moment with a high `tomeGraph.logLimit`.

## Next

- [Branches and switching](/guide/branches)
- [Server mode](/guide/collaboration)
- [CLI reference](/reference/cli)
