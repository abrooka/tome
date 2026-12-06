import { t } from "./localize";
import {
  BranchRecord,
  LogCommit,
  RemoteBranchRecord,
  StatusChange,
  StatusUpstream,
} from "./tomeCli";

/** Repository facts shown in the graph header. */
export interface RepoSummary {
  root: string;
  name: string;
  mode: string;
  remoteType: string;
  remoteLabel: string;
  remotePath?: string;
  endpoint?: string;
  remoteRepo?: string;
}

export type RefKind = "local" | "remote";

export interface GraphRef {
  name: string;
  kind: RefKind;
  current: boolean;
}

export interface GraphCommit {
  hash: string;
  shortHash: string;
  authorName: string;
  authorEmail: string;
  date: string;
  message: string;
  subject: string;
  unpushed: boolean;
  parent?: string;
  refs: GraphRef[];
  branches: string[];
  /** A remote head that has not been fetched into this working copy. */
  ghost: boolean;
}

/** One column of the commit graph, owned by a local branch. */
export interface GraphLane {
  name: string;
  color: number;
  current: boolean;
  /** Row indexes of the branch's commits, newest first. */
  rows: number[];
}

export type BranchRelation = "synced" | "ahead" | "behind" | "diverged" | "unknown";

export interface BranchRow {
  name: string;
  commit: string;
  shortCommit: string;
  current: boolean;
  color: number;
  relation: BranchRelation;
  ahead?: number;
  behind?: number;
  updatedAt?: string;
}

export interface RemoteBranchRow {
  name: string;
  commit: string;
  shortCommit: string;
  localPresent: boolean;
  relation: BranchRelation;
  ahead?: number;
  behind?: number;
}

export interface GraphState {
  repo: RepoSummary;
  branch: string;
  upstream?: StatusUpstream;
  changes: StatusChange[];
  commits: GraphCommit[];
  lanes: GraphLane[];
  localBranches: BranchRow[];
  remoteBranches: RemoteBranchRow[];
  remoteAvailable: boolean;
  warnings: string[];
  truncatedBranches: string[];
  logLimit: number;
  generatedAt: string;
}

export interface BuildInput {
  repo: RepoSummary;
  status: StatusReportLike;
  branches: BranchRecord[];
  logs: Record<string, LogCommit[]>;
  remoteBranches?: RemoteBranchRecord[];
  remoteError?: string;
  logLimit: number;
}

/** The status payload without importing the CLI module at runtime. */
export interface StatusReportLike {
  branch: string;
  changes: StatusChange[];
  upstream?: StatusUpstream;
}

interface CommitInfo {
  raw: LogCommit;
  refs: GraphRef[];
  branches: string[];
}

