// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import group from "../../../../internal/adminapi/examples/group.json";
import uses from "../../../../internal/adminapi/examples/group-uses.json";
import storage from "../../../../internal/adminapi/examples/storage.json";
import found from "../../../../internal/adminapi/examples/groups.json";
import { refusal } from "../logic/testing";
import { pages } from "../pages";
import { typingPause } from "../logic/patterns";
import { cleanUp, showApp } from "../views/testing";

beforeEach(() => void vi.useFakeTimers());
afterEach(() => {
  cleanUp();
  vi.useRealTimers();
});

type Shown = Awaited<ReturnType<typeof showApp>>;
const later = (shown: Shown, time = 0) => shown.wait(() => vi.advanceTimersByTimeAsync(time));
const submit = (shown: Shown, form: string) => shown.wait(() => shown.one(form).dispatchEvent(new Event("submit", { bubbles: true, cancelable: true })));
const choose = (shown: Shown, value: string) => shown.wait(() => {
  const select = shown.one<HTMLSelectElement>("select");
  select.value = value;
  select.dispatchEvent(new Event("change", { bubbles: true }));
});
const bad = "<img src=x onerror=boom()>";

describe("the list of groups", () => {
  const list = { "GET /groups": found };

  it("shows a part of the groups, and leads to each and to the next part", async () => {
    const { all, one, asked } = await showApp(list, "#/groups?after=comp.lang.c%2B%2B");
    expect(asked).toContain("GET /groups?after=comp.lang.c%2B%2B");
    expect(all("tbody tr").map((row) => [...row.children].map((cell) => cell.textContent))).toEqual([
      ["comp.lang.goÜber Go", "unmoderated", "Über Go"], ["local.Reviewmoderated (plain)", "moderated (plain)", ""],
    ]);
    expect(one("tbody a").getAttribute("href")).toBe("#/groups/comp.lang.go");
    expect(one(".group-range").textContent).toBe("2 to 3 of 4");
    expect(all(".group-pager a").map((link) => [link.textContent, link.getAttribute("href")])).toEqual([
      ["From the start", "#/groups"], ["Next", "#/groups?after=local.Review"],
    ]);
  });

  it("asks for a filter after a pause, from the start, and keeps the focus in the field", async () => {
    const shown = await showApp(list, "#/groups?after=a");
    const { one, type, asked, address, answers } = shown;
    one("#group-filter").focus();
    asked.length = 0;
    await type("#group-filter", "c");
    await type("#group-filter", "c++ x");
    expect([asked, address.hash]).toEqual([[], "#/groups?filter=c%2B%2B+x"]);
    answers["GET /groups"] = { groups: [], carried: 50_000, found: 0, before: 0 };
    await later(shown, typingPause);
    await later(shown);
    expect(asked).toEqual(["GET /groups?filter=c%2B%2B+x"]);
    expect(one(".table-empty").textContent).toBe("No group matches the filter.");
    expect(one(".group-range").textContent).toBe("0 of 0 that match, 50,000 in all");
    expect(document.activeElement).toBe(one("#group-filter"));
  });

  it("goes to the top of the next part", async () => {
    const shown = await showApp(list, "#/groups");
    await shown.wait(() => shown.app.go("#/groups?after=local.Review"));
    await later(shown);
    await later(shown);
    expect(document.activeElement).toBe(shown.one(".group-range"));
  });

  it("adds a group, and goes to it", async () => {
    const shown = await showApp({ ...list, "POST /groups/local.c%2B%2B": undefined }, "#/groups");
    const { one, press, type, asked, bodies, address, all } = shown;
    await press("Add a group…");
    expect(document.activeElement).toBe(one("form input"));
    await type("form input", "local..c");
    await submit(shown, "form");
    expect(one(".form-error").textContent).toContain("with a dot between two parts");
    expect(asked.some((each) => each.startsWith("POST"))).toBe(false);
    await type("form input", " local.c++ ");
    expect(one(".form-error").textContent).toBe("");
    await type("form .form-field:nth-of-type(2) input", " Text ");
    await choose(shown, "plain");
    await submit(shown, "form");
    const at = asked.indexOf("POST /groups/local.c%2B%2B");
    expect(bodies[at]).toEqual({ moderated: true, submission: "plain", description: "Text" });
    expect(address.hash).toBe("#/groups/local.c%2B%2B");
    expect(all("form input")).toHaveLength(0);
  });

  it("leads to a group that is there already, and forgets that for another name", async () => {
    const shown = await showApp({
      ...list, "POST /groups/local.review": Object.assign(refusal("changed"), { present: group }), "POST /groups/control.cancel": refusal("refused"),
    }, "#/groups");
    await shown.press("Add a group…");
    await shown.type("form input", "local.review");
    await submit(shown, "form");
    expect(shown.one(".stale").textContent).toContain("There is one already");
    expect(shown.one(".group-form > p a").getAttribute("href")).toBe("#/groups/local.review");
    await shown.type("form input", "control.cancel");
    await submit(shown, "form");
    expect(shown.all(".stale")).toHaveLength(0);
    expect(shown.one(".problem-text").textContent).toBe(refusal("refused").message);
  });
});

