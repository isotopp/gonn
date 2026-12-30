// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import rule from "../../../../internal/adminapi/examples/spam-rule.json";
import example from "../../../../internal/adminapi/examples/spam-try.json";
import { ApiError } from "../logic/api";
import { runningWait } from "../logic/jobs";
import type { RuleQuestion } from "../logic/spam-rules";
import { cleanUp, showApp } from "../views/testing";

beforeEach(() => void vi.useFakeTimers({ now: Date.parse("2000-01-01T00:00:10Z") }));
afterEach(() => {
  cleanUp();
  vi.useRealTimers();
});

type Shown = Awaited<ReturnType<typeof showApp>>;
const field = (shown: Shown, label: string) => `#${CSS.escape(shown.all("label").find((each) => each.textContent === label)!.getAttribute("for")!)}`;
const later = (shown: Shown, time: number) => shown.wait(() => vi.advanceTimersByTimeAsync(time));
const send = (shown: Shown, title: string) => shown.wait(() => shown.one(`form[aria-label="${title}"]`).dispatchEvent(new Event("submit", { bubbles: true, cancelable: true })));
const start = (shown: Shown) => send(shown, "Try it on the stored articles");
const pick = (shown: Shown, label: string) => shown.wait(() => shown.all("label").find((each) => each.textContent!.trim().startsWith(label))!.querySelector("input")!.click());
const bodyOf = ({ asked, bodies }: Shown, call: string) => bodies[asked.lastIndexOf(call)];

const good = { valid: true, problems: [], notes: [], article: null };
const { results: hits, answer, ended, ...head } = example;
const input = { rule: "", field: "body", pattern: "casino", groups: "local.*", days: 7 };
/** The job in the list, and as itself. */
const running = { ...head, input, state: "running", progress: { done: 1200, total: 0 }, result_count: 1 };
const done = { ...head, input, state: "done", ended };
const stopped = { ...running, state: "stopped", stopped_by: "kris", ended };
const calls = {
  "GET /spam/rules/casino": rule, "POST /spam/rules/check": good, "POST /patterns/try": { valid: true, count: 0, groups: [] }, "GET /spam/drop": { buffer_bytes: 0 },
  "PUT /spam/rules/new": { text: "added rule new: drop\n" }, "GET /jobs": { jobs: [] },
};
const form = "#/spam/new-rule?field=body&pattern=casino&groups=local.*";

/** gonn with one job, in the list and by its number. */
const withJob = (job: object, more: object = {}) => ({ ...calls, "GET /jobs": { jobs: [job] }, "GET /jobs/1": { ...job, results: hits.slice(0, 1), ...more } });
const isDone = withJob(done, { results: hits, answer });

