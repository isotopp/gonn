// The review of unknown groups: which proposal is shown, what was decided, and which one
// comes next. A decision counts only for what the page showed (internal/adminapi/unknown.go).

import type { App } from "./app";
import { differences, type Difference } from "./edit";

/** An entry of GET /unknown. */
export interface Listed {
  readonly name: string;
  readonly default: Default;
  readonly articles: number;
}

/** What gonn proposes. */
export type Default = "create" | "junk" | "junk_hierarchy";

export interface ListAnswer {
  /** Why gonn does not keep articles for unknown groups. */
  readonly not_kept?: string;
  readonly groups: readonly Listed[];
}

/** The answer of GET /unknown/{proposal} for a group that waits for a decision. */
export interface Proposal {
  readonly mark: string;
  /** For the call that creates the group. */
  readonly shown: string;
  readonly state: {
    readonly name: string;
    readonly default: Default;
    readonly reason: string;
    /** The first part of the name, or the pattern of the key if `signed_hierarchy`. */
    readonly hierarchy: string;
    readonly signed_hierarchy: boolean;
    readonly similar?: string;
    readonly moderated: boolean;
    readonly maybe_moderated: boolean;
    readonly newgroup?: {
      readonly message_id: string;
      readonly received: string;
      readonly moderated: boolean;
      readonly description?: string;
      readonly signature: { readonly state: string; readonly reason?: string; readonly key?: string };
    };
  };
  readonly seen: {
    readonly articles: number;
    readonly approved: number;
    readonly authors: number;
    readonly or_more_authors?: boolean;
    /** These are missing if only a newgroup names the group. */
    readonly first?: string;
    readonly last?: string;
    readonly message_id?: string;
    readonly subject?: string;
    readonly peers: readonly string[];
  };
}

/** The answer of GET /unknown/{proposal}/like: the proposal and all others in its hierarchy. */
export interface Like {
  readonly mark: string;
  readonly shown: string;
  readonly groups: readonly LikeGroup[];
}

export interface LikeGroup {
  readonly name: string;
  readonly moderated?: boolean;
  readonly maybe_moderated?: boolean;
  readonly similar?: string;
  readonly description?: string;
}

export type Decision = "create" | "like" | "junk" | "hierarchy" | "later";

/** The keys of gonn group unknown review. Enter takes the default. */
export const keys: Readonly<Record<string, Decision>> = { c: "create", a: "like", j: "junk", h: "hierarchy", l: "later" };

const defaults: Readonly<Record<Default, Decision>> = { create: "create", junk: "junk", junk_hierarchy: "hierarchy" };
export const defaultOf = ({ state }: Proposal): Decision => defaults[state.default];

/** Where a signed list says which groups exist, gonn decides on each group alone. */
export const offers = ({ state }: Proposal, decision: Decision) => !state.signed_hierarchy || (decision !== "like" && decision !== "hierarchy");

export interface Reviewing {
  readonly notKept: string;
  /** What is not decided yet, also what was left for later. It is undefined until it was loaded. */
  readonly list: readonly Listed[] | undefined;
  readonly later: ReadonlySet<string>;
  /** The group that is shown, or that comes next while `busy`. It is undefined if nothing is left. */
  readonly at: string | undefined;
  readonly proposal: Proposal | undefined;
  /** The groups in its hierarchy. They are loaded if the default is about them, or by findLike. */
  readonly like: Like | undefined;
  /** An answer of gonn is on its way. */
  readonly busy: boolean;
  /** Whether a decision counts. That begins a moment after the proposal is shown. */
  readonly ready: boolean;
  /** What was done last, in gonn's words. */
  readonly done: string;
  readonly error: unknown;
  /** What is different since the page showed it, if that is why nothing was done. */
  readonly changed: readonly Difference[];
  /** Rises when there is something new to look at. The focus goes there. */
  readonly arrivals: number;
}

/** So long a new proposal takes no decision, so that a key that was pressed twice does not decide on what nobody has seen. */
export const settleTime = 500;

export class Review {
  state: Reviewing = {
    notKept: "", list: undefined, later: new Set(), at: undefined, proposal: undefined, like: undefined,
    busy: true, ready: false, done: "", error: undefined, changed: [], arrivals: 0,
  };
  private readonly listeners = new Set<() => void>();
  /** What was decided here, or by somebody else. A list that was made before that can still have it. */
  private readonly settled = new Set<string>();
  /** An answer for an earlier turn comes too late. */
  private turn = 0;
  private timer: ReturnType<typeof setTimeout> | undefined;

  constructor(private readonly app: App) {}

