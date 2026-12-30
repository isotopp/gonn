// A form for one thing that somebody else can change too. It knows the state that the
// form shows, sends its mark with a change, and says what is different if gonn has
// another state by then. In a view, use useEdit.

import { ApiError } from "./api";
import { noMark, type App, type Marked } from "./app";
import { Loader } from "./loader";

export interface Editing<S> {
  /** What gonn has, or had before the thing was removed. It is undefined until it was loaded, and for a new thing. */
  readonly data: S | undefined;
  readonly loading: boolean;
  /** Why it could not be loaded. */
  readonly loadError: unknown;
  /** What the form showed and what there is now, if they differ. null means that there is no such thing. */
  readonly stale: { readonly before: S | null; readonly now: S | null } | undefined;
  readonly saving: boolean;
  /** Why the last save failed. */
  readonly error: unknown;
}

type Method = "POST" | "PUT" | "DELETE";
type Typed = Readonly<Record<string, string | boolean>>;

interface Kept<S> {
  readonly base: Marked<S> | undefined;
  readonly typed: Typed;
}

export class Edit<S> {
  state: Editing<S>;
  /** Sends the last save again. It is there only if gonn was busy, and so changed nothing. */
  retry: (() => void) | undefined;
  /** What gonn answered to the last change that was done. */
  answer: unknown;
  private readonly listeners = new Set<() => void>();
  private readonly loader: Loader<Marked<S>> | undefined;
  private readonly key: string;
  /** What the form shows. Its mark goes with a change. */
  private base: Marked<S> | undefined;
  /** What was typed, by the name of the field. All other fields show what gonn has. */
  private typed: Typed = {};
  /** The next state differs because of a change that was made here. */
  private own = false;
  private leave: (() => void) | undefined;

  /** `path` answers with the thing and its mark. For a new thing, it only names the form. */
  constructor(private readonly app: App, path: string, private readonly isNew = false) {
    this.key = `${isNew ? "new " : ""}${path}`;
    this.loader = isNew ? undefined : new Loader(app, path);
    this.base = isNew ? { mark: noMark, state: null } : undefined;
    const kept = app.kept.get(this.key) as Kept<S> | undefined;
    if (kept) {
      app.kept.delete(this.key);
      this.base = kept.base;
      this.typed = kept.typed;
    }
    this.state = { data: this.base?.state ?? undefined, loading: !isNew, loadError: undefined, stale: undefined, saving: false, error: undefined };
  }

  subscribe(listener: () => void): () => void {
    this.listeners.add(listener);
    return () => void this.listeners.delete(listener);
  }

  private set(change: Partial<Editing<S>>): void {
    this.state = { ...this.state, ...change };
    for (const listener of [...this.listeners]) {
      listener();
    }
  }

  start(): void {
    const { loader } = this;
    if (loader) {
      let last: Marked<S> | undefined;
      this.leave = loader.subscribe(() => {
        const { data, loading, error } = loader.state;
        if (data && data !== last) {
          last = data;
          this.found(data);
        }
        this.set({ loading, loadError: error });
      });
      loader.start();
    }
  }

  stop(): void {
    this.leave?.();
    this.loader?.stop();
    const { phase, login } = this.app.state;
    // Only for a session that ended by itself. Who leaves the page or logs out is done with it.
    if (phase === "login" && login.again) {
      const typed = Object.fromEntries(Object.entries(this.typed).filter(([name]) => !/password|secret/i.test(name)));
      if (Object.keys(typed).length > 0) {
        this.app.kept.set(this.key, { base: this.base, typed } satisfies Kept<S>);
      }
    }
  }

  /** Asks gonn for the present state. What was typed stays. */
  async reload(): Promise<void> {
    await this.loader?.reload();
  }

  private found(present: Marked<S>): void {
    const { base, own } = this;
    this.own = false;
    if (base && base.mark !== present.mark && !own) {
      this.differs(present);
    } else {
      this.base = present;
      this.set({ data: present.state ?? this.state.data });
    }
  }

  private differs(present: Marked<S>): void {
    const before = this.base!.state;
    if (!this.isNew) { // A new one never takes the place of one that is there.
      this.base = present;
    }
    this.retry = undefined; // It would go with the new mark, before anybody has looked.
    this.set({ error: undefined, data: this.isNew ? undefined : present.state ?? this.state.data, stale: { before, now: present.state } });
  }

  // The form

  /** What a field shows: what was typed, or else what gonn has. */
  value<T extends string | boolean>(name: string, present: T): T {
    return (this.typed[name] ?? present) as T;
  }

  /** The text outlives the end of the session, so a password must not come here. */
  type(name: string, value: string | boolean): void {
    this.typed = { ...this.typed, [name]: value };
    this.set({});
  }

