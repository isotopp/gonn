// Finding threads in the open menu. The result is a menu of its own, with
// pages and labels. Nothing counts as passed over in it, since the reader
// does not see what it left out.

import type { Menu } from "./api";
import { plain, wordsOf } from "./groups";
import { isHidden, isLeftOut, type Visit } from "./visit";

const folded = new WeakMap<Menu, readonly string[]>();

/** The subject and the authors of each thread, without accents and case. */
function textsOf(menu: Menu): readonly string[] {
  let texts = folded.get(menu);
  if (!texts) {
    texts = menu.threads.map(({ subject, articles }) => plain([subject, ...new Set(articles.map(({ from }) => from))].join("\n")));
    folded.set(menu, texts);
  }
  return texts;
}

/** The threads that have all words of the query in their subject or authors. */
export function findThreads(visit: Visit, query: string): readonly number[] {
  const words = wordsOf(query);
  return textsOf(visit.menu).flatMap((text, thread) => (words.every((word) => text.includes(word)) && !isLeftOut(visit, thread) ? [thread] : []));
}

/** Shows what matches, from its first page. The first search notes the page that Escape leads back to. */
export function find(visit: Visit, query: string, typing = true): Visit {
  const { starts, cursor, size, open } = visit;
  const threads = findThreads(visit, query);
  return {
    ...visit,
    found: { query, typing, threads: new Set(threads), back: visit.found?.back ?? { starts, cursor, size, open } },
    starts: [{ thread: threads[0] ?? 0 }], cursor: 0, size: visit.fit,
  };
}

/** The whole menu at the page before the search, with what is chosen now. */
export function endFind(visit: Visit): Visit {
  const { found, ...rest } = visit;
  return found ? { ...rest, ...found.back } : visit;
}

/** The numbers that a search found, without what is read or hidden. */
export function foundNumbers(visit: Visit): readonly number[] {
  const { found, menu, marks } = visit;
  return [...found?.threads ?? []].flatMap((thread) => menu.threads[thread]!.articles.map(({ number }) => number)).filter((number) => marks.get(number) !== "read" && !isHidden(visit, number));
}
