import { describe, expect, it } from "vitest";
import checks from "../../../../internal/adminapi/examples/spam-rule-checks.json";
import list from "../../../../internal/adminapi/examples/spam-rules.json";
import { around, articleText, countText, newRule, rulesOf, triedForm, untriedText, type CheckedArticle, type Rule, type RuleList } from "./spam-rules";

const rule: Rule = { name: "casino", field: "body", pattern: "casino", action: "report", groups: "", comment: "", until: "" };

describe("the question before a rule is saved that was not tried", () => {
  it("comes for each drop and accept, but not for a report", () => {
    expect(untriedText(rule, undefined, false)).toBe("");
    expect(untriedText({ ...rule, action: "drop" }, undefined, false)).toContain("in this form");
    expect(untriedText({ ...rule, action: "accept" }, undefined, false)).toContain("past all checks");
  });

  it("comes again if the rule finds other articles or does something else", () => {
    const drops = { ...rule, action: "drop" };
    expect(untriedText({ ...drops, comment: "x", until: "2027-01-31" }, drops, false)).toBe("");
    for (const change of [{ pattern: "x" }, { field: "url" }, { groups: "comp.*" }, { action: "accept" }]) {
      expect(untriedText({ ...drops, ...change }, drops, false)).not.toBe("");
    }
    expect(untriedText(drops, rule, false)).not.toBe("");
  });

  it("does not come for the form that was tried, whatever its action was then", () => {
    expect(untriedText({ ...rule, action: "drop" }, undefined, true)).toBe("");
    const other: Rule = { ...rule, action: "drop", comment: "x" };
    expect(triedForm(other)).toBe(triedForm(rule));
    expect(triedForm({ ...rule, groups: "comp.*" })).not.toBe(triedForm(rule));
  });
});

describe("the words for rules", () => {
  it("begins a rule with what a link has, and with report", () => {
    expect(newRule({})).toEqual({ name: "", field: "subject", pattern: "", action: "report", groups: "", comment: "", until: "" });
    expect(newRule({ field: "url", pattern: "a+b", groups: "comp.*", action: "drop", comment: "c", name: "x", until: "2027-01-31" }))
      .toEqual({ name: "x", field: "url", pattern: "a+b", action: "drop", groups: "comp.*", comment: "c", until: "2027-01-31" });
    expect(newRule({ field: "to", action: "delete" })).toMatchObject({ field: "subject", action: "report" });
  });

  it("says when the count of hits is lost", () => {
    expect(countText({ ...rule, action: "drop", comment: "x" }, rule)).toBe("");
    expect(countText({ ...rule, pattern: "x" }, rule)).toContain("from 0");
    expect(countText(rule, undefined)).toBe("");
  });

  it("finds the rules without a hit and those past their last day", () => {
    const { rules } = list as RuleList;
    const named = (which: string) => rulesOf(rules, which).map(({ state }) => state.name);
    expect([named(""), named("never"), named("over")]).toEqual([["faq", "casino", "check"], ["faq"], ["check"]]);
  });

  it("says why a rule fits an article, or does not", () => {
    const said = (name: keyof typeof checks) => articleText(checks[name].article as CheckedArticle);
    expect(said("fits")).toContain("The rule fits. This is the first part");
    expect(said("elsewhere")).toContain("for none of the groups");
    expect(said("no-hit")).toContain("does not fit. It looked at this");
    expect(said("no-field")).toContain("nothing in this field");
    expect(said("no-text")).toContain("no article that gonn can read");
    expect(articleText({ ...checks.fits.article, exempt: true } as CheckedArticle)).toContain("moderated groups");
  });

  it("cuts out the place of gonn, and breaks no character", () => {
    const { text, place } = checks.fits.article!;
    expect(around(text, place!, 1000).marked).toBe("CASINO");
    expect(around("🎰🎰a🎰🎰", { start: 4, end: 5 }, 1)).toEqual({ before: "…🎰", marked: "a", after: "…" });
    expect(around("🎰🎰a🎰🎰", { start: 4, end: 5 }, 2)).toEqual({ before: "…🎰", marked: "a", after: "🎰…" });
    expect(around("abc", { start: 1, end: 1 }, 5)).toEqual({ before: "a", marked: "", after: "bc" });
  });
});
