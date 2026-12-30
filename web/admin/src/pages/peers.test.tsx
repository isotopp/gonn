// @vitest-environment happy-dom
import { act } from "preact/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { stats } from "../../../../internal/adminapi/examples/metrics.json";
import questions from "../../../../internal/adminapi/examples/peer-questions.json";
import both from "../../../../internal/adminapi/examples/peer.json";
import list from "../../../../internal/adminapi/examples/peers.json";
import { ApiError } from "../logic/api";
import { settingNames, type OnePeer } from "../logic/peers";
import { readOnly, refusal } from "../logic/testing";
import { cleanUp, showApp } from "../views/testing";
import { lookEvery } from "./peer";

beforeEach(() => void vi.useFakeTimers());
afterEach(() => {
  cleanUp();
  vi.useRealTimers();
});

const running = { ...stats, outbound: [{ ...stats.outbound[0]!, name: "both.example", accepted: 7, refused: 1, deferred: 2 }] };
const empty = { from: 0, to: 60, step: 60, series: [] };
const path = "/peers/both.example";
const entry = (name: string) => list.peers.find(({ state }) => state.name === name)!;
/** The example with changes of its state, which then has another mark. */
const changed = (state: object, now: object | null = both.now) => ({ mark: "another", state: { ...both.state, ...state }, now });

async function look(answers: Record<string, unknown> = {}, address = `#${path}`) {
  const shown = await showApp({ "GET /peers": list, [`GET ${path}`]: both, "GET /stats": running, "GET /metrics/history": empty, ...answers }, address);
  const facts = () => new Map(shown.all(".fact").map(({ children: [name, value] }) => [name!.textContent!, value!.textContent!]));
  const later = () => act(async () => void await vi.advanceTimersByTimeAsync(lookEvery + 1_000));
  const label = (text: string) => shown.wait(() => shown.one(`[aria-label="${text}"]`).click());
  const marks: (string | undefined)[] = [];
  /** An answer that notes the mark of its request. */
  const noting = (answer: unknown) => (_: unknown, __: string, headers: Record<string, string>) => {
    marks.push(headers["Gonn-Mark"]);
    return answer;
  };
  return { ...shown, facts, later, label, marks, noting };
}

describe("the list of the peers", () => {
  it("has their feeds, what is wrong with them, and which are legacy", async () => {
    const { all, texts } = await look({}, "#/peers").then((shown) => ({ ...shown, texts: (row: HTMLElement) => [...row.children].slice(0, 4).map((cell) => cell.textContent) }));
    expect(all(".table-row").map(texts)).toEqual([
      ["both.example", "to it (paused)from it", "12", "0"],
      // Its queue cannot be read, so nobody knows whether something waits.
      ["down.example", "to it", "–", "0"],
      ["idle.example", "none", "–", "–"],
      ["in.example", "from it (paused)", "–", "–"],
      ["inn.example legacy", "to itfrom it", "0", "2"],
    ]);
  });

  it("marks a peer that is not connected", async () => {
    const down = entry("down.example");
    const { one } = await look({ "GET /peers": { peers: [{ ...down, now: { waiting: 5, connections: 0 } }] } }, "#/peers");
    expect(one(".peer-away").textContent).toBe("to it (not connected)");
  });
});

