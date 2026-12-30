// @vitest-environment happy-dom
// The whole app, with its page and a server that the test plays.

import { beforeEach, describe, expect, it, vi } from "vitest";
import example from "../../../internal/management/testdata/peer-statistics.json";
import sender from "../../../internal/management/testdata/peer-statistics-sender.json";
import young from "../../../internal/management/testdata/peer-statistics-young.json";
import page from "../index.html?raw";

const fetch = vi.fn<typeof globalThis.fetch>();
const one = <T extends HTMLElement>(id: string) => document.getElementById(id) as T;
const soon = (check: () => void) => vi.waitFor(check, { interval: 5 });
const seen = (id: string) => one(id).closest("[hidden]") === null;
const settled = () => soon(() => expect(one("statistics-status").textContent).not.toMatch(/^Loading/));
const titles = (id: string) => [...one(id).querySelectorAll("h3")].map(({ textContent }) => textContent);
const asked = () => fetch.mock.calls.map(([path]) => String(path)).filter((path) => path.includes("/statistics"));
const pressed = () => [...document.querySelectorAll("#periods [aria-pressed=true]")].map(({ textContent }) => textContent);
const subscription = () => Response.json(
  { allowed: "local.*", requested: "local.a", effective: { allowed: "local.*", requested: "local.a" }, effectiveGroups: ["local.a"] }, { headers: { ETag: '"1"' } },
);

/** Answers the next questions for the statistics, one after the other. */
function answers(...some: (object | Response)[]): void {
  for (const answer of some) {
    fetch.mockResolvedValueOnce(answer instanceof Response ? answer : Response.json(answer));
  }
}

beforeEach(async () => {
  vi.resetModules();
  fetch.mockReset();
  vi.stubGlobal("fetch", fetch);
  document.body.innerHTML = /<body>(.*)<\/body>/s.exec(page)![1]!.replace(/<script.*<\/script>/, "");
  await import("./main");
  one<HTMLInputElement>("peer").value = "alpha.example";
  one<HTMLInputElement>("username").value = "reader";
  one<HTMLInputElement>("password").value = "fixture";
  fetch.mockResolvedValueOnce(subscription());
  one("login-form").dispatchEvent(new Event("submit", { cancelable: true }));
  await soon(() => expect(seen("workspace")).toBe(true));
});

describe("the view of the statistics", () => {
  const open = async (...some: (object | Response)[]) => {
    answers(...some);
    one("show-statistics").click();
    await settled();
  };

  it("asks only when it is opened, for another period, and on the button", async () => {
    expect(asked()).toEqual([]);
    await open(example, { ...example, period: "week" }, { ...example, period: "week" });
    expect([seen("workspace"), seen("statistics-parts"), one("title").textContent]).toEqual([false, true, "Feed statistics"]);
    document.querySelector<HTMLButtonElement>("#periods [value=week]")!.click();
    await settled();
    expect(pressed()).toEqual(["Week"]);
    one("refresh").click();
    await settled();
    expect(asked().map((path) => path.split("=")[1])).toEqual(["day", "week", "week"]);
  });

  it("says which numbers are the peer's and which are those of the site", async () => {
    await open(example);
    expect(["feed-to-you", "feed-from-you", "waiting", "connections"].map((id) => one(id).textContent)).toEqual(["On", "On", "7,001", "7,002"]);
    expect(titles("own-charts")).toEqual(["Articles that wait for you", "Answers of your server", "Time until your server answers", "Connections to your server"]);
    expect(titles("site-charts")).toEqual(["Articles from all peers", "Size of accepted articles", "Time until the site answers"]);
    expect([seen("site-with-you"), seen("site-without-you"), seen("no-outbound"), seen("no-past"), seen("no-own-past")]).toEqual([true, false, false, false, false]);
    expect(one("statistics").innerHTML).not.toMatch(/\sstyle=/);
  });

  it("shows a peer that only sends what the other direction would be", async () => {
    await open(sender);
    expect(["feed-to-you", "feed-from-you"].map((id) => one(id).textContent)).toEqual(["No agreement", "On"]);
    expect([seen("no-outbound"), seen("waiting"), seen("no-past"), seen("no-own-past")]).toEqual([true, false, false, false]);
    expect([titles("own-charts").length, titles("site-charts").length]).toEqual([0, 3]);
  });

  it("shows what there is of the present without a history", async () => {
    await open(young);
    expect(["feed-to-you", "feed-from-you", "waiting", "connections"].map((id) => one(id).textContent)).toEqual(["Paused", "No agreement", "Unknown", "7,002"]);
    expect([seen("no-past"), seen("whole-site"), seen("no-own-past")]).toEqual([true, false, false]);
    expect(titles("own-charts")).toEqual([]);
  });

  it("tells a peer without a past of its own from a site without one", async () => {
    await open({ ...example, peer: young.peer });
    expect([seen("no-past"), seen("whole-site"), seen("no-own-past"), seen("site-without-you")]).toEqual([false, true, true, true]);
  });

  it("keeps the last numbers and the subscription if the server has an error", async () => {
    await open(example, new Response("no", { status: 503 }));
    document.querySelector<HTMLButtonElement>("#periods [value=quarter]")!.click();
    await settled();
    expect(one("statistics-status").textContent).toBe("The server is busy. Try again in a moment. The numbers below are the last ones.");
    expect([seen("own-charts"), pressed()]).toEqual([true, ["Hour"]]);
    one("show-subscription").click();
    expect([seen("workspace"), seen("statistics"), one("title").textContent]).toEqual([true, false, "Peer subscriptions"]);
    expect(one<HTMLTextAreaElement>("requested").value).toBe("local.a");
    fetch.mockResolvedValueOnce(subscription());
    one("subscription-form").dispatchEvent(new Event("submit", { cancelable: true }));
    await soon(() => expect(one("editor-status").textContent).toBe("Subscription saved."));
  });

  it("works if the statistics never could be read, and keeps a draft", async () => {
    one<HTMLTextAreaElement>("requested").value = "local.draft";
    await open(new Response("no", { status: 500 }));
    expect([one("statistics-status").textContent, seen("statistics-parts"), pressed()]).toEqual(["The server could not read the statistics.", false, ["Day"]]);
    one("show-subscription").click();
    expect(one<HTMLTextAreaElement>("requested").value).toBe("local.draft");
  });

  it("shows only the answer to the last question", async () => {
    let late!: (response: Response) => void;
    fetch.mockReturnValueOnce(new Promise((resolve) => (late = resolve)));
    one("show-statistics").click();
    answers({ ...young, period: "week" });
    document.querySelector<HTMLButtonElement>("#periods [value=week]")!.click();
    await settled();
    late(Response.json(example));
    await new Promise((resolve) => setTimeout(resolve));
    expect([pressed(), one("feed-to-you").textContent]).toEqual([["Week"], "Paused"]);
    expect(fetch.mock.calls[1]![1]!.signal!.aborted).toBe(true);
  });

  it("forgets the numbers with the login", async () => {
    await open(example, new Response("no", { status: 401 }));
    one("refresh").click();
    await soon(() => expect(seen("login")).toBe(true));
    expect(one("sign-in-status").textContent).toBe("Your login is no longer active. Sign in again.");
    expect([seen("views"), seen("statistics"), one("own-charts").children.length, one("site-charts").children.length]).toEqual([false, false, 0, 0]);
  });
});
