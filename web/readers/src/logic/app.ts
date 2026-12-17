// What the app does, without Preact and DOM. Views show `state` and call the
// methods. What a browser has to offer comes in through the ports.

import { ApiError, type Api, type GroupList, type Session, type Settings } from "./api";
import { hashOf, placeOf, samePlace, type Place } from "./place";
import { texts } from "./texts";

export interface State {
  readonly phase: "starting" | "login" | "in";
  readonly login: { readonly busy: boolean; readonly error: string; readonly again: boolean; readonly username: string };
  readonly session: Session | undefined;
  readonly settings: Settings;
  readonly place: Place;
  readonly groups: GroupList | undefined;
  /** Why the start failed, with a way to try again. */
  readonly problem: string;
  readonly motd: string | undefined;
}

export interface Ports {
  readonly api: Api;
  /** The part of the address behind the path, with its #. */
  readonly address: { read(): string; write(hash: string): void };
}

const initial: State = {
  phase: "starting",
  login: { busy: false, error: "", again: false, username: "" },
  session: undefined,
  settings: {},
  place: { screen: "groups" },
  groups: undefined,
  problem: "",
  motd: undefined,
};

export class App {
  state: State = initial;
  private readonly listeners = new Set<() => void>();

  constructor(private readonly ports: Ports) {}

  subscribe(listener: () => void): () => void {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  }

  private set(changes: Partial<State>): void {
    this.state = { ...this.state, ...changes };
    for (const listener of this.listeners) {
      listener();
    }
  }

  // ---------- login ----------

  async start(): Promise<void> {
    this.set({ phase: "starting", problem: "", place: placeOf(this.ports.address.read()) });
    try {
      await this.enter(await this.ports.api.session());
    } catch (error) {
      if (!this.sessionEnded(error)) {
        this.set({ problem: message(error) });
      }
    }
  }

  async login(username: string, password: string): Promise<void> {
    if (this.state.login.busy) {
      return;
    }
    this.set({ login: { ...this.state.login, busy: true, error: "", username } });
    try {
      const session = await this.ports.api.login(username, password);
      if (this.state.session && this.state.session.username !== session.username) {
        // Nothing of one user may be seen or marked by the next one.
        this.forget();
      }
      await this.enter(session);
    } catch (error) {
      this.set({ phase: "login", login: { ...this.state.login, busy: false, error: loginError(error) } });
    }
  }

  async logout(): Promise<void> {
    try {
      await this.ports.api.logout();
    } catch (error) {
      if (!(error instanceof ApiError && error.code === "no_session")) {
        this.set({ problem: texts.logoutFailed });
        return;
      }
    }
    this.forget();
    this.set({ phase: "login" });
    this.ports.address.write(hashOf(this.state.place));
  }

  private forget(): void {
    this.state = { ...initial };
  }

  private async enter(session: Session): Promise<void> {
    const back = this.state.groups !== undefined;
    if (!back) {
      const [settings, groups] = await Promise.all([this.ports.api.settings(), this.ports.api.groups()]);
      this.set({ settings, groups, place: placeOf(this.ports.address.read()) });
    }
    const motd = session.motd?.trim() || undefined;
    this.set({
      phase: "in",
      problem: "",
      login: { ...initial.login },
      session,
      motd: motd && digest(motd) !== this.state.settings["motd-seen"] ? motd : undefined,
    });
  }

  /** Shows the login if that is what the error asks for. */
  private sessionEnded(error: unknown): boolean {
    if (!(error instanceof ApiError) || error.code !== "no_session") {
      return false;
    }
    const username = this.state.session?.username ?? "";
    this.set({ phase: "login", login: { busy: false, error: "", again: username !== "", username } });
    return true;
  }

  // ---------- places ----------

  go(place: Place): void {
    if (samePlace(place, this.state.place)) {
      return;
    }
    this.set({ place });
    this.ports.address.write(hashOf(place));
  }

  /** The address was changed, by the browser's back button or by hand. */
  addressChanged(): void {
    const place = placeOf(this.ports.address.read());
    if (!samePlace(place, this.state.place)) {
      this.set({ place });
    }
  }

  // ---------- message of the day ----------

  closeMotd(): void {
    const { motd } = this.state;
    if (motd) {
      this.set({ motd: undefined });
      this.save({ "motd-seen": digest(motd) });
    }
  }

  private save(changes: Settings): void {
    this.set({ settings: { ...this.state.settings, ...changes } });
    this.ports.api.saveSettings(changes).catch((error: unknown) => this.sessionEnded(error));
  }
}

function message(error: unknown): string {
  if (error instanceof ApiError) {
    return error.offline ? texts.offline : error.status === 503 || error.status === 429 ? texts.busy : error.message;
  }
  throw error;
}

function loginError(error: unknown): string {
  if (error instanceof ApiError) {
    switch (error.code) {
      case "login_failed":
        return texts.loginFailed;
      case "locked_out":
        return texts.lockedOut(error.retryAfter);
    }
  }
  return message(error);
}

/** Tells one message of the day from the next (FNV-1a). */
function digest(text: string): string {
  let hash = 0x811c9dc5;
  for (let i = 0; i < text.length; i++) {
    hash = Math.imul(hash ^ text.charCodeAt(i), 0x01000193);
  }
  return `${text.length}-${(hash >>> 0).toString(16)}`;
}