describe("a try on the stored articles", () => {
  it("shows the hits as they come, and its end, and then counts as tried", async () => {
    const shown = await showApp({ ...calls, "POST /spam/rules/try": () => {
      Object.assign(shown.answers, withJob(running));
      return { ...running, progress: undefined, result_count: 0 };
    } }, form);
    await shown.type(field(shown, "Name"), "new");
    await start(shown);
    expect(bodyOf(shown, "POST /spam/rules/try")).toEqual(input);
    expect(shown.one(".job").textContent).toContain("1,200 articles so far · 1 hit");
    expect(shown.all(".is-tried .hit-row")).toHaveLength(1);
    // The address has the form, for the way back from an article.
    expect(shown.address.hash).toContain("name=new");

    Object.assign(shown.answers, isDone);
    await later(shown, runningWait + 1000);
    const [first, second] = shown.all(".is-tried .hit-row");
    expect(first!.querySelector("a")!.getAttribute("href")).toBe(`#/spam/hits/${encodeURIComponent("<c7/a?@example.net>")}`);
    expect(first!.textContent).toContain("<img src=x onerror=boom()> Our casino");
    expect(shown.root.querySelector(".is-tried img")).toBeNull();
    expect(second!.textContent).toContain("(no subject)");
    expect(shown.one(".job-content").textContent).toContain("The rule fits 2 of 48,211 articles");
    expect(shown.one(".job-content").textContent).toContain("12 of them cannot be hit");
    await pick(shown, "Drop");
    await send(shown, "The rule");
    expect(shown.all("dialog")).toHaveLength(0);
    expect(shown.asked).toContain("PUT /spam/rules/new");
  });

  it("is there again for its own form only, and asks before another one drops", async () => {
    const shown = await showApp(isDone, `${form}&name=new&action=drop`);
    expect(shown.all(".is-tried .hit-row")).toHaveLength(2);
    expect(shown.all(".pages-link[aria-current]").map((each) => each.textContent)).toEqual(["Spam rules"]);
    await shown.type(field(shown, "Pattern"), "casino|roulette");
    expect(shown.all(".job")).toHaveLength(0);
    await send(shown, "The rule");
    expect(shown.one("dialog").textContent).toContain("was not tried on the stored articles in this form");
    await shown.wait(() => shown.one("dialog button:not(.is-danger)").click());
    // gonn may have forgotten the job when the user comes back to that form.
    shown.answers["GET /jobs"] = { jobs: [] };
    await later(shown, 31_000);
    await shown.type(field(shown, "Pattern"), "casino");
    await send(shown, "The rule");
    expect(shown.all("dialog")).toHaveLength(0);
    expect(shown.asked).toContain("PUT /spam/rules/new");
  });

  it("does not count when it was stopped, and says so", async () => {
    const shown = await showApp(withJob(stopped), `${form}&name=new&action=accept`);
    expect(shown.one(".job").textContent).toContain("had looked at 1,200 articles");
    expect(shown.one(".job").textContent).toContain("does not count as tried");
    await send(shown, "The rule");
    expect(shown.all("dialog")).toHaveLength(1);
  });

  it("names another try that runs, and can stop it", async () => {
    const shown = await showApp({ ...withJob(running), "DELETE /jobs/1": running }, "#/spam/new-rule?field=subject&pattern=other");
    expect(shown.all(".job")).toHaveLength(0);
    expect(shown.one(".try-other").textContent).toContain("body: casino, only in local.*, on the articles of the last 7 days");
    expect(shown.one(".try-other a").getAttribute("href")).toBe("#/spam/new-rule?field=body&pattern=casino&groups=local.*");
    await shown.press("Stop that one");
    expect(shown.asked).toContain("DELETE /jobs/1");
  });

  it("starts nothing with wrong days or a wrong pattern, but does not mind a missing name", async () => {
    const problem = (part: string) => ({ ...good, valid: false, problems: [{ part, text: `the ${part} is wrong`, place: null }] });
    const shown = await showApp({ ...calls, "POST /spam/rules/check": ({ pattern }: RuleQuestion) => problem(pattern === "(" ? "pattern" : "name"), "POST /spam/rules/try": new ApiError(422, "refused", "4 jobs are running already.") },
      "#/spam/new-rule?pattern=(");
    await shown.type(field(shown, "Days"), "0");
    await start(shown);
    expect(shown.root.textContent).toContain("a number from 1 to 3,650");
    await shown.type(field(shown, "Days"), "30");
    await start(shown);
    expect(shown.root.textContent).toContain("The rule has to be right first");
    expect(shown.asked).not.toContain("POST /spam/rules/try");
    await shown.type(field(shown, "Pattern"), "casino");
    await start(shown);
    expect(bodyOf(shown, "POST /spam/rules/try")).toMatchObject({ days: 30 });
    expect(shown.one(".problem").textContent).toContain("4 jobs are running already.");
  });

  it("shows 50 hits at first, and says that gonn does not keep all", async () => {
    const many = Array.from({ length: 1000 }, (_, at) => ({ ...hits[0]!, message_id: `<${at}@x>` }));
    const shown = await showApp(withJob({ ...running, result_count: 2500 }, { results: many }), form);
    expect(shown.all(".is-tried .hit-row")).toHaveLength(50);
    expect(shown.one(".job").textContent).toContain("the latest 1,000 hits");
    await shown.press("Show all 1,000");
    expect(shown.all(".is-tried .hit-row")).toHaveLength(1000);
    expect(document.activeElement!.getAttribute("href")).toContain(encodeURIComponent("<50@x>"));
  });
});

describe("the way back to the form", () => {
  it("fills in what was tried in the form of a rule that is there, and saves only that", async () => {
    const shown = await showApp({ ...calls, "PUT /spam/rules/casino": { text: "changed\n" } }, "#/spam/rules/casino?field=body&pattern=roulette");
    expect(shown.one<HTMLInputElement>(field(shown, "Pattern")).value).toBe("roulette");
    expect(shown.one<HTMLInputElement>(field(shown, "Comment")).value).toBe("since December");
    await send(shown, "The rule");
    expect(bodyOf(shown, "PUT /spam/rules/casino")).toMatchObject({ field: "body", pattern: "roulette", groups: "", comment: "since December", until: "2027-03-31" });
    expect(shown.address.hash).toBe("#/spam/rules/casino");
  });

  it("leads there from the list of jobs", async () => {
    const shown = await showApp(withJob({ ...running, input: { ...input, rule: "casino" } }), "#/jobs");
    expect(shown.one(".job a").getAttribute("href")).toBe("#/spam/rules/casino?field=body&pattern=casino&groups=local.*");
  });
});
