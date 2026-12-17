import { describe, expect, it } from "vitest";
import example from "../../../../internal/readerapi/testdata/menu.json";
import type { Menu } from "./api";
import { changedMarks, requestOf } from "./marks";
import {
  addThread, advance, currentArticle, endOfThread, finishVisit, goBack, isOver, newlyRead, readingPlace, startReading, unreadCount,
} from "./reading";
import { menuOf } from "./testing";
import { beginVisit, choose, nextPage, seeAll, seePage, toggleRow, type Visit } from "./visit";

// T1 has 1 and 2, T2 has 3, T3 has 4, 5 and 6.
const chosen = (...numbers: number[]) => choose(beginVisit(menuOf([2, 1, 3]), 10), numbers, true);

describe("reading", () => {
  it("goes through the chosen articles in the order of the menu", () => {
    let visit = startReading(chosen(6, 1, 2, 4), "finish");
    expect(visit.reading?.queue).toEqual([1, 2, 4, 6]);
    expect(readingPlace(visit)).toEqual({ thread: 1, threads: 2, article: 1, articles: 4 });
    visit = advance(visit, 1);
    expect(visit.marks.get(1)).toBe("read");
    expect(visit.marks.get(2)).toBe("selected");
    visit = advance(visit, endOfThread(visit));
    expect(readingPlace(visit)).toEqual({ thread: 2, threads: 2, article: 3, articles: 4 });
    expect(currentArticle(goBack(visit))).toBe(2);
    visit = advance(visit, 4);
    expect(isOver(visit)).toBe(true);
    expect([...visit.chosen]).toEqual([]);
  });

  it("does not mark what it was told to keep", () => {
    const visit = advance(startReading(chosen(1, 2), "finish"), 2, new Set([2]));
    expect([visit.marks.get(1), visit.marks.get(2)]).toEqual(["read", "selected"]);
  });

  it("adds the rest of the thread behind the article, in order", () => {
    // 3 is the whole of its thread.
    const { visit, added } = addThread(startReading(chosen(5, 3), "finish"));
    expect(added).toBe(0);
    const at5 = advance(visit, 1);
    const more = addThread(at5);
    expect(more.added).toBe(2);
    expect(more.visit.reading).toMatchObject({ queue: [3, 5, 4, 6], at: 1 });
    expect(more.visit.marks.get(6)).toBe("selected");
    expect(goBack(startReading(chosen(1), "menu")).reading?.at).toBe(0);
  });
});

const sent = (before: Visit, after: Visit) => requestOf(changedMarks(after.menu.group, before.marks, after.marks)!);

describe("finishing a group", () => {
  it("marks what was passed over, and not the numbers that the menu did not have", () => {
    const before = seePage(beginVisit({ ...menuOf([2, 1]), through: 9 }, 10));
    const after = finishVisit(before, true);
    expect(newlyRead(before, after)).toBe(3);
    expect(sent(before, after)).toEqual({ group: "local.talk", read: [[1, 3]] });
  });

  it("keeps pages that were not seen, and the selection", () => {
    const first = toggleRow(beginVisit(menuOf([1, 1, 1, 1, 1, 1]), 4), 1);
    const before = nextPage(first, true); // 1 to 4 were seen, 2 is chosen.
    const after = finishVisit(before, true);
    expect(unreadCount(after)).toBe(3);
    expect(sent(first, after)).toEqual({ group: "local.talk", read: [1, [3, 4]] });
  });

  it("keeps what is for later, and finishes what rules hide", () => {
    const menu = example as unknown as Menu;
    const before = seeAll(beginVisit(menu, 10));
    const after = finishVisit(before, true);
    // 2 and 4 are still chosen, 5 is for later, 6 is hidden. The menu does not have 1 and 3.
    expect(sent(before, after)).toEqual({ group: "local.talk", read: [6] });
  });

  it("with the setting marks only what rules hide", () => {
    const before = seeAll(beginVisit({ ...menuOf([1, 1]), through: 4, hidden: 1, hiddenArticles: [[3, 3]] }, 10));
    const after = finishVisit(before, false);
    expect(sent(before, after)).toEqual({ group: "local.talk", read: [3] });
    expect(newlyRead(before, after)).toBe(1);
  });

  it("leaves older articles alone that the menu did not have", () => {
    const menu = menuOf([1, 1]);
    const threads = menu.threads.map((thread) => ({ ...thread, articles: thread.articles.map((article) => ({ ...article, number: article.number + 100 })) }));
    const before = seeAll(beginVisit({ ...menu, threads, through: 110, olderUnread: 40 }, 10));
    const after = finishVisit(before, true);
    expect(sent(before, after)).toEqual({ group: "local.talk", read: [[101, 102]] });
    expect(unreadCount(after)).toBe(40);
  });
});

it("what a rule selected is released without a mark", () => {
  const before = beginVisit(example as unknown as Menu, 10);
  expect(changedMarks("g", before.marks, choose(before, [4], false).marks)).toBeUndefined();
  expect(requestOf(changedMarks("g", before.marks, choose(before, [2], false).marks)!)).toEqual({ group: "g", unread: [2] });
});
