// @vitest-environment happy-dom
import { render } from "preact";
import { act } from "preact/test-utils";
import { afterEach, describe, expect, it } from "vitest";
import example from "../../../../internal/readerapi/testdata/article.json";
import { ApiError, type Api, type Article, type Hit } from "../logic/api";
import { fakeSite, key, offline, settled, testApp } from "../logic/testing";
import { texts } from "../logic/texts";
import { AppView } from "./app";

let root: HTMLElement | undefined;

async function show(api: Partial<Api>, hash: string) {
  root = document.createElement("div");
  document.body.append(root);
  const test = testApp(api, hash);
  act(() => render(<AppView app={test.app} />, root!));
  const wait = () => act(async () => { await settled(); });
  await act(async () => { await test.app.start(); await settled(); });
  const press = async (...names: string[]) => {
    for (const name of names) {
      await act(async () => { test.app.press(key(name), "page"); await settled(); });
    }
  };
  return { ...test, press, wait, one: (selector: string) => root!.querySelector<HTMLElement>(selector)! };
}

afterEach(() => {
  act(() => render(null, root!));
  root!.remove();
});

describe("an article full of malice", () => {
  const bad = '<script>boom()</script><img src=x onerror=boom()> javascript:boom() https://example.org/"onclick=boom()';
  const article = {
    messageId: bad, groups: [{ group: "a", number: 1 }], answers: null,
    headers: ["Subject", "From", "Date"].map((name) => ({ name, value: bad })),
    parts: [
      { kind: "text", text: bad }, { kind: "quote", level: 1, text: bad }, { kind: "signature", text: bad },
      { kind: "attachment", number: 4, name: bad, type: bad, size: 1 },
      { kind: "article", headers: [{ name: "Subject", value: bad }], parts: [{ kind: "text", text: bad }] },
    ],
  } as unknown as Article;

  it("is only text", async () => {
    const { press, one } = await show({ ...fakeSite({ a: [1] }).site, article: async () => article }, "#/group/a");
    await press("a", " ");
    expect(root!.querySelectorAll("script, img, iframe, style, [onclick], [onerror]")).toHaveLength(0);
    expect(one("#article-title").textContent).toBe(bad);
    const links = [...root!.querySelectorAll<HTMLAnchorElement>(".article-link")];
    expect(links).toHaveLength(4);
    for (const link of links) {
      expect([link.getAttribute("href"), link.target, link.rel, link.getAttribute("referrerpolicy")])
        .toEqual(["https://example.org/", "_blank", "noopener noreferrer", "no-referrer"]);
    }
  });
});

it("quotations of more than eight levels are folded, and open without their marks", async () => {
  const article = {
    messageId: "<a@example.org>", groups: [{ group: "a", number: 1 }], answers: null, headers: [],
    parts: [{ kind: "quote", level: 100, text: ">>>>> old\n>>>>> older" }, { kind: "quote", level: 1, text: "recent" }, { kind: "text", text: "new" }],
  } as unknown as Article;
  const { press, one } = await show({ ...fakeSite({ a: [1] }).site, article: async () => article }, "#/group/a");
  await press("a", " ");
  const quoted = () => [...root!.querySelectorAll(".article-quote")].map((quote) => quote.textContent);
  expect([one(".article-fold").textContent, quoted()]).toEqual(["▸ 2 lines of older quotations", ["recent"]]);
  await press("q");
  expect(quoted()).toEqual(["old\nolder", "recent"]);
});

describe("the focus", () => {
  it("is on the row of the cursor, then on the article, then on the next menu", async () => {
    const { press } = await show(fakeSite({ a: [1, 2], b: [1] }).site, "#/group/a");
    expect(document.activeElement?.getAttribute("role")).toBe("row");
    await press("b");
    expect(document.activeElement?.textContent).toContain("T2");
    expect(document.activeElement?.getAttribute("aria-selected")).toBe("true");
    await press(" ");
    expect(document.activeElement?.id).toBe("article");
    await press("=");
    expect(document.activeElement?.textContent).toContain("T2");
    await press("N");
    expect(document.activeElement?.textContent).toContain("T1");
  });
});

