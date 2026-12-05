import * as path from "path";
import * as vscode from "vscode";

import { readTomeConfig, TomeConfig } from "./configFile";
import { CommitDetails, CommitFileChange, GraphAction, GraphPanel } from "./graphPanel";
import { buildState, GraphState, RepoSummary } from "./model";
import { TomeScmProvider } from "./scmProvider";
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
let lastState: GraphState | undefined;
let refreshing = false;
let refreshQueued = false;
let refreshTimer: NodeJS.Timeout | undefined;

export function activate(context: vscode.ExtensionContext): void {
  extensionUri = context.extensionUri;
  output = vscode.window.createOutputChannel("Tome Graph");
  context.subscriptions.push(output);

  statusBar = vscode.window.createStatusBarItem(vscode.StatusBarAlignment.Left, 100);
  statusBar.command = "tomeGraph.show";
  context.subscriptions.push(statusBar);
  updateStatusBar(undefined);

  scm = new TomeScmProvider();
  context.subscriptions.push(scm);

  context.subscriptions.push(
    vscode.commands.registerCommand("tomeGraph.show", () => {
      void showGraph();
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
    vscode.commands.registerCommand("tomeGraph.openChange", (relativePath: unknown) => {
      if (typeof relativePath === "string" && relativePath !== "") {
        void openFile(relativePath);
      }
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
      lastState = undefined;
      updateStatusBar(undefined);
      scm?.update(undefined, undefined);
      await vscode.commands.executeCommand("setContext", "tomeGraph.serverMode", false);
      await vscode.commands.executeCommand("setContext", "tomeGraph.hasChanges", false);
      GraphPanel.current?.setError(
        "No TOME repository found in this workspace. Open a working copy or set \"tomeGraph.repositoryPath\".",
      );
      return;
    }
    if (!repo.config) {
      throw new Error(`${repo.root} does not contain .tome/config.toml, so it is not a TOME working copy.`);
    }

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
          warnings.push(`History for ${branch.name} is unavailable: ${messageOf(error)}`);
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
        remoteError = `Remote state is unavailable: ${messageOf(error)}`;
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
    GraphPanel.current?.resetDetails();
    GraphPanel.current?.setState(state);
    updateStatusBar(state);
    scm?.update(state, repo.root);
    await vscode.commands.executeCommand("setContext", "tomeGraph.serverMode", serverMode);
    await vscode.commands.executeCommand("setContext", "tomeGraph.hasChanges", state.changes.length > 0);
  } catch (error) {
    const message = messageOf(error);
    lastState = undefined;
    updateStatusBar(undefined);
    scm?.update(undefined, undefined);
    await vscode.commands.executeCommand("setContext", "tomeGraph.hasChanges", false);
    output.appendLine(`[refresh] ${message}`);
    GraphPanel.current?.setError(message);
    if (showErrors) {
      void vscode.window.showErrorMessage(`Tome Graph: ${message}`);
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
  statusBar.command = "tomeGraph.show";
  if (!state) {
    statusBar.text = "$(git-branch) Tome Graph";
    statusBar.tooltip = "Open the Tome graph";
    statusBar.show();
    return;
  }

  const parts: string[] = [`$(git-branch) Tome: ${state.branch}`];
  if (state.upstream) {
    if (state.upstream.ahead > 0) {
      parts.push(`$(arrow-up) ${state.upstream.ahead}`);
    }
    if (state.upstream.behind > 0) {
      parts.push(`$(arrow-down) ${state.upstream.behind}`);
    }
  }
  if (state.changes.length > 0) {
    parts.push(`$(edit) ${state.changes.length}`);
  }
  statusBar.text = parts.join("  ");

  const tooltip = new vscode.MarkdownString();
  tooltip.appendMarkdown(`**${state.repo.name}** · ${state.repo.mode} mode\n\n`);
  tooltip.appendMarkdown(`Branch: \`${state.branch}\`\n\n`);
  tooltip.appendMarkdown(`Remote: ${state.repo.remoteLabel}\n\n`);
  if (state.upstream) {
    tooltip.appendMarkdown(
      `Upstream \`${state.upstream.branch}\`: ${state.upstream.ahead} ahead, ${state.upstream.behind} behind\n\n`,
    );
  }
  if (state.warnings.length > 0) {
    tooltip.appendMarkdown(`${state.warnings.length} warning(s)\n\n`);
  }
  tooltip.appendMarkdown("Click to open the Tome graph.");
  statusBar.tooltip = tooltip;
  statusBar.show();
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
    void vscode.window.showInformationMessage("Tome Graph: open a TOME working copy first.");
    return;
  }
  const options = cliOptions(repo.root);

  try {
    switch (action.type) {
      case "copyHash":
        await vscode.env.clipboard.writeText(action.hash);
        return;
      case "createBranch": {
        const name = await vscode.window.showInputBox({
          title: "Create Branch",
          prompt: `New branch at ${action.hash.slice(0, 7)}`,
          placeHolder: "branch name",
          validateInput: (value) => (value.trim() === "" ? "Enter a branch name." : undefined),
        });
        if (!name) {
          return;
        }
        const branchName = name.trim();
        await runCli(`tome branch ${branchName}`, () =>
          tome.createBranch(options, branchName, action.hash),
        );
        void vscode.window.showInformationMessage(`Tome: created branch ${branchName}.`);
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
          title: "Rename Branch",
          value: action.name,
          validateInput: (value) => (value.trim() === "" ? "Enter a branch name." : undefined),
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
        const confirmed = await vscode.window.showWarningMessage(
          `Delete branch "${action.name}"?`,
          { modal: true },
          "Delete",
        );
        if (confirmed !== "Delete") {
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
          const forced = await vscode.window.showWarningMessage(
            `Branch "${action.name}" has commits no other branch reaches. Delete it anyway?`,
            { modal: true },
            "Force Delete",
          );
          if (forced !== "Force Delete") {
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
    void vscode.window.showErrorMessage(`Tome: ${message}`);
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
    void vscode.window.showInformationMessage("Tome Graph: open a TOME working copy first.");
    return;
  }
  const message = (scm?.inputBoxValue() ?? "").trim();
  if (message === "") {
    void vscode.window.showWarningMessage(
      "Tome Graph: enter a commit message in the Source Control input box first.",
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
        const text = await tome.commit(cliOptions(repo.root), message);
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
    void vscode.window.showErrorMessage(`Tome commit failed: ${text}`);
  }
}

async function fetchRemote(): Promise<void> {
  const repo = await resolveRepo();
  if (!repo || !repo.config) {
    void vscode.window.showInformationMessage("Tome Graph: open a TOME working copy first.");
    return;
  }
  if (repo.config.mode !== "server") {
    void vscode.window.showInformationMessage(
      "Tome Graph: fetch applies to server-mode repositories. Local mode reads the remote folder directly.",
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
    void vscode.window.showErrorMessage(`Tome fetch failed: ${message}`);
  }
}

async function pushRemote(): Promise<void> {
  const repo = await resolveRepo();
  if (!repo || !repo.config) {
    void vscode.window.showInformationMessage("Tome Graph: open a TOME working copy first.");
    return;
  }
  if (repo.config.mode !== "server") {
    void vscode.window.showInformationMessage(
      "Tome Graph: push applies to server-mode repositories. Local mode keeps the remote folder up to date.",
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
    void vscode.window.showErrorMessage(`Tome push failed: ${message}`);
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
    void vscode.window.showWarningMessage(`Tome Graph: "${relativePath}" is not in the working tree.`);
    return;
  }
  await vscode.commands.executeCommand("vscode.open", uri);
}

async function loadCommitDetails(hash: string, parent?: string): Promise<CommitDetails> {
  const repo = await resolveRepo();
  if (!repo || !repo.config) {
    throw new Error("No TOME working copy is open.");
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
