import * as crypto from "crypto";
import * as vscode from "vscode";
import { GraphState } from "./model";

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
  openFile(relativePath: string): Promise<void>;
  loadDetails(hash: string, parent?: string): Promise<CommitDetails>;
}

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
      case "openFile":
        if (typeof data.path === "string" && data.path !== "") {
          await safeRun(() => handlers.openFile(data.path as string));
        }
        return;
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
    void vscode.window.showErrorMessage(`Tome Graph: ${messageOf(error)}`);
  }
}

function messageOf(error: unknown): string {
  if (error instanceof Error) {
    return error.message;
  }
  return String(error);
}

function renderHtml(webview: vscode.Webview, mediaRoot: vscode.Uri): string {
  const nonce = crypto.randomBytes(16).toString("base64");
  const styleUri = webview.asWebviewUri(vscode.Uri.joinPath(mediaRoot, "graph.css"));
  const scriptUri = webview.asWebviewUri(vscode.Uri.joinPath(mediaRoot, "graph.js"));
  return `<!DOCTYPE html>
<html lang="en">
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
    </div>
    <div class="actions">
      <button id="filter-chip" class="chip hidden" title="Clear the branch filter"></button>
      <button id="refresh-button" class="button" title="Refresh repository state">Refresh</button>
      <button id="fetch-button" class="button hidden" title="Download remote branch metadata">Fetch</button>
    </div>
  </header>
  <div id="banner" class="banner hidden">
    <span id="banner-text"></span>
    <button id="banner-action" class="button hidden">Retry</button>
  </div>
  <div id="loading" class="loading hidden"><span class="spinner"></span><span>Loading repository state…</span></div>
  <main id="layout">
    <section class="history-pane">
      <div class="pane-header">
        <span class="pane-title">History</span>
        <span id="commit-count" class="muted"></span>
        <span id="truncation" class="muted"></span>
      </div>
      <div id="commit-list" class="commit-list" tabindex="0"></div>
    </section>
    <aside class="side-pane">
      <section class="side-section">
        <h3>Commit</h3>
        <div id="details-body" class="details-body">
          <p class="muted">Select a commit to see its details.</p>
        </div>
      </section>
      <section class="side-section">
        <h3>Working tree <span id="changes-count" class="count-pill hidden"></span></h3>
        <div id="changes-body"></div>
      </section>
      <section class="side-section">
        <h3>Branches</h3>
        <div id="branches-body"></div>
      </section>
      <section class="side-section">
        <h3>Remote</h3>
        <div id="remote-body"></div>
      </section>
    </aside>
  </main>
</div>
<script nonce="${nonce}" src="${scriptUri}"></script>
</body>
</html>`;
}
