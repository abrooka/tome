import * as path from "path";
import * as vscode from "vscode";

import { readTomeConfig, TomeConfig } from "./configFile";
import { CommitDetails, CommitFileChange, GraphAction, GraphPanel } from "./graphPanel";
import { t } from "./localize";
import { buildState, GraphState, RepoSummary } from "./model";
import { TomeDecorationProvider, TomeScmProvider } from "./scmProvider";
import { SelectionStore } from "./selection";
import * as tome from "./tomeCli";

const FILE_LIMIT = 300;
const DEFAULT_LOG_LIMIT = 300;

interface ResolvedRepo {
  root: string;
  config: TomeConfig | undefined;
}

let extensionUri: vscode.Uri;
let output: vscode.OutputChannel;
let statusBar: vscode.StatusBarItem;
let scm: TomeScmProvider | undefined;
let decorations: TomeDecorationProvider | undefined;
let selection: SelectionStore | undefined;
let activeRoot: string | undefined;
let lastState: GraphState | undefined;
let refreshing = false;
let refreshQueued = false;
let refreshTimer: NodeJS.Timeout | undefined;

export function activate(context: vscode.ExtensionContext): void {
  extensionUri = context.extensionUri;
  output = vscode.window.createOutputChannel("Tome Graph");
  context.subscriptions.push(output);

  // The branch summary and the actions menu are rendered by the SCM status bar
  // as one connected two-segment group: branch (opens the graph) + "…" (menu).
  // This fallback item is only shown when no Tome repository is open.
  statusBar = vscode.window.createStatusBarItem(vscode.StatusBarAlignment.Left, 100);
  statusBar.command = "tomeGraph.show";
  context.subscriptions.push(statusBar);
  updateStatusBar(undefined);

  scm = new TomeScmProvider();
  context.subscriptions.push(scm);

  decorations = new TomeDecorationProvider();
  context.subscriptions.push(decorations);

  selection = new SelectionStore();
  context.subscriptions.push(selection);
  context.subscriptions.push(
    selection.onDidChange(() => {
      scm?.update(lastState, activeRoot, selection);
    }),
  );

  context.subscriptions.push(
    vscode.commands.registerCommand("tomeGraph.show", () => {
      void showGraph();
    }),
    vscode.commands.registerCommand("tomeGraph.moreActions", () => {
      void showStatusBarActions();
    }),
    vscode.commands.registerCommand("tomeGraph.refresh", () => {
      void refresh(true);
    }),
    vscode.commands.registerCommand("tomeGraph.fetch", () => {
      void fetchRemote();
    }),
    vscode.commands.registerCommand("tomeGraph.push", () => {
      void pushRemote();
    }),
    vscode.commands.registerCommand("tomeGraph.commit", () => {
      void commitFromScm();
    }),
    vscode.commands.registerCommand("tomeGraph.addToCommit", (target: unknown) => {
      void moveToCommit(target, true);
    }),
    vscode.commands.registerCommand("tomeGraph.removeFromCommit", (target: unknown) => {
      void moveToCommit(target, false);
    }),
    vscode.commands.registerCommand("tomeGraph.addAllToCommit", () => {
      void selectAllChanges();
    }),
    vscode.commands.registerCommand("tomeGraph.removeAllFromCommit", () => {
      void clearCommitList();
    }),
    vscode.commands.registerCommand("tomeGraph.openChange", (target: unknown) => {
      void openChange(target);
    }),
    vscode.commands.registerCommand("tomeGraph.copyPath", (target: unknown) => {
      void copyPath(target);
    }),
    vscode.commands.registerCommand("tomeGraph.discardChange", (target: unknown) => {
      void discardChanges(target);
    }),
    vscode.commands.registerCommand("tomeGraph.discardAll", () => {
      void discardAll();
    }),
  );

  context.subscriptions.push(
    vscode.workspace.onDidSaveTextDocument(() => scheduleRefresh()),
    vscode.window.onDidChangeWindowState((state) => {
      if (state.focused) {
        scheduleRefresh();
      }
    }),
    vscode.workspace.onDidChangeConfiguration((event) => {
      if (event.affectsConfiguration("tomeGraph")) {
        void refresh(false);
      }
    }),
  );

  const configWatcher = vscode.workspace.createFileSystemWatcher("**/.tome/config.toml");
  configWatcher.onDidChange(() => scheduleRefresh());
  configWatcher.onDidCreate(() => scheduleRefresh());
  context.subscriptions.push(configWatcher);

  // File operations such as Ctrl+C/Ctrl+V in the Explorer do not raise save
  // events, so watch the working tree itself for created, deleted and changed
  // files. Tome's own storage under .tome is ignored to avoid refresh loops.
  const treeWatcher = vscode.workspace.createFileSystemWatcher("**/*");
  treeWatcher.onDidCreate((uri) => scheduleRefreshForChange(uri));
  treeWatcher.onDidDelete((uri) => scheduleRefreshForChange(uri));
  treeWatcher.onDidChange((uri) => scheduleRefreshForChange(uri));
  context.subscriptions.push(treeWatcher);

  context.subscriptions.push(
    new vscode.Disposable(() => {
      clearRefreshTimer();
    }),
  );

  void refresh(false);
}

