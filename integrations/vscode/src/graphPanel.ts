import * as crypto from "crypto";
import * as vscode from "vscode";
import { t } from "./localize";
import { GraphState } from "./model";
import { webviewMessages } from "./webviewStrings";

/** One file entry in the commit detail panel. */
export interface CommitFileChange {
  path: string;
  kind: string;
  oldSize?: number;
  newSize?: number;
}

export interface CommitDetails {
  hash: string;
  parent?: string;
  files: CommitFileChange[];
  total: number;
  truncated: boolean;
  source: "diff" | "snapshot";
}

export interface GraphPanelHandlers {
  refresh(): Promise<void>;
  fetch(): Promise<void>;
  push(): Promise<void>;
  pull(): Promise<void>;
  openFile(relativePath: string): Promise<void>;
  loadDetails(hash: string, parent?: string): Promise<CommitDetails>;
  runAction(action: GraphAction): Promise<void>;
}

/** Productivity actions the webview can request from the extension. */
export type GraphAction =
  | { type: "createBranch"; hash: string }
  | { type: "switchBranch"; name: string }
  | { type: "copyHash"; hash: string }
  | { type: "copyMessage"; message: string }
  | { type: "restoreFile"; hash: string }
  | { type: "renameBranch"; name: string }
  | { type: "deleteBranch"; name: string };

/** The single webview that renders local and remote repository state. */
export class GraphPanel {
  static current: GraphPanel | undefined;

  static create(extensionUri: vscode.Uri, handlers: GraphPanelHandlers): GraphPanel {
    const mediaRoot = vscode.Uri.joinPath(extensionUri, "media");
    const panel = vscode.window.createWebviewPanel(
      "tomeGraph",
      "Tome Graph",
      vscode.ViewColumn.Active,
      {
        enableScripts: true,
        retainContextWhenHidden: true,
        localResourceRoots: [mediaRoot],
      },
    );
    panel.iconPath = {
      light: vscode.Uri.joinPath(mediaRoot, "logo-mono-tight-black.svg"),
      dark: vscode.Uri.joinPath(mediaRoot, "logo-mono-tight-white.svg"),
    };
    const instance = new GraphPanel(panel, mediaRoot, handlers);
    GraphPanel.current = instance;
    return instance;
  }

  private state: GraphState | undefined;
  private busy = false;
  private error: string | undefined;
  private readonly details = new Map<string, CommitDetails>();
  private readonly disposables: vscode.Disposable[] = [];

  private constructor(
    private readonly panel: vscode.WebviewPanel,
    mediaRoot: vscode.Uri,
    handlers: GraphPanelHandlers,
  ) {
    this.panel.webview.html = renderHtml(this.panel.webview, mediaRoot);
    this.panel.onDidDispose(
      () => {
        if (GraphPanel.current === this) {
          GraphPanel.current = undefined;
        }
        for (const disposable of this.disposables) {
          disposable.dispose();
        }
        this.disposables.length = 0;
      },
      undefined,
      this.disposables,
    );
    this.panel.webview.onDidReceiveMessage(
      (message: unknown) => {
        void this.onMessage(message, handlers);
      },
      undefined,
      this.disposables,
    );
  }

  reveal(): void {
    this.panel.reveal(undefined, false);
  }

  setState(state: GraphState): void {
    this.state = state;
    this.error = undefined;
    this.post({ type: "state", state });
  }

  setBusy(busy: boolean): void {
    this.busy = busy;
    this.post({ type: "busy", busy });
  }

  setError(message: string): void {
    this.state = undefined;
    this.error = message;
    this.post({ type: "error", message });
  }

  resetDetails(): void {
    this.details.clear();
  }

  private post(message: unknown): void {
    void this.panel.webview.postMessage(message);
  }

