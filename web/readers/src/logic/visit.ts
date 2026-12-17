// The visit of one group: its menu in pages, what is chosen, and what was
// seen. Each function returns a new visit and leaves the old one as it was.

import type { ArticleState, Menu, MenuArticle, MenuThread, Why } from "./api";
import type { Reading } from "./reading";

export const labels = "abcdefghijklmnopqrstuvwxyz0123456789";

/** A row of the menu: a thread, or with `article` one of an open thread. */
export interface Position {
  readonly thread: number;
  readonly article?: number;
}

/** What the rules do with the menu. */
export interface Ruled {
  /** The articles that rules hide, unless the reader marked them. */
  readonly hidden: ReadonlySet<number>;
  /** The articles that rules select. One that the reader released is among them, but not chosen. */
  readonly selected: ReadonlySet<number>;
  readonly why: ReadonlyMap<number, Why>;
  /** Threads that stay on their page though a rule hides them now, so that no row moves. */
  readonly stay: ReadonlySet<number>;
  /** How many threads are hidden as a whole. */
  readonly threads: number;
}

/** A search in the menu. */
export interface Found {
  readonly query: string;
  /** Whether the reader still types, or looks at the rows. */
  readonly typing: boolean;
  readonly threads: ReadonlySet<number>;
  /** Where the menu was before. */
  readonly back: Pick<Visit, "starts" | "cursor" | "size" | "open">;
}

export interface Visit {
  /** As gonn sent it. It stays, so no row moves when articles arrive. */
  readonly menu: Menu;
  /** The state of each article as gonn knows it, or will when it has all marks. */
  readonly marks: ReadonlyMap<number, ArticleState>;
  /** The articles kept for later. One that is chosen and released again is back among them. */
  readonly kept: ReadonlySet<number>;
  /** The articles to read, by hand or by a rule. */
  readonly chosen: ReadonlySet<number>;
  readonly rules: Ruled;
  /** Whether hidden threads are shown at their places. */
  readonly showHidden: boolean;
  /** The articles of pages that were left with Space. */
  readonly seen: ReadonlySet<number>;
  /** The threads that show their articles. */
  readonly open: ReadonlySet<number>;
  /** The first row of each page up to the present one. */
  readonly starts: readonly Position[];
  /** The rows of this page. They stay as many when the window changes. */
  readonly size: number;
  /** The rows that the next page can have. */
  readonly fit: number;
  readonly cursor: number;
  /** Set while only the threads that a search found have rows. */
  readonly found?: Found;
  /** Set in the second phase. */
  readonly reading?: Reading;
}

export interface Row extends Position {
  readonly label: string;
  readonly source: MenuThread;
  /** The article of the row, or the first one of the thread. */
  readonly first: MenuArticle;
  /** What choosing the row chooses: what is unread, or all if nothing is. */
  readonly numbers: readonly number[];
  readonly chosen: "none" | "some" | "all";
  readonly chosenCount: number;
  /** Whether only rules chose what is chosen. */
  readonly byRule: boolean;
  /** Why a rule or an answer chose or hid it. */
  readonly why?: Why | undefined;
  readonly hidden: boolean;
  readonly read: boolean;
  readonly later: boolean;
  /** Whether all of it is kept for later. */
  readonly allLater: boolean;
  /** Missing for a row that cannot be opened. */
  readonly open?: boolean;
}

const numbersOf = (ranges: Menu["hiddenArticles"]) =>
  ranges.flatMap(([first, last]) => Array.from({ length: last - first + 1 }, (_, at) => first + at));

export function ruledBy(menu: Menu): Omit<Ruled, "stay"> {
  const articles = menu.threads.flatMap((thread) => thread.articles);
  return {
    hidden: new Set(numbersOf(menu.hiddenArticles)),
    selected: new Set(articles.filter(({ state, why }) => state === "selected" && why).map(({ number }) => number)),
    why: new Map(articles.flatMap(({ number, why }) => (why ? [[number, why] as const] : []))),
    threads: menu.hidden,
  };
}

export function beginVisit(menu: Menu, fit: number, showHidden = false): Visit {
  const marks = new Map<number, ArticleState>();
  const chosen = new Set<number>();
  for (const { articles } of menu.threads) {
    for (const { number, state, why } of articles) {
      // Chosen by a rule: gonn keeps no mark of that.
      marks.set(number, state === "selected" && why ? "unread" : state);
      if (state === "selected") {
        chosen.add(number);
      }
    }
  }
  const rules = { ...ruledBy(menu), stay: new Set<number>() };
  rules.hidden.forEach((number) => marks.set(number, "unread"));
  const size = clampSize(fit);
  const kept = new Set([...marks].filter(([, state]) => state === "later").map(([number]) => number));
  return { menu, marks, kept, rules, showHidden, chosen, seen: new Set(), open: new Set(), starts: [{ thread: 0 }], size, fit: size, cursor: 0 };
}

