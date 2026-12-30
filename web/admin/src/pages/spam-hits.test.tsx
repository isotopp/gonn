// @vitest-environment happy-dom
import { afterEach, describe, expect, it } from "vitest";
import article from "../../../../internal/adminapi/examples/spam-article.json";
import gone from "../../../../internal/adminapi/examples/spam-article-gone.json";
import unknown from "../../../../internal/adminapi/examples/spam-article-unknown.json";
import opened from "../../../../internal/adminapi/examples/spam-hits-open.json";
import hits from "../../../../internal/adminapi/examples/spam-hits.json";
import spam from "../../../../internal/adminapi/examples/spam.json";
import spamReadOnly from "../../../../internal/adminapi/examples/spam-read-only.json";
import { placeOf } from "../logic/place";
import { messageIdOf } from "../logic/spam-hits";
import { readOnly, refusal } from "../logic/testing";
import { cleanUp, showApp } from "../views/testing";

afterEach(cleanUp);

const list = (_: unknown, path: string) => (path.includes("open=812") ? opened : hits);
const page = (hash = "#/spam/hits", own = {}) => showApp({ "GET /spam/hits": list, ...own }, hash);
const evil = "<evil/'$x@example.net>";
const evilAddress = `#/spam/hits/${encodeURIComponent(evil)}`;
const hidden = /[\u202a-\u202e\u2066-\u2069\u200b\u001b]/;

