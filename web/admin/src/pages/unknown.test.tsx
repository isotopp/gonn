// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import list from "../../../../internal/adminapi/examples/unknown.json";
import likeExample from "../../../../internal/adminapi/examples/unknown-like.json";
import proposals from "../../../../internal/adminapi/examples/unknown-proposals.json";
import type { ApiError } from "../logic/api";
import { attentionEvery } from "../logic/overview";
import { offline, refusal } from "../logic/testing";
import { settleTime, type Like, type Listed, type Proposal } from "../logic/unknown";
import { cleanUp, showApp } from "../views/testing";

beforeEach(() => {
  localStorage.clear();
  vi.useFakeTimers();
});
afterEach(() => {
  cleanUp();
  vi.restoreAllMocks();
  vi.useRealTimers();
});

const [approved, waits, signed, odd, settled] = proposals as unknown as [Proposal, Proposal, Proposal, Proposal, { settled: string }];
const like = likeExample as Like;
const oddLike: Like = { mark: "odd-mark", shown: "odd-shown", groups: [{ name: "odd.group" }] };
const bad = "<img src=x onerror=boom()>\u202e";
const words = (text: string) => ({ text: `${text}\n` });
const changed = (state: unknown): ApiError => Object.assign(refusal("changed"), { present: { mark: "new", state } });

/** The page, with a gonn that has the examples. It takes decisions already. */
async function open(own: Record<string, unknown> = {}, hash = "#/unknown") {
  const all: Record<string, unknown> = { "GET /unknown": list, "GET /unknown/odd.group/like": oddLike, "GET /unknown/alt.approved/like": like, "GET /unknown/alt.example.new/like": like };
  for (const each of [approved, waits, signed, odd]) {
    all[`GET /unknown/${each.state.name}`] = each;
    for (const call of ["create", "create-like", "junk", "junk-hierarchy"]) {
      all[`POST /unknown/${each.state.name}/${call}`] = words(`done ${call} ${each.state.name}`);
    }
  }
  const marks: (string | undefined)[] = [];
  const shown = await showApp({ ...all, ...own }, hash);
  const later = (time = settleTime) => shown.wait(() => vi.advanceTimersByTimeAsync(time));
  const press = (key: string, more: KeyboardEventInit = {}, target: Element = document.activeElement ?? document.body) =>
    shown.wait(() => target.dispatchEvent(new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true, ...more })));
  const key = async (...pressed: string[]) => {
    for (const each of pressed) {
      await press(each);
      await later();
    }
  };
  const name = () => shown.all(".unknown-name")[0]?.textContent;
  /** The calls that change something, with what was sent. */
  const sent = () => shown.asked.map((call, at) => [call, shown.bodies[at]] as const).filter(([call]) => call.startsWith("POST /unknown"))
    .map(([call, body]) => `${call} ${JSON.stringify(body)}`.replace("POST /unknown/", ""));
  await later();
  return { ...shown, later, key, pressKey: press, name, sent, marks };
}
type Shown = Awaited<ReturnType<typeof open>>;
const button = (shown: Shown, start: string) => shown.all("button").find((each) => each.textContent!.startsWith(start))!;
const texts = (elements: HTMLElement[]) => elements.map((element) => element.textContent);

