import * as fs from "fs";
import * as path from "path";
import * as vscode from "vscode";

const SELECTION_DIR = ".tome";
const SELECTION_FILE = "selection.json";
const SELECTION_VERSION = 1;
const LOCK_TIMEOUT_MS = 2000;
const LOCK_STALE_MS = 5000;
const LOCK_RETRY_MS = 25;

interface SelectionPayload {
  version?: number;
  selected?: string[];
}

/**
 * The commit list: the set of working tree paths the next commit records.
 * Unselected changes stay in the local changes group.
 *
 * The list lives in `.tome/selection.json` so several editor windows, other
 * tools and the CLI all see the same selection. It only stores paths; content
 * changes after selection are committed as they are at commit time.
 *
 * Every mutation is read-modify-write against the file on disk while holding
 * `.tome/selection.json.lock`. Because each operation only adds or removes the
 * paths it is about, two windows working on stale in-memory sets cannot
 * resurrect paths the other window just removed.
 */
export class SelectionStore implements vscode.Disposable {
  private root: string | undefined;
  private selected = new Set<string>();
  private exists = false;
  /** Guards against an in-flight reload applying older data over newer state. */
  private revision = 0;
  private readonly emitter = new vscode.EventEmitter<void>();
  private readonly watcher: vscode.FileSystemWatcher;

  /** Fires when the commit list changes here or in another window. */
  readonly onDidChange = this.emitter.event;

  constructor() {
    this.watcher = vscode.workspace.createFileSystemWatcher("**/.tome/selection.json");
    this.watcher.onDidChange(() => void this.reload());
    this.watcher.onDidCreate(() => void this.reload());
    this.watcher.onDidDelete(() => void this.reload());
  }

  /** Points the store at a working copy and loads its selection file. */
  async open(root: string): Promise<void> {
    if (this.root === root) {
      return;
    }
    this.root = root;
    await this.reload();
  }

  /** Reloads the list from disk, e.g. before a commit another window started. */
  async sync(): Promise<void> {
    await this.reload();
  }

  /** Absolute path of the selection file, or undefined before a repository opens. */
  filePath(): string | undefined {
    if (!this.root) {
      return undefined;
    }
    return path.join(this.root, SELECTION_DIR, SELECTION_FILE);
  }

  /** The selected paths in canonical (forward slash) form, sorted. */
  paths(): string[] {
    return [...this.selected].sort();
  }

  isSelected(relativePath: string): boolean {
    return this.selected.has(relativePath);
  }

  /** Adds paths to the list, keeping whatever other windows added. */
  async add(paths: Iterable<string>): Promise<void> {
    const incoming = [...new Set(paths)];
    if (incoming.length === 0) {
      return;
    }
    await this.mutate((current) => {
      for (const relativePath of incoming) {
        current.add(relativePath);
      }
      return current;
    });
  }

  /** Removes paths from the list, keeping whatever other windows added. */
  async remove(paths: Iterable<string>): Promise<void> {
    const removed = [...new Set(paths)];
    if (removed.length === 0) {
      return;
    }
    await this.mutate((current) => {
      for (const relativePath of removed) {
        current.delete(relativePath);
      }
      return current;
    });
  }

  /** Empties the list from the current on-disk state. */
  async clear(): Promise<void> {
    await this.mutate((current) => {
      current.clear();
      return current;
    });
  }

  /**
   * Drops selected paths that no longer have a change, so paths committed or
   * reverted elsewhere disappear from the commit list. Keeps the rest, which
   * is what makes a change to an already selected file stay selected.
   *
   * Only removals are applied, so this cannot bring back a path another window
   * already pruned.
   */
  async reconcile(changes: ReadonlyArray<{ path: string }>): Promise<void> {
    const valid = new Set(changes.map((change) => change.path));
    const drop = new Set<string>();
    for (const relativePath of this.selected) {
      if (!valid.has(relativePath)) {
        drop.add(relativePath);
      }
    }
    if (drop.size === 0 && this.exists) {
      return;
    }
    await this.mutate((current) => {
      for (const relativePath of drop) {
        current.delete(relativePath);
      }
      return current;
    });
  }

