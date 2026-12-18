// @vitest-environment happy-dom
import { render } from "preact";
import { act } from "preact/test-utils";
import { afterEach, describe, expect, it } from "vitest";
import type { Api, Article } from "../logic/api";
import { fakeSite, key, offline, settled, testApp } from "../logic/testing";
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
});

describe("finding", () => {
  it("keeps the focus in the field while typing, then on the rows, and tells how many", async () => {
    const { app, one, press } = await show(fakeSite({ a: [1, 1, 1] }).site, "#/group/a");
    await press("/");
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