  subscribe(listener: () => void): () => void {
    this.listeners.add(listener);
    return () => void this.listeners.delete(listener);
  }

  private set(change: Partial<Reviewing>): void {
    this.state = { ...this.state, ...change };
    for (const listener of [...this.listeners]) {
      listener();
    }
  }

  /** Begins with the group at the address, if it waits for a decision. */
  start(): Promise<void> {
    return this.begin(this.app.state.place.query["group"]);
  }

  stop(): void {
    this.turn++;
    clearTimeout(this.timer);
  }

  /** Looks for new proposals, and shows again what was left for later. */
  async again(): Promise<void> {
    if (this.state.busy) {
      return;
    }
    this.settled.clear();
    this.set({ later: new Set(), done: "" });
    await this.begin();
  }

  private async begin(name?: string): Promise<void> {
    const turn = this.wait({ error: undefined, changed: [] });
    if (await this.loadList(turn)) {
      const { list } = this.state;
      await this.show(list!.some((each) => each.name === name) ? name : this.after(""));
    }
  }

  private wait(change: Partial<Reviewing> = {}): number {
    clearTimeout(this.timer);
    this.set({ busy: true, ready: false, ...change });
    return ++this.turn;
  }

  private async loadList(turn: number): Promise<boolean> {
    try {
      const { not_kept: notKept = "", groups } = await this.app.get<ListAnswer>("/unknown");
      if (turn !== this.turn) {
        return false;
      }
      this.set({ notKept, list: groups.filter(({ name }) => !this.settled.has(name)) });
      return true;
    } catch (error) {
      if (turn === this.turn) {
        this.set({ busy: false, error });
      }
      return false;
    }
  }

  /** The first group after a name that was not left for later, or else the first of all. */
  private after(name: string): string | undefined {
    const { list = [], later } = this.state;
    const open = list.filter((each) => !later.has(each.name));
    return (open.find((each) => each.name > name) ?? open[0])?.name;
  }

  /** Shows a group that somebody chose from the list. */
  async open(name: string): Promise<void> {
    if (this.state.busy) {
      return; // A decision may be on its way.
    }
    const later = new Set(this.state.later);
    later.delete(name);
    this.set({ later, done: "" });
    await this.show(name);
  }

  /** Tries again to load what could not be loaded. */
  retry(): Promise<void> {
    const { list, at } = this.state;
    return list ? this.show(at) : this.begin(at);
  }

  /**
   * Loads a group as it is now, and shows it. If it is settled meanwhile, the next one
   * comes. `keep` is for what went wrong before that.
   */
  private async show(name: string | undefined, keep: Pick<Reviewing, "error" | "changed"> = { error: undefined, changed: [] }): Promise<void> {
    if (name === undefined) {
      this.stop();
      this.at(undefined);
      this.set({ ...keep, proposal: undefined, like: undefined, busy: false, ready: false, arrivals: this.state.arrivals + 1 });
      return;
    }
    const turn = this.wait(keep);
    this.at(name);
    try {
      const path = pathOf(name);
      const answer = await this.app.get<Proposal | { readonly settled: string }>(path);
      if (turn !== this.turn) {
        return;
      }
      if (!("state" in answer)) {
        this.drop([name]);
        this.set({ done: `${name}: nothing to decide any more, ${answer.settled}.` });
        // Who settled one may have settled many.
        if (await this.loadList(turn)) {
          await this.show(this.after(name));
        }
        return;
      }
      const like = defaultOf(answer) === "hierarchy" ? await this.app.get<Like>(`${path}/like`) : undefined;
      if (turn !== this.turn) {
        return;
      }
      this.set({ proposal: answer, like, busy: false, arrivals: this.state.arrivals + 1 });
      this.timer = setTimeout(() => this.set({ ready: true }), settleTime);
    } catch (error) {
      if (turn === this.turn) {
        // What is shown is that of another group, or no longer true.
        this.set({ proposal: undefined, like: undefined, busy: false, error: keep.error ?? error });
      }
    }
  }

  private at(name: string | undefined): void {
    this.set({ at: name });
    if ((this.app.state.place.query["group"] ?? "") !== (name ?? "")) {
      this.app.setQuery({ group: name ?? "" });
    }
  }

  private drop(names: readonly string[]): void {
    for (const name of names) {
      this.settled.add(name);
    }
    this.set({ list: this.state.list!.filter(({ name }) => !this.settled.has(name)) });
  }

