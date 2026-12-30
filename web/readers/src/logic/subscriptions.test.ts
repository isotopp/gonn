import { describe, expect, it } from "vitest";
import conflict from "../../../../internal/readerapi/testdata/subscriptions-conflict.json";
import { ApiError, type GroupList, type Subscriptions } from "./api";
import { fakeSite, key, offline, refusal, settled, testApp } from "./testing";
import { texts } from "./texts";

/** A gonn that keeps one list, as the real one does. */
function listServer(...names: string[]) {
  const server = {
    names,
    version: 1,
    change(next: readonly string[]) {
      server.names = [...next];
      server.version++;
    },
  };
  const present = (): Subscriptions => ({ version: String(server.version), groups: [...server.names] });
  const test = testApp({
    groups: async (): Promise<GroupList> => ({
      version: String(server.version),
      groups: server.names.map((name) => ({ name, description: "", posting: "open", unread: name === "b" ? 3 : 0 })),
    }),
    subscribe: async (list) => {
      if (list.version !== String(server.version)) {
        throw new ApiError(409, conflict.error.code, conflict.error.text, 0, present());
      }
      server.change(list.groups);
      return present();
    },
  });
  return { ...test, server, shown: () => test.app.state.groups?.groups.map((group) => group.name) };
}

describe("a change of the list", () => {
  it("shows at once, and several go to gonn one after the other", async () => {
    const { app, server, shown } = listServer("a", "b", "c");
    await app.start();
    app.moveGroup("c", -1);
    app.moveGroup("c", -1);
    app.subscribeTo({ name: "d", description: "", posting: "open" });
    app.unsubscribe("a");
    expect(shown()).toEqual(["c", "b", "d"]);
    await settled();
    expect(server.names).toEqual(["c", "b", "d"]);
    expect(shown()).toEqual(["c", "b", "d"]);
    expect(server.version).toBe(5);
  });

  it("is applied to the list of another device after a conflict", async () => {
    const { app, server, shown } = listServer("a", "b", "c");
    await app.start();
    await settled();
    server.change(["a", "c", "x"]);
    app.moveGroupBefore("c", "a");
    await settled();
    expect(server.names).toEqual(["c", "a", "x"]);
    expect(shown()).toEqual(["c", "a", "x"]);
  });

  it.each([
    [offline(), texts.offline],
    [refusal("not_found", 404), texts.groupGone],
  ])("that fails with %s is taken back with a message", async (error, why) => {
    const { app, api, shown } = listServer("a", "b");
    await app.start();
    api.subscribe.mockRejectedValueOnce(error);
    app.subscribeTo({ name: "d", description: "", posting: "open" });
    expect(shown()).toEqual(["a", "b", "d"]);
    await settled();
    expect(shown()).toEqual(["a", "b"]);
    expect(app.state.message?.text).toBe(texts.subscriptionFailed(why));
  });
});

it("a change that meets an ended session is made after the login", async () => {
  const { app, api, server } = listServer("a", "b");
  await app.start();
  api.subscribe.mockRejectedValueOnce(refusal("no_session", 401));
  app.unsubscribe("a");
  await settled();
  expect(app.state.phase).toBe("login");
  expect(server.names).toEqual(["a", "b"]);
  await app.login("alice", "secret");
  await settled();
  expect(server.names).toEqual(["b"]);
});

describe("the keys in the list of groups", () => {
  it("move the cursor, move the group with it, and unsubscribe", async () => {
    const { app, shown } = listServer("a", "b", "c");
    await app.start();
    expect(app.press(key("ArrowDown"), "page")).toBe(true);
    app.press(key("ArrowDown"), "page");
    expect(app.state.cursor).toBe("b");
    app.press(key("ArrowDown", { shift: true }), "page");
    expect(shown()).toEqual(["a", "c", "b"]);
    expect(app.state.announcement?.text).toBe("b, now 3 of 3");
    app.press(key("U"), "page");
    expect(shown()).toEqual(["a", "c"]);
    expect(app.state).toMatchObject({ cursor: "c", message: { text: "Unsubscribed from b" } });
  });

  it("go to the first group with news on Space, unless a button has it", async () => {
    const { app } = listServer("a", "b", "c");
    await app.start();
    expect(app.goText).toBe("Start with b");
    expect(app.press(key(" "), "control")).toBe(false);
    expect(app.press(key(" "), "page")).toBe(true);
    expect(app.state.place).toEqual({ screen: "group", group: "b" });
  });
});

describe("the list of all groups", () => {
  it("comes first in a visit without groups, and subscribing there gives a list", async () => {
    const { app, address, shown } = listServer();
    await app.start();
    await settled();
    expect(app.state.place).toEqual({ screen: "all" });
    expect(address.hash).toBe("#/all");
    app.setFilter("talk");
    expect(app.found.map((group) => [group.name, group.subscribed])).toEqual([["local.talk", false]]);
    app.subscribeTo(app.found[0]!);
    expect(app.found[0]?.subscribed).toBe(true);
    await settled();
    expect(shown()).toEqual(["local.talk"]);
  });

  it("leaves letters to the filter, and arrows lead into the list", async () => {
    const { app } = listServer("a");
    await app.start();
    app.go({ screen: "all" });
    await settled();
    expect(app.press(key("u"), "filter")).toBe(false);
    expect(app.press(key("U"), "filter")).toBe(false);
    expect(app.press(key(" "), "filter")).toBe(false);
    // Any other field keeps its keys, such as the list of character sets.
    expect(app.press(key("ArrowDown"), "field")).toBe(false);
    expect(app.press(key("Escape"), "field")).toBe(false);
    expect(app.press(key("ArrowDown"), "filter")).toBe(true);
    expect(app.state.cursor).toBe("local.announce");
    app.press(key("Escape"), "page");
    expect(app.state.place.screen).toBe("groups");
  });

  it("opens from an article, and Escape leads back to the same one", async () => {
    const { app, api, address } = testApp(fakeSite({ a: [1, 3] }).site, "#/group/a");
    await app.start();
    await settled();
    app.measure(9);
    for (const name of ["b", " ", "n"]) {
      app.press(key(name), "page");
      await settled();
    }
    const { shown } = app;
    expect([app.screen, shown]).toMatchObject(["article", { group: "a" }]);
    const menus = api.menu.mock.calls.length;
    app.press(key("S"), "page");
    await settled();
    expect([app.screen, app.state.filter]).toEqual(["all", ""]);
    app.press(key("Escape"), "filter");
    await settled();
    expect([app.screen, app.shown, address.hash, api.menu.mock.calls.length]).toEqual(["article", shown, "#/group/a", menus]);
  });

  it("leads to the groups on Escape if it was the first page", async () => {
    const { app, address } = testApp(fakeSite({ a: [1] }).site, "#/all");
    await app.start();
    app.press(key("Escape"), "page");
    expect([app.screen, address.hash]).toEqual(["groups", "#/"]);
  });
});
