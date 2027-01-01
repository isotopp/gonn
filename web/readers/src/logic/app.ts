// What the app does, without Preact and DOM. Views show `state` and call the
// methods. What a browser has to offer comes in through the ports.

import { Ahead, articlesAhead, withVanished } from "./ahead";
import { ApiError, sourcePath, type Api, type Article, type ArticleState, type Group, type GroupList, type GroupNumber, type KnownGroup, type Menu, type Rule, type Session, type Settings } from "./api";
import { blocksOf, headerOf } from "./article";
import * as catchup from "./catchup";
import type { Asking, CatchUp, ChoiceId } from "./catchup";
import * as finding from "./find";
import { commandOf, type CommandId, type ScreenName } from "./commands";
import { applyEdit, findGroups, moveBy, restoring, type Edit } from "./groups";
import { keyName, type KeyPress } from "./keys";
import * as intro from "./intro";
import type { Intro } from "./intro";
import * as later from "./later";
import type { Later } from "./later";
import { Line } from "./line";
import { changedMarks, type Batch } from "./marks";
import { Outbox } from "./outbox";
import * as reading from "./reading";
import { hashOf, placeOf, samePlace, type Place } from "./place";
import { isRecalled, recallOf, restore, type Recalled } from "./recall";
import { itemsOf, titleOf, placed, type Popup, type PopupAt, type PopupItem } from "./popup";
import { refKey, Shelf, type ArticleRef, type Slot } from "./shelf";
import * as rules from "./rules";
import type { Draft } from "./rules";
import * as searching from "./search";
import type { Asked, Searching } from "./search";
import { signatureLack, tidySignature } from "./signature";
import { SubscriptionQueue } from "./subscriptions";
import { texts } from "./texts";
import { markTree, toggleFold, treeAt, type Tree } from "./tree";
import { takeBack, undoable, withMarks, type Action, type Change } from "./undo";
import * as visits from "./visit";
import type { Visit } from "./visit";
import * as write from "./write";
import type { DraftStore, Writing } from "./write";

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
  /** The group that the keys work on, in both lists of groups, or the row in the list of what is kept for later. */
  readonly cursor: string | undefined;
  /** The open group, once its menu is here. */
  readonly visit: Visit | undefined;
  /** The group has very many unread articles, and the reader is asked what to show. */
  readonly asking: Asking | undefined;
  /** One decision for each group. */
  readonly catchUp: CatchUp;
  /** Why the menu of the place is not here. */
  readonly menuProblem: string;
  /** Articles looked at on the way, over the menu or the article read. The last one shows. */
  readonly peeks: readonly ArticleRef[];
  /** The character set the reader chose for this group, or "". */
  readonly charset: string;
  /** The quotations that were opened, by their place in the article. */
  readonly openQuotes: ReadonlySet<number>;
  /** The thread of the article, if the reader wants to see it. */
  readonly tree: Tree | undefined;
  /** Whether the article goes on below the screen. */
  readonly more: boolean;
  /** Whether the last request found no connection. */
  readonly offline: boolean;
  /** Whether Caps Lock is on, as far as the last key or click told. */
  readonly caps: boolean;
  readonly dialog: "goTo" | "help" | "settings" | "logout" | "popup" | "rule" | "cancel" | undefined;
  /** What the open menu of a row is for, with the dialog `popup`. */
  readonly popup: Popup | undefined;
  /** The introduction, until the reader has seen it. */
  readonly intro: Intro | undefined;
  /** The text that the reader writes, or that waits. */
  readonly writing: Writing | undefined;
  /** The rule that the dialog `rule` is about. */
  readonly draft: Draft | undefined;
  /** The rules of the reader, once they were needed. */
  readonly rules: readonly Rule[] | undefined;
  readonly rulesProblem: string;
  /** Whether the window is as narrow as a phone. Labels and long names of buttons need room. */
  readonly narrow: boolean;
  /** What a key began that the label of a thread has to follow. */
  readonly awaiting: "open" | "later" | undefined;
  /** The articles kept for later in all groups, once they were asked for. */
  readonly later: Later | undefined;
  /** Why they are not here, or not the present ones. */
  readonly laterProblem: string;
  /** The search over all groups, and what it found. */
  readonly searching: Searching;
  /** All groups of the account, once they were asked for. */
  readonly all: readonly KnownGroup[] | undefined;
  readonly filter: string;
  /** Shown for some seconds. `id` tells a repeated text from the first. */
  readonly message: { readonly id: number; readonly text: string; readonly undo: boolean } | undefined;
  /** For a screen reader only. */
  readonly announcement: { readonly id: number; readonly text: string } | undefined;
}

/** Where the focus is when a key is pressed. `filter` is the field above the list of all groups. */
export type Focus = "filter" | "field" | "control" | "page";

export interface Ports {
  readonly api: Api;
  /**
   * The part of the address behind the path, with its #. `write` makes a new
   * entry of the history; `remember` keeps a value with the present one, and
   * `recall` gives it back after the page was loaded again. `replace` changes
   * the present entry, and `back` leaves it for the one before.
   */
  readonly address: { read(): string; write(hash: string): void; replace(hash: string): void; back(): void; remember(state: unknown): void; recall(): unknown };
  /** Opens an address of gonn in a new tab. */
  open(url: string): void;
  /** Opens a mailto: address in the mail program. */
  mail(url: string): void;
  readonly drafts: DraftStore;
  /** The part of the page that scrolls. */
  readonly page: { more(): boolean; forward(): void; backward(): boolean; line(by: 1 | -1): void };
  /** Whether the message has the focus or the pointer. */
  onMessage(): boolean;
  readonly sleep: (milliseconds: number) => Promise<void>;
}

/** All that belongs to one login. The next one gets everything new. */
export interface Mine {
  readonly line: Line;
  readonly api: Api;
  readonly shelf: Shelf;
  readonly outbox: Outbox;
  readonly ahead: Ahead;
  readonly subscriptions: SubscriptionQueue;
  /** Groups that were left with unread articles, and how many. Only more than these are news. */
  readonly left: Map<string, number>;
  readonly actions: Action[];
  /** How each group was last, for undo. Kept while an action is about the group. */
  readonly last: Map<string, Visit>;
  /** The groups where the reader said what to show of very many articles. */
  readonly answered: Set<string>;
  /** The empty menus whose numbers were cleared. */
  readonly cleared: Set<string>;
  /** The finished groups whose count is still to be compared with gonn's. */
  readonly finished: Map<string, Visit>;
  /** The subjects of threads by the Message-ID that a rule names. */
  readonly subjects: Map<string, string>;
  /** Whether the browser could not keep the text of the reader. */
  draftLost: boolean;
  /** Counts changes of rules, so that an older menu is not taken for the newest. */
  ruleTurn: number;
  /** Whether a rule changed while another screen than the menu was open. */
  rulesMoved: boolean;
  /** The open group, if its menu is to be loaded again once its marks are in. */
  stale: string | undefined;
  /** What is asked for the search, to give it up. */
  asked: Asked;
  /** Settings that gonn does not have yet. */
  unsaved: Settings;
  saving: Promise<void> | undefined;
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
  asking: undefined,
  catchUp: { choices: {}, busy: undefined },
  menuProblem: "",
  peeks: [],
  charset: "",
  openQuotes: new Set(),
  tree: undefined,
  more: false,
  dialog: undefined,
  popup: undefined,
  intro: undefined,
  writing: undefined,
  draft: undefined,
  rules: undefined,
  rulesProblem: "",
  narrow: false,
  awaiting: undefined,
  later: undefined,
  laterProblem: "",
  searching: searching.notSearching,
  all: undefined,
  filter: "",
  message: undefined,
  announcement: undefined,
};

/** More rows than this in the list of all groups help nobody. */
export const shownGroups = 200;
/** So many steps back are known. */
const trailLength = 50;
const messageTime = 8_000;
/** How long a message stays after the pointer or the focus has left it, at most. */
const messageRest = 2_000;
const settingsWait = 30_000;
const firstProbe = 2_000;
const longestProbe = 30_000;

export class App {
  state: State = initial;
  private readonly listeners = new Set<() => void>();

  mine: Mine;

  constructor(readonly ports: Ports) {
    this.mine = this.newLogin();
  }

