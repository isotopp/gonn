// The place within a group, kept with the browser's history entry. When the
// reader follows a link in the same tab and comes back, the page loads anew:
// the address names the group, and this names the page of the menu and the
// article that was on the screen. The address itself stays as it is.

import { chosenArticles, type Visit } from "./visit";

/** What the history entry keeps. Threads are named by their first article, which stays when others arrive. */
export interface Recalled {
  readonly group: string;
  readonly starts: readonly { readonly first: number; readonly article?: number }[];
  readonly size: number;
  readonly fit: number;
  readonly seen: readonly number[];
  readonly open: readonly number[];
  readonly reading?: { readonly article: number; readonly then: "finish" | "menu" };
}

const firstOf = (visit: Visit, thread: number) => visit.menu.threads[thread]?.articles[0]?.number;

/** What to keep of the visit, or nothing on its first page with nothing to read. */
export function recallOf(visit: Visit): Recalled | undefined {
  const { reading } = visit;
  const article = reading?.queue[reading.at];
  if (visit.starts.length < 2 && article === undefined) {
    return undefined;
  }
  return {
    group: visit.menu.group,
    starts: visit.starts.map(({ thread, article }) => ({ first: firstOf(visit, thread)!, ...(article === undefined ? {} : { article }) })),
    size: visit.size,
    fit: visit.fit,
    seen: [...visit.seen],
    open: [...visit.open].map((thread) => firstOf(visit, thread)!),
    ...(reading && article !== undefined ? { reading: { article, then: reading.then } } : {}),
  };
}

/** Whether a value from the history is what recallOf made. Another version of the app may have left something else. */
export function isRecalled(value: unknown): value is Recalled {
  const recalled = value as Partial<Recalled> | null;
  return typeof recalled === "object" && recalled !== null && typeof recalled.group === "string" && Array.isArray(recalled.starts) &&
    Array.isArray(recalled.seen) && Array.isArray(recalled.open) && typeof recalled.size === "number" && typeof recalled.fit === "number";
}

/**
 * The new visit at the kept place, or undefined if its menu no longer has it.
 * Nothing becomes read: what was passed over is only noted again, as before.
 */
export function restore(visit: Visit, recalled: Recalled): Visit | undefined {
  const threadOf = new Map(visit.menu.threads.map(({ articles }, thread) => [articles[0]?.number, thread]));
  const known = new Set(visit.menu.threads.flatMap(({ articles }) => articles.map(({ number }) => number)));
  if (recalled.group !== visit.menu.group) {
    return undefined;
  }
  const starts = recalled.starts.map(({ first, article }) => ({ thread: threadOf.get(first), article }));
  const pages = starts.every(({ thread, article }) => thread !== undefined && (article === undefined || known.has(article)));
  // While reading, the threads read so far are gone from the menu, and with
  // them the pages. The menu then begins at its start again, as after reading.
  if (!pages && !recalled.reading) {
    return undefined;
  }
  const open = recalled.open.map((first) => threadOf.get(first)).filter((thread) => thread !== undefined);
  const placed: Visit = {
    ...visit,
    ...(pages ? { starts: starts.map(({ thread, article }) => (article === undefined ? { thread: thread! } : { thread: thread!, article })), size: recalled.size, fit: recalled.fit } : {}),
    cursor: 0,
    seen: new Set(recalled.seen.filter((number) => known.has(number))),
    open: new Set([...visit.open, ...open]),
  };
  if (!recalled.reading) {
    return placed;
  }
  const queue = chosenArticles(placed);
  const at = queue.indexOf(recalled.reading.article);
  return at < 0 ? undefined : { ...placed, reading: { queue, at, then: recalled.reading.then } };
}