describe("a proposal", () => {
  it("has what is known of the group, the default and its reason", async () => {
    vi.stubEnv("TZ", "UTC");
    const shown = await open({}, "#/unknown?group=alt.example.new");
    expect([shown.name(), shown.one("#unknown-why").textContent, shown.one("#unknown-left").textContent]).toEqual([
      "alt.example.new", "gonn proposes to create it, since a newgroup waits for review.", "4 groups to decide on"]);
    expect(texts(shown.all(".fact"))).toEqual([
      "NewgroupModerated, unsignedAn example21 Dec 2026, 10:00:00, <ng@example.org>",
      "Articles4, none approved", "Authors3", "Peersupstream<b>other</b>",
      "Last article<img src=x onerror=boom()>28 Dec 2026, 17:00:00, <a1@example.net>", "First article20 Dec 2026, 09:00:00",
    ]);
    expect(shown.root.querySelectorAll("img, b")).toHaveLength(0);
    expect(texts(shown.all(".unknown-decisions button"))).toEqual(["CreatecEnter", "Create all like ita", "Junkj", "Junk all of alth", "Laterl"]);
    expect(shown.one(".unknown-decisions .is-main").getAttribute("aria-keyshortcuts")).toBe("c Enter");
    vi.unstubAllEnvs();
  });

  it("offers nothing for a hierarchy with a key", async () => {
    const shown = await open({}, "#/unknown?group=de.comp.mis");
    expect(texts(shown.all(".unknown-decisions button"))).toEqual(["Createc", "JunkjEnter", "Laterl"]);
    expect(texts(shown.all(".fact")).at(-1)).toBe("Similarde.comp.misc, which the site carries");
    await shown.key("a", "h");
    expect([shown.sent(), shown.all("dialog").length]).toEqual([[], 0]);
    await shown.key("Enter");
    expect(shown.sent()).toEqual(["de.comp.mis/junk {}"]);
  });

  it("shows names, subjects and errors of strangers as text", async () => {
    const strange = { ...waits, state: { ...waits.state, name: bad, reason: bad, hierarchy: bad, newgroup: { ...waits.state.newgroup!, description: bad, message_id: bad } }, seen: { ...waits.seen, peers: [bad, "\uFFFD"], subject: bad } };
    const at = `/unknown/${encodeURIComponent(bad)}`;
    const shown = await open({ "GET /unknown": { groups: [{ name: bad, default: "create", articles: 1 }] }, [`GET ${at}`]: strange, [`GET ${at}/like`]: { ...like, groups: [{ name: bad, similar: bad, description: bad }] } });
    await shown.key("a");
    expect(shown.name()).toBe(bad);
    expect(shown.root.querySelectorAll("img")).toHaveLength(0);
    for (const element of shown.all("*").filter(({ children, textContent }) => children.length === 0 && textContent!.includes(bad))) {
      expect(element.closest("bdi"), element.outerHTML).not.toBeNull();
    }
  });
});

