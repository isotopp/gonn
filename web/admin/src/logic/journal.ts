// The entries of the journal for the page: the latest ones, those that follow on demand,
// and those that arrived since. What is shown never moves by itself.

import type { Query } from "./api";
import type { App } from "./app";
import { Loader } from "./loader";
import type { Params } from "./place";

/** An entry of GET /journal. Strangers choose some of its names. */
export interface Entry {
  readonly id: number;
  /** One of `kinds`, but for "all". */
  readonly kind: string;
  readonly time: string;
  readonly by: string;
  /** Who ran the command, if `by` is "command" and it is known. Only the command said so. */
  readonly user?: string;
  readonly action: string;
  /** The first things that the change is about. about_count is the number of all. */
  readonly about: readonly string[];
  readonly about_count: number;
  readonly details: string;
  /** Why it failed. It is missing if it did not. */
  readonly error?: string;
  /** Somebody stopped it, or gonn was stopped, as `error` says. */
  readonly stopped?: boolean;
  /** What the change replaced, and with what, if gonn knows that. Of a password, only that it changed. */
  readonly old?: string;
  readonly new?: string;
  /** Where somebody logged in, and from where. The address of a reader goes after a time. */
  readonly service?: string;
  readonly address?: string;
  /** How many logins or sessions the entry stands for, and the time of the last one. */
  readonly count?: number;
  readonly until?: string;
}

const services: Readonly<Record<string, string>> = {
  "admin": "to the admin interface",
  "web-reader": "to the web newsreader",
  "reader": "to read over NNTP",
  "transit": "to feed over NNTP",
  "management": "to the peers' app or API",
};

/** What an entry about logins says beside its action. timeOf writes a time of the day. */
export function loginText({ action, service, address, count, until }: Entry, timeOf: (time: Date) => string): string {
  const parts: string[] = [];
  if (service !== undefined) {
    parts.push(services[service] ?? service);
  }
  if (address !== undefined) {
    parts.push(`from ${address}`);
  }
  if (count !== undefined) {
    const what = action === "session.end" ? "session" : "time";
    parts.push(`${count} ${what}${count === 1 ? "" : "s"}`);
  }
  if (until !== undefined) {
    parts.push(`the last at ${timeOf(new Date(until))}`);
  }
  return parts.join(", ");
}

/** Who did it, as the filter for that takes it. */
export const whoOf = ({ by, user }: Entry) => (user === undefined ? by : `${by} (${user})`);

/** How it ended. */
export const endOf = ({ error, stopped }: Entry) => (error === undefined ? "Done" : stopped ? "Stopped" : "Failed");

interface Answer {
  readonly entries: readonly Entry[];
}

/** The spans that the filter for the time offers, in hours. */
export const spans: Readonly<Record<string, number>> = { "1h": 1, "24h": 24, "7d": 7 * 24, "30d": 30 * 24 };

/** The kinds of entries that the filter offers. Without one, there are the changes by somebody and by gonn. */
export const kinds: Readonly<Record<string, string>> = {
  "change": "Changes by people",
  "own": "Changes by gonn itself",
  "login": "Logins",
  "failed-login": "Failed logins",
  "all": "Everything",
};

/** The filters, as the address has them. `from` and `to` are in UTC, and count only with the time "between". */
export const filterNames = ["kind", "by", "action", "about", "time", "from", "to"] as const;
export type Filter = Readonly<Partial<Record<(typeof filterNames)[number], string>>>;

export function filterOf(query: Params): Filter {
  return Object.fromEntries(filterNames.filter((name) => query[name]).map((name) => [name, query[name]!]));
}

/** gonn wants seconds, which the address leaves out. */
const exact = (time = "") => time.replace(/T(\d\d:\d\d)Z$/, "T$1:00Z");

export function queryOf({ kind, by, action, about, time = "", from, to }: Filter, now: number): Query {
  const hours = Object.hasOwn(spans, time) ? spans[time]! : 0;
  return {
    kind, by, action, about,
    ...(hours > 0 ? { since: new Date(now - hours * 3_600_000).toISOString() } : {}),
    ...(time === "between" ? { since: exact(from), until: exact(to) } : {}),
  };
}

export const pageSize = 50;
/** One more than a page has, which says whether something follows. */
const limit = pageSize + 1;

