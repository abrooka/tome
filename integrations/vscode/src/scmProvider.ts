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
    sourceControl.statusBarCommands = this.statusBarCommands(undefined);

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

  private statusBarCommands(state: GraphState | undefined): vscode.Command[] {
    const commands: vscode.Command[] = [
      {
        command: "tomeGraph.show",
        title: `$(git-branch) ${t("Graph")}`,
        tooltip: t("Open the Tome graph"),
      },
      {
        command: "tomeGraph.refresh",
        title: `$(refresh) ${t("Refresh")}`,
        tooltip: t("Refresh repository state"),
      },
    ];
    if (state?.repo.mode === "server") {
      commands.push({
        command: "tomeGraph.push",
        title: `$(cloud-upload) ${t("Push")}`,
        tooltip: t("Push local commits to the server"),
      });
      commands.push({
        command: "tomeGraph.fetch",
        title: `$(cloud-download) ${t("Fetch")}`,
        tooltip: t("Fetch remote branch metadata"),
      });
    }
    return commands;
  }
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