/** The new menu of a group with all that the reader did in the old one, also what gonn did not know when it made the new one. */
export function carryOver(next: Visit, present: Visit): Visit {
  const join = (theirs: ReadonlySet<number>, mine: ReadonlySet<number>) =>
    new Set([...[...theirs].filter((number) => !present.marks.has(number)), ...[...mine].filter((number) => next.marks.has(number))]);
  return {
    ...next,
    marks: new Map([...next.marks].map(([number, state]) => [number, present.marks.get(number) ?? state])),
    chosen: join(next.chosen, present.chosen),
    kept: join(next.kept, present.kept),
    seen: present.seen,
  };
}

const clampSize = (fit: number) => Math.max(4, Math.min(labels.length, fit));

/** Tells how many rows fit now. Only a page that nobody has seen changes. */
export function fitRows(visit: Visit, fit: number, unseen = false): Visit {
  const size = clampSize(fit);
  return size === visit.fit && !unseen ? visit : { ...visit, fit: size, size: unseen ? size : visit.size };
}

// ---------- pages ----------

const opens = (visit: Visit, thread: number) => visit.open.has(thread) && visit.menu.threads[thread]!.articles.length > 1;

/** Whether a rule hides the article. What the reader marked is never hidden. */
export function isHidden({ rules, marks, chosen }: Visit, number: number): boolean {
  return rules.hidden.has(number) && marks.get(number) === "unread" && !chosen.has(number);
}

export const hiddenThreads = (visit: Visit) => visit.rules.threads;

/** Whether the thread has no row. */
export function isLeftOut(visit: Visit, thread: number): boolean {
  return !visit.showHidden && visit.rules.hidden.size > 0 && !visit.rules.stay.has(thread) &&
    visit.menu.threads[thread]!.articles.every(({ number }) => isHidden(visit, number));
}

function positions(visit: Visit): Position[] {
  return visit.menu.threads.flatMap(({ articles }, thread) => (visit.found && !visit.found.threads.has(thread)) || isLeftOut(visit, thread) ? [] : [
    { thread },
    ...(opens(visit, thread) ? articles.map((_, article) => ({ thread, article })) : []),
  ]);
}

const samePosition = (a: Position, b: Position) => a.thread === b.thread && a.article === b.article;

function pageOf(visit: Visit): { all: Position[]; start: number } {
  const all = positions(visit);
  const start = visit.starts[visit.starts.length - 1]!;
  return { all, start: Math.max(0, all.findIndex((position) => samePosition(position, start))) };
}

export function rowsOf(visit: Visit): readonly Row[] {
  const { all, start } = pageOf(visit);
  return all.slice(start, start + visit.size).map((position, at) => {
    const source = visit.menu.threads[position.thread]!;
    const articles = position.article === undefined ? source.articles : [source.articles[position.article]!];
    const present = articles.filter(({ number }) => !isHidden(visit, number));
    const hidden = present.length === 0;
    const unread = (hidden ? articles : present).filter(({ number }) => visit.marks.get(number) !== "read");
    const numbers = (unread.length > 0 ? unread : articles).map(({ number }) => number);
    const chosen = numbers.filter((number) => visit.chosen.has(number));
    const chosenCount = chosen.length;
    return {
      ...position,
      label: labels[at]!,
      source,
      first: articles[0]!,
      numbers,
      chosenCount,
      chosen: chosenCount === 0 ? "none" : chosenCount === numbers.length ? "all" : "some",
      byRule: chosenCount > 0 && chosen.every((number) => visit.marks.get(number) !== "selected"),
      why: visit.rules.why.get((hidden ? articles : present).find(({ number }) => visit.rules.why.has(number))?.number ?? 0),
      hidden,
      read: unread.length === 0,
      later: articles.some(({ number }) => visit.marks.get(number) === "later"),
      allLater: numbers.every((number) => visit.marks.get(number) === "later"),
      ...(articles.length > 1 ? { open: visit.open.has(position.thread) } : {}),
    };
  });
}

export function pageNumber(visit: Visit): { readonly page: number; readonly pages: number } {
  const { all, start } = pageOf(visit);
  const page = visit.starts.length;
  return { page, pages: page + Math.max(0, Math.ceil((all.length - start - visit.size) / visit.fit)) };
}

