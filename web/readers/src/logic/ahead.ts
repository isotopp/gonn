// What to load before the reader asks for it.

import type { Menu } from "./api";
import type { ArticleRef, Shelf } from "./shelf";
import { chosenArticles, type Visit } from "./visit";

/** So many articles are loaded ahead. */
const depth = 30;

/**
 * The articles that the reader sees next. While he reads, these follow the
 * one on the screen. While he chooses, each selected thread comes with its
 * first article before any comes with its second.
 */
export function articlesAhead(visit: Visit): readonly number[] {
  const { reading } = visit;
  if (reading) {
    return reading.queue.slice(reading.at, reading.at + depth);
  }
  const queue = chosenArticles(visit);
  const firsts = new Set(visit.menu.threads.flatMap((thread) => thread.articles.find(({ number }) => visit.chosen.has(number))?.number ?? []));
  return [...queue.filter((number) => firsts.has(number)), ...queue.filter((number) => !firsts.has(number))].slice(0, depth);
}

/**
 * The visit with those articles read that gonn does not have in a newer menu
 * any more: they were read in another group or on another device. No row
 * moves. `asked` is the visit at the time of the question; what changed since
 * is the reader's, and stays.
 */
export function withVanished(visit: Visit, asked: Visit, newer: Menu): Visit {
  const there = new Set(newer.threads.flatMap(({ articles }) => articles.map(({ number }) => number)));
  // A rule hides an article from the menu, but does not mark it.
  const hidden = (number: number) => newer.hiddenArticles.some(([first, last]) => first <= number && number <= last);
  // With more unread articles than a menu holds, the oldest are only left out.
  const from = newer.olderUnread > 0 ? Math.min(...there, ...newer.hiddenArticles.map(([first]) => first)) : 1;
  const gone = [...visit.marks].filter(([number, state]) =>
    state === "unread" && asked.marks.get(number) === "unread" && !there.has(number) && !hidden(number) && number >= from && number <= newer.through);
  if (gone.length === 0) {
    return visit;
  }
  const marks = new Map(visit.marks);
  gone.forEach(([number]) => marks.set(number, "read"));
  return { ...visit, marks };
}

/** A menu that was loaded longer ago is loaded again. */
const fresh = 5 * 60_000;
/** So many articles come before the next menu, and the others after it. */
const first = 2;
/** The same user may have eight requests at once, over all his devices. */
const atOnce = 2;

export interface Coming {
  readonly group: string;
  readonly at: number;
  readonly coming: Promise<Menu>;
  /** The menu, once it is here. */
  menu?: Menu;
  failed?: true;
}

export interface Wishes {
  /** Whether it makes sense to load anything now. */
  possible(): boolean;
  /** The articles that come next, the most urgent first. */
  articles(): readonly ArticleRef[];
  /** The group that comes next. */
  group(): string | undefined;
  loadMenu(group: string): Promise<Menu>;
  /** The menu of the next group is here. */
  arrived(menu: Menu): void;
}

/** Loads what the reader sees next: articles, and the menu of the next group. */
export class Ahead {
  private running = 0;
  private next: Coming | undefined;

  constructor(private readonly shelf: Shelf, private readonly wishes: Wishes) {}

  /** Looks for something to load. Called after each change. */
  look(): void {
    while (this.running < atOnce && this.wishes.possible()) {
      const work = this.find();
      if (!work) {
        return;
      }
      this.running++;
      void work.catch(() => undefined).then(() => {
        this.running--;
        this.look();
      });
    }
  }

  private find(): Promise<unknown> | undefined {
    const articles = this.wishes.articles();
    const missing = articles.findIndex((ref) => !this.shelf.get(ref));
    const group = this.wishes.group();
    if (group !== undefined && (missing < 0 || missing >= first) && !this.has(group)) {
      return this.fetch(group);
    }
    return missing < 0 ? undefined : this.shelf.load(articles[missing]!);
  }

  private has(group: string): boolean {
    return this.next?.group === group && Date.now() - this.next.at < fresh;
  }

  private async fetch(group: string): Promise<void> {
    const next: Coming = { group, at: Date.now(), coming: this.wishes.loadMenu(group) };
    this.next = next;
    let menu: Menu;
    try {
      menu = await next.coming;
    } catch {
      next.failed = true; // It stays, so that it is not asked for again and again.
      return;
    }
    next.menu = menu;
    if (this.next === next) {
      this.wishes.arrived(menu);
    }
  }

  /** Hands out the menu of a group, if it is here or coming. One that failed is asked for anew. */
  take(group: string): Coming | undefined {
    const next = this.has(group) ? this.next : undefined;
    this.next = undefined;
    return next?.failed ? undefined : next;
  }

  /** The menu of the next group is out of date, if it is one of these or none is named. */
  drop(groups?: readonly string[]): void {
    if (!groups || (this.next && groups.includes(this.next.group))) {
      this.next = undefined;
    }
  }
}