export interface JournalState {
  readonly entries: readonly Entry[];
  /** Whether the entries are still those of the filter before. */
  readonly stale: boolean;
  /** Whether there are older ones. */
  readonly more: boolean;
  /** How many entries arrived since. Above pageSize, nobody counted them. */
  readonly arrived: number;
  readonly error: unknown;
  readonly loadingOlder: boolean;
  /** Why the older ones could not be read. */
  readonly olderError: unknown;
}

export class Journal {
  state: JournalState;
  private readonly listeners = new Set<() => void>();
  private readonly query: Query;
  private readonly latest: Loader<Answer>;
  private seen: Answer | undefined;
  private fresh: readonly Entry[] = [];
  private leave: (() => void) | undefined;
  private older: AbortController | undefined;

  /** `before` are the entries of another filter, which stay until there are others. */
  constructor(private readonly app: App, filter: Filter, before: readonly Entry[] = []) {
    this.state = { entries: before, stale: true, more: false, arrived: 0, error: undefined, loadingOlder: false, olderError: undefined };
    // Once, so that all pages have the same beginning.
    this.query = { ...queryOf(filter, Date.now()), limit };
    this.latest = new Loader<Answer>(app, "/journal", { query: this.query, every: 10_000 });
  }

  subscribe(listener: () => void): () => void {
    this.listeners.add(listener);
    return () => void this.listeners.delete(listener);
  }

  private set(change: Partial<JournalState>): void {
    this.state = { ...this.state, ...change };
    for (const listener of [...this.listeners]) {
      listener();
    }
  }

  start(): void {
    this.leave = this.latest.subscribe(() => this.follow());
    this.latest.start();
  }

  stop(): void {
    this.leave?.();
    this.latest.stop();
    this.older?.abort();
  }

  reload(): Promise<void> {
    return this.latest.reload();
  }

  private follow(): void {
    const { data, error } = this.latest.state;
    if (error !== this.state.error) {
      // Entries of another filter say nothing about this one.
      this.set({ error, ...(error !== undefined && this.state.stale ? { entries: [] } : {}) });
    }
    if (!data || data === this.seen) {
      return;
    }
    this.seen = data;
    if (this.state.stale || this.state.entries.length === 0) {
      this.show(data.entries);
      return;
    }
    this.renew(data.entries);
    const newest = this.state.entries[0]!.id;
    this.fresh = data.entries.filter(({ id }) => id > newest);
    if (this.fresh.length !== this.state.arrived) {
      this.set({ arrived: this.fresh.length });
    }
  }

  /** Puts newer versions in the place of what is shown: an entry of failed logins goes on for an hour. */
  private renew(latest: readonly Entry[]): void {
    const now = new Map(latest.map((entry) => [entry.id, entry]));
    const entries = this.state.entries.map((entry) => {
      const newer = now.get(entry.id);
      return newer !== undefined && JSON.stringify(newer) !== JSON.stringify(entry) ? newer : entry;
    });
    if (entries.some((entry, at) => entry !== this.state.entries[at])) {
      this.set({ entries });
    }
  }

  /** Begins with these, the first answer to a query. */
  private show(entries: readonly Entry[]): void {
    this.older?.abort();
    this.fresh = [];
    this.set({ entries: entries.slice(0, pageSize), more: entries.length > pageSize, stale: false, arrived: 0, loadingOlder: false, olderError: undefined });
  }

  /** Puts the entries that arrived above the others. */
  showArrived(): void {
    if (this.fresh.length > pageSize) {
      this.show(this.fresh); // Some between these and the others are missing.
      return;
    }
    const entries = [...this.fresh, ...this.state.entries];
    this.fresh = [];
    this.set({ entries, arrived: 0 });
  }

  /** Adds the next page below. */
  async showOlder(): Promise<void> {
    const { entries, more, loadingOlder } = this.state;
    if (!more || loadingOlder) {
      return;
    }
    const { signal } = this.older = new AbortController();
    this.set({ loadingOlder: true, olderError: undefined });
    try {
      const { entries: next } = await this.app.get<Answer>("/journal", { query: { ...this.query, before: entries.at(-1)!.id }, signal });
      if (!signal.aborted) {
        this.set({ entries: [...this.state.entries, ...next.slice(0, pageSize)], more: next.length > pageSize, loadingOlder: false });
      }
    } catch (error) {
      if (!signal.aborted) {
        this.set({ olderError: error, loadingOlder: false });
      }
    }
  }
}
