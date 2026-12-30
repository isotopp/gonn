// @vitest-environment happy-dom
import { act } from "preact/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import attention from "../../../../internal/adminapi/examples/attention.json";
import overview from "../../../../internal/adminapi/examples/overview.json";
import { attentionEvery, type Attention, type Item } from "../logic/overview";
import type { Page } from "../logic/pages";
import { offline, readOnly, refusal, site } from "../logic/testing";
import { cleanUp, showApp } from "../views/testing";
import { Overview } from "./overview";

beforeEach(() => void vi.useFakeTimers());
afterEach(() => {
  cleanUp();
  vi.useRealTimers();
});

const { items } = attention as Attention;
/** The example without the peer that is not connected. */
const healthy = { ...overview, peers: overview.peers.filter(({ name }) => name !== "down.example") };
const bad = '<img src=x onerror=boom()>\u202e';
const overviewPage: Page = { path: "/", title: "Overview", access: "read-only", view: Overview };
const page = (path: string, title: Page["title"]): Page => ({ path, title, access: "read-only", view: () => null });

async function look(list: readonly Item[] = [], answers: Record<string, unknown> = {}, pages: Page[] = [overviewPage]) {
  const shown = await showApp({ "GET /attention": { items: list }, "GET /overview": healthy, ...answers }, "", pages);
  const later = (time: number) => act(async () => void await vi.advanceTimersByTimeAsync(time));
  const texts = (selector: string) => shown.all(selector).map(({ textContent }) => textContent);
  return { ...shown, later, texts };
}

describe("a healthy site", () => {
  it("says so first, and then has the site, the articles and the peers", async () => {
    const { one, all, texts } = await look();
    expect(texts("h2")).toEqual(["All is well", "Site", "Articles of the last 24 hours", "Peers"]);
    expect(one(".verdict").className).toBe("verdict is-well");
    expect(one(".verdict-text").textContent).toBe("Nothing needs your attention.");
    expect(all(".item")).toHaveLength(0);
    const facts = texts(".fact");
    expect(facts.slice(0, 3)).toEqual([`Name${site.name}`, "Versionv0.8.0", "Uptime3 days 4 hours"]);
    expect(facts.slice(6, 9)).toEqual(["Metrics over HTTPoff", "Accepted1,204,332", "Their size4.5 GiB"]);
    expect(all("tbody tr").map((row) => [...row.children].map((cell) => cell.textContent))[0]).toEqual(["both.example", "2 connections", "12", "active"]);
  });

  it("is not called well while a peer is not connected", async () => {
    const { one, texts } = await look([], { "GET /overview": overview });
    expect(one(".verdict").textContent).toMatch(/^No warningsBut articles wait for a peer/);
    expect(texts(".peer-away")).toEqual(["not connected"]);
  });

  it("is the same for a read-only account", async () => {
    const page = async (answers = {}) => {
      const html = (await look(items, answers)).one(".page").innerHTML;
      cleanUp();
      return html.replace(/\b(id|aria-\w+)="[^"]*"/g, "");
    };
    expect(await page({ "GET /session": readOnly })).toBe(await page());
  });

  it("does not call it well before it knows", async () => {
    const { root } = await look([], { "GET /attention": () => new Promise(() => undefined) });
    expect(root.textContent).not.toContain("well");
    expect(root.textContent).toContain("Loading…");
  });
});

