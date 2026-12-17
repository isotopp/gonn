import { afterEach, describe, expect, it, vi } from "vitest";
import type { Api, MarksRequest } from "./api";
import type { ChoiceId } from "./catchup";
import { fakeSite, key, offline, settled, testApp } from "./testing";
import { rowsOf } from "./visit";

const many = Array.from({ length: 501 }, () => 1);
afterEach(() => void vi.useRealTimers());

async function site(hash = "#/group/a", gonn = fakeSite({ a: many, b: [1, 1] }), api: Partial<Api> = {}) {
  const test = testApp({ ...gonn.site, ...api }, hash);
  await test.app.start();
  await settled();
  const press = async (...names: string[]) => {
    for (const name of names) {
      test.app.press(name === "UNDO" ? key("z", { ctrl: true }) : key(name === "SPACE" ? " " : name), "page");
      await settled();
    }
  };
  const choose = async (choice: ChoiceId) => {
    test.app.chooseCatchUp(choice);
    await press("SPACE");
  };
  const count = (group: string, state: string) => [...gonn.states.get(group)!.values()].filter((other) => other === state).length;
  const sent = () => test.api.marks.mock.calls.map(([marks]) => marks);
  return { ...test, gonn, press, choose, count, sent };
}

describe("the question before a menu", () => {
  it("comes with more than 500 unread articles, and Space shows them all", async () => {
    const { app, press, sent, api } = await site();
    expect([app.screen, app.state.visit, app.state.asking]).toEqual(["menu", undefined, { group: "a", unread: 501, choice: "all", busy: false }]);
    expect(api.menu).not.toHaveBeenCalledWith("a");
    expect(app.goText).toBe("Show all");
    await press("SPACE");
    expect([app.state.visit?.menu.threads.length, sent()]).toEqual([501, []]);
    // Once answered, it is not asked again.
    app.go({ screen: "groups" });
    app.go({ screen: "group", group: "a" });
    await settled();
    expect(app.state.asking).toBeUndefined();
  });

  it("does not come with 500", async () => {
    const { app } = await site("#/group/a", fakeSite({ a: many.slice(1) }));
    expect([app.state.asking, app.state.visit?.menu.threads.length]).toEqual([undefined, 500]);
  });

  it("arrows choose, and nothing is sent until Space", async () => {
    const { app, press, sent } = await site();
    await press("ArrowDown");
    expect([app.state.asking?.choice, app.goText, sent()]).toEqual(["newest-100", "Show the newest 100, and mark the rest read", []]);
    await press("ArrowUp", "ArrowUp");
    expect(app.state.asking?.choice).toBe("all");
  });

  it("the newest", async () => {
    const { app, press, choose, sent, count } = await site();
    await choose("newest-100");
    expect(sent()).toEqual([{ group: "a", read: [[1, 401]] }]);
    expect(app.state.visit!.menu.threads.map(({ articles }) => articles[0]!.number).slice(0, 2)).toEqual([402, 403]);
    expect(app.state.message).toMatchObject({ text: "a: 401 articles marked read", undo: true });
    expect(app.state.groups!.groups[0]!.unread).toBe(100);
    await press("UNDO");
    expect([count("a", "unread"), app.state.asking?.unread, app.state.visit]).toEqual([501, 501, undefined]);
  });

  it("the last days", async () => {
    vi.useFakeTimers({ now: Date.parse("2026-12-17T12:00:00Z"), toFake: ["Date"] });
    const gonn = fakeSite({ a: many });
    const { menu } = gonn.site;
    const { choose, sent, press, count } = await site("#/group/a", gonn, {
      menu: async (group, options) => {
        const answer = await menu!(group, options);
        return { ...answer, threads: answer.threads.map((thread) => ({ ...thread, articles: thread.articles.map((article) => ({ ...article, date: article.number % 2 ? "2026-12-15T00:00:00Z" : "2026-12-01T00:00:00Z" })) })) };
      },
    });
    await choose("days-3");
    expect(count("a", "unread")).toBe(251);
    expect(sent()[0]!.read!.slice(0, 2)).toEqual([2, 4]);
    await press("UNDO");
    expect(count("a", "unread")).toBe(501);
  });

  it("only what rules select, and what was kept or selected before", async () => {
    const gonn = fakeSite({ a: many });
    gonn.states.get("a")!.set(5, "later").set(6, "selected");
    await gonn.site.addRule!({ effect: "select", field: "subject", value: "T7", groups: "*", expires: null });
    await gonn.site.addRule!({ effect: "hide", field: "subject", value: "T8", groups: "*", expires: null });
    const { app, choose, press } = await site("#/group/a", gonn);
    await choose("rules");
    app.measure(9);
    expect(rowsOf(app.state.visit!).map(({ first, later, chosen, byRule }) => [first.number, later, chosen, byRule])).toEqual([[5, true, "none", false], [6, false, "all", false], [7, false, "all", true]]);
    expect(gonn.states.get("a")!.get(8)).toBe("read");
    await press("UNDO");
    expect([5, 6, 7, 8].map((number) => gonn.states.get("a")!.get(number))).toEqual(["later", "selected", "unread", "unread"]);
  });

  it("all read goes on to the next group, and leaves what is kept for later", async () => {
    const gonn = fakeSite({ a: many, b: [1] });
    gonn.states.get("a")!.set(5, "later").set(6, "selected");
    const { app, choose, count, press } = await site("#/group/a", gonn);
    await choose("read");
    expect([app.state.place, count("a", "read"), count("a", "later")]).toEqual([{ screen: "group", group: "b" }, 500, 1]);
    await press("UNDO");
    expect([app.state.place, count("a", "unread"), count("a", "selected")]).toEqual([{ screen: "group", group: "a" }, 499, 1]);
  });

  it("reaches articles that no single menu holds", async () => {
    const { app, choose, count, sent, press } = await site("#/group/a", fakeSite({ a: many }, {}, 200));
    await choose("newest-100");
    expect([count("a", "unread"), sent().length]).toEqual([100, 5]);
    expect(app.state.message?.text).toBe("a: 401 articles marked read");
    await press("UNDO");
    expect(count("a", "unread")).toBe(501);
  });

  it("without a connection it can be answered again", async () => {
    const { app, choose, api, press, sent } = await site();
    api.menu.mockRejectedValueOnce(offline());
    await choose("newest-100");
    expect([app.state.asking?.busy, app.state.asking?.choice, sent()]).toEqual([false, "newest-100", []]);
    expect(app.state.message?.text).toContain("No connection");
    await press("SPACE");
    expect(sent().length).toBe(1);
  });

  it("an answer that comes after the reader has left opens nothing", async () => {
    const { app, api, gonn, press, count } = await site();
    let answer: () => void = () => undefined;
    api.menu.mockImplementationOnce((group, options) => new Promise((resolve) => (answer = () => resolve(gonn.site.menu!(group, options)))));
    app.chooseCatchUp("newest-100");
    await press("SPACE");
    app.go({ screen: "group", group: "b" });
    await settled();
    answer();
    await settled();
    expect([app.state.place, app.state.visit?.menu.group, count("a", "unread")]).toEqual([{ screen: "group", group: "b" }, "b", 100]);
    await press("UNDO");
    expect(count("a", "unread")).toBe(501);
  });
});