describe("the page of a peer", () => {
  it("says when a failure is over, and nothing without one", async () => {
    const now = { waiting: 0, in_transfer: 0, connections: 1 };
    const failure = { at: "2026-12-30T11:45:00Z", step: "session", error: "EOF", over: true };
    const over = await look({ "GET /peers/both.example": { ...both, now: { ...now, last_failure: failure } } });
    expect(Object.fromEntries(over.facts())["Latest failure"]).toMatch(/: broke off\. It has answered offers since\.EOF$/);
    const none = await look({ "GET /peers/both.example": { ...both, now } });
    expect(Object.keys(Object.fromEntries(none.facts()))).not.toContain("Latest failure");
  });

  it("has its state and its settings", async () => {
    const { facts, root } = await look();
    expect(Object.fromEntries(facts())).toEqual({
      "Feed to it": "pausedResume", "Feed from it": "activePause", "Spam filter": "checkedOnly report", "Queue": "12 articles waiting, 2 in transferEmpty…",
      "In the 3 days 4 hours since gonn started": "took 7, refused 1, deferred 2",
      "Latest failure": expect.stringMatching(/^.+: no answer to an offer\. It has answered no offer since\.downstream streaming replies timed out$/) as string,
      "Feed to it: address": "news.both.example:119",
      "Feed to it: TLS": "STARTTLSName in the certificate: feed.both.exampleCA file: peers/both-ca.pem",
      "Feed to it: login": "our-loginIts password is set.",
      "Feed to it: limits": "8 connections at most. An article waits 2 days at most.",
      "Feed from it: login": "both-inIts password is set.",
      "Groups that you allow": "*,!alt.binaries.*", "Groups that it requests": "comp.*,sci.*gonn sends it the groups that are in both.",
      "Logins of its staff": "<b>anna</b>zoe", "Names in Path": "news.both.exampleold.both.examplegonn does not send it articles that have been there.",
    });
    expect(root.querySelectorAll(".fact b, [style]")).toHaveLength(0);
  });

  it("says of a legacy peer what that means, and has no login for it", async () => {
    const { facts, one } = await look({ "GET /peers/inn.example": { ...entry("inn.example"), now: { waiting: 0, in_transfer: 0, connections: 1 } } }, "#/peers/inn.example");
    expect(facts().get("Kind")).toContain("without TLS and a login");
    expect(one(".fact .link").getAttribute("href")).toBe("/handbooks/operator/handbook/08-peers#what-a-legacy-peer-costs");
    expect(facts().get("Feed from it: comes from")).toBe("news.inn.example192.0.2.0/28");
    expect([...facts().keys()].filter((name) => /login|TLS/.test(name))).toEqual([]);
    expect(facts().get("Feed to it")).toBe("active, 1 connectionPause");
  });

  it("of a peer that only sends has no queue and no charts", async () => {
    const { facts, root, all } = await look({ "GET /peers/in.example": { ...entry("in.example"), now: { waiting: 0, in_transfer: 0, connections: 0 } } }, "#/peers/in.example");
    expect([facts().get("Feed to it"), facts().get("Feed from it"), facts().has("Queue")]).toEqual(["no agreement", "pausedResume", false]);
    expect(root.textContent).toContain("gonn sends nothing to this peer");
    expect(all(".periods")).toHaveLength(0);
  });

  it("has the settings also if the queue cannot be read, and shows patterns that are not in use yet", async () => {
    const { facts } = await look({ [`GET ${path}`]: changed({ subscription: { ...both.state.subscription, allowed: "comp.*" } }, null) });
    expect(facts().get("Queue")).toBe("Unknown: the queue cannot be read");
    expect(facts().get("In use until the next reload")).toBe("allowed *,!alt.binaries.*, requested comp.*,sci.*");
  });

  it("lets the spam filter only report its articles, and says so", async () => {
    const { label, noting, answers, bodies, facts, marks, one } = await look();
    answers[`POST ${path}/spam`] = noting({ text: "both.example" });
    answers[`GET ${path}`] = changed({ spam_report_only: true });
    await label("Only report the articles of both.example");
    expect(bodies).toContainEqual({ report_only: true });
    expect(marks).toEqual([both.mark]);
    expect(facts().get("Spam filter")).toBe("only reportedCheck");
    expect(one(".peer-said").textContent).toBe("The articles of both.example are only reported from now on.");
  });

  it("follows what others change", async () => {
    const { facts, answers, later } = await look();
    answers[`GET ${path}`] = changed({ outbound: { ...both.state.outbound, paused: false } }, { waiting: 0, in_transfer: 0, connections: 3 });
    await later();
    expect([facts().get("Feed to it"), facts().get("Queue")]).toEqual(["active, 3 connectionsPause", "0 articles waiting"]);
  });

  it("asks for nothing but the numbers for a read-only account, and has no button and no setting", async () => {
    const { asked, all, facts } = await look({ "GET /session": readOnly, "GET /overview": { articles: null, peers: [{ name: "both.example", inbound: null, outbound: { paused: false, waiting: 3, connections: 1 } }] } });
    expect([...new Set(asked.map((request) => request.replace(/^r |\?.*/g, "").replace(/^r /, "")))].sort()).toEqual(["GET /metrics/history", "GET /overview", "GET /session", "GET /site", "GET /stats"]);
    expect(all(".page .button:not(.period)")).toHaveLength(0);
    expect([...facts().keys()]).toEqual(["Feed to it", "Feed from it", "Waiting now", "In the 3 days 4 hours since gonn started"]);
  });

  it("has a name for each setting, for what somebody else has changed", () => {
    const names = (state: object, before = ""): string[] => Object.entries(state).flatMap(([name, value]) =>
      typeof value === "object" && value !== null && !Array.isArray(value) ? names(value, `${before}${name}.`) : [before + name]);
    const all = list.peers.flatMap(({ state }) => names(state)).filter((name) => !["name", "inbound", "outbound"].includes(name));
    expect(all.filter((name) => !(name in settingNames))).toEqual([]);
  });
});

