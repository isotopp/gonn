// The frame of the app without its page: who is logged in, which address is shown, and
// whether gonn answers. Views show `state` and call the methods. All requests go
// through here, so that a page need not think of any of this.

import { loginPatience } from "../../../shared/http";
import { ApiError, errorText, refreshHeader, unreachable, withQuery, type Caller, type Query, type Session, type Site } from "./api";
import { Jobs } from "./jobs";
import { hashOf, placeOf, type Params, type Place } from "./place";

export interface State {
  /** `reload` is for a page that gonn no longer takes requests from, since it has another version. */
  readonly phase: "starting" | "login" | "in" | "reload";
  /** Why the app could not start. */
  readonly problem: string;
  readonly login: {
    readonly busy: boolean;
    readonly error: string;
    readonly username: string;
    /** Whether a session has ended by itself. */
    readonly again: boolean;
    /** What to do if there is no account yet, in gonn's words. */
    readonly noAccounts: string;
  };
  readonly session: Session | undefined;
  readonly site: Site | undefined;
  readonly place: Place;
  /** Rises with each new page and each login. The focus goes to the heading then. */
  readonly arrivals: number;
  /** Since when gonn has given no answer, if it still does not: when it was asked, and not when the app gave up. */
  readonly lost: number | undefined;
  /** Whether the browser shows the page. The app asks for nothing by itself while it does not. */
  readonly visible: boolean;
  /** Why the logout failed. */
  readonly logoutError: unknown;
}

export interface Ports {
  readonly api: Caller;
  /** The part of the address behind the path, with its #. `write` makes a new entry of the history, and `replace` changes the present one. */
  readonly address: { read(): string; write(hash: string): void; replace(hash: string): void };
  /** Loads the page again. */
  reload(): void;
}

export interface Asking {
  readonly query?: Query;
  /** The page asks by itself, so that the session is not used by this. */
  readonly refresh?: boolean;
  /** Milliseconds after which gonn counts as away, 30 seconds by default. */
  readonly timeout?: number | undefined;
  readonly signal?: AbortSignal;
}

/** A state of a thing that can be changed, with its mark. The state is null if there is no such thing. */
export interface Marked<S> {
  readonly mark: string;
  readonly state: S | null;
}

/** The mark of a thing that is not there yet. */
export const noMark = "none";

/** How long the app waits before it asks again whether gonn answers. */
export const probeWait = 5_000;
/** gonn answers a change after two minutes at the latest. */
const changeTimeout = 150_000;

const noLogin: State["login"] = { busy: false, error: "", username: "", again: false, noAccounts: "" };

export class App {
  state: State = {
    phase: "starting", problem: "", login: noLogin, session: undefined, site: undefined, place: { path: "/", query: {} },
    arrivals: 0, lost: undefined, visible: true, logoutError: undefined,
  };
  /** The background jobs. The frame starts and stops the watch. */
  readonly jobs = new Jobs(this);
  /** What was typed into forms when the session ended (edit.ts), until the same account logs in again. */
  readonly kept = new Map<string, unknown>();
  private owner = "";
  private readonly listeners = new Set<() => void>();
  /** Counts logins and their ends. The answer to a request of an earlier one says nothing about this one. */
  private turn = 0;
  /** When gonn last answered. */
  private answered = 0;
  private checking = false;
  private probe: ReturnType<typeof setTimeout> | undefined;

  constructor(private readonly ports: Ports) {
    this.state = { ...this.state, place: placeOf(ports.address.read()) };
  }

  subscribe(listener: () => void): () => void {
    this.listeners.add(listener);
    return () => void this.listeners.delete(listener);
  }

  private set(change: Partial<State>): void {
    this.state = { ...this.state, ...change };
    for (const listener of [...this.listeners]) {
      listener();
    }
  }

  // Requests

  /** Asks gonn for something. Every error is an ApiError; errorText has the words for it. */
  get<T>(path: string, { query, refresh = false, timeout, signal }: Asking = {}): Promise<T> {
    return this.send("GET", withQuery(path, query), { signal, ...(timeout === undefined ? {} : { timeout }), ...(refresh ? { headers: refreshHeader } : {}) });
  }

  /** As get, for a question that is too long for an address. */
  ask<T>(path: string, body: unknown, signal: AbortSignal): Promise<T> {
    return this.send("POST", path, { body, signal });
  }

  /**
   * Changes something. `mark` is that of the state that the page shows; a form has it from
   * useEdit. gonn takes a POST only with JSON in it, so one without a body gets an empty one.
   */
  async change<T = void>(method: "POST" | "PUT" | "DELETE", path: string, body: unknown = method === "DELETE" ? undefined : {}, { mark }: { mark?: string } = {}): Promise<T> {
    try {
      return await this.send<T>(method, path, { body, timeout: changeTimeout, ...(mark === undefined ? {} : { headers: { "Gonn-Mark": mark } }) });
    } catch (error) {
      if (unreachable(error)) {
        const { status, code } = error as ApiError;
        throw new ApiError(status, code, "gonn did not answer, so nobody knows here whether this was done. Look before you try again.");
      }
      throw error;
    }
  }

  private async send<T>(method: string, path: string, sending: Parameters<Caller>[2]): Promise<T> {
    const { turn } = this;
    const began = Date.now();
    try {
      const answer = await this.ports.api(method, path, sending);
      this.reached();
      return answer as T;
    } catch (error) {
      if (error instanceof ApiError && error.code !== "replaced") {
        this.look(error, turn === this.turn, began);
      }
      throw error;
    }
  }