  get isTyped(): boolean {
    return Object.keys(this.typed).length > 0;
  }

  /** Shows what gonn has in these fields. */
  forget(fields: readonly string[]): void {
    this.typed = Object.fromEntries(Object.entries(this.typed).filter(([name]) => !fields.includes(name)));
    this.set({});
  }

  /** Shows what gonn has in all fields. */
  discard(): void {
    this.typed = {};
    this.retry = undefined;
    this.set({ stale: undefined, error: undefined });
  }

  /**
   * Changes the thing, and loads it again, unless it is deleted. The result is false if the
   * thing was no longer as the form showed it: then nothing was changed, and `stale` says
   * what is different. Every other error is thrown, for a Confirm. `fields` are those that
   * the change is about, all by default. They show afterwards what gonn has.
   */
  async change(method: Method, path: string, body?: unknown, fields?: readonly string[]): Promise<boolean> {
    if (!this.base) {
      return false; // Nobody has seen yet what this would change.
    }
    if (this.isNew) {
      this.set({ stale: undefined }); // "There is one already" may be about another name.
    }
    const sent = this.typed;
    try {
      this.answer = await this.app.change<unknown>(method, path, body, { mark: this.base.mark });
    } catch (error) {
      const present = presentOf<S>(error);
      if (!present) {
        throw error;
      }
      this.differs(present);
      return false;
    }
    // What was typed since then is not saved.
    this.typed = Object.fromEntries(Object.entries(this.typed).filter(([name, value]) => value !== sent[name] || (fields && !fields.includes(name))));
    this.set({ stale: undefined });
    if (method !== "DELETE" || path !== this.key) { // A DELETE below the path ends only a part of it.
      this.own = true;
      await this.reload();
    }
    return true;
  }

  /** Changes the thing for a form, with `error` for what goes wrong. The result says whether it was done. */
  async save(method: Method, path: string, body?: unknown, fields?: readonly string[]): Promise<boolean> {
    if (this.state.saving) {
      return false;
    }
    this.retry = undefined;
    this.set({ saving: true, error: undefined });
    try {
      return await this.change(method, path, body, fields);
    } catch (error) {
      if (error instanceof ApiError && error.code === "busy") {
        this.retry = () => void this.save(method, path, body, fields);
      }
      this.set({ error });
      return false;
    } finally {
      this.set({ saving: false });
    }
  }
}

/** What there is now, if that is why gonn refused a change. */
export function presentOf<S>(error: unknown): Marked<S> | undefined {
  const present = error instanceof ApiError && error.code === "changed" ? error.present as Marked<S> | undefined : undefined;
  return typeof present?.mark === "string" ? present : undefined;
}

export interface Difference {
  /** The field, such as `limits.posts` for one inside another. */
  readonly field: string;
  readonly before: string;
  readonly now: string;
}

/** The fields in which two states differ, as texts. Of a text with several lines, only the part that differs. */
export function differences(before: unknown, now: unknown): Difference[] {
  const [old, present] = [textsOf(before), textsOf(now)];
  return [...new Set([...old.keys(), ...present.keys()])]
    .map((field) => ({ field, before: old.get(field) ?? "", now: present.get(field) ?? "" }))
    .filter((each) => each.before !== each.now)
    .map((each) => ({ ...each, ...withoutSame(each.before, each.now) }));
}

/** Leaves out the lines that two texts have in common at their beginning and end. */
function withoutSame(before: string, now: string): { readonly before: string; readonly now: string } {
  const [old, present] = [before.split("\n"), now.split("\n")];
  const shorter = Math.min(old.length, present.length);
  if (shorter < 2) {
    return { before, now };
  }
  let start = 0;
  while (start < shorter && old[start] === present[start]) {
    start++;
  }
  let end = 0;
  while (end < shorter - start && old[old.length - 1 - end] === present[present.length - 1 - end]) {
    end++;
  }
  const part = (lines: readonly string[]) => lines.slice(start, lines.length - end).join("\n");
  return { before: part(old), now: part(present) };
}

function textsOf(state: unknown, name = "", texts = new Map<string, string>()): Map<string, string> {
  if (Array.isArray(state)) {
    texts.set(name, state.map((each) => (typeof each === "object" ? JSON.stringify(each) : String(each))).join(", "));
  } else if (typeof state === "object" && state !== null) {
    for (const [field, value] of Object.entries(state)) {
      textsOf(value, name ? `${name}.${field}` : field, texts);
    }
  } else if (state !== null && state !== undefined) {
    texts.set(name, typeof state === "boolean" ? (state ? "yes" : "no") : String(state));
  }
  return texts;
}
