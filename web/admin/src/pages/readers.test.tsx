// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from "vitest";
import patterns from "../../../../internal/adminapi/examples/patterns.json";
import mona from "../../../../internal/adminapi/examples/reader-account.json";
import accounts from "../../../../internal/adminapi/examples/reader-accounts.json";
import { offline, readOnly, refusal, type Answer } from "../logic/testing";
import { cleanUp, showApp, type Shown } from "../views/testing";

afterEach(() => {
  cleanUp();
  vi.restoreAllMocks();
});

const madeUp = /[2-9A-Za-z]{5}(-[2-9A-Za-z]{5}){3}/;
const path = "/reader-accounts/mona";
const open = (own: Record<string, Answer> = {}, hash = `#${path}`) =>
  showApp({ "GET /reader-accounts": accounts, [`GET ${path}`]: mona, "POST /patterns/try": patterns[0], ...own }, hash);
const changed = (state: unknown) => Object.assign(refusal("changed"), { present: { mark: "2", state } });
const form = ({ one }: Shown, title: string) => one(`form[aria-label="${title}"]`);
const submit = (shown: Shown, title: string) => shown.wait(() => form(shown, title).dispatchEvent(new Event("submit", { bubbles: true, cancelable: true })));
/** The field with this label. */
const field = ({ all }: Shown, label: string) => `[id="${all("label").find((each) => each.textContent === label)!.getAttribute("for")}"]`;

describe("a read-only account", () => {
  it("has the metrics of the readers, and no word of accounts", async () => {
    const shown = await open({ "GET /session": readOnly, "GET /metrics/history": { from: 0, to: 60, step: 60, series: [] } }, "#/readers");
    expect(shown.one("h1").textContent).toBe("Readers");
    expect(shown.root.textContent).not.toMatch(/account/i);
    expect(shown.all('[href*="reader-accounts"], [href*="new-reader"]')).toHaveLength(0);
    for (const address of ["#/reader-accounts", `#${path}`, "#/new-reader"]) {
      cleanUp();
      const { root, asked } = await open({ "GET /session": readOnly }, address);
      expect(root.textContent).toContain("This page is for accounts with full access.");
      expect(asked.filter((request) => request.includes("reader-accounts"))).toEqual([]);
    }
  });
});

describe("the list of readers", () => {
  it("has each account with its state, patterns and limits, as text", async () => {
    const { all, one, root } = await open({}, "#/reader-accounts");
    expect(all(".table-row").map((row) => [...row.children].map((cell) => cell.textContent))).toEqual([
      ["<img/src=x/onerror=boom()>", "Enabled", "*", "none", "–"],
      ["alice", "Enabled", "comp.*,local.*,!local.staff", "none", "–"],
      ["bob", "Disabled", "none", "none", "–"],
      ["mona", "Enabled", "local.*", "local.review", "posts: 300, to moderators: no limit"],
    ]);
    expect(root.querySelectorAll("img, [style]")).toHaveLength(0);
    expect(all(".table-row a bdi").map((name) => name.textContent)).toHaveLength(4);
    expect(one(".table-row a").getAttribute("href")).toBe("#/reader-accounts/%3Cimg%2Fsrc%3Dx%2Fonerror%3Dboom()%3E");
    expect(one(".accounts-count").textContent).toBe("4 in all");
    expect(root.textContent).toContain("at most 60 posts an hour, and at most 10 to moderators");
  });

  it("asks gonn for the part that matches, which is in the address", async () => {
    const many = { ...accounts, found: 250, all: 10_000 };
    const shown = await open({ "GET /reader-accounts": (_: unknown, asked: string) => ({ ...many, offset: Number(/offset=(\d+)/.exec(asked)?.[1] ?? 0) }) }, "#/reader-accounts");
    const { asked, address, one, press, type, wait } = shown;
    expect(one(".accounts-count").textContent).toBe("1 to 4 of 250 that match, of 10,000");
    await press("Next");
    expect([asked.at(-1), address.hash]).toEqual(["GET /reader-accounts?offset=100", "#/reader-accounts?from=100"]);
    expect(document.activeElement).toBe(one(".accounts-list"));
    await press("Next");
    expect(one<HTMLButtonElement>(".accounts-turn button:nth-of-type(2)").disabled).toBe(true);
    await type(field(shown, "Filter"), "al dept3");
    await wait(() => {
      const which = one<HTMLSelectElement>("select");
      which.value = "disabled";
      which.dispatchEvent(new Event("change", { bubbles: true }));
    });
    expect([asked.at(-1), address.hash]).toEqual(["GET /reader-accounts?filter=al+dept3&state=disabled", "#/reader-accounts?filter=al+dept3&state=disabled"]);
  });

  it("without accounts says so", async () => {
    const { root } = await open({ "GET /reader-accounts": { ...accounts, readers: [], found: 0, all: 0 } }, "#/reader-accounts");
    expect(root.textContent).toContain("There are no reader accounts yet.");
  });
});