export function deactivate(): void {
  clearRefreshTimer();
}

function clearRefreshTimer(): void {
  if (refreshTimer) {
    clearTimeout(refreshTimer);
    refreshTimer = undefined;
  }
}

function scheduleRefresh(): void {
  const configuration = vscode.workspace.getConfiguration("tomeGraph");
  if (!(configuration.get<boolean>("refreshOnSave") ?? true)) {
    return;
  }
  if (refreshTimer) {
    clearTimeout(refreshTimer);
  }
  refreshTimer = setTimeout(() => {
    refreshTimer = undefined;
    void refresh(false);
  }, 800);
}

/** Refreshes for working-tree changes, skipping paths outside the repository
 * and Tome's own .tome storage, whose writes would otherwise loop. */
function scheduleRefreshForChange(uri: vscode.Uri): void {
  if (!activeRoot) {
    return;
  }
  const relative = path.relative(activeRoot, uri.fsPath);
  if (relative === "" || relative.startsWith("..") || path.isAbsolute(relative)) {
    return;
  }
  const top = relative.split(/[\\/]/)[0];
  if (top.toLowerCase() === ".tome") {
    return;
  }
  scheduleRefresh();
}

async function resolveRepo(): Promise<ResolvedRepo | undefined> {
  const configuration = vscode.workspace.getConfiguration("tomeGraph");
  const configured = (configuration.get<string>("repositoryPath") ?? "").trim();
  const folders = vscode.workspace.workspaceFolders ?? [];

  if (configured !== "") {
    let root = configured;
    if (!path.isAbsolute(root)) {
      if (folders.length === 0) {
        return undefined;
      }
      root = path.join(folders[0].uri.fsPath, root);
    }
    return { root, config: await readTomeConfig(root) };
  }

  for (const folder of folders) {
    const root = folder.uri.fsPath;
    const config = await readTomeConfig(root);
    if (config) {
      return { root, config };
    }
  }
  return undefined;
}

function cliOptions(root: string): tome.TomeOptions {
  const configuration = vscode.workspace.getConfiguration("tomeGraph");
  const binary = (configuration.get<string>("binaryPath") ?? "").trim() || "tome";
  return { binary, cwd: root };
}

