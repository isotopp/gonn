// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from "vitest";
import spam from "../../../../internal/adminapi/examples/spam.json";
import spamReadOnly from "../../../../internal/adminapi/examples/spam-read-only.json";
import type { History } from "../logic/history";
import { findsText, hitsOfFlood, quietText, type SpamFilter } from "../logic/spam";
import { spamChecksPlan } from "../logic/plans";
import { checkForms } from "../logic/spam-checks";
import { readOnly, type Answer } from "../logic/testing";
import { cleanUp, showApp } from "../views/testing";

afterEach(() => {
  cleanUp();
  vi.useRealTimers();
});

const names = (path: string) => new URLSearchParams(path.split("?")[1]).getAll("series");

/** A history in which each series has its hits, or none. */
const history = (hits: (name: string) => number = () => 0): Answer => (_: unknown, path: string): History => {
  const step = Number(new URLSearchParams(path.split("?")[1]).get("step"));
  return { from: 1_798_600_000, to: 1_798_600_000 + 2 * step, step, series: names(path).map((name) => ({ name, kind: "rate", values: [hits(name), hits(name)] })) };
};
const answers = (filter: unknown = spam, own: Record<string, Answer> = {}) => ({ "GET /spam": filter, "GET /metrics/history": history(), ...own });
const none = { last_day: 0, last_week: 0, dropped_last_day: 0, dropped_last_week: 0 };
const noRules = { total: 0, over: 0, most_hits: [] };
const with_ = (change: Partial<SpamFilter>): SpamFilter => ({ ...(spam as SpamFilter), ...change });
const quiet = with_({ checks: spam.checks.map((check) => ({ ...check, hits: none })), rule_hits: none, floods: { running: 0, largest: [] } });
const off = with_({ ...quiet, checks: quiet.checks.map((check) => ({ ...check, mode: "off" })), rules: noRules });
/** The text of each cell, row by row. A phone shows some of it below the first one. */
const cells = (all: (selector: string) => HTMLElement[], table: string) => all(`[aria-label="${table}"] tbody .table-row`).map((row) => [...row.children].map((cell) => [...cell.childNodes].filter((part) => !(part as Element).classList?.contains("spam-below")).map((part) => part.textContent).join(" / ")));

// gonn makes the example from the checks that it has.
it("has a chart, a form and words for each check of gonn", () => {
  const checks = spam.checks.map(({ check }) => check).sort();
  expect(spamChecksPlan.series.map(({ label }) => label).sort()).toEqual(checks);
  expect(checkForms.map(({ check }) => check).sort()).toEqual(checks);
  expect(checks.filter((check) => findsText(check) === "")).toEqual([]);
  for (const { check, limits } of spam.checks) {
    expect(checkForms.find((form) => form.check === check)!.limits.map(({ setting }) => setting)).toEqual(limits.map(({ setting }) => setting));
  }
});

