// What gonn says about something, asked while somebody types it.

import { errorText, unreachable } from "./api";
import type { App } from "./app";

export interface Trying<Answer> {
  /** The last answer. It stays until there is a newer one. */
  readonly answer: Answer | undefined;
  /** Whether the answer is for what is in the field now. */
  readonly current: boolean;
  /** Why there is none, in words. */
  readonly problem: string;
}

/** The pause in typing, in milliseconds, after which the app asks. */
export const typingPause = 350;

export class Trial<Question, Answer> {
  state: Trying<Answer> = { answer: undefined, current: false, problem: "" };
  private readonly listeners = new Set<() => void>();
  private leave: (() => void) | undefined;
  private timer: ReturnType<typeof setTimeout> | undefined;
  private request: AbortController | undefined;
  private wanted: Question | undefined;
  private missed = false;

  /** `put` puts the question to gonn, by default as the body of a POST. */
  constructor(private readonly app: App, private readonly path: string,
    private readonly put = (path: string, question: Question, signal: AbortSignal): Promise<Answer> => app.ask<Answer>(path, question, signal)) {}

  subscribe(listener: () => void): () => void {
    this.listeners.add(listener);
    return () => void this.listeners.delete(listener);
  }

  private set(change: Partial<Trying<Answer>>): void {
    this.state = { ...this.state, ...change };
    for (const listener of [...this.listeners]) {
      listener();
    }
  }

  start(): void {
    this.leave = this.app.subscribe(() => {
      if (this.missed && this.app.state.lost === undefined) {
        void this.send();
      }
    });
  }

  stop(): void {
    this.leave?.();
    clearTimeout(this.timer);
    this.request?.abort();
  }

  /** The fields have this now. The first one is asked at once, and the others after a pause. */
  ask(question: Question): void {
    if (JSON.stringify(question) === JSON.stringify(this.wanted)) {
      return;
    }
    const first = this.wanted === undefined;
    this.wanted = question;
    this.missed = false;
    clearTimeout(this.timer);
    this.request?.abort(); // No older answer comes after this.
    this.set({ current: false, problem: "" });
    if (first) {
      void this.send();
    } else {
      this.timer = setTimeout(() => void this.send(), typingPause);
    }
  }

  private async send(): Promise<void> {
    this.missed = false;
    const request = this.request = new AbortController();
    try {
      const answer = await this.put(this.path, this.wanted!, request.signal);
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
