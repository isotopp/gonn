// @vitest-environment happy-dom
import { act } from "preact/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import plan from "../../../../internal/adminapi/examples/spam-drop.json";
import limit from "../../../../internal/adminapi/examples/spam-limit.json";
import state from "../../../../internal/adminapi/examples/spam-settings.json";
import peers from "../../../../internal/adminapi/examples/peers.json";
import { ApiError } from "../logic/api";
import { typingPause } from "../logic/patterns";
import { readOnly, refusal } from "../logic/testing";
import { cleanUp, showApp } from "../views/testing";

beforeEach(() => void vi.useFakeTimers());
afterEach(() => {
  cleanUp();
  vi.useRealTimers();
});

const settings = { mark: "1", state };
/** The settings after a change, with another mark. */
const after = (values: Record<string, string>) => ({ mark: "2", state: { ...state, values: { ...state.values, ...values } } });
const hit = { time: "2026-12-30T10:00:00Z", message_id: "<a@x>", count: 9, limit: 8, result: "accepted", peer: "both.example", account: "", sender: "Joe <joe@example.net>", subject: "Win today" };
const latest = { found: 240, hits: [hit, { ...hit, message_id: "<b@x>", sender: null, subject: null, peer: "", account: "alice" }] };
const ready = { ...plan, buffer_bytes: 0, question: "" };
const job = { id: 4, kind: "spam.drop", about: ["spam.body"], by: "kris", state: "running", can_stop: false, started: "2026-12-30T10:00:00Z", result_count: 0 };

async function look(own: Record<string, unknown> = {}) {
  const trials = Object.fromEntries(["body-limit", "body-followup-limit", "sender-limit", "host-limit", "crosspost-limit"].map((name) => [
    `GET /spam/settings/spam.${name}/limit`, (_: unknown, path: string) => ({ ...limit, value: Number(new URLSearchParams(path.split("?")[1]).get("value")) }),
  ]));
  const shown = await showApp({
    "GET /spam/settings": settings, "GET /peers": peers, "GET /spam/drop": ready, "GET /spam/checks/body/latest": latest,
    "POST /patterns/try": { valid: true, count: 0, groups: [] }, ...trials, ...own,
  }, "#/spam/checks");
  const sent: unknown[] = [];
  /** An answer that notes the mark and the body of its request. */
  const noting = (answer: unknown) => (body: unknown, _: string, headers: Record<string, string>) => {
    sent.push([headers["Gonn-Mark"], body]);
    return answer;
  };
  const form = (name: string) => `form[aria-label="${name}"]`;
  const choose = (name: string, mode: number) => shown.wait(() => (shown.all(`${form(`Mode of ${name}`)} input`)[mode] as HTMLInputElement).click());
  const submit = (name: string) => shown.wait(() => shown.one(`${form(name)} button:not([type])`).click());
  const mode = (name: string) => (shown.all(`${form(`Mode of ${name}`)} input`) as HTMLInputElement[]).findIndex(({ checked }) => checked);
  const later = async (time: number) => {
    await act(async () => void await vi.advanceTimersByTimeAsync(time));
    await shown.wait();
  };
  return { ...shown, sent, noting, form, choose, submit, mode, later };
}

const body = "body: Articles with the same text";