describe("a button", () => {
  it("pauses and resumes a direction with the mark of what is shown, and says what follows", async () => {
    const shown = await look();
    const { answers, label, marks, noting, bodies, one, facts } = shown;
    answers[`POST ${path}/pause`] = noting({ text: "" });
    answers[`POST ${path}/resume`] = noting({ text: "" });
    answers[`GET ${path}`] = changed({ inbound: { ...both.state.inbound, paused: true } });
    await label("Pause the feed from it");
    expect(bodies).toContainEqual({ direction: "inbound" });
    expect(one(".peer-said").textContent).toContain("The peer is asked to come back later");
    expect(facts().get("Feed from it")).toBe("pausedResume");
    await label("Resume the feed to it");
    expect(bodies).toContainEqual({ direction: "outbound" });
    expect(one(".peer-said").textContent).toBe("The feed to it goes on.");
    expect(marks).toEqual([both.mark, "another"]);
  });

  it("shows what somebody else has changed, and changes nothing", async () => {
    const { answers, label, one, all } = await look();
    const present = changed({ outbound: { ...both.state.outbound, address: "elsewhere.example:563" } });
    answers[`POST ${path}/pause`] = new ApiError(409, "changed", "", 0, present);
    answers[`GET ${path}`] = present;
    await label("Pause the feed from it");
    expect(one(".stale .table-row").textContent).toBe("Feed to it: addressnews.both.example:119elsewhere.example:563");
    expect(all(".peer-said")).toHaveLength(0);
    // The next one has the new mark, and the notice goes.
    answers[`POST ${path}/pause`] = { text: "" };
    await label("Pause the feed from it");
    expect(all(".stale")).toHaveLength(0);
  });

  it("says why gonn refuses", async () => {
    const { answers, label, one } = await look();
    answers[`POST ${path}/pause`] = refusal("busy");
    await label("Pause the feed from it");
    expect(one(".page [role=alert]").textContent).toContain("The server is busy");
  });
});

