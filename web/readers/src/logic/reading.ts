// The second phase of a visit: one chosen article after the other, and the
// end of the visit. Like visit.ts, each function returns a new visit.

import type { Menu, MenuArticle, MenuThread } from "./api";
import { choose, chosenArticles, rowsOf, type Visit } from "./visit";

export interface Reading {
  readonly queue: readonly number[];
  readonly at: number;
  /** After the last article the group is finished, or the menu comes back. */
  readonly then: "finish" | "menu";
}

export function startReading(visit: Visit, then: Reading["then"]): Visit {
  return { ...visit, reading: { queue: chosenArticles(visit), at: 0, then } };
}

export function stopReading(visit: Visit): Visit {
  const { reading, ...rest } = visit;
  return rest;
}

export interface Found {
  readonly thread: MenuThread;
  readonly article: MenuArticle;
}

const indexes = new WeakMap<Visit["menu"], ReadonlyMap<number, Found>>();

/** The article with this number, with its thread. */
export function find(visit: Visit, number: number): Found | undefined {
  let index = indexes.get(visit.menu);
  if (!index) {
    index = new Map(visit.menu.threads.flatMap((thread) => thread.articles.map((article) => [article.number, { thread, article }])));
    indexes.set(visit.menu, index);
  }
  return index.get(number);
}

export function currentArticle({ reading }: Visit): number | undefined {
  return reading?.queue[reading.at];
}

/** Where the rest of the current thread ends in the queue. */
export function endOfThread(visit: Visit): number {
  const { queue, at } = visit.reading!;
  const threadAt = (place: number) => find(visit, queue[place]!)?.thread;
  let end = at + 1;
  while (end < queue.length && threadAt(end) === threadAt(at)) {
    end++;
  }
  return end;
}

/**
 * Goes on to a later place of the queue. What lies between becomes read, but
 * for the numbers in `keep`. Behind the last article the reading is over.
 */
export function advance(visit: Visit, to: number, keep: ReadonlySet<number> = new Set()): Visit {
  const { queue, at } = visit.reading!;
  const marks = new Map(visit.marks);
  const chosen = new Set(visit.chosen);
  for (const number of queue.slice(at, to)) {
    if (!keep.has(number)) {
      marks.set(number, "read");
      chosen.delete(number);
    }
  }
  return { ...visit, marks, chosen, reading: { ...visit.reading!, at: to } };
}

export function isOver({ reading }: Visit): boolean {
  return reading !== undefined && reading.at >= reading.queue.length;
}

export function goBack(visit: Visit): Visit {
  const { at } = visit.reading!;
  return at === 0 ? visit : { ...visit, reading: { ...visit.reading!, at: at - 1 } };
}

/** Adds what is left of the current thread, to be read next, in its order. */
export function addThread(visit: Visit): { visit: Visit; added: number } {
  const { queue, at } = visit.reading!;
  const { thread } = find(visit, queue[at]!)!;
  const passed = new Set(queue.slice(0, at + 1));
  const rest = thread.articles.map(({ number }) => number).filter((number) => !passed.has(number) && visit.marks.get(number) !== "read");
  const added = rest.filter((number) => !queue.includes(number)).length;
  const next = choose(visit, rest, true);
  return { visit: { ...next, reading: { ...visit.reading!, queue: [...queue.slice(0, at + 1), ...rest, ...queue.slice(endOfThread(visit))] } }, added };
}

/** Where the reader is, such as thread 2 of 5 and article 3 of 11. */
export function readingPlace(visit: Visit) {
  const { queue, at } = visit.reading!;
  const threads = [...new Set(queue.map((number) => find(visit, number)?.thread))];
  return { thread: threads.indexOf(find(visit, queue[at]!)?.thread) + 1, threads: threads.length, article: at + 1, articles: queue.length };
}

// ---------- the end of a visit ----------

/**
 * What was passed over becomes read. Chosen articles and those kept for later
 * stay, and so does the page on the screen, unless the reader went past it.
 */
export function passOver(visit: Visit, onScreen: boolean): Visit {
  const shown = new Set(onScreen ? rowsOf(visit).flatMap(({ numbers }) => numbers) : []);
  const passed = [...visit.seen].filter((number) => !shown.has(number) && !["read", "later"].includes(visit.marks.get(number)!) && !visit.chosen.has(number));
  return passed.length === 0 ? visit : { ...visit, marks: new Map([...visit.marks, ...passed.map((number) => [number, "read"] as const)]) };
}

/** Finishes the group: what rules hide becomes read, and what was passed over if `passedOver` says so. */
export function finishVisit(visit: Visit, passedOver: boolean): Visit {
  const marks = new Map((passedOver ? passOver(visit, false) : visit).marks);
  for (const [first, last] of visit.menu.hiddenArticles) {
    for (let number = first; number <= last; number++) {
      marks.set(number, "read");
    }
  }
  return stopReading({ ...visit, marks });
}

/** Whether a menu that was loaded after the finish has an article that the visit did not leave there. */
export function hasMore(after: Visit, { threads, hiddenArticles, olderUnread }: Menu): boolean {
  return hiddenArticles.length > 0 || olderUnread > after.menu.olderUnread ||
    threads.some(({ articles }) => articles.some(({ number }) => (after.marks.get(number) ?? "read") === "read"));
}

export function unreadCount({ marks, menu }: Visit): number {
  let unread = menu.olderUnread;
  for (const state of marks.values()) {
    unread += state === "read" ? 0 : 1;
  }
  return unread;
}

/** How many articles became read, less those that became unread. */
export function newlyRead(before: Visit, after: Visit): number {
  return unreadCount(before) - unreadCount(after);
}
