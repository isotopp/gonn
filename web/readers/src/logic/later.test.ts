import { afterEach, describe, expect, it, vi } from "vitest";
import example from "../../../../internal/readerapi/testdata/later.json";
import type { Api, LaterList } from "./api";
import { fakeSite, key, offline, refusal, settled, testApp } from "./testing";
import { rowsOf } from "./visit";

async function site(hash = "#/group/a", api: Partial<Api> = {}, gonn = fakeSite({ a: [1, 3, 1], b: [1, 1] })) {
  const test = testApp({ ...gonn.site, ...api }, hash);
  await test.app.start();
  await settled();
  test.app.measure(9);
  const press = async (...names: string[]) => {
    for (const name of names) {
      test.app.press(name === "UNDO" ? key("z", { ctrl: true }) : key(name === "SPACE" ? " " : name), "page");
      await settled();
      test.app.measure(9);
    }
  };
  const states = (group: string) => [...gonn.states.get(group)!.values()].map((state) => state[0]).join("");
  const list = () => test.app.state.later?.articles.map(({ group, number }) => `${group}${number}`).join(" ");
  return { ...test, gonn, press, states, list, sent: () => test.api.marks.mock.calls.map(([marks]) => marks) };
}

describe("keeping in the menu", () => {
  it("takes L and a label, and again it releases", async () => {
    const { app, press, states, sent } = await site();
    await press("L", "b");
    expect(sent()).toEqual([{ group: "a", later: [[2, 4]] }]);
    expect(rowsOf(app.state.visit!).map(({ later }) => later)).toEqual([false, true, false]);
    expect(app.state.message).toMatchObject({ text: "3 articles kept for later", undo: true });
    await press("L", "b");
    expect(states("a")).toBe("uuuuu");
    await press("UNDO");
    expect(states("a")).toBe("ulllu");
    await press("UNDO", "ArrowDown", "L", "L");
    expect(states("a")).toBe("ulllu");
  });

  it("ends with another key, and a held L is none", async () => {
    const { app, press, sent } = await site();
    app.press(key("L"), "page");
    app.press(key("L", { repeat: true }), "page");
    expect(app.state.awaiting).toBe("later");
    await press("Escape", "a");
    expect([[...app.state.visit!.chosen], sent()]).toEqual([[1], []]);
  });

  it("survives the end of the group, X, and choosing and releasing", async () => {
    const { press, states } = await site();
    await press("L", "a", "a", "a");
    expect(states("a")).toBe("luuuu");
    await press("SPACE");
    expect(states("a")).toBe("lrrrr");
    await press("UNDO", "X");
    expect(states("a")).toBe("lrrrr");
  });

  it("shows on another device", async () => {
    const { press, gonn } = await site();
    await press("L", "b", "SPACE");
    const other = await site("#/group/a", {}, gonn);
    expect(rowsOf(other.app.state.visit!).map(({ source, later }) => [source.subject, later])).toEqual([["T2", true]]);
  });

  it("ends when the article is read", async () => {
    const { press, states } = await site();
    await press("L", "a", "a", "SPACE", "SPACE");
    expect(states("a")).toBe("rrrrr");
  });
});

describe("keeping while reading", () => {
  it("goes on to the next article, and undo comes back", async () => {
    const { app, press, states } = await site();
    await press("a", "c", "SPACE", "l");
    expect(app.shown).toEqual({ group: "a", number: 5 });
    expect(app.state.message?.text).toBe("1 article kept for later");
    await press("UNDO");
    expect(app.shown).toEqual({ group: "a", number: 1 });
    await press("l", "l");
    expect(app.state.place).toEqual({ screen: "group", group: "b" });
    expect(states("a")).toBe("lrrrl");
    await press("UNDO");
    expect(states("a")).toBe("luuus");
  });

  it("of an article that is only looked at stays there", async () => {
    const { app, press, states } = await site();
    await press("ArrowRight", "l");
    expect([app.screen, states("a")]).toEqual(["article", "luuuu"]);
    await press("l");
    expect(states("a")).toBe("uuuuu");
  });
});

