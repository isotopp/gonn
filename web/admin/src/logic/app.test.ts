import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { probeWait } from "./app";
import { errorText } from "./api";
import { full, offline, readOnly, refusal, settled, site, testApp } from "./testing";

const start = Date.UTC(2026, 11, 30, 12);
beforeEach(() => void vi.useFakeTimers({ now: start }));
afterEach(() => void vi.useRealTimers());

async function started(...given: Parameters<typeof testApp>) {
  const test = testApp(...given);
  await test.app.start();
  await settled();
  return test;
}

describe("the start", () => {
  it("goes on with the session there is, and shows the address that was asked for", async () => {
    const { app, asked } = await started({}, "#/journal?by=zoe");
    expect(app.state).toMatchObject({ phase: "in", session: full, site, place: { path: "/journal", query: { by: "zoe" } }, arrivals: 0 });
    // Loading a page is a use of the session.
    expect(asked).toEqual(["GET /session", "r GET /site"]);
  });

  it("without a session asks for a login, and says nothing of an earlier one", async () => {
    const { app, asked } = await started({ "GET /session": refusal("no_session") });
    expect(app.state).toMatchObject({ phase: "login", login: { again: false, error: "", noAccounts: "" } });
    expect(asked).toEqual(["GET /session"]);
  });

  it("without any account shows the command that makes one", async () => {
    const { app, answers } = await started({ "GET /session": refusal("no_accounts"), "POST /session": refusal("no_accounts") });
    expect(app.state.login.noAccounts).toContain("gonn admin add");
    await app.login("kris", "x");
    expect(app.state.login).toMatchObject({ busy: false, error: "" });
    expect(app.state.login.noAccounts).toContain("gonn admin add");
    answers["POST /session"] = full;
    await app.login("kris", "x");
    expect(app.state.phase).toBe("in");
  });

  it("that fails says why, and can be tried again", async () => {
    const { app, answers } = await started({ "GET /session": refusal("internal") });
    expect(app.state).toMatchObject({ phase: "starting", problem: refusal("internal").message });
    answers["GET /session"] = full;
    await app.start();
    expect(app.state).toMatchObject({ phase: "in", problem: "" });
  });

  it("goes on by itself once gonn answers", async () => {
    const { app, answers } = await started({ "GET /session": offline() });
    expect(app.state).toMatchObject({ phase: "starting", problem: "", lost: start });
    answers["GET /session"] = full;
    await vi.advanceTimersByTimeAsync(probeWait);
    expect(app.state).toMatchObject({ phase: "in", lost: undefined, site });
  });
});

it("counts the time without an answer from the question, or from the last answer to another one", async () => {
  const { app } = await started({ "GET /x": () => new Promise((done) => setTimeout(() => done(offline()), 5_000)) });
  const slow = app.get("/x").catch(() => undefined);
  await vi.advanceTimersByTimeAsync(5_000);
  await slow;
  expect(app.state.lost).toBe(start);
  await app.check();
  expect(app.state.lost).toBeUndefined();
  const next = app.get("/x").catch(() => undefined);
  await vi.advanceTimersByTimeAsync(2_000);
  await app.get("/site");
  await vi.advanceTimersByTimeAsync(3_000);
  await next;
  expect(app.state.lost).toBe(start + 7_000);
});

describe("a login", () => {
  // Or a stranger who guesses at the name keeps the admin out, since gonn makes both wait.
  it("has the time that gonn may make it wait", async () => {
    const { app, timeouts } = await started({ "GET /session": refusal("no_session"), "POST /session": full });
    await app.login("kris", "secret");
    expect(timeouts["POST /session"]).toBe(60_000);
  });

  it("leads to the page that was there when the session ended", async () => {
    const { app, answers, address, bodies } = await started({ "GET /journal": refusal("no_session"), "POST /session": full }, "#/journal?by=zoe");
    await expect(app.get("/journal")).rejects.toMatchObject({ code: "no_session" });
    expect(app.state).toMatchObject({ phase: "login", session: undefined, site: undefined, login: { again: true, username: "kris" } });
    answers["GET /journal"] = {};
    await app.login("kris", "secret");
    expect(bodies.at(-2)).toEqual({ name: "kris", password: "secret" });
    expect(app.state).toMatchObject({ phase: "in", place: { path: "/journal", query: { by: "zoe" } }, arrivals: 1 });
    expect(address.hash).toBe("#/journal?by=zoe");
  });

  it("that fails says why, keeps the name and not the password", async () => {
    const { app } = await started({ "GET /session": refusal("no_session"), "POST /session": refusal("login_failed") });
    await app.login("kris", "wrong-secret");
    expect(app.state).toMatchObject({ phase: "login", login: { busy: false, username: "kris", error: "Wrong name or password." } });
    expect(JSON.stringify(app.state)).not.toContain("wrong-secret");
  });

  it("makes late answers of the time before meaningless", async () => {
    const { app, answers } = await started({ "POST /session": full });
    let answer!: (value: unknown) => void;
    answers["GET /slow"] = new Promise((done) => (answer = done));
    const slow = app.get("/slow");
    answers["GET /session"] = refusal("no_session");
    await app.check();
    expect(app.state.phase).toBe("login");
    await app.login("kris", "secret");
    answer(refusal("no_session"));
    await expect(slow).rejects.toBeDefined();
    expect(app.state.phase).toBe("in");
  });
});