describe("what needs attention", () => {
  it.each(items.map((item) => [`${item.name} ${item.about?.name ?? ""}`, item] as const))("has %s with its text and its chapter", async (_, item) => {
    const { one, texts } = await look([item]);
    expect(one(".verdict").className).toBe(`verdict is-${item.severity}`);
    expect(one(".item").className).toBe(`item is-${item.severity}`);
    expect(one(".item-text").textContent).toBe(item.text);
    expect(texts(".item a")).toEqual(["What to do (opens a new tab)"]);
    expect(one(".item a").getAttribute("href")).toBe(item.chapter);
    expect(document.getElementById(one(".item a").getAttribute("aria-describedby")!)).toBe(one(".item-text"));
  });

  it("is in gonn's order, and leads to the pages that the app has", async () => {
    const { all, texts } = await look(items, {}, [overviewPage, page("/storage", "Storage"), page("/peers", "Peers"), page("/peers/:peer", ({ peer }) => peer!)]);
    expect(texts(".item-text")).toEqual(items.map(({ text }) => text));
    const links = all(".item a[href^='#']").map((link) => link.getAttribute("href"));
    expect(links.filter((link) => link === "#/storage")).toHaveLength(items.filter((item) => item.page === "storage").length);
    expect(links).toContain("#/peers/full.example");
    expect(links.some((link) => link!.startsWith("#/feed"))).toBe(false);
    expect(all("tbody a").map((link) => link.getAttribute("href"))).toContain("#/peers/both.example");
  });

  it("shows names as text, apart from the words around them", async () => {
    const item = { ...items.find((one) => one.page === "peers")!, about: { kind: "peer", name: bad }, text: `Nothing goes to ${bad}.` };
    const { root, one, all } = await look([item], {
      "GET /site": { ...site, version: bad }, "GET /overview": { ...overview, peers: [{ ...overview.peers[0], name: bad }] },
    }, [overviewPage, page("/peers/:peer", ({ peer }) => peer!)]);
    expect(root.querySelectorAll("img")).toHaveLength(0);
    expect([one(".item-text bdi"), one(".item a bdi"), one("tbody th bdi"), all(".fact bdi")[1]!].map(({ textContent }) => textContent)).toEqual([item.text, bad, bad, bad]);
  });
});

describe("news", () => {
  const [first, second] = [items[0]!, items[7]!];

  it("is told once, and leaves the focus where it is", async () => {
    const { one, answers, later, texts } = await look([first]);
    const region = one("#news");
    expect([region.getAttribute("role"), region.textContent]).toEqual(["status", ""]);
    one<HTMLAnchorElement>(".item a").focus();
    const focused = document.activeElement;
    answers["GET /attention"] = { items: [second, first] };
    await later(attentionEvery);
    expect(one("#news")).toBe(region);
    expect(region.textContent).toBe(`Warning: ${second.text}`);
    expect(texts(".item-text")).toEqual([second.text, first.text]);
    expect(focused?.isConnected).toBe(true);
    expect(document.activeElement).toBe(focused);
    answers["GET /attention"] = { items: [{ ...second, text: "20001 articles wait." }, first] };
    await later(attentionEvery);
    expect(region.textContent).toBe("");
  });

  it("is what came while the page was hidden, too", async () => {
    const { one, app, answers, asked, later } = await look();
    app.setVisible(false);
    answers["GET /attention"] = { items: [first] };
    await later(60_000);
    asked.length = 0;
    await later(60_000);
    expect(asked).toEqual([]);
    await act(async () => app.setVisible(true));
    await later(0);
    expect(one("#news").textContent).toBe(`Urgent: ${first.text}`);
  });
});

describe("when gonn stops answering", () => {
  it("says since when, and no longer that all is well", async () => {
    const { one, texts, answers, later } = await look();
    const before = { ...answers };
    for (const call of Object.keys(answers)) {
      answers[call] = offline();
    }
    await later(attentionEvery);
    expect(one("#connection").textContent).toMatch(/^gonn has not answered since \d\d:\d\d:\d\d\./);
    expect(one(".verdict").textContent).toBe("Not known nowBefore gonn stopped answering: all is well.");
    expect(texts("h2")).toHaveLength(4);
    Object.assign(answers, before);
    await later(10_000);
    expect(one("h2").textContent).toBe("All is well");
  });

  it("shows an error once, and the last list as such", async () => {
    const { all, one, answers, press, later } = await look([items[0]!]);
    const before = answers["GET /attention"];
    answers["GET /attention"] = answers["GET /overview"] = refusal("internal");
    await later(8_000);
    expect(all("[role=alert]")).toHaveLength(1);
    expect(one(".verdict").textContent).toBe("Not known nowBefore the list could no longer be read: 1 urgent problem.");
    answers["GET /attention"] = before;
    answers["GET /overview"] = overview;
    await press("Try again");
    expect(all("[role=alert]")).toHaveLength(0);
    expect(one("h2").textContent).toBe("1 urgent problem");
  });
});

it("says why there are no numbers of the day, and that there are no peers", async () => {
  const { root, answers, later } = await look([], { "GET /overview": { articles: null, peers: [] } });
  expect(root.textContent).toContain("The numbers cannot be read now.");
  expect(root.textContent).toContain("This site has no peers yet.");
  answers["GET /overview"] = { articles: { ...overview.articles, minutes: 0 }, peers: [] };
  await later(8_000);
  expect(root.textContent).toContain("There are no numbers yet.");
});
