// After a long time: one decision for a whole group, or one for each group.
// What a decision leaves out becomes read. Nothing is sent before the reader
// confirms, and each confirmation is one action for undo.

import { ApiError, type ArticleState, type Group } from "./api";
import type { App } from "./app";
import { texts } from "./texts";
import type { Change } from "./undo";

/** More unread articles than this in a group, and the reader is asked before the menu. */
export const tooMany = 500;

export type ChoiceId = "all" | "newest-100" | "newest-500" | "days-3" | "days-14" | "rules" | "read";
export const choices: readonly ChoiceId[] = ["all", "newest-100", "newest-500", "days-3", "days-14", "rules", "read"];

export interface Asking {
  readonly group: string;
  readonly unread: number;
  readonly choice: ChoiceId;
  readonly busy: boolean;
}

export interface CatchUp {
  /** A group without a decision stays as it is. */
  readonly choices: Readonly<Record<string, ChoiceId>>;
  /** The group whose turn it is. */
  readonly busy: string | undefined;
}

interface Done {
  readonly change: Change;
  readonly error?: unknown;
}

const size = ({ after }: Change) => after.size;

/**
 * Marks read what the choice leaves out. A menu has at most 5,000 articles,
 * so that a fuller group takes several. What the reader selected or kept for
 * later stays; only "all read" includes what he selected.
 */
async function leaveOut(app: App, group: string, choice: ChoiceId): Promise<Done> {
  const { api, outbox } = app.mine;
  const [kind, number] = choice.split("-") as [string, string | undefined];
  const since = Date.now() - Number(number) * 86_400_000;
  const before = new Map<number, ArticleState>();
  const kept = new Set<number>();
  let newest = 0;
  const done = (error?: unknown): Done => ({ change: { group, before, after: new Map([...before.keys()].map((number) => [number, "read"])) }, error });
  for (;;) {
    let gone: [number, ArticleState][];
    let older: number;
    try {
      await outbox.settled();
      if (outbox.holds(group)) {
        // gonn would name again what is marked here already.
        throw app.state.offline ? new ApiError(0, "offline", "") : new ApiError(503, "busy", texts.marksWait);
      }
      const menu = await api.menu(group, { hidden: true });
      const articles = menu.threads.flatMap((thread) => thread.articles).filter((article) => article.state !== "read" && !kept.has(article.number) && !before.has(article.number));
      older = menu.olderUnread;
      gone = articles.sort((a, b) => b.number - a.number).flatMap(({ number, state, why, date }): [number, ArticleState][] => {
        const byRule = state === "selected" && why !== undefined;
        const byHand = state === "later" || (state === "selected" && !byRule && kind !== "read");
        if (byHand || (kind === "rules" && byRule) || (kind === "days" && Date.parse(date) >= since) || (kind === "newest" && newest < Number(choice.slice(7)))) {
          newest += byHand ? 0 : 1;
          kept.add(number);
          return [];
        }
        return [[number, byRule ? "unread" : state]];
      });
    } catch (error) {
      return done(error);
    }
    if (gone.length === 0) {
      return done();
    }
    app.mark([{ group, before: new Map(gone), after: new Map(gone.map(([number]) => [number, "read"])) }]);
    gone.forEach(([number, state]) => before.set(number, state));
    if (older === 0) {
      return done();
    }
  }
}

/** Does what the reader has chosen for the group that he opened, and shows the rest. */
export async function answer(app: App): Promise<void> {
  const { asking } = app.state;
  if (!asking || asking.busy) {
    return;
  }
  const { group, choice } = asking;
  const here = () => {
    const { place, asking } = app.state;
    return place.screen === "group" && place.group === group && asking?.group === group;
  };
  app.set({ asking: { ...asking, busy: true } });
  if (choice !== "all") {
    const { change, error } = await leaveOut(app, group, choice);
    if (size(change) > 0) {
      app.record({ changes: [change], place: { screen: "group", group } });
    }
    if (error !== undefined) {
      if (here()) {
        app.set({ asking: { ...asking, busy: false } });
      }
      return app.failed(error, (why) => app.say(size(change) > 0 ? texts.caughtUpPartly(size(change), 1, why) : why, size(change) > 0));
    }
    if (here() && choice === "read") {
      app.leaveRead(group);
    }
    app.say(texts.markedRead(group, size(change)), size(change) > 0);
  }
  app.mine.answered.add(group);
  if (here()) {
    app.showGroup(group);
  }
}

export function move(app: App, by: 1 | -1): void {
  const { asking } = app.state;
  if (asking && !asking.busy) {
    app.set({ asking: { ...asking, choice: choices[Math.max(0, Math.min(choices.length - 1, choices.indexOf(asking.choice) + by))]! } });
  }
}

/** Does all decisions, one group after the other. */
export async function doAll(app: App, groups: readonly Group[]): Promise<void> {
  const { catchUp } = app.state;
  const decided = groups.filter(({ name }) => catchUp.choices[name]);
  if (catchUp.busy !== undefined || decided.length === 0) {
    return;
  }
  const changes: Change[] = [];
  let failure: unknown;
  for (const { name } of decided) {
    app.set({ catchUp: { ...app.state.catchUp, busy: name } });
    const { change, error } = await leaveOut(app, name, catchUp.choices[name]!);
    if (size(change) > 0) {
      changes.push(change);
    }
    if (error !== undefined) {
      failure = error;
      break;
    }
    app.mine.answered.add(name);
    const { [name]: _, ...rest } = app.state.catchUp.choices;
    app.set({ catchUp: { ...app.state.catchUp, choices: rest } });
  }
  app.set({ catchUp: { ...app.state.catchUp, busy: undefined } });
  const marked = changes.reduce((sum, change) => sum + size(change), 0);
  if (changes.length > 0) {
    app.record({ changes, place: { screen: "groups" } });
  }
  if (failure !== undefined) {
    return app.failed(failure, (why) => app.say(marked > 0 ? texts.caughtUpPartly(marked, changes.length, why) : why, marked > 0));
  }
  if (app.state.place.screen === "catchUp") {
    app.go({ screen: "groups" });
  }
  app.say(texts.caughtUp(marked, changes.length), marked > 0);
}
