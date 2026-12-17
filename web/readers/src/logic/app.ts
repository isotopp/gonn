// What the app does, without Preact and DOM. Views show `state` and call the
// methods. What a browser has to offer comes in through the ports.

import { ApiError, type Api, type Group, type GroupList, type KnownGroup, type Session, type Settings, type Subscriptions } from "./api";
import { commandOf, type CommandId, type ScreenName } from "./commands";
import { applyEdit, findGroups, moveBy, type Edit } from "./groups";
import { keyName, type KeyPress } from "./keys";
import { hashOf, placeOf, samePlace, type Place } from "./place";
import { Shelf, type ArticleRef, type Slot } from "./shelf";
import { texts } from "./texts";
import * as visits from "./visit";
import type { Visit } from "./visit";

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
  /** The group that the keys work on, in both lists of groups. */
  readonly cursor: string | undefined;
  /** The open group, once its menu is here. */
  readonly visit: Visit | undefined;
  /** Why the menu of the place is not here. */
  readonly menuProblem: string;
  /** An article shown from the menu, without leaving that. */
  readonly peek: ArticleRef | undefined;
  /** "(" was pressed, and the label of a thread has to follow. */
  readonly opening: boolean;
  /** All groups of the account, once they were asked for. */
  readonly all: readonly KnownGroup[] | undefined;
  readonly filter: string;
  /** Shown for some seconds. `id` tells a repeated text from the first. */
  readonly message: { readonly id: number; readonly text: string } | undefined;
  /** For a screen reader only. */
  readonly announcement: { readonly id: number; readonly text: string } | undefined;
}

/** Where the focus is when a key is pressed. */
export type Focus = "field" | "control" | "page";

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
  cursor: undefined,
  visit: undefined,
  menuProblem: "",
  peek: undefined,
  opening: false,
  all: undefined,
  filter: "",
  message: undefined,
  announcement: undefined,
};

/** More rows than this in the list of all groups help nobody. */
export const shownGroups = 200;
const messageTime = 8_000;

export class App {
  state: State = initial;
  private readonly listeners = new Set<() => void>();

  private readonly shelf: Shelf;

  constructor(private readonly ports: Ports) {
    this.shelf = new Shelf(ports.api, (error) => {
      if (!this.sessionEnded(error)) {
        this.set({});
      }
    });
  }