describe("a screen reader", () => {
  it("hears that all is done, and the focus stays in the page", async () => {
    const { app, press, one } = await show(fakeSite({ a: [1] }).site, "#/group/a");
    await press(" ");
    expect(document.activeElement?.classList.contains("page")).toBe(true);
    expect(one("#announcer").textContent).toBe("You are done. There is nothing new in your groups.");
    const before = app.state.announcement!.id;
    await press(" ");
    expect(app.state.announcement!.id).toBeGreaterThan(before); // It is said again, as an answer to the key.
    await press("ArrowDown");
    expect(document.activeElement?.getAttribute("data-group")).toBe("a");
  });

  it("can ask before a logout, and gets a message that stays", async () => {
    const { app, one } = await show({ ...fakeSite({ a: [1] }).site, marks: async () => { throw offline(); } }, "#/group/a");
    await act(async () => { app.press(key(" "), "page"); await settled(); });
    expect(one("#message button").textContent).toBe("Undo");
    expect(one("#connection").textContent).toContain("No connection");
    await act(async () => { await app.logout(); });
    expect(one("dialog#logout").textContent).toContain("If you log out now, it is lost.");
  });

  it("hears how much of a thread is selected", async () => {
    const { press } = await show(fakeSite({ a: [3] }).site, "#/group/a");
    const name = () => document.activeElement?.getAttribute("aria-label");
    expect(name()).toMatch(/^a, T1, .*, 3 articles, /);
    await press("(", "a", "c", "ArrowUp", "ArrowUp");
    expect(name()).toMatch(/^a, 1 of 3 selected, T1, /);
    expect(document.activeElement?.getAttribute("aria-selected")).toBe("false");
  });

  it("finds a name on every control and region, and sees no label that is off", async () => {
    const { app, press, one } = await show({ ...fakeSite({ a: [3, 1], b: [1] }).site }, "#/group/a");
    const unnamed = () => [...root!.querySelectorAll("button, a, input, select, header:not(article header), main, footer, section, nav, dialog, article, [role=treegrid], [role=listbox]")]
      .filter((element) => {
        const by = element.getAttribute("aria-labelledby");
        const label = element.id ? root!.querySelector(`label[for="${element.id}"]`) : null;
        return !(element.getAttribute("aria-label") ?? (by && root!.querySelector(`#${by}`)?.textContent) ?? label?.textContent ?? element.closest("label")?.textContent ?? element.textContent)?.trim();
      }).map((element) => element.outerHTML);
    const look = async () => {
      await act(async () => undefined);
      expect(unnamed()).toEqual([]);
    };
    await look();
    for (const dialog of ["help", "settings", "goTo"] as const) {
      act(() => app.run(dialog));
      await look();
      act(() => app.closeDialog());
    }
    expect(one(".thread-label").textContent).toBe("a");
    act(() => app.changeSetting("single-keys", false));
    expect(one(".thread-label")).toBeNull();
    expect([...root!.querySelectorAll(".key")].map((key) => key.textContent)).toEqual(["Space"]);
    await press("Enter", " ");
    await look();
    act(() => app.go({ screen: "groups" }));
    await look();
    act(() => app.go({ screen: "all" }));
    await look();
  });
});

it("the key for finding groups leads into the field, also from a row of the list", async () => {
  const { app, one, press, wait } = await show(fakeSite({ a: [1] }).site, "#/group/a");
  await press("S");
  await wait();
  expect(document.activeElement).toBe(one("#filter"));
  act(() => app.setCursor("a"));
  (one("#all-groups [data-group]") as HTMLElement).focus();
  expect(document.activeElement).not.toBe(one("#filter"));
  await press("S");
  expect(document.activeElement).toBe(one("#filter"));
});

describe("the list of what is kept for later", () => {
  it("names each row, keeps the focus, and opens with a click", async () => {
    const { app, one, press, wait } = await show(fakeSite({ a: [1, 1, 1] }).site, "#/group/a");
    await press("L", "a", "L", "b");
    expect(one(".is-later").getAttribute("aria-label")).toContain("kept for later");
    act(() => app.go({ screen: "later" }));
    await wait();
    expect(document.title).toBe("Kept for later · gonn");
    await press("ArrowDown");
    expect(document.activeElement?.textContent).toContain("T2Anna · a");
    await press("l");
    expect(document.activeElement?.textContent).toContain("T1Anna · a");
    await press("l");
    expect(document.activeElement).toBe(one("[data-home]"));
    expect(one("[role=status]")).not.toBeNull();
    expect(root!.textContent).toContain("You have kept nothing for later.");
  });
});