describe("emptying and removing", () => {
  const button = "dialog .is-danger";
  const present: Pick<OnePeer, "now"> = { now: { waiting: 12, in_transfer: 2, connections: 1 } };

  it("ask in the words of the commands, want the name, and count again", async () => {
    const { press, one, type, answers, later } = await look();
    for (const [open, question] of [["Empty…", questions.purge], ["Remove the peer…", questions.remove]] as const) {
      answers[`GET ${path}`] = { ...both, ...present };
      await press(open);
      expect(one(".confirm-text").textContent).toContain(`${question}.`);
      expect(one<HTMLButtonElement>(button).disabled).toBe(true);
      await type("dialog input", "both.exampl");
      expect(one<HTMLButtonElement>(button).disabled).toBe(true);
      await type("dialog input", "both.example");
      expect(one<HTMLButtonElement>(button).disabled).toBe(false);
      answers[`GET ${path}`] = { ...both, now: { waiting: 1, in_transfer: 0, connections: 0 } };
      await later();
      expect(one(".confirm-text").textContent).toMatch(open.startsWith("Empty") ? /^Discard the 1 article waiting/ : /discard its 1 waiting article and 0 in transfer/);
      await press("Cancel");
    }
  });

  it("say what else is lost", async () => {
    const { press, one } = await look();
    await press("Remove the peer…");
    expect(one(".confirm-text").textContent).toContain("Its sessions and transfers end at once, and the logins of its feed and of its staff (2) no longer work.");
  });

  it("empties the queue, and says how many articles went", async () => {
    const { press, type, answers, one, all, noting, marks } = await look();
    answers[`DELETE ${path}/queue`] = noting({ text: "Purged 12 waiting deliveries\n" });
    await press("Empty…");
    // What is shown changes meanwhile. The dialog was about what was there before.
    answers[`GET ${path}`] = changed({ legacy: true }, { waiting: 0, in_transfer: 0, connections: 0 });
    await type("dialog input", "both.example");
    await press("Discard the articles");
    expect(marks).toEqual([both.mark]);
    expect(one(".peer-said").textContent).toBe("Purged 12 waiting deliveries");
    expect(all("dialog, .fact .is-danger")).toHaveLength(0);
  });

  it("removes the peer, and leaves a page that says so", async () => {
    const { press, type, answers, one, all, asked, later } = await look();
    answers[`DELETE ${path}`] = { text: "removed peer both.example: its directory is now /srv/<b>x</b>\n" };
    await press("Remove the peer…");
    await type("dialog input", "both.example");
    delete answers[`GET ${path}`];
    await press("Remove the peer");
    expect(asked).toContain(`DELETE ${path}`);
    expect(one(".peer-gone").textContent).toContain("This peer was removedremoved peer both.example: its directory is now /srv/<b>x</b>");
    await later();
    expect(document.activeElement).toBe(one(".peer-gone"));
    expect(all(".peer-links .link").map((link) => link.getAttribute("href"))).toEqual(["#/peers", "#/journal?about=both.example"]);
    expect(all("dialog, .fact, .error, .peer-gone b")).toHaveLength(0);
  });

  it("keeps the reason if the peer is gone, but not all went well", async () => {
    const { press, type, answers, one } = await look();
    answers[`DELETE ${path}`] = new ApiError(422, "refused", "removed peer, but deleting its outbound queue failed");
    await press("Remove the peer…");
    await type("dialog input", "both.example");
    delete answers[`GET ${path}`];
    await press("Remove the peer");
    expect(one("[role=alert]").textContent).toContain("deleting its outbound queue failed");
    expect(one(".peer-gone").textContent).toContain("This peer was removed");
  });

  it("closes the dialog if the peer has changed, and shows what is different", async () => {
    const { press, type, answers, one, all } = await look();
    const now = changed({ management_users: ["zoe"] });
    answers[`DELETE ${path}`] = new ApiError(409, "changed", "", 0, now);
    await press("Remove the peer…");
    answers[`GET ${path}`] = now;
    await type("dialog input", "both.example");
    await press("Remove the peer");
    expect(all("dialog")).toHaveLength(0);
    expect(one(".stale .table-row").textContent).toBe("Logins of its staff<b>anna</b>, zoezoe");
  });
});

describe("a peer that is not there", () => {
  it("leaves a clear page if somebody else removes it while it is shown, also under a dialog", async () => {
    const { press, answers, later, one, all } = await look();
    await press("Remove the peer…");
    delete answers[`GET ${path}`];
    await later();
    expect(one(".peer-gone").textContent).toContain("Somebody removed it after this page showed it.");
    expect(all("dialog, .fact, .error")).toHaveLength(0);
  });

  it("is said not to be there", async () => {
    const { root, all } = await look({}, "#/peers/gone.example");
    expect(root.textContent).toContain("gonn has no peer with this name.");
    expect(all(".peer-gone, .fact, .error")).toHaveLength(0);
  });
});