describe("the keys", () => {
  it("take the default with Enter, and go on to the next proposal", async () => {
    const shown = await open({}, "#/unknown?group=alt.example.new");
    await shown.key("Enter");
    expect(shown.sent()).toEqual([`alt.example.new/create {"shown":"${waits.shown}"}`]);
    expect([shown.name(), shown.one(".unknown-done").textContent, shown.address.hash]).toEqual(["de.comp.mis", "done create alt.example.new", "#/unknown?group=de.comp.mis"]);
    expect(document.activeElement).toBe(shown.one(".unknown-name"));
    await shown.key("Enter", "Enter");
    expect(shown.sent().slice(1)).toEqual(["de.comp.mis/junk {}", "odd.group/junk-hierarchy {}"]);
    expect([shown.name(), shown.one("#unknown-left").textContent]).toEqual(["alt.approved", "1 group to decide on"]);
  });

  it("are those of the command", async () => {
    const shown = await open({}, "#/unknown?group=alt.example.new");
    await shown.key("l");
    expect([shown.sent(), shown.name(), shown.one("#unknown-left").textContent]).toEqual([[], "de.comp.mis", "3 groups to decide on, 1 left for later"]);
    await shown.key("c", "j");
    expect(shown.sent()).toEqual([`de.comp.mis/create {"shown":"${signed.shown}"}`, "odd.group/junk {}"]);
    await shown.key("l");
    expect([shown.name(), shown.one("#unknown-end").textContent]).toEqual(["That was all", "You left 2 groups for later."]);
    expect(document.activeElement).toBe(shown.one(".unknown-name"));
    await shown.key("Enter", "c");
    expect(shown.sent()).toHaveLength(2);
    await shown.press("Look again");
    expect(shown.name()).toBe("alt.approved");
  });

  it("do nothing with a modifier, held down, in a field, or while a dialog is open", async () => {
    const shown = await open({}, "#/unknown?group=alt.example.new");
    for (const more of [{ ctrlKey: true }, { metaKey: true }, { altKey: true }, { shiftKey: true }, { repeat: true }]) {
      await shown.pressKey("c", more);
      await shown.pressKey("Enter", more);
    }
    const field = shown.one("input[type=search]");
    field.focus();
    await shown.key("c", "j", "Enter");
    field.blur();
    await shown.pressKey("Enter", {}, button(shown, "Junk")); // It presses the button already.
    await shown.pressKey("x");
    await shown.pressKey("constructor");
    expect(shown.sent()).toEqual([]);
    await shown.key("a");
    expect(shown.all("dialog")).toHaveLength(1);
    await shown.pressKey("c", {}, document.body);
    expect(shown.sent()).toEqual([]);
  });

  it("never decide twice, or on a proposal that nobody has seen", async () => {
    let answer!: (value: unknown) => void;
    const shown = await open({ "POST /unknown/alt.example.new/create": () => new Promise((resolve) => (answer = resolve)) }, "#/unknown?group=alt.example.new");
    await shown.pressKey("c");
    await shown.later();
    await shown.key("c", "j", "l");
    await shown.wait(() => button(shown, "Junk").click());
    expect(shown.sent()).toHaveLength(1);
    await shown.wait(() => answer(words("created")));
    expect(shown.name()).toBe("de.comp.mis");
    await shown.pressKey("c");
    await shown.wait(() => button(shown, "Create").click());
    await shown.later(settleTime - 1);
    await shown.pressKey("l");
    expect([shown.sent().length, shown.name()]).toEqual([1, "de.comp.mis"]);
    await shown.later(1);
    await shown.pressKey("j");
    expect(shown.sent()).toHaveLength(2);
  });

  it("can be switched off, which the browser remembers", async () => {
    const shown = await open({}, "#/unknown?group=alt.example.new");
    await shown.wait(() => shown.one("input[type=checkbox]").click());
    await shown.key("c", "Enter");
    expect([shown.sent(), shown.all("kbd").length, shown.one(".unknown-decisions .is-main").hasAttribute("aria-keyshortcuts")]).toEqual([[], 0, false]);
    cleanUp();
    const again = await open({}, "#/unknown?group=alt.example.new");
    expect(again.one<HTMLInputElement>("input[type=checkbox]").checked).toBe(false);
    again.one("input[type=checkbox]").focus();
    await again.wait(() => again.one("input[type=checkbox]").click());
    await again.key("c"); // A letter means nothing to a checkbox.
    expect(again.sent()).toHaveLength(1);
  });

  it("work if the browser keeps nothing", async () => {
    vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => { throw new Error("denied"); });
    vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => { throw new Error("denied"); });
    const shown = await open({}, "#/unknown?group=alt.example.new");
    await shown.wait(() => shown.one("input[type=checkbox]").click());
    await shown.key("c");
    expect(shown.sent()).toEqual([]);
    await shown.wait(() => shown.one("input[type=checkbox]").click());
    await shown.key("c");
    expect(shown.sent()).toHaveLength(1);
  });
});

