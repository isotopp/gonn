// The flow as a sequence of keys, with the marks that are sent.

import { describe, expect, it, vi } from "vitest";
import type { Api, Menu } from "./api";
import { fakeSite, key, refusal, settled, testApp } from "./testing";
import { texts } from "./texts";
import { rowsOf } from "./visit";

/** Groups a, b and c with these threads, pages of four rows, and keys. */
async function site(sizes: Record<string, number[]>, { api = {}, menus = {}, rows = 4, gonn = fakeSite(sizes, menus) }: { api?: Partial<Api>; menus?: Record<string, Partial<Menu>>; rows?: number; gonn?: ReturnType<typeof fakeSite> } = {}) {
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
  return { ...test, press, sent, where, states: gonn.states };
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
      { group: "a", read: [1, [4, 7]] },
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

  it("waits for a menu that is loading, and loads one again that failed", async () => {
    let answer: (() => void) | undefined;
    let fail: (() => void) | undefined;
    const gonn = fakeSite({ a: [1], b: [1] });
    const { app, api, press, where } = await site({ a: [1], b: [1] }, { gonn, api: {
      menu: async (group) => {
        if (group === "a") {
          await new Promise<void>((resolve, reject) => {
            answer = resolve;
            fail = () => reject(refusal("internal", 500));
          });
        }
        return gonn.site.menu!(group);
      },
    } });
    await press("SPACE SPACE SPACE");
    expect([where(), app.goText]).toEqual(["a menu undefined", texts.starting]);
    fail!();
    await settled();
    expect(app.goText).toBe(texts.tryAgain);
    const asked = api.menu.mock.calls.length;
    await press("SPACE SPACE");
    expect(api.menu).toHaveBeenCalledTimes(asked + 1);
    answer!();
    await settled();
    expect([where(), app.goText]).toEqual(["a menu undefined", "Next group: b"].map((text) => text.replace("undefined", "1")));
    await press("N");
    expect(where()).toBe("b menu 1");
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

  it("stays unread on the page that N and P leave, which go around the groups", async () => {
    const { press, sent, where, app } = await site({ a: [1, 1, 1, 1, 1], b: [1], c: [1] });
    await press("SPACE N");
    expect(where()).toBe("b menu 1");
    await press("P P N");
    expect(where()).toBe("a menu 1");
    expect(sent()).toEqual([]);
    expect(app.state.message).toBeUndefined();
  });

  it("is marked with a way back when the group is left, but for the page on the screen", async () => {
    const leave: Record<string, (test: Awaited<ReturnType<typeof site>>) => unknown> = {
      N: ({ press }) => press("N"),
      P: ({ press }) => press("P"),
      "G or Groups": ({ app }) => app.go({ screen: "groups" }),
      back: ({ app, address }) => {
        address.hash = "#/";
        app.addressChanged();
      },
    };
    for (const [name, go] of Object.entries(leave)) {
      const test = await site({ a: [1, 1, 1, 1, 1], b: [1], c: [1] });
      await test.press("SPACE b SPACE");
      await go(test);
      await settled();
      expect([name, test.sent()]).toEqual([name, [{ group: "a", read: [1, [3, 4]], selected: [2] }]]);
      expect(test.app.state.message).toMatchObject({ text: "a: 3 articles marked read", undo: true });
      expect(test.app.state.groups?.groups[0]?.unread).toBe(2);
      test.app.undo();
      await settled();
      expect(test.sent().at(-1)).toEqual({ group: "a", unread: [1, [3, 4]] });
      expect(test.where()).toBe("a menu 2");
    }
  });

  it("is also marked when the group is left while reading", async () => {
    const { press, sent } = await site({ a: [1, 1, 1], b: [1] });
    await press("SPACE a SPACE N");
    expect(sent()).toEqual([{ group: "a", read: [[2, 3]], selected: [1] }]);
  });

  it("stays unread on a page that the reader went back to, and with the setting", async () => {
    const { app, press, sent } = await site({ a: [1, 1, 1, 1, 1], b: [1], c: [1] });
    await press("SPACE SPACE < N");
    expect(sent()).toEqual([]);
    app.changeSetting("keep-passed-over", true);
    await press("P SPACE N");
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

  it("a finish sends only what the menu had, and what another device made unread comes back", async () => {
    const gonn = fakeSite({ a: [1, 1, 1], b: [1] });
    gonn.states.get("a")!.set(1, "read");
    const { app, press, sent, where, states } = await site({}, { gonn });
    await press("SPACE");
    states.get("a")!.set(1, "unread");
    await press("SPACE");
    expect(sent()).toEqual([{ group: "a", read: [[2, 3]] }]);
    expect(where()).toBe("b menu 1");
    expect(app.state.groups?.groups[0]?.unread).toBe(1);
    await press("SPACE");
    expect(where()).toBe("a menu 1"); // It is news.
  });

  /** gonn counts article 3 of group a, but has it in no menu. */
  const cancelled = (gonn: Partial<Api>): Partial<Api> => ({
    menu: async (group, all) => {
      const menu = await gonn.menu!(group, all);
      const threads = menu.threads.filter(({ articles }) => group !== "a" || articles[0]!.number !== 3);
      return { ...menu, threads };
    },
  });

  it("a finish clears cancelled numbers once nothing else is left, and undo brings back only its own", async () => {
    const gonn = fakeSite({ a: [1, 1, 1], b: [1] });
    const { app, press, sent, states } = await site({ a: [1, 1, 1], b: [1] }, { gonn, api: cancelled(gonn.site) });
    await press("SPACE SPACE");
    expect(sent()).toEqual([{ group: "a", read: [[1, 2]] }, { group: "a", read: [[1, 3]] }]);
    expect(app.state.groups?.groups[0]?.unread).toBe(0);
    app.undo();
    await settled();
    expect([...states.get("a")!.values()]).toEqual(["unread", "unread", "read"]);
  });

  it("a group with kept articles is not offered again for cancelled ones", async () => {
    const gonn = fakeSite({ a: [1, 1, 1], b: [1] });
    const { app, press, sent, where } = await site({ a: [1, 1, 1], b: [1] }, { gonn, api: cancelled(gonn.site) });
    await press("SPACE Enter");
    expect([where(), app.goText]).toEqual(["b menu 1", "Finish"]);
    await press("SPACE");
    expect([where(), app.goText]).toEqual(["groups", "Look for news"]);
    expect(sent()).toEqual([{ group: "b", read: [1] }]);
  });

  it("an undo in time keeps the group from being cleared", async () => {
    const gonn = fakeSite({ a: [1, 1, 1], b: [1] });
    const { app, press, sent } = await site({ a: [1, 1, 1], b: [1] }, { gonn, api: cancelled(gonn.site) });
    await press("SPACE");
    app.press(key(" "), "page");
    app.undo();
    await settled();
    expect(sent()).toEqual([{ group: "a", read: [[1, 2]] }, { group: "a", unread: [[1, 2]] }]);
  });

  it("an empty group finishes numbers whose articles are gone", async () => {
    const { press, sent, where } = await site({ a: [1], b: [] }, { menus: { a: { threads: [], through: 7 } } });
    await press("SPACE SPACE");
    expect(sent()).toEqual([{ group: "a", read: [[1, 7]] }]);
    expect(where()).toBe("groups");
  });
});

describe("a page that the browser shows again from its history", () => {
  /** The newsreader in a tab, which went to another page and came back. `state` is what it left in the history. */
  async function again(gonn: ReturnType<typeof fakeSite>, hash: string, state: unknown, rows = 4) {
    const test = testApp(gonn.site, hash);
    test.address.state = state;
    await test.app.start();
    test.app.measure(rows);
    await settled();
    return test;
  }

  it("is on the same page of the menu, with what was passed over still to be marked", async () => {
    const gonn = fakeSite({ a: [1, 1, 1, 1, 1, 1, 1, 1, 1] });
    const { app, address, press, sent, where } = await site({}, { gonn });
    await press("SPACE SPACE");
    expect(where()).toBe("a menu 2");
    const back = await again(gonn, address.hash, address.state);
    expect(back.app.state.visit?.starts.length).toBe(2);
    expect(back.app.state.visit?.cursor).toBe(0);
    expect(back.app.goText).toBe(app.goText);
    expect([...back.app.state.visit!.seen]).toEqual([1, 2, 3, 4]);
    expect([...sent(), ...back.api.marks.mock.calls]).toEqual([]);
    back.app.press(key(" "), "page");
    back.app.press(key(" "), "page");
    await settled();
    expect(back.api.marks.mock.calls.map(([marks]) => marks)).toEqual([{ group: "a", read: [[1, 9]] }]);
  });

  it("shows the article that was being read, and marks nothing on the way", async () => {
    const gonn = fakeSite({ a: [1, 2, 1, 1] });
    const { address, press, where } = await site({}, { gonn });
    await press("SPACE a b SPACE SPACE");
    expect(where()).toBe("a article 2");
    await settled();
    const read = () => [...gonn.states.get("a")!].filter(([, state]) => state === "read").map(([number]) => number);
    expect(read()).toEqual([1]);
    const back = await again(gonn, address.hash, address.state);
    expect(back.app.screen).toBe("article");
    expect(back.app.shown).toEqual({ group: "a", number: 2 });
    expect(back.app.state.visit?.reading?.then).toBe("finish");
    expect(back.api.marks).not.toHaveBeenCalled();
    expect(read()).toEqual([1]);
  });

  it("begins at the first page when the menu no longer has the place", async () => {
    const gonn = fakeSite({ a: [1, 2, 1, 1] });
    const { address, press } = await site({}, { gonn });
    await press("SPACE a b SPACE SPACE");
    await settled();
    for (const number of [2, 3]) {
      gonn.states.get("a")!.set(number, "read"); // Read on another device.
    }
    const back = await again(gonn, address.hash, address.state);
    expect(back.app.screen).toBe("menu");
    expect(back.app.state.visit?.starts.length).toBe(1);
    expect(back.api.marks).not.toHaveBeenCalled();
  });

  it("is not looked at when the reader goes back within the app", async () => {
    const gonn = fakeSite({ a: [1, 1, 1, 1, 1, 1, 1, 1, 1], b: [1] });
    const { app, address, press, where } = await site({}, { gonn });
    await press("SPACE SPACE");
    const left = address.state;
    app.go({ screen: "groups" });
    address.hash = "#/group/a";
    address.state = left;
    app.addressChanged();
    await settled();
    expect(where()).toBe("a menu 1");
  });
});
