// What a group pattern gives, asked while somebody types it.

import type { App } from "./app";
import { Trial } from "./trial";

export { typingPause } from "./trial";

/** The answer of POST /patterns/try. `groups` has the first of the `count` groups. */
export interface PatternAnswer {
  readonly valid: boolean;
  readonly problem?: string;
  readonly count: number;
  readonly groups: readonly string[];
}

/** What is wrong with patterns, or "" if nothing is. Without an answer it is "" too: gonn looks again when they are saved. */
export async function patternProblem(app: App, patterns: string): Promise<string> {
  try {
    const { valid, problem } = await app.ask<PatternAnswer>("/patterns/try", { patterns }, new AbortController().signal);
    return valid ? "" : problem ?? "";
  } catch {
    return "";
  }
}

interface Asked {
  readonly patterns: string;
  /** Those that a group must match too. */
  readonly also?: string;
}

export class PatternTrial extends Trial<Asked, PatternAnswer> {
  constructor(app: App) {
    super(app, "/patterns/try");
  }

  look(patterns: string, also?: string): void {
    this.ask({ patterns, ...(also === undefined ? {} : { also }) });
  }
}