describe("a decision about many", () => {
  it("names all groups first, and creates those", async () => {
    const shown = await open({ "POST /unknown/alt.approved/create-like": words(Array.from({ length: 900 }, (_, at) => `created ${at}`).join("\n")) });
    await shown.key("a");
    expect(texts(shown.all("dialog h2, dialog li"))).toEqual([
      "Create these 2 groups?", "alt.approvedmoderated, since all articles are approved", "alt.example.newmoderated. An example"]);
    expect(shown.sent()).toEqual([]);
    await shown.press("Cancel");
    expect([shown.all("dialog").length, shown.sent().length]).toEqual([0, 0]);
    await shown.key("a");
    await shown.press("Create 2 groups");
    await shown.later();
    expect(shown.sent()).toEqual([`alt.approved/create-like {"shown":"${like.shown}"}`]);
    expect([shown.name(), shown.one("#unknown-left").textContent]).toEqual(["de.comp.mis", "2 groups to decide on"]);
    expect(shown.one(".unknown-done").textContent).toBe("created 0; created 1; created 2; and 897 more");
    expect(document.activeElement).toBe(shown.one(".unknown-name"));
  });

  it("asks before it decides against a hierarchy that gonn does not propose to junk", async () => {
    const marks: unknown[] = [];
    const shown = await open({ "POST /unknown/alt.approved/junk-hierarchy": (_: unknown, __: string, headers: Record<string, string>) => (marks.push(headers["Gonn-Mark"]), words("added alt.*")) });
    await shown.key("h");
    expect(shown.one("dialog").textContent).toContain("That is 2 of the 4 proposals, and every new group in alt that comes later:alt.approvedalt.example.new");
    await shown.wait(() => shown.one("dialog .is-danger").click());
    expect([shown.sent(), marks]).toEqual([["alt.approved/junk-hierarchy {}"], [like.mark]]);
    expect(shown.name()).toBe("de.comp.mis");
  });

  it("names them on the page if that is the default", async () => {
    const groups = Array.from({ length: 700 }, (_, at) => ({ name: `odd.${at}` }));
    const shown = await open({ "GET /unknown/odd.group/like": { ...oddLike, groups } }, "#/unknown?group=odd.group");
    expect(shown.one(".unknown-covered").textContent).toContain("Junking all of odd is about these 700 groups, and every new one in it that comes later:");
    expect(shown.all(".unknown-covered li")).toHaveLength(700);
    expect(shown.one(".unknown-names").getAttribute("tabindex")).toBe("0");
  });

  it("shows which proposal came between the question and the answer, and asks again", async () => {
    const shown = await open({ "POST /unknown/alt.approved/create-like": refusal("refused") });
    await shown.key("a");
    shown.answers["GET /unknown/alt.approved/like"] = { ...like, shown: "newer", groups: [...like.groups, { name: "alt.late" }] };
    await shown.press("Create 2 groups");
    await shown.later();
    expect(shown.one(".problem-text").textContent).toBe(refusal("refused").message);
    expect(texts(shown.all("[aria-label='What is different'] tbody tr"))).toEqual(["alt.late–proposed"]);
    expect([shown.name(), shown.one("#unknown-left").textContent, shown.all("dialog").length]).toEqual(["alt.approved", "4 groups to decide on", 0]);
    shown.answers["POST /unknown/alt.approved/create-like"] = words("created");
    await shown.key("a");
    expect(shown.all("dialog li")).toHaveLength(3);
    await shown.press("Create 3 groups");
    expect(shown.sent().at(-1)).toBe('alt.approved/create-like {"shown":"newer"}');
  });
});

it("asks whether a group with nothing but approved articles is moderated", async () => {
  const shown = await open();
  await shown.key("Enter");
  expect([shown.one("dialog h2").textContent, shown.sent().length]).toEqual(["Is alt.approved moderated?", 0]);
  await shown.press("Create it unmoderated");
  expect(shown.sent()).toEqual([`alt.approved/create {"shown":"${approved.shown}","moderated":false}`]);
});