describe("the page of a reader", () => {
  it("shows the account, and the limits of the site beside its own", async () => {
    const shown = await open();
    expect(shown.one("h1").textContent).toBe("mona");
    expect(["May read and post to", "Moderates", "Posts an hour", "Of these, to moderators"].map((label) => shown.one<HTMLInputElement>(field(shown, label)).value))
      .toEqual(["local.*", "local.review", "300", "0"]);
    expect(form(shown, "Limits for posts").textContent).toContain("Empty for the limit of the site, which is 60. 0 is no limit.");
    expect(shown.one('.facts a').getAttribute("href")).toBe("#/journal?about=mona");
  });

  it("saves each part by itself with the mark, and keeps what was typed elsewhere", async () => {
    const marks: unknown[] = [];
    const done = (_: unknown, __: string, headers: Record<string, string>) => void marks.push(headers["Gonn-Mark"]);
    const shown = await open({ [`POST ${path}/groups`]: done, [`POST ${path}/moderates`]: done, [`POST ${path}/limits`]: done });
    const { type, one, asked, bodies } = shown;
    const last = () => {
      const at = asked.lastIndexOf(asked.filter((request) => request.startsWith("POST /reader")).at(-1)!);
      return [asked[at], bodies[at]];
    };
    await type(field(shown, "Posts an hour"), "");
    await type(field(shown, "May read and post to"), "comp.*");
    await submit(shown, "Groups");
    expect(last()).toEqual([`POST ${path}/groups`, { groups: "comp.*" }]);
    expect(form(shown, "Groups").textContent).toContain("Saved. It holds at once");
    expect(one<HTMLInputElement>(field(shown, "Posts an hour")).value).toBe("");
    await submit(shown, "Limits for posts");
    expect(last()).toEqual([`POST ${path}/limits`, { posts: "site", moderated_posts: "" }]);
    await type(field(shown, "Moderates"), "");
    await submit(shown, "Moderated groups");
    expect(last()).toEqual([`POST ${path}/moderates`, { moderates: "" }]);
    expect(marks).toEqual([mona.mark, mona.mark, mona.mark]);
  });

  it("sends nothing that is the same or no number", async () => {
    const shown = await open();
    await submit(shown, "Groups");
    expect(form(shown, "Groups").textContent).toContain("gonn has this already.");
    await shown.type(field(shown, "Posts an hour"), "many");
    await submit(shown, "Limits for posts");
    expect(form(shown, "Limits for posts").textContent).toContain("Nothing was saved");
    expect(shown.asked.filter((request) => request.startsWith("POST /reader"))).toEqual([]);
  });

  it("says what gonn refuses beside the button, and what somebody else changed above", async () => {
    const shown = await open({ [`POST ${path}/groups`]: refusal("refused") });
    await shown.type(field(shown, "May read and post to"), "a..b");
    await submit(shown, "Groups");
    expect(form(shown, "Groups").querySelector(".problem")!.textContent).toBe(refusal("refused").message);
    shown.answers[`POST ${path}/groups`] = changed({ ...mona.state, enabled: false, posts_per_hour: undefined });
    await submit(shown, "Groups");
    expect(shown.all(".stale tbody tr").map((row) => [...row.children].map((cell) => cell.textContent))).toEqual([["Enabled", "yes", "no"], ["Posts an hour", "300", "–"]]);
    expect(shown.one<HTMLInputElement>(field(shown, "May read and post to")).value).toBe("a..b");
  });

  it("says once what is wrong with a pattern, at its field, and sends nothing", async () => {
    const shown = await open({ [`POST ${path}/groups`]: undefined });
    await shown.type(field(shown, "May read and post to"), "lo..cal");
    shown.answers["POST /patterns/try"] = patterns[1];
    shown.one(field(shown, "May read and post to")).focus(); // Enter in the field leaves the focus there.
    await submit(shown, "Groups");
    expect(form(shown, "Groups").textContent!.split(patterns[1]!.problem!)).toHaveLength(2);
    expect(shown.one(field(shown, "May read and post to")).getAttribute("aria-invalid")).toBe("true");
    expect(form(shown, "Groups").textContent).toContain("Nothing was saved: see above.");
    expect(shown.asked).not.toContain(`POST ${path}/groups`);
    shown.answers["POST /patterns/try"] = patterns[0];
    await shown.type(field(shown, "May read and post to"), "local.*,!local.b");
    expect(shown.one(field(shown, "May read and post to")).getAttribute("aria-invalid")).toBeNull();
    await submit(shown, "Groups");
    expect(shown.asked).toContain(`POST ${path}/groups`);
  });

  it("asks before it disables, with what happens to sessions and data", async () => {
    const shown = await open({ [`POST ${path}/disable`]: undefined, [`POST ${path}/enable`]: undefined });
    await shown.press("Disable…");
    expect(shown.one("dialog").textContent).toMatch(/Open sessions end at their next command.*for good, also if you enable the account again\. All data is kept/);
    shown.answers[`GET ${path}`] = { mark: "2", state: { ...mona.state, enabled: false } };
    await shown.press("Disable the reader");
    expect(shown.asked.at(-2)).toBe(`POST ${path}/disable`);
    expect(shown.one(".facts").textContent).toContain("Disabled: cannot log in");
    expect(shown.all(".stale")).toHaveLength(0);
    await submit(shown, "Enable");
    expect(shown.asked.at(-2)).toBe(`POST ${path}/enable`);
  });

  it("wants the name before it removes, says what is lost, and goes back to the list", async () => {
    const shown = await open({ [`DELETE ${path}`]: undefined });
    await shown.press("Remove…");
    expect(shown.one("dialog").textContent).toContain("its post ownership (a new account of that name cannot cancel or supersede its posts), and its web reader data");
    expect(shown.one<HTMLButtonElement>("dialog .is-danger").disabled).toBe(true);
    await shown.type("dialog input", "mona");
    await shown.press("Remove the reader");
    expect(shown.asked).toContain(`DELETE ${path}`);
    expect(shown.address.hash).toBe("#/reader-accounts");
    expect(shown.one("h1").textContent).toBe("Reader accounts");
  });

  it("that is not there leads to the list", async () => {
    const { root, all } = await open({}, "#/reader-accounts/nobody");
    expect(root.textContent).toContain("There is no reader with this name.");
    expect(all(".problem")).toHaveLength(0);
  });
});

