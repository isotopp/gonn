// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import checks from "../../../../internal/adminapi/examples/spam-rule-checks.json";
import drop from "../../../../internal/adminapi/examples/spam-drop.json";
import rule from "../../../../internal/adminapi/examples/spam-rule.json";
import list from "../../../../internal/adminapi/examples/spam-rules.json";
import { ApiError } from "../logic/api";
import type { RuleQuestion } from "../logic/spam-rules";
import { readOnly, refusal } from "../logic/testing";
import { typingPause } from "../logic/trial";
import { cleanUp, showApp } from "../views/testing";

beforeEach(() => void vi.useFakeTimers({ now: Date.parse("2026-12-30T12:00:00Z") }));
afterEach(() => {
  cleanUp();
  vi.useRealTimers();
});

type Shown = Awaited<ReturnType<typeof showApp>>;
const later = (shown: Shown, time = 0) => shown.wait(() => vi.advanceTimersByTimeAsync(time));
const submit = (shown: Shown) => shown.wait(() => shown.one("form").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true })));
const field = (shown: Shown, label: string) => `#${CSS.escape(shown.all("label").find((each) => each.textContent === label)!.getAttribute("for")!)}`;
const pick = (shown: Shown, label: string) => shown.wait(() => shown.all("label").find((each) => each.textContent!.trim().startsWith(label))!.querySelector("input")!.click());
const sent = ({ asked, bodies }: Shown, call: string) => bodies[asked.lastIndexOf(call)];

const good = { valid: true, problems: [], notes: [], article: null };
const patterns = { valid: true, count: 0, groups: [] };
const calls = {
  "GET /spam/rules": list, "GET /spam/rules/casino": rule, "POST /spam/rules/check": good, "POST /patterns/try": patterns,
  "GET /spam/drop": { buffer_bytes: 0 }, "PUT /spam/rules/casino": { text: "changed rule casino: drop\n" }, "PUT /spam/rules/new": { text: "added rule new: report\n" },
};

describe("the list of rules", () => {
  it("has all rules in the order of the file, with what each found", async () => {
    const { all, one, root } = await showApp(calls, "#/spam/rules");
    expect(all("tbody tr").map((row) => [...row.children].slice(1).map((cell) => cell.textContent))).toEqual([
      ["accept", String.raw`from: faq@example\.orgonly in local.*`, "–", "0", "never"],
      ["report", String.raw`url: casino\.example`, "2027-03-31", "1,204", expect.any(String)],
      ["drop", String.raw`body: \d{30}`, "2026-01-31, over", "3", expect.any(String)],
    ]);
    expect(all("tbody th .fact-hint").map((each) => each.textContent)).toContain("<img src=x onerror=boom()>[U+202E]gnp");
    expect(root.querySelector("img")).toBeNull();
    expect(one("tbody a").getAttribute("href")).toBe("#/spam/rules/faq");
    expect(all(".pages-link[aria-current]").map((each) => each.textContent)).toEqual(["Spam rules"]);
    expect(root.textContent).toContain("beats everything else in the filter");
    expect(root.textContent).toContain("7 articles were not tried against all rules");
  });

  it("shows only rules without a hit, or past their last day", async () => {
    const shown = await showApp(calls, "#/spam/rules?show=never");
    const names = () => shown.all("tbody tr th a").map((each) => each.textContent);
    expect(names()).toEqual(["faq"]);
    await shown.wait(() => {
      const select = shown.one<HTMLSelectElement>("select");
      select.value = "over";
      select.dispatchEvent(new Event("change", { bubbles: true }));
    });
    expect(names()).toEqual(["check"]);
    expect(shown.address.hash).toBe("#/spam/rules?show=over");
  });

  it("is in the menu and linked from the filter for full access only", async () => {
    const { all } = await showApp(calls, "#/");
    expect(all("nav a").map((each) => each.textContent)).toContain("Spam rules");
    cleanUp();
    const other = await showApp({ ...calls, "GET /session": readOnly }, "#/spam/rules");
    expect(other.all("nav a").map((each) => each.textContent)).not.toContain("Spam rules");
    expect(other.asked).not.toContain("GET /spam/rules");
  });
});

describe("the hits of a rule", () => {
  const link = (shown: Shown) => shown.all(".fact-value a").filter((each) => each.getAttribute("href")!.startsWith("#/spam/hits"));

  it("lead to the list, but not for one that accepts, which has none there", async () => {
    expect(link(await showApp(calls, "#/spam/rules/casino"))).toHaveLength(1);
    cleanUp();
    const shown = await showApp({ ...calls, "GET /spam/rules/casino": { ...rule, state: { ...rule.state, action: "accept" } } }, "#/spam/rules/casino");
    expect(link(shown)).toEqual([]);
    expect(shown.root.textContent).toContain("gonn does not list what a rule accepts.");
  });
});

