import { describe, expect, it } from "vitest";
import example from "../../../../internal/readerapi/testdata/menu.json";
import type { Menu } from "./api";
import { menuOf } from "./testing";
import {
  beginVisit, choose, chooseTo, chosenArticles, chosenThreads, fitRows, isLastPage, moveCursor, nextPage, openRow, pageNumber,
  previousPage, rowsOf, seePage, toggleRow, type Visit,
} from "./visit";

/** A row as `a Subject`, `b- Subject` partly chosen, `c+ Subject` chosen, with `:n` for an article. */
const page = (visit: Visit) =>
  rowsOf(visit).map((row) => `${row.label}${{ none: "", some: "-", all: "+" }[row.chosen]} ${row.source.subject}${row.article === undefined ? "" : `:${row.first.number}`}`);

describe("pages", () => {
  it("have labels a to z and 0 to 9, at most 36 rows, and as many as fit", () => {
    const menu = menuOf(Array(50).fill(1));
    expect(rowsOf(beginVisit(menu, 99)).map((row) => row.label).join("")).toBe("abcdefghijklmnopqrstuvwxyz0123456789");
    expect(rowsOf(beginVisit(menu, 20))).toHaveLength(20);
    expect(rowsOf(beginVisit(menu, 0))).toHaveLength(4);
    expect(pageNumber(beginVisit(menu, 20))).toEqual({ page: 1, pages: 3 });
  });

  it("follow each other without a gap, and back", () => {
    let visit = beginVisit(menuOf(Array(10).fill(1)), 4);
    const shown = [page(visit)];
    while (!isLastPage(visit)) {
      visit = nextPage(visit, true);
      shown.push(page(visit));
    }
    expect(shown.map((rows) => rows.length)).toEqual([4, 4, 2]);
    expect(shown[2]).toEqual(["a T9", "b T10"]);
    expect(pageNumber(visit)).toEqual({ page: 3, pages: 3 });
    expect(page(previousPage(previousPage(visit)))).toEqual(shown[0]);
    expect(previousPage(beginVisit(menuOf([1]), 4)).starts).toHaveLength(1);
  });

  it("keep their rows when the window changes, and the next one fits it", () => {
    const visit = fitRows(beginVisit(menuOf(Array(30).fill(1)), 10), 6);
    expect(rowsOf(visit)).toHaveLength(10);
    expect(pageNumber(visit)).toEqual({ page: 1, pages: 5 });
    expect(page(nextPage(visit, true))).toEqual(["a T11", "b T12", "c T13", "d T14", "e T15", "f T16"]);
    expect(rowsOf(fitRows(visit, 8, true))).toHaveLength(8);
  });

  it("are one empty page for an empty menu", () => {
    const visit = beginVisit(menuOf([]), 20);
    expect(rowsOf(visit)).toEqual([]);
    expect(isLastPage(visit)).toBe(true);
    expect(pageNumber(visit)).toEqual({ page: 1, pages: 1 });
    expect(toggleRow(moveCursor(visit, 1), 0).cursor).toBe(0);
  });

  it("count as seen only when they are left with Space", () => {
    const visit = beginVisit(menuOf([1, 2, 1, 1, 1]), 4);
    expect([...nextPage(visit, true).seen]).toEqual([1, 2, 3, 4, 5]);
    expect([...nextPage(visit, false).seen]).toEqual([]);
  });
});

