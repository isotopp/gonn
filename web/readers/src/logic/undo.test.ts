import { describe, expect, it, vi } from "vitest";
import example from "../../../../internal/readerapi/testdata/article.json";
import type { Api, Article } from "./api";
import { fakeSite, key, offline, refusal, settled, testApp } from "./testing";
import { rowsOf } from "./visit";

/** Groups a with six threads of one article, and b with a thread of three and one of one. */
async function site(api: Partial<Api> = {}) {
  const gonn = fakeSite({ a: [1, 1, 1, 1, 1, 1], b: [3, 1] });
  const test = testApp({ ...gonn.site, ...api });
  await test.app.start();
  test.app.measure(4);
  const press = async (keys: string) => {
    for (const name of keys.split(" ")) {
      test.app.press(name === "UNDO" ? key("z", { ctrl: true }) : key(name === "SPACE" ? " " : name), "page");
      await settled();
      test.app.measure(4);
    }
  };
  const states = (group: string) => [...gonn.states.get(group)!.values()].map((state) => state[0]).join("");
  const page = () => rowsOf(test.app.state.visit!).map((row) => row.source.subject + (row.chosen === "all" ? "+" : "")).join(" ");
  const sent = () => test.api.marks.mock.calls.at(-1)?.[0];
  const unread = () => test.app.state.groups?.groups.map((group) => group.unread);
  return { ...test, press, states, page, sent, unread };
}

describe("undo", () => {
  it("after a page goes back to it, and keeps what was chosen since", async () => {
    const { app, press, page } = await site();
    await press("SPACE b SPACE a UNDO");
    expect(page()).toBe("T1 T2+ T3 T4");
    expect(app.state.visit?.seen.size).toBe(0);
    await press("Enter");
    expect(page()).toBe("T5+ T6");
  });

  it("after a group brings it back from the next one, with the marks", async () => {
    const { app, press, page, states, sent, unread, address } = await site();
    await press("SPACE SPACE SPACE");
    expect([app.state.place, states("a"), unread()]).toEqual([{ screen: "group", group: "b" }, "rrrrrr", [0, 4]]);
    expect(app.state.message).toMatchObject({ text: "a: 6 articles marked read", undo: true });
    app.undo();
    await settled();
    expect(app.state.message?.text).toBe("Taken back: 6 articles are unread again");
    expect(sent()).toEqual({ group: "a", unread: [[1, 6]] });
    expect([states("a"), unread(), page(), address.hash]).toEqual(["uuuuuu", [6, 4], "T5 T6", "#/group/a"]);
    await press("UNDO");
    expect(page()).toBe("T1 T2 T3 T4");
  });

  it("after the last article of a group brings back the article and the selection", async () => {
    const { app, press, states, sent } = await site();
    await press("SPACE b c SPACE SPACE SPACE SPACE");
    expect(app.state.place).toEqual({ screen: "group", group: "b" });
    await press("UNDO");
    expect(sent()).toEqual({ group: "a", unread: [1, [4, 6]], selected: [3] });
    expect(states("a")).toBe("ursuuu");
    expect(app.shown).toEqual({ group: "a", number: 3 });
    await press("UNDO");
    expect(app.shown).toEqual({ group: "a", number: 2 });
    expect(states("a")).toBe("ussuuu");
    await press("UNDO");
    expect(app.screen).toBe("menu");
  });

  it("after a skipped thread brings it back", async () => {
    const { app, press, states } = await site();
    await press("SPACE N a b SPACE k");
    expect(app.state.message).toMatchObject({ text: "3 articles marked read", undo: true });
    expect(states("b")).toBe("rrrs");
    await press("UNDO");
    expect(states("b")).toBe("ssss");
    expect(app.shown).toEqual({ group: "b", number: 1 });
  });

  it("after unsubscribing brings the group back to its place, from the list and from its menu", async () => {
    const { app, press, api } = await site();
    const names = () => app.state.groups?.groups.map(({ name, unread }) => `${name} ${unread}`);
    await press("ArrowDown U UNDO");
    expect(names()).toEqual(["a 6", "b 4"]);
    expect(app.state.cursor).toBe("a");
    expect(api.subscribe.mock.calls.map(([list]) => list.groups)).toEqual([["b"], ["a", "b"]]);
    await press("SPACE b U");
    expect(app.state.place).toEqual({ screen: "group", group: "b" });
    await press("UNDO");
    expect(app.state.place).toEqual({ screen: "group", group: "a" });
    expect(app.state.visit?.chosen).toEqual(new Set([2]));
    expect(app.state.message?.text).toBe("Subscribed to a again");
  });

  it("holds for ten actions", async () => {
    const { app, press } = await site({ menu: async (group) => (await fakeSite({ [group]: Array(60).fill(1) }).site.menu!(group)) });
    await press(`SPACE ${Array(12).fill("SPACE").join(" ")}`);
    expect(app.state.visit?.starts).toHaveLength(13);
    await press(Array(11).fill("UNDO").join(" "));
    expect(app.state.visit?.starts).toHaveLength(3);
    expect(app.state.message?.text).toBe("There is nothing to take back.");
  });

  it("does not run into an article that is gone for ever", async () => {
    const { app, press, states } = await site({
      article: async () => { throw refusal("not_found", 404); },
    });
    await press("SPACE SPACE a SPACE");
    expect(app.state.place).toEqual({ screen: "group", group: "b" });
    await press("UNDO");
    expect([app.state.place, app.screen]).toEqual([{ screen: "group", group: "a" }, "article"]);
    expect(states("a")).toBe("uuuusu");
    await press("SPACE");
    expect(app.state.place).toEqual({ screen: "group", group: "b" });
  });

  it("is not mistaken for articles read elsewhere while its marks wait", async () => {
    vi.useFakeTimers();
    const gonn = fakeSite({ a: [1, 1], b: [1] });
    const { app, api } = testApp(gonn.site, "#/group/a");
    await app.start();
    await settled();
    app.press(key(" "), "page"); // Now gonn has the articles of a as read.
    await settled();
    api.marks.mockRejectedValue(offline());
    app.undo();
    await settled();
    expect(app.state.offline).toBe(true);
    api.marks.mockRejectedValue(refusal("unavailable", 503)); // The connection is back, but marks still have to wait.
    const menus = () => api.menu.mock.calls.filter(([group]) => group === "a").length;
    const before = menus();
    await vi.advanceTimersByTimeAsync(2_000);
    await settled();
    expect([app.state.offline, app.marksWait, menus()]).toEqual([false, true, before]);
    api.marks.mockImplementation(gonn.site.marks!);
    await vi.advanceTimersByTimeAsync(30_000);
    await settled();
    expect([app.marksWait, menus()]).toEqual([false, before + 1]);
    expect(rowsOf(app.state.visit!).map(({ read }) => read)).toEqual([false, false]);
    expect([...gonn.states.get("a")!.values()]).toEqual(["unread", "unread"]);
    vi.useRealTimers();
  });

  it("leaves a text field its own undo", async () => {
    const { app } = await site({ article: async () => example as unknown as Article });
    expect(app.press(key("z", { ctrl: true }), "field")).toBe(false);
    expect(app.press(key("z", { meta: true }), "page")).toBe(true);
  });
});

