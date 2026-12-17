// One login after the other, also in another tab of the browser.

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Api, Session } from "./api";
import { fakeSite, key, offline, refusal, settled, testApp } from "./testing";
import { texts } from "./texts";

beforeEach(() => void vi.useFakeTimers());
afterEach(() => void vi.useRealTimers());

/** Groups a and b. `as` logs somebody in in another tab; `marksFail` makes marks fail. */
async function site(api: Partial<Api> = {}, hash = "#/group/a") {
  const gonn = fakeSite({ a: [1, 1], b: [1] });
  let user = "alice";
  const now = { fail: undefined as Error | undefined };
  const session = async (): Promise<Session> => ({ username: user, postIdentity: null, motd: null });
  const test = testApp({
    ...gonn.site, session,
    login: async (username) => {
      user = username;
      return session();
    },
    marks: async (marks) => {
      if (now.fail) {
        throw now.fail;
      }
      return gonn.site.marks!(marks);
    },
    ...api,
  }, hash);
  await test.app.start();
  await settled();
  test.app.measure(9);
  const tap = async (...names: string[]) => {
    for (const name of names) {
      test.app.press(key(name), "page");
      await settled();
    }
  };
  const sent = () => test.api.marks.mock.calls.map(([marks]) => marks);
  return { ...test, tap, sent, now, as: (name: string) => void (user = name) };
}

describe("another user in another tab", () => {
  it("gets the page when it is looked at again, and no marks of the user before", async () => {
    const { app, api, address, tap, sent, as } = await site();
    await tap("a");
    app.hidden();
    await settled();
    expect(sent()).toEqual([{ group: "a", selected: [1] }]);
    as("bob");
    app.shownAgain();
    await tap(" "); // Reads, but the marks have to wait for the answer.
    expect(sent()).toHaveLength(1);
    expect(app.state).toMatchObject({ phase: "in", session: { username: "bob" }, place: { screen: "groups" }, visit: undefined, message: { text: texts.otherUser("bob") } });
    expect(address.hash).toBe("#/");
    expect(api.groups).toHaveBeenCalledTimes(2);
    app.undo();
    expect(app.state.message?.text).toBe(texts.nothingToUndo);
  });

  it("is noticed before marks are sent again after a pause", async () => {
    const { app, tap, sent, now, as } = await site();
    now.fail = offline();
    await tap(" ");
    expect(sent()).toHaveLength(1);
    now.fail = undefined;
    as("bob");
    await vi.advanceTimersByTimeAsync(2_000);
    await settled();
    expect(sent()).toHaveLength(1);
    expect(app.state).toMatchObject({ session: { username: "bob" }, message: { text: `${texts.otherUser("bob")} ${texts.lost}` } });
  });

  it("is noticed by a page that stays in the background", async () => {
    const { app, api, as } = await site();
    app.hidden();
    as("bob");
    app.changeSetting("single-keys", false);
    await settled();
    expect(api.saveSettings).not.toHaveBeenCalled();
    expect(app.state.session?.username).toBe("bob");
    expect(app.singleKeys).toBe(true);
  });

  it("is not logged out by the page of the user before", async () => {
    const { app, api, as } = await site();
    app.hidden();
    as("bob");
    app.shownAgain();
    void app.logout();
    await settled();
    expect(api.logout).not.toHaveBeenCalled();
    expect(app.state.session?.username).toBe("bob");
  });

  it("the same user keeps the page as it is", async () => {
    const { app, api, tap } = await site();
    await tap("a");
    const { visit } = app.state;
    app.hidden();
    app.shownAgain();
    app.shownAgain();
    await settled();
    expect(app.state.visit).toBe(visit);
    expect(api.session).toHaveBeenCalledTimes(2); // At the start, and once when shown.
  });
});