async function refresh(showErrors: boolean): Promise<void> {
  if (refreshing) {
    refreshQueued = true;
    return;
  }
  refreshing = true;
  GraphPanel.current?.setBusy(true);

  try {
    const repo = await resolveRepo();
    if (!repo) {
      activeRoot = undefined;
      lastState = undefined;
      updateStatusBar(undefined);
      scm?.update(undefined, undefined);
      decorations?.update(undefined, undefined);
      await vscode.commands.executeCommand("setContext", "tomeGraph.serverMode", false);
      await vscode.commands.executeCommand("setContext", "tomeGraph.hasChanges", false);
      GraphPanel.current?.setError(
        t("No TOME repository found in this workspace. Open a working copy or set \"tomeGraph.repositoryPath\"."),
      );
      return;
    }
    if (!repo.config) {
      throw new Error(
        t("{0} does not contain .tome/config.toml, so it is not a TOME working copy.", repo.root),
      );
    }
    activeRoot = repo.root;

    const configuration = vscode.workspace.getConfiguration("tomeGraph");
    const logLimit = clamp(configuration.get<number>("logLimit") ?? DEFAULT_LOG_LIMIT, 10, 5000);
    const options = cliOptions(repo.root);

    const [status, branches] = await Promise.all([tome.getStatus(options), tome.getBranches(options)]);

    const logs: Record<string, tome.LogCommit[]> = {};
    const warnings: string[] = [];
    await Promise.all(
      branches.map(async (branch) => {
        try {
          logs[branch.name] = await tome.getLog(options, branch.name, logLimit);
        } catch (error) {
          logs[branch.name] = [];
          warnings.push(t("History for {0} is unavailable: {1}", branch.name, messageOf(error)));
        }
      }),
    );

    const serverMode = repo.config.mode === "server";
    let remoteBranches: tome.RemoteBranchRecord[] | undefined;
    let remoteError: string | undefined;
    if (serverMode) {
      try {
        remoteBranches = await tome.getRemoteBranches(options);
      } catch (error) {
        remoteError = t("Remote state is unavailable: {0}", messageOf(error));
      }
    }

    const state = buildState({
      repo: summarizeRepo(repo),
      status,
      branches,
      logs,
      remoteBranches,
      remoteError,
      logLimit,
    });
    if (warnings.length > 0) {
      state.warnings.push(...warnings);
    }

    lastState = state;
    if (selection) {
      try {
        await selection.open(repo.root);
        await selection.reconcile(state.changes);
      } catch (error) {
        output.appendLine(`[selection] ${messageOf(error)}`);
      }
    }
    GraphPanel.current?.resetDetails();
    GraphPanel.current?.setState(state);
    updateStatusBar(state);
    scm?.update(state, repo.root, selection);
    decorations?.update(state, repo.root);
    await vscode.commands.executeCommand("setContext", "tomeGraph.serverMode", serverMode);
    await vscode.commands.executeCommand("setContext", "tomeGraph.hasChanges", state.changes.length > 0);
  } catch (error) {
    const message = messageOf(error);
    lastState = undefined;
    activeRoot = undefined;
    updateStatusBar(undefined);
    scm?.update(undefined, undefined);
    decorations?.update(undefined, undefined);
    await vscode.commands.executeCommand("setContext", "tomeGraph.hasChanges", false);
    output.appendLine(`[refresh] ${message}`);
    GraphPanel.current?.setError(message);
    if (showErrors) {
      void vscode.window.showErrorMessage(t("Tome Graph: {0}", message));
    }
  } finally {
    refreshing = false;
    GraphPanel.current?.setBusy(false);
    if (refreshQueued) {
      refreshQueued = false;
      void refresh(false);
    }
  }
}

function summarizeRepo(repo: ResolvedRepo): RepoSummary {
  const config = repo.config;
  const serverMode = config?.mode === "server";
  const remoteLabel = serverMode
    ? `${config?.remoteEndpoint ?? ""}/${config?.remoteRepo ?? ""}`
    : config?.remotePath ?? "";
  return {
    root: repo.root,
    name: path.basename(repo.root),
    mode: config?.mode ?? "",
    remoteType: config?.remoteType ?? "",
    remoteLabel,
    remotePath: config?.remotePath || undefined,
    endpoint: config?.remoteEndpoint || undefined,
    remoteRepo: config?.remoteRepo || undefined,
  };
}

function updateStatusBar(state: GraphState | undefined): void {
  if (state) {
    statusBar.hide();
    return;
  }
  statusBar.text = "$(git-branch) Tome Graph";
  statusBar.tooltip = t("Open the Tome graph");
  statusBar.show();
}

