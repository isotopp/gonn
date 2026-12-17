// What the app does, without Preact and DOM. Views show `state` and call the
// methods. What a browser has to offer comes in through the ports.

import { Ahead, articlesAhead, withVanished } from "./ahead";
import { ApiError, sourcePath, type Api, type Article, type Group, type GroupList, type GroupNumber, type KnownGroup, type Menu, type MenuArticle, type Session, type Settings, type Subscriptions } from "./api";
import { blocksOf } from "./article";
import { commandOf, type CommandId, type ScreenName } from "./commands";
import { applyEdit, findGroups, moveBy, restoring, type Edit } from "./groups";
import { keyName, type KeyPress } from "./keys";
import { changedMarks, type Batch } from "./marks";
import { Outbox } from "./outbox";
import * as reading from "./reading";
import { hashOf, placeOf, samePlace, type Place } from "./place";
import { refKey, Shelf, type ArticleRef, type Slot } from "./shelf";
import { texts } from "./texts";
import { takeBack, undoable, type Action } from "./undo";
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
  /** Articles looked at on the way, over the menu or the article read. The last one shows. */
  readonly peeks: readonly ArticleRef[];
  /** The character set the reader chose for this group, or "". */
  readonly charset: string;
  /** The quotations that were opened, by their place in the article. */
  readonly openQuotes: ReadonlySet<number>;
  /** The articles of the thread that are not in the menu. */
  readonly older: readonly MenuArticle[] | undefined;
  /** Whether the article goes on below the screen. */
  readonly more: boolean;
  /** Whether the last request found no connection. */
  readonly offline: boolean;
  /** Whether Caps Lock is on, as far as the last key or click told. */
  readonly caps: boolean;
  readonly dialog: "goTo" | "help" | "settings" | undefined;
  /** "(" was pressed, and the label of a thread has to follow. */
  readonly opening: boolean;
  /** All groups of the account, once they were asked for. */
  readonly all: readonly KnownGroup[] | undefined;
  readonly filter: string;
  /** Shown for some seconds. `id` tells a repeated text from the first. */
  readonly message: { readonly id: number; readonly text: string; readonly undo: boolean } | undefined;
  /** For a screen reader only. */
  readonly announcement: { readonly id: number; readonly text: string } | undefined;
}

/** Where the focus is when a key is pressed. */
export type Focus = "field" | "control" | "page";

export interface Ports {
  readonly api: Api;
  /** The part of the address behind the path, with its #. */
  readonly address: { read(): string; write(hash: string): void };
  /** Opens an address of gonn in a new tab. */
  open(url: string): void;
  /** The part of the page that scrolls. */
  readonly page: { more(): boolean; forward(): void; backward(): boolean; line(by: 1 | -1): void };
}

const initial: State = {
  phase: "starting",
  login: { busy: false, error: "", again: false, username: "" },
  session: undefined,
  settings: {},
  caps: false,
  offline: false,
  place: { screen: "groups" },
  groups: undefined,
  problem: "",
  motd: undefined,
  cursor: undefined,
  visit: undefined,
  menuProblem: "",
  peeks: [],
  charset: "",
  openQuotes: new Set(),
  older: undefined,
  more: false,
  dialog: undefined,
  opening: false,
  all: undefined,
  filter: "",
  message: undefined,
  announcement: undefined,
};

/** More rows than this in the list of all groups help nobody. */
export const shownGroups = 200;
const messageTime = 8_000;
const firstProbe = 2_000;
const longestProbe = 30_000;

export class App {
  state: State = initial;
  private readonly listeners = new Set<() => void>();

  private readonly api: Api;
  private readonly shelf: Shelf;
  private readonly outbox: Outbox;
  private readonly ahead: Ahead;