  /** What an error says about the frame. */
  private look(error: ApiError, present: boolean, began: number): void {
    if (unreachable(error)) {
      this.missed(began);
      return;
    }
    this.reached();
    if (error.code === "reload") {
      this.turn++;
      this.set({ phase: "reload" });
    } else if (present && (error.code === "no_session" || error.code === "no_accounts")) {
      this.ended(error);
    } else if (present && error.code === "read_only") {
      void this.check(); // The access was changed.
    }
  }

  private reached(): void {
    this.answered = Date.now();
    clearTimeout(this.probe);
    if (this.state.lost !== undefined) {
      this.set({ lost: undefined });
      if (this.state.phase === "in" && !this.state.site) {
        void this.loadSite();
      }
    }
  }

  private missed(began: number): void {
    if (this.state.lost === undefined) {
      this.set({ lost: Math.max(began, this.answered) });
    }
    clearTimeout(this.probe);
    if (this.state.visible) {
      this.probe = setTimeout(() => void this.check(), probeWait);
    }
  }

  // The session

  /** Loading the page is a use of the session. All that comes later by itself is not. */
  start(): Promise<void> {
    return this.check(false);
  }

  /** Asks who is logged in now, and so whether gonn answers. */
  async check(refresh = true): Promise<void> {
    if (this.checking || this.state.phase === "reload" || this.state.login.busy) {
      return;
    }
    this.checking = true;
    const { turn } = this;
    try {
      const session = await this.get<Session>("/session", { refresh });
      if (turn === this.turn) {
        this.enter(session);
      }
    } catch (error) {
      if (this.state.phase === "starting") {
        this.set({ problem: unreachable(error) ? "" : errorText(error) });
      }
    } finally {
      this.checking = false;
    }
  }

  async login(username: string, password: string): Promise<void> {
    if (this.state.login.busy) {
      return;
    }
    this.set({ login: { ...this.state.login, busy: true, error: "", username } });
    try {
      const session = await this.send<Session>("POST", "/session", { body: { name: username, password }, timeout: loginPatience });
      this.set({ login: noLogin });
      this.enter(session);
    } catch (error) {
      this.set({ login: { ...this.state.login, busy: false, error: errorText(error) } });
    }
  }

  async logout(): Promise<void> {
    this.set({ logoutError: undefined });
    try {
      await this.change("DELETE", "/session");
    } catch (error) {
      this.set({ logoutError: error });
      return;
    }
    this.turn++;
    this.kept.clear();
    // The next one at this browser need not see where this one was.
    this.ports.address.replace("#/");
    this.set({ phase: "login", login: noLogin, session: undefined, site: undefined, place: placeOf("#/") });
  }

  private enter(session: Session): void {
    const before = this.state.session;
    if (this.state.phase === "in" && before?.name === session.name) {
      if (before.access !== session.access) {
        this.set({ session });
      }
      return;
    }
    // Also if somebody else has logged in with this browser: nothing of the one before stays.
    this.turn++;
    if (session.name !== this.owner) {
      this.kept.clear();
      this.owner = session.name;
    }
    this.set({
      phase: "in", problem: "", session, site: undefined, logoutError: undefined,
      arrivals: this.state.arrivals + (this.state.phase === "starting" ? 0 : 1),
    });
    void this.loadSite();
  }

  private ended(error: ApiError): void {
    const { phase, session, login } = this.state;
    const noAccounts = error.code === "no_accounts" ? error.message : "";
    if (phase === "login") {
      this.set({ login: { ...login, noAccounts } });
      return;
    }
    this.turn++;
    this.set({
      phase: "login", problem: "", session: undefined, site: undefined, logoutError: undefined,
      login: { ...noLogin, noAccounts, again: phase === "in" && !noAccounts, username: session?.name ?? "" },
    });
  }

  private async loadSite(): Promise<void> {
    const { turn } = this;
    try {
      const site = await this.get<Site>("/site", { refresh: true });
      if (turn === this.turn) {
        this.set({ site });
      }
    } catch {
      // The header goes without the name. reached() tries again if gonn was away.
    }
  }

  // The browser

  /** The browser shows the page, or no longer does. What happened meanwhile, such as the end of the session, shows at once. */
  setVisible(visible: boolean): void {
    if (visible !== this.state.visible) {
      this.set({ visible });
    }
    if (visible) {
      void this.check();
    } else {
      clearTimeout(this.probe);
    }
  }

  /** The address was changed by a link, by the user or by going back. */
  addressChanged(): void {
    this.arrive(placeOf(this.ports.address.read()));
  }

  /** Goes to an address made with addressOf. */
  go(address: string): void {
    this.ports.address.write(address);
    this.arrive(placeOf(address));
  }

  /** Changes fields in the query of the address, and leaves the others. An empty value removes one. This makes no entry of the history. */
  setQuery(change: Params): void {
    const { path, query } = this.state.place;
    const place = { path, query: Object.fromEntries(Object.entries({ ...query, ...change }).filter(([, value]) => value !== "")) };
    this.ports.address.replace(hashOf(place));
    this.set({ place });
  }

  private arrive(place: Place): void {
    const same = place.path === this.state.place.path;
    this.set({ place, arrivals: this.state.arrivals + (same ? 0 : 1) });
  }

  reloadPage(): void {
    this.ports.reload();
  }
}
