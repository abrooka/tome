import * as vscode from "vscode";

import { t } from "./localize";
import { GraphState } from "./model";

/**
 * Registers Tome in the Source Control view: working tree changes as
 * resources, a commit message input box and the matching toolbar commands.
 */
export class TomeScmProvider implements vscode.Disposable {
  private sourceControl: vscode.SourceControl | undefined;
  private changes: vscode.SourceControlResourceGroup | undefined;
  private root: string | undefined;
  private message = "";

  update(state: GraphState | undefined, root: string | undefined): void {
    if (root === undefined) {
      this.disposeSourceControl();
      this.root = undefined;
      return;
    }
    if (!this.sourceControl || this.root !== root) {
      this.createSourceControl(root);
    }

    const sourceControl = this.sourceControl;
    const changes = this.changes;
    if (!sourceControl || !changes) {
      return;
    }

    sourceControl.inputBox.enabled = state !== undefined;
    sourceControl.statusBarCommands = this.statusBarCommands(state);
    if (!state) {
      changes.resourceStates = [];
      sourceControl.count = 0;
      return;
    }

    sourceControl.inputBox.placeholder = t(
      "Message (\u2713 above or Ctrl+Enter to commit) \u2014 {0}",
      state.branch,
    );
    sourceControl.count = state.changes.length;
    changes.resourceStates = state.changes.map((change) => ({
      resourceUri: vscode.Uri.joinPath(vscode.Uri.file(root), change.path),
      command: {
        command: "tomeGraph.openChange",
        title: t("Open File"),
        arguments: [change.path],
      },
      decorations: decorationsFor(change.kind),
      contextValue: "tomeChange",
    }));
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
    sourceControl.inputBox.placeholder = t("Message (\u2713 above or Ctrl+Enter to commit)");
    sourceControl.inputBox.value = this.message;
    sourceControl.inputBox.visible = true;
    sourceControl.acceptInputCommand = { command: "tomeGraph.commit", title: t("Commit") };

    const changes = sourceControl.createResourceGroup("changes", t("Changes"));
    changes.hideWhenEmpty = true;

    this.sourceControl = sourceControl;
    this.changes = changes;
  }

  private disposeSourceControl(): void {
    if (!this.sourceControl) {
      return;
    }
    this.message = this.sourceControl.inputBox.value;
    this.sourceControl.dispose();
    this.sourceControl = undefined;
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
