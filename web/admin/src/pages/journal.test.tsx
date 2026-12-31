// @vitest-environment happy-dom
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import example from "../../../../internal/adminapi/examples/journal.json";
import type { Entry } from "../logic/journal";
import { readOnly, refusal } from "../logic/testing";
import { cleanUp, showApp } from "../views/testing";

beforeEach(() => {
  vi.stubEnv("TZ", "Europe/Berlin");
  vi.useFakeTimers({ now: new Date("2026-12-30T15:00:00Z"), toFake: ["Date", "setTimeout", "clearTimeout"] });
});
afterEach(() => {
  cleanUp();
  vi.useRealTimers();
  vi.unstubAllEnvs();
});

const entry = (id: number, more: Partial<Entry> = {}): Entry =>
  ({ id, kind: "change", time: "2026-12-30T14:00:00Z", by: "kris", action: "group.add", about: [`local.${id}`], about_count: 1, details: "", ...more });
const down = (count: number) => Array.from({ length: count }, (_, at) => entry(count - at));
/** The answer to a request, as gonn pages and limits. */
const paged = (entries: () => Entry[]) => (_: unknown, path: string) => {
  const query = new URLSearchParams(path.split("?")[1]);
  return { entries: entries().filter(({ id }) => id < Number(query.get("before") ?? Infinity)).slice(0, Number(query.get("limit"))) };
};
const open = (answer: unknown = example, hash = "#/journal") => showApp({ "GET /journal": answer }, hash);
const texts = (elements: HTMLElement[]) => elements.map((element) => element.textContent);
const lastAsked = (asked: string[]) => asked.filter((path) => path.includes("/journal")).at(-1);

it("shows what somebody stopped as stopped, and not as a failure", async () => {
  const { all } = await open({ entries: [entry(1, { action: "storage.check", error: "stopped by zoe", stopped: true })] });
  expect(texts(all(".journal-result, .journal-reason"))).toEqual(["stopped by zoe", "Stopped"]);
  expect(all(".is-failed, .journal-entry .error")).toHaveLength(0);
});

it("says who did what, when and about what, and whether it worked", async () => {
  const { all, one, root } = await open();
  expect(texts(all(".journal-day"))).toEqual(["Wednesday 30 December 2026", "Tuesday 29 December 2026"]);
  expect(texts(all(".journal-time"))).toEqual(["15:05:12", "15:03:05", "10:00:00", "09:59:58"]);
  expect(texts([...all(".journal-entry")[0]!.children] as HTMLElement[])).toEqual([
    "15:05:12", "by kris", "Change many groups: local.a, local.b and 3 moregroup.applychanges=5", "Done"]);
  expect(texts(all(".journal-result"))).toEqual(["Done", "Failed", "Done", "Done"]);
  expect(texts(all(".is-failed .journal-reason"))).toEqual(['group "<img src=x onerror=boom()>" is not carried']);
  expect(texts(all(".journal-action")).at(-1)).toBe("Read the files again");
  expect(root.textContent).toContain("4 entries");
  expect(root.textContent).toContain("Times: Europe/Berlin, now UTC+01:00");
  expect(one("time").getAttribute("datetime")).toBe("2026-12-30T14:05:12Z");
  expect(one("time").title).toBe("Wednesday 30 December 2026, 15:05:12 UTC+01:00; in UTC 2026-12-30T14:05:12Z");
});

it("shows what was there before a change and after it, as far as gonn knows", async () => {
  const { all } = await open({ entries: [entry(3, { old: "400", new: "2 GiB" }), entry(2, { new: "password=changed" }), entry(1)] });
  expect(all(".journal-entry").map((line) => texts([...line.querySelectorAll<HTMLElement>("dt, dd")]))).toEqual([
    ["Before", "400", "After", "2 GiB"], ["After", "password=changed"], []]);
});

it("says who ran a command, and offers that for the filter", async () => {
  const { all } = await open({ entries: [entry(2, { by: "command", user: "alice" }), entry(1, { by: "command" })] });
  expect(texts(all(".journal-by"))).toEqual(["by command (alice)", "by command"]);
  expect(all("datalist option").map((option) => option.getAttribute("value"))).toContain("command (alice)");
});