describe("the page of the checks", () => {
  it("has the mode and the limits of each check, with their defaults", async () => {
    const { mode, all, one, form } = await look();
    expect(["body", "sender", "host", "crosspost", "binary"].map(mode)).toEqual([1, 2, 0, 1, 1]);
    expect(one<HTMLInputElement>(`${form(body)} input`).value).toBe("8");
    expect(one(`${form(body)} .checks-default`).textContent).toBe("Fill in the default: 5");
    expect(all("[aria-current]").map((link) => link.textContent)).toEqual(["Checks and limits"]);
    // A variable gives this one, so there is no form.
    expect(all(form("sender: Articles with the same sender, subject and number of lines"))).toEqual([]);
    expect(one("[aria-labelledby=check-sender]").textContent).toContain("GONN_SPAM_SENDER_LIMIT sets this when gonn starts");
  });

  it("is closed to read-only accounts, and asks for nothing then", async () => {
    const { asked } = await look({ "GET /session": readOnly });
    expect(asked.filter((request) => /spam|peers/.test(request))).toEqual([]);
  });

  it("says what a limit would have meant after a pause, and saves it with the mark", async () => {
    const { one, form, type, submit, later, answers, sent, noting, asked } = await look();
    expect(one(`${form(body)} .trial-count`).textContent).toContain("This is the limit now.");
    asked.length = 0;
    await type(`${form(body)} input`, "1");
    await type(`${form(body)} input`, "12");
    expect(asked).toEqual([]);
    await later(typingPause);
    expect(asked).toEqual(["GET /spam/settings/spam.body-limit/limit?value=12"]);
    expect(one(`${form(body)} .trial-count`).textContent).toContain("190 are above 12");
    answers["POST /spam/settings/spam.body-limit"] = noting({ text: "updated" });
    answers["GET /spam/settings"] = after({ "spam.body-limit": "12" });
    await submit(body);
    expect(sent).toEqual([["1", { value: "12" }]]);
    expect(one(`${form(body)} [role=status]:not(.trial-count)`).textContent).toContain("Saved.");
  });

  it("goes back to a default in two steps, and refuses what is no number", async () => {
    const { one, form, type, submit, answers, sent, noting, wait } = await look();
    answers["POST /spam/settings/spam.body-limit"] = noting({ text: "updated" });
    await type(`${form(body)} input`, "many");
    await submit(body);
    expect(one(`${form(body)} .form-error`).textContent).toBe("A whole number from 1.");
    expect(sent).toEqual([]);
    await wait(() => one(`${form(body)} .checks-default`).click());
    expect(one<HTMLInputElement>(`${form(body)} input`).value).toBe("5");
    await submit(body);
    expect(sent).toEqual([["1", { value: "5" }]]);
  });

  it("shows what somebody else changed, and saves nothing", async () => {
    const { choose, submit, answers, one } = await look();
    const stale = Object.assign(refusal("changed"), { present: after({ "spam.host": "report" }) });
    answers["POST /spam/settings/spam.body"] = stale;
    await choose("body", 0);
    await submit("Mode of body");
    expect(one(".stale").textContent).toContain("host: mode");
  });

  it("sets what is left out", async () => {
    const { answers, noting, sent, wait, one, submit, form, type } = await look();
    answers["POST /spam/settings/spam.exempt-moderated"] = noting({ text: "" });
    answers["POST /spam/settings/spam.binary-groups"] = noting({ text: "" });
    await wait(() => one(`${form("Moderated groups")} input`).click());
    await submit("Moderated groups");
    await type(`${form("Groups that take binaries")} input`, "local.pictures");
    await submit("Groups that take binaries");
    expect(sent).toEqual([["1", { value: "false" }], ["1", { value: "local.pictures" }]]);
  });
});

