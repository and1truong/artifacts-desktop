// What is said of requests of the command line (internal/app/inbox.go).

import type { Result } from "../mygo.ts";

const APPLIED = "applied";

/** One line for the requests a scan of the inbox carried out or refused. */
export function inboxMessage(results: readonly Result[]): string {
  const applied = results.filter((result) => result.status === APPLIED);
  const refused = results.filter((result) => result.status !== APPLIED);
  const [only] = results;
  if (results.length === 1 && only) {
    if (only.status !== APPLIED) return `Command line request refused: ${only.error ?? "unknown error"}`;
    return (only.artifactVersion ?? 1) > 1
      ? `Updated ${only.artifactId} to version ${only.artifactVersion}`
      : `Added ${only.artifactId}`;
  }
  const parts: string[] = [];
  if (applied.length > 0) parts.push(`${applied.length} applied`);
  if (refused.length > 0) parts.push(`${refused.length} refused`);
  return `Command line requests: ${parts.join(", ")}`;
}
