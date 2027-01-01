// The thread of an article as a tree: its rows, and what is folded.

import type { MenuArticle } from "./api";

/** The whole thread of the article on the screen. */
export interface Tree {
  /** In reading order, each before its answers. */
  readonly articles: readonly MenuArticle[];
  /** The number of the article on the screen. */
  readonly at: number;
  /** The numbers of those whose answers are folded. */
  readonly folded: ReadonlySet<number>;
}

export interface TreeRow {
  readonly article: MenuArticle;
  /** How many articles are below this one, if the thread branches here. Only then can it be folded. */
  readonly below: number | undefined;
  readonly folded: boolean;
}

/** The rows that show: all but those below a folded article. */
export function rowsOfTree({ articles, folded }: Tree): TreeRow[] {
  // For each article, how many answer it, and where the articles below it end.
  const answers = articles.map(() => 0);
  const ends = articles.map(() => articles.length);
  const above: number[] = [];
  articles.forEach(({ depth }, at) => {
    while (above.length > 0 && articles[above.at(-1)!]!.depth >= depth) {
      ends[above.pop()!] = at;
    }
    if (above.length > 0) {
      answers[above.at(-1)!]!++;
    }
    above.push(at);
  });
  const rows: TreeRow[] = [];
  for (let at = 0; at < articles.length;) {
    const article = articles[at]!;
    const branches = answers[at]! > 1;
    const isFolded = branches && folded.has(article.number);
    rows.push({ article, below: branches ? ends[at]! - at - 1 : undefined, folded: isFolded });
    at = isFolded ? ends[at]! : at + 1;
  }
  return rows;
}

export function toggleFold(tree: Tree, number: number): Tree {
  const folded = new Set(tree.folded);
  if (!folded.delete(number)) {
    folded.add(number);
  }
  return { ...tree, folded };
}