  private async onMessage(message: unknown, handlers: GraphPanelHandlers): Promise<void> {
    const data = (message ?? {}) as Record<string, unknown>;
    switch (data.type) {
      case "ready":
        if (this.state) {
          this.post({ type: "state", state: this.state });
        }
        if (this.busy) {
          this.post({ type: "busy", busy: true });
        }
        if (this.error) {
          this.post({ type: "error", message: this.error });
        }
        return;
      case "refresh":
        await safeRun(() => handlers.refresh());
        return;
      case "fetch":
        await safeRun(() => handlers.fetch());
        return;
      case "push":
        await safeRun(() => handlers.push());
        return;
      case "pull":
        await safeRun(() => handlers.pull());
        return;
      case "openFile":
        if (typeof data.path === "string" && data.path !== "") {
          await safeRun(() => handlers.openFile(data.path as string));
        }
        return;
      case "action": {
        const action = parseAction(data.action);
        if (action) {
          await safeRun(() => handlers.runAction(action));
        }
        return;
      }
      case "selectCommit": {
        const hash = typeof data.hash === "string" ? data.hash : "";
        if (hash === "") {
          return;
        }
        const parent = typeof data.parent === "string" && data.parent !== "" ? data.parent : undefined;
        const cached = this.details.get(hash);
        if (cached) {
          this.post({ type: "details", details: cached });
          return;
        }
        this.post({ type: "detailsLoading", hash });
        try {
          const details = await handlers.loadDetails(hash, parent);
          this.details.set(hash, details);
          this.post({ type: "details", details });
        } catch (error) {
          this.post({ type: "detailsError", hash, message: messageOf(error) });
        }
        return;
      }
      default:
        return;
    }
  }
}

async function safeRun(action: () => Promise<void>): Promise<void> {
  try {
    await action();
  } catch (error) {
    void vscode.window.showErrorMessage(t("Tome Graph: {0}", messageOf(error)));
  }
}

function messageOf(error: unknown): string {
  if (error instanceof Error) {
    return error.message;
  }
  return String(error);
}

function parseAction(value: unknown): GraphAction | undefined {
  const data = (value ?? {}) as Record<string, unknown>;
  switch (data.type) {
    case "createBranch":
      return typeof data.hash === "string" && data.hash !== ""
        ? { type: "createBranch", hash: data.hash }
        : undefined;
    case "switchBranch":
      return typeof data.name === "string" && data.name !== ""
        ? { type: "switchBranch", name: data.name }
        : undefined;
    case "copyHash":
      return typeof data.hash === "string" && data.hash !== ""
        ? { type: "copyHash", hash: data.hash }
        : undefined;
    case "copyMessage":
      return typeof data.message === "string" && data.message !== ""
        ? { type: "copyMessage", message: data.message }
        : undefined;
    case "restoreFile":
      return typeof data.hash === "string" && data.hash !== ""
        ? { type: "restoreFile", hash: data.hash }
        : undefined;
    case "renameBranch":
      return typeof data.name === "string" && data.name !== ""
        ? { type: "renameBranch", name: data.name }
        : undefined;
    case "deleteBranch":
      return typeof data.name === "string" && data.name !== ""
        ? { type: "deleteBranch", name: data.name }
        : undefined;
    default:
      return undefined;
  }
}

