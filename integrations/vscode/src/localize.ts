import { l10n } from "vscode";

/**
 * Translates an extension-host message through the l10n bundle in `l10n/`.
 * The English source message is the bundle lookup key.
 */
export function t(message: string, ...args: Array<string | number>): string {
  return l10n.t(message, ...args);
}