describe("a password", () => {
  /** The passwords that gonn got. */
  function gonn() {
    const got: string[] = [];
    return { got, take: (body: unknown) => void got.push((body as { password: string }).password) };
  }

  it("that is made up goes to gonn once, is shown once, and is nowhere else", async () => {
    const { got, take } = gonn();
    const logged = (["log", "info", "warn", "error", "debug"] as const).map((name) => vi.spyOn(console, name));
    const shown = await open({ [`POST ${path}/password`]: take });
    await shown.type(field(shown, "May read and post to"), "rec.*");
    await shown.press("Set another password…");
    expect(shown.root.textContent).not.toMatch(madeUp);
    await submit(shown, "Set another password");
    expect(got).toHaveLength(1);
    expect(got[0]).toMatch(madeUp);
    expect(shown.one(".secret-value").textContent).toBe(got[0]);
    expect(document.activeElement).toBe(shown.one(".secret"));
    // What was typed in another part stays.
    expect(shown.one<HTMLInputElement>(field(shown, "May read and post to")).value).toBe("rec.*");
    const elsewhere = [shown.address.hash, ...shown.address.entries, ...shown.asked, document.title, JSON.stringify([...shown.app.kept]), JSON.stringify(shown.app.state),
      JSON.stringify({ ...localStorage, ...sessionStorage }), JSON.stringify(logged.map((spy) => spy.mock.calls))].join("\n");
    expect(elsewhere).not.toContain(got[0]);
    await shown.press("Hide it");
    expect(document.documentElement.outerHTML).not.toContain(got[0]);
  });

  it("leaves the focus somewhere when its form or what it shows is gone", async () => {
    const shown = await open({ [`POST ${path}/password`]: {} });
    const title = () => vi.waitFor(() => expect(document.activeElement).toBe(shown.one("#title")));
    await shown.press("Set another password…");
    expect(document.activeElement).toBe(shown.one("input[type=radio]"));
    await shown.press("Cancel");
    await title();
    await shown.press("Set another password…");
    await submit(shown, "Set another password");
    await shown.press("Hide it");
    await title();
  });

  it("is gone when the page is left, and when the session ends", async () => {
    for (const leave of [
      (shown: Awaited<ReturnType<typeof open>>) => shown.wait(() => shown.app.go("#/reader-accounts")),
      async (shown: Awaited<ReturnType<typeof open>>) => {
        shown.answers["GET /session"] = refusal("no_session");
        await shown.wait(() => shown.app.check());
        expect(shown.one("h1").textContent).toBe("Log in");
        shown.answers["GET /session"] = { name: "kris", access: "full" };
        await shown.wait(() => shown.app.check());
      },
    ]) {
      const { got, take } = gonn();
      const shown = await open({ [`POST ${path}/password`]: take });
      await shown.press("Set another password…");
      await submit(shown, "Set another password");
      expect(shown.root.textContent).toContain(got[0]);
      await leave(shown);
      await shown.wait(() => shown.app.go(`#${path}`));
      expect(shown.one("h1").textContent).toBe("mona");
      expect(document.documentElement.outerHTML).not.toContain(got[0]);
      expect(JSON.stringify([...shown.app.kept])).not.toContain(got[0]);
      cleanUp();
    }
  });

  it("that gonn did not take is not shown, and the next try has another one", async () => {
    const { got, take } = gonn();
    let answer: unknown = refusal("busy");
    const shown = await open({ [`POST ${path}/password`]: (body: unknown) => {
      take(body);
      return answer;
    } });
    await shown.press("Set another password…");
    await submit(shown, "Set another password");
    expect(shown.all(".secret")).toHaveLength(0);
    answer = offline();
    await submit(shown, "Set another password");
    expect(form(shown, "Set another password").textContent).toContain("The password that was made up is lost.");
    answer = changed({ ...mona.state, groups: "x.*" });
    await submit(shown, "Set another password");
    expect(shown.all(".stale")).toHaveLength(1);
    answer = undefined;
    await submit(shown, "Set another password");
    expect(new Set(got).size).toBe(4);
    expect(shown.one(".secret-value").textContent).toBe(got[3]);
    expect(got.slice(0, 3).filter((password) => document.documentElement.outerHTML.includes(password))).toEqual([]);
  });

  it("can be typed, and is then not shown", async () => {
    const { got, take } = gonn();
    const shown = await open({ [`POST ${path}/password`]: take });
    await shown.press("Set another password…");
    await shown.wait(() => shown.all("input[type=radio]")[1]!.click());
    await submit(shown, "Set another password");
    expect(got).toEqual([]);
    expect(shown.one("input[type=password]").getAttribute("aria-invalid")).toBe("true");
    await shown.type("input[type=password]", "typed by hand");
    await submit(shown, "Set another password");
    expect(got).toEqual(["typed by hand"]);
    expect(shown.root.textContent).toContain("The new password is set.");
    expect(document.documentElement.outerHTML).not.toContain("typed by hand");
  });
});