  /** Loads the groups in the hierarchy for a question about them. The result says whether they are there. */
  async findLike(): Promise<boolean> {
    const { at, ready, like } = this.state;
    if (!ready || at === undefined) {
      return false;
    }
    if (like) {
      return true;
    }
    const turn = this.wait({ error: undefined, changed: [] });
    try {
      const found = await this.app.get<Like>(`${pathOf(at)}/like`);
      if (turn !== this.turn) {
        return false;
      }
      this.set({ like: found, busy: false, ready: true });
      return true;
    } catch (error) {
      if (turn === this.turn) {
        await this.show(at, { error, changed: [] });
      }
      return false;
    }
  }

  /** Forgets the groups of a question that was not answered, so that the next one is about those of then. */
  dropLike(): void {
    if (this.state.proposal && defaultOf(this.state.proposal) !== "hierarchy") {
      this.set({ like: undefined });
    }
  }

  /** Does it, and shows the next group. `moderated` is the answer for a group that may be moderated. */
  async decide(decision: Decision, moderated?: boolean): Promise<void> {
    const { ready, proposal, like } = this.state;
    if (!ready || !proposal || !offers(proposal, decision)) {
      return;
    }
    const { name } = proposal.state;
    if (decision === "later") {
      this.set({ later: new Set(this.state.later).add(name), done: `${name}: left for later.` });
      await this.show(this.after(name));
      return;
    }
    const wide = decision === "like" || decision === "hierarchy";
    if (wide && !like) {
      return; // Nobody has seen what this is about.
    }
    const turn = this.wait({ error: undefined, changed: [], done: "" });
    try {
      const path = pathOf(name);
      // gonn takes a POST only with JSON in it, so {} says that there is nothing to say.
      const { text } = await (
        decision === "create" ? this.app.change<Done>("POST", `${path}/create`, { shown: proposal.shown, ...(moderated === undefined ? {} : { moderated }) }, { mark: proposal.mark })
        : decision === "like" ? this.app.change<Done>("POST", `${path}/create-like`, { shown: like!.shown })
        : decision === "junk" ? this.app.change<Done>("POST", `${path}/junk`, {}, { mark: proposal.mark })
        : this.app.change<Done>("POST", `${path}/junk-hierarchy`, {}, { mark: like!.mark }));
      if (turn === this.turn) {
        this.drop(wide ? like!.groups.map((group) => group.name) : [name]);
        this.set({ done: briefly(text) });
        await this.show(this.after(name));
      }
    } catch (error) {
      if (turn === this.turn) {
        await this.showAgain(proposal, wide ? like : undefined, error);
      }
    }
  }

  /** After a decision that failed: shows the group as it is now, and what is different. */
  private async showAgain({ state: before }: Proposal, like: Like | undefined, error: unknown): Promise<void> {
    await this.show(before.name, { error, changed: [] });
    const { at, proposal, like: present } = this.state;
    if (at !== before.name || !proposal || this.state.error !== error) {
      return;
    }
    const changed = differences(before, proposal.state);
    if (like) {
      const now = present ?? await this.app.get<Like>(`${pathOf(at)}/like`).catch(() => undefined);
      if (now && proposal === this.state.proposal) {
        changed.push(...groupsThatDiffer(like, now));
      }
    }
    this.set({ changed });
  }
}

interface Done {
  readonly text: string;
}

/** gonn's lines on one line. Hundreds are too many for somebody who listens. */
export function briefly(text: string): string {
  const lines = text.trim().split("\n");
  return [...lines.slice(0, 3), ...(lines.length > 3 ? [`and ${(lines.length - 3).toLocaleString("en")} more`] : [])].join("; ");
}

/** The path of the calls for a proposal. */
const pathOf = (name: string) => `/unknown/${encodeURIComponent(name)}`;

function groupsThatDiffer(before: Like, now: Like): Difference[] {
  const [old, present] = [new Map(before.groups.map((group) => [group.name, group])), new Map(now.groups.map((group) => [group.name, group]))];
  return [...new Set([...old.keys(), ...present.keys()])].sort().map((name) => ({ field: name, before: wordsOf(old.get(name)), now: wordsOf(present.get(name)) }))
    .filter((each) => each.before !== each.now);
}

const wordsOf = (group: LikeGroup | undefined) => (group ? ["proposed", ...noteOf(group)].join(", ") : "");

/** What creating it with its hierarchy gives, apart from the name. */
export function noteOf({ moderated, maybe_moderated: maybe, similar, description }: LikeGroup): string[] {
  return [
    ...(moderated ? ["moderated"] : maybe ? ["moderated, since all articles are approved"] : []),
    ...(similar ? [`the site also carries ${similar}`] : []),
    ...(description ? [description] : []),
  ];
}