async function showStatusBarActions(): Promise<void> {
  const items: Array<vscode.QuickPickItem & { command: string }> = [
    { label: `$(git-branch) ${t("Open the Tome graph")}`, command: "tomeGraph.show" },
  ];
  if (lastState && lastState.changes.length > 0) {
    items.push({ label: `$(check) ${t("Commit")}`, command: "tomeGraph.commit" });
  }
  if (lastState?.repo.mode === "server") {
    items.push({ label: `$(cloud-download) ${t("Fetch")}`, command: "tomeGraph.fetch" });
    items.push({ label: `$(cloud-upload) ${t("Push")}`, command: "tomeGraph.push" });
  }
  items.push({ label: `$(refresh) ${t("Refresh")}`, command: "tomeGraph.refresh" });
  const picked = await vscode.window.showQuickPick(items, { placeHolder: t("More Actions") });
  if (picked) {
    await vscode.commands.executeCommand(picked.command);
  }
}

async function showGraph(): Promise<void> {
  if (GraphPanel.current) {
    GraphPanel.current.reveal();
    if (lastState) {
      GraphPanel.current.setState(lastState);
    }
    return;
  }

  const panel = GraphPanel.create(extensionUri, {
    refresh: () => refresh(false),
    fetch: fetchRemote,
    push: pushRemote,
    pull: pullRemote,
    openFile,
    loadDetails: loadCommitDetails,
    runAction: runGraphAction,
  });
  if (lastState) {
    panel.setState(lastState);
  }
  await refresh(false);
}

async function runGraphAction(action: GraphAction): Promise<void> {
  const repo = await resolveRepo();
  if (!repo || !repo.config) {
    void vscode.window.showInformationMessage(t("Tome Graph: open a TOME working copy first."));
    return;
  }
  const options = cliOptions(repo.root);

  try {
    switch (action.type) {
      case "copyHash":
        await vscode.env.clipboard.writeText(action.hash);
        return;
      case "copyMessage":
        await vscode.env.clipboard.writeText(action.message);
        return;
      case "restoreFile": {
        const short = action.hash.slice(0, 7);
        const target = await vscode.window.showInputBox({
          title: t("Restore File"),
          prompt: t("Path of the file or folder to restore from commit {0}", short),
          placeHolder: t("path relative to the repository root"),
          validateInput: (value) =>
            value.trim() === "" ? t("Enter a path.") : undefined,
        });
        if (!target) {
          return;
        }
        const filePath = target.trim();
        try {
          await runCli(`tome restore ${short}:${filePath}`, () =>
            tome.restore(options, action.hash, filePath, false),
          );
        } catch (error) {
          if (!messageOf(error).includes("use --force")) {
            throw error;
          }
          const overwriteLabel = t("Overwrite");
          const confirmed = await vscode.window.showWarningMessage(
            t(
              "\"{0}\" has local changes. Overwrite them with the version from {1}?",
              filePath,
              short,
            ),
            { modal: true },
            overwriteLabel,
          );
          if (confirmed !== overwriteLabel) {
            return;
          }
          await runCli(`tome restore --force ${short}:${filePath}`, () =>
            tome.restore(options, action.hash, filePath, true),
          );
        }
        void vscode.window.showInformationMessage(t("Tome: restored {0}.", filePath));
        await refresh(false);
        return;
      }
      case "createBranch": {
        const name = await vscode.window.showInputBox({
          title: t("Create Branch"),
          prompt: t("New branch at {0}", action.hash.slice(0, 7)),
          placeHolder: t("branch name"),
          validateInput: (value) =>
            value.trim() === "" ? t("Enter a branch name.") : undefined,
        });
        if (!name) {
          return;
        }
        const branchName = name.trim();
        await runCli(`tome branch ${branchName}`, () =>
          tome.createBranch(options, branchName, action.hash),
        );
        void vscode.window.showInformationMessage(t("Tome: created branch {0}.", branchName));
        await refresh(false);
        return;
      }
      case "switchBranch": {
        await runCli(`tome switch ${action.name}`, () => tome.switchBranch(options, action.name));
        await refresh(false);
        return;
      }
      case "renameBranch": {
        const name = await vscode.window.showInputBox({
          title: t("Rename Branch"),
          value: action.name,
          validateInput: (value) =>
            value.trim() === "" ? t("Enter a branch name.") : undefined,
        });
        if (!name || name.trim() === action.name) {
          return;
        }
        const newName = name.trim();
        await runCli(`tome branch --move ${action.name} ${newName}`, () =>
          tome.renameBranch(options, action.name, newName),
        );
        await refresh(false);
        return;
      }
      case "deleteBranch": {
        const deleteLabel = t("Delete");
        const confirmed = await vscode.window.showWarningMessage(
          t("Delete branch \"{0}\"?", action.name),
          { modal: true },
          deleteLabel,
        );
        if (confirmed !== deleteLabel) {
          return;
        }
        try {
          await runCli(`tome branch --delete ${action.name}`, () =>
            tome.deleteBranch(options, action.name, false),
          );
        } catch (error) {
          if (!messageOf(error).includes("use --force")) {
            throw error;
          }
          const forceDeleteLabel = t("Force Delete");
          const forced = await vscode.window.showWarningMessage(
            t(
              "Branch \"{0}\" has commits no other branch reaches. Delete it anyway?",
              action.name,
            ),
            { modal: true },
            forceDeleteLabel,
          );
          if (forced !== forceDeleteLabel) {
            return;
          }
          await runCli(`tome branch --delete --force ${action.name}`, () =>
            tome.deleteBranch(options, action.name, true),
          );
        }
        await refresh(false);
        return;
      }
      default:
        return;
    }
  } catch (error) {
    const message = messageOf(error);
    output.appendLine(`[${action.type}] ${message}`);
    void vscode.window.showErrorMessage(t("Tome: {0}", message));
  }
}