describe("the hits of the filter", () => {
  it("have what was found, by whom, and what became of it", async () => {
    const { all, one } = await page();
    const rows = all(".hit").map((row) => [...row.children].slice(1).map((cell) => [...cell.childNodes].map((part) => part.textContent).filter(Boolean).join(" / ")));
    expect(rows).toEqual([
      ["Win today / Joe <joe9@example.net> / comp.misc", "body / 9, limit 5 / from upstream.example", "1 of 3 dropped / says drop"],
      ["<img src=x onerror=boom()> [U+2066] and X-Injected: yes / \"[U+202E]gro.elpmaxe@nimda<script>\" <evil@example.net> / local.test, local.<img src=x onerror=boom()> and 14 more", "crosspost / 16, limit 14 / from upstream.example", "let in / says report"],
      ["Warning: a new casino flood / Ann <ann@example.org> / misc.test", "rule casino / from upstream.example", "dropped / says drop"],
      ["The article is not here any more / <sswil23@news.example.net>", "body / 6, limit 5 / from alice, a reader", "refused / says drop"],
      ["The article cannot be read / <broken@example.net>", "binary / from upstream.example", "let in / says report"],
    ]);
    expect(one(".group-range").textContent).toBe("1 to 5 of 61 rows with 120 hits");
    expect(all(".hit-subject")[1]!.getAttribute("href")).toBe(evilAddress);
    expect(all(".hits img, .hits script")).toEqual([]);
  });

  it("of one flood are a row that opens, and stays open on the way back", async () => {
    const { all, one, press, asked, address, wait } = await page();
    const button = one(".hit-flood button");
    expect(one(".hit-flood").textContent).not.toContain("other senders");
    expect(button.getAttribute("aria-expanded")).toBe("false");
    expect(one(".hit-flood").textContent).toMatch(/3 hits since .*, from 2 senders.*40 earlier like these are no longer in the list/);
    await wait(() => button.click());
    expect(asked.at(-1)).toBe("GET /spam/hits?until=812&open=812");
    expect(one(".hit-flood button").getAttribute("aria-expanded")).toBe("true");
    expect(all(".is-inner .hit-subject").map((link) => link.textContent)).toEqual(["Win today", "A tip for you", "Easy money"]);
    expect(address.hash).toBe("#/spam/hits?open=812&until=812");
    expect(address.entries).toEqual([]);
    await wait(() => one(".hit-flood button").click());
    expect(all(".is-inner")).toEqual([]);
    await press("Look for new ones");
    expect(address.hash).toBe("#/spam/hits");
  });

  it("can be filtered, from the start of the list again, and turned over", async () => {
    const { all, one, asked, address, wait, press } = await page("#/spam/hits?check=body&until=812&next=700&peer=gone.example");
    expect(asked).toContain("GET /spam/hits?check=body&peer=gone.example&until=812&next=700");
    const [check, , peer] = all(".journal-filters select") as HTMLSelectElement[];
    expect([check!.value, peer!.value]).toEqual(["body", "gone.example"]);
    expect([...check!.options].map(({ textContent }) => textContent)).toEqual(["All", "crosspost: an article in too many groups", "binary: a file in a group for text", "body: the same text again",
      "sender: the same sender and subject again", "host: the same author again", "all rules"]);
    expect((all(".group-pager a") as HTMLAnchorElement[]).map((link) => [link.textContent, placeOf(link.getAttribute("href")!).query])).toEqual([
      ["The latest", { check: "body", peer: "gone.example" }], ["Older", { check: "body", peer: "gone.example", until: "812", next: "700" }],
    ]);
    await wait(() => {
      check!.value = "rule";
      check!.dispatchEvent(new Event("change", { bubbles: true }));
    });
    expect(address.hash).toBe("#/spam/hits?check=rule&peer=gone.example");
    await press("Clear filters");
    expect(asked.at(-1)).toBe("GET /spam/hits");
    expect(document.activeElement).toBe(one(".journal-filters select"));
  });

  it("with a filter by sender say that the earlier ones can be from others", async () => {
    const { one } = await page("#/spam/hits?peer=upstream.example");
    expect(one(".hit-flood").textContent).toContain("40 earlier like these are no longer in the list. Those can be from other senders and with other actions");
  });

  it("without any say so", async () => {
    const none = { ...hits, rows: [], found: 0, total: 0, next: 0 };
    const { one, wait, app } = await page("#/spam/hits", { "GET /spam/hits": none });
    expect(one(".group-range").textContent).toBe("The filter has no hits in its list.");
    await wait(() => app.setQuery({ rule: "x" }));
    expect(one(".group-range").textContent).toBe("No hit fits the filters.");
  });

  it("are linked from the overview, but not for a read-only account", async () => {
    const answers = { "GET /spam": spam, "GET /metrics/history": () => ({ from: 0, to: 0, step: 60, series: [] }) };
    const { all } = await showApp(answers, "#/spam");
    const links = () => all(".overview-part a").map((link) => link.getAttribute("href")).filter((href) => href!.startsWith("#/spam/hits"));
    expect(links()).toEqual(["#/spam/hits?check=sender", "#/spam/hits?check=body",
      ...["crosspost", "binary", "body", "sender", "host"].map((check) => `#/spam/hits?check=${check}`)]);
    expect(all(".pages-link").map((link) => link.textContent)).toContain("Spam hits");
    cleanUp();
    const other = await showApp({ ...answers, "GET /spam": spamReadOnly, "GET /session": readOnly }, "#/spam");
    expect(other.all("a").filter((link) => link.getAttribute("href")!.includes("/spam/hits"))).toEqual([]);
  });
});