  get screen(): ScreenName {
    const { place, peek } = this.state;
    return place.screen !== "group" ? place.screen : peek ? "article" : "menu";
  }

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
        this.say(texts.logoutFailed);
        return;
      }
    }
    this.forget();
    this.set({ phase: "login" });
    this.ports.address.write(hashOf(this.state.place));
  }

  private forget(): void {
    this.state = { ...initial };
    this.edits = [];
    this.shelf.clear();
    clearTimeout(this.messageTimer);
  }

  private async enter(session: Session): Promise<void> {
    const back = this.state.groups !== undefined;
    if (!back) {
      const [settings, groups] = await Promise.all([this.ports.api.settings(), this.ports.api.groups()]);
      this.set({ settings, groups, place: placeOf(this.ports.address.read()) });
      if (groups.groups.length === 0 && this.state.place.screen === "groups") {
        this.go({ screen: "all" });
      }
    }
    const motd = session.motd?.trim() || undefined;
    this.set({
      phase: "in",
      problem: "",
      login: { ...initial.login },
      session,
      motd: motd && digest(motd) !== this.state.settings["motd-seen"] ? motd : undefined,
    });
    this.arrived(!back);
    if (this.edits.length > 0) {
      void this.sendEdits();
    }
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
    this.closeMotd();
    this.set({ place });
    this.ports.address.write(hashOf(place));
    this.arrived();
  }

  /** The address was changed, by the browser's back button or by hand. */
  addressChanged(): void {
    const place = placeOf(this.ports.address.read());
    if (!samePlace(place, this.state.place)) {
      this.set({ place });
      this.arrived();
    }
  }

  /** Loads what a place needs. After a `fresh` start the groups are there. */
  private arrived(fresh = false): void {
    if (this.state.phase !== "in") {
      return;
    }
    this.set({ cursor: undefined });
    switch (this.state.place.screen) {
      case "groups":
        if (!fresh) {
          void this.refreshGroups();
        }
        break;
      case "all":
        void this.loadAll();
        break;
      case "group":
        this.openGroup(this.state.place.group);
        break;
    }
  }

  // ---------- messages ----------

  private messageId = 0;
  private messageTimer: ReturnType<typeof setTimeout> | undefined;

  private say(text: string): void {
    clearTimeout(this.messageTimer);
    this.set({ message: { id: ++this.messageId, text } });
    this.messageTimer = setTimeout(() => this.set({ message: undefined }), messageTime);
  }

  private announce(text: string): void {
    this.set({ announcement: { id: ++this.messageId, text } });
  }

  // ---------- keys ----------

  /** Takes a key, and returns whether the browser shall leave it alone. */
  press(press: KeyPress, focus: Focus): boolean {
    const key = keyName(press);
    if (key === undefined || this.state.phase !== "in") {
      return false;
    }
    const typing = focus === "field" && !["ArrowDown", "Escape"].includes(key);
    const pressing = focus === "control" && (key === "Space" || key === "Enter");
    if (typing || pressing) {
      return false;
    }
    if (this.screen === "menu" && this.pressLabel(key, press.repeat)) {
      return true;
    }
    const command = commandOf(this.screen, key);
    if (!command) {
      return false;
    }
    if (!press.repeat || ["up", "down"].includes(command)) {
      this.run(command);
    }
    return true;
  }

  /** Takes a label, also the one after "(". */
  private pressLabel(key: string, repeat: boolean): boolean {
    const { visit, opening } = this.state;
    const at = key.length === 1 ? visits.labels.indexOf(key) : -1;
    if (!opening) {
      if (at >= 0 && !repeat) {
        this.toggleRow(at);
      }
      return at >= 0;
    }
    if (key === "Shift") {
      return false;
    }
    this.set({ opening: false });
    if (visit && key === "(") {
      this.openRow(visit.cursor, true);
    } else if (at >= 0) {
      this.openRow(at, true);
    }
    return true;
  }

  run(command: CommandId): void {
    if (this.screen === "menu" || this.screen === "article") {
      return this.runInGroup(command);
    }
    const { cursor } = this.state;
    switch (command) {
      case "go":
        return this.goOn();
      case "up":
        return this.moveCursor(-1);
      case "down":
        return this.moveCursor(1);
      case "moveUp":
      case "moveDown":
        return cursor === undefined ? undefined : this.moveGroup(cursor, command === "moveUp" ? -1 : 1);
      case "unsubscribe":
        return cursor === undefined ? undefined : this.unsubscribe(cursor);
      case "findGroups":
        return this.go({ screen: "all" });
      case "myGroups":
        return this.go({ screen: "groups" });
    }
  }

  private runInGroup(command: CommandId): void {
    const { visit } = this.state;
    if (command === "go") {
      return this.goOn();
    }
    if (command === "back") {
      return this.closePeek();
    }
    if (!visit) {
      return;
    }
    switch (command) {
      case "toggle":
        this.toggleRow(visit.cursor);
        return this.set({ visit: visits.moveCursor(this.state.visit!, 1) });
      case "up":
        return this.set({ visit: visits.moveCursor(visit, -1) });
      case "down":
        return this.set({ visit: visits.moveCursor(visit, 1) });
      case "open": {
        const row = visits.rowsOf(visit)[visit.cursor];
        return row?.open === undefined ? this.peekRow(visit.cursor) : this.openRow(visit.cursor, true);
      }
      case "close":
        return this.openRow(visit.cursor, false);
      case "openLabel":
        return this.set({ opening: true });
      case "previousPage":
        return this.turnPage(visits.previousPage(visit));
      case "nextPageUnseen":
        return this.turnPage(visits.nextPage(visit, false));
    }
  }

  // ---------- the menu of a group ----------

  private openGroup(group: string): void {
    if (this.state.visit?.menu.group === group) {
      return; // After a login all is as it was.
    }
    this.set({ visit: undefined, menuProblem: "", peek: undefined, opening: false });
    void this.loadMenu(group);
  }

  async loadMenu(group: string): Promise<void> {
    this.set({ menuProblem: "" });
    try {
      const menu = await this.ports.api.menu(group);
      const { place, visit } = this.state;
      if (place.screen === "group" && place.group === group && visit?.menu.group !== group) {
        this.measured = false;
        this.set({ visit: visits.beginVisit(menu, this.fit) });
      }
    } catch (error) {
      if (!this.sessionEnded(error)) {
        this.set({ menuProblem: error instanceof ApiError && error.code === "not_found" ? texts.noSuchGroup(group) : message(error) });
      }
    }
  }

  private fit = 20;
  private measured = false;

  /** The view tells how many rows fit. The first page is drawn once before. */
  measure(fit: number): void {
    this.fit = fit;
    const { visit } = this.state;
    if (visit) {
      const next = visits.fitRows(visit, fit, !this.measured && visit.starts.length === 1);
      this.measured = true;
      if (next !== visit && (next.fit !== visit.fit || next.size !== visit.size)) {
        this.set({ visit: next });
      }
    }
  }

  private turnPage(visit: Visit): void {
    const turned = visit.starts.length !== this.state.visit?.starts.length;
    this.set({ visit });
    if (turned) {
      const { page, pages } = visits.pageNumber(visit);
      this.announce(texts.pageSpoken(page, pages));
    }
  }

  toggleRow(at: number): void {
    if (this.state.visit) {
      this.set({ visit: visits.toggleRow(this.state.visit, at) });
    }
  }

  chooseTo(at: number): void {
    if (this.state.visit) {
      this.set({ visit: visits.chooseTo(this.state.visit, at) });
    }
  }

  openRow(at: number, on: boolean): void {
    if (this.state.visit) {
      this.set({ visit: visits.openRow(this.state.visit, at, on) });
    }
  }

  /** Shows the article of a row. Nothing is marked. */
  peekRow(at: number): void {
    const { visit } = this.state;
    const row = visit && visits.rowsOf(visit)[at];
    if (row) {
      const ref = { group: visit.menu.group, number: row.first.number };
      this.set({ peek: ref, visit: { ...visit, cursor: at } });
      void this.shelf.load(ref);
    }
  }

  closePeek(): void {
    this.set({ peek: undefined });
  }

  slot(ref: ArticleRef): Slot | undefined {
    return this.shelf.get(ref);
  }

  // ---------- going on ----------

  /** What the main button says. */
  get step(): string {
    const { visit } = this.state;
    switch (this.screen) {
      case "all":
        return texts.myGroups;
      case "article":
        return texts.backToMenu;
      case "menu":
        return visit && !visits.isLastPage(visit) ? texts.nextPage : texts.myGroups;
    }
    const next = this.nextGroup();
    return next ? texts.startWith(next) : texts.lookForNews;
  }

  goOn(): void {
    const { visit } = this.state;
    switch (this.screen) {
      case "all":
        return this.go({ screen: "groups" });
      case "article":
        return this.closePeek();
      case "menu":
        return visit && !visits.isLastPage(visit) ? this.turnPage(visits.nextPage(visit, true)) : this.go({ screen: "groups" });
    }
    const next = this.nextGroup();
    if (next) {
      this.go({ screen: "group", group: next });
    } else {
      void this.refreshGroups();
    }
  }

  private nextGroup(): string | undefined {
    return this.state.groups?.groups.find((group) => group.unread > 0)?.name;
  }

  // ---------- groups ----------

  private async refreshGroups(): Promise<void> {
    if (this.edits.length > 0) {
      return; // It ends with a refresh of its own.
    }
    try {
      const groups = await this.ports.api.groups();
      if (this.edits.length === 0) {
        this.set({ groups });
      }
    } catch (error) {
      if (!this.sessionEnded(error)) {
        this.say(message(error));
      }
    }
  }

  private async loadAll(): Promise<void> {
    try {
      const all = await this.ports.api.allGroups();
      this.set({ all });
    } catch (error) {
      if (!this.sessionEnded(error)) {
        this.say(message(error));
      }
    }
  }

  setFilter(filter: string): void {
    this.set({ filter, cursor: undefined });
  }

  /** The groups of the filter, all of them. A view shows the first `shownGroups`. */
  get found(): readonly KnownGroup[] {
    const mine = new Set(this.state.groups?.groups.map((group) => group.name));
    return findGroups(this.state.all ?? [], this.state.filter).map((group) => ({ ...group, subscribed: mine.has(group.name) }));
  }

  setCursor(name: string): void {
    if (name !== this.state.cursor) {
      this.set({ cursor: name });
    }
  }

  private moveCursor(by: -1 | 1): void {
    const all = this.state.place.screen === "all";
    const names = (all ? this.found.slice(0, shownGroups) : this.state.groups?.groups ?? []).map((group) => group.name);
    const at = this.state.cursor === undefined ? -1 : names.indexOf(this.state.cursor);
    const name = names[Math.max(0, Math.min(names.length - 1, at + by))];
    if (name !== undefined) {
      this.setCursor(name);
    }
  }

  subscribeTo(group: Pick<KnownGroup, "name" | "description" | "posting">): void {
    void this.edit({ kind: "add", name: group.name }, group);
  }

  unsubscribe(name: string): void {
    const names = this.groupNames;
    const at = names.indexOf(name);
    if (at < 0) {
      return;
    }
    if (this.state.place.screen === "groups") {
      this.set({ cursor: names[at + 1] ?? names[at - 1] });
    }
    void this.edit({ kind: "remove", name });
    this.say(texts.unsubscribed(name));
  }

  moveGroup(name: string, by: -1 | 1): void {
    const edit = moveBy(this.groupNames, name, by);
    if (edit) {
      void this.edit(edit);
      this.announce(texts.movedTo(name, this.groupNames.indexOf(name) + 1, this.groupNames.length));
    }
  }

  moveGroupBefore(name: string, before: string | null): void {
    void this.edit({ kind: "move", name, before });
  }

  private get groupNames(): readonly string[] {
    return (this.state.groups?.groups ?? []).map((group) => group.name);
  }

  // The list on the page changes at once. The edits go to gonn one after the
  // other, each on the list that the last answer had.
  private edits: Edit[] = [];
  private present: Subscriptions | undefined;

  private async edit(edit: Edit, added?: Omit<Group, "unread">): Promise<void> {
    const { groups } = this.state;
    if (!groups) {
      return;
    }
    const known = new Map(groups.groups.map((group) => [group.name, group]));
    if (added) {
      known.set(added.name, { name: added.name, description: added.description, posting: added.posting, unread: 0 });
    }
    const before = this.groupNames;
    const names = applyEdit(before, edit);
    if (names === before) {
      return;
    }
    this.set({ groups: { ...groups, groups: names.flatMap((name) => known.get(name) ?? []) } });
    this.edits.push(edit);
    if (this.edits.length === 1) {
      // Before the first edit, the version and the names belong together.
      this.present = { version: groups.version, groups: before };
      await this.sendEdits();
    }
  }

  private async sendEdits(): Promise<void> {
    const mine = this.edits;
    while (mine[0] && this.present) {
      try {
        this.present = await this.send(this.present, mine[0]);
      } catch (error) {
        if (this.sessionEnded(error)) {
          return; // The login goes on with them.
        }
        mine.length = 0;
        this.say(texts.subscriptionFailed(error instanceof ApiError && error.code === "not_found" ? texts.groupGone : message(error)));
        break;
      }
      mine.shift();
    }
    if (mine === this.edits) {
      await this.refreshGroups();
    }
  }

  private async send(present: Subscriptions, edit: Edit): Promise<Subscriptions> {
    for (let attempt = 1; ; attempt++) {
      try {
        return await this.ports.api.subscribe({ version: present.version, groups: applyEdit(present.groups, edit) });
      } catch (error) {
        if (!(error instanceof ApiError) || error.code !== "changed" || !error.present || attempt >= 5) {
          throw error;
        }
        present = error.present;
      }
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

  // ---------- settings ----------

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
