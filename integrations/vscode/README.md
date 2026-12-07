# Tome Graph

A VS Code extension that visualizes a TOME working copy: local branch state,
commit history, working tree changes, and remote repository state. It is the
TOME counterpart to Git Graph, powered by the `tome` CLI's `--json` output.

## Features

- **Commit graph.** Every local branch gets a colored lane over the commit
  history. Branch heads carry badges, the current branch is marked, and
  unpushed commits are flagged. Shared ancestors connect the lanes.
- **Working tree.** Added, modified and deleted paths from `tome status`.
  Click a path to open the file in the editor.
- **Commit details.** Author, date, message, parent and full hash, plus the
  files the commit changed (a diff against its parent, or the snapshot for the
  first commit). Click a path to open it.
- **Remote state.** In server mode the panel lists the server endpoint and its
  branches, including heads that have not been fetched locally, and labels
  each branch synced, ahead, behind or not fetched. In local mode it shows the
  remote folder that holds the authoritative metadata.
- **Upstream status.** Ahead/behind against the fetched upstream ref, from
  `tome status`.
- **Status bar entry.** An always-visible `Tome Graph` status bar item shows
  the branch, ahead/behind counts and working tree change count; click it to
  open the graph.
- **Source Control integration.** A `Tome` source control provider lists the
  working tree changes with added/modified/deleted decorations, provides a
  commit message box and commit action, and adds Graph/Refresh/Push/Fetch
  toolbar actions.
- **Branch filter.** Click a branch in the Branches section to show only its
  history; click again (or the filter chip) to clear.
- **Commit and branch actions.** Right-click a commit to create a branch at
  that commit, switch to a branch pointing at it, push/pull/fetch in server
  mode, restore a file from that commit, or copy its message or hash.
  Right-click the current branch to push or pull it, or any branch to switch,
  rename or delete it, or copy its head hash.
- **Refresh on save** and on window focus, plus manual Refresh. Server-mode
  repositories also get Push and Fetch buttons.

## Source Control integration

The extension registers a `Tome` source control provider, so TOME repositories
appear in the Source Control view alongside Git:

- Two groups split the working tree: `Commit List` and `Local Changes`. Click a
  resource to open the file; deleted paths are shown struck through.
- Use the inline `+`/`−` actions, or the group header actions, to move paths
  between the groups. The selection is stored in `.tome/selection.json`, so
  several editor windows and the CLI share one commit list.
- The commit message box feeds `tome commit -m <message> --selection-file
  .tome/selection.json` through its accept action, so only the commit list is
  recorded. Paths committed elsewhere or changed back drop out of the list;
  a file modified after being added is committed with its latest content.
- Right-click a change to open the file, copy its relative path or discard its
  changes. Discarding restores modified and deleted files from `HEAD` and
  removes added files. The `Local Changes` group header has a Discard All
  Changes button.
- The provider toolbar offers the graph, refresh and (server mode) push and
  fetch actions.

## Commit and branch actions

Right-click a commit row to:

- **Create Branch Here…** — prompts for a name and runs
  `tome branch <name> <commit>`.
- **Switch to `<branch>`** — shown for every local branch pointing at that
  commit except the current one.
- **Push Current Branch**, **Pull Current Branch**, **Fetch Remote** — server
  mode only, matching `tome push`, `tome pull` and `tome fetch`.
- **Restore Files from This Commit…** — prompts for a file or folder path and runs
  `tome restore <commit>:<path>`. When local changes block it, offers to
  overwrite them.
- **Copy Commit Message**.
- **Copy Commit Hash**.

Right-click a branch in the Branches section to switch to it, rename it, delete
it (with a confirmation and a force fallback when the CLI reports unreachable
commits), or copy its head hash. For the current branch in server mode, its
menu starts with **Push Branch** and **Pull Branch**.

## Localization

The extension follows the VS Code display language. English is the source
language and Simplified Chinese (`zh-cn`) translations are included for the
extension manifest, extension-host messages and the graph webview.

To add another language, add `package.nls.<locale>.json` for the strings
referenced from `package.json` and `l10n/bundle.l10n.<locale>.json` for the
strings passed to `vscode.l10n.t` and the webview message table. Restart VS
Code with `--locale <locale>` to test it.

## Requirements

- The `tome` CLI on `PATH`, or `tomeGraph.binaryPath` pointing at it.
- A TOME working copy opened in the workspace (the folder containing
  `.tome/config.toml`), or `tomeGraph.repositoryPath` pointing at one.

## Build and run

```sh
cd integrations/vscode
npm install
npm run compile
```

Open this folder in VS Code and press F5 to launch an Extension Development
Host. To package it, use `vsce package` after compiling.

## Settings

| Setting | Default | Description |
| --- | --- | --- |
| `tomeGraph.binaryPath` | `tome` | Path to the tome CLI executable. |
| `tomeGraph.repositoryPath` | empty | Working copy path; relative paths resolve from the first workspace folder. Empty auto-detects the repository. |
| `tomeGraph.logLimit` | `300` | Maximum commits loaded per branch. |
| `tomeGraph.refreshOnSave` | `true` | Refresh after a save or when the window regains focus. |

## How it reads the repository

The extension reads state with `status --json`, `branch --json`, `log --json`,
`remote branches --json`, `diff --json` and `ls --json`, and reads
`.tome/config.toml` directly to show the mode and the configured remote. The
Fetch button runs `tome fetch`, which only downloads branch metadata; it never
moves a ref or touches the working tree. The Push button runs `tome push`,
which uploads commits for the current branch and advances the server branch;
the context-menu Pull runs `tome pull` to fast-forward and check out the
current branch. The Commit action runs `tome commit -m`, and the commit
context menu runs `tome restore` for a chosen path.

## Limitations

- History is loaded per branch up to `tomeGraph.logLimit` commits; the panel
  notes when a branch was truncated.
- Fetch, Push and Pull are offered in server mode only, because local mode
  keeps the remote folder up to date directly.
- Live remote branch state needs a reachable server. An unreachable server is
  reported as a warning while local state stays available.
- TOME history is linear; the graph has no merge lines.
