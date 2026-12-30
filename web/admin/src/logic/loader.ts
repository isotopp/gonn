import { unreachable, type Query } from "./api";
import type { App } from "./app";

export interface Loaded<T> {
  /** The last answer. It stays while the next one is on its way, and if that fails. */
  readonly data: T | undefined;
  /** Why the last request failed. It is undefined while gonn does not answer at all, which the frame shows. */
  readonly error: unknown;
  readonly loading: boolean;
}

export interface LoadOptions<T = unknown> {
  readonly query?: Query;
  /** Asks again after so many milliseconds, while the browser shows the page and gonn answers. A function takes the last answer, and ends the asking with undefined. */
  readonly every?: number | ((data: T | undefined) => number | undefined);
  /** Nobody asked for this, so not even the first request uses the session. */
  readonly byItself?: boolean;
  /** How long gonn may take, in milliseconds. For a page that must soon say that nothing comes any more. */
  readonly timeout?: number;
}

/** What a Loader needs of the app. */
export type Source = Pick<App, "state" | "subscribe" | "get">;

/** The time between the end of a request and the next one, at least. */
const rest = 1_000;

/** Keeps the answer of a GET fresh. In a view, use useLoaded. */
export class Loader<T> {
  state: Loaded<T>;
  private readonly listeners = new Set<() => void>();
  private leave: (() => void) | undefined;
  private request: AbortController | undefined;
  private timer: ReturnType<typeof setTimeout> | undefined;
  /** Whether it is time to ask. */
  private due = false;
  /** Whether gonn did not answer the last request. */
  private missed = false;

  constructor(private readonly app: Source, private readonly path: string, private readonly options: LoadOptions<T> = {}, before?: T) {
    this.state = { data: before, error: undefined, loading: true };
  }

  subscribe(listener: () => void): () => void {
    this.listeners.add(listener);
    return () => void this.listeners.delete(listener);
  }

  private set(change: Partial<Loaded<T>>): void {
    this.state = { ...this.state, ...change };
    for (const listener of [...this.listeners]) {
      listener();
    }
  }

  start(): void {
    this.leave = this.app.subscribe(() => this.follow());
    void this.load(false);
  }

  stop(): void {
    this.leave?.();
    this.leave = undefined;
    clearTimeout(this.timer);
    this.request?.abort();
  }

  /** Asks now, such as after a change. */
  reload(): Promise<void> {
    return this.load(false);
  }

  private follow(): void {
    const { visible, lost, phase } = this.app.state;
    if ((this.due || this.missed) && visible && lost === undefined && phase === "in") {
      void this.load(true);
    }
  }

  private async load(refresh: boolean): Promise<void> {
    clearTimeout(this.timer);
    this.due = false;
    this.missed = false;
    this.request?.abort();
    const request = this.request = new AbortController();
    const { query, byItself, timeout } = this.options;
    const began = Date.now();
    if (!this.state.loading) {
      this.set({ loading: true });
    }
    let missed = false;
    try {
      const data = await this.app.get<T>(this.path, { ...(query ? { query } : {}), refresh: refresh || byItself === true, timeout, signal: request.signal });
      if (request.signal.aborted) {
        return;
      }
      this.set({ data, error: undefined, loading: false });
    } catch (error) {
      if (request.signal.aborted) {
        return;
      }
      missed = unreachable(error);
      this.set({ error: missed ? undefined : error, loading: missed && this.state.data === undefined });
    }
    this.missed = missed && this.app.state.lost !== undefined;
    const every = typeof this.options.every === "function" ? this.options.every(this.state.data) : this.options.every;
    if (every !== undefined || missed) {
      this.timer = setTimeout(() => {
        this.due = true;
        this.follow();
      }, Math.max((every ?? 5 * rest) - (Date.now() - began), rest));
    }
  }
}
