import { execFile } from "child_process";

import { t } from "./localize";

/** Options shared by every tome CLI invocation. */
export interface TomeOptions {
  binary: string;
  cwd: string;
  timeoutMs?: number;
}

/** A failed tome invocation with the CLI's stderr preserved for diagnostics. */
export class TomeError extends Error {
  constructor(
    message: string,
    readonly details: string,
  ) {
    super(message);
    this.name = "TomeError";
  }
}

export interface StatusChange {
  path: string;
  kind: string;
}

export interface StatusUpstream {
  branch: string;
  ahead: number;
  behind: number;
}

export interface StatusReport {
  branch: string;
  changes: StatusChange[];
  upstream?: StatusUpstream;
}

export interface BranchRecord {
  name: string;
  commit: string;
  updated_at?: string;
  current: boolean;
}

export interface LogAuthor {
  name: string;
  email?: string;
}

export interface LogCommit {
  hash: string;
  author: LogAuthor;
  date: string;
  message: string;
  unpushed: boolean;
}

export interface RemoteBranchRecord {
  name: string;
  commit: string;
  rev: number;
}

export interface DiffEntry {
  path: string;
  kind: string;
  old_size?: number;
  new_size?: number;
}

export interface SnapshotEntry {
  path: string;
  size: number;
}

interface ExecResult {
  stdout: string;
  stderr: string;
}

function exec(binary: string, args: string[], cwd: string, timeoutMs: number): Promise<ExecResult> {
  return new Promise((resolve, reject) => {
    execFile(
      binary,
      args,
      {
        cwd,
        encoding: "utf8",
        maxBuffer: 256 * 1024 * 1024,
        windowsHide: true,
        timeout: timeoutMs,
      },
      (error, stdout, stderr) => {
        if (!error) {
          resolve({ stdout, stderr });
          return;
        }
        const failure = error as NodeJS.ErrnoException & {
          stdout?: string;
          stderr?: string;
          code?: number | string;
          killed?: boolean;
        };
        const output = (failure.stderr || "").trim();
        if (failure.code === "ENOENT") {
          reject(
            new TomeError(
              t(
                "The tome CLI \"{0}\" was not found. Install it or set \"tomeGraph.binaryPath\".",
                binary,
              ),
              output,
            ),
          );
          return;
        }
        if (failure.killed) {
          reject(
            new TomeError(
              t("tome {0} timed out after {1} ms.", args.join(" "), timeoutMs),
              output,
            ),
          );
          return;
        }
        const detail = output || failure.message;
        reject(new TomeError(t("tome {0} failed: {1}", args.join(" "), detail), detail));
      },
    );
  });
}

async function runText(options: TomeOptions, args: string[], timeoutMs = 120_000): Promise<string> {
  const result = await exec(options.binary, args, options.cwd, options.timeoutMs ?? timeoutMs);
  return result.stdout;
}

async function runJSON<T>(options: TomeOptions, args: string[], timeoutMs = 120_000): Promise<T> {
  const text = await runText(options, args, timeoutMs);
  try {
    return JSON.parse(text) as T;
  } catch {
    throw new TomeError(
      t("tome {0} did not return valid JSON.", args.join(" ")),
      text.slice(0, 500),
    );
  }
}

export function getStatus(options: TomeOptions): Promise<StatusReport> {
  return runJSON<StatusReport>(options, ["status", "--json"]);
}

export function getBranches(options: TomeOptions): Promise<BranchRecord[]> {
  return runJSON<BranchRecord[]>(options, ["branch", "--json"]);
}

export function getLog(options: TomeOptions, ref: string, limit: number): Promise<LogCommit[]> {
  return runJSON<LogCommit[]>(options, ["log", ref, "--json", "-n", String(limit)]);
}

export function getRemoteBranches(options: TomeOptions): Promise<RemoteBranchRecord[]> {
  return runJSON<RemoteBranchRecord[]>(options, ["remote", "branches", "--json"], 45_000);
}

export function getDiff(options: TomeOptions, left: string, right: string): Promise<DiffEntry[]> {
  return runJSON<DiffEntry[]>(options, ["diff", left, right, "--json"]);
}

export function getSnapshot(options: TomeOptions, ref: string): Promise<SnapshotEntry[]> {
  return runJSON<SnapshotEntry[]>(options, ["ls", ref, "--json"]);
}

export function fetchRemote(options: TomeOptions): Promise<string> {
  return runText(options, ["fetch"], 600_000);
}

export function pushRemote(options: TomeOptions): Promise<string> {
  return runText(options, ["push"], 600_000);
}

export function pullRemote(options: TomeOptions): Promise<string> {
  return runText(options, ["pull"], 600_000);
}

export function commit(
  options: TomeOptions,
  message: string,
  selectionFile?: string,
): Promise<string> {
  const args = ["commit", "-m", message];
  if (selectionFile) {
    args.push("--selection-file", selectionFile);
  }
  return runText(options, args, 600_000);
}

export function createBranch(options: TomeOptions, name: string, commitHash?: string): Promise<string> {
  const args = ["branch", name];
  if (commitHash) {
    args.push(commitHash);
  }
  return runText(options, args);
}

export function renameBranch(options: TomeOptions, oldName: string, newName: string): Promise<string> {
  return runText(options, ["branch", "--move", oldName, newName]);
}

export function deleteBranch(options: TomeOptions, name: string, force: boolean): Promise<string> {
  const args = ["branch", "--delete", name];
  if (force) {
    args.push("--force");
  }
  return runText(options, args);
}

export function switchBranch(options: TomeOptions, name: string): Promise<string> {
  return runText(options, ["switch", name], 600_000);
}

export function restore(
  options: TomeOptions,
  ref: string,
  filePath: string,
  force: boolean,
): Promise<string> {
  const args = ["restore", `${ref}:${filePath}`];
  if (force) {
    args.push("--force");
  }
  return runText(options, args, 600_000);
}