describe("what the reader did after the action stays", () => {
  const chosen = (app: Awaited<ReturnType<typeof site>>["app"]) => [...app.state.visit!.chosen];

  it("when he left the group", async () => {
    const { app, press, states } = await site();
    await press("SPACE");
    app.markRow(0, "read");
    await press("c");
    app.go({ screen: "group", group: "b" });
    await settled();
    await press("UNDO");
    expect([app.state.place, chosen(app), states("a")]).toEqual([{ screen: "group", group: "a" }, [3], "uusuuu"]);
    await press("SPACE SPACE");
    expect(app.shown).toEqual({ group: "a", number: 3 });
  });

  it("when he opened the group again and chose there", async () => {
    const { app, press, states } = await site();
    await press("SPACE");
    app.markRow(0, "read");
    app.go({ screen: "group", group: "b" });
    app.go({ screen: "group", group: "a" });
    await settled();
    await press("b L c"); // T3, and T4 for later.
    expect(states("a")).toBe("rusluu");
    await press("UNDO");
    expect([chosen(app), states("a")]).toEqual([[3], "rusuuu"]);
    await press("UNDO");
    expect([chosen(app), states("a")]).toEqual([[3], "uusuuu"]);
  });
});

it("undo of keeping an article that the menu does not have leaves it unread", async () => {
  const { app, press, sent } = await site();
  await press("SPACE");
  app.peek({ group: "a", number: 40 });
  await settled();
  await press("l");
  expect(sent()).toEqual({ group: "a", later: [40] });
  await press("UNDO");
  expect(sent()).toEqual({ group: "a", unread: [40] });
});