describe("the list over all groups", () => {
  const kept = async (api: Partial<Api> = {}) => {
    const test = await site("#/group/a", api);
    await test.press("L", "a", "L", "c", "N", "L", "a");
    test.app.go({ screen: "later" });
    await settled();
    return test;
  };

  it("has its place in the address, and shows gonn's example", async () => {
    const { app, address, list } = await site("#/later", { later: async () => example as LaterList });
    expect([app.screen, list(), address.hash]).toEqual(["later", "local.other1 local.talk2", "#/later"]);
  });

  it("is read from the first to the last, which ends the keeping", async () => {
    const { app, press, states, list } = await kept();
    expect([list(), app.goText]).toEqual(["b1 a5 a1", "Read 3 articles"]);
    await press("SPACE");
    expect([app.screen, app.shown, app.goText]).toEqual(["article", { group: "b", number: 1 }, "Next article"]);
    await press("SPACE", "l", "SPACE");
    expect([app.screen, list()]).toEqual(["later", "a5"]);
    expect([states("a"), states("b")]).toEqual(["ruuul", "ru"]);
    expect(app.state.groups?.groups.map(({ unread }) => unread)).toEqual([4, 1]);
    await press("UNDO");
    expect([app.shown, states("a")]).toEqual([{ group: "a", number: 1 }, "luuul"]);
  });

  it("does not mark an article that did not load, or that the reader leaves with =", async () => {
    const { app, press, states } = await kept({ article: () => Promise.reject(refusal("internal", 500)) });
    await press("SPACE", "SPACE");
    expect(app.shown).toEqual({ group: "b", number: 1 });
    await press("=");
    expect([app.screen, states("b")]).toEqual(["later", "lu"]);
  });

  it("releases a row, with undo", async () => {
    const { app, press, states, list } = await kept();
    await press("ArrowDown", "ArrowDown", "l");
    expect([list(), states("a")]).toEqual(["b1 a1", "luuuu"]);
    expect(app.state.cursor).toBe("a/1");
    await press("UNDO");
    expect([list(), states("a")]).toEqual(["b1 a5 a1", "luuul"]);
  });

  it("a message with Undo goes when Undo would mean something else", async () => {
    const { app, press } = await kept();
    expect(app.state.message?.text).toBe("1 article kept for later");
    await press("SPACE", "SPACE");
    expect(app.state.message).toBeUndefined();
  });

  it("is loaded again if it was changed while it came, and after a failure", async () => {
    vi.useFakeTimers();
    const test = await kept();
    let answer: () => void = () => undefined;
    const old = { articles: test.app.state.later!.articles, more: false };
    test.app.go({ screen: "groups" });
    test.api.later.mockImplementationOnce(() => new Promise((resolve) => (answer = () => resolve(old))));
    test.app.go({ screen: "later" });
    await settled();
    await test.press("ArrowDown", "l");
    answer();
    await settled();
    expect(test.list()).toBe("a5 a1");
    test.app.go({ screen: "groups" });
    test.api.later.mockRejectedValueOnce(offline());
    test.app.go({ screen: "later" });
    await settled();
    expect(test.app.state.laterProblem).not.toBe("");
    await vi.advanceTimersByTimeAsync(5_000);
    await settled();
    expect([test.app.state.laterProblem, test.list()]).toEqual(["", "a5 a1"]);
  });

  afterEach(() => void vi.useRealTimers());

  it("shows nothing of it to the next user, also if it comes late", async () => {
    const test = await kept();
    let answer: () => void = () => undefined;
    const old = { articles: test.app.state.later!.articles, more: false };
    test.app.go({ screen: "groups" });
    test.api.later.mockImplementationOnce(() => new Promise((resolve) => (answer = () => resolve(old))));
    test.app.go({ screen: "later" });
    await settled();
    await test.app.logout();
    test.api.login.mockResolvedValueOnce({ username: "bob", postIdentity: null, motd: null });
    await test.app.login("bob", "x");
    answer();
    await settled();
    expect(test.app.state.later).toBeUndefined();
  });

  it("is empty after the last, and leads back to the groups", async () => {
    const { app, press } = await site("#/later");
    expect(app.goText).toBe("My groups");
    await press("SPACE");
    expect(app.state.place.screen).toBe("groups");
  });
});

it("an article looked at in another group is kept there, and undo does not call it read", async () => {
  const { app, press, sent } = await site();
  app.peek({ group: "b", number: 1 });
  await settled();
  await press("l", "UNDO");
  expect(sent()).toEqual([{ group: "b", later: [1] }, { group: "b", unread: [1] }]);
  expect(app.screen).toBe("article");
});

it("n marks nothing that is not on the screen", async () => {
  const gonn = fakeSite({ a: [1, 1], b: [1] });
  gonn.site.marks!({ group: "a", later: [1, 2] });
  const { app, press, states } = await site("#/later", { article: async () => { throw offline(); } }, gonn);
  await press("SPACE", "n");
  expect([states("a"), app.state.later?.at]).toEqual(["ll", 1]);
  const slow = await site("#/later", { article: () => new Promise(() => undefined) }, gonn);
  await slow.press("SPACE", "n");
  expect(slow.states("a")).toBe("ll");
});

it("a narrow window shows no labels, so keeping takes the row of the cursor", async () => {
  const { app, press, states } = await site();
  app.setNarrow(true);
  await press("ArrowDown");
  app.run("later");
  await settled();
  expect([states("a"), app.state.awaiting]).toEqual(["ulllu", undefined]);
  app.run("openLabel");
  expect(app.state.awaiting).toBeUndefined();
});

it("an unread article that is chosen in the tree of a kept one is marked read, and undo takes that back", async () => {
  const gonn = fakeSite({ a: [3] });
  gonn.site.marks!({ group: "a", later: [1] });
  const { app, press, states } = await site("#/later", {}, gonn);
  await press("SPACE", "o");
  app.readInTree(2);
  await settled();
  expect([states("a"), app.state.tree?.articles.map(({ state }) => state)]).toEqual(["lru", ["later", "read", "unread"]]);
  await press("UNDO");
  expect([states("a"), app.state.tree?.articles.map(({ state }) => state)]).toEqual(["luu", ["later", "unread", "unread"]]);
});