describe("rules", () => {
  it("are made from a dialogue with the thread in it, and name themselves in the row", async () => {
    const { app, one, press, wait } = await show(fakeSite({ a: [1, 2] }).site, "#/group/a");
    await press("K");
    expect(one("dialog#rule").textContent).toContain("This thread: T1");
    expect(document.activeElement).toBe(one('input[name="effect"]'));
    expect(one('#rule [type="submit"]').textContent).toBe("Hide, 30 days");
    await act(async () => { root!.querySelectorAll<HTMLInputElement>('input[name="effect"]')[1]!.click(); await settled(); });
    await act(async () => { one('#rule [type="submit"]').click(); await settled(); });
    expect(root!.querySelector("dialog")).toBeNull();
    expect(one(".thread.is-by-rule").getAttribute("aria-label")).toContain("selected by a rule: Selects the thread “T1” in a until");
    expect(one(".thread.is-by-rule").getAttribute("aria-selected")).toBe("true");
    act(() => app.go({ screen: "rules" }));
    await wait();
    expect(one("#rules").textContent).toContain("Selects the thread “T1” in a until");
    await act(async () => { one("#rules .group-open").click(); await settled(); });
    expect(one("dialog#rule .field.filter")).not.toBeNull();
  });

  it("are made from nothing with New rule, and a part of an address is refused", async () => {
    const { one } = await show(fakeSite({ a: [1] }).site, "#/rules");
    const click = (text: string) => act(async () => { [...root!.querySelectorAll("button")].find(({ textContent }) => textContent!.startsWith(text))!.click(); await settled(); });
    await click("New rule");
    const field = one("#rule-value") as HTMLInputElement;
    expect([document.activeElement, field.getAttribute("aria-label")]).toEqual([field, "Each article by this author"]);
    const type = (text: string) => act(async () => { field.value = text; field.dispatchEvent(new InputEvent("input", { bubbles: true })); });
    await type("loud");
    await click("Hide, 30 days");
    expect(one("#rule [role=alert]").textContent).toBe("Enter the whole address of the author, such as loud@example.com.");
    await type("loud@example.com");
    await click("Hide, 30 days");
    expect(root!.querySelector("dialog")).toBeNull();
    expect(one("#rules").textContent).toContain("Hides articles by loud@example.com in all groups until");
  });

  it("have a button below the groups, in the menu and in an article", async () => {
    const { one, press } = await show(fakeSite({ a: [1] }).site, "#/");
    const buttons = (where: string) => [...root!.querySelectorAll(`${where} button`)].map(({ textContent }) => textContent);
    expect(buttons(".page-actions")).toContain("My rulesShift+E");
    await press(" ");
    expect(buttons("#footer")).toContain("My rulesShift+E");
    await press("a", " ");
    act(() => one(".article-more").click());
    expect(buttons("#popup li")).toContain("Make a ruleShift+K");
    act(() => [...root!.querySelectorAll<HTMLElement>("#popup li button")].find(({ textContent }) => textContent!.startsWith("Make a rule"))!.click());
    expect(one("dialog#rule")).not.toBeNull();
  });
});

