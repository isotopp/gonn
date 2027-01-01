// The thread of an article as a tree: its rows, and what is folded.

import type { ArticleState, MenuArticle, MenuThread } from "./api";

/** The whole thread of the article on the screen. It stays open until the reader closes it, and follows him to other threads. */
export interface Tree {
  readonly group: string;
  /** All threads of the group, so that going on to another one asks gonn for nothing. */
  readonly threads: readonly MenuThread[];
  /** What was marked since gonn sent them. */
  readonly marks: ReadonlyMap<number, ArticleState>;
  /** In reading order, each before its answers. None if the article is in no thread here. */
  readonly articles: readonly MenuArticle[];
  /** The number of the article on the screen. */
  readonly at: number;
  /** The numbers of those whose answers are folded. */
  readonly folded: ReadonlySet<number>;
}

export interface TreeRow {
  readonly article: MenuArticle;
  /** How many articles are below this one, if it has answers. Only then can it be folded. */
  readonly below: number | undefined;
  readonly folded: boolean;
}

/** The rows that show: all but those below a folded article. */
export function rowsOfTree({ articles, folded }: Tree): TreeRow[] {
  // For each article, where the articles below it end.
  const ends = articles.map(() => articles.length);
  const above: number[] = [];
  articles.forEach(({ depth }, at) => {
    while (above.length > 0 && articles[above.at(-1)!]!.depth >= depth) {
      ends[above.pop()!] = at;
    }
    above.push(at);
  });
  const rows: TreeRow[] = [];
  for (let at = 0; at < articles.length;) {
    const article = articles[at]!;
    const below = ends[at]! - at - 1;
    const isFolded = below > 0 && folded.has(article.number);
    rows.push({ article, below: below > 0 ? below : undefined, folded: isFolded });
    at = isFolded ? ends[at]! : at + 1;
  }
  return rows;
}

/** The tree at this article. What was folded stays so, unless the article is in it. Undefined if no thread has it. */
export function treeAt(tree: Omit<Tree, "at" | "articles">, number: number): Tree | undefined {
  const thread = tree.threads.find(({ articles }) => articles.some((article) => article.number === number));
  if (!thread) {
    return undefined;
  }
  const folded = new Set(tree.folded);
  let at = thread.articles.findIndex((article) => article.number === number);
  for (let { depth } = thread.articles[at]!; --at >= 0;) {
    const above = thread.articles[at]!;
    if (above.depth < depth) {
      folded.delete(above.number);
      ({ depth } = above);
    }
  }
  return { ...tree, folded, at: number, articles: marked(thread.articles, tree.marks) };
}

export function markTree(tree: Tree, changed: ReadonlyMap<number, ArticleState>): Tree {
  const marks = new Map([...tree.marks, ...changed]);
  return { ...tree, marks, articles: marked(tree.articles, marks) };
}

const marked = (articles: readonly MenuArticle[], marks: Tree["marks"]) => articles.map((article) => ({ ...article, state: marks.get(article.number) ?? article.state }));

export function toggleFold(tree: Tree, number: number): Tree {
  const folded = new Set(tree.folded);
  if (!folded.delete(number)) {
    folded.add(number);
  }
  return { ...tree, folded };
}
