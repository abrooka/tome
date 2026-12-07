import * as vscode from "vscode";

import { t } from "./localize";
import { GraphState } from "./model";

/** The commit list lookup the Source Control view splits changes by. */
export interface SelectionLookup {
  isSelected(relativePath: string): boolean;
}

/**
 * Registers Tome in the Source Control view: working tree changes split into a
 * commit list and the local changes left out of the next commit, a commit
 * message input box and the matching toolbar commands.
 */
export class TomeScmProvider implements vscode.Disposable {
  private sourceControl: vscode.SourceControl | undefined;
  private commitGroup: vscode.SourceControlResourceGroup | undefined;
  private changes: vscode.SourceControlResourceGroup | undefined;
  private root: string | undefined;
  private message = "";

  update(
    state: GraphState | undefined,
    root: string | undefined,
    selection?: SelectionLookup,
  ): void {
    if (root === undefined) {
      this.disposeSourceControl();
      this.root = undefined;
      return;
    }
    if (!this.sourceControl || this.root !== root) {
      this.createSourceControl(root);
    }

    const sourceControl = this.sourceControl;
    const commitGroup = this.commitGroup;
    const changes = this.changes;
    if (!sourceControl || !commitGroup || !changes) {
      return;
    }

    sourceControl.inputBox.enabled = state !== undefined;
    sourceControl.statusBarCommands = this.statusBarCommands(state);
    if (!state) {
      commitGroup.resourceStates = [];
      changes.resourceStates = [];
      sourceControl.count = 0;
      return;
    }

    sourceControl.inputBox.placeholder = t(
      "Message (\u2713 above or Ctrl+Enter to commit the commit list) \u2014 {0}",
      state.branch,
    );
    sourceControl.count = state.changes.length;

    const commitStates: vscode.SourceControlResourceState[] = [];
    const changeStates: vscode.SourceControlResourceState[] = [];
    for (const change of state.changes) {
      const resource = this.resourceState(root, change);
      if (selection?.isSelected(change.path)) {
        commitStates.push(resource);
      } else {
        changeStates.push(resource);
      }
    }
    commitGroup.resourceStates = commitStates;
    changes.resourceStates = changeStates;
  }

  /** The current text of the Source Control commit message box. */
  inputBoxValue(): string {
    return this.sourceControl?.inputBox.value ?? "";
  }

  /** Clears the commit message box after a successful commit. */
  clearInput(): void {
    this.message = "";
    if (this.sourceControl) {
      this.sourceControl.inputBox.value = "";
    }
  }

  dispose(): void {
    this.disposeSourceControl();
  }

  private createSourceControl(root: string): void {
    this.disposeSourceControl();
    this.root = root;

    const sourceControl = vscode.scm.createSourceControl("tome", "Tome", vscode.Uri.file(root));
    sourceControl.inputBox.placeholder = t(
      "Message (\u2713 above or Ctrl+Enter to commit the commit list)",
    );
    sourceControl.inputBox.value = this.message;
    sourceControl.inputBox.visible = true;
    sourceControl.acceptInputCommand = { command: "tomeGraph.commit", title: t("Commit") };

    const commitGroup = sourceControl.createResourceGroup("tomeCommit", t("Commit List"));
    commitGroup.hideWhenEmpty = true;
    const changes = sourceControl.createResourceGroup("tomeChanges", t("Local Changes"));
    changes.hideWhenEmpty = true;

    this.sourceControl = sourceControl;
    this.commitGroup = commitGroup;
    this.changes = changes;
  }

  private resourceState(
    root: string,
    change: GraphState["changes"][number],
  ): vscode.SourceControlResourceState {
    return {
      resourceUri: vscode.Uri.joinPath(vscode.Uri.file(root), change.path),
      command: {
        command: "tomeGraph.openChange",
        title: t("Open File"),
        arguments: [change.path],
      },
      decorations: decorationsFor(change.kind),
      // Deleted paths have nothing to open, so menus can hide Open File.
      contextValue: change.kind === "deleted" ? "tomeChangeDeleted" : "tomeChange",
    };
  }

  private disposeSourceControl(): void {
    if (!this.sourceControl) {
      return;
    }
    this.message = this.sourceControl.inputBox.value;
    this.sourceControl.dispose();
    this.sourceControl = undefined;
    this.commitGroup = undefined;
    this.changes = undefined;
  }