describe("a pattern while somebody types", () => {
  it("shows the error, marks its place, and leads there", async () => {
    const shown = await showApp({ ...calls, "POST /spam/rules/check": ({ pattern }: RuleQuestion) => (pattern === "" ? good : checks.wrong) }, "#/spam/new-rule");
    await shown.type(field(shown, "Pattern"), "🎰 casino(");
    expect(shown.asked.filter((each) => each === "POST /spam/rules/check")).toHaveLength(1); // Not with each key.
    await later(shown, typingPause);
    expect(shown.one(".trial .error").textContent).toContain("missing closing )");
    expect(shown.one(".rule-mark").textContent).toBe("(");
    const input = shown.one<HTMLInputElement>(field(shown, "Pattern"));
    expect(input.getAttribute("aria-invalid")).toBe("true");
    await shown.press("Go to the place");
    expect(document.activeElement).toBe(input);
    expect([input.selectionStart, input.selectionEnd]).toEqual([9, 10]);
  });

  it("drops an answer to what was typed before", async () => {
    const waiting: ((answer: unknown) => void)[] = [];
    const shown = await showApp({ ...calls, "POST /spam/rules/check": ({ pattern }: RuleQuestion) => (pattern === "" ? good : new Promise((done) => waiting.push(done))) }, "#/spam/new-rule");
    await shown.type(field(shown, "Pattern"), "🎰 casino(");
    await later(shown, typingPause);
    await shown.type(field(shown, "Pattern"), "🎰 casino");
    await later(shown, typingPause);
    await shown.wait(() => waiting[1]!(good));
    await shown.wait(() => waiting[0]!(checks.wrong));
    expect(shown.all(".rule-mark")).toHaveLength(0);
    expect(shown.root.textContent).not.toContain("missing closing");
  });

  it("says what may not be meant", async () => {
    const { root } = await showApp({ ...calls, "POST /spam/rules/check": checks.notes }, "#/spam/new-rule?pattern=%5Cd%7B30%7D");
    expect(root.textContent).toContain("gonn tries it on every article");
  });
});

describe("the try on one article", () => {
  it("marks the part that fits, and shows the rest as text", async () => {
    const shown = await showApp({ ...calls, "POST /spam/rules/check": ({ article }: RuleQuestion) => (article ? checks.fits : good) }, "#/spam/new-rule?pattern=casino&field=body");
    await pick(shown, "A text");
    await shown.type("textarea", "From: a\n\nCASINO");
    await later(shown, typingPause);
    expect(sent(shown, "POST /spam/rules/check")).toMatchObject({ pattern: "casino", field: "body", article: "From: a\n\nCASINO" });
    expect(shown.one(".rule-found").textContent).toBe("🎰 <b>Our</b> [U+202E]CASINO[U+202C]\nand more\n");
    expect(shown.one(".rule-found mark").textContent).toBe("CASINO");
    expect(shown.root.querySelector(".rule-found b")).toBeNull();
  });

  it("takes a Message-ID, and does not send a text that is too large", async () => {
    const shown = await showApp({ ...calls, "POST /spam/rules/check": ({ message_id }: RuleQuestion) => (message_id ? { ...good, article: { ...checks["no-text"].article, problem: "the article <a@b> is not here" } } : good) }, "#/spam/new-rule?pattern=casino");
    await shown.type(field(shown, "Message-ID"), " <a@b> ");
    await later(shown, typingPause);
    expect(sent(shown, "POST /spam/rules/check")).toMatchObject({ message_id: "<a@b>" });
    expect(shown.root.textContent).toContain("the article <a@b> is not here");
    await pick(shown, "A text");
    await shown.type("textarea", "x".repeat(256 * 1024 + 1));
    await later(shown, typingPause);
    expect(sent(shown, "POST /spam/rules/check")).not.toHaveProperty("article");
    expect(shown.root.textContent).toContain("larger than 256 KiB");
  });
});