it("says where somebody logged in, from where and how often", async () => {
  const { all } = await open({ entries: [
    entry(3, { kind: "failed-login", by: "", action: "login.failed", about: ["alice"], error: "wrong name or password", service: "web-reader", address: "2001:db8::/64", count: 3, until: "2026-12-30T14:20:11Z" }),
    entry(2, { kind: "login", action: "session.end", about: ["alice"], service: "web-reader", count: 1 }),
    entry(1, { kind: "login", action: "login", about: ["kris"], service: "admin", address: "192.0.2.1" }),
  ] }, "#/journal?kind=all");
  expect(texts(all(".journal-action"))).toEqual(["Failed logins: alice", "End the sessions: alice", "Log in: kris"]);
  expect(texts(all(".journal-details:not(.quiet)"))).toEqual([
    "to the web newsreader, from 2001:db8::/64, 3 times, the last at 15:20:11", "to the web newsreader, 1 session", "to the admin interface, from 192.0.2.1"]);
  expect(texts(all(".journal-by"))).toEqual(["", "by kris", "by kris"]);
});

it("shows the names of strangers as text, each kept apart from the words around it", async () => {
  const bad = "<img src=x onerror=boom()>\u202e";
  const { root, all } = await open({ entries: [entry(1, { by: bad, action: bad, about: [bad, bad], about_count: 2, details: bad, error: bad, old: bad, new: bad })] });
  expect(root.querySelectorAll("img, script")).toHaveLength(0);
  const holders = all(".journal-entry bdi").filter((element) => element.textContent === bad);
  expect(holders).toHaveLength(8);
  // Nowhere else, so nothing turns the text around it.
  holders.forEach((element) => element.remove());
  expect(all(".journal-list")[0]!.textContent).not.toContain("\u202e");
  // The names are offered for the filters too.
  expect(all("datalist option").filter((option) => option.getAttribute("value") === bad)).toHaveLength(2);
});

it("says so if a time is not as far from UTC as now, such as in summer", async () => {
  const { all } = await open({ entries: [entry(3), entry(2, { time: "2026-10-25T01:30:00Z" }), entry(1, { time: "2026-10-25T00:30:00Z" })] });
  expect(texts(all(".journal-day"))).toEqual(["Wednesday 30 December 2026", "Sunday 25 October 2026", "Sunday 25 October 2026 (UTC+02:00)"]);
  expect(texts(all(".journal-time"))).toEqual(["15:00:00", "02:30:00", "02:30:00"]);
});

it("filters by the address, and keeps the filters there", async () => {
  const { all, one, address, asked, type, wait, press } = await open(example, "#/journal?kind=change&by=kris&action=group.add&time=24h&about=local.a");
  expect(lastAsked(asked)).toBe("GET /journal?kind=change&by=kris&action=group.add&about=local.a&since=2026-12-29T15%3A00%3A00.000Z&limit=51");
  const [who, about] = all("input") as HTMLInputElement[];
  const [kind, what, when] = all("select") as HTMLSelectElement[];
  expect([kind!.value, who!.value, what!.value, about!.value, when!.value]).toEqual(["change", "kris", "group.add", "local.a", "24h"]);

  // A name that was seen counts at once, and another one when it is finished.
  await type("input", "command");
  expect(address.hash).toBe("#/journal?kind=change&by=command&action=group.add&time=24h&about=local.a");
  await type("input", "zo");
  expect(address.hash).toContain("by=command");
  expect(who!.value).toBe("zo");
  await wait(() => who!.dispatchEvent(new Event("change", { bubbles: true })));
  expect(address.hash).toContain("by=zo&");

  await wait(() => {
    what!.value = "peer.pause";
    what!.dispatchEvent(new Event("change", { bubbles: true }));
  });
  expect(lastAsked(asked)).toContain("action=peer.pause");
  await wait(() => {
    kind!.value = "login";
    kind!.dispatchEvent(new Event("change", { bubbles: true }));
  });
  expect(lastAsked(asked)).toContain("kind=login&");
  await press("Clear filters");
  expect([address.hash, lastAsked(asked), who!.value]).toEqual(["#/journal", "GET /journal?limit=51", ""]);
  expect(document.activeElement).toBe(one("select"));
  expect(all(".journal-clear")).toHaveLength(0);
});