describe("a logout", () => {
  it("ends all, and the next one does not see where this one was", async () => {
    const { app, address, asked } = await started({}, "#/journal?by=zoe");
    await app.logout();
    expect(asked.at(-1)).toBe("DELETE /session");
    expect(app.state).toMatchObject({ phase: "login", session: undefined, site: undefined, place: { path: "/" }, login: { again: false, username: "" } });
    expect(address.hash).toBe("#/");
  });

  it("that fails says so, since the session is still there", async () => {
    const { app } = await started({ "DELETE /session": offline() });
    await app.logout();
    expect(app.state.phase).toBe("in");
    expect(errorText(app.state.logoutError)).toContain("did not answer");
  });
});

describe("a change by somebody else", () => {
  it("of the access shows at the next refusal", async () => {
    const { app, answers } = await started({ "GET /journal": refusal("read_only") });
    answers["GET /session"] = { ...full, access: "read-only" };
    await expect(app.get("/journal")).rejects.toMatchObject({ code: "read_only" });
    await settled();
    expect(app.state).toMatchObject({ phase: "in", session: { name: "kris", access: "read-only" }, arrivals: 0 });
  });

  it("of the login, in another window, shows when this one is looked at again", async () => {
    const { app, answers, asked } = await started();
    app.setVisible(false);
    answers["GET /session"] = readOnly;
    asked.length = 0;
    app.setVisible(true);
    await settled();
    expect(app.state).toMatchObject({ phase: "in", session: readOnly, arrivals: 1 });
    expect(asked[0]).toBe("r GET /session");
  });
});

it("another build stops the app, whatever it was doing", async () => {
  const { app, asked, reload } = await started({ "GET /stats": refusal("reload") }, "#/journal");
  await expect(app.get("/stats")).rejects.toBeDefined();
  expect(app.state).toMatchObject({ phase: "reload", place: { path: "/journal" } });
  asked.length = 0;
  app.setVisible(true);
  await vi.advanceTimersByTimeAsync(60_000);
  expect(asked).toEqual([]);
  app.reloadPage();
  expect(reload).toHaveBeenCalledOnce();
});

describe("while gonn does not answer", () => {
  it("the app says since when, and asks until it does, but not while it is hidden", async () => {
    const { app, answers, asked } = await started();
    answers["GET /session"] = answers["GET /stats"] = offline();
    await vi.advanceTimersByTimeAsync(1_000);
    await expect(app.get("/stats")).rejects.toMatchObject({ offline: true });
    asked.length = 0;
    await vi.advanceTimersByTimeAsync(2 * probeWait);
    expect(app.state.lost).toBe(start + 1_000);
    expect(asked).toEqual(["r GET /session", "r GET /session"]);
    app.setVisible(false);
    await vi.advanceTimersByTimeAsync(60_000);
    expect(asked).toHaveLength(2);
    answers["GET /session"] = full;
    app.setVisible(true);
    await settled();
    expect(app.state.lost).toBeUndefined();
  });

  it("a change without a body has an empty one, since gonn takes a POST only with JSON", async () => {
    const { app, bodies } = await started({ "POST /peers/a/pause": undefined, "DELETE /peers/a": undefined });
    await app.change("POST", "/peers/a/pause");
    await app.change("DELETE", "/peers/a");
    expect(bodies.slice(-2)).toEqual([{}, undefined]);
  });

  it("a change says that nobody knows whether it was done", async () => {
    const { app } = await started({ "POST /peers/a/pause": offline() });
    const error: unknown = await app.change("POST", "/peers/a/pause").catch((reason: unknown) => reason);
    expect(errorText(error)).toContain("nobody knows");
  });

  it("a refusal by gonn itself is an answer", async () => {
    const { app } = await started({ "GET /stats": refusal("busy") });
    await expect(app.get("/stats")).rejects.toBeDefined();
    expect(app.state.lost).toBeUndefined();
  });
});

it("a filter goes to the address without an entry of the history, and a page with one", async () => {
  const { app, address } = await started({}, "#/journal?by=zoe&page=2");
  app.setQuery({ by: "", about: "local.a" });
  expect([address.hash, address.entries, app.state.arrivals]).toEqual(["#/journal?page=2&about=local.a", [], 0]);
  app.go("#/peers/a");
  expect([address.hash, address.entries, app.state.arrivals]).toEqual(["#/peers/a", ["#/journal?page=2&about=local.a"], 1]);
  address.hash = address.entries.pop()!;
  app.addressChanged();
  expect(app.state).toMatchObject({ place: { path: "/journal", query: { page: "2", about: "local.a" } }, arrivals: 2 });
});