describe("what somebody else does meanwhile", () => {
  it("shows a proposal that has changed again, with what is different", async () => {
    const shown = await open({ "POST /unknown/odd.group/junk": changed(odd.state) }, "#/unknown?group=odd.group");
    shown.answers["GET /unknown/odd.group"] = { ...odd, mark: "new", state: { ...odd.state, default: "create", reason: "a newgroup waits for review" } };
    await shown.key("j");
    expect(shown.one(".problem-text").textContent).toBe(refusal("changed").message);
    expect(texts(shown.all("[aria-label='What is different'] tbody tr"))).toEqual(["defaultjunk_hierarchycreate", "reasonthe site carries no group in odda newgroup waits for review"]);
    expect([shown.name(), shown.one("#unknown-why").textContent]).toEqual(["odd.group", "gonn proposes to create it, since a newgroup waits for review."]);
  });

  it("says that nothing is to decide any more, and goes on", async () => {
    const shown = await open({ "GET /unknown/de.comp.mis": settled }, "#/unknown?group=alt.example.new");
    shown.answers["GET /unknown"] = { groups: (list.groups as Listed[]).filter(({ name }) => name === "odd.group" || name === "de.comp.mis") };
    await shown.key("c");
    expect([shown.name(), shown.one(".unknown-done").textContent, shown.one("#unknown-left").textContent]).toEqual([
      "odd.group", "de.comp.mis: nothing to decide any more, the site carries the group.", "1 group to decide on"]);
  });

  it("does not know whether a decision without an answer was carried out, and looks", async () => {
    const shown = await open({ "POST /unknown/alt.example.new/create": offline() }, "#/unknown?group=alt.example.new");
    shown.answers["GET /unknown/alt.example.new"] = offline();
    await shown.key("c");
    expect(shown.one(".problem-text").textContent).toContain("nobody knows here whether this was done");
    expect(shown.all(".unknown-decisions")).toHaveLength(0);
    shown.answers["GET /unknown/alt.example.new"] = settled;
    await shown.press("Try again");
    await shown.later();
    expect([shown.name(), shown.all(".problem").length]).toEqual(["de.comp.mis", 0]);
  });
});

describe("the page", () => {
  it("says that articles are not kept, and how to change that", async () => {
    const off = await open();
    expect(off.one(".unknown-off").textContent).toContain("articles.junk is false");
    expect(off.one(".unknown-off code").textContent).toBe("gonn group junk enable");
    cleanUp();
    expect((await open({ "GET /unknown": { groups: list.groups } })).all(".unknown-off")).toHaveLength(0);
  });

  it("says that nothing waits, or why it cannot tell", async () => {
    const none = await open({ "GET /unknown": { groups: [] } });
    expect(none.name()).toBe("No group waits for your decision");
    cleanUp();
    const shown = await open({ "GET /unknown": refusal("busy") });
    expect(shown.one(".problem-text").textContent).toBe(refusal("busy").message);
    shown.answers["GET /unknown"] = list;
    await shown.press("Try again");
    expect(shown.name()).toBe("alt.approved");
  });

  it("has all proposals, and shows the one that is chosen", async () => {
    const shown = await open();
    expect(document.activeElement).not.toBe(shown.one(".unknown-name")); // Nobody has asked for it yet.
    await shown.key("l");
    expect(texts(shown.all(".unknown-all tbody tr"))).toEqual(["alt.approvedCreate3later", "alt.example.newCreate4", "de.comp.misJunk3", "odd.groupJunk its hierarchy3"]);
    await shown.type("input[type=search]", "app");
    await shown.wait(() => shown.one(".unknown-open").click());
    await shown.later();
    expect([shown.name(), shown.one("#unknown-left").textContent]).toEqual(["alt.approved", "4 groups to decide on"]);
    expect(document.activeElement).toBe(shown.one(".unknown-name"));
  });

  it("shows the group of a new address", async () => {
    const shown = await open();
    await shown.wait(() => {
      shown.address.hash = "#/unknown?group=odd.group";
      shown.app.addressChanged();
    });
    await shown.later();
    expect(shown.name()).toBe("odd.group");
    expect(shown.asked.filter((call) => call.includes("GET /unknown/odd.group"))).toHaveLength(2);
  });

  it("is where the overview leads to", async () => {
    const attention = (await import("../../../../internal/adminapi/examples/attention.json")).default;
    const overview = (await import("../../../../internal/adminapi/examples/overview.json")).default;
    const shown = await open({ "GET /attention": attention, "GET /overview": overview }, "#/");
    await shown.later(attentionEvery);
    const item = shown.all(".item").find(({ textContent }) => textContent!.includes("wait for your decision"))!;
    expect(item.querySelector("a")!.getAttribute("href")).toBe("#/unknown");
  });
});