describe("a new reader", () => {
  it("is made with a password that is shown once", async () => {
    const got: { body: Record<string, string>; mark: string | undefined }[] = [];
    const shown = await open({ "POST /reader-accounts/a%2Fnew": (body: Record<string, string>, _: string, headers: Record<string, string>) => void got.push({ body, mark: headers["Gonn-Mark"] }) }, "#/new-reader");
    await submit(shown, "The account");
    expect(shown.one(field(shown, "Name")).getAttribute("aria-invalid")).toBe("true");
    await shown.type(field(shown, "Name"), "a/new");
    await shown.type(field(shown, "May read and post to"), "local.*");
    await submit(shown, "The account");
    expect(got).toEqual([{ body: { groups: "local.*", moderates: "", password: expect.stringMatching(madeUp) }, mark: "none" }]);
    expect(shown.one(".secret-value").textContent).toBe(got[0]!.body.password);
    expect(shown.all("form")).toHaveLength(0);
    expect(shown.all("a").at(-1)!.getAttribute("href")).toBe("#/reader-accounts/a%2Fnew");
    await shown.press("Add another reader");
    expect(shown.one<HTMLInputElement>(field(shown, "Name")).value).toBe("");
    expect(document.documentElement.outerHTML).not.toContain(got[0]!.body.password);
  });

  it("does not take the place of one that is there", async () => {
    const shown = await open({ "POST /reader-accounts/mona": changed(mona.state) }, "#/new-reader");
    await shown.type(field(shown, "Name"), "mona");
    await submit(shown, "The account");
    expect(shown.one(".stale").textContent).toContain("There is one already");
    expect(shown.all(".secret")).toHaveLength(0);
    expect(shown.one<HTMLInputElement>(field(shown, "Name")).value).toBe("mona");
  });
});
