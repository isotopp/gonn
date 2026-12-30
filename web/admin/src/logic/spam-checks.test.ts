import { describe, expect, it } from "vitest";
import example from "../../../../internal/adminapi/examples/spam-limit.json";
import settings from "../../../../internal/adminapi/examples/spam-settings.json";
import { checkForms, limitProblem, modeOf, trialText, type LimitTrial } from "./spam-checks";

const trial = (change: Partial<LimitTrial>): string => trialText({ ...example, unsure: 0, ...change }).join(" ");

describe("what another limit would have meant", () => {
  it("says how many of the hits are above it", () => {
    expect(trialText(example).join(" ")).toBe("Of the 240 hits that gonn remembers, 190 are above 12 and would still be hits. For 40 more, gonn cannot tell.");
    expect(trial({ above: 0 })).toBe("Of the 240 hits that gonn remembers, none is above 12.");
    expect(trial({ hits: 1, above: 1 })).toBe("Of the 1 hit that gonn remembers, 1 is above 12 and would still be one.");
    expect(trial({ higher_limit: true })).toContain("The limit was higher for a part of the time, so there may have been more.");
  });

  it("says at the present limit how many there were", () => {
    expect(trial({ value: 8, above: 240 })).toBe("This is the limit now. gonn remembers 240 hits above it.");
    expect(trial({ value: 8, hits: 0, above: 0 })).toBe("This is the limit now. gonn remembers no hits above it.");
  });

  it("does not say that there were none right after the limit was raised", () => {
    expect(trial({ value: 50, limit: 50, hits: 0, above: 0, unsure: 110 })).toBe("This is the limit now. gonn remembers no hits that are surely above it. For 110 more, gonn cannot tell.");
  });

  it("counts only what is above the limit, not older hits of a lower one", () => {
    expect(trial({ value: 50, limit: 50, hits: 9, above: 2 })).toBe("This is the limit now. gonn remembers 2 hits above it.");
    expect(trial({ value: 30, limit: 50, hits: 9, above: 4 })).toContain("The 4 hits above 30 that it remembers");
    expect(trial({ value: 8, above: 240, higher_limit: true })).toContain("The limit was higher for a part of the time");
  });

  it("has no numbers for a lower one, and says so", () => {
    expect(trial({ value: 5, above: 240, higher_limit: true })).toBe("gonn has no numbers for a lower limit: it does not remember what was between 5 and 8. The 240 hits above 5 that it remembers would be hits too, and others would come on top.");
    expect(trial({ value: 5, hits: 0, above: 0 })).toContain("gonn has no numbers for a lower limit");
  });

  it("claims nothing without a hit", () => {
    expect(trial({ hits: 0, above: 0 })).toBe("gonn remembers no hits of this limit, so it cannot say what this would have meant.");
    expect(trial({ hits: 0, above: 0, unsure: 7 })).toBe("gonn remembers no hits that surely belong to this limit. For 7 more, gonn cannot tell.");
    expect(trialText(example, { off: true, together: true }).slice(-2)).toEqual(["Articles and follow-ups are counted together, since both have the same limit now.", "The check is off, so no new hits come."]);
  });
});

it("a limit is a number from 1", () => {
  expect(["1", " 20 ", "007"].map(limitProblem)).toEqual(["", "", ""]);
  expect(["", "0", "-1", "1.5", "1e3", "x", "99999999999"].filter((text) => limitProblem(text) === "")).toEqual([]);
});

it("the page has a form for each setting", () => {
  const forms = [...checkForms.flatMap(({ check, limits }) => [modeOf(check), ...limits.map(({ setting }) => setting)]), "spam.binary-groups", "spam.exempt-moderated"];
  expect(forms.sort()).toEqual(Object.keys(settings.values).sort());
});