  private newLogin(): Mine {
    const line = new Line(this.ports.api, {
      reached: () => this.connected(),
      missed: () => this.disconnected(),
      otherUser: ({ username }) => void this.otherUser(username),
      session: (session) => {
        if (this.state.phase === "in") {
          this.set({ session });
          if (!this.state.writing?.busy) {
            write.followIdentity(this);
          }
        }
      },
    }, this.ports.sleep);
    const { api } = line;
    const shelf = new Shelf(api, (error) => {
      if (!this.sessionEnded(error)) {
        this.set({});
      }
    });
    return {
      line, api, shelf,
      outbox: new Outbox((marks, closing) => api.marks(marks, closing), {
        answered: (answer, waiting, group) => {
          const counts = new Map(answer.groups.filter(({ name }) => !waiting.has(name)).map(({ name, unread }) => [name, unread]));
          this.setCounts(counts);
          this.crosspostsChanged(answer.groups.map(({ name }) => name).filter((name) => name !== group));
          this.compare(group, counts.get(group));
        },
        refused: ({ group }, error) => this.say(texts.marksRefused(group, message(error))),
        sessionEnded: (error) => void this.sessionEnded(error),
        changed: () => {
          this.set({});
          if (this.mine.stale !== undefined) {
            void this.freshen();
          }
        },
      }),
      ahead: new Ahead(shelf, {
        possible: () => this.state.phase === "in" && !this.state.offline,
        articles: () => {
          const { place, visit, later } = this.state;
          return place.screen === "search" ? searching.articlesAhead(this) : place.screen === "later" ? later?.articles.slice(later.at ?? 0, (later.at ?? 0) + 10) ?? [] : visit ? articlesAhead(visit).map((number) => this.refOf(number)) : [];
        },
        group: () => {
          const { place, visit } = this.state;
          const next = place.screen === "groups" ? this.newsAfter(undefined) : place.screen === "group" && visit ? this.newsAfter(place.group) : undefined;
          return next !== undefined && this.hasTooMany(next) ? undefined : next;
        },
        loadMenu: (group) => this.menuAfterMarks(group),
        arrived: (menu) => this.menuArrived(menu),
      }),
      subscriptions: new SubscriptionQueue((list) => api.subscribe(list), {
        done: () => void this.refreshGroups(),
        refused: (error) => this.say(texts.subscriptionFailed(error.code === "not_found" ? texts.groupGone : message(error))),
        sessionEnded: (error) => void this.sessionEnded(error),
      }),
      left: new Map(), actions: [], last: new Map(), answered: new Set(), cleared: new Set(), finished: new Map(), subjects: new Map(), ruleTurn: 0, rulesMoved: false, draftLost: false, stale: undefined, asked: {}, unsaved: {}, saving: undefined,
    };
  }

  get screen(): ScreenName {
    const { place, writing } = this.state;
    if (writing?.open) {
      return "write";
    }
    if (place.screen !== "group" && place.screen !== "later" && place.screen !== "search") {
      return place.screen;
    }
    return this.shown ? "article" : place.screen === "group" ? "menu" : place.screen === "search" && place.thread ? "thread" : place.screen;
  }