describe("an article", () => {
  it("is text, whatever is in it", async () => {
    const { all, one, root, asked } = await showApp({ "GET /spam/article": article }, evilAddress);
    expect(asked).toContain(`GET /spam/article?${new URLSearchParams({ id: evil })}`);
    expect(one(".spam-fate").textContent).toBe(`Accepted, and is in local.test.${evil}`);
    const text = one("[aria-label='Text of the article']");
    expect(text.textContent).toBe(article.article.text);
    expect(text.children).toHaveLength(1); // The <bdi>.
    expect(text.firstElementChild!.children).toHaveLength(0);
    expect(one("[aria-label='Header of the article']").textContent).toContain("Subject: <img src=x onerror=boom()>");
    expect(one(".spam-attachments").textContent).toContain("[U+202E]gpj.<b>exe application/x-msdownload, 12 bytes");
    expect(all(".page img, .page script, .page iframe, .page object, .page embed, .page style, .page svg, .page video, .page b")).toEqual([]);
    // All links lead to pages of the app or to the handbook.
    expect(all("a").map((link) => link.getAttribute("href")!).filter((href) => !/^(#\/|\/handbooks\/)/.test(href))).toEqual([]);
    expect(all("[download], [target]:not([href^='/handbooks/']), [src]:not(script)")).toEqual([]);
    expect(root.textContent).not.toMatch(hidden);
    expect(all("[aria-label='Hits of this article'] tbody tr")).toHaveLength(2);
  });

  it("whose text gonn did not make safe is still harmless", async () => {
    const raw = "a\u202eb<script>boom()</script>\u001b[31m";
    const broken = { ...article, fate: raw, article: { ...article.article, text: raw, headers: [{ name: "From", value: raw }], attachments: [{ name: raw, type: raw, size: 1 }], text_cut: true, headers_cut: true } };
    const { root, all } = await showApp({ "GET /spam/article": broken }, evilAddress);
    expect(root.textContent).not.toMatch(hidden);
    expect(root.textContent).toContain("There is more text than this.");
    expect(all(".page script")).toEqual([]);
  });

  it("leads to a rule with the fields filled in", async () => {
    const { all, wait } = await showApp({ "GET /spam/article": article }, evilAddress);
    const rules = () => (all(".decide a") as HTMLAnchorElement[]).map((link) => placeOf(link.getAttribute("href")!));
    const comment = `like ${evil}`;
    expect(rules()).toEqual([
      { path: "/spam/new-rule", query: { field: "from", pattern: "<evil@example\\.net>", action: "drop", comment } },
      { path: "/spam/new-rule", query: { field: "from", pattern: "<evil@example\\.net>", groups: "local.test", action: "accept", comment } },
    ]);
    await wait(() => all(".spam-trait input")[2]!.click());
    expect(rules()[0]!.query).toMatchObject({ field: "url", pattern: "^http://casino\\.example/\\?a=1&b=2$" });
  });

  it("that is gone or not known has an answer too", async () => {
    const { one, all, root, answers, app, wait } = await showApp({ "GET /spam/article": gone }, `#/spam/hits/${encodeURIComponent(gone.message_id)}`);
    expect(one(".spam-fate").textContent).toContain("Refused when a reader posted it; no copy is kept.");
    expect(all("[aria-label='Hits of this article'] tbody tr")).toHaveLength(1);
    expect(root.textContent).toContain("nothing to make a rule from");
    expect(root.textContent).not.toContain("Make a rule");
    answers["GET /spam/article"] = unknown;
    await wait(() => app.go("#/spam/hits?about=%3Cnever%40example.net%3E"));
    expect(one(".spam-fate").textContent).toContain("gonn does not know this Message-ID.");
    expect(root.textContent).toContain("The spam filter has no hits for it in its list.");
  });

  it("is found by its Message-ID, as people have it", async () => {
    const { one, type, wait, address, answers, asked, press } = await page("#/spam/hits", { "GET /spam/article": unknown });
    await type(".spam-search input", " never@example.net ");
    await wait(() => one(".spam-search").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true })));
    expect(address.hash).toBe("#/spam/hits?about=%3Cnever%40example.net%3E");
    expect(asked.at(-1)).toBe("GET /spam/article?id=%3Cnever%40example.net%3E");
    expect(one<HTMLInputElement>(".spam-search input").value).toBe("<never@example.net>");
    answers["GET /spam/article"] = refusal("refused");
    await type(".spam-search input", "nonsense");
    await wait(() => one(".spam-search").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true })));
    expect(one("[role=alert].problem-text").textContent).toBe("the group local.test does not exist");
    await press("All hits");
    for (const [typed, id] of [["<a@b.c>", "<a@b.c>"], ["Message-ID: <a@b.c>", "<a@b.c>"], ["news:a@b.c", "<a@b.c>"], ["<news:a@b.c>", "<a@b.c>"], ["  ", ""]] as const) {
      expect(messageIdOf(typed)).toBe(id);
    }
  });
});