  constructor(private readonly ports: Ports) {
    this.api = watched(ports.api, () => this.connected(), () => this.disconnected());
    this.shelf = new Shelf(this.api, (error) => {
      if (!this.sessionEnded(error)) {
        this.set({});
      }
    });
    this.outbox = new Outbox((marks, closing) => this.api.marks(marks, closing), {
      answered: (answer, waiting, group) => {
        this.setCounts(new Map(answer.groups.filter(({ name }) => !waiting.has(name)).map(({ name, unread }) => [name, unread])));
        this.crosspostsChanged(answer.groups.map(({ name }) => name).filter((name) => name !== group));
      },
      refused: ({ group }, error) => this.say(texts.marksRefused(group, message(error))),
      sessionEnded: (error) => void this.sessionEnded(error),
      changed: () => this.set({}),
    });
    this.ahead = new Ahead(this.shelf, {
      possible: () => this.state.phase === "in" && !this.state.offline,
      articles: () => (this.state.visit ? articlesAhead(this.state.visit).map((number) => this.refOf(number)) : []),
      group: () => {
        const { place, visit } = this.state;
        return place.screen === "groups" ? this.newsAfter(undefined) : place.screen === "group" && visit ? this.newsAfter(place.group) : undefined;
      },
      loadMenu: (group) => this.menuAfterMarks(group),
      arrived: (menu) => this.menuArrived(menu),
    });
  }

  get screen(): ScreenName {
    const { place } = this.state;
    return place.screen !== "group" ? place.screen : this.shown ? "article" : "menu";
  }

  /** The article on the screen. */
  get shown(): ArticleRef | undefined {
    const { peeks, visit } = this.state;
    const number = visit && reading.currentArticle(visit);
    return peeks.length > 0 ? this.withCharset(peeks[peeks.length - 1]!) : number === undefined ? undefined : this.refOf(number);
  }

  private refOf(number: number): ArticleRef {
    return this.withCharset({ group: this.state.visit!.menu.group, number });
  }

  private withCharset(ref: ArticleRef): ArticleRef {
    return this.state.charset ? { ...ref, charset: this.state.charset } : ref;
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
    if (!this.looking) {
      this.looking = true;
      queueMicrotask(() => {
        this.looking = false;
        this.ahead.look();
      });
    }
  }

  // ---------- login ----------

