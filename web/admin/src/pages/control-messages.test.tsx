// @vitest-environment happy-dom
import { afterEach, describe, expect, it } from "vitest";
import checkgroups from "../../../../internal/adminapi/examples/control-checkgroups.json";
import one from "../../../../internal/adminapi/examples/control-message.json";
import list from "../../../../internal/adminapi/examples/control-messages.json";
import type { ControlMessages, Waiting } from "../logic/control";
import { removalText } from "../logic/groups";
import { readOnly, refusal } from "../logic/testing";
import { cleanUp, showApp, type Shown } from "../views/testing";

afterEach(cleanUp);

const { messages } = list as ControlMessages;
const at = (id: string) => `/control-messages/${encodeURIComponent(id)}`;
const done = (body: { messages: { message_id: string }[] }) => ({ results: body.messages.map(({ message_id }) => ({ message_id, result: "done" })) });
const pick = ({ all, wait }: Shown, name: string) => wait(() => all("input[type=checkbox]").find((box) => box.getAttribute("aria-label") === `Select ${name}`)!.click());
const later = () => new Promise((resolve) => setTimeout(resolve, 20));

describe("the list", () => {
  const open = (answers = {}) => showApp({ "GET /control-messages": list, ...answers }, "#/control-messages");

  it("says how many hierarchies a long scope has", async () => {
    const waiting = messages[2]!;
    const cut = { ...waiting, state: { ...waiting.state, scope: "at de fr", scope_count: 1000, new_hierarchies: ["at", "fr"], new_hierarchies_count: 999 } };
    const page = await open({ "GET /control-messages": { ...list, messages: [cut] } });
    expect(page.one(".table-row").textContent).toContain("checkgroups at de fr and 997 more #2026121401New to this site: at fr and 997 more");
  });

  it("has the facts of each message, and one badge of a genuine one", async () => {
    const page = await open();
    expect(page.all(".table-row")).toHaveLength(7);
    expect(page.all(".proof.is-genuine").map((badge) => badge.textContent)).toEqual(["✓ Genuine"]);
    expect(page.all(".table-row")[3]!.textContent).toMatch(/newgroup comp\.lang\.zig\? Unknown keyno key C25D3AD3B88DA9C1Adds comp\.lang\.zig“The Zig programming language\.”Group Admin <admin@example\.org>/);
    expect(page.all(".table-row")[2]!.textContent).toContain("checkgroups de #2026121401New to this site: de");
    expect(page.one("section[aria-labelledby=applied]").textContent).toMatch(/compno serial, signed .*2026.*!de\.alt de#2026120101$/);
    await page.type(".table-filter-field", "new to this site");
    expect(page.all(".table-row")).toHaveLength(1);
    await page.type(".table-filter-field", "");
    expect(page.root.textContent).toContain("The first 7 of 14 are here. Those that are not are newgroup and checkgroups messages for groups that you do not carry.");
    expect(page.all(".pick-name")[3]!.getAttribute("href")).toBe("#/control-messages/%3Cunknown%2Fkey%3F%40example.org%3E");
  });

  it("decides on what is selected and not hidden, and says what became of each", async () => {
    let waits: ControlMessages = list as ControlMessages;
    const page = await open({
      "GET /control-messages": () => waits,
      "POST /control-messages/approve": (body: { messages: { message_id: string }[] }) => {
        waits = { count: 6, applied_checkgroups: [], messages: messages.filter(({ state }) => state.scope !== "comp.lang.zig") };
        return { results: body.messages.map(({ message_id }, index) => (index === 0 ? { message_id, result: "refused", text: "groups.yaml has changes" } : { message_id, result: "done" })) };
      },
    });
    // Also if they come before the page is drawn again.
    await Promise.all(["rmgroup alt.old", "newgroup comp.lang.zig", "checkgroups de #2026121401", "newgroup alt.flood"].map((name) => pick(page, name)));
    await page.type(".table-filter-field", "example.org");
    expect(page.one(".decide").textContent).toContain("4 selected");
    await page.type(".table-filter-field", "flood");
    expect(page.one(".decide").textContent).toContain("1 selected");
    await page.type(".table-filter-field", "");
    await page.press("Approve…");
    const question = page.one("#confirm").textContent;
    expect(question).toContain("Approve 3 messages?");
    expect(question).toContain("None of them is proven to be genuine.");
    expect(question).toContain("1 selected message is left out");
    expect(question).toContain("Removes alt.old");
    await page.press("Approve");
    expect(page.one(".outcome").textContent).toBe("2 messages approved, 1 notrmgroup alt.old: groups.yaml has changes");
    expect(page.all(".table-row")).toHaveLength(6);
    // What failed stays selected.
    expect(page.one(".decide").textContent).toContain("1 selected");
    await page.wait(later);
    expect(document.activeElement).toBe(page.one(".outcome"));
  });

  it("selects all that the filter shows, and ignores them", async () => {
    const page = await open({ "POST /control-messages/ignore": done });
    await page.type(".table-filter-field", "alt.");
    await page.press("Select all 3");
    await page.press("Ignore…");
    await page.press("Ignore");
    expect(page.bodies.find((body) => body)).toEqual({ messages: [1, 4, 5].map((index) => ({ message_id: messages[index]!.state.message_id, mark: messages[index]!.mark })) });
    expect(page.one(".outcome").textContent).toBe("3 messages ignored");
  });

  it("is not for a read-only account, and says that nothing waits", async () => {
    const none = await open({ "GET /control-messages": { count: 0, messages: [], applied_checkgroups: [] } });
    expect(none.all("section[aria-labelledby=applied]")).toEqual([]);
    expect(none.one(".content, .page").textContent).toContain("No control message waits for a decision.");
    cleanUp();
    const page = await open({ "GET /session": readOnly });
    expect(page.root.textContent).toContain("This page is for accounts with full access");
    expect(page.asked).not.toContain("GET /control-messages");
  });
});

describe("one message", () => {
  const open = (details: Waiting & object, answers = {}) => {
    const id = details.state.message_id;
    return showApp({ "GET /control-messages": list, [`GET ${at(id)}`]: details, ...answers }, `#${at(id)}`);
  };

  it("shows the proof, the effect, the text and the way to the next", async () => {
    const page = await open(one as Waiting);
    expect(page.one(".proof-box").classList.contains("is-unproven")).toBe(true);
    expect(page.one(".proof-box").textContent).toContain("Anybody could have written it.");
    expect(page.one(".proof-box").textContent).toContain("Reason: no key C25D3AD3B88DA9C1");
    expect(page.root.textContent).toContain("Adds comp.lang.zig.");
    expect(page.one(".message-text").textContent).toContain("For your newsgroups file:\n");
    expect(page.one(".ways").textContent).toBe("All messages4 of 7PreviousNext");
  });

  it("approves it by the state that it shows, and says so", async () => {
    const page = await open(one as Waiting, { "POST /control-messages/approve": done });
    await page.press("Approve without proof");
    expect(page.bodies.at(-1)).toEqual({ messages: [{ message_id: one.state.message_id, mark: one.mark }] });
    expect(page.one(".outcome").textContent).toBe("ApprovedYou carry comp.lang.zig now.");
    expect(page.all("button").map((button) => button.textContent)).not.toContain("Ignore");
    expect(page.one(".ways").textContent).toContain("Next");
    // The next message begins without the result of this one.
    await page.wait(() => {
      page.address.hash = `#${at("<gone@example.org>")}`;
      page.app.addressChanged();
    });
    expect(page.root.textContent).not.toContain("You carry comp.lang.zig now.");
    expect(page.root.textContent).toContain("This message no longer waits");
  });

  it("asks before it removes a group", async () => {
    const remove = { ...one, ...messages[1]!, article: null, article_error: "gonn does not have the article" };
    const page = await open(remove as Waiting, { "POST /control-messages/approve": done });
    await page.press("Approve…");
    expect(page.bodies.filter(Boolean)).toEqual([]);
    expect(page.one("#confirm").textContent).toContain(`This message is not proven to be genuine.\n\n${removalText}`);
    await page.press("Remove the group");
    expect(page.one(".outcome").textContent).toContain("You no longer carry alt.old.");
    expect(page.root.textContent).toContain("There is no text to show: gonn does not have the article.");
  });

  it("shows the new state if something changed, and decides by that", async () => {
    const present = { mark: "new", state: { ...one.state, effect: { kind: "none", before: one.state.effect.after, after: one.state.effect.after } } };
    let first = true;
    const page = await open(one as Waiting, {
      "POST /control-messages/approve": (body: Parameters<typeof done>[0]) => {
        const changed = { results: [{ message_id: one.state.message_id, result: "changed", text: "…", present }] };
        return first ? ((first = false), changed) : done(body);
      },
    });
    await page.press("Approve without proof");
    expect(page.one(".outcome").textContent).toContain("Nothing was doneSomething else changed first");
    expect(page.root.textContent).toContain("Changes nothing.");
    await page.press("Approve without proof");
    expect(page.bodies.at(-1)).toEqual({ messages: [{ message_id: one.state.message_id, mark: "new" }] });
    expect(page.one(".outcome").textContent).toContain("Approved");
  });

  it("has nothing to decide on any more if somebody else was first", async () => {
    const page = await open(one as Waiting, {
      "POST /control-messages/ignore": { results: [{ message_id: one.state.message_id, result: "changed", text: "…", present: { mark: "none", state: null } }] },
    });
    await page.press("Ignore");
    expect(page.one(".outcome").textContent).toContain("This message no longer waits");
    expect(page.all(".decide")).toHaveLength(0);
  });

  it("leads to the choice for a checkgroups, and names the command", async () => {
    const page = await open(checkgroups as Waiting, { "POST /control-messages/ignore": done });
    expect(page.one("a.way").getAttribute("href")).toBe("#/control-messages/%3Ccg%40example.org%3E/checkgroups");
    expect(page.one(".command").textContent).toBe("gonn group control checkgroups '<cg@example.org>' > checkgroups.sh");
    expect(page.all("button").map((button) => button.textContent).filter((text) => text?.startsWith("Approve"))).toEqual([]);
    expect(page.root.textContent).toContain("You carry no group in de yet");
    await page.press("Ignore");
    expect(page.all("a.way, .command")).toEqual([]);
  });

  it("shows what a stranger wrote as text, with nothing hidden", async () => {
    const bad = '\u202e<img src=x onerror=boom()><script>boom()</script>\u0007';
    const group = { name: "alt.x", moderated: false, description: bad };
    const hostile = {
      mark: "m", article: { headers: [{ name: "From", value: bad }], text: bad, cut: true },
      state: { message_id: "<x@example.org>", command: "newgroup", scope: "alt.x", moderated: false, description: bad, sender: bad, signature: { state: bad, reason: bad }, effect: { kind: "add", after: group } },
    };
    const page = await open(hostile);
    expect(page.root.querySelectorAll("img, script")).toHaveLength(0);
    expect(page.root.textContent).not.toMatch(/[\u202e\u0007]/);
    // The badge, the reason, the sender, the description, the text and the header.
    expect(page.root.textContent!.split("[U+202E]<img").length - 1).toBe(6);
    expect(page.one(".proof-box").classList.contains("is-genuine")).toBe(false);
    cleanUp();
    const all = await showApp({ "GET /control-messages": { count: 1, messages: [hostile], applied_checkgroups: [{ scope: bad, serial: bad }] } }, "#/control-messages");
    expect(all.root.querySelectorAll("img, script")).toHaveLength(0);
    expect(all.root.textContent).not.toMatch(/[\u202e\u0007]/);
  });

  it("says why it cannot be loaded", async () => {
    const page = await showApp({ "GET /control-messages": list, [`GET ${at("<a@b>")}`]: refusal("unavailable") }, `#${at("<a@b>")}`);
    expect(page.root.textContent).not.toContain("no longer waits");
    expect(page.all(".notice, .problem, [role=alert]").length).toBeGreaterThan(0);
  });
});