describe("another user on the same page", () => {
  it("starts at the groups, and no late answer of the user before arrives", async () => {
    const { app, api, address, tap } = await site();
    let late: (value: never) => void = () => undefined;
    api.article.mockReturnValueOnce(new Promise((resolve) => (late = resolve)));
    await tap("a", " ");
    api.saveSettings.mockRejectedValueOnce(refusal("no_session", 401));
    app.changeSetting("keep-passed-over", true);
    await settled();
    expect(app.state).toMatchObject({ phase: "login", login: { username: "alice" } });
    await app.login("bob", "secret");
    expect([app.state.place, address.hash, app.state.visit]).toEqual([{ screen: "groups" }, "#/", undefined]);
    late({ messageId: "<of-alice@example.net>", parts: [] } as never);
    await settled();
    expect(app.slot({ group: "a", number: 1 })).toBeUndefined();
    expect(app.state.settings).toEqual({});
  });

  it("is told that marks of the user before were lost", async () => {
    const { app, tap, now, sent } = await site();
    now.fail = refusal("no_session", 401);
    await tap(" ");
    expect([app.state.phase, app.unsent]).toEqual(["login", true]);
    now.fail = undefined;
    await app.login("bob", "secret");
    await settled();
    expect(app.state.message?.text).toBe(texts.lost);
    expect(sent()).toHaveLength(1);
  });
});

describe("a logout", () => {
  it("asks first if marks wait, and then loses them", async () => {
    const { app, api, tap, now } = await site();
    now.fail = offline();
    await tap(" ");
    await app.logout();
    expect(app.state).toMatchObject({ phase: "in", dialog: "logout" });
    expect(api.logout).not.toHaveBeenCalled();
    await app.logout(true);
    expect(app.state).toMatchObject({ phase: "login", dialog: undefined });
    expect(app.unsent).toBe(false);
  });

  it("sends first what can be sent", async () => {
    const { app, api, sent } = await site();
    app.press(key("a"), "page");
    app.press(key("b"), "page");
    await app.logout();
    expect(sent()).toEqual([{ group: "a", selected: [[1, 2]] }]);
    expect(api.logout).toHaveBeenCalledTimes(1);
  });

  it("and a reload are no loss on the login page either, where marks and subscriptions wait", async () => {
    const { app, api } = await site({ subscribe: async () => { throw refusal("no_session", 401); } });
    app.unsubscribe("b");
    await settled();
    expect([app.state.phase, app.unsent]).toEqual(["login", true]);
    api.subscribe.mockResolvedValue({ version: "9", groups: ["a"] });
    await app.login("alice", "secret");
    await settled();
    expect(app.unsent).toBe(false);
  });
});

describe("a setting that could not be saved", () => {
  it("is kept, told, and sent when the connection is back", async () => {
    const { app, api } = await site();
    api.saveSettings.mockRejectedValueOnce(offline());
    app.changeSetting("single-keys", false);
    await settled();
    expect(app.state.message?.text).toBe(texts.settingWaits);
    expect([app.unsent, app.singleKeys]).toEqual([true, false]);
    app.changeSetting("keep-passed-over", true);
    api.saveSettings.mockRejectedValueOnce(offline());
    await vi.advanceTimersByTimeAsync(2_000);
    await settled();
    await vi.advanceTimersByTimeAsync(4_000);
    await settled();
    expect(api.saveSettings.mock.calls.at(-1)).toEqual([{ "single-keys": false, "keep-passed-over": true }]);
    expect(app.unsent).toBe(false);
  });

  it("is sent again after a while to a busy server", async () => {
    const { app, api } = await site();
    api.saveSettings.mockRejectedValue(refusal("busy", 503));
    app.changeSetting("single-keys", false);
    await settled();
    const calls = api.saveSettings.mock.calls.length;
    api.saveSettings.mockResolvedValue(undefined);
    await vi.advanceTimersByTimeAsync(30_000);
    expect(api.saveSettings).toHaveBeenCalledTimes(calls + 1);
    expect(app.unsent).toBe(false);
  });

  it("is dropped and told if gonn refuses it", async () => {
    const { app, api } = await site();
    api.saveSettings.mockRejectedValueOnce(refusal("bad_request", 400));
    app.changeSetting("single-keys", false);
    await settled();
    expect(app.state.message?.text).toBe(texts.settingRefused("Text of bad_request."));
    expect(app.unsent).toBe(false);
  });
});

it("an article that failed for want of a session is loaded after the login", async () => {
  const { app, api, tap } = await site();
  await tap("a");
  api.article.mockRejectedValueOnce(refusal("no_session", 401));
  await tap("b", " ");
  await tap("n");
  expect(app.state.phase).toBe("login");
  await app.login("alice", "secret");
  await settled();
  expect(app.state.phase).toBe("in");
  expect(app.slot({ group: "a", number: 2 })?.status).toBe("ready");
});