async function runCli(title: string, action: () => Promise<string>): Promise<void> {
  await vscode.window.withProgress(
    {
      location: vscode.ProgressLocation.Notification,
      title,
      cancellable: false,
    },
    async () => {
      const text = await action();
      if (text.trim() !== "") {
        output.appendLine(text.trim());
      }
    },
  );
}

async function commitFromScm(): Promise<void> {
  const repo = await resolveRepo();
  if (!repo || !repo.config) {
    void vscode.window.showInformationMessage(t("Tome Graph: open a TOME working copy first."));
    return;
  }
  const message = (scm?.inputBoxValue() ?? "").trim();
  if (message === "") {
    void vscode.window.showWarningMessage(
      t("Tome Graph: enter a commit message in the Source Control input box first."),
    );
    return;
  }

  if (!selection) {
    return;
  }
  try {
    await selection.open(repo.root);
    // Another window may have changed the list since the last refresh.
    await selection.sync();
  } catch (error) {
    void vscode.window.showErrorMessage(t("Tome Graph: {0}", messageOf(error)));
    return;
  }
  if (selection.paths().length === 0) {
    void vscode.window.showWarningMessage(
      t("Tome Graph: the commit list is empty. Add changes to it before committing."),
    );
    return;
  }

  try {
    await vscode.window.withProgress(
      {
        location: vscode.ProgressLocation.Notification,
        title: "tome commit",
        cancellable: false,
      },
      async () => {
        const text = await tome.commit(cliOptions(repo.root), message, selection?.filePath());
        if (text.trim() !== "") {
          output.appendLine(text.trim());
        }
      },
    );
    scm?.clearInput();
    await refresh(true);
  } catch (error) {
    const text = messageOf(error);
    output.appendLine(`[commit] ${text}`);
    void vscode.window.showErrorMessage(t("Tome commit failed: {0}", text));
  }
}