describe("the buttons above an article", () => {
  const answer = { ...example, canCancel: true, answers: { messageId: "<q@example.org>", groups: [{ group: "a", number: 1 }] } } as unknown as Article;
  const open = async (narrow = false) => {
    const shown = await show({ ...fakeSite({ a: [1] }).site, article: async () => answer }, "#/group/a");
    await act(async () => { shown.app.setNarrow(narrow); await settled(); });
    await shown.press("a", " ");
    if (narrow) {
      await act(async () => { shown.app.peekRow(0); await settled(); });
    }
    const bar = () => [...root!.querySelectorAll(".article-actions button")].map((button) => button.textContent);
    const names = () => [...root!.querySelectorAll(".article-actions button")].map((button) => button.getAttribute("aria-label"));
    const menu = () => {
      act(() => shown.one(".article-more").click());
      const items = [...root!.querySelectorAll("#popup li")].map((item) => item.textContent);
      return items;
    };
    return { ...shown, bar, names, menu };
  };

  it("are two with their keys, and the menu has the others with theirs", async () => {
    const { bar, menu } = await open();
    expect(bar()).toEqual(["AnswerShift+F", "Thread treeo", "⋯"]);
    expect(menu()).toEqual(["MailShift+R", "Answers Annaa", "Make a ruleShift+K", "Sourcev", "Take it back"]);
  });

  it("are icons with names for a screen reader if the setting says so, and no key shows", async () => {
    const { app, bar, names, menu } = await open();
    act(() => app.changeSetting("icon-buttons", true));
    expect(bar()).toEqual(["", "", "", "", "", "", "⋯"]);
    expect(names()).toEqual(["Answer", "Mail", "Answers Anna", "Thread tree", "Make a rule", "Source", "More for this article"]);
    expect(menu()).toEqual(["Take it back"]);
  });

  it("are icons in a narrow window without the setting, and what has no room is in the menu", async () => {
    const { names, menu } = await open(true);
    expect(names()).toEqual(["Answer", "Mail", "Answers Anna", "Thread tree", "Keep for later", "More for this article"]);
    expect(menu()).toEqual(["Make a rule", "Source", "Take it back"]);
  });

  it("have the character set in the menu, which closes when one is chosen", async () => {
    const { app, one, menu } = await open();
    menu();
    const field = one("#popup select") as HTMLSelectElement;
    await act(async () => { field.value = "koi8-r"; field.dispatchEvent(new Event("change", { bubbles: true })); await settled(); });
    expect([app.state.charset, root!.querySelector("dialog")]).toEqual(["koi8-r", null]);
  });
});

describe("the tree of a thread", () => {
  /** 1 is answered by 2 and 5, and 2 by 3 and 4. */
  const article = (number: number, depth: number, from: string) => ({ number, depth, from, date: "2026-12-16T08:10:00Z", lines: 3, state: number === 2 ? "read" as const : "unread" as const });
  const articles = [article(1, 0, "Anna"), article(2, 1, "Ben"), article(3, 2, "Cleo"), article(4, 2, "Dora"), article(5, 1, "Emil")];
  const menu: Api["menu"] = async (group) => ({ group, through: 5, olderUnread: 0, hidden: 0, hiddenArticles: [], threads: [{ root: "<r@x>", subject: "T", articles }] });
  const open = async () => {
    const shown = await show({ ...fakeSite({ a: [5] }).site, menu }, "#/group/a");
    await shown.press("a", " ", "o");
    const rows = () => [...root!.querySelectorAll(".older-row")].map((row) => [row.getAttribute("aria-level"), row.querySelector(".older-author")!.textContent, row.querySelector(".older-fold")!.textContent]);
    const click = (name: string) => act(async () => { one(`[aria-label="${name}"]`).click(); await settled(); });
    const { one } = shown;
    return { ...shown, rows, click };
  };

  it("has the level of each article, and a button to fold where the thread branches", async () => {
    const { rows, one } = await open();
    expect(rows()).toEqual([["1", "Anna", "−"], ["2", "Ben", "−"], ["3", "Cleo", ""], ["3", "Dora", ""], ["2", "Emil", ""]]);
    expect(one("#older").getAttribute("aria-label")).toBe("This thread as a tree");
  });

  it("marks the article on the screen, and says which are unread", async () => {
    await open();
    expect([...root!.querySelectorAll("#older [aria-current]")].map((here) => here.querySelector(".older-author")!.textContent)).toEqual(["Anna"]);
    expect([...root!.querySelectorAll(".older-mark")].map((mark) => mark.textContent)).toEqual(["●unread", "read", "●unread", "●unread", "●unread"]);
  });

  it("folds what is below an article, and keeps that when one above is folded and unfolded", async () => {
    const { rows, click, one } = await open();
    await click("2 articles below Ben");
    expect(rows()).toEqual([["1", "Anna", "−"], ["2", "Ben", "+"], ["2", "Emil", ""]]);
    expect(one('[aria-label="2 articles below Ben"]').getAttribute("aria-expanded")).toBe("false");
    await click("4 articles below Anna");
    expect(rows()).toEqual([["1", "Anna", "+"]]);
    await click("4 articles below Anna");
    expect(rows().map(([, author]) => author)).toEqual(["Anna", "Ben", "Emil"]);
    await click("2 articles below Ben");
    expect(rows()).toHaveLength(5);
  });

  it("leads to an article with a click, and not to the one on the screen", async () => {
    const { app, one } = await open();
    expect(one(".older-row.is-current button.older-open")).toBeNull();
    await act(async () => { root!.querySelectorAll<HTMLElement>("button.older-open")[3]!.click(); await settled(); });
    expect(app.placeOfShown()).toEqual({ group: "a", number: 5 });
    expect([one(".older-row.is-current .older-author").textContent, one(".older-row.is-current .older-mark").textContent]).toEqual(["Emil", "read"]);
  });
});

