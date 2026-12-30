// What a group pattern gives, asked while somebody types it.

import { errorText, unreachable } from "./api";
import type { App } from "./app";

/** The answer of POST /patterns/try. `groups` has the first of the `count` groups. */
export interface PatternAnswer {
  readonly valid: boolean;
  readonly problem?: string;
  readonly count: number;
  readonly groups: readonly string[];
}

export interface Trying {
  /** The last answer. It stays until there is a newer one. */
  readonly answer: PatternAnswer | undefined;
  /** Whether the answer is for what is in the field now. */
  readonly current: boolean;
  /** Why there is none, in words. */
  readonly problem: string;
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

/** The pause in typing, in milliseconds, after which the app asks. */
export const typingPause = 350;

export class PatternTrial {
  state: Trying = { answer: undefined, current: false, problem: "" };
  private readonly listeners = new Set<() => void>();
  private leave: (() => void) | undefined;
  private timer: ReturnType<typeof setTimeout> | undefined;
  private request: AbortController | undefined;
  /** The patterns, and those that a group must match too. */
  private wanted: { readonly patterns: string; readonly also?: string } | undefined;
  private missed = false;

  constructor(private readonly app: App) {}

  subscribe(listener: () => void): () => void {
    this.listeners.add(listener);
    return () => void this.listeners.delete(listener);
  }

  private set(change: Partial<Trying>): void {
    this.state = { ...this.state, ...change };
    for (const listener of [...this.listeners]) {
      listener();
    }
  }

  start(): void {
    this.leave = this.app.subscribe(() => {
      if (this.missed && this.app.state.lost === undefined) {
        void this.ask();
      }
    });
  }

  stop(): void {
    this.leave?.();
    clearTimeout(this.timer);
    this.request?.abort();
  }

  /** The field has this now. The first one is asked at once, and the others after a pause. */
  look(patterns: string, also?: string): void {
    if (patterns === this.wanted?.patterns && also === this.wanted.also) {
      return;
    }
    const first = this.wanted === undefined;
    this.wanted = { patterns, ...(also === undefined ? {} : { also }) };
    this.missed = false;
    clearTimeout(this.timer);
    this.request?.abort(); // No older answer comes after this.
    this.set({ current: false, problem: "" });
    if (first) {
      void this.ask();
    } else {
      this.timer = setTimeout(() => void this.ask(), typingPause);
    }
  }

  private async ask(): Promise<void> {
    this.missed = false;
    const request = this.request = new AbortController();
    try {
      const answer = await this.app.ask<PatternAnswer>("/patterns/try", this.wanted, request.signal);
      if (!request.signal.aborted) {
        this.set({ answer, current: true, problem: "" });
      }
    } catch (error) {
      if (!request.signal.aborted) {
        // The frame says that gonn is away.
        this.missed = unreachable(error);
        this.set({ answer: undefined, problem: this.missed ? "" : errorText(error) });
      }
    }
  }
}