/** Moves the selected SCM resources into or out of the commit list. */
async function moveToCommit(target: unknown, selected: boolean): Promise<void> {
  if (!selection || !lastState || !activeRoot) {
    return;
  }
  const paths = new Set<string>();
  for (const uri of targetUris(target)) {
    const relative = relativeInside(activeRoot, uri.fsPath);
    if (relative === undefined) {
      continue;
    }
    const change = findChange(lastState.changes, relative);
    if (change) {
      paths.add(change.path);
    }
  }
  if (paths.size === 0) {
    return;
  }
  const store = selection;
  await updateSelection(() =>
    selected ? store.add(paths) : store.remove(paths),
  );
}

/** Adds every changed path to the commit list. */
async function selectAllChanges(): Promise<void> {
  const store = selection;
  if (!store || !lastState) {
    return;
  }
  const paths = lastState.changes.map((change) => change.path);
  await updateSelection(() => store.add(paths));
}

/** Empties the commit list, leaving every change as a local change. */
async function clearCommitList(): Promise<void> {
  const store = selection;
  if (!store) {
    return;
  }
  await updateSelection(() => store.clear());
}

/** Runs a commit list mutation and surfaces lock or IO failures. */
async function updateSelection(action: () => Promise<void>): Promise<void> {
  try {
    await action();
  } catch (error) {
    output.appendLine(`[selection] ${messageOf(error)}`);
    void vscode.window.showErrorMessage(t("Tome: {0}", messageOf(error)));
  }
}

async function fetchRemote(): Promise<void> {
  const repo = await resolveRepo();
  if (!repo || !repo.config) {
    void vscode.window.showInformationMessage(t("Tome Graph: open a TOME working copy first."));
    return;
  }
  if (repo.config.mode !== "server") {
    void vscode.window.showInformationMessage(
      t("Tome Graph: fetch applies to server-mode repositories. Local mode reads the remote folder directly."),
    );
    return;
  }

  try {
    await vscode.window.withProgress(
      {
        location: vscode.ProgressLocation.Notification,
        title: "tome fetch",
        cancellable: false,
      },
      async () => {
        const text = await tome.fetchRemote(cliOptions(repo.root));
        if (text.trim() !== "") {
          output.appendLine(text.trim());
        }
      },
    );
    await refresh(true);
  } catch (error) {
    const message = messageOf(error);
    output.appendLine(`[fetch] ${message}`);
    void vscode.window.showErrorMessage(t("Tome fetch failed: {0}", message));
  }
}

async function pushRemote(): Promise<void> {
  const repo = await resolveRepo();
  if (!repo || !repo.config) {
    void vscode.window.showInformationMessage(t("Tome Graph: open a TOME working copy first."));
    return;
  }
  if (repo.config.mode !== "server") {
    void vscode.window.showInformationMessage(
      t("Tome Graph: push applies to server-mode repositories. Local mode keeps the remote folder up to date."),
    );
    return;
  }

  try {
    await vscode.window.withProgress(
      {
        location: vscode.ProgressLocation.Notification,
        title: "tome push",
        cancellable: false,
      },
      async () => {
        const text = await tome.pushRemote(cliOptions(repo.root));
        if (text.trim() !== "") {
          output.appendLine(text.trim());
        }
      },
    );
    await refresh(true);
  } catch (error) {
    const message = messageOf(error);
    output.appendLine(`[push] ${message}`);
    void vscode.window.showErrorMessage(t("Tome push failed: {0}", message));
  }
}

async function pullRemote(): Promise<void> {
  const repo = await resolveRepo();
  if (!repo || !repo.config) {
    void vscode.window.showInformationMessage(t("Tome Graph: open a TOME working copy first."));
    return;
  }
  if (repo.config.mode !== "server") {
    void vscode.window.showInformationMessage(
      t("Tome Graph: pull applies to server-mode repositories. Local mode keeps the remote folder up to date."),
    );
    return;
  }

  try {
    await vscode.window.withProgress(
      {
        location: vscode.ProgressLocation.Notification,
        title: "tome pull",
        cancellable: false,
      },
      async () => {
        const text = await tome.pullRemote(cliOptions(repo.root));
        if (text.trim() !== "") {
          output.appendLine(text.trim());
        }
      },
    );
    await refresh(true);
  } catch (error) {
    const message = messageOf(error);
    output.appendLine(`[pull] ${message}`);
    void vscode.window.showErrorMessage(t("Tome pull failed: {0}", message));
  }
}