describe("finding", () => {
  it("keeps the focus in the field while typing, then on the rows, and tells how many", async () => {
    const { app, one, press } = await show(fakeSite({ a: [1, 1, 1] }).site, "#/group/a");
    await press("T");
    expect(document.activeElement).toBe(one("#find"));
    const type = async (text: string) => {
      const field = one("#find") as HTMLInputElement;
      field.value = text;
      await act(async () => { field.dispatchEvent(new InputEvent("input", { bubbles: true })); await settled(); });
    };
    await type("t2");
    expect([document.activeElement, one("#find-count").textContent, root!.querySelectorAll("[role=row]").length]).toEqual([one("#find"), "1 of 3 threads", 1]);
    await type("t2x");
    expect(one("#find-count").textContent).toBe("No thread matches");
    expect(document.activeElement).toBe(one("#find"));
    await type("t3");
    act(() => void app.press(key("Enter"), "filter"));
    expect(document.activeElement).toBe(one("[role=row]"));
    await press("Escape");
    expect([root!.querySelector("#find"), root!.querySelectorAll("[role=row]").length, document.activeElement?.getAttribute("aria-label")]).toEqual([null, 3, expect.stringContaining("T1")]);
  });

  it("G goes to a group by a part of its name", async () => {
    const { app, one, press, wait } = await show(fakeSite({ "de.café": [1], "demo.tea": [1] }).site, "#/");
    await press("G");
    const field = one("#go-to-field") as HTMLInputElement;
    field.value = "CAFE";
    await act(async () => { field.dispatchEvent(new InputEvent("input", { bubbles: true })); });
    await act(async () => { field.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true })); });
    await wait();
    expect(app.state.place).toEqual({ screen: "group", group: "de.café" });
  });
});