describe("saving a rule", () => {
  it("adds one as report without a question, from the values of a link", async () => {
    const shown = await showApp(calls, "#/spam/new-rule?field=url&pattern=casino%5C.example&comment=seen&groups=local.*");
    await shown.type(field(shown, "Name"), "new");
    await submit(shown);
    await later(shown);
    expect(sent(shown, "PUT /spam/rules/new")).toEqual({ field: "url", pattern: "casino\\.example", action: "report", groups: "local.*", comment: "seen", until: "", buffer_bytes: 0 });
    expect(shown.asked).not.toContain("GET /spam/drop");
    expect(shown.one(".outcome").textContent).toContain("added rule new: report");
    expect(document.activeElement).toBe(shown.one(".outcome"));
    await shown.press("Add another rule");
    expect(shown.one<HTMLInputElement>(field(shown, "Pattern")).value).toBe("");
  });

  it("asks before a drop that was not tried, with the question for the buffer", async () => {
    const shown = await showApp({ ...calls, "GET /spam/drop": drop }, "#/spam/rules/casino");
    await pick(shown, "Drop");
    await submit(shown);
    const dialog = shown.one("dialog").textContent;
    expect(dialog).toContain("was not tried on the stored articles in this form");
    expect(dialog).toContain(`${drop.question}?`);
    expect(dialog).toContain("The peers and the authors of dropped articles are not told.");
    expect(shown.asked).not.toContain("PUT /spam/rules/casino");
    await shown.wait(() => shown.one("dialog .is-danger").click());
    expect(sent(shown, "PUT /spam/rules/casino")).toMatchObject({ action: "drop", buffer_bytes: drop.buffer_bytes, comment: "since December" });
    expect(shown.one(".outcome").textContent).toContain("changed rule casino: drop");
  });

  it("says before a drop that a site with a group spam keeps no copies", async () => {
    const shown = await showApp({ ...calls, "GET /spam/drop": { buffer_bytes: 0, question: "", no_copies: true } }, "#/spam/rules/casino");
    await pick(shown, "Drop");
    await submit(shown);
    expect(shown.one("dialog").textContent).toContain("gonn keeps no copies of dropped articles");
  });

  it("asks before an accept without a word of drops", async () => {
    const shown = await showApp(calls, "#/spam/rules/casino");
    await pick(shown, "Accept");
    await submit(shown);
    expect(shown.one("dialog").textContent).toContain("past all checks");
    expect(shown.one("dialog").textContent).not.toMatch(/not told|copies/);
  });

  it("does not ask for a rule that drops already, unless it finds others now", async () => {
    const dropping = { ...rule, state: { ...rule.state, action: "drop" } };
    const shown = await showApp({ ...calls, "GET /spam/rules/casino": dropping }, "#/spam/rules/casino");
    await shown.type(field(shown, "Comment"), "other");
    await submit(shown);
    expect(shown.all("dialog")).toHaveLength(0);
    expect(shown.asked).toContain("PUT /spam/rules/casino");
    await shown.type(field(shown, "Pattern"), "other");
    await submit(shown);
    expect(shown.all("dialog")).toHaveLength(1);
  });

  it("sends nothing that is wrong or not new", async () => {
    const shown = await showApp({ ...calls, "POST /spam/rules/check": ({ pattern }: RuleQuestion) => (pattern === "" ? { ...good, valid: false, problems: [{ part: "pattern", text: "the pattern is empty", place: null }] } : good) }, "#/spam/rules/casino");
    await submit(shown);
    expect(shown.root.textContent).toContain("gonn has this already.");
    await shown.type(field(shown, "Pattern"), "");
    await later(shown, typingPause);
    expect(shown.root.textContent).not.toContain("the pattern is empty");
    await submit(shown);
    expect(shown.root.textContent).toContain("the pattern is empty");
    expect(shown.asked).not.toContain("PUT /spam/rules/casino");
  });

  it("keeps what was typed if the file was edited by hand, and says what to do", async () => {
    const words = "/srv/gonn/spam-rules.yaml has changes that are not loaded yet; run gonn reload, or undo them";
    const shown = await showApp({ ...calls, "PUT /spam/rules/casino": new ApiError(422, "refused", words) }, "#/spam/rules/casino");
    await shown.type(field(shown, "Comment"), "mine");
    await submit(shown);
    expect(shown.one("form .problem").textContent).toContain(words);
    expect(shown.one<HTMLInputElement>(field(shown, "Comment")).value).toBe("mine");
  });

  it("says what is different if somebody else changed the rule", async () => {
    const changed = refusal("changed");
    const now = { mark: "other", state: { ...rule.state, pattern: "roulette" } };
    const shown = await showApp({ ...calls, "PUT /spam/rules/casino": new ApiError(409, "changed", changed.message, 0, now) }, "#/spam/rules/casino");
    await shown.type(field(shown, "Comment"), "mine");
    await submit(shown);
    expect(shown.one(".stale").textContent).toContain("roulette");
    expect(shown.one<HTMLInputElement>(field(shown, "Comment")).value).toBe("mine");
  });

  it("removes a rule after a question", async () => {
    const shown = await showApp({ ...calls, "DELETE /spam/rules/casino": undefined }, "#/spam/rules/casino");
    await shown.press("Remove the rule…");
    await shown.wait(() => shown.one("dialog .is-danger").click());
    expect(shown.asked).toContain("DELETE /spam/rules/casino");
    expect(shown.address.hash).toBe("#/spam/rules");
  });
});