async function openFile(relativePath: string): Promise<void> {
  const repo = await resolveRepo();
  if (!repo) {
    return;
  }
  const uri = vscode.Uri.file(path.join(repo.root, relativePath));
  try {
    await vscode.workspace.fs.stat(uri);
  } catch {
    void vscode.window.showWarningMessage(
      t("Tome Graph: \"{0}\" is not in the working tree.", relativePath),
    );
    return;
  }
  await vscode.commands.executeCommand("vscode.open", uri);
}

async function openChange(target: unknown): Promise<void> {
  const uri = firstTargetUri(target);
  if (!uri) {
    if (typeof target === "string" && target !== "") {
      await openFile(target);
    }
    return;
  }
  const repo = await resolveRepo();
  if (repo) {
    const relative = relativeInside(repo.root, uri.fsPath);
    if (relative !== undefined) {
      await openFile(relative);
      return;
    }
  }
  try {
    await vscode.workspace.fs.stat(uri);
  } catch {
    void vscode.window.showWarningMessage(
      t("Tome Graph: \"{0}\" is not in the working tree.", uri.fsPath),
    );
    return;
  }
  await vscode.commands.executeCommand("vscode.open", uri);
}

async function copyPath(target: unknown): Promise<void> {
  const uri = firstTargetUri(target);
  if (!uri) {
    if (typeof target === "string" && target !== "") {
      await vscode.env.clipboard.writeText(target.replace(/\\/g, "/"));
    }
    return;
  }
  const repo = await resolveRepo();
  if (!repo) {
    return;
  }
  const relative = relativeInside(repo.root, uri.fsPath);
  await vscode.env.clipboard.writeText(relative ?? uri.fsPath);
}

async function discardChanges(target: unknown): Promise<void> {
  const repo = await resolveRepo();
  if (!repo || !repo.config) {
    void vscode.window.showInformationMessage(t("Tome Graph: open a TOME working copy first."));
    return;
  }
  const options = cliOptions(repo.root);
  let status: tome.StatusReport;
  try {
    status = await tome.getStatus(options);
  } catch (error) {
    void vscode.window.showErrorMessage(t("Tome: {0}", messageOf(error)));
    return;
  }
  const targets: tome.StatusChange[] = [];
  for (const uri of targetUris(target)) {
    const relative = relativeInside(repo.root, uri.fsPath);
    if (relative === undefined) {
      continue;
    }
    const change = findChange(status.changes, relative);
    if (change) {
      targets.push(change);
    }
  }
  if (targets.length === 0) {
    return;
  }
  const message =
    targets.length === 1
      ? t("Discard changes to \"{0}\"?", targets[0].path)
      : t("Discard changes to {0} files?", targets.length);
  await confirmAndDiscard(options, status.branch, targets, message);
}

async function discardAll(): Promise<void> {
  const repo = await resolveRepo();
  if (!repo || !repo.config) {
    void vscode.window.showInformationMessage(t("Tome Graph: open a TOME working copy first."));
    return;
  }
  const options = cliOptions(repo.root);
  let status: tome.StatusReport;
  try {
    status = await tome.getStatus(options);
  } catch (error) {
    void vscode.window.showErrorMessage(t("Tome: {0}", messageOf(error)));
    return;
  }
  if (status.changes.length === 0) {
    return;
  }
  await confirmAndDiscard(
    options,
    status.branch,
    status.changes,
    t("Discard all {0} changes in the working tree?", status.changes.length),
  );
}