export function buildState(input: BuildInput): GraphState {
  const warnings: string[] = [];
  if (input.remoteError) {
    warnings.push(input.remoteError);
  }

  const branchOrder = [...input.branches].sort((left, right) => {
    if (left.current !== right.current) {
      return left.current ? -1 : 1;
    }
    return left.name.localeCompare(right.name);
  });

  const infos = new Map<string, CommitInfo>();
  const parents = new Map<string, string>();
  const discovered: string[] = [];

  for (const branch of branchOrder) {
    const log = input.logs[branch.name] ?? [];
    for (let index = 0; index < log.length; index += 1) {
      const entry = log[index];
      let info = infos.get(entry.hash);
      if (!info) {
        info = { raw: entry, refs: [], branches: [] };
        infos.set(entry.hash, info);
        discovered.push(entry.hash);
      }
      if (!info.branches.includes(branch.name)) {
        info.branches.push(branch.name);
      }
      if (!parents.has(entry.hash) && index + 1 < log.length) {
        parents.set(entry.hash, log[index + 1].hash);
      }
    }
  }

  for (const branch of input.branches) {
    const info = infos.get(branch.commit);
    if (info) {
      info.refs.push({ name: branch.name, kind: "local", current: branch.current });
    }
  }

  const sorted = discovered.slice().sort((left, right) => {
    const leftDate = Date.parse(infos.get(left)?.raw.date ?? "");
    const rightDate = Date.parse(infos.get(right)?.raw.date ?? "");
    return toTime(rightDate) - toTime(leftDate);
  });

  const remoteBranches = input.remoteBranches ?? [];
  const ghosts = new Map<string, GraphCommit>();
  for (const remote of remoteBranches) {
    if (infos.has(remote.commit)) {
      continue;
    }
    let ghost = ghosts.get(remote.commit);
    if (!ghost) {
      ghost = {
        hash: remote.commit,
        shortHash: shortHash(remote.commit),
        authorName: "",
        authorEmail: "",
        date: "",
        message: t("This remote head has not been fetched into the working copy."),
        subject: t("Remote head not fetched locally"),
        unpushed: false,
        refs: [],
        branches: [],
        ghost: true,
      };
      ghosts.set(remote.commit, ghost);
    }
    ghost.refs.push({ name: remote.name, kind: "remote", current: false });
  }

  const commits: GraphCommit[] = [...ghosts.values()];
  const rowIndex = new Map<string, number>();
  for (const hash of sorted) {
    const info = infos.get(hash);
    if (!info) {
      continue;
    }
    rowIndex.set(hash, commits.length);
    commits.push({
      hash,
      shortHash: shortHash(hash),
      authorName: info.raw.author.name,
      authorEmail: info.raw.author.email ?? "",
      date: info.raw.date,
      message: info.raw.message,
      subject: firstLine(info.raw.message),
      unpushed: info.raw.unpushed,
      parent: parents.get(hash),
      refs: info.refs,
      branches: info.branches,
      ghost: false,
    });
  }

  for (const remote of remoteBranches) {
    const row = rowIndex.get(remote.commit);
    if (row !== undefined) {
      commits[row].refs.push({ name: remote.name, kind: "remote", current: false });
    }
  }

  const lanes: GraphLane[] = branchOrder.map((branch, color) => ({
    name: branch.name,
    color,
    current: branch.current,
    rows: (input.logs[branch.name] ?? [])
      .map((commit) => rowIndex.get(commit.hash))
      .filter((row): row is number => row !== undefined),
  }));

  const chainPositions = new Map<string, Map<string, number>>();
  for (const branch of input.branches) {
    const positions = new Map<string, number>();
    (input.logs[branch.name] ?? []).forEach((commit, index) => {
      if (!positions.has(commit.hash)) {
        positions.set(commit.hash, index);
      }
    });
    chainPositions.set(branch.name, positions);
  }

  const remoteByName = new Map(remoteBranches.map((branch) => [branch.name, branch]));
  const localByName = new Map(input.branches.map((branch) => [branch.name, branch]));

  const localBranches: BranchRow[] = branchOrder.map((branch, color) => {
    const remote = remoteByName.get(branch.name);
    let relation: BranchRelation = "unknown";
    let ahead: number | undefined;
    let behind: number | undefined;

    if (remote) {
      if (remote.commit === branch.commit) {
        relation = "synced";
        ahead = 0;
        behind = 0;
      } else {
        const position = chainPositions.get(branch.name)?.get(remote.commit);
        if (position !== undefined && position > 0) {
          relation = "ahead";
          ahead = position;
          behind = 0;
        } else {
          relation = "behind";
        }
      }
    } else if (branch.name === input.status.branch && input.status.upstream) {
      ahead = input.status.upstream.ahead;
      behind = input.status.upstream.behind;
      if (ahead === 0 && behind === 0) {
        relation = "synced";
      } else if (behind === 0) {
        relation = "ahead";
      } else if (ahead === 0) {
        relation = "behind";
      } else {
        relation = "diverged";
      }
    }

    return {
      name: branch.name,
      commit: branch.commit,
      shortCommit: shortHash(branch.commit),
      current: branch.current,
      color,
      relation,
      ahead,
      behind,
      updatedAt: branch.updated_at,
    };
  });

  const remoteRows: RemoteBranchRow[] = remoteBranches.map((remote) => {
    const local = localByName.get(remote.name);
    if (!local) {
      return {
        name: remote.name,
        commit: remote.commit,
        shortCommit: shortHash(remote.commit),
        localPresent: false,
        relation: "unknown",
      };
    }
    if (local.commit === remote.commit) {
      return {
        name: remote.name,
        commit: remote.commit,
        shortCommit: shortHash(remote.commit),
        localPresent: true,
        relation: "synced",
        ahead: 0,
        behind: 0,
      };
    }
    const position = chainPositions.get(local.name)?.get(remote.commit);
    if (position !== undefined && position > 0) {
      return {
        name: remote.name,
        commit: remote.commit,
        shortCommit: shortHash(remote.commit),
        localPresent: true,
        relation: "ahead",
        ahead: position,
        behind: 0,
      };
    }
    return {
      name: remote.name,
      commit: remote.commit,
      shortCommit: shortHash(remote.commit),
      localPresent: true,
      relation: "behind",
    };
  });

  const truncatedBranches = branchOrder
    .filter((branch) => input.logLimit > 0 && (input.logs[branch.name]?.length ?? 0) >= input.logLimit)
    .map((branch) => branch.name);

  return {
    repo: input.repo,
    branch: input.status.branch,
    upstream: input.status.upstream,
    changes: input.status.changes,
    commits,
    lanes,
    localBranches,
    remoteBranches: remoteRows,
    remoteAvailable: input.remoteBranches !== undefined,
    warnings,
    truncatedBranches,
    logLimit: input.logLimit,
    generatedAt: new Date().toISOString(),
  };
}

function shortHash(hash: string): string {
  return hash.length > 7 ? hash.slice(0, 7) : hash;
}

function firstLine(message: string): string {
  const line = message.split("\n")[0].trim();
  return line === "" ? t("(no commit message)") : line;
}

function toTime(value: number): number {
  return Number.isNaN(value) ? 0 : value;
}