describe("the search over all groups", () => {
  const bad = '<img src=x onerror=boom()><script>boom()</script>';
  const hit = (group: string, number: number, more: Partial<Hit> = {}): Hit => ({
    group, number, groups: [{ group, number }], messageId: `<${group}${number}@x>`, subject: `Helmet ${number}`, from: "Anna", date: "2026-12-16T11:00:00Z", lines: 2, state: "unread", ...more,
  });
  const found = { ...fakeSite({ a: [1, 1, 1] }).site, search: async () => ({ hits: [hit("a", 3), hit("a", 2, { state: "read", groups: [{ group: "a", number: 2 }, { group: "b", number: 7 }] }), hit("a", 1, { subject: bad, from: bad })], next: "p" }) };
  const enter = async (field: HTMLElement, text: string) => {
    (field as HTMLInputElement).value = text;
    await act(async () => { field.dispatchEvent(new InputEvent("input", { bubbles: true })); await settled(); });
  };

  it("has a name for each field and region, and leads from the fields to the rows and to an article", async () => {
    const { app, api, one, press, wait } = await show(found, "#/group/a");
    await act(async () => { one("#header button:nth-of-type(2)").click(); await settled(); });
    expect([document.title, document.activeElement, (one("#search-groups") as HTMLInputElement).value]).toEqual(["Search all groups · gonn", one("#search-subject"), ""]);
    root!.querySelectorAll<HTMLInputElement>(".search input").forEach((field) => expect(field.labels?.[0]?.textContent).toBeTruthy());
    expect(one("form").getAttribute("role")).toBe("search");
    expect(one("#search-subject").getAttribute("aria-describedby")!.split(" ").every((id) => one(`#${id}`))).toBe(true);
    for (const [offer, groups] of [["Only a", "a"], ["All groups", ""]]) {
      expect(one(".search-all").textContent).toBe(offer);
      act(() => one(".search-all").click());
      expect([(one("#search-groups") as HTMLInputElement).value, document.activeElement]).toEqual([groups, one("#search-subject")]);
    }
    await enter(one("#search-subject"), "helmet");
    expect(api.search).not.toHaveBeenCalled();
    await act(async () => { one("form").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true })); await settled(); });
    expect(one("#search-status").textContent).toBe("3 articles found so far. There may be more.");
    expect(document.activeElement?.getAttribute("aria-label")).toMatch(/^unread, Helmet 3, Anna, a, /);
    await press("ArrowDown");
    expect(document.activeElement?.getAttribute("aria-label")).toMatch(/^read, Helmet 2, Anna, a, b, /);
    expect(one(".is-current").className).toBe("thread hit is-read is-current");
    await act(async () => { root!.querySelectorAll<HTMLElement>(".hit")[0]!.click(); await settled(); });
    expect([document.activeElement?.id, one("#title").textContent, document.title]).toEqual(["article", "a", "a · gonn"]);
    await act(async () => app.run("back"));
    await wait();
    expect(document.activeElement?.getAttribute("aria-label")).toMatch(/^read, Helmet 3/);
  });

  it("shows the headers of strangers as text", async () => {
    const { one } = await show(found, "#/search?subject=helmet");
    expect(root!.querySelectorAll("#hits img, #hits script, #hits [onerror]")).toHaveLength(0);
    expect(root!.querySelectorAll<HTMLElement>(".hit")[2]!.querySelector(".thread-subject")!.textContent).toBe(bad);
    expect(one("#hits")).not.toBeNull();
  });

  it("puts the focus on the field for a group when gonn needs one", async () => {
    const { one } = await show({ ...found, search: async () => { throw new ApiError(409, "group_needed", ""); } }, "#/search?subject=helmet");
    expect(document.activeElement).toBe(one("#search-groups"));
    expect([one("[role=alert] .error").textContent, one("#search-groups").getAttribute("aria-invalid"), one("#search-groups").getAttribute("aria-describedby")])
      .toEqual([texts.groupNeeded, "true", "search-problem"]);
  });

  it("says that nothing was found, and what was searched", async () => {
    const { one } = await show({ ...found, search: async () => ({ hits: [], next: null, onlyGroup: "a" }) }, "#/search?subject=helmet&groups=a");
    expect(one("#search-status").textContent).toBe(`${texts.noHits} ${texts.onlyGroup("a")}`);
    expect([root!.querySelector("#hits"), root!.querySelector(".page-actions"), document.activeElement]).toEqual([null, null, one("[data-home]")]);
  });

  it("folds its fields in a narrow window, and says what is in them", async () => {
    const { app, one } = await show(found, "#/search?subject=helmet&groups=a&first=2026-12-01");
    act(() => app.setNarrow(true));
    await act(async () => undefined);
    expect([root!.querySelector("#search-author"), one(".search-fold").textContent, one(".search-fold").getAttribute("aria-expanded")]).toEqual([null, "▸ in a · from 2026-12-01", "false"]);
    await act(async () => one(".search-fold").click());
    expect(one("#search-author")).not.toBeNull();
  });

  it("shows the whole thread with the articles of other groups named", async () => {
    const article = (group: string, number: number, depth: number) => ({ ...hit(group, number), depth });
    const { one, press } = await show({ ...found, thread: async () => ({ more: false, thread: { root: "<r>", subject: "Helmet", startMissing: true, articles: [article("a", 3, 0), article("b", 7, 9)] } }) }, "#/search?subject=helmet");
    await press("t");
    expect([one("#title").textContent, one("h2").textContent, one("[role=status]:not(#caps):not(#connection)").textContent]).toEqual(["Whole thread", "Helmet", "2 articles. The first one is not here."]);
    expect(document.activeElement?.getAttribute("aria-label")).toMatch(/^unread, Anna, 2 lines, /);
    expect([...root!.querySelectorAll(".article-row-title")].map((row) => [row.className, row.textContent])).toEqual([["article-row-title is-depth-0", "Anna2 lines"], ["article-row-title is-depth-6", "Anna2 linesb"]]);
  });
});