async function confirmAndDiscard(
  options: tome.TomeOptions,
  branch: string,
  targets: tome.StatusChange[],
  message: string,
): Promise<void> {
  const discardLabel = t("Discard");
  const confirmed = await vscode.window.showWarningMessage(message, { modal: true }, discardLabel);
  if (confirmed !== discardLabel) {
    return;
  }

  const failures: string[] = [];
  await vscode.window.withProgress(
    {
      location: vscode.ProgressLocation.Notification,
      title: "tome discard",
      cancellable: false,
    },
    async () => {
      for (const change of targets) {
        try {
          if (change.kind === "added") {
            await vscode.workspace.fs.delete(
              vscode.Uri.joinPath(vscode.Uri.file(options.cwd), change.path),
            );
            continue;
          }
          await tome.restore(options, branch, change.path, true);
        } catch (error) {
          failures.push(t("Failed to discard {0}: {1}", change.path, messageOf(error)));
        }
      }
    },
  );

  await refresh(false);
  if (failures.length > 0) {
    output.appendLine(`[discard] ${failures.join("\n")}`);
    void vscode.window.showErrorMessage(t("Tome: {0}", failures.join("\n")));
  }
}

/** SCM context menu commands receive the selected resource states or URIs. */
function targetUris(target: unknown): vscode.Uri[] {
  const items = Array.isArray(target) ? target : [target];
  const uris: vscode.Uri[] = [];
  for (const item of items) {
    const uri = targetUri(item);
    if (uri) {
      uris.push(uri);
    }
  }
  return uris;
}

function firstTargetUri(target: unknown): vscode.Uri | undefined {
  const uris = targetUris(target);
  return uris.length > 0 ? uris[0] : undefined;
}

function targetUri(value: unknown): vscode.Uri | undefined {
  if (value instanceof vscode.Uri) {
    return value;
  }
  if (value && typeof value === "object") {
    const candidate = (value as { resourceUri?: unknown }).resourceUri;
    if (candidate instanceof vscode.Uri) {
      return candidate;
    }
  }
  return undefined;
}

function findChange(
  changes: tome.StatusChange[],
  relativePath: string,
): tome.StatusChange | undefined {
  const key = process.platform === "win32" ? relativePath.toLowerCase() : relativePath;
  for (const change of changes) {
    const candidate = process.platform === "win32" ? change.path.toLowerCase() : change.path;
    if (candidate === key) {
      return change;
    }
  }
  return undefined;
}

/** The path relative to root with forward slashes, or undefined when outside. */
function relativeInside(root: string, target: string): string | undefined {
  const relative = path.relative(root, target);
  if (relative === "" || relative.startsWith("..") || path.isAbsolute(relative)) {
    return undefined;
  }
  return relative.split(path.sep).join("/");
}

async function loadCommitDetails(hash: string, parent?: string): Promise<CommitDetails> {
  const repo = await resolveRepo();
  if (!repo || !repo.config) {
    throw new Error(t("No TOME working copy is open."));
  }
  const options = cliOptions(repo.root);

  if (parent) {
    const entries = await tome.getDiff(options, parent, hash);
    const files: CommitFileChange[] = entries.map((entry) => ({
      path: entry.path,
      kind: entry.kind,
      oldSize: entry.old_size,
      newSize: entry.new_size,
    }));
    return {
      hash,
      parent,
      files: files.slice(0, FILE_LIMIT),
      total: files.length,
      truncated: files.length > FILE_LIMIT,
      source: "diff",
    };
  }

  const entries = await tome.getSnapshot(options, hash);
  const files: CommitFileChange[] = entries.slice(0, FILE_LIMIT).map((entry) => ({
    path: entry.path,
    kind: "added",
    newSize: entry.size,
  }));
  return {
    hash,
    files,
    total: entries.length,
    truncated: entries.length > FILE_LIMIT,
    source: "snapshot",
  };
}

function clamp(value: number, min: number, max: number): number {
  return Math.min(Math.max(value, min), max);
}

function messageOf(error: unknown): string {
  if (error instanceof Error) {
    return error.message;
  }
  return String(error);
}