it("takes two times in the browser's zone, and has them in UTC in the address", async () => {
  const { all, address, asked, wait, type, root } = await open(example, "#/journal?time=24h");
  await wait(() => {
    const when = all("select")[2] as HTMLSelectElement;
    when.value = "between";
    when.dispatchEvent(new Event("change", { bubbles: true }));
  });
  const [from, to] = all("[type=datetime-local]") as HTMLInputElement[];
  await type("[type=datetime-local]", "0202-12-30T10:00"); // The year is being typed.
  expect([address.hash, from!.value]).toEqual(["#/journal?time=between", "0202-12-30T10:00"]);
  await type("[type=datetime-local]", "2026-12-30T10:00");
  expect(address.hash).toBe("#/journal?time=between&from=2026-12-30T09%3A00Z");
  expect(lastAsked(asked)).toBe("GET /journal?since=2026-12-30T09%3A00%3A00Z&limit=51");
  await wait(() => {
    to!.value = "2026-12-30T09:00";
    to!.dispatchEvent(new Event("input", { bubbles: true }));
  });
  expect(root.textContent).toContain("This is not after the beginning.");
});

it("has older entries on demand, and new ones only when asked for", async () => {
  let count = 60;
  const { all, asked, one, press, wait } = await open(paged(() => down(count)));
  expect(all(".journal-entry")).toHaveLength(50);
  expect(one(".journal-bar").textContent).toContain("The latest 50 entries");
  count = 62;
  await wait(() => vi.advanceTimersByTimeAsync(10_000));
  expect(lastAsked(asked)).toBe("r GET /journal?limit=51");
  expect(one(".journal-action").textContent).toBe("Add a group: local.60");
  await press("Show older entries");
  expect(all(".journal-entry")).toHaveLength(60);
  expect(document.activeElement).toBe(one(".journal-end"));
  await press("2 new entries");
  expect(one(".journal-action").textContent).toBe("Add a group: local.62");
  expect(all(".journal-entry")).toHaveLength(62);
  expect(all(".journal-arrived")).toHaveLength(0);
  expect(document.activeElement).toBe(one(".journal-list"));
});

it("shows the new numbers of an entry that goes on", async () => {
  const failed = (count: number, more: Partial<Entry> = {}) => entry(1, { kind: "failed-login", by: "", action: "login.failed", about: [], about_count: 0, service: "admin", address: "192.0.2.1", count, ...more });
  let entries = [failed(3)];
  const { one, all, wait } = await open(paged(() => entries), "#/journal?kind=failed-login");
  expect(one(".journal-entry").textContent).toContain("3 times");
  entries = [entry(2, { kind: "failed-login" }), failed(500, { about: ["kris"], about_count: 1 })];
  await wait(() => vi.advanceTimersByTimeAsync(10_000));
  expect(all(".journal-entry")).toHaveLength(1);
  expect(one(".journal-entry").textContent).toContain("500 times");
  expect(one(".journal-action").textContent).toBe("Failed logins: kris");
  expect(one(".journal-arrived").textContent).toContain("1 new");
});

it("says that there is nothing, or why nothing can be shown", async () => {
  const { root } = await open({ entries: [] });
  expect(root.textContent).toContain("Nothing has been changed yet.");
  cleanUp();
  expect((await open({ entries: [] }, "#/journal?by=zoe")).root.textContent).toContain("No entry matches the filters.");
  cleanUp();
  const failed = await open(refusal("busy"));
  expect(failed.all("[role=alert]").some(({ textContent }) => textContent !== "")).toBe(true);
  failed.answers["GET /journal"] = example;
  await failed.press("Try again");
  expect(failed.all(".journal-entry")).toHaveLength(4);
});

it("is for full access only", async () => {
  const { all, asked } = await showApp({ "GET /session": readOnly, "GET /journal": example }, "#/journal");
  expect(texts(all(".pages-link"))).not.toContain("Journal");
  expect(all(".journal-entry")).toHaveLength(0);
  expect(asked.filter((path) => path.includes("/journal"))).toEqual([]);
});