  /**
   * Exactly two entries: the SCM status bar renders entries chained on the
   * first one as segments of one connected container. With a single chained
   * entry the order is stable, so the branch and the "..." menu stay merged.
   */
  private statusBarCommands(state: GraphState | undefined): vscode.Command[] {
    if (!state) {
      return [];
    }
    return [
      {
        command: "tomeGraph.show",
        title: branchStatusText(state),
        tooltip: branchStatusTooltip(state),
      },
      {
        command: "tomeGraph.moreActions",
        title: "$(ellipsis)",
        tooltip: t("More Actions"),
      },
    ];
  }
}

function branchStatusText(state: GraphState): string {
  const parts: string[] = [`$(git-branch) ${state.branch}`];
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
  return parts.join("  ");
}

function branchStatusTooltip(state: GraphState): string {
  const lines = [
    `${state.repo.name} · ${t("{0} mode", state.repo.mode)}`,
    t("Branch: `{0}`", state.branch),
    t("Remote: {0}", state.repo.remoteLabel),
  ];
  if (state.upstream) {
    lines.push(
      t(
        "Upstream `{0}`: {1} ahead, {2} behind",
        state.upstream.branch,
        state.upstream.ahead,
        state.upstream.behind,
      ),
    );
  }
  if (state.warnings.length > 0) {
    lines.push(t("{0} warning(s)", state.warnings.length));
  }
  lines.push(t("Click to open the Tome graph."));
  // Status bar tooltips on commands are plain text, so drop the backticks.
  return lines.join("\n\n").replace(/`/g, "");
}

function decorationsFor(kind: string): vscode.SourceControlResourceDecorations {
  const deleted = kind === "deleted";
  return {
    tooltip: t("Tome: {0}", kindLabel(kind)),
    strikeThrough: deleted,
    faded: deleted,
    iconPath: new vscode.ThemeIcon(iconFor(kind), new vscode.ThemeColor(colorFor(kind))),
  };
}

function kindLabel(kind: string): string {
  switch (kind) {
    case "added":
      return t("added");
    case "modified":
      return t("modified");
    case "deleted":
      return t("deleted");
    default:
      return kind;
  }
}

function iconFor(kind: string): string {
  switch (kind) {
    case "added":
      return "diff-added";
    case "modified":
      return "diff-modified";
    case "deleted":
      return "diff-removed";
    default:
      return "diff";
  }
}

function colorFor(kind: string): string {
  switch (kind) {
    case "added":
      return "gitDecoration.addedResourceForeground";
    case "modified":
      return "gitDecoration.modifiedResourceForeground";
    case "deleted":
      return "gitDecoration.deletedResourceForeground";
    default:
      return "gitDecoration.untrackedResourceForeground";
  }
}

/**
 * Mirrors working-tree changes into Explorer decorations: the "A"/"M"/"D"
 * badges and colors Git shows next to file names. The SCM view already lists
 * the same changes; this provider only decorates the existing file tree.
 */
export class TomeDecorationProvider implements vscode.FileDecorationProvider, vscode.Disposable {
  private readonly emitter = new vscode.EventEmitter<vscode.Uri | vscode.Uri[] | undefined>();
  private readonly registration: vscode.Disposable;
  private decorations = new Map<string, vscode.FileDecoration>();

  readonly onDidChangeFileDecorations = this.emitter.event;

  constructor() {
    this.registration = vscode.window.registerFileDecorationProvider(this);
  }

  update(state: GraphState | undefined, root: string | undefined): void {
    this.decorations.clear();
    if (state && root) {
      const base = vscode.Uri.file(root);
      for (const change of state.changes) {
        this.decorations.set(uriKey(vscode.Uri.joinPath(base, change.path)), {
          badge: badgeFor(change.kind),
          tooltip: t("Tome: {0}", kindLabel(change.kind)),
          color: new vscode.ThemeColor(colorFor(change.kind)),
          propagate: true,
        });
      }
    }
    this.emitter.fire(undefined);
  }

  provideFileDecoration(uri: vscode.Uri): vscode.FileDecoration | undefined {
    if (uri.scheme !== "file") {
      return undefined;
    }
    return this.decorations.get(uriKey(uri));
  }

  dispose(): void {
    this.registration.dispose();
    this.emitter.dispose();
  }
}

function badgeFor(kind: string): string {
  switch (kind) {
    case "added":
      return "A";
    case "modified":
      return "M";
    case "deleted":
      return "D";
    default:
      return "?";
  }
}

/** Explorer URIs may differ in case on Windows, so compare case-insensitively. */
function uriKey(uri: vscode.Uri): string {
  const key = uri.toString();
  return process.platform === "win32" ? key.toLowerCase() : key;
}