describe("writing", () => {
  const answer = async () => {
    const shown = await show({ ...fakeSite({ a: [1] }).site, session: async () => ({ username: "ada", postIdentity: null, motd: null }) }, "#/group/a");
    await shown.press("a", " ", "F");
    return shown;
  };

  it("begins below the quotation, with a name for each field", async () => {
    const { one } = await answer();
    const text = one("#write-text") as HTMLTextAreaElement;
    expect(document.activeElement).toBe(one("#write-name")); // Until he has a name, the reader is asked first.
    expect([text.selectionStart, text.value.endsWith("\n\n")]).toEqual([text.value.length, true]);
    root!.querySelectorAll<HTMLInputElement>("#write input, #write textarea").forEach((field) => expect(field.labels?.[0]?.textContent).not.toBe(""));
    expect(one("#write-address").getAttribute("aria-describedby")).toBe("write-seen");
    expect(one("#title").textContent).toBe("Answer");
  });

  it("begins above the signature, which the settings keep", async () => {
    const { app, one, press } = await show(fakeSite({ a: [1] }).site, "#/group/a");
    act(() => app.run("settings"));
    const field = one("#signature") as HTMLTextAreaElement;
    const keep = async (text: string) => {
      await act(async () => { field.value = text; field.dispatchEvent(new Event("input", { bubbles: true })); });
      await act(async () => field.form!.querySelector("button")!.click());
    };
    await keep("1\n2\n3\n4\n5");
    expect(one("#settings [role=alert]").textContent).toContain("5 lines");
    await keep("Ada");
    expect([one("#settings [role=alert]").textContent, app.state.settings["signature"]]).toEqual(["", "Ada"]);
    act(() => app.closeDialog());
    await press("a", " ", "F");
    const text = one("#write-text") as HTMLTextAreaElement;
    expect([text.value.slice(text.selectionStart), text.value.slice(0, text.selectionStart).endsWith("\n\n")]).toEqual(["\n-- \nAda", true]);
  });

  it("sets names of groups apart, and says where the answer goes only while it does", async () => {
    const gonn = fakeSite({ a: [1], b: [1] });
    const strange = { messageId: "<q@x>", groups: [{ group: "a", number: 1 }], answers: null, parts: [], headers: [["Newsgroups", "a"], ["Followup-To", "b,\u202Eevil"]].map(([name, value]) => ({ name, value })) };
    const { app, one, press } = await show({ ...gonn.site, article: async () => strange as unknown as Article }, "#/group/a");
    await press("a", " ", "F");
    const note = () => one("#write-groups-notes .is-warning");
    expect([...note().querySelectorAll("bdi")].map(({ textContent }) => textContent)).toEqual(["b", "\u202Eevil"]);
    expect(note().textContent).toContain("So your answer goes there.");
    await act(async () => app.changeWriting({ groups: "a" }));
    expect(note().textContent).not.toContain("goes there");
  });

  it("keeps the focus when the fields for the name go", async () => {
    const { app, one } = await answer();
    await act(async () => app.changeWriting({ identity: { name: "Ada", address: "ada@example.net" }, text: "Yes" }));
    expect(document.activeElement).toBe(one("#write-name"));
    await act(async () => app.changeWriting({ identity: undefined }));
    expect(document.activeElement).toBe(one("#write-text"));
  });

  it("says what is wrong, and leaves a way back to the text", async () => {
    const { app, one } = await answer();
    const text = one("#write-text") as HTMLTextAreaElement;
    await act(async () => { text.value += "Yes"; text.dispatchEvent(new Event("input", { bubbles: true })); });
    await act(async () => one("#go").click());
    expect(one("[role=alert]").textContent).toContain("address");
    await act(async () => app.closeWriting());
    expect(document.activeElement).toBe(one("#article"));
    await act(async () => one("#draft button").click());
    expect((one("#write-text") as HTMLTextAreaElement).value).toMatch(/Yes$/);
  });
});

