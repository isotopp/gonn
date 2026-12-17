import { describe, expect, it, vi } from "vitest";
import { offline, refusal, testApp } from "./testing";
import { texts } from "./texts";

describe("the start", () => {
  it("goes on with the session of the last visit, at the place of the address", async () => {
    const { app } = testApp({}, "#/group/local.talk");
    await app.start();
    expect(app.state).toMatchObject({ phase: "in", session: { username: "alice" }, place: { screen: "group", group: "local.talk" } });
    expect(app.state.groups?.groups.map((group) => group.name)).toEqual(["local.talk", "local.announce"]);
  });

  it("asks for a login without one, and then leads to the place of the address", async () => {
    const { app } = testApp({ session: async () => { throw refusal("no_session", 401); } }, "#/group/local.talk");
    await app.start();
    expect(app.state).toMatchObject({ phase: "login", login: { again: false, error: "" } });
    await app.login("alice", "secret");
    expect(app.state).toMatchObject({ phase: "in", place: { group: "local.talk" } });
  });

  it("without a connection says so and can be tried again", async () => {
    const { app, api } = testApp();
    api.session.mockRejectedValueOnce(offline());
    await app.start();
    expect(app.state).toMatchObject({ phase: "starting", problem: texts.offline });
    await app.start();
    expect(app.state).toMatchObject({ phase: "in", problem: "" });
  });
});

describe("a login that fails", () => {
  it.each([
    [refusal("login_failed", 401), texts.loginFailed],
    [refusal("locked_out", 429, 900), "Too many failed logins. Try again in 15 minutes."],
    [refusal("locked_out", 429, 10), "Too many failed logins. Try again in 10 seconds."],
    [refusal("locked_out", 429), "Too many failed logins. Try again later."],
    [refusal("unavailable", 503, 1), texts.busy],
    [refusal("busy", 503, 1), texts.busy],
    [refusal("bad_request", 400), "Text of bad_request."],
    [refusal("other_site", 403), "Text of other_site."],
    [refusal("internal", 500), "Text of internal."],
    [refusal("some_new_code", 418), "Text of some_new_code."],
    [offline(), texts.offline],
  ])("with %s says why, keeps the name and can be tried again", async (error, text) => {
    const { app, api } = testApp({ session: async () => { throw refusal("no_session", 401); } });
    await app.start();
    api.login.mockRejectedValue(error);
    await app.login("alice", "wrong");
    expect(app.state).toMatchObject({ phase: "login", login: { busy: false, error: text, username: "alice" } });
    api.login.mockResolvedValue({ username: "alice", postIdentity: null, motd: null });
    await app.login("alice", "right");
    expect(app.state.phase).toBe("in");
  });

  it("sends nothing while one is on its way", async () => {
    const { app, api } = testApp({ login: () => new Promise(() => undefined) });
    void app.login("alice", "a");
    void app.login("alice", "a");
    expect(api.login).toHaveBeenCalledTimes(1);
  });
});

describe("a session that has ended", () => {
  async function ended() {
    const test = testApp({ saveSettings: async () => { throw refusal("no_session", 401); } });
    await test.app.start();
    test.app.go({ screen: "group", group: "local.talk" });
    test.app.closeMotd();
    await Promise.resolve();
    await Promise.resolve();
    return test;
  }

  it("leads back to the same place after the login", async () => {
    const { app, api } = await ended();
    expect(app.state).toMatchObject({ phase: "login", login: { again: true, username: "alice" } });
    await app.login("alice", "secret");
    expect(app.state).toMatchObject({ phase: "in", place: { group: "local.talk" } });
    expect(api.groups).toHaveBeenCalledTimes(1);
  });

  it("shows nothing of it to another user", async () => {
    const { app, api } = await ended();
    api.login.mockResolvedValueOnce({ username: "bob", postIdentity: null, motd: null });
    await app.login("bob", "secret");
    expect(app.state.session?.username).toBe("bob");
    expect(api.groups).toHaveBeenCalledTimes(2);
  });
});

describe("a logout", () => {
  it("forgets everything and leads to the login", async () => {
    const { app, address } = testApp({}, "#/group/local.talk");
    await app.start();
    await app.logout();
    expect(app.state).toMatchObject({ phase: "login", session: undefined, groups: undefined, login: { again: false, username: "" } });
    expect(address.hash).toBe("#/");
  });

  it("that did not reach the server says so", async () => {
    const { app, api } = testApp();
    await app.start();
    api.logout.mockRejectedValueOnce(offline());
    await app.logout();
    expect(app.state).toMatchObject({ phase: "in", message: { text: texts.logoutFailed } });
  });
});

it("the address follows the place, and the place the address", async () => {
  const { app, address } = testApp();
  await app.start();
  app.go({ screen: "group", group: "local.talk" });
  expect(address.hash).toBe("#/group/local.talk");
  address.hash = "#/all";
  app.addressChanged();
  expect(app.state.place).toEqual({ screen: "all" });
});

it("the message of the day is not taken as seen in a group, where it does not show", async () => {
  const { app, api } = testApp({}, "#/group/local.talk");
  await app.start();
  expect(app.motd).toBeUndefined();
  app.go({ screen: "group", group: "local.announce" });
  app.closeMotd();
  expect(api.saveSettings).not.toHaveBeenCalled();
  app.go({ screen: "groups" });
  expect(app.motd).toBe("Welcome.");
  app.go({ screen: "all" });
  expect(app.motd).toBeUndefined();
  expect(api.saveSettings).toHaveBeenCalledTimes(1);
});

it("a message goes after a while, but not while it has the focus or the pointer", async () => {
  vi.useFakeTimers();
  const { app, message } = testApp();
  await app.start();
  message.held = true;
  app.undo();
  vi.advanceTimersByTime(60_000);
  expect(app.state.message?.text).toBe(texts.nothingToUndo);
  message.held = false;
  vi.advanceTimersByTime(2_000);
  expect(app.state.message).toBeUndefined();
  vi.useRealTimers();
});

it("the message of the day appears until it was closed, and again when it changes", async () => {
  const { app, api } = testApp();
  await app.start();
  expect(app.state.motd).toBe("Welcome.");
  app.closeMotd();
  expect(app.state.motd).toBeUndefined();
  const saved = api.saveSettings.mock.calls[0]![0];
  expect(Object.keys(saved)).toEqual(["motd-seen"]);

  const next = testApp({ settings: async () => saved });
  await next.app.start();
  expect(next.app.state.motd).toBeUndefined();

  const changed = testApp({ settings: async () => saved, session: async () => ({ username: "alice", postIdentity: null, motd: "Maintenance.\n" }) });
  await changed.app.start();
  expect(changed.app.state.motd).toBe("Maintenance.");
});
