import { expect, it } from "vitest";
import { rowsOfTree } from "./tree";

/** The rows of a thread with articles 1, 2, 3 and so on at these depths: the number, and in brackets how many are below where it branches. */
const rows = (depths: readonly number[], ...folded: number[]) =>
  rowsOfTree({
    at: 1, folded: new Set(folded),
    articles: depths.map((depth, at) => ({ number: at + 1, depth, from: "Anna", date: "2026-12-16T08:10:00Z", lines: 1, state: "read" })),
  }).map(({ article, below, folded }) => `${article.number}${below === undefined ? "" : `(${folded ? "+" : "-"}${below})`}`).join(" ");

it("a thread without a branch has nothing to fold", () => {
  expect(rows([0, 1, 2, 3])).toBe("1 2 3 4");
  expect(rows([0, 1, 2, 3], 1, 2)).toBe("1 2 3 4");
});

it("an article with two answers folds all below it, and nothing beside it", () => {
  expect(rows([0, 1, 2, 2, 3, 1, 2])).toBe("1(-6) 2(-3) 3 4 5 6 7");
  expect(rows([0, 1, 2, 2, 3, 1, 2], 2)).toBe("1(-6) 2(+3) 6 7");
});

it("a branch at the end of the thread folds to the end", () => {
  expect(rows([0, 1, 2, 3, 3], 3)).toBe("1 2 3(+2)");
});

it("several beginnings of a thread, of which the first is missing, stand side by side", () => {
  expect(rows([0, 1, 1, 0, 1, 1], 1)).toBe("1(+2) 4(-2) 5 6");
});
