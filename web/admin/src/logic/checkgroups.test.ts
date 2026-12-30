import { describe, expect, it } from "vitest";
import example from "../../../../internal/adminapi/examples/control-comparison.json";
import { changesOf, choiceOf, countsOf, firstPicks, found, pick, someNames, workOn, type Comparison } from "./checkgroups";

const comparison = example as Comparison;
const changes = changesOf(comparison);

describe("a comparison", () => {
  it("has a line for each change, with what is there now and what would be", () => {
    const lines = (part: keyof typeof changes) => changes[part].map(({ shown, before, after, description }) => [shown, before, after, description]);
    expect(lines("add")).toEqual([["de.comp.neu", "", "", "Neues."], ["de.comp.neu.moderiert", "moderated", "", ""], ["de.leer", "", "", ""]]);
    expect(lines("remove")).toEqual([["de.alt.weg", "moderated (plain)", "", "Geht."], ["de.weg", "", "", ""]]);
    expect(lines("moderate")).toEqual([["de.talk", "unmoderated", "moderated", "Reden."]]);
    expect(lines("describe")).toEqual([["de.talk", "Reden.", "Gespräche.", ""], ["de.test", "no description", "Versuche.", ""]]);
  });

  it("begins with a tick on all but the removals", () => {
    expect(countsOf(changes, firstPicks(changes))).toEqual({ add: 3, remove: 0, moderate: 1, describe: 2, left_out: 2 });
  });

  it("is filtered by all words, in any case", () => {
    expect(found(changes.add, " NEU neues ").map(({ name }) => name)).toEqual(["de.comp.neu"]);
    expect(found(changes.add, "  ")).toBe(changes.add);
  });
});

describe("the choice", () => {
  it("names what is ticked or what is not, whichever is fewer, by the names that gonn has", () => {
    let picks = pick(firstPicks(changes), "add", changes.add.slice(2), false);
    picks = pick(picks, "remove", changes.remove.slice(0, 1), true);
    expect(choiceOf("m", changes, picks)).toEqual({
      mark: "m",
      choice: { add: { except: ["de.leer"] }, remove: { only: ["de.alt.weg"] }, moderate: { except: [] }, describe: { except: [] } },
      counts: { add: 2, remove: 1, moderate: 1, describe: 2, left_out: 2 },
    });
    const none = pick(picks, "add", changes.add, false);
    expect(choiceOf("m", changes, none).choice.add).toEqual({ only: [] });
  });
});

describe("another comparison", () => {
  it("keeps the ticks of what is the same, and says what is new", () => {
    const work = workOn(comparison);
    const picks = pick(pick(work.picks, "add", changes.add.slice(0, 1), false), "remove", changes.remove, true);
    const now = workOn({ ...comparison, mark: "other",
      add: [comparison.add[0]!, { ...comparison.add[1]!, description: "Anders." }, { name: "de.auch", moderated: false }],
      remove: [comparison.remove[1]!, { name: "de.weg.auch", moderated: false }],
    }, { ...work, picks });
    expect([...now.picks.add]).toEqual(["de.comp.neu.moderiert", "de.auch"]);
    expect([...now.picks.remove]).toEqual(["de.weg"]);
    expect(now.news!.fresh.map(({ part, change }) => `${part} ${change.name}`)).toEqual(["add de.comp.neu.moderiert", "add de.auch", "remove de.weg.auch"]);
    expect(now.news!.gone).toBe(2);
  });

  it("with the same mark is no other", () => {
    const work = { ...workOn(comparison), picks: pick(firstPicks(changes), "add", changes.add, false) };
    const again = workOn(comparison, work);
    expect(again.picks).toBe(work.picks);
    expect(again.news).toBeUndefined();
  });
});

it("names the first of many", () => {
  expect(someNames(["a", "b", "c"], 2)).toBe("a, b and 1 more");
  expect(someNames(["a", "b"], 2)).toBe("a, b");
});
