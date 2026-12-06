import { promises as fs } from "fs";
import * as path from "path";

/** The subset of .tome/config.toml the extension displays. */
export interface TomeConfig {
  mode: string;
  branch: string;
  remoteType: string;
  remotePath: string;
  remoteEndpoint: string;
  remoteRepo: string;
  authorName: string;
  authorEmail: string;
}

/**
 * Reads .tome/config.toml and returns the display fields. Returns undefined
 * when the file is missing, which means the folder is not a TOME working copy.
 */
export async function readTomeConfig(root: string): Promise<TomeConfig | undefined> {
  const file = path.join(root, ".tome", "config.toml");
  let text: string;
  try {
    text = await fs.readFile(file, "utf8");
  } catch {
    return undefined;
  }

  const values = parseTomlSubset(text);
  return {
    mode: values["mode"] ?? "",
    branch: values["branch"] ?? "",
    remoteType: values["remote.type"] ?? "",
    remotePath: values["remote.path"] ?? "",
    remoteEndpoint: values["remote.endpoint"] ?? "",
    remoteRepo: values["remote.repo"] ?? "",
    authorName: values["author.name"] ?? "",
    authorEmail: values["author.email"] ?? "",
  };
}

/**
 * Parses the small TOML subset tome writes: table headers and
 * `key = "string"` or bare scalar pairs. Unknown syntax is skipped instead of
 * failing so a newer config does not break the graph.
 */
function parseTomlSubset(text: string): Record<string, string> {
  const values: Record<string, string> = {};
  let section = "";
  for (const line of text.split(/\r?\n/)) {
    const trimmed = line.trim();
    if (trimmed === "" || trimmed.startsWith("#")) {
      continue;
    }
    const header = /^\[([^\]]+)\]$/.exec(trimmed);
    if (header) {
      section = header[1].trim();
      continue;
    }
    const pair = /^([A-Za-z0-9_.-]+)\s*=\s*(.*)$/.exec(trimmed);
    if (!pair) {
      continue;
    }
    const key = section === "" ? pair[1] : `${section}.${pair[1]}`;
    values[key] = parseTomlValue(pair[2]);
  }
  return values;
}

function parseTomlValue(raw: string): string {
  const value = raw.trim();
  if (value.startsWith('"')) {
    return parseBasicString(value);
  }
  if (value.startsWith("'")) {
    const end = value.indexOf("'", 1);
    return end === -1 ? value.slice(1) : value.slice(1, end);
  }
  const comment = value.indexOf("#");
  return (comment === -1 ? value : value.slice(0, comment)).trim();
}

function parseBasicString(value: string): string {
  let out = "";
  let index = 1;
  while (index < value.length) {
    const char = value[index];
    if (char === "\\") {
      const next = value[index + 1];
      switch (next) {
        case "n":
          out += "\n";
          break;
        case "t":
          out += "\t";
          break;
        case '"':
          out += '"';
          break;
        case "\\":
          out += "\\";
          break;
        default:
          out += next ?? "";
          break;
      }
      index += 2;
      continue;
    }
    if (char === '"') {
      break;
    }
    out += char;
    index += 1;
  }
  return out;
}