function renderHtml(webview: vscode.Webview, mediaRoot: vscode.Uri): string {
  const nonce = crypto.randomBytes(16).toString("base64");
  const styleUri = webview.asWebviewUri(vscode.Uri.joinPath(mediaRoot, "graph.css"));
  const scriptUri = webview.asWebviewUri(vscode.Uri.joinPath(mediaRoot, "graph.js"));
  const messages = webviewMessages();
  const label = (key: string): string => escapeHtml(messages[key] ?? key);
  const messageScript = JSON.stringify(messages).replace(/</g, "\\u003c");
  const language = escapeHtml(vscode.env.language || "en");
  return `<!DOCTYPE html>
<html lang="${language}">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src ${webview.cspSource} data:; style-src ${webview.cspSource} 'unsafe-inline'; script-src 'nonce-${nonce}';">
<link rel="stylesheet" href="${styleUri}">
<title>Tome Graph</title>
</head>
<body>
<div id="app">
  <header id="topbar">
    <div class="repo-block">
      <div class="repo-line">
        <span id="repo-name" class="repo-name">Tome</span>
        <span id="mode-badge" class="badge"></span>
      </div>
      <div id="remote-label" class="repo-sub"></div>
    </div>
    <div class="branch-block">
      <span id="branch-chip" class="branch-chip"></span>
      <span id="upstream-chip" class="upstream-chip"></span>
      <span id="warnings-chip" class="chip warning hidden"></span>
      <span id="stamp" class="stamp"></span>
      <span id="loading" class="loading hidden"><span class="spinner"></span><span>${label("Loading repository state…")}</span></span>
    </div>
    <div class="actions">
      <button id="filter-chip" class="chip hidden" title="${label("Clear the branch filter")}"></button>
      <button id="refresh-button" class="button" title="${label("Refresh repository state")}">
        <svg width="14" height="14" viewBox="0 0 16 16" fill="none" aria-hidden="true">
          <path d="M13 8a5 5 0 1 1-1.46-3.54" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"/>
          <path d="M13 2.5V5h-2.5" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"/>
        </svg>
        <span>${label("Refresh")}</span>
      </button>
      <button id="push-button" class="button hidden" title="${label("Upload local commits to the server")}">
        <svg width="14" height="14" viewBox="0 0 16 16" fill="none" aria-hidden="true">
          <path d="M4.6 12.5h6.9a2.4 2.4 0 0 0 .3-4.78A3.9 3.9 0 0 0 4.4 7.6 2.5 2.5 0 0 0 4.6 12.5Z" stroke="currentColor" stroke-width="1.3" stroke-linejoin="round"/>
          <path d="M8 12.6V8.4" stroke="currentColor" stroke-width="1.3" stroke-linecap="round"/>
          <path d="M6.6 9.8 8 8.4l1.4 1.4" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round"/>
        </svg>
        <span>${label("Push")}</span>
      </button>
      <button id="fetch-button" class="button hidden" title="${label("Download remote branch metadata")}">
        <svg width="14" height="14" viewBox="0 0 16 16" fill="none" aria-hidden="true">
          <path d="M4.6 12.5h6.9a2.4 2.4 0 0 0 .3-4.78A3.9 3.9 0 0 0 4.4 7.6 2.5 2.5 0 0 0 4.6 12.5Z" stroke="currentColor" stroke-width="1.3" stroke-linejoin="round"/>
          <path d="M8 8.3v4.2" stroke="currentColor" stroke-width="1.3" stroke-linecap="round"/>
          <path d="M6.6 11.2 8 12.6l1.4-1.4" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round"/>
        </svg>
        <span>${label("Fetch")}</span>
      </button>
    </div>
  </header>
  <div id="banner" class="banner hidden">
    <span id="banner-text"></span>
    <button id="banner-action" class="button hidden">${label("Retry")}</button>
  </div>
  <main id="layout">
    <section class="history-pane">
      <div class="pane-header">
        <span class="pane-title">${label("History")}</span>
        <span id="commit-count" class="muted"></span>
        <span id="truncation" class="muted"></span>
      </div>
      <div id="commit-list" class="commit-list" tabindex="0"></div>
    </section>
    <aside class="side-pane">
      <section class="side-section">
        <h3>${label("Commit")}</h3>
        <div id="details-body" class="details-body">
          <p class="muted">${label("Select a commit to see its details.")}</p>
        </div>
      </section>
      <section class="side-section">
        <h3>${label("Working tree")} <span id="changes-count" class="count-pill hidden"></span></h3>
        <div id="changes-body"></div>
      </section>
      <section class="side-section">
        <h3>${label("Branches")}</h3>
        <div id="branches-body"></div>
      </section>
      <section class="side-section">
        <h3>${label("Remote")}</h3>
        <div id="remote-body"></div>
      </section>
    </aside>
  </main>
</div>
<script nonce="${nonce}">window.__tomeL10n = ${messageScript};</script>
<script nonce="${nonce}" src="${scriptUri}"></script>
</body>
</html>`;
}

function escapeHtml(text: string): string {
  return text
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");
}
