// @vitest-environment happy-dom
import { act } from "preact/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import plan from "../../../../internal/adminapi/examples/spam-drop.json";
import limit from "../../../../internal/adminapi/examples/spam-limit.json";
import example from "../../../../internal/adminapi/examples/spam-settings.json";
import hits from "../../../../internal/adminapi/examples/spam-hits.json";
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

const { without_copies, ...state } = example;
const settings = { mark: "1", state, without_copies: null };
/** The settings after a change, with another mark. */
const after = (values: Record<string, string>) => ({ mark: "2", without_copies: null, state: { ...state, values: { ...state.values, ...values } } });
const ready = { ...plan, buffer_bytes: 0, question: "" };

async function look(own: Record<string, unknown> = {}) {
  const trials = Object.fromEntries(["body-limit", "body-followup-limit", "sender-limit", "host-limit", "crosspost-limit"].map((name) => [
    `GET /spam/settings/spam.${name}/limit`, (_: unknown, path: string) => ({ ...limit, value: Number(new URLSearchParams(path.split("?")[1]).get("value")) }),
  ]));
  const shown = await showApp({
    "GET /spam/settings": settings, "GET /peers": peers, "GET /spam/drop": ready, "GET /spam/hits": hits,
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
    const { choose, submit, answers, one, all, asked, sent, noting, press, mode } = await look();
    answers["POST /spam/checks/body/drop"] = noting({ text: "updated spam.body\n" });
    await choose("body", 2);
    await submit("Mode of body");
    expect(sent).toEqual([]);
    const text = one("#confirm").textContent!;
    for (const part of ["The peers and the authors of dropped articles are not told.", "The latest of its 120 hits in the list, with a flood as one.", "Win today", "Joe <joe9@example.net>", "from upstream.example", "9, limit 5", "3 hits since", "The article is not here any more",
      "from alice, a reader", "The group spam keeps a copy", '"[U+202E]gro.elpmaxe@nimda<script>"']) {
      expect(text).toContain(part);
    }
    expect(asked).toContain("GET /spam/hits?check=body");
    expect(all("#confirm script, #confirm img")).toEqual([]);
    answers["GET /spam/settings"] = after({ "spam.body": "drop" });
    await press("Set to drop");
    expect(sent).toEqual([["1", { buffer_bytes: 0 }]]);
    expect(one(".outcome").textContent).toContain("body drops articles now");
    expect(mode("body")).toBe(2);
  });

  it("asks for the buffer in the words of gonn, and a no changes nothing", async () => {
    const { choose, submit, one, press, asked, mode, all } = await look({ "GET /spam/drop": plan });
    await choose("body", 2);
    await submit("Mode of body");
    expect(one("#confirm").textContent).toContain(`${plan.question}?`);
    expect(one<HTMLElement>("#confirm .checks-hits").tabIndex).toBe(0); // It scrolls, so the keyboard has to reach it.
    asked.length = 0;
    await press("Cancel");
    expect(asked).toEqual([]);
    expect(all("#confirm")).toEqual([]);
    expect(mode("body")).toBe(1);
  });

  it("sends the yes to the buffer with its size, and shows what gonn made", async () => {
    const { choose, submit, one, press, answers, noting, sent, mode, all } = await look({ "GET /spam/drop": plan });
    answers["POST /spam/checks/body/drop"] = noting({ text: "made buffer spam of 64 MiB\nupdated spam.body\n" });
    await choose("body", 2);
    await submit("Mode of body");
    answers["GET /spam/settings"] = after({ "spam.body": "drop" });
    await press("Make the buffer and set to drop");
    expect(sent).toEqual([["1", { buffer_bytes: plan.buffer_bytes }]]);
    expect(one(".outcome").textContent).toContain("made buffer spam of 64 MiB");
    expect(mode("body")).toBe(2);
    expect(all(".stale")).toEqual([]); // It was this page that changed it.
  });

  it("that fails stays with the reason, and then does not look as if it drops", async () => {
    const { choose, submit, one, press, mode } = await look({ "GET /spam/drop": plan, "POST /spam/checks/body/drop": new ApiError(422, "refused", "too little space for a buffer of 64 MiB") });
    await choose("body", 2);
    await submit("Mode of body");
    await press("Make the buffer and set to drop");
    expect(one("#confirm .problem").textContent).toContain("too little space");
    await press("Cancel");
    expect(mode("body")).toBe(1);
  });

  it("says why it cannot, and does not ask", async () => {
    const { choose, submit, one, all } = await look({ "GET /spam/drop": new ApiError(422, "refused", "too little space for a buffer of 64 MiB") });
    await choose("body", 2);
    await submit("Mode of body");
    expect(one(".problem").textContent).toContain("too little space");
    expect(all("#confirm")).toEqual([]);
  });

  it("says that a site with a group spam keeps no copies", async () => {
    const { choose, submit, one } = await look({ "GET /spam/drop": { ...ready, no_copies: true }, "GET /spam/hits": { ...hits, rows: [], found: 0, total: 0 } });
    await choose("body", 2);
    await submit("Mode of body");
    expect(one("#confirm").textContent).toContain("gonn keeps no copies of dropped articles");
    expect(one("#confirm").textContent).toContain("gonn remembers no hits of this check");
  });
});

describe("a check that drops without a place for the copies", () => {
  const missing = { ...settings, without_copies };

  it("is named, and the page makes the buffer after the question", async () => {
    const { one, all, press, answers, noting, sent, asked } = await look({ "GET /spam/settings": missing, "GET /spam/drop": plan });
    expect(one("[aria-labelledby=without-copies]").textContent).toContain(`The check sender drops articles, but gonn has no place for the copies: ${without_copies.reason}.`);
    answers["POST /spam/buffer"] = noting({ text: "made buffer spam of 64 MiB\nupdated spam.sender\n" });
    await press("Make the buffer…");
    expect(one("#confirm").textContent).toContain(`${plan.question}?`);
    asked.length = 0;
    await press("Cancel");
    expect(asked).toEqual([]);
    await press("Make the buffer…");
    answers["GET /spam/settings"] = after({});
    await press("Make the buffer");
    expect(sent).toEqual([["1", { buffer_bytes: plan.buffer_bytes }]]);
    expect(one(".outcome").textContent).toContain("made buffer spam of 64 MiB");
    expect(all("[aria-labelledby=without-copies]")).toEqual([]);
  });

  it("or a rule, and says why there can be no buffer", async () => {
    const { one, all, press } = await look({ "GET /spam/settings": { ...missing, without_copies: { ...without_copies, check: "", rule: "casino" } }, "GET /spam/drop": new ApiError(422, "refused", "too little space for a buffer of 64 MiB") });
    expect(one("[aria-labelledby=without-copies]").textContent).toContain("The rule casino drops articles");
    await press("Make the buffer…");
    expect(one("[aria-labelledby=without-copies] .problem").textContent).toContain("too little space");
    expect(all("#confirm")).toEqual([]);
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