  /**
   * Applies a patch to the freshest on-disk state under a lock, then updates
   * the in-memory copy. Writing the patch instead of the whole set keeps
   * concurrent windows from overwriting each other's additions.
   */
  private async mutate(patch: (current: Set<string>) => Set<string>): Promise<void> {
    const file = this.filePath();
    if (!file) {
      return;
    }
    let result = this.selected;
    let written = false;
    await withFileLock(file, async () => {
      const current = await readSelection(file);
      const next = patch(new Set(current.selected));
      result = next;
      if (!current.exists || !samePaths(current.selected, next)) {
        await writeSelection(file, next);
        written = true;
      }
    });
    this.revision++;
    const previous = this.selected;
    this.selected = result;
    this.exists = true;
    if (written || !samePaths(previous, result)) {
      this.emitter.fire();
    }
  }

  private async reload(): Promise<void> {
    const file = this.filePath();
    if (!file) {
      return;
    }
    const revision = ++this.revision;
    const current = await readSelection(file);
    if (revision !== this.revision) {
      // A local mutation finished while this read was in flight.
      return;
    }
    this.selected = new Set(current.selected);
    this.exists = current.exists;
    this.emitter.fire();
  }

  dispose(): void {
    this.watcher.dispose();
    this.emitter.dispose();
  }
}

async function readSelection(
  file: string,
): Promise<{ exists: boolean; selected: string[] }> {
  let text: string;
  try {
    text = await fs.promises.readFile(file, "utf8");
  } catch {
    return { exists: false, selected: [] };
  }
  try {
    // Windows editors may save the file with a UTF-8 BOM.
    const payload = JSON.parse(text.replace(/^\uFEFF/, "")) as SelectionPayload;
    const list = Array.isArray(payload.selected) ? payload.selected : [];
    return {
      exists: true,
      selected: list.filter((item): item is string => typeof item === "string"),
    };
  } catch {
    return { exists: true, selected: [] };
  }
}

async function writeSelection(file: string, selected: Set<string>): Promise<void> {
  const payload: SelectionPayload = {
    version: SELECTION_VERSION,
    selected: [...selected].sort(),
  };
  const temporary = `${file}.tmp`;
  try {
    await fs.promises.writeFile(temporary, `${JSON.stringify(payload, null, 2)}\n`, "utf8");
    await fs.promises.rename(temporary, file);
  } catch (error) {
    await fs.promises.rm(temporary, { force: true }).catch(() => undefined);
    throw error;
  }
}

async function withFileLock<T>(file: string, action: () => Promise<T>): Promise<T> {
  const lock = `${file}.lock`;
  await fs.promises.mkdir(path.dirname(file), { recursive: true });
  const deadline = Date.now() + LOCK_TIMEOUT_MS;
  for (;;) {
    let handle: Awaited<ReturnType<typeof fs.promises.open>>;
    try {
      handle = await fs.promises.open(lock, "wx");
    } catch (error) {
      if ((error as NodeJS.ErrnoException).code !== "EEXIST") {
        throw error;
      }
      // A crashed window may leave the lock behind; reclaim it once stale.
      try {
        const stat = await fs.promises.stat(lock);
        if (Date.now() - stat.mtimeMs > LOCK_STALE_MS) {
          await fs.promises.rm(lock, { force: true });
          continue;
        }
      } catch {
        continue;
      }
      if (Date.now() >= deadline) {
        throw new Error("the commit list is locked by another window");
      }
      await delay(LOCK_RETRY_MS);
      continue;
    }
    try {
      return await action();
    } finally {
      await handle.close();
      await fs.promises.rm(lock, { force: true });
    }
  }
}

function samePaths(a: ReadonlySet<string> | readonly string[], b: ReadonlySet<string>): boolean {
  const left = new Set(a);
  if (left.size !== b.size) {
    return false;
  }
  for (const relativePath of b) {
    if (!left.has(relativePath)) {
      return false;
    }
  }
  return true;
}

function delay(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}
