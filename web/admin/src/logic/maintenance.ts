// What the page Maintenance gets from gonn.

import type { Entry } from "./journal";

/** The reply of gonn search status, as far as the page shows it. */
export interface HeaderFile {
  readonly enabled: boolean;
  readonly state: string;
  /** Why it is paused or failed, or why there is no whole file yet. */
  readonly reason: string;
  readonly complete: boolean;
  readonly rows: number;
  readonly size_bytes: number;
  readonly oldest_arrived: string | null;
  readonly newest_arrived: string | null;
  /** It is null if gonn does not know. */
  readonly behind_articles: number | null;
  readonly damaged_blocks: number;
  readonly missing_segments: number;
  readonly unreadable_articles: number;
  /** The new file that is made beside the one in use. */
  readonly rebuild: { readonly started: string; readonly rows: number; readonly behind_articles: number } | null;
}

/** The answer of GET /maintenance. */
export interface Maintenance {
  readonly search: HeaderFile;
  /** The latest entry of the journal, by action. */
  readonly last: Readonly<Record<string, Entry | undefined>>;
  readonly last_error?: { readonly code: string; readonly text: string };
}

/** While a file is made, the page follows it. */
export const refreshOf = (data: Maintenance | undefined) => (data?.search.rebuild || data?.search.state === "rebuilding" ? 2_000 : 10_000);

/** The state of the header file in words. */
export function stateText({ state, complete, reason }: HeaderFile): string {
  const words: Readonly<Record<string, string>> = {
    off: "There is none, since search is off",
    rebuilding: "It is being made. Until it is complete, readers in the browser can search one group at a time",
    following: "In order",
    paused: complete ? "It waits for space on the disk. Searches work, but miss the newest articles" : "It waits for space on the disk, and is not complete",
    failed: "It cannot be read or written. gonn tries again every minute",
  };
  return `${words[state] ?? state}.${reason ? ` The reason: ${reason}` : ""}`;
}
