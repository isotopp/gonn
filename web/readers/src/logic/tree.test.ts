import { expect, it } from "vitest";
import { rowsOfTree, treeAt } from "./tree";

const articles = (depths: readonly number[]) => depths.map((depth, at) => ({ number: at + 1, depth, from: "Anna", date: "2026-12-16T08:10:00Z", lines: 1, state: "read" as const }));
const tree = { group: "a", threads: [], marks: new Map() };

/** The rows of a thread with articles 1, 2, 3 and so on at these depths: the number, and in brackets how many are below where it branches. */
const rows = (depths: readonly number[], ...folded: number[]) =>
  rowsOfTree({ ...tree, at: 1, folded: new Set(folded), articles: articles(depths) }).map(({ article, below, folded }) => `${article.number}${below === undefined ? "" : `(${folded ? "+" : "-"}${below})`}`).join(" ");

it("each article with an answer folds all below it, also where the thread does not branch", () => {
  expect(rows([0, 1, 2, 3])).toBe("1(-3) 2(-2) 3(-1) 4");
  expect(rows([0, 1, 2, 3], 2, 4)).toBe("1(-3) 2(+2)");
});

it("an article with two answers folds all below it, and nothing beside it", () => {
  expect(rows([0, 1, 2, 2, 3, 1, 2])).toBe("1(-6) 2(-3) 3 4(-1) 5 6(-1) 7");
  expect(rows([0, 1, 2, 2, 3, 1, 2], 2)).toBe("1(-6) 2(+3) 6(-1) 7");
});

it("a branch at the end of the thread folds to the end", () => {
  expect(rows([0, 1, 2, 3, 3], 3)).toBe("1(-4) 2(-3) 3(+2)");
});

it("several beginnings of a thread, of which the first is missing, stand side by side", () => {
  expect(rows([0, 1, 1, 0, 1, 1], 1)).toBe("1(+2) 4(-2) 5 6");
});

it("the tree unfolds what is above the article on the screen, and nothing else", () => {
  const threads = [{ root: "<r@x>", subject: "T", articles: articles([0, 1, 2, 2, 1, 2, 2]) }];
  const at = (number: number) => treeAt({ ...tree, threads, folded: new Set([1, 2, 5]) }, number);
  expect([...at(4)!.folded]).toEqual([5]);
  expect([...at(5)!.folded]).toEqual([2, 5]);
  expect(at(8)).toBeUndefined();
});
