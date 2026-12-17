// The articles kept for later, over all groups. They are read like the
// articles of a group: what the reader goes on from becomes read.

import type { ArticleState, LaterArticle } from "./api";
import type { App } from "./app";
import { texts } from "./texts";

export interface Later {
  readonly articles: readonly LaterArticle[];
  readonly more: boolean;
  /** The place of the article on the screen. Without it the list shows. */
  readonly at?: number;
}

/** Names a row for the cursor. */
export const keyOf = ({ group, number }: { readonly group: string; readonly number: number }) => `${group}/${number}`;

export async function loadLater(app: App): Promise<void> {
  const { api, outbox } = app.mine;
  app.set({ laterProblem: "" });
  try {
    for (;;) {
      await outbox.settled();
      const before = app.state.later;
      const { articles, more } = await api.later();
      if (app.state.later === before) {
        return app.set({ later: { articles, more } });
      }
      if (app.state.place.screen !== "later" || app.state.later?.at !== undefined) {
        return; // He reads by now, and the list stays as it is.
      }
    }
  } catch (error) {
    app.failed(error, (laterProblem) => app.set({ laterProblem }));
  }
}

export function openLater(app: App, at: number): void {
  const { later } = app.state;
  const article = later?.articles[at];
  if (article) {
    app.set({ later: { ...later, at } });
    app.announce(texts.laterPlace(at + 1, later.articles.length));
    void app.showArticle(false);
  }
}

/** Goes on from the article on the screen. Unless it is kept or not here, it is read now, and leaves the list. */
export function advanceLater(app: App, keep = false): void {
  const later = app.state.later!;
  const at = later.at!;
  // One that did not load was not read.
  const stays = keep || !["ready", "gone"].includes(app.slot(app.shown!)?.status ?? "");
  if (!stays) {
    change(app, at, "read");
  }
  const { articles } = app.state.later!;
  const next = stays ? at + 1 : at;
  if (next < articles.length) {
    openLater(app, next);
  } else {
    closeLater(app);
  }
}

/** Back to the list. Nothing is marked. */
export function closeLater(app: App): void {
  const { later } = app.state;
  if (later?.at !== undefined) {
    const { at, ...list } = later;
    const on = list.articles[Math.min(at, list.articles.length - 1)];
    app.set({ later: list, cursor: on && keyOf(on) });
    if (!on && list.more) {
      void loadLater(app);
    }
  }
}

export function previousLater(app: App): void {
  const at = app.state.later?.at;
  if (at) {
    openLater(app, at - 1);
  }
}

/** Takes a row out of the list: it is unread as any other, or read. */
export function releaseLater(app: App, at: number, state: "unread" | "read" = "unread"): void {
  if (app.state.later?.articles[at]) {
    change(app, at, state);
    const { articles } = app.state.later;
    const on = articles[Math.min(at, articles.length - 1)];
    app.set({ cursor: on && keyOf(on) });
    app.say(state === "read" ? texts.articlesMarked(1) : texts.released(1), true);
  }
}

function change(app: App, at: number, state: ArticleState): void {
  const { later } = app.state;
  const { group, number } = later!.articles[at]!;
  const changes = [{ group, before: new Map([[number, "later" as const]]), after: new Map([[number, state]]) }];
  app.record({ changes, place: { screen: "later" }, later: later! });
  app.set({ later: { ...later!, articles: later!.articles.filter((_, other) => other !== at) } });
  app.mark(changes);
}
