// The flow as a sequence of keys, with the marks that are sent.

import { describe, expect, it, vi } from "vitest";
import type { Api, Menu } from "./api";
import { fakeSite, key, settled, testApp } from "./testing";
import { rowsOf } from "./visit";

/** Groups a, b and c with these threads, pages of four rows, and keys. */
async function site(sizes: Record<string, number[]>, { api = {}, menus = {}, rows = 4 }: { api?: Partial<Api>; menus?: Record<string, Partial<Menu>>; rows?: number } = {}) {
  const gonn = fakeSite(sizes, menus);
  const test = testApp({ ...gonn.site, ...api });
  await test.app.start();
  test.app.measure(rows);
  const press = async (keys: string) => {
    for (const name of keys.split(" ")) {
      test.app.press(key(name === "SPACE" ? " " : name), "page");
      await settled();
      test.app.measure(rows);
    }
  };
  const sent = () => test.api.marks.mock.calls.map(([marks]) => marks);
  const where = () => {
    const { place, visit } = test.app.state;
    return place.screen === "group" ? `${place.group} ${test.app.screen}${test.app.shown && "number" in test.app.shown ? ` ${test.app.shown.number}` : ""}${test.app.screen === "menu" ? ` ${visit?.starts.length}` : ""}` : place.screen;
  };
  return { ...test, press, sent, where };
}

describe("Space", () => {
  it("goes through pages, selected articles and groups, until all is done", async () => {
    const { app, press, sent, where } = await site({ a: [1, 2, 1, 1, 1, 1], b: [1] });
    const texts = [app.goText];
    const seen = [];
    for (const keys of ["SPACE", "b SPACE", "e", "a", "SPACE", "SPACE", "SPACE", "SPACE", "SPACE"]) {
      await press(keys);
      texts.push(app.goText);
      seen.push(where());
    }
    expect(texts).toEqual([
      "Start with a", "Next page", "Read 1 thread", "Read 1 thread", "Read 2 threads",
      "Next article", "Next article", "Next group: b", "Finish", "Look for news",
    ]);
    expect(seen).toEqual(["a menu 1", "a menu 2", "a menu 2", "a menu 2", "a article 2", "a article 3", "a article 6", "b menu 1", "groups"]);
    expect(sent()).toEqual([
      { group: "a", read: [2], selected: [3, 6] }, // A selection waits for a moment.
      { group: "a", read: [3] },
      { group: "a", read: [[1, 7]] },
      { group: "b", read: [1] },
    ]);
    expect(app.state.message?.text).toBe("b: 1 article marked read");
    expect(app.state.groups?.groups.map(({ unread }) => unread)).toEqual([0, 0]);
  });

  it("scrolls an article first, and a held one stops at its end", async () => {
    const { app, page, press, where } = await site({ a: [1, 1] });
    await press("SPACE a b SPACE");
    page.below = 2;
    for (let i = 0; i < 5; i++) {
      app.press(key(" ", { repeat: true }), "page");
    }
    expect(page.below).toBe(0);
    expect(where()).toBe("a article 1");
    await press("SPACE");
    expect(where()).toBe("a article 2");
  });

  it("needs nine keys for 120 threads of which five are chosen, on pages of 30", async () => {
    const { app, press, where } = await site({ a: Array(120).fill(1) }, { rows: 30 });
    await press("SPACE");
    const keys = "c SPACE f z SPACE SPACE a b SPACE";
    expect(keys.split(" ")).toHaveLength(9);
    await press(keys);
    expect(where()).toBe("a article 3");
    expect(app.state.visit?.reading?.queue).toEqual([3, 36, 56, 91, 92]);
  });
});