  async start(): Promise<void> {
    this.set({ phase: "starting", problem: "", place: placeOf(this.ports.address.read()) });
    try {
      await this.enter(await this.api.session());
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
      const session = await this.api.login(username, password);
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
    await this.outbox.settled();
    try {
      await this.api.logout();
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
    this.outbox.clear();
    this.left.clear();
    this.actions = [];
    this.ahead.drop();
    clearTimeout(this.messageTimer);
  }

  private async enter(session: Session): Promise<void> {
    const back = this.state.groups !== undefined;
    if (!back) {
      const [settings, groups] = await Promise.all([this.api.settings(), this.api.groups()]);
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
    this.outbox.resume();
    this.arrived(back ? "back" : "fresh");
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

  /** Loads what a place needs, unless it is there after a login. */
  private arrived(login?: "fresh" | "back"): void {
    if (this.state.phase !== "in") {
      return;
    }
    this.set({ cursor: undefined });
    switch (this.state.place.screen) {
      case "groups":
        if (login !== "fresh") {
          void this.refreshGroups();
        }
        break;
      case "all":
        void this.loadAll();
        break;
      case "group":
        if (login !== "back" || !this.state.visit) {
          this.openGroup(this.state.place.group);
        }
        break;
    }
  }

  // ---------- messages ----------

  private messageId = 0;
  private messageTimer: ReturnType<typeof setTimeout> | undefined;

  private say(text: string, undo = false): void {
    clearTimeout(this.messageTimer);
    this.set({ message: { id: ++this.messageId, text, undo } });
    this.messageTimer = setTimeout(() => this.set({ message: undefined }), messageTime);
  }

  private announce(text: string): void {
    this.set({ announcement: { id: ++this.messageId, text } });
  }

  // ---------- keys ----------

  /** Takes a key, and returns whether the browser shall leave it alone. */
  press(press: KeyPress, focus: Focus): boolean {
    const key = keyName(press);
    if (key === undefined || this.state.phase !== "in" || this.state.dialog) {
      return false;
    }
    const typing = focus === "field" && !["ArrowDown", "Escape"].includes(key);
    const pressing = focus === "control" && (key === "Space" || key === "Enter");
    if (typing || pressing) {
      return false;
    }
    if (this.screen === "menu" && this.singleKeys && this.pressLabel(key, press.repeat)) {
      return true;
    }
    const command = commandOf(this.screen, key, this.singleKeys);
    if (!command) {
      return false;
    }
    // A held Space scrolls an article, and stops at its end.
    const held = ["up", "down", "previousScreen", "nextScreen"].includes(command) || command === "go" && this.screen === "article" && this.ports.page.more();
    if (!press.repeat || held) {
      this.run(command);
    }
    return true;
  }

  /** Whether letters, digits and signs are keys. */
  get singleKeys(): boolean {
    return this.state.settings["single-keys"] !== false;
  }

  setCaps(caps: boolean): void {
    if (caps !== this.state.caps) {
      this.set({ caps });
    }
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
    switch (command) {
      case "goTo":
      case "help":
      case "settings":
        return this.set({ dialog: command });
      case "undo":
        return this.undo();
    }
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

  private runInArticle(command: CommandId): boolean {
    const { page } = this.ports;
    const { visit, peeks } = this.state;
    const queue = peeks.length === 0 ? visit?.reading : undefined;
    switch (command) {
      case "previousScreen":
        page.backward();
        return true;
      case "nextScreen":
        if (page.more()) {
          page.forward();
        }
        return true;
      case "up":
      case "down":
        page.line(command === "up" ? -1 : 1);
        return true;
      case "next":
        if (queue) {
          this.advanceTo(queue.at + 1);
        }
        return true;
      case "previous":
        if (queue) {
          this.goBackward();
        }
        return true;
      case "skipThread":
        if (queue) {
          this.advanceTo(reading.endOfThread(visit!), "whole");
          if (this.state.visit?.menu === visit!.menu && this.state.place.screen === "group") {
            this.say(texts.threadSkipped(reading.newlyRead(visit!, this.state.visit)), true);
          }
        }
        return true;
      case "addThread":
        if (queue) {
          const { visit: next, added } = reading.addThread(visit!);
          if (added > 0) {
            this.record(visit!, next);
          }
          this.step(next);
          this.say(texts.added(added), added > 0);
        }
        return true;
      case "quotes":
        this.toggleQuotes();
        return true;
      case "answered":
        this.showAnswered();
        return true;
      case "older":
        void this.loadOlder();
        return true;
      case "source": {
        const place = this.placeOfShown();
        if (place) {
          this.ports.open(sourcePath(place.group, place.number));
        }
        return true;
      }
    }
    return false;
  }

  private runInGroup(command: CommandId): void {
    if (this.screen === "article" && this.runInArticle(command)) {
      return;
    }
    const { visit } = this.state;
    if (command === "go") {
      return this.goOn();
    }
    switch (command) {
      case "nextGroup":
        return this.leaveTo(1);
      case "previousGroup":
        return this.leaveTo(-1);
      case "unsubscribe":
        return this.state.place.screen === "group" ? this.unsubscribe(this.state.place.group) : undefined;
      case "back":
        return this.backToMenu();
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
      case "goUnseen":
        return this.leavePage(visit, false);
      case "finishAll":
        return this.endSelection(visits.seeAll(visit));
      case "readNow":
        return visit.chosen.size > 0 ? this.read(visit, "menu") : this.say(texts.nothingSelected);
    }
  }

  // ---------- the menu of a group ----------

  private openGroup(group: string): void {
    this.set({ visit: undefined, menuProblem: "", peeks: [], charset: "", opening: false });
    const next = this.ahead.take(group);
    if (next?.menu) {
      this.begin(next.menu);
    } else {
      void this.loadMenu(group, next?.coming);
    }
  }

  private begin(menu: Menu): void {
    this.measured = false;
    this.set({ visit: visits.beginVisit(menu, this.fit) });
  }

  async loadMenu(group: string, coming?: Promise<Menu>): Promise<void> {
    this.set({ menuProblem: "" });
    try {
      const menu = await (coming ?? this.menuAfterMarks(group));
      const { place, visit } = this.state;
      if (place.screen === "group" && place.group === group && visit?.menu.group !== group) {
        this.begin(menu);
      }
    } catch (error) {
      if (!this.sessionEnded(error)) {
        this.set({ menuProblem: error instanceof ApiError && error.code === "not_found" ? texts.noSuchGroup(group) : message(error) });
      }
    }
  }

  private async menuAfterMarks(group: string): Promise<Menu> {
    await this.outbox.settled();
    return this.api.menu(group);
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
      this.step(visits.toggleRow(this.state.visit, at), false);
    }
  }

  chooseTo(at: number): void {
    if (this.state.visit) {
      this.step(visits.chooseTo(this.state.visit, at), false);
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
      this.set({ visit: { ...visit, cursor: at } });
      this.peek({ group: visit.menu.group, number: row.first.number });
    }
  }

  /** Looks at an article on the way. Nothing is marked, and "back" leads back. */
  peek(ref: ArticleRef): void {
    this.set({ peeks: [...this.state.peeks, ref] });
    void this.showArticle();
  }

  backToMenu(): void {
    const { peeks, visit } = this.state;
    if (peeks.length > 0) {
      this.set({ peeks: peeks.slice(0, -1) });
      if (this.shown) {
        void this.showArticle();
      }
    } else if (visit) {
      this.set({ visit: reading.stopReading(visit) });
    }
  }

  // ---------- an article ----------

  /** Loads the article on the screen, and goes on if it is gone. */
  async showArticle(skip = true): Promise<void> {
    const ref = this.shown!;
    this.set({ openQuotes: new Set(), older: undefined });
    const slot = await this.shelf.load(ref);
    if (skip && slot.status === "gone" && this.state.peeks.length === 0 && this.shown && refKey(this.shown) === refKey(ref)) {
      this.advanceTo(this.state.visit!.reading!.at + 1, "gone");
      this.say(texts.skippedGone(1), this.state.message?.undo);
    }
  }

  private get article(): Article | undefined {
    const slot = this.shown && this.shelf.get(this.shown);
    return slot?.status === "ready" ? slot.article : undefined;
  }

  /** The shown article's number, in this group if it is here. */
  placeOfShown(): GroupNumber | undefined {
    const { shown, article } = this;
    if (shown && "number" in shown) {
      return shown;
    }
    const { place } = this.state;
    return article?.groups.find(({ group }) => place.screen === "group" && group === place.group) ?? article?.groups[0];
  }

  toggleQuote(at: number): void {
    const openQuotes = new Set(this.state.openQuotes);
    if (!openQuotes.delete(at)) {
      openQuotes.add(at);
    }
    this.set({ openQuotes });
  }

  private toggleQuotes(): void {
    const long = blocksOf(this.article?.parts ?? []).flatMap((block, at) => (block.kind === "quote" && block.long ? [at] : []));
    this.set({ openQuotes: new Set(this.state.openQuotes.size > 0 ? [] : long) });
  }

  showAnswered(): void {
    const { article } = this;
    const answers = article?.answers;
    if (answers && answers.groups.length > 0) {
      const group = this.placeOfShown()?.group;
      this.peek(answers.groups.find((place) => place.group === group) ?? { messageId: answers.messageId });
    } else if (article) {
      this.say(texts.noAnswered);
    }
  }

  setCharset(charset: string): void {
    this.set({ charset });
    void this.showArticle();
  }

  /** Lists what the menu does not have of the thread: what was read before. */
  async loadOlder(): Promise<void> {
    const { visit } = this.state;
    if (this.state.older) {
      return this.set({ older: undefined });
    }
    const place = this.placeOfShown();
    const key = this.shown && refKey(this.shown);
    if (!visit || !place || place.group !== visit.menu.group) {
      return this.say(texts.noOlder);
    }
    try {
      await this.outbox.settled();
      const { threads } = await this.api.menu(place.group, true);
      const thread = threads.find(({ articles }) => articles.some(({ number }) => number === place.number));
      const older = (thread?.articles ?? []).filter(({ number }) => number !== place.number && visit.marks.get(number) !== "unread" && visit.marks.get(number) !== "selected");
      if (this.shown && refKey(this.shown) === key) {
        this.set({ older });
        if (older.length === 0) {
          this.say(texts.noOlder);
        }
      }
    } catch (error) {
      if (!this.sessionEnded(error)) {
        this.say(message(error));
      }
    }
  }

  /** The view has drawn or scrolled an article. */
  scrolled(): void {
    const more = this.ports.page.more();
    if (more !== this.state.more) {
      this.set({ more });
    }
  }

  slot(ref: ArticleRef): Slot | undefined {
    return this.shelf.get(ref);
  }

  // ---------- going on ----------

  /** What the main button says. */
  get goText(): string {
    const { visit, peeks, more } = this.state;
    switch (this.screen) {
      case "all":
        return texts.myGroups;
      case "groups": {
        const next = this.newsAfter(undefined);
        return next ? texts.startWith(next) : texts.lookForNews;
      }
      case "article": {
        const { at, queue, then } = visit?.reading ?? { at: 0, queue: [], then: "menu" };
        return more ? texts.readOn : peeks.length > 0 ? this.backText : at + 1 >= queue.length && then === "menu" ? texts.backToMenu
          : at + 1 < queue.length ? texts.nextArticle : this.leavingText;
      }
      case "menu":
        return !visit ? this.leavingText : !visits.isLastPage(visit) ? texts.nextPage
          : visit.chosen.size > 0 ? texts.read(visits.chosenThreads(visit)) : this.leavingText;
    }
  }

  /** What "back" leads to. */
  get backText(): string {
    const { peeks, visit } = this.state;
    return peeks.length > (visit?.reading ? 0 : 1) ? texts.backToArticle : texts.backToMenu;
  }

  private get leavingText(): string {
    const { place } = this.state;
    const next = this.newsAfter(place.screen === "group" ? place.group : undefined);
    return next ? texts.nextGroupIs(next) : texts.finish;
  }

  goOn(): void {
    const { visit, peeks } = this.state;
    switch (this.screen) {
      case "all":
        return this.go({ screen: "groups" });
      case "groups":
        return this.startRound();
      case "menu":
        return visit ? this.leavePage(visit, true) : this.leaveTo(1);
      case "article":
        if (this.ports.page.more()) {
          return this.ports.page.forward();
        }
        // Space never passes an article that the reader could not see.
        switch (this.shelf.get(this.shown!)?.status) {
          case "failed":
            return void this.showArticle();
          case "loading":
          case undefined:
            return;
        }
        return peeks.length > 0 ? this.backToMenu() : this.advanceTo(visit!.reading!.at + 1);
    }
  }

  private startRound(): void {
    const next = this.newsAfter(undefined);
    if (next) {
      return this.go({ screen: "group", group: next });
    }
    this.left.clear();
    void this.refreshGroups();
  }

  private leavePage(visit: Visit, see: boolean): void {
    if (visits.isLastPage(visit)) {
      this.endSelection(see ? visits.seePage(visit) : visit);
    } else {
      const next = visits.nextPage(visit, see);
      if (see) {
        this.record(visit, next);
      }
      this.turnPage(next);
    }
  }

  private endSelection(visit: Visit): void {
    if (visit.chosen.size > 0) {
      this.read(visit, "finish");
    } else {
      this.finish(visit);
    }
  }

  private read(visit: Visit, then: "finish" | "menu"): void {
    const next = reading.startReading(visit, then);
    if (then === "finish") {
      this.record(this.state.visit!, next); // The last page was passed over.
    }
    this.set({ visit: next });
    this.arriveAt(0);
  }

  private isGone(number: number): boolean {
    return this.shelf.get(this.refOf(number))?.status === "gone";
  }

  /** Shows the article at this place of the queue, or the next one that is there. */
  private arriveAt(at: number): void {
    const { queue } = this.state.visit!.reading!;
    let to = at;
    while (to < queue.length && this.isGone(queue[to]!)) {
      to++;
    }
    if (to > at) {
      this.advanceTo(to, "gone");
      this.say(texts.skippedGone(to - at), this.state.message?.undo);
    } else {
      const { thread, threads, article, articles } = reading.readingPlace(this.state.visit!);
      this.announce(texts.readingPlace(thread, threads, article, articles));
      void this.showArticle();
    }
  }

  /**
   * Goes on in the queue and marks what lies between as read. An article
   * that did not load stays unread, unless the reader skips the `whole` rest.
   */
  private advanceTo(to: number, why: "read" | "whole" | "gone" = "read"): void {
    const before = this.state.visit!;
    const { queue, at } = before.reading!;
    const unseen = why === "whole" ? [] : queue.slice(at, to).filter((number) => !["ready", "gone"].includes(this.shelf.get(this.refOf(number))?.status ?? ""));
    const visit = reading.advance(before, to, new Set(unseen));
    if (!reading.isOver(visit)) {
      // Skipping what is gone is no action of the reader.
      if (why !== "gone") {
        this.record(before, visit);
      }
      this.step(visit);
      this.arriveAt(to);
    } else if (visit.reading!.then === "menu") {
      const menu = reading.stopReading(visit);
      this.record(before, menu);
      this.step(menu);
    } else {
      this.finish(visit);
    }
  }

  private goBackward(): void {
    let visit = this.state.visit!;
    do {
      visit = reading.goBack(visit);
    } while (visit.reading!.at > 0 && this.isGone(reading.currentArticle(visit)!));
    if (visit.reading!.at !== this.state.visit!.reading!.at && !this.isGone(reading.currentArticle(visit)!)) {
      this.set({ visit });
      this.arriveAt(visit.reading!.at);
    }
  }

  /** Takes a step within the group, and sends the marks that it changes. */
  private step(visit: Visit, urgent = true): void {
    const before = this.state.visit!;
    this.set({ visit });
    this.sendMarks(before, visit, changedMarks(visit.menu.group, before.marks, visit.marks), urgent);
  }

  /** Finishes the group and goes to the next one with news. */
  private finish(visit: Visit): void {
    const before = this.state.visit!;
    const after = reading.finishVisit(visit, this.state.settings["keep-passed-over"] !== true);
    const { group } = after.menu;
    this.record(before, after);
    this.set({ visit: after });
    this.sendMarks(before, after, reading.finishBatch(before, after));
    const marked = reading.newlyRead(before, after);
    const next = this.leave(group);
    this.go(next ? { screen: "group", group: next } : { screen: "groups" });
    if (marked > 0) {
      this.say(texts.markedRead(group, marked), true);
    }
  }

  private sendMarks(before: Visit, after: Visit, batch: Batch | undefined, urgent = true): void {
    if (!batch) {
      return;
    }
    this.outbox.push(batch, urgent);
    const { group } = after.menu;
    this.ahead.drop([group]);
    const unread = this.unreadIn(group);
    if (unread !== undefined) {
      this.setCounts(new Map([[group, batch.finish ? reading.unreadCount(after) : Math.max(0, unread - reading.newlyRead(before, after))]]));
    }
  }

  // ---------- loading ahead ----------

  private looking = false;
  private readonly cleared = new Set<string>();

  /**
   * gonn counts an article as unread that was cancelled. A group with nothing
   * but these would be a menu without rows, so it is finished unseen.
   */
  private menuArrived(menu: Menu): void {
    const { group, through, threads, hidden, olderUnread } = menu;
    const key = `${group}/${through}`;
    if (threads.length === 0 && hidden === 0 && olderUnread === 0 && !this.cleared.has(key)) {
      this.cleared.add(key);
      const visit = visits.beginVisit(menu, this.fit);
      this.sendMarks(visit, visit, reading.finishBatch(visit, visit));
    }
  }

  /** Marks in one group have changed articles that are in these groups too. */
  private crosspostsChanged(groups: readonly string[]): void {
    this.ahead.drop(groups);
    const { visit } = this.state;
    if (visit && groups.includes(visit.menu.group)) {
      void this.freshen(visit);
    }
  }

  /** Takes over what became read elsewhere, without moving a row. */
  private async freshen(asked: Visit): Promise<void> {
    const { group } = asked.menu;
    try {
      const menu = await this.menuAfterMarks(group);
      const { visit } = this.state;
      if (visit?.menu === asked.menu) {
        this.set({ visit: withVanished(visit, asked, menu) });
      }
    } catch (error) {
      this.sessionEnded(error); // Without an answer the rows stay as they are.
    }
  }

  // ---------- the connection ----------

  private probe: ReturnType<typeof setTimeout> | undefined;
  private probeWait = 0;

  /** Whether marks wait because gonn does not take them now. */
  get marksWait(): boolean {
    return this.outbox.stuck && !this.outbox.empty;
  }

  private disconnected(): void {
    if (!this.state.offline) {
      this.set({ offline: true });
    }
    if (this.probe === undefined) {
      this.probeWait = Math.min(longestProbe, this.probeWait === 0 ? firstProbe : this.probeWait * 2);
      this.probe = setTimeout(() => this.tryAgain(), this.probeWait);
    }
  }

  /** Asks whether the connection is back. */
  tryAgain(): void {
    clearTimeout(this.probe);
    this.probe = undefined;
    if (this.state.phase === "starting") {
      void this.start();
    } else if (this.state.phase === "in") {
      this.outbox.flush();
      this.api.session().catch((error: unknown) => this.sessionEnded(error));
    }
  }

  private connected(): void {
    if (!this.state.offline) {
      return;
    }
    clearTimeout(this.probe);
    this.probe = undefined;
    this.probeWait = 0;
    this.set({ offline: false });
    if (this.state.phase !== "in") {
      return;
    }
    // Others may have read meanwhile, and answers to marks may be lost.
    this.ahead.drop();
    this.shelf.forgetFailed();
    this.outbox.flush();
    const { visit, place } = this.state;
    if (this.shown && !this.shelf.get(this.shown)) {
      void this.showArticle();
    }
    if (visit) {
      void this.freshen(visit);
    } else if (place.screen === "group" && this.state.menuProblem) {
      void this.loadMenu(place.group);
    }
    void this.refreshGroups();
    if (place.screen === "all" && !this.state.all) {
      void this.loadAll();
    }
    this.announce(texts.connectionBack);
  }

  /** The page is hidden, and perhaps never shown again: nothing waits for a better time. */
  hidden(): void {
    this.outbox.flush();
  }

  /** The page closes. */
  closing(): void {
    this.outbox.close();
  }

  // ---------- undo ----------

  private actions: Action[] = [];

  private record(before?: Visit, after?: Visit, more: Pick<Action, "edit" | "group"> = {}): void {
    this.actions.push({ ...(before && after ? { before, after } : {}), ...more });
    if (this.actions.length > undoable) {
      this.actions.shift();
    }
  }

  undo(): void {
    const action = this.actions.pop();
    if (!action) {
      return this.say(texts.nothingToUndo);
    }
    const { before, after, edit, group } = action;
    let unread = 0;
    if (edit) {
      void this.edit(edit, group);
    }
    if (before && after) {
      const name = before.menu.group;
      const { visit, known } = takeBack(this.state.visit, before, after);
      this.left.delete(name);
      const place: Place = { screen: "group", group: name };
      if (!samePlace(place, this.state.place)) {
        this.ports.address.write(hashOf(place));
      }
      this.set({ place, visit, menuProblem: "", peeks: [], opening: false, cursor: undefined, charset: this.state.visit?.menu === before.menu ? this.state.charset : "" });
      const now = { ...visit, marks: known };
      this.sendMarks(now, visit, changedMarks(name, known, visit.marks));
      unread = -reading.newlyRead(now, visit);
      if (visit.reading) {
        void this.showArticle(false);
      }
    } else if (group) {
      this.set({ cursor: group.name });
    }
    this.say(group ? texts.subscribedAgain(group.name) : texts.undone(unread));
  }

  // ---------- from group to group ----------

  /** Groups that were left with unread articles, and how many. Only more than these are news. */
  private readonly left = new Map<string, number>();

  private unreadIn(group: string): number | undefined {
    return this.state.groups?.groups.find(({ name }) => name === group)?.unread;
  }

  private setCounts(counts: ReadonlyMap<string, number>): void {
    const { groups } = this.state;
    if (groups) {
      this.set({ groups: { ...groups, groups: groups.groups.map((group) => ({ ...group, unread: counts.get(group.name) ?? group.unread })) } });
    }
  }

  hasNews({ name, unread }: Group): boolean {
    return unread > (this.left.get(name) ?? 0);
  }

  /** The groups after this one, and then those before it. */
  private groupsAfter(group: string | undefined): readonly Group[] {
    const groups = this.state.groups?.groups ?? [];
    const at = groups.findIndex(({ name }) => name === group);
    return [...groups.slice(at + 1), ...groups.slice(0, Math.max(0, at))];
  }

  private newsAfter(group: string | undefined): string | undefined {
    return this.groupsAfter(group).find((other) => this.hasNews(other))?.name;
  }

  /** Notes what stays unread in a group, and returns the next one with news. */
  private leave(group: string): string | undefined {
    this.left.set(group, this.unreadIn(group) ?? 0);
    return this.newsAfter(group);
  }

  /** Goes to the next or previous group with unread articles. Nothing more is marked. */
  private leaveTo(by: 1 | -1): void {
    const { place } = this.state;
    const group = place.screen === "group" ? place.group : undefined;
    const others = this.groupsAfter(group).filter(({ unread }) => unread > 0);
    const next = others[by > 0 ? 0 : others.length - 1]?.name;
    if (next === undefined) {
      return this.say(texts.noOtherGroup);
    }
    if (group !== undefined) {
      this.leave(group);
    }
    this.go({ screen: "group", group: next });
  }

  closeDialog(): void {
    this.set({ dialog: undefined });
  }

  changeSetting(name: "keep-passed-over" | "single-keys", value: boolean): void {
    this.save({ [name]: value });
  }

  // ---------- groups ----------

  private async refreshGroups(): Promise<void> {
    if (this.edits.length > 0) {
      return; // It ends with a refresh of its own.
    }
    try {
      await this.outbox.settled(); // Or the counts would be older than the marks.
      const groups = await this.api.groups();
      if (this.edits.length === 0) {
        this.set({ groups });
      }
    } catch (error) {
      // Without a connection the line at the top says so, and this message would hide the one with "Undo".
      if (!this.sessionEnded(error) && !this.state.offline) {
        this.say(message(error));
      }
    }
  }

  private async loadAll(): Promise<void> {
    try {
      const all = await this.api.allGroups();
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
    const { visit, place } = this.state;
    const open = place.screen === "group" ? visit : undefined;
    this.record(open, open, { edit: restoring(names, name), group: this.state.groups!.groups[at]! });
    const next = place.screen === "group" ? this.leave(name) : undefined;
    void this.edit({ kind: "remove", name });
    if (this.state.place.screen === "group") {
      this.go(next ? { screen: "group", group: next } : { screen: "groups" });
    }
    this.say(texts.unsubscribed(name), true);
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

  private async edit(edit: Edit, added?: Omit<Group, "unread"> & { readonly unread?: number }): Promise<void> {
    const { groups } = this.state;
    if (!groups) {
      return;
    }
    const known = new Map(groups.groups.map((group) => [group.name, group]));
    if (added) {
      known.set(added.name, { name: added.name, description: added.description, posting: added.posting, unread: added.unread ?? 0 });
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
        return await this.api.subscribe({ version: present.version, groups: applyEdit(present.groups, edit) });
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
    this.api.saveSettings(changes).catch((error: unknown) => this.sessionEnded(error));
  }
}

/** The same calls, which also tell whether gonn could be reached. */
function watched(api: Api, reached: () => void, missed: () => void): Api {
  const watch = (call: (...args: never[]) => Promise<unknown>) => async (...args: never[]) => {
    try {
      const answer = await call(...args);
      reached();
      return answer;
    } catch (error) {
      if (error instanceof ApiError) {
        (error.offline ? missed : reached)();
      }
      throw error;
    }
  };
  return Object.fromEntries(Object.entries(api).map(([name, call]) => [name, watch(call as (...args: never[]) => Promise<unknown>)])) as unknown as Api;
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