  /** The article on the screen. */
  get shown(): ArticleRef | undefined {
    const { peeks, visit, place, later } = this.state;
    if (peeks.length > 0) {
      return this.withCharset(peeks[peeks.length - 1]!);
    }
    if (place.screen === "later") {
      const article = later?.at === undefined ? undefined : later.articles[later.at];
      return article && this.withCharset({ group: article.group, number: article.number });
    }
    if (place.screen === "search") {
      return place.open && this.withCharset(place.open);
    }
    const number = visit && reading.currentArticle(visit);
    return number === undefined ? undefined : this.refOf(number);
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

  set(changes: Partial<State>): void {
    this.state = { ...this.state, ...changes };
    if (changes.visit) {
      this.mine.last.set(changes.visit.menu.group, changes.visit);
    }
    const step = intro.next(this);
    if (step === "done") {
      return this.skipIntro();
    }
    if (step) {
      this.state = { ...this.state, intro: step };
    }
    this.rememberPlace();
    for (const listener of this.listeners) {
      listener();
    }
    if (!this.looking) {
      this.looking = true;
      queueMicrotask(() => {
        this.looking = false;
        this.mine.ahead.look();
      });
    }
  }

  // ---------- login ----------

  async start(): Promise<void> {
    const recalled = this.ports.address.recall();
    this.recalled = isRecalled(recalled) ? recalled : undefined;
    this.set({ phase: "starting", problem: "", place: placeOf(this.ports.address.read()) });
    try {
      await this.enter(await this.mine.api.session());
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
      const { api, line } = this.mine;
      const session = await api.login(username, password);
      // Nothing of one user may be seen or marked by the next one.
      const lost = line.username !== undefined && line.username !== session.username && this.renew();
      await this.enter(session);
      if (lost) {
        this.say(texts.lost);
      }
    } catch (error) {
      this.set({ phase: "login", login: { ...this.state.login, busy: false, error: loginError(error), username } });
    }
  }

  /** Logs out. If something would be lost with it, the reader is asked first, unless he is `sure`. */
  async logout(sure = false): Promise<void> {
    const { api, outbox, subscriptions } = this.mine;
    this.closeDialog();
    if (!sure) {
      await Promise.all([outbox.settled(), subscriptions.settled(), this.mine.saving]);
      if (this.unsent || this.hasDraft) {
        return this.set({ dialog: "logout" });
      }
    }
    try {
      await api.logout();
    } catch (error) {
      if (!(error instanceof ApiError && error.code === "no_session")) {
        this.say(texts.logoutFailed);
        return;
      }
    }
    this.renew();
    this.set({ phase: "login" });
  }

  /** Whether something that the reader did waits for a better time or a login. */
  get unsent(): boolean {
    const { outbox, subscriptions, unsaved, saving } = this.mine;
    return this.mine.draftLost || outbox.waiting || !subscriptions.empty || (!saving && Object.keys(unsaved).some((name) => name !== "motd-seen"));
  }

  /**
   * Ends the login on this page. Its answers that are still on their way
   * are dropped, and so is what it did not send. Returns whether that was
   * anything.
   */
  private renew(): boolean {
    const lost = this.unsent || this.hasDraft || !this.mine.outbox.empty;
    write.forgetDraft(this);
    searching.stop(this);
    this.mine.line.end();
    this.mine = this.newLogin();
    this.mine.line.away = this.away;
    clearTimeout(this.messageTimer);
    clearTimeout(this.probe);
    this.probe = undefined;
    this.probeWait = 0;
    this.returned = 0;
    this.state = { ...initial, caps: this.state.caps, narrow: this.state.narrow };
    this.trail = [];
    this.ports.address.write(hashOf(initial.place));
    return lost;
  }

  /** Somebody logged in as another user in another tab, and the tabs of a browser share the session. */
  private async otherUser(username: string): Promise<void> {
    const lost = this.renew();
    await this.start();
    if (this.state.phase === "in") {
      this.say(`${texts.otherUser(username)}${lost ? ` ${texts.lost}` : ""}`);
    }
  }

  private async enter(session: Session): Promise<void> {
    const { api, line, shelf, outbox, subscriptions } = this.mine;
    line.trust(session.username);
    const back = this.state.groups !== undefined;
    if (!back) {
      const [settings, groups] = await Promise.all([api.settings(), api.groups()]);
      this.set({ settings, groups, place: placeOf(this.ports.address.read()), intro: settings["seen-intro"] === true ? undefined : { step: 0 } });
      if (groups.groups.length === 0 && this.state.place.screen === "groups") {
        this.go({ screen: "all" });
      }
    }
    write.restoreDraft(this, session.username);
    const motd = session.motd?.trim() || undefined;
    this.set({
      phase: "in",
      problem: "",
      login: { ...initial.login },
      session,
      motd: motd && digest(motd) !== this.state.settings["motd-seen"] ? motd : undefined,
    });
    write.followIdentity(this);
    shelf.forgetFailed();
    outbox.resume();
    subscriptions.resume();
    void this.sendSettings();
    this.arrived(back ? "back" : "fresh");
    this.showMissing();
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

  /** Tells why something failed, unless a new login is the answer. */
  failed(error: unknown, tell: (text: string) => void = (text) => this.say(text)): void {
    if (!this.sessionEnded(error)) {
      tell(message(error));
    }
  }

  // ---------- places ----------

  /** Goes where the reader wants. What he passed over in the open group is marked then. */
  go(place: Place, instead = false): void {
    write.closeWriting(this);
    if (!samePlace(place, this.state.place)) {
      const told = this.leaveMenu();
      this.move(place, instead);
      told?.();
    }
  }

  /** The addresses below the present one in the browser's history, as far as this page wrote them. */
  private trail: readonly string[] = [];

  /** Makes a new entry of the history. */
  private newEntry(hash: string): void {
    this.trail = [...this.trail.slice(1 - trailLength), this.ports.address.read()];
    this.ports.address.write(hash);
  }

  /**
   * Goes back to the place that the reader came from. The browser does it if
   * it can, so that its own back button does not lead here again.
   */
  goBack(place: Place): void {
    const before = this.trail.at(-1);
    if (before !== undefined && samePlace(placeOf(before), place)) {
      write.closeWriting(this);
      this.ports.address.back();
    } else {
      this.go(place);
    }
  }

  /** `instead` leaves no entry of the present place in the history. */
  private move(place: Place, instead = false): void {
    if (samePlace(place, this.state.place)) {
      return;
    }
    if (this.motd !== undefined) {
      this.closeMotd();
    }
    this.set({ place });
    if (instead) {
      this.ports.address.replace(hashOf(place));
    } else {
      this.newEntry(hashOf(place));
    }
    this.arrived();
  }

  /** The address was changed, by the browser's back button or by hand. */
  addressChanged(): void {
    write.closeWriting(this);
    const hash = this.ports.address.read();
    const returns = ["all", "rules"].includes(this.state.place.screen) && this.trail.at(-1) === hash;
    this.trail = this.trail.at(-1) === hash ? this.trail.slice(0, -1) : [];
    const place = placeOf(hash);
    if (!samePlace(place, this.state.place)) {
      const told = this.leaveMenu();
      this.set({ place });
      this.arrived(returns ? "back" : undefined);
      if (returns) {
        this.showMissing();
      }
      told?.();
    }
  }

  /** Loads what a place needs, unless it is still there: after a login, or after a look at the list of all groups or of the rules. */
  private arrived(login?: "fresh" | "back"): void {
    if (this.state.phase !== "in") {
      return;
    }
    this.set({ cursor: undefined });
    if (this.state.place.screen !== "search") {
      searching.stop(this);
    }
    switch (this.state.place.screen) {
      case "search":
        searching.arriveSearch(this, this.state.place, login);
        break;
      case "groups":
        if (login !== "fresh") {
          void this.refreshGroups();
        }
        break;
      case "all":
        void this.loadAll();
        break;
      case "later":
        if (login !== "back" || !this.state.later) {
          later.closeLater(this);
          this.set({ visit: undefined, peeks: [], charset: "" });
          void later.loadLater(this);
        }
        break;
      case "rules":
        void rules.loadRules(this);
        break;
      case "catchUp":
        if (!login && this.state.catchUp.busy === undefined) {
          this.decideAll("leave");
        }
        if (login !== "fresh") {
          void this.refreshGroups();
        }
        break;
      case "group":
        if (login !== "back" || this.state.visit?.menu.group !== this.state.place.group) {
          this.openGroup(this.state.place.group);
        } else {
          rules.followLate(this);
        }
        break;
    }
  }

  // ---------- messages ----------

  private messageId = 0;
  private messageTimer: ReturnType<typeof setTimeout> | undefined;

  say(text: string, undo = false): void {
    clearTimeout(this.messageTimer);
    this.set({ message: { id: ++this.messageId, text, undo } });
    this.messageTimer = setTimeout(() => this.endMessage(), messageTime);
  }

  private endMessage(): void {
    if (this.ports.onMessage()) {
      this.messageTimer = setTimeout(() => this.endMessage(), messageRest);
    } else {
      this.set({ message: undefined });
    }
  }

  announce(text: string): void {
    this.set({ announcement: { id: ++this.messageId, text } });
  }

  // ---------- keys ----------

  /** Takes a key, and returns whether the browser shall leave it alone. */
  press(press: KeyPress, focus: Focus): boolean {
    const key = keyName(press);
    if (key === undefined || this.state.phase !== "in" || this.state.dialog) {
      return false;
    }
    const typing = focus === "field" || (focus === "filter" && !["ArrowDown", "Escape", "Enter"].includes(key));
    const pressing = focus === "control" && (key === "Space" || key === "Enter");
    if (typing || pressing) {
      return false;
    }
    if (focus === "filter" && this.screen === "menu" && key !== "Escape") {
      this.seeFound();
      return true;
    }
    if (this.screen === "menu" && this.singleKeys && this.pressLabel(key, press.repeat)) {
      return true;
    }
    if (focus === "filter" && this.screen === "search") {
      // Enter sends the form, and Escape without a row leaves it.
      if (key === "Enter" || searching.toRows(this) || key !== "Escape") {
        return key !== "Enter";
      }
    }
    const command = commandOf(this.screen, key, this.singleKeys, this.state.narrow);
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

  setNarrow(narrow: boolean): void {
    if (narrow !== this.state.narrow) {
      this.set({ narrow });
    }
  }

  /** Takes a label, also the one after "(" or L. */
  private pressLabel(key: string, repeat: boolean): boolean {
    const { visit, awaiting } = this.state;
    const at = key.length === 1 ? visits.labels.indexOf(key) : -1;
    if (!awaiting) {
      if (at >= 0 && !repeat) {
        this.toggleRow(at);
      }
      return at >= 0;
    }
    if (key === "Shift") {
      return false;
    }
    if (repeat) {
      return true; // The first key is still held.
    }
    this.set({ awaiting: undefined });
    // The same key again stands for the row of the cursor.
    const row = visit && key === { open: "(", later: "L" }[awaiting] ? visit.cursor : at;
    if (row >= 0) {
      if (awaiting === "open") {
        this.openRow(row, true);
      } else {
        this.keepRow(row);
      }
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
      case "logout":
        return void this.logout();
      case "laterList":
        return this.go({ screen: "later" });
      case "findGroups":
        return this.findGroups();
      case "search":
        return searching.startSearch(this);
      case "rules":
        return this.go({ screen: "rules" });
      case "catchUp":
        return this.go({ screen: "catchUp" });
      case "closeWriting":
        return write.closeWriting(this);
      case "discard":
        return write.discardWriting(this);
      case "newThread":
        return this.newThread();
      case "intro":
        return this.showIntro();
    }
    if (this.screen === "write") {
      return command === "go" ? void this.post() : undefined;
    }
    if (this.screen === "later") {
      return this.runInLater(command);
    }
    if (this.screen === "search" || this.screen === "thread") {
      return searching.runInSearch(this, command);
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
      case "rowMenu": {
        const name = cursor ?? this.groupNames[0];
        return name === undefined ? undefined : this.openPopup({ kind: "group", name });
      }
      case "back":
        return this.leaveList();
      case "rule":
        return this.newRule();
      case "myGroups":
        return this.go({ screen: "groups" });
    }
  }

  private runInLater(command: CommandId): void {
    const { cursor } = this.state;
    const at = this.state.later?.articles.findIndex((article) => later.keyOf(article) === cursor) ?? -1;
    switch (command) {
      case "go":
        return this.goOn();
      case "up":
        return this.moveCursor(-1);
      case "down":
        return this.moveCursor(1);
      case "open":
        return later.openLater(this, Math.max(0, at));
      case "later":
        return later.releaseLater(this, Math.max(0, at));
      case "rowMenu":
        return this.openPopup({ kind: "later", at: Math.max(0, at) });
      case "rule": {
        const article = this.state.later?.articles[Math.max(0, at)];
        return article && void rules.ruleOfArticle(this, article);
      }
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
        if (this.inLater) {
          later.advanceLater(this);
        } else if (this.inSearch) {
          searching.advance(this, 1);
        } else if (queue) {
          this.advanceTo(queue.at + 1);
        }
        return true;
      case "previous":
        if (this.inLater) {
          later.previousLater(this);
        } else if (this.inSearch) {
          searching.advance(this, -1);
        } else if (queue) {
          this.goBackward();
        }
        return true;
      case "later":
        this.keepShown();
        return true;
      case "rule":
        this.ruleOfShown();
        return true;
      case "followUp":
      case "mailAuthor":
      case "cancelArticle":
        this.answerShown(command);
        return true;
      case "skipThread":
        if (queue) {
          this.advanceTo(reading.endOfThread(visit!), "whole");
          if (this.state.visit?.menu === visit!.menu && this.state.place.screen === "group") {
            this.say(texts.articlesMarked(reading.newlyRead(visit!, this.state.visit)), true);
          }
        }
        return true;
      case "addThread":
        if (queue) {
          const { visit: next, added } = reading.addThread(visit!);
          if (added > 0) {
            this.record({ before: visit!, after: next });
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
      case "thread":
        searching.openThread(this);
        return true;
      case "tree":
        void this.toggleTree();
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
      if (command === "goUnseen" && this.state.asking) {
        return void catchup.answer(this);
      }
      return command === "up" || command === "down" ? catchup.move(this, command === "up" ? -1 : 1) : undefined;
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
      case "rowMenu":
        return this.openPopup({ kind: "row", at: visit.cursor });
      case "rule":
        return this.makeRuleOf(visit.cursor);
      case "find":
        return this.find(visit.found?.query ?? "");
      case "chooseFound":
        return this.chooseFound();
      case "endFind":
        return this.set({ visit: finding.endFind(visit) });
      case "hiddenThreads":
        return void this.toggleHidden();
      case "openLabel":
        return this.state.narrow ? undefined : this.set({ awaiting: "open" });
      case "later":
        return this.singleKeys && !this.state.narrow ? this.set({ awaiting: "later" }) : this.keepRow(visit.cursor);
      case "previousPage":
        return this.turnPage(visits.previousPage(visit));
      case "nextPageUnseen":
        return this.turnPage(visits.nextPage(visit, false));
      case "goUnseen":
        return this.leavePage(visit, false);
      case "finishAll":
        return visit.found ? this.say(texts.endFindFirst) : this.endSelection(visits.seeAll(visit));
      case "readNow":
        return visit.chosen.size > 0 ? this.read(visit, "menu") : this.say(texts.nothingSelected);
    }
  }

  // ---------- the menu of a group ----------

  private openGroup(group: string): void {
    this.set({ visit: undefined, asking: undefined, menuProblem: "", peeks: [], charset: "", awaiting: undefined });
    if (this.hasTooMany(group)) {
      return this.set({ asking: { group, unread: this.unreadIn(group)!, choice: "all", busy: false } });
    }
    this.showGroup(group);
  }

  private hasTooMany(group: string): boolean {
    return (this.unreadIn(group) ?? 0) > catchup.tooMany && !this.mine.answered.has(group);
  }

  /** Shows the menu of the group, without a question. */
  showGroup(group: string): void {
    this.set({ asking: undefined });
    const next = this.mine.ahead.take(group);
    if (next?.menu) {
      this.begin(next.menu);
    } else {
      void this.loadMenu(group, next?.coming);
    }
  }

  /** All of the group was marked read, so the next one follows. */
  leaveRead(group: string): void {
    const next = this.leave(group);
    this.set({ asking: undefined });
    this.move(next ? { screen: "group", group: next } : { screen: "groups" });
  }

  chooseCatchUp(choice: ChoiceId): void {
    const { asking } = this.state;
    if (asking && !asking.busy) {
      this.set({ asking: { ...asking, choice } });
    }
  }

  /** The groups that need a decision. */
  get catchUpGroups(): readonly Group[] {
    return (this.state.groups?.groups ?? []).filter(({ name, unread }) => unread > 0 || this.state.catchUp.busy === name);
  }

  decide(group: string, choice: ChoiceId | "leave"): void {
    const { [group]: _, ...others } = this.state.catchUp.choices;
    this.set({ catchUp: { ...this.state.catchUp, choices: choice === "leave" ? others : { ...others, [group]: choice } } });
  }

  decideAll(choice: ChoiceId | "leave"): void {
    this.set({ catchUp: { ...this.state.catchUp, choices: choice === "leave" ? {} : Object.fromEntries(this.catchUpGroups.map(({ name }) => [name, choice])) } });
  }

  /** How many of the groups have a decision. */
  get decided(): number {
    return this.catchUpGroups.filter(({ name }) => this.state.catchUp.choices[name]).length;
  }

  private begin(menu: Menu): void {
    this.measured = false;
    const visit = visits.beginVisit(menu, this.fit);
    const { recalled } = this;
    this.recalled = undefined; // Only for the first menu after a load.
    const placed = recalled && restore(visit, recalled);
    this.set({ visit: placed ?? visit });
    this.nameRules();
    if (placed?.reading) {
      this.arriveAt(placed.reading.at);
    }
  }

  /** The place in the group that the history entry keeps, from the page before a load. */
  private recalled: Recalled | undefined;

  /** What the history entry has now. */
  private remembered: Pick<Visit, "starts" | "seen" | "open"> & { reading?: Visit["reading"] } | undefined;

  /** Keeps the page of the menu and the article on the screen with the history entry, when they change. */
  private rememberPlace(): void {
    const { visit, place, phase } = this.state;
    if (phase === "in" && place.screen === "search") {
      return this.rememberHits(place);
    }
    if (phase !== "in" || place.screen !== "group" || visit?.menu.group !== place.group) {
      return;
    }
    const was = this.remembered;
    if (was && was.starts === visit.starts && was.seen === visit.seen && was.open === visit.open && was.reading === visit.reading) {
      return;
    }
    this.remembered = { starts: visit.starts, seen: visit.seen, open: visit.open, reading: visit.reading };
    this.ports.address.remember(recallOf(visit) ?? null);
  }

  private rememberedHits = "";

  /** Keeps the row of the cursor among the hits. */
  private rememberHits(place: Place): void {
    const { address } = this.ports;
    const recall = searching.recallOf(this);
    const now = JSON.stringify([hashOf(place), recall]);
    // The place changes a moment before the address does.
    if (recall && now !== this.rememberedHits && samePlace(placeOf(address.read()), place)) {
      this.rememberedHits = now;
      address.remember(recall);
    }
  }

  /** Rules that were made on another device have no name here yet. */
  private nameRules(): void {
    const known = new Set(this.state.rules?.map(({ id }) => id));
    if ([...this.state.visit!.rules.why.values()].some(({ rule }) => rule !== undefined && !known.has(rule))) {
      void rules.loadRules(this);
    }
  }

  /** Shows what rules hide, or leaves it out. The menu begins anew, with what is chosen. */
  private async toggleHidden(): Promise<void> {
    const asked = this.state.visit!;
    const { group } = asked.menu;
    if (asked.found) {
      return this.say(texts.endFindFirst);
    }
    const show = !asked.showHidden;
    if (show && asked.rules.hidden.size === 0) {
      return this.say(texts.noHidden);
    }
    try {
      const { api, outbox } = this.mine;
      await outbox.settled();
      if (outbox.holds(group)) {
        return this.say(this.state.offline ? texts.hiddenOffline : texts.marksWait); // gonn's menu would lack them.
      }
      const menu = await api.menu(group, { hidden: show });
      const { visit } = this.state;
      if (visit?.menu !== asked.menu || visit.reading || visit.found) {
        return;
      }
      const next = visits.carryOver(visits.beginVisit(menu, this.fit, show), visit);
      this.set({ visit: next });
      if (this.state.popup && !this.popupTitle) {
        this.closeDialog(); // Its row is on another page now.
      }
      this.nameRules();
      this.announce(show ? texts.hidden(visits.hiddenThreads(next)) : texts.leaveOutHidden);
    } catch (error) {
      this.failed(error);
    }
  }

  // ---------- writing ----------

  /** Whether the reader may post in the group where he is, as far as that is known. */
  /** Whether the buttons above an article are icons without names and keys. A phone has no room for more, and no keys. */
  get iconButtons(): boolean {
    return this.state.narrow || this.state.settings["icon-buttons"] === true;
  }

  get mayPost(): boolean {
    const { place, groups, all } = this.state;
    const name = this.screen === "article" ? this.placeOfShown()?.group : place.screen === "group" ? place.group : undefined;
    return (groups?.groups.find((group) => group.name === name) ?? all?.find((group) => group.name === name))?.posting !== "closed";
  }

  /** Whether the article on the screen is the reader's, and can be taken back. */
  get mayCancel(): boolean {
    return this.article?.canCancel === true;
  }

  /** Whether the reader has written something that is not posted. */
  get hasDraft(): boolean {
    return write.isTouched(this.state.writing);
  }

  get draftLost(): boolean {
    return this.mine.draftLost;
  }

  /** Which of the named groups have a moderator, as far as that is known. */
  moderatedOf(names: string): readonly string[] {
    const known = [...(this.state.groups?.groups ?? []), ...(this.state.all ?? [])];
    const moderated = new Set(known.filter(({ posting }) => posting === "moderated").map(({ name }) => name));
    return names.split(/[\s,]+/).filter((name) => moderated.has(name));
  }

  private asksGroups = false;

  /** The form warns of moderated groups. Of one that is not among the reader's, only the whole list tells. */
  knowGroups(): void {
    const { writing, groups, all } = this.state;
    const mine = new Set(groups?.groups.map(({ name }) => name));
    if (writing && !all && !this.asksGroups && writing.groups.split(/[\s,]+/).some((name) => name !== "" && !mine.has(name))) {
      this.asksGroups = true;
      this.mine.api.allGroups().then((all) => this.set({ all })).catch((error: unknown) => this.failed(error, () => undefined)).finally(() => (this.asksGroups = false));
    }
  }

  private newThread(): void {
    const { place } = this.state;
    const group = this.screen === "article" ? this.placeOfShown()?.group : place.screen === "group" ? place.group : undefined;
    if (group !== undefined) {
      return this.mayPost ? write.newThread(this, group) : this.say(texts.mayNotPost);
    }
  }

  private answerShown(command: "followUp" | "mailAuthor" | "cancelArticle"): void {
    const { article } = this;
    if (!article) {
      return this.say(texts.notLoaded);
    }
    switch (command) {
      case "followUp":
        return this.mayPost ? write.followUp(this, article) : this.say(texts.mayNotPost);
      case "mailAuthor": {
        const url = write.mailOf(article);
        return url === undefined ? this.say(texts.noMail) : this.ports.mail(url);
      }
      case "cancelArticle":
        return this.mayCancel ? this.set({ dialog: "cancel" }) : this.say(texts.notMine);
    }
  }

  changeWriting(changes: Parameters<typeof write.changeWriting>[1]): void {
    write.changeWriting(this, changes);
  }

  closeWriting(): void {
    write.closeWriting(this);
  }

  /** Shows the text that waits. */
  goOnWriting(): void {
    write.goOnWriting(this);
  }

  discardWriting(): void {
    write.discardWriting(this);
  }

  draftChanged(): void {
    write.draftChanged(this);
  }

  post(): Promise<void> {
    return write.post(this);
  }

  async cancelArticle(): Promise<void> {
    if (this.article) {
      await write.cancelArticle(this, this.article);
    }
  }

  // ---------- rules ----------

  /** Asks for a rule about the thread of a row. */
  makeRuleOf(at: number): void {
    const { visit } = this.state;
    const row = visit && visits.rowsOf(visit)[at];
    if (row) {
      const { group } = visit.menu;
      rules.openRule(this, { group, root: row.source.root, subject: row.source.subject, from: row.first.from, article: { group, number: row.first.number } });
    }
  }

  private ruleOfShown(): void {
    const shown = this.shown!;
    const { visit } = this.state;
    const found = visit && "number" in shown && shown.group === visit.menu.group ? reading.find(visit, shown.number) : undefined;
    const { article } = this;
    const group = this.placeOfShown()?.group;
    if (found) {
      rules.openRule(this, { group: visit!.menu.group, root: found.thread.root, subject: found.thread.subject, from: found.article.from, article: shown });
    } else if (article && group !== undefined) {
      rules.openRule(this, { group, root: rules.rootOf(article), subject: headerOf(article.headers, "Subject"), from: headerOf(article.headers, "From"), article: shown });
    }
  }

  /** Asks for a rule of what the reader types. */
  newRule(): void {
    this.set({ dialog: "rule", draft: rules.emptyDraft() });
  }

  editRule(rule: Rule): void {
    this.set({ dialog: "rule", draft: rules.draftOfRule(rule, this.nameOf(rule) ?? "") });
  }

  changeDraft(changes: Partial<Pick<Draft, "effect" | "field" | "where" | "groups" | "days" | "typed">>): void {
    const { draft } = this.state;
    if (draft && !draft.busy) {
      this.set({ draft: { ...draft, ...changes } });
    }
  }

  makeRule(): Promise<void> {
    return rules.makeRule(this);
  }

  async deleteRule(rule = this.state.draft?.rule): Promise<void> {
    if (rule) {
      await rules.deleteRule(this, rule);
    }
  }

  private nameOf({ field, value }: Rule): string | undefined {
    return field !== "thread" ? value : this.state.visit?.menu.threads.find(({ root }) => root === value)?.subject ?? (this.mine.subjects.get(value) || undefined);
  }

  /** A rule in words. */
  ruleText(id: number): string {
    const rule = this.state.rules?.find((other) => other.id === id);
    return rule ? rules.textOf(rule, this.nameOf(rule)) : texts.ruleGone;
  }

  async loadMenu(group: string, coming?: Promise<Menu>): Promise<void> {
    this.set({ menuProblem: "" });
    try {
      const menu = await (coming ?? this.menuAfterMarks(group));
      this.menuArrived(menu);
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
    const { api, outbox } = this.mine;
    await outbox.settled();
    return api.menu(group);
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

  // ---------- finding ----------

  /** Shows the threads that match while the reader types. */
  find(query: string): void {
    const { visit } = this.state;
    if (visit) {
      this.measured = false; // The field takes room from the rows.
      this.set({ visit: finding.find(visit, query) });
    }
  }

  /** The reader has typed, and wants the rows. */
  seeFound(): void {
    const { visit } = this.state;
    if (visit?.found) {
      this.set({ visit: { ...visit, found: { ...visit.found, typing: false } } });
    }
  }

  /** Whether all that was found is chosen. */
  get allFoundChosen(): boolean {
    const { visit } = this.state;
    const numbers = visit ? finding.foundNumbers(visit) : [];
    return numbers.length > 0 && numbers.every((number) => visit!.chosen.has(number));
  }

  chooseFound(): void {
    const { visit } = this.state;
    if (!visit?.found) {
      return this.say(texts.nothingFound);
    }
    const on = !this.allFoundChosen;
    const next = visits.choose(visit, finding.foundNumbers(visit), on);
    const changed = Math.abs(next.chosen.size - visit.chosen.size);
    if (changed > 0) {
      this.record({ before: visit, after: next });
      this.step(next);
      this.say((on ? texts.articlesSelected : texts.articlesReleased)(changed), true);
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

  /** Marks what a row stands for. */
  markRow(at: number, state: "read" | "unread"): void {
    const { visit } = this.state;
    const row = visit && visits.rowsOf(visit)[at];
    if (row) {
      const next = { ...visits.markNumbers(visit, row.numbers, state), cursor: at };
      this.record({ before: visit, after: next });
      this.step(next);
      this.say((state === "read" ? texts.articlesMarked : texts.markedUnread)(row.numbers.length), true);
    }
  }

  /** Keeps what a row stands for, or releases it if all of it is kept. */
  keepRow(at: number): void {
    const { visit } = this.state;
    const row = visit && visits.rowsOf(visit)[at];
    if (row) {
      const next = { ...visits.markNumbers(visit, row.numbers, row.allLater ? "unread" : "later"), cursor: at };
      this.record({ before: visit, after: next });
      this.step(next);
      this.say((row.allLater ? texts.released : texts.kept)(row.numbers.length), true);
    }
  }

  /**
   * Keeps the article on the screen. One that is read in its turn makes room
   * for the next one, and one that is only looked at stays.
   */
  private keepShown(): void {
    const { visit, peeks, place } = this.state;
    if (this.inLater) {
      return later.advanceLater(this, true);
    }
    const hit = this.inSearch ? searching.rowsOf(this)[searching.atOf(this)] : undefined;
    if (hit) {
      return searching.keepRow(this, later.keyOf(hit)); // It stays on the screen, like one that is only looked at.
    }
    if (peeks.length === 0 && !this.inSearch) {
      this.advanceTo(visit!.reading!.at + 1, "later");
      return this.say(texts.kept(1), true);
    }
    const at = this.placeOfShown();
    if (!at) {
      return;
    }
    if (visit && place.screen === "group" && place.group === at.group) {
      // Nobody knows whether one that the menu does not have was read. Undo must not claim that.
      const before = visit.marks.has(at.number) ? visit : { ...visit, marks: new Map([...visit.marks, [at.number, "unread" as const]]) };
      const on = before.marks.get(at.number) !== "later";
      const after = visits.markNumbers(before, [at.number], on ? "later" : "unread");
      this.set({ visit: before });
      this.record({ before, after });
      this.step(after);
      return this.say((on ? texts.kept : texts.released)(1), true);
    }
    // Nobody knows here whether it was read. Undo must not claim that.
    const changes = [{ group: at.group, before: new Map([[at.number, "unread" as const]]), after: new Map([[at.number, "later" as const]]) }];
    this.record({ changes });
    this.mark(changes);
    this.say(texts.kept(1), true);
  }

  /** Whether an article of the list of what is kept for later is on the screen. */
  private get inLater(): boolean {
    return this.state.place.screen === "later" && this.state.peeks.length === 0 && this.state.later?.at !== undefined;
  }

  /** Whether an article that a search found, or one of its thread, is on the screen. */
  private get inSearch(): boolean {
    const { place, peeks } = this.state;
    return place.screen === "search" && peeks.length === 0 && place.open !== undefined;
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
    } else if (this.inLater) {
      later.closeLater(this);
    } else if (this.inSearch) {
      searching.goUp(this);
    } else if (visit) {
      this.set({ visit: reading.stopReading(visit) });
    }
  }

  // ---------- an article ----------

  /** Loads the article on the screen, and goes on if it is gone. */
  async showArticle(skip = true): Promise<void> {
    const ref = this.shown!;
    this.set({ openQuotes: new Set() });
    void this.followTree();
    const slot = await this.mine.shelf.load(ref);
    if (!("number" in ref) && this.shown && refKey(this.shown) === refKey(ref)) {
      void this.followTree(); // Only the article tells where it is.
    }
    this.pickedIsHere();
    if (this.inSearch) {
      if (slot.status === "ready" && refKey(this.shown!) === refKey(ref)) {
        searching.wasOpened(this);
      }
      return;
    }
    if (skip && slot.status === "gone" && this.state.peeks.length === 0 && !this.inLater && this.shown && refKey(this.shown) === refKey(ref)) {
      this.advanceTo(this.state.visit!.reading!.at + 1, "gone");
      this.say(texts.skippedGone(1), this.state.message?.undo);
    }
  }

  get article(): Article | undefined {
    const slot = this.shown && this.mine.shelf.get(this.shown);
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

  /** Shows the thread of the article as a tree, or closes it. */
  async toggleTree(): Promise<void> {
    if (this.state.tree) {
      return this.set({ tree: undefined });
    }
    const place = this.placeOfShown();
    const tree = place && await this.loadTree(place);
    if (tree && tree.articles.length > 1) {
      this.set({ tree });
    } else if (tree || !place) {
      this.say(texts.noTree);
    }
  }

  /** The tree at an article. Nothing if the reader went on meanwhile, or if it failed, which he is told. */
  private async loadTree({ group, number }: GroupNumber): Promise<Tree | undefined> {
    const key = this.shown && refKey(this.shown);
    try {
      const { api, outbox } = this.mine;
      await outbox.settled();
      const { threads } = await api.menu(group, { all: true });
      if (!this.shown || refKey(this.shown) !== key) {
        return undefined;
      }
      // The marks here are newer than those that gonn has.
      const { visit } = this.state;
      const tree = { group, threads, marks: new Map(visit?.menu.group === group ? visit.marks : []), folded: new Set<number>() };
      return treeAt(tree, number) ?? { ...tree, at: number, articles: [] };
    } catch (error) {
      if (!this.sessionEnded(error)) {
        this.say(message(error));
      }
      return undefined;
    }
  }

  /** The open tree goes with the reader to the article on the screen. */
  private async followTree(): Promise<void> {
    const { tree } = this.state;
    if (!tree) {
      return;
    }
    const place = this.placeOfShown();
    const here = place && (place.group === tree.group ? treeAt(tree, place.number) : undefined);
    this.set({ tree: here ?? { ...tree, articles: [] } });
    if (place && !here) {
      const loaded = await this.loadTree(place);
      if (loaded && this.state.tree) {
        this.set({ tree: loaded });
      }
    }
  }

  private markTree(group: string, marks: ReadonlyMap<number, ArticleState>): void {
    const { tree } = this.state;
    if (tree?.group === group) {
      this.set({ tree: markTree(tree, marks) });
    }
  }

  /** The article that was chosen in the tree. It is read as soon as it is here. */
  private picked: GroupNumber | undefined;

  /** What was chosen in the tree, among the articles on the way. */
  private readonly picks = new WeakSet<ArticleRef>();

  /** Reads an article of the tree. However many follow each other, "back" leads to the one before them. */
  readInTree(number: number): void {
    const { tree, peeks } = this.state;
    if (!tree) {
      return;
    }
    const last = peeks.at(-1);
    if (last && this.picks.has(last)) {
      this.set({ peeks: peeks.slice(0, -1) });
    }
    this.picked = { group: tree.group, number };
    const { shown } = this;
    if (shown && "number" in shown && shown.group === tree.group && shown.number === number) {
      void this.showArticle(); // It is the one before them.
    } else {
      this.picks.add(this.picked);
      this.peek(this.picked);
    }
  }

  private pickedIsHere(): void {
    const { picked, shown } = this;
    if (!picked || !shown || !("number" in shown) || shown.group !== picked.group || shown.number !== picked.number || this.slot(shown)?.status !== "ready") {
      return;
    }
    this.picked = undefined;
    const { group, number } = picked;
    const { visit, place, tree } = this.state;
    const inVisit = visit && place.screen === "group" && place.group === group ? visit : undefined;
    const state = inVisit?.marks.get(number) ?? tree?.articles.find((article) => article.number === number)?.state;
    if (state !== "unread" && state !== "selected") {
      return; // What is kept for later stays so.
    }
    if (inVisit) {
      // The menu may not have it.
      const before = inVisit.marks.has(number) ? inVisit : { ...inVisit, marks: new Map([...inVisit.marks, [number, state]]) };
      const after = reading.dropAhead(visits.markNumbers(before, [number], "read"), number);
      this.set({ visit: before });
      this.record({ before, after });
      return this.step(after);
    }
    const changes = [{ group, before: new Map([[number, state]]), after: new Map([[number, "read" as const]]) }];
    this.record({ changes });
    this.mark(changes);
  }

  /** Folds what is below an article of the tree, or unfolds it. */
  toggleFold(number: number): void {
    const { tree } = this.state;
    if (tree) {
      this.set({ tree: toggleFold(tree, number) });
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
    return this.mine.shelf.get(ref);
  }

  // ---------- going on ----------

  /** What the main button says. */
  get goText(): string {
    const { visit, peeks, more } = this.state;
    switch (this.screen) {
      case "write": {
        const { busy, again } = this.state.writing!;
        return busy ? texts.posting : again ? texts.postAgain : texts.post;
      }
      case "all":
      case "rules":
        return texts.myGroups;
      case "search":
      case "thread":
        return searching.goText(this);
      case "catchUp":
        return this.state.catchUp.busy !== undefined ? texts.catchUpBusy(this.state.catchUp.busy) : this.decided > 0 ? texts.catchUpDo(this.decided) : texts.myGroups;
      case "later": {
        const kept = this.state.later?.articles.length ?? 0;
        return kept > 0 ? texts.readArticles(kept) : texts.myGroups;
      }
      case "groups": {
        const next = this.newsAfter(undefined);
        return next ? texts.startWith(next) : texts.lookForNews;
      }
      case "article": {
        if (this.inLater && !more) {
          return this.state.later!.at! + 1 < this.state.later!.articles.length ? texts.nextArticle : this.backText;
        }
        if (this.inSearch && !more) {
          return searching.hasNext(this) ? texts.nextArticle : this.backText;
        }
        const { at, queue, then } = visit?.reading ?? { at: 0, queue: [], then: "menu" };
        return more ? texts.readOn : peeks.length > 0 ? this.backText : at + 1 >= queue.length && then === "menu" ? texts.backToMenu
          : at + 1 < queue.length ? texts.nextArticle : this.leavingText;
      }
      case "menu":
        return this.state.asking && !visit ? (this.state.asking.busy ? texts.starting : texts.choices[this.state.asking.choice]) : !visit ? (this.state.menuProblem ? texts.tryAgain : texts.starting) : !visits.isLastPage(visit) ? texts.nextPage : visit.found ? texts.endFind
          : visit.chosen.size > 0 ? texts.read(visits.chosenThreads(visit)) : this.leavingText;
    }
  }

  /** What to say when no group has news. */
  get done(): string | undefined {
    const groups = this.state.groups?.groups ?? [];
    const left = groups.reduce((sum, { unread }) => sum + unread, 0);
    return groups.length === 0 || groups.some((group) => this.hasNews(group)) ? undefined : left > 0 ? texts.keptUnread(left) : texts.doneText;
  }

  private announceDone(): void {
    if (this.done !== undefined) {
      this.announce(`${texts.done} ${this.done}`);
    }
  }

  /** What "back" leads to. */
  get backText(): string {
    const { peeks, visit, place, later } = this.state;
    const listed = place.screen === "later" ? later?.at !== undefined : place.screen === "search" ? place.open : visit?.reading;
    return peeks.length > (listed ? 0 : 1) ? texts.backToArticle : place.screen === "search" ? searching.backText(this) : place.screen === "later" ? texts.backToList : texts.backToMenu;
  }

  private get leavingText(): string {
    const { place } = this.state;
    const next = this.newsAfter(place.screen === "group" ? place.group : undefined);
    return next ? texts.nextGroupIs(next) : texts.finish;
  }

  goOn(): void {
    const { visit, peeks } = this.state;
    switch (this.screen) {
      case "write":
        return void this.post();
      case "all":
      case "rules":
        return this.go({ screen: "groups" });
      case "search":
      case "thread":
        return searching.goOn(this);
      case "catchUp":
        return this.state.catchUp.busy !== undefined ? undefined : this.decided > 0 ? void catchup.doAll(this, this.catchUpGroups) : this.go({ screen: "groups" });
      case "later": {
        const { articles } = this.state.later ?? { articles: [] };
        const at = articles.findIndex((article) => later.keyOf(article) === this.state.cursor);
        return articles.length > 0 ? later.openLater(this, Math.max(0, at)) : this.go({ screen: "groups" });
      }
      case "groups":
        return this.startRound();
      case "menu":
        // Space never passes a menu that the reader could not see.
        if (visit) {
          this.leavePage(visit, true);
        } else if (this.state.asking) {
          void catchup.answer(this);
        } else if (this.state.menuProblem && this.state.place.screen === "group") {
          void this.loadMenu(this.state.place.group);
        }
        return;
      case "article":
        if (this.ports.page.more()) {
          return this.ports.page.forward();
        }
        // Space never passes an article that the reader could not see.
        switch (this.mine.shelf.get(this.shown!)?.status) {
          case "failed":
            return void this.showArticle();
          case "loading":
          case undefined:
            return;
        }
        return peeks.length > 0 ? this.backToMenu() : this.inLater ? later.advanceLater(this) : this.inSearch ? searching.advance(this, 1) : this.advanceTo(visit!.reading!.at + 1);
    }
  }

  private startRound(): void {
    const next = this.newsAfter(undefined);
    if (next) {
      return this.go({ screen: "group", group: next });
    }
    this.mine.left.clear();
    void this.refreshGroups().then(() => this.announceDone());
  }

  private leavePage(visit: Visit, see: boolean): void {
    if (visit.found) {
      return visits.isLastPage(visit) ? this.set({ visit: finding.endFind(visit) }) : this.turnPage(visits.nextPage(visit, false));
    }
    if (visits.isLastPage(visit)) {
      this.endSelection(see ? visits.seePage(visit) : visit);
    } else {
      const next = visits.nextPage(visit, see);
      if (see) {
        this.record({ before: visit, after: next });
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
      this.record({ before: this.state.visit!, after: next }); // The last page was passed over.
    }
    this.set({ visit: next });
    this.arriveAt(0);
  }

  private isGone(number: number): boolean {
    return this.mine.shelf.get(this.refOf(number))?.status === "gone";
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
   * One kept for `later` stays in any case.
   */
  private advanceTo(to: number, why: "read" | "whole" | "gone" | "later" = "read"): void {
    const before = this.state.visit!;
    const { queue, at } = before.reading!;
    const unseen = why === "whole" ? [] : queue.slice(at, to).filter((number) => !["ready", "gone"].includes(this.mine.shelf.get(this.refOf(number))?.status ?? ""));
    const visit = why === "later" ? reading.advance(visits.markNumbers(before, [queue[at]!], "later"), to, new Set(queue.slice(at, to))) : reading.advance(before, to, new Set(unseen));
    if (!reading.isOver(visit)) {
      // Skipping what is gone is no action of the reader.
      if (why !== "gone") {
        this.record({ before: before, after: visit });
      }
      this.step(visit);
      this.arriveAt(to);
    } else if (visit.reading!.then === "menu") {
      const menu = reading.stopReading(visit);
      this.record({ before: before, after: menu });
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
  step(visit: Visit, urgent = true): void {
    const before = this.state.visit!;
    this.set({ visit });
    this.sendMarks(before, visit, changedMarks(visit.menu.group, before.marks, visit.marks), urgent);
  }

  /** Finishes the group and goes to the next one with news. */
  private finish(visit: Visit): void {
    const before = this.state.visit!;
    const after = reading.finishVisit(visit, this.state.settings["keep-passed-over"] !== true);
    const { group } = after.menu;
    this.record({ before: before, after: after });
    this.set({ visit: after });
    const batch = changedMarks(group, before.marks, after.marks);
    this.sendMarks(before, after, batch);
    this.mine.finished.set(group, after);
    if (!batch && !this.mine.outbox.holds(group)) {
      this.compare(group, this.unreadIn(group));
    }
    const marked = reading.newlyRead(before, after);
    const next = this.leave(group);
    this.move(next ? { screen: "group", group: next } : { screen: "groups" });
    if (marked > 0) {
      this.say(texts.markedRead(group, marked), true);
    }
    if (!next) {
      this.announceDone();
    }
  }

  /**
   * The reader leaves the group without finishing it. The pages that he
   * passed with Space are marked, but not the one on the screen. Returns what
   * tells him so, for when the next place is there.
   */
  private leaveMenu(): (() => void) | undefined {
    const { phase, place, visit, settings } = this.state;
    if (phase !== "in" || place.screen !== "group" || !visit || settings["keep-passed-over"] === true) {
      return undefined;
    }
    const whole = finding.endFind(visit);
    const after = reading.passOver(whole, !visit.reading);
    if (after === whole) {
      return undefined;
    }
    this.record({ before: visit, after: after });
    this.step(after);
    return () => this.say(texts.markedRead(place.group, reading.newlyRead(visit, after)), true);
  }

  private sendMarks(before: Visit, after: Visit, batch: Batch | undefined, urgent = true): void {
    if (!batch) {
      return;
    }
    const { group } = batch;
    this.mine.finished.delete(group);
    searching.follow(this, group, batch.marks);
    this.markTree(group, after.marks);
    this.mine.outbox.push(batch, urgent);
    this.mine.ahead.drop([group]);
    const unread = this.unreadIn(group);
    if (unread !== undefined) {
      this.setCounts(new Map([[group, Math.max(0, unread - reading.newlyRead(before, after))]]));
    }
  }

  /** Sends marks of articles that are not in the open group. */
  mark(changes: readonly Change[]): void {
    const counts = new Map<string, number>();
    const unread = (marks: Change["before"]) => [...marks.values()].filter((state) => state !== "read").length;
    for (const { group, before, after } of changes) {
      const batch = changedMarks(group, before, after);
      if (batch) {
        this.mine.finished.delete(group);
        searching.follow(this, group, batch.marks);
        this.markTree(group, after);
        this.mine.outbox.push(batch);
        this.mine.ahead.drop([group]);
        const last = this.mine.last.get(group);
        if (last) {
          this.mine.last.set(group, withMarks(last, after));
        }
        const less = unread(before) - unread(after);
        const left = this.mine.left.get(group);
        if (left !== undefined) {
          this.mine.left.set(group, Math.max(0, left - less));
        }
        counts.set(group, Math.max(0, (this.unreadIn(group) ?? 0) - less));
      }
    }
    this.setCounts(counts);
  }

  // ---------- counts that are too high ----------

  // gonn counts an article as unread that was cancelled. Only what the menu
  // had is marked when a group is finished, so these numbers stay. They are
  // cleared once a menu shows that nothing else is unread.

  /** Compares gonn's count with what the reader left in a finished group. */
  private compare(group: string, unread: number | undefined): void {
    const after = this.mine.finished.get(group);
    if (after && unread !== undefined) {
      if (unread > reading.unreadCount(after)) {
        void this.lookAgain(after, unread);
      } else {
        this.mine.finished.delete(group);
      }
    }
  }

  private async lookAgain(after: Visit, unread: number): Promise<void> {
    const { group } = after.menu;
    const { finished, left } = this.mine;
    left.set(group, unread); // No news until the menu tells.
    try {
      const menu = await this.menuAfterMarks(group);
      if (finished.get(group) !== after) {
        return; // Something was marked meanwhile, perhaps by "Undo".
      }
      finished.delete(group);
      if (isEmpty(menu)) {
        this.clear(menu);
      } else if (reading.hasMore(after, menu)) {
        left.set(group, reading.unreadCount(after));
        this.set({});
      }
    } catch (error) {
      this.sessionEnded(error);
    }
  }

  private clear({ group, through }: Menu): void {
    const { outbox, ahead } = this.mine;
    if (!outbox.holds(group)) {
      outbox.push({ group, marks: new Map(), clear: through });
      ahead.drop([group]);
      this.setCounts(new Map([[group, 0]]));
    }
  }

  // ---------- loading ahead ----------

  private looking = false;

  /** A group with nothing but cancelled articles would be a menu without rows, so it is finished unseen. */
  private menuArrived(menu: Menu): void {
    const key = `${menu.group}/${menu.through}`;
    if (isEmpty(menu) && !this.mine.cleared.has(key)) {
      this.mine.cleared.add(key);
      this.clear(menu);
    }
  }

  /** Marks in one group have changed articles that are in these groups too. */
  private crosspostsChanged(groups: readonly string[]): void {
    this.mine.ahead.drop(groups);
    const { visit } = this.state;
    if (visit && groups.includes(visit.menu.group)) {
      void this.freshen();
    }
  }

  /**
   * Takes over what became read elsewhere, without moving a row. While marks
   * of the group wait, gonn's menu is older than the one here, so that the
   * rows of an undo would look as if they were read elsewhere.
   */
  private async freshen(): Promise<void> {
    const asked = this.state.visit;
    const group = asked?.menu.group;
    this.mine.stale = group !== undefined && this.mine.outbox.holds(group) ? group : undefined;
    if (!asked || group === undefined || this.mine.stale !== undefined) {
      return;
    }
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
    return this.mine.outbox.stuck && !this.mine.outbox.empty;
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
      this.mine.outbox.flush();
      this.mine.api.session().catch((error: unknown) => this.sessionEnded(error));
    }
  }

  private returned = 0;

  private connected(): void {
    // If marks get no answer but the rest does, the connection would come
    // back with each answer. Then the next probe is early enough.
    if (!this.state.offline || Date.now() - this.returned < firstProbe) {
      return;
    }
    this.returned = Date.now();
    clearTimeout(this.probe);
    this.probe = undefined;
    this.probeWait = 0;
    this.set({ offline: false });
    if (this.state.phase !== "in") {
      return;
    }
    // Others may have read meanwhile, and answers to marks may be lost.
    this.mine.ahead.drop();
    this.mine.shelf.forgetFailed();
    this.mine.outbox.flush();
    void this.sendSettings();
    const { visit, place } = this.state;
    this.showMissing();
    if (visit) {
      void this.freshen();
    } else if (place.screen === "group" && this.state.menuProblem) {
      void this.loadMenu(place.group);
    }
    void this.refreshGroups();
    if (place.screen === "all" && !this.state.all) {
      void this.loadAll();
    }
    if (place.screen === "later" && (this.state.laterProblem || !this.state.later)) {
      void later.loadLater(this);
    }
    if (place.screen === "search") {
      searching.tryAgain(this);
    }
    this.announce(texts.connectionBack);
  }

  /** Loads the article on the screen if it failed before. */
  private showMissing(): void {
    if (this.shown && !this.mine.shelf.get(this.shown)) {
      void this.showArticle();
    }
  }

  private away = false;

  /**
   * The page is hidden, and perhaps never shown again: nothing waits for a
   * better time. Until it is shown again, another user may log in in another tab.
   */
  hidden(): void {
    this.mine.outbox.flush();
    this.away = true;
    this.mine.line.away = true;
  }

  /** The reader is back on the page. */
  shownAgain(): void {
    if (this.away) {
      this.away = false;
      this.mine.line.away = false;
      this.mine.line.doubt();
      if (this.state.phase === "in") {
        this.tryAgain();
      }
    }
  }

  /** The page closes. */
  closing(): void {
    this.mine.outbox.close();
  }

  // ---------- undo ----------

  record(action: Action): void {
    if (this.state.message?.undo) {
      this.set({ message: undefined }); // Its button would take back this action, and not what it tells.
    }
    this.mine.actions.push(action);
    if (this.mine.actions.length > undoable) {
      this.mine.actions.shift();
    }
    const { last, actions } = this.mine;
    const needed = new Set([this.state.visit?.menu.group, ...actions.map(({ before }) => before?.menu.group)]);
    [...last.keys()].filter((group) => !needed.has(group)).forEach((group) => last.delete(group));
  }

  undo(): void {
    const action = this.mine.actions.pop();
    if (!action) {
      return this.say(texts.nothingToUndo);
    }
    write.closeWriting(this);
    if (action.writing) {
      if (!write.undoDiscard(this, action.writing)) {
        this.mine.actions.push(action);
        return;
      }
    }
    if (action.rule) {
      void rules.undoRule(this, action.rule).then((again) => {
        if (again) {
          this.mine.actions.push(action);
        }
      });
    }
    const { before, after, edit, group, changes, place: there, later: list } = action;
    let unread = 0;
    if (edit) {
      this.edit(edit, group);
    }
    if (changes) {
      const back = changes.map(({ group, before, after }) => ({ group, before: after, after: before }));
      this.mark(back);
      back.forEach(({ group }) => {
        this.mine.left.delete(group);
        this.mine.answered.delete(group);
      });
      unread = changes.reduce((sum, { before, after }) => sum + [...after].filter(([number, state]) => state === "read" && before.get(number) !== "read").length, 0);
    }
    if (there) {
      if (!samePlace(there, this.state.place)) {
        this.newEntry(hashOf(there));
      }
      this.set({ place: there, visit: undefined, menuProblem: "", peeks: [], awaiting: undefined, ...(list ? { later: list } : {}) });
      if (there.screen === "group") {
        this.openGroup(there.group);
      } else if (this.shown) {
        void this.showArticle(false);
      }
    }
    if (before && after) {
      const name = before.menu.group;
      const { visit, known } = takeBack(this.mine.last.get(name) ?? after, before, after);
      this.mine.left.delete(name);
      this.mine.finished.delete(name);
      const place: Place = { screen: "group", group: name };
      if (!samePlace(place, this.state.place)) {
        this.newEntry(hashOf(place));
      }
      this.set({ place, visit, asking: undefined, menuProblem: "", peeks: [], awaiting: undefined, cursor: undefined, charset: this.state.visit?.menu === before.menu ? this.state.charset : "" });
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
    return unread > (this.mine.left.get(name) ?? 0);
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
    this.mine.left.set(group, this.unreadIn(group) ?? 0);
    return this.newsAfter(group);
  }

  /** Goes to the next or previous group with unread articles. */
  private leaveTo(by: 1 | -1): void {
    const { place } = this.state;
    const group = place.screen === "group" ? place.group : undefined;
    const others = this.groupsAfter(group).filter(({ unread }) => unread > 0);
    const next = others[by > 0 ? 0 : others.length - 1]?.name;
    if (next === undefined) {
      return this.say(texts.noOtherGroup);
    }
    const told = this.leaveMenu();
    if (group !== undefined) {
      this.leave(group);
    }
    this.move({ screen: "group", group: next });
    told?.();
  }

  closeDialog(): void {
    this.set({ dialog: undefined, popup: undefined, draft: undefined });
  }

  openPopup(popup: PopupAt): void {
    if (popup.kind === "row" && this.state.visit) {
      this.set({ visit: { ...this.state.visit, cursor: popup.at } });
    }
    this.set({ dialog: "popup", popup: placed(this, popup) });
  }

  /** Empty if what the menu is about is not on the screen any more. */
  get popupTitle(): string {
    return this.state.popup ? titleOf(this, this.state.popup) : "";
  }

  get popupItems(): readonly PopupItem[] {
    const { popup } = this.state;
    return !popup ? [] : itemsOf(this, popup).map(({ run, ...item }) => ({
      ...item,
      run: () => {
        this.closeDialog();
        run();
      },
    }));
  }

  // ---------- introduction ----------

  /** The step to show. Only a menu and an article have one. */
  get intro(): Intro["step"] | undefined {
    const { intro, visit } = this.state;
    return visit && (this.screen === "menu" || (this.screen === "article" && intro?.step === 2)) ? intro?.step : undefined;
  }

  nextStep(): void {
    const { intro, visit } = this.state;
    if (intro?.step === 0) {
      this.set({ intro: { step: 1 } });
    } else if (intro?.step === 1) {
      this.set({ intro: { step: 2, group: visit?.menu.group } });
    } else {
      this.skipIntro();
    }
  }

  /** Ends the introduction for good. The help can show it again. */
  skipIntro(): void {
    this.set({ intro: undefined });
    if (this.state.settings["seen-intro"] !== true) {
      this.save({ "seen-intro": true });
    }
  }

  private showIntro(): void {
    this.set({ intro: { step: 0 } });
    if (this.screen !== "menu") {
      this.say(texts.introLater);
    }
  }

  changeSetting(name: "keep-passed-over" | "single-keys" | "fixed-width" | "icon-buttons", value: boolean): void {
    this.save({ [name]: value });
  }

  /** Keeps the signature for the next text, or returns why it cannot. */
  changeSignature(text: string): string | undefined {
    const signature = tidySignature(text);
    const lack = signatureLack(signature);
    if (lack === undefined) {
      this.say(signature === "" ? texts.signatureNone : texts.signatureKept);
      this.save({ signature: signature === "" ? null : signature });
    }
    return lack;
  }

  // ---------- groups ----------

  private async refreshGroups(): Promise<void> {
    const { api, outbox, subscriptions } = this.mine;
    if (!subscriptions.empty) {
      return; // The last of them ends with a refresh.
    }
    try {
      await outbox.settled(); // Or the counts would be older than the marks.
      const groups = await api.groups();
      if (subscriptions.empty) {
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
      const all = await this.mine.api.allGroups();
      this.set({ all });
    } catch (error) {
      if (!this.sessionEnded(error)) {
        this.say(message(error));
      }
    }
  }

  /** Shows the list of all groups. If the reader does not have the group before him, the filter names it. */
  private findGroups(): void {
    const { place } = this.state;
    if (place.screen === "all") {
      return this.set({ cursor: undefined });
    }
    const group = this.screen === "article" ? this.placeOfShown()?.group : place.screen === "group" ? place.group : undefined;
    this.setFilter(group === undefined || this.groupNames.includes(group) ? "" : group);
    this.go({ screen: "all" });
  }

  /** Back to where the reader came from, or to his groups if this page does not know. */
  private leaveList(): void {
    const before = this.trail.at(-1);
    this.goBack(before === undefined ? { screen: "groups" } : placeOf(before));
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
    const names = this.state.place.screen === "rules" ? (this.state.rules ?? []).map(({ id }) => `${id}`) : this.state.place.screen === "later" ? (this.state.later?.articles ?? []).map(later.keyOf)
      : (all ? this.found.slice(0, shownGroups) : this.state.groups?.groups ?? []).map((group) => group.name);
    const at = this.state.cursor === undefined ? -1 : names.indexOf(this.state.cursor);
    const name = names[Math.max(0, Math.min(names.length - 1, at + by))];
    if (name !== undefined) {
      this.setCursor(name);
    }
  }

  subscribeTo(group: Pick<KnownGroup, "name" | "description" | "posting">): void {
    this.edit({ kind: "add", name: group.name }, group);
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
    this.record({ before: open, after: open, edit: restoring(names, name), group: this.state.groups!.groups[at]! });
    const next = place.screen === "group" ? this.leave(name) : undefined;
    this.edit({ kind: "remove", name });
    if (this.state.place.screen === "group") {
      this.move(next ? { screen: "group", group: next } : { screen: "groups" });
    }
    this.say(texts.unsubscribed(name), true);
  }

  moveGroup(name: string, by: -1 | 1): void {
    const edit = moveBy(this.groupNames, name, by);
    if (edit) {
      this.edit(edit);
      this.announce(texts.movedTo(name, this.groupNames.indexOf(name) + 1, this.groupNames.length));
    }
  }

  moveGroupBefore(name: string, before: string | null): void {
    this.edit({ kind: "move", name, before });
  }

  private get groupNames(): readonly string[] {
    return (this.state.groups?.groups ?? []).map((group) => group.name);
  }

  /** The list on the page changes at once. */
  private edit(edit: Edit, added?: Omit<Group, "unread"> & { readonly unread?: number }): void {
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
    if (names !== before) {
      this.set({ groups: { ...groups, groups: names.flatMap((name) => known.get(name) ?? []) } });
      this.mine.subscriptions.push(edit, { version: groups.version, groups: before });
    }
  }

  // ---------- message of the day ----------

  /** The message of the day, if it is on the screen. */
  get motd(): string | undefined {
    return this.state.place.screen === "group" ? undefined : this.state.motd;
  }

  closeMotd(): void {
    const { motd } = this;
    if (motd) {
      this.set({ motd: undefined });
      this.save({ "motd-seen": digest(motd) });
    }
  }

  // ---------- settings ----------

  private save(changes: Settings): void {
    this.set({ settings: { ...this.state.settings, ...changes } });
    this.mine.unsaved = { ...this.mine.unsaved, ...changes };
    void this.sendSettings();
  }

  /** Sends the settings that gonn does not have. Without an answer they stay for later. */
  private async sendSettings(): Promise<void> {
    const { mine } = this;
    while (!mine.saving && Object.keys(mine.unsaved).length > 0) {
      const changes = mine.unsaved;
      let failure: unknown;
      mine.saving = mine.api.saveSettings(changes).catch((error: unknown) => void (failure = error));
      await mine.saving;
      mine.saving = undefined;
      const later = failure instanceof ApiError && (failure.passing || failure.code === "no_session");
      if (!later) {
        mine.unsaved = Object.fromEntries(Object.entries(mine.unsaved).filter(([name, value]) => changes[name] !== value));
      }
      if (failure === undefined) {
        continue;
      }
      if (!this.sessionEnded(failure)) {
        // The message of the day is no setting that the reader made.
        if (Object.keys(changes).some((name) => name !== "motd-seen")) {
          this.say(later ? texts.settingWaits : texts.settingRefused(message(failure)));
        }
        if (later && !this.state.offline) {
          setTimeout(() => void this.sendSettings(), settingsWait);
        }
      }
      return;
    }
  }
}

/** Whether nothing in the group is unread, whatever the count says. */
function isEmpty({ threads, hidden, hiddenArticles, olderUnread }: Menu): boolean {
  return threads.length === 0 && hidden === 0 && hiddenArticles.length === 0 && olderUnread === 0;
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
