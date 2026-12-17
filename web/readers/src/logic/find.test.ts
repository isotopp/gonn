import { afterEach, describe, expect, it } from "vitest";
import type { Menu } from "./api";
import { findThreads } from "./find";
import { fakeSite, key, menuOf, settled, testApp } from "./testing";
import { beginVisit, pageNumber, rowsOf } from "./visit";

let fit = 9;
afterEach(() => void (fit = 9));

async function site(sizes: readonly number[] = [1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1], menu: Partial<Menu> = {}) {
  const gonn = fakeSite({ a: sizes, b: [1] }, { a: menu });
  const test = testApp(gonn.site, "#/group/a");
  await test.app.start();
  await settled();
  test.app.measure(fit);
  const press = async (...names: string[]) => {
    for (const name of names) {
      test.app.press(name === "UNDO" ? key("z", { ctrl: true }) : key(name === "SPACE" ? " " : name), "page");
      await settled();
      test.app.measure(fit);
    }
  };
  const find = (query: string) => {
    test.app.press(key("/"), "page");
    test.app.find(query);
    test.app.measure(fit);
    test.app.press(key("Enter"), "filter");
  };
  const states = () => [...gonn.states.get("a")!.values()].map((state) => state[0]).join("");
  const rows = () => rowsOf(test.app.state.visit!).map((row) => `${row.source.subject}${row.chosen === "none" ? "" : "+"}`).join(" ");
  return { ...test, gonn, press, find, rows, states };
}

describe("what matches", () => {
  const names = [["Crème brûlée", "Zoë"], ["GROẞE Straße", "Łukasz"], ["Re: plain", "Anna"], ["Привет", "Ёжик"]];
  const visit = beginVisit(menuOf([1, 1, 1, 1, 2], "a", {
    threads: menuOf([1, 1, 1, 1, 2]).threads.map((thread, at) => {
      const [subject, from] = names[at] ?? ["Talk", "Anna"];
      return { ...thread, subject: subject!, articles: thread.articles.map((article, depth) => ({ ...article, from: depth > 0 ? "Örjan" : from! })) };
    }),
  }), 9);
  const found = (query: string) => [...findThreads(visit, query)];

  it.each([
    ["brulee", [0]], ["BRÛLÉE crème", [0]], ["zoe", [0]], ["strasse", [1]], ["grosse", [1]], ["lukasz", [1]], ["ежик привет", [3]],
    ["anna", [2, 4]], ["orjan", [4]], ["anna talk", [4]], ["talk plain", []], ["nothing", []], [".*", []], ["  ", [0, 1, 2, 3, 4]],
  ])("%s", (query, threads) => expect(found(query)).toEqual(threads));
});

describe("a search in the menu", () => {
  it("has labels, and Escape brings back the page with the selection", async () => {
    fit = 4;
    const { app, press, find, rows } = await site();
    await press("PageDown", "ArrowDown", "b");
    expect(rows()).toBe("T5 T6+ T7 T8");
    find("t1");
    expect([rows(), pageNumber(app.state.visit!).pages]).toEqual(["T1 T10 T11 T12", 1]);
    await press("c");
    expect(rows()).toBe("T1 T10 T11+ T12");
    await press("Escape");
    expect([rows(), pageNumber(app.state.visit!).page, app.state.visit!.cursor]).toEqual(["T5 T6+ T7 T8", 2, 1]);
    expect([...app.state.visit!.chosen]).toEqual([6, 11]);
  });

  it("filters while the reader types, and the field keeps its keys", async () => {
    const { app, rows } = await site();
    app.press(key("/"), "page");
    expect(app.state.visit!.found?.typing).toBe(true);
    for (const query of ["t", "t1", "t12"]) {
      app.find(query);
    }
    expect(rows()).toBe("T12");
    expect(app.press(key("a"), "filter")).toBe(false);
    expect(app.press(key(" "), "filter")).toBe(false);
    app.find("t1x");
    expect(rows()).toBe("");
    app.press(key("Escape"), "filter");
    expect(app.state.visit!.found).toBeUndefined();
    expect(rows()).toContain("T1 T2");
  });

  it("selects all matches on all pages, or releases them, with undo", async () => {
    fit = 4;
    const { app, press, find } = await site();
    find("t");
    await press("*");
    expect([app.state.visit!.chosen.size, app.state.message?.text]).toEqual([12, "12 articles selected"]);
    await press("*");
    expect(app.state.visit!.chosen.size).toBe(0);
    await press("UNDO", "UNDO");
    expect(app.state.visit!.chosen.size).toBe(0);
    await press("Escape", "b");
    find("t12");
    await press("*");
    expect([...app.state.visit!.chosen]).toEqual([2, 12]);
  });

  it("marks nothing with Space, which leads back after the last page", async () => {
    fit = 4;
    const { app, press, find, rows, states } = await site();
    find("t");
    await press("SPACE", "SPACE");
    expect([pageNumber(app.state.visit!).page, app.goText]).toEqual([3, "All threads again"]);
    await press("SPACE");
    expect([app.state.visit!.found, rows(), states()]).toEqual([undefined, "T1 T2 T3 T4", "uuuuuuuuuuuu"]);
    // And the group is finished as if there had been no search.
    find("t3");
    await press("SPACE", "SPACE", "N");
    expect([app.state.place, states()]).toEqual([{ screen: "group", group: "b" }, "rrrruuuuuuuu"]);
  });

  it("left with N marks only what was passed before", async () => {
    fit = 4;
    const { press, find, states } = await site();
    await press("SPACE");
    find("t1");
    await press("SPACE", "N");
    expect(states()).toBe("rrrruuuuuuuu");
    const other = await site();
    other.find("t1");
    await other.press("X");
    expect(other.states()).toBe("uuuuuuuuuuuu");
    expect(other.app.state.message?.text).toContain("Esc");
  });

  it("reads what is selected with Z, and comes back to the result", async () => {
    const { app, press, find, rows, states } = await site();
    find("t12");
    await press("a", "Z");
    expect(app.shown).toEqual({ group: "a", number: 12 });
    await press("SPACE");
    expect([app.screen, rows(), states()]).toEqual(["menu", "T12", "uuuuuuuuuuur"]);
  });
});

it("5,000 articles", () => {
  // Each with a subject of common length and an author of its own.
  const { threads } = menuOf(Array.from({ length: 2500 }, () => 2));
  const visit = beginVisit(menuOf([], "a", { threads: threads.map((thread) => ({
    ...thread, subject: `${thread.subject} Über die Größe der Fähre nach Ærø und zurück im Frühjahr`,
    articles: thread.articles.map((article) => ({ ...article, from: `Jürgen Müller ${article.number}` })),
  })) }), 30);
  const start = performance.now();
  expect(findThreads(visit, "t249").length).toBe(11);
  const first = performance.now() - start;
  findThreads(visit, "t2499");
  console.info(`first ${first.toFixed(1)} ms, then ${(performance.now() - start - first).toFixed(1)} ms`);
  expect(first).toBeLessThan(500);
});