describe("a check that goes to drop", () => {
  it("shows its latest hits and who is not told, and only then drops", async () => {
    const { choose, submit, answers, one, sent, noting, press, mode } = await look();
    answers["POST /spam/settings/spam.body"] = noting({ text: "updated" });
    await choose("body", 2);
    await submit("Mode of body");
    expect(sent).toEqual([]);
    const text = one("#confirm").textContent!;
    for (const part of ["The peers and the authors of dropped articles are not told.", "The latest 2 of its 240 hits", "Win today", "Joe <joe@example.net>", "from both.example", "9, over 8", "(The article is gone.)", "from alice, a reader", "The group spam keeps a copy"]) {
      expect(text).toContain(part);
    }
    answers["GET /spam/settings"] = after({ "spam.body": "drop" });
    await press("Set to drop");
    expect(sent).toEqual([["1", { value: "drop" }]]);
    expect(one(".outcome").textContent).toContain("body drops articles now");
    expect(mode("body")).toBe(2);
  });

  it("asks for the buffer in the words of gonn, and a no changes nothing", async () => {
    const { choose, submit, one, press, asked, mode, all } = await look({ "GET /spam/drop": plan });
    await choose("body", 2);
    await submit("Mode of body");
    expect(one("#confirm").textContent).toContain(`${plan.question}?`);
    asked.length = 0;
    await press("Cancel");
    expect(asked).toEqual([]);
    expect(all("#confirm")).toEqual([]);
    expect(mode("body")).toBe(1);
  });

  it("makes the buffer as a job, and shows the new mode at its end", async () => {
    const { choose, submit, one, press, answers, noting, sent, later, mode, all } = await look({ "GET /spam/drop": plan });
    answers["POST /spam/checks/body/drop"] = noting(job);
    answers["GET /jobs/4"] = { ...job, results: [] };
    await choose("body", 2);
    await submit("Mode of body");
    await press("Make the buffer and set to drop");
    expect(sent).toEqual([["1", {}]]);
    expect(one(".job").textContent).toContain("Running");
    answers["GET /jobs/4"] = { ...job, state: "done", ended: "2026-12-30T10:00:01Z", results: [], answer: { text: "made buffer spam of 64 MiB\nupdated spam.body\n" } };
    answers["GET /spam/settings"] = after({ "spam.body": "drop" });
    await later(3_000);
    expect(one(".job").textContent).toContain("made buffer spam of 64 MiB");
    expect(mode("body")).toBe(2);
    expect(all(".stale")).toEqual([]); // It was this page that changed it.
  });

  it("says why it cannot, and does not ask", async () => {
    const { choose, submit, one, all } = await look({ "GET /spam/drop": new ApiError(422, "refused", "too little space for a buffer of 64 MiB") });
    await choose("body", 2);
    await submit("Mode of body");
    expect(one(".problem").textContent).toContain("too little space");
    expect(all("#confirm")).toEqual([]);
  });

  it("says that a site with a group spam keeps no copies", async () => {
    const { choose, submit, one } = await look({ "GET /spam/drop": { ...ready, no_copies: true }, "GET /spam/checks/body/latest": { found: 0, hits: [] } });
    await choose("body", 2);
    await submit("Mode of body");
    expect(one("#confirm").textContent).toContain("gonn keeps no copies of dropped articles");
    expect(one("#confirm").textContent).toContain("gonn remembers no hits of this check");
  });
});

describe("the peers", () => {
  const button = "[aria-label=\"Only report the articles of both.example\"]";

  it("that send articles can be set to be only reported", async () => {
    const { all, one, wait, answers, noting, sent } = await look();
    expect(all("[aria-labelledby=spam-peers] tbody th").map((cell) => cell.textContent)).toEqual(["both.example", "in.example", "inn.example"]);
    answers["POST /peers/both.example/spam"] = noting({ text: "both.example" });
    answers["GET /peers"] = { peers: peers.peers.map((peer) => (peer.state.name === "both.example" ? { ...peer, state: { ...peer.state, spam_report_only: true } } : peer)) };
    await wait(() => one(button).click());
    expect(sent).toEqual([[peers.peers[0]!.mark, { report_only: true }]]);
    expect(one(".checks-said").textContent).toBe("The articles of both.example are only reported from now on.");
    expect(one("[aria-labelledby=spam-peers] tbody td").textContent).toBe("only reportedCheck");
  });

  it("says if the peer had changed", async () => {
    const { one, wait } = await look({ "POST /peers/both.example/spam": refusal("changed") });
    await wait(() => one(button).click());
    expect(one("[aria-labelledby=spam-peers] .problem").textContent).toContain("Nothing was changed.");
  });
});
