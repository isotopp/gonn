// The texts of the site that are edited as a whole.

/** The state of GET /moderators and GET /motd. */
export interface SiteText {
  /** Whether there is one. An empty text is one too. */
  readonly set: boolean;
  readonly text: string;
  /** Whether somebody changed the file by hand and gonn has not read that. */
  readonly unloaded: boolean;
}

/** Where a line begins, counted from 1. */
export function startOfLine(text: string, line: number): number {
  return text.split("\n").slice(0, line - 1).reduce((sum, each) => sum + each.length + 1, 0);
}

/** What the web newsreader shows of a message of the day (web/readers/src/logic/app.ts), or "" if it shows none. */
export const shownToReaders = (text: string) => text.trim();