export function isLastPage(visit: Visit): boolean {
  const { all, start } = pageOf(visit);
  return start + visit.size >= all.length;
}

/** The next page, if there is one. With `see`, this one counts as passed over. */
export function nextPage(visit: Visit, see: boolean): Visit {
  const { all, start } = pageOf(visit);
  const next = all[start + visit.size];
  const left = see ? seePage(visit) : visit;
  return next ? { ...left, starts: [...visit.starts, next], size: visit.fit, cursor: 0 } : left;
}

export function previousPage(visit: Visit): Visit {
  return visit.starts.length < 2 ? visit : { ...visit, starts: visit.starts.slice(0, -1), size: visit.fit, cursor: 0 };
}

/** What the page shows counts as seen. The row of an open thread shows none of its articles itself. */
export function seePage(visit: Visit): Visit {
  const seen = new Set(visit.seen);
  for (const row of rowsOf(visit)) {
    if (!row.open) {
      row.numbers.forEach((number) => seen.add(number));
    }
  }
  return { ...visit, seen };
}

export function seeAll(visit: Visit): Visit {
  return { ...visit, seen: new Set(visit.menu.threads.flatMap(({ articles }) => articles.map(({ number }) => number))) };
}

// ---------- choosing ----------

/** Chooses articles or releases them, and marks them for gonn. */
export function choose(visit: Visit, numbers: readonly number[], on: boolean): Visit {
  const chosen = new Set(visit.chosen);
  const marks = new Map(visit.marks);
  for (const number of numbers) {
    if (chosen.has(number) === on) {
      continue;
    }
    if (on) {
      chosen.add(number);
      marks.set(number, "selected");
    } else {
      chosen.delete(number);
      marks.set(number, visit.kept.has(number) ? "later" : "unread");
    }
  }
  return { ...visit, chosen, marks };
}

/** Marks articles as read, unread or kept for later. None is chosen then. */
export function markNumbers(visit: Visit, numbers: readonly number[], state: "read" | "unread" | "later"): Visit {
  const gone = new Set(numbers);
  return {
    ...visit,
    kept: new Set([...[...visit.kept].filter((number) => !gone.has(number)), ...(state === "later" ? numbers : [])]),
    marks: new Map([...visit.marks, ...numbers.map((number) => [number, state] as const)]),
    chosen: new Set([...visit.chosen].filter((number) => !gone.has(number))),
  };
}

/** Chooses the row, or releases it if all of it is chosen. The cursor goes there. */
export function toggleRow(visit: Visit, at: number): Visit {
  const row = rowsOf(visit)[at];
  return row ? { ...choose(visit, row.numbers, row.chosen !== "all"), cursor: at } : visit;
}

/** Chooses all rows from the cursor to this one. */
export function chooseTo(visit: Visit, at: number): Visit {
  const [from, to] = visit.cursor < at ? [visit.cursor, at] : [at, visit.cursor];
  const numbers = rowsOf(visit).slice(from, to + 1).flatMap((row) => row.numbers);
  return { ...choose(visit, numbers, true), cursor: at };
}

export function chosenArticles(visit: Visit): readonly number[] {
  return visit.menu.threads.flatMap(({ articles }) => articles.map(({ number }) => number).filter((number) => visit.chosen.has(number)));
}

export function chosenThreads(visit: Visit): number {
  return visit.menu.threads.filter(({ articles }) => articles.some(({ number }) => visit.chosen.has(number))).length;
}

// ---------- rows ----------

export function moveCursor(visit: Visit, by: number): Visit {
  const last = rowsOf(visit).length - 1;
  return { ...visit, cursor: Math.max(0, Math.min(last, visit.cursor + by)) };
}

/** Opens or closes the thread of a row. The cursor goes to the thread's row. */
export function openRow(visit: Visit, at: number, on: boolean): Visit {
  const row = rowsOf(visit)[at];
  if (!row || row.source.articles.length < 2 || visit.open.has(row.thread) === on) {
    return visit;
  }
  const open = new Set(visit.open);
  if (on) {
    open.add(row.thread);
  } else {
    open.delete(row.thread);
  }
  // An open thread can begin on the page before. Closed, it is back there.
  let { starts } = visit;
  while (!on && starts.length > 1 && !beforeThread(starts[starts.length - 1]!, row.thread)) {
    starts = starts.slice(0, -1);
  }
  const next = { ...visit, open, starts };
  return { ...next, cursor: Math.max(0, rowsOf(next).findIndex((other) => samePosition(other, { thread: row.thread }))) };
}

const beforeThread = (start: Position, thread: number) =>
  start.thread < thread || (start.thread === thread && start.article === undefined);