it("leaving for the groups while it works stays there", async () => {
  const { app, api, gonn, press, count } = await site();
  let answer: () => void = () => undefined;
  api.menu.mockImplementationOnce((group, options) => new Promise((resolve) => (answer = () => resolve(gonn.site.menu!(group, options)))));
  app.chooseCatchUp("read");
  await press("SPACE");
  app.go({ screen: "groups" });
  answer();
  await settled();
  expect([app.screen, count("a", "unread"), app.state.message?.text]).toEqual(["groups", 0, "a: 501 articles marked read"]);
});

describe("all groups at once", () => {
  const groups = () => fakeSite({ a: [1, 1, 1], b: [1, 1], c: [1], d: [] });

  it("sends nothing before it is confirmed, and undo is one action", async () => {
    const { app, press, sent, count, address } = await site("#/catch-up", groups());
    expect([app.screen, address.hash, app.catchUpGroups.map(({ name }) => name), app.goText]).toEqual(["catchUp", "#/catch-up", ["a", "b", "c"], "My groups"]);
    app.decide("a", "read");
    app.decide("b", "newest-100");
    expect([sent(), app.goText]).toEqual([[], "Do this for 2 groups"]);
    app.decide("b", "read");
    await press("SPACE");
    expect(sent()).toEqual([{ group: "a", read: [[1, 3]] }, { group: "b", read: [[1, 2]] }]);
    expect([app.screen, app.state.message]).toEqual(["groups", expect.objectContaining({ text: "5 articles marked read in 2 groups", undo: true })]);
    await press("UNDO");
    expect([count("a", "unread"), count("b", "unread"), app.state.groups!.groups.map(({ unread }) => unread)]).toEqual([3, 2, [3, 2, 1, 0]]);
    await press("UNDO");
    expect(app.state.message?.text).toBe("There is nothing to take back.");
  });

  it("one decision for all", async () => {
    const { app, press, count } = await site("#/catch-up", groups());
    app.decideAll("read");
    app.decide("b", "leave");
    await press("SPACE");
    expect(["a", "b", "c"].map((group) => count(group, "unread"))).toEqual([0, 2, 0]);
  });

  it("stopped halfway says so, can go on, and undo takes back what was done", async () => {
    const { app, press, api, count } = await site("#/catch-up", groups());
    app.decideAll("read");
    const menu = api.menu.getMockImplementation()!;
    api.menu.mockImplementation((group, options) => (group === "b" ? Promise.reject(offline()) : menu(group, options)));
    await press("SPACE");
    expect([app.screen, app.state.message?.undo, app.state.catchUp.choices]).toEqual(["catchUp", true, { b: "read", c: "read" }]);
    expect(app.state.message?.text).toContain("3 articles marked read in 1 group");
    await press("UNDO");
    expect(count("a", "unread")).toBe(3);
  });

  it("the next user finds no decision", async () => {
    const { app, api } = await site("#/catch-up", groups());
    app.decideAll("read");
    await app.logout();
    api.login.mockResolvedValueOnce({ username: "bob", postIdentity: null, motd: null });
    await app.login("bob", "x");
    expect(app.state.catchUp.choices).toEqual({});
  });
});

it("marks wait in order without a connection", async () => {
  const { app, choose, api, gonn, count } = await site();
  let down = true;
  const { marks } = gonn.site;
  api.marks.mockImplementation((request: MarksRequest) => (down ? Promise.reject(offline()) : marks!(request)));
  await choose("newest-100");
  expect(app.state.message?.undo).toBe(true);
  down = false;
  app.tryAgain();
  await settled();
  expect(count("a", "unread")).toBe(100);
});

it("with stuck marks it tells that it is not done", async () => {
  const { app, choose, api, count } = await site("#/group/a", fakeSite({ a: many }, {}, 200));
  api.marks.mockRejectedValue(offline());
  await choose("read");
  expect(app.state.message?.text).toContain("stopped halfway");
  expect([app.state.asking?.busy, count("a", "read")]).toEqual([false, 0]);
});

it("Enter answers the question too", async () => {
  const { app, press } = await site();
  await press("Enter");
  expect(app.state.visit?.menu.threads.length).toBe(501);
});