describe("choosing", () => {
  it("takes all unread articles of a thread, and again releases them", () => {
    const visit = toggleRow(beginVisit(menuOf([1, 3, 1]), 4), 1);
    expect(page(visit)).toEqual(["a T1", "b+ T2", "c T3"]);
    expect(visit.cursor).toBe(1);
    expect(chosenArticles(visit)).toEqual([2, 3, 4]);
    expect(chosenThreads(visit)).toBe(1);
    expect(visit.marks.get(3)).toBe("selected");
    const released = toggleRow(visit, 1);
    expect(chosenArticles(released)).toEqual([]);
    expect(released.marks.get(3)).toBe("unread");
  });

  it("completes a thread that is partly chosen", () => {
    let visit = openRow(beginVisit(menuOf([1, 3]), 8), 1, true);
    visit = toggleRow(visit, 3);
    expect(page(visit)).toEqual(["a T1", "b- T2", "c T2:2", "d+ T2:3", "e T2:4"]);
    expect(rowsOf(visit)[1]?.chosenCount).toBe(1);
    expect(page(toggleRow(visit, 1))).toEqual(["a T1", "b+ T2", "c+ T2:2", "d+ T2:3", "e+ T2:4"]);
  });

  it("takes a range, in both directions", () => {
    const visit = beginVisit(menuOf([1, 1, 2, 1]), 4);
    expect(chosenArticles(chooseTo(moveCursor(visit, 1), 2))).toEqual([2, 3, 4]);
    expect(chosenArticles(chooseTo(moveCursor(visit, 3), 1))).toEqual([2, 3, 4, 5]);
  });

  it("begins with what gonn says is selected", () => {
    const visit = beginVisit(example as unknown as Menu, 20);
    expect(page(visit)).toEqual(["a+ Re: Tee für alle", "b Go 1.28"]);
    // 2 was marked by the user, 4 by a rule, 5 is kept for later, 6 is hidden.
    expect([...visit.marks]).toEqual([[2, "selected"], [4, "unread"], [5, "later"], [6, "unread"]]);
    expect(rowsOf(visit)[1]?.later).toBe(true);
  });

  it("gives back what was kept for later", () => {
    const visit = beginVisit(example as unknown as Menu, 20);
    expect(toggleRow(visit, 1).marks.get(5)).toBe("selected");
    expect(toggleRow(toggleRow(visit, 1), 1).marks.get(5)).toBe("later");
  });

  it("leaves out what was read, unless all was", () => {
    const visit = beginVisit(menuOf([3]), 4);
    const partly = { ...visit, marks: new Map(visit.marks).set(1, "read" as const) };
    expect(chosenArticles(toggleRow(partly, 0))).toEqual([2, 3]);
    const all = { ...visit, marks: new Map([1, 2, 3].map((number) => [number, "read" as const])) };
    expect(rowsOf(all)[0]?.read).toBe(true);
    expect(chosenArticles(toggleRow(all, 0))).toEqual([1, 2, 3]);
  });
});

describe("an open thread", () => {
  it("shows its articles on the spot and moves the rest down", () => {
    const visit = openRow(beginVisit(menuOf([1, 2, 1, 1]), 4), 1, true);
    expect(page(visit)).toEqual(["a T1", "b T2", "c T2:2", "d T2:3"]);
    expect(page(nextPage(visit, true))).toEqual(["a T3", "b T4"]);
    expect([...nextPage(visit, true).seen]).toEqual([1, 2, 3]);
    expect(page(openRow(visit, 3, false))).toEqual(["a T1", "b T2", "c T3", "d T4"]);
    expect(openRow(visit, 3, false).cursor).toBe(1);
  });

  it("counts only the articles that the page has shown as seen", () => {
    const visit = openRow(beginVisit(menuOf([6]), 4), 0, true);
    expect([...seePage(visit).seen]).toEqual([1, 2, 3]);
  });

  it("that began on the page before leads back there when it closes", () => {
    let visit = nextPage(openRow(beginVisit(menuOf([1, 9, 1]), 4), 1, true), true);
    visit = nextPage(visit, true);
    expect(page(visit)).toEqual(["a T2:8", "b T2:9", "c T2:10", "d T3"]);
    const closed = openRow(visit, 1, false);
    expect(page(closed)).toEqual(["a T1", "b T2", "c T3"]);
    expect(closed).toMatchObject({ cursor: 1 });
    expect(pageNumber(closed)).toEqual({ page: 1, pages: 1 });
  });

  it("needs more than one article", () => {
    const visit = beginVisit(menuOf([1]), 4);
    expect(openRow(visit, 0, true)).toBe(visit);
    expect(rowsOf(visit)[0]?.open).toBeUndefined();
  });
});

it("a visit is never changed, so that undo can keep it", () => {
  const visit = beginVisit(menuOf([1, 2]), 4);
  const before = JSON.stringify([[...visit.marks], [...visit.chosen], [...visit.seen], [...visit.open]]);
  seePage(openRow(toggleRow(visit, 1), 1, true));
  choose(visit, [1], true);
  expect(JSON.stringify([[...visit.marks], [...visit.chosen], [...visit.seen], [...visit.open]])).toBe(before);
});