describe("the page of the spam filter", () => {
  it("has the floods on top, with who sends them and whether they get in", async () => {
    const { all, one } = await showApp(answers(), "#/spam");
    expect(all("h2").slice(0, 2).map((title) => title.textContent)).toEqual(["Floods", "Checks"]);
    expect(one("[aria-labelledby=floods] [role=status]").textContent).toBe("2 floods run now.");
    expect(cells(all, "Floods that run now").map((row) => row.slice(0, 4))).toEqual([
      ["sender / the same sender and subject again", "upstream.example", "95", "now dropped, after 5 got through"],
      ["body / the same text again", "alice, a reader", "6", "they get through"],
    ]);
    expect(all(".spam-below").slice(0, 2).map((text) => text.textContent)).toEqual(["From upstream.example", "From alice, a reader"]);
  });

  it("has each check with its mode and limits, and what was reported and dropped apart", async () => {
    const { all } = await showApp(answers(), "#/spam");
    expect(cells(all, "Checks of the spam filter")).toEqual([
      ["crosspost / an article in too many groups: more than 14 groups", "report", "3 reported", "41 reported"],
      ["binary / a file in a group for text", "report", "none", "none"],
      ["body / the same text again: more than 5 articles, or 10 follow-ups", "report", "120 reported", "310 reported"],
      ["sender / the same sender and subject again: more than 20 articles", "drop", "5 reported / 90 dropped", "5 reported / 90 dropped"],
      ["host / the same author again: more than 20 articles", "off", "none", "none"],
      ["rules / 3 in all, 1 past its last day", "–", "1 reported", "1 reported / 6 dropped"],
    ]);
  });

  it("links a flood to its hits, whoever sent them", () => {
    const links = [["body", "a", ""], ["host", "", "alice"], ["crosspost", "a", ""], ["binary", "", "alice"], ["rule", "a", ""]].map(([check, peer, account]) => hitsOfFlood({ ...spam.floods.largest[0]!, check: check!, peer: peer!, account: account! }));
    expect(links).toEqual([{ check: "body" }, { check: "host" }, { check: "crosspost", peer: "a", account: "" }, { check: "binary", peer: "", account: "alice" }, { check: "rule", peer: "a", account: "" }]);
  });

  it("says to full access only that no copies are kept", async () => {
    const { one } = await showApp(answers(), "#/spam");
    expect(one(".spam-copies a").getAttribute("href")).toBe("#/spam/checks");
    cleanUp();
    expect((await showApp(answers({ ...spam, without_copies: null }), "#/spam")).all(".spam-copies")).toEqual([]);
    cleanUp();
    expect((await showApp(answers(spamReadOnly, { "GET /session": readOnly }), "#/spam")).all(".spam-copies")).toEqual([]);
  });

  it("has charts by check, and by the peers and rules with the most hits", async () => {
    const many = Array.from({ length: 7 }, (_, at) => `rule${at}`);
    const hits = (name: string) => Number(/rule="rule(\d)"/.exec(name)?.[1] ?? (name.includes("both.example") ? 1 : 0));
    const { all, asked } = await showApp(answers(with_({ rules: { total: 7, over: 0, most_hits: many } }), { "GET /metrics/history": history(hits) }), "#/spam?period=week");
    expect(all(".chart-title").map((title) => title.textContent)).toEqual(["Hits by check", "Hits by peer", "Hits by rule"]);
    const legends = all(".chart").map((chart) => [...chart.querySelectorAll(".chart-legend .chart-label")].map((name) => name.textContent));
    expect(legends).toEqual([["body", "sender", "host", "crosspost", "binary"], ["both.example"], ["rule6", "rule5", "rule4", "rule3", "rule2"]]);
    expect(asked.some((request) => request.includes("from=-604800"))).toBe(true);
  });

  it("does not ask for the history again when the order of the peers and rules changes", async () => {
    vi.useFakeTimers();
    const { answers: now, asked, wait } = await showApp(answers(), "#/spam");
    now["GET /spam"] = with_({ peers: [...spam.peers].reverse(), rules: { ...spam.rules, most_hits: [...spam.rules.most_hits].reverse() } });
    asked.length = 0;
    await wait(() => vi.advanceTimersByTime(10_000));
    expect(asked).toContain("r GET /spam");
    expect(asked.filter((request) => request.includes("/metrics/history"))).toEqual([]);
  });

  it("shows a read-only account no rule and no reader, and asks for none", async () => {
    const { all, root, asked } = await showApp(answers(spamReadOnly, { "GET /session": readOnly }), "#/spam");
    expect(cells(all, "Floods that run now")[1]![1]).toBe("a reader");
    expect(all(".chart-title").map((title) => title.textContent)).toEqual(["Hits by check", "Hits by peer", "Hits of the rules"]);
    expect(asked.join("\n")).not.toContain("rule_hits");
    expect(root.textContent).not.toMatch(/alice|casino/);
    expect(all(".pages-link").map((link) => link.textContent)).toContain("Spam filter");
  });

  it("without a hit says what the filter waits for", async () => {
    const { root, one } = await showApp(answers(quiet), "#/spam");
    expect(root.textContent).toContain("No flood runs now.");
    expect(one(".spam-quiet").textContent).toMatch(/^No hits in the last week\. .* waits for one that is above a limit or fits a rule\./);
  });

  it("with all checks off says so", async () => {
    const { one, all } = await showApp(answers(off), "#/spam");
    expect(one(".spam-quiet").textContent).toBe("All checks are off. There is no rule in force either, so nothing looks for spam.");
    expect(all(".chart-empty").map((text) => text.textContent)).toContain("This site has no rules for the filter.");
    expect(quietText({ ...off, rules: { total: 3, over: 1 } })).toBe("All checks are off. Only your 2 rules still look at articles.");
    expect(quietText({ ...off, rules: { total: 1, over: 0 } })).toBe("All checks are off. Only your 1 rule still looks at articles.");
  });
});