describe("what is not passed over", () => {
  it("stays unread with Enter", async () => {
    const { press, sent, where, app } = await site({ a: [1, 1, 1, 1, 1, 1], b: [1] });
    await press("SPACE Enter SPACE");
    expect(where()).toBe("b menu 1");
    expect(sent()).toEqual([{ group: "a", read: [[5, 6]] }]);
    expect(app.state.groups?.groups[0]?.unread).toBe(4);
    await press("SPACE");
    // Group a has nothing that is new to the reader.
    expect(where()).toBe("groups");
    expect(app.goText).toBe("Look for news");
    await press("SPACE");
    expect(app.goText).toBe("Start with a");
  });

  it("stays unread with N and P, which go around the groups", async () => {
    const { press, sent, where } = await site({ a: [1, 1, 1, 1, 1], b: [1], c: [1] });
    await press("SPACE SPACE N");
    expect(where()).toBe("b menu 1");
    await press("P P N");
    expect(where()).toBe("a menu 1");
    expect(sent()).toEqual([]);
  });

  it("stays unread with the setting, but not what rules hide", async () => {
    const { app, press, sent } = await site({ a: [1, 1] }, {
      api: { settings: async () => ({ "keep-passed-over": true }) }, menus: { a: { through: 3, hidden: 1, hiddenArticles: [[3, 3]] } },
    });
    await press("SPACE SPACE");
    expect(sent()).toEqual([{ group: "a", read: [3] }]);
    app.changeSetting("keep-passed-over", false);
    expect(app.state.settings["keep-passed-over"]).toBe(false);
  });

  it("stays unread when the browser closes, and the selection is kept", async () => {
    vi.useFakeTimers();
    const { press, sent } = await site({ a: [1, 1, 1, 1, 1, 1] });
    await press("SPACE b SPACE");
    expect(sent()).toEqual([]); // It waits a moment for the next one.
    await vi.advanceTimersByTimeAsync(700);
    expect(sent()).toEqual([{ group: "a", selected: [2] }]);
    vi.useRealTimers();
  });
});

describe("other ways through a group", () => {
  it("X passes over all pages", async () => {
    const { press, sent, where } = await site({ a: Array(9).fill(1), b: [1] });
    await press("SPACE c X SPACE");
    expect(where()).toBe("b menu 1");
    expect(sent().at(-1)).toEqual({ group: "a", read: [[1, 9]] });
  });

  it("Z reads now and comes back to the same page", async () => {
    const { app, press, sent, where } = await site({ a: Array(9).fill(1) });
    await press("SPACE SPACE Z");
    expect(app.state.message?.text).toBe("Nothing is selected.");
    await press("b Z");
    expect(app.goText).toBe("Back to the menu");
    await press("SPACE");
    expect(where()).toBe("a menu 2");
    expect(sent()).toEqual([{ group: "a", read: [6] }]);
    expect(rowsOf(app.state.visit!).map((row) => row.read)).toEqual([false, true, false, false]);
  });

  it("G goes to a group, and U leaves one for good", async () => {
    const { app, press, where, api } = await site({ a: [1], b: [1] });
    await press("SPACE G");
    expect(app.state.dialog).toBe("goTo");
    expect(app.press(key("a"), "page")).toBe(false);
    app.closeDialog();
    await press("U");
    expect(where()).toBe("b menu 1");
    expect(api.subscribe).toHaveBeenCalledWith({ version: "1", groups: ["b"] });
  });

  it("counts of other groups follow the answer, for crossposts", async () => {
    const { app, press } = await site({ a: [1], b: [1, 1] }, {
      api: { marks: async () => ({ groups: [{ name: "a", unread: 0 }, { name: "b", unread: 1 }] }) },
    });
    await press("SPACE SPACE");
    expect(app.state.groups?.groups.map(({ unread }) => unread)).toEqual([0, 1]);
  });

  it("an empty group finishes numbers whose articles are gone", async () => {
    const { press, sent, where } = await site({ a: [1], b: [] }, { menus: { a: { threads: [], through: 7 } } });
    await press("SPACE SPACE");
    expect(sent()).toEqual([{ group: "a", read: [[1, 7]] }]);
    expect(where()).toBe("groups");
  });
});