describe("the page of a group", () => {
  const page = { "GET /groups/local.review": group, "GET /groups/local.review/uses": uses, "GET /groups/local.review/removal": { text: "Readers no longer see it.\n" }, "GET /groups": found };
  const open = (own: Record<string, unknown> = {}) => showApp({ ...page, ...own }, "#/groups/local.review");

  it("calls only a number of days an estimate", async () => {
    const keeps = { days: null, why: "idle", filling: false, resized: false, retired: false };
    const { one } = await open({ "GET /storage": { ...storage, metabufs: [{ ...storage.metabufs[0]!, name: uses.storage.to, keeps }] } });
    expect(one(".group-kept").textContent).toBe("Keeps articles: For everNothing came in the last day, so nothing is overwritten.");
  });

  it("says how long the metabuf keeps articles, and does without that", async () => {
    const { one } = await open({ "GET /storage": { ...storage, metabufs: [{ ...storage.metabufs[0]!, name: uses.storage.to }] } });
    expect(one(".group-kept").textContent).toContain("Keeps articles: About 13 days");
    expect(one(".group-kept").textContent).toContain("An estimate: the size of the metabuf by what came in the last day.");
    cleanUp();
    const without = await open();
    expect(without.all(".group-kept, .problem")).toEqual([]);
    expect(without.one(".group-uses").textContent).toContain(uses.storage.to);
  });

  it("says where its articles are, who moderates it and who gets it", async () => {
    const { all, one, root } = await open({ "GET /groups/local.review/uses": { ...uses, peers: [{ name: bad, paused: true }] } });
    expect(one("h1").textContent).toBe("local.review");
    expect(all(".fact-name").map((name) => name.textContent)).toEqual(["Articles", "Moderator address", "Peers that get it"]);
    expect(all(".fact-value")[0]!.textContent).toContain("In metabuf default, by rule default");
    expect(all(".fact-value")[1]!.textContent).toBe("local-review@example.netgonn sends no mail, since mail.server is not set");
    expect(all(".fact-value")[2]!.textContent).toBe(`${bad}, paused`);
    expect(root.querySelectorAll("img")).toHaveLength(0);
    expect(one<HTMLInputElement>("form input").value).toBe("Reviewed posts");
    expect(one<HTMLSelectElement>("select").value).toBe("wrapped");
  });

  it("links to a peer once there is a page for it", async () => {
    const without = await open();
    expect(without.all(".group-peers a")).toHaveLength(pages.some(({ path }) => path === "/peers/:peer") ? 2 : 0);
    cleanUp();
    const others = pages.filter(({ path }) => path !== "/peers/:peer");
    const { all } = await showApp(page, "#/groups/local.review", [...others, { path: "/peers/:peer", title: "Peer", access: "full", view: () => null }]);
    expect(all(".group-peers a").map((link) => link.getAttribute("href"))).toEqual(["#/peers/downstream", "#/peers/slow"]);
  });

  it("saves each form by itself, with the mark", async () => {
    const marks: unknown[] = [];
    const noted = (_: unknown, __: string, headers: Record<string, string>) => void marks.push(headers["Gonn-Mark"]);
    const shown = await open({ "POST /groups/local.review/description": noted, "POST /groups/local.review/moderation": noted });
    const { type, one, asked, bodies } = shown;
    await type("form input", "New text ");
    await choose(shown, "unmoderated");
    await submit(shown, "form[aria-label=Description]");
    expect(bodies[asked.indexOf("POST /groups/local.review/description")]).toEqual({ description: "New text" });
    expect(one("form[aria-label=Description] [role=status]").textContent).toBe("Saved.");
    expect(one<HTMLSelectElement>("select").value).toBe("unmoderated"); // Not saved yet.
    await submit(shown, "form[aria-label=Moderation]");
    expect(bodies[asked.indexOf("POST /groups/local.review/moderation")]).toEqual({ moderated: false });
    expect(marks).toEqual([group.mark, group.mark]);
    expect(asked.filter((each) => each.endsWith("/uses"))).toHaveLength(3);
  });

  it("keeps the focus on the button while it saves, and saves once", async () => {
    let answer!: () => void;
    const shown = await open({ "POST /groups/local.review/description": () => new Promise<void>((resolve) => (answer = resolve)) });
    const { one, type, asked } = shown;
    await type("form input", "New");
    const button = one("form[aria-label=Description] button");
    button.focus();
    await submit(shown, "form[aria-label=Description]");
    await submit(shown, "form[aria-label=Description]");
    expect([button.getAttribute("aria-disabled"), button.hasAttribute("disabled"), document.activeElement === button]).toEqual(["true", false, true]);
    await shown.wait(() => answer());
    expect(asked.filter((each) => each.startsWith("POST"))).toHaveLength(1);
    expect([button.getAttribute("aria-disabled"), one("form [role=status]").textContent]).toEqual(["false", "Saved."]);
  });

  it("moves the focus to the title when the notice goes with its button", async () => {
    const shown = await open({ "POST /groups/local.review/description": Object.assign(refusal("changed"), { present: { mark: "other", state: { ...group.state, description: "Theirs" } } }) });
    await shown.type("form input", "Mine");
    await submit(shown, "form[aria-label=Description]");
    await shown.press("Discard what I typed");
    await later(shown);
    expect([shown.one<HTMLInputElement>("form input").value, document.activeElement?.id]).toEqual(["Theirs", "title"]);
  });

  it("shows the words of a refusal, and keeps what was typed", async () => {
    const shown = await open({ "POST /groups/local.review/description": refusal("refused") });
    await shown.type("form input", "New");
    await submit(shown, "form[aria-label=Description]");
    expect(shown.one(".problem-text").textContent).toBe(refusal("refused").message);
    expect(shown.one<HTMLInputElement>("form input").value).toBe("New");
    expect(shown.one("form [role=status]").textContent).toBe("");
  });

  it("says what a removal does, wants the name, and goes back to the list", async () => {
    const { press, one, type, asked, address, all } = await open({ "DELETE /groups/local.review": undefined });
    await press("Remove the group…");
    expect(one("dialog .dialog-text").textContent).toBe("Readers no longer see it.\n");
    expect(one<HTMLButtonElement>("dialog .is-danger").disabled).toBe(true);
    await type("dialog input", "local.review");
    await press("Remove the group");
    expect(asked).toContain("DELETE /groups/local.review");
    expect([address.hash, all("dialog").length]).toEqual(["#/groups", 0]);
  });

  it("does not ask before it knows what a removal does", async () => {
    const { press, all, one } = await open({ "GET /groups/local.review/removal": refusal("busy") });
    await press("Remove the group…");
    expect([all("dialog").length, one(".problem-text").textContent]).toEqual([0, refusal("busy").message]);
  });

  it("says that a group is not there, or no longer", async () => {
    const { root } = await showApp({}, "#/groups/local.none");
    expect(root.querySelector(".page")!.textContent).toContain("This site does not carry local.none. All groups");
    cleanUp();
    const shown = await open({ "POST /groups/local.review/description": Object.assign(refusal("changed"), { present: { mark: "none", state: null } }) });
    await shown.type("form input", "New");
    await submit(shown, "form[aria-label=Description]");
    expect(shown.one(".stale").textContent).toContain("This is gone");
    expect(shown.all(".facts, .is-danger, form button")).toHaveLength(0);
    expect(shown.one<HTMLInputElement>("form input").value).toBe("New");
  });

  it("says that saving replaces bytes that are not UTF-8", async () => {
    const { one } = await open({ "GET /groups/local.review": { ...group, state: { ...group.state, description: "\uFFFDber" } } });
    expect(one("form .form-hint").textContent).toContain("Saving replaces them");
  });
});