it("the introduction leaves the focus on the menu", async () => {
  const { one, press } = await show(fakeSite({ a: [1] }).site, "#/group/a");
  expect([one("#intro-title").textContent, document.activeElement]).toEqual(["Step 1 of 3", one("[data-home]")]);
  await press("a");
  expect(one("#intro [role=status]").textContent).toContain("Step 2 of 3");
  await act(async () => root!.querySelectorAll<HTMLElement>("#intro button")[1]!.click());
  expect(root!.querySelector("#intro")).toBeNull();
});

describe("catching up", () => {
  it("asks with one radio button for each choice, and keeps the focus on the chosen one", async () => {
    const { one, press } = await show(fakeSite({ a: Array.from({ length: 501 }, () => 1) }).site, "#/group/a");
    expect(one("legend").textContent).toBe("a has 501 unread articles. What do you want to see?");
    expect(root!.querySelectorAll("input[type=radio]").length).toBe(7);
    await press("ArrowDown");
    expect(document.activeElement?.closest("label")?.textContent).toContain("the newest 100");
    expect(document.activeElement).toBe(one("[data-home]"));
  });

  it("has a list with a name for each group", async () => {
    const { app, one } = await show(fakeSite({ a: [1], b: [1] }).site, "#/catch-up");
    const choice = one("#decide-a") as HTMLSelectElement;
    expect(choice.labels?.[0]?.textContent).toContain("a");
    await act(async () => { choice.value = "read"; choice.dispatchEvent(new Event("change", { bubbles: true })); });
    expect(app.state.catchUp.choices).toEqual({ a: "read" });
    expect(one("#go").textContent).toContain("Do this for 1 group");
  });
});

describe("the help", () => {
  it("leads to the handbook in a new tab, at a desk and on a phone", async () => {
    const { app, one } = await show(fakeSite({ a: [2, 1] }).site, "#/group/a");
    for (const narrow of [false, true]) {
      act(() => app.setNarrow(narrow));
      act(() => app.run("help"));
      const link = one("dialog#help a.help-link") as HTMLAnchorElement;
      expect(link.getAttribute("href")).toBe("/handbooks/reader/");
      expect(link.target).toBe("_blank");
      expect(link.rel).toBe("noopener");
      expect(link.textContent).toBe("More in the handbook for readers (opens in a new tab)");
      expect(one("dialog#help .help-link .spoken").textContent).toBe(" (opens in a new tab)");
      act(() => app.closeDialog());
    }
  });
});

describe("a narrow window", () => {
  it("has no labels, and everything else under More and in the menu of a row", async () => {
    const { app, one, wait } = await show(fakeSite({ a: [2, 1], b: [1] }).site, "#/group/a");
    act(() => app.setNarrow(true));
    await wait();
    expect(one(".thread-label")).toBeNull();
    expect(document.activeElement?.getAttribute("aria-label")).toMatch(/^T1, /);
    expect([...root!.querySelectorAll("#header button")].map((button) => button.textContent)).toEqual(["Groups", "More?"]);
    act(() => app.run("help"));
    expect([...root!.querySelectorAll(".command-text")].map((text) => text.textContent)).toEqual(expect.arrayContaining(["Settings", "Log out"]));
    act(() => app.closeDialog());
    act(() => one(".popup-button").click());
    expect(one("dialog#popup").textContent).toContain("Show its 2 articles");
    expect(document.activeElement?.textContent).toBe("Select");
  });
});

it("no row moves when the first group is chosen", async () => {
  const gonn = fakeSite({ a: [1] }).site;
  const none = { version: "1", groups: [] };
  const { wait } = await show({ ...gonn, groups: async () => none, allGroups: async () => [{ name: "a", description: "", posting: "open", subscribed: false }] as never }, "#/all");
  await wait();
  const above = () => root!.querySelector("#all-groups")!.parentElement!.children.length;
  const before = above();
  act(() => root!.querySelector<HTMLElement>("#all-groups button")!.click());
  expect(root!.querySelector("#all-groups button")!.getAttribute("aria-pressed")).toBe("true");
  expect(above()).toBe(before);
});
