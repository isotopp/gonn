import { describe, expect, it } from "vitest";
import example from "../../../../internal/adminapi/examples/storage.json";
import names from "../../../../internal/storage/testdata/names.json";
import { aboutDays, buffersState, fillText, keepsText, namePattern, ruleRows, stagedSpace, trash, troublesOf, type Configuration, type Keeps, type Rule, type StorageAnswer } from "./storage";

const site = example as StorageAnswer;
const rule = (name: string, groups = `${name}.*`, to = "main"): Rule => ({ name, groups, to });
const all = rule("default", "*");
const rules = (...rules: Rule[]): Configuration => ({ rules, metabufs: [], buffers: [] });
/** Place now, name, place after the sync, and what is staged. */
const rows = (active: Rule[], proposed: Rule[] | null) =>
  ruleRows({ active: rules(...active), proposed: proposed && rules(...proposed) }).map(({ rule: { name }, place, next, staged }) => `${place ?? "-"} ${name} ${next ?? "-"}${staged ? ` ${staged}` : ""}`);

describe("how long articles are kept", () => {
  it.each([
    [0.01, "less than an hour"], [0.04, "about 1 hour"], [0.33, "about 8 hours"], [0.94, "about 23 hours"], [0.97, "about 1 day"], [1.3, "about 1.5 days"], [9.7, "about 9.5 days"],
    [9.8, "about 10 days"], [12.5, "about 13 days"], [99.4, "about 99 days"], [99.6, "about 100 days"], [123, "about 120 days"], [998, "about 1,000 days"], [1001, "more than 1,000 days"], [1e9, "more than 1,000 days"],
  ])("%d days are %s", (days, text) => expect(aboutDays(days)).toBe(text));

  it("has no number without a reason for one", () => {
    const keeps: Keeps = { days: null, filling: true, resized: false, retired: false };
    expect(["no_history", "added", "idle", "no_active_buffer"].map((why) => keepsText({ ...keeps, why }).text)).toEqual(["Not known yet", "Not known yet", "For ever", "Takes no articles"]);
    for (const why of ["no_history", "added", "idle", "no_active_buffer", "something new"]) {
      const { text, notes } = keepsText({ ...keeps, why });
      expect(`${text} ${notes}`).not.toMatch(/\d/);
      expect(notes).toHaveLength(1);
    }
  });

  it("says what is special", () => {
    expect(site.metabufs.map(({ keeps }) => [keepsText(keeps).text, keepsText(keeps).notes.length])).toEqual([
      ["About 13 days", 2], ["About 2.5 days", 1], ["For ever", 1], ["Not known yet", 1], ["About 100 days", 1], ["Takes no articles", 1], ["About 6 days", 0],
    ]);
  });
});

it("says how full it is, and full only of what is", () => {
  expect([[0, 0], [0, 100], [1, 1000], [434, 1000], [996, 1000], [9999, 10000], [5, 5]].map(([used, size]) => fillText(used!, size!))).toEqual(["–", "0 %", "< 1 %", "43 %", "99 %", "100 %", "100 %"]);
});

it("has the state of buffers and what cannot be read in gonn's words", () => {
  expect(site.metabufs.flatMap(({ buffers }) => buffers).map((buffer) => `${buffer.name}: ${buffersState(buffer).map(({ text }) => text)}`)).toEqual([
    "main0: retired,ready for removal", "main1: retired,auto-remove", "main2: current", "bin1: ", "archive: ", "fresh: ", "lost: missing", "bad: failed", "junk: ",
  ]);
  expect(site.metabufs.flatMap(troublesOf).map(({ about, text }) => `${about}: ${text}`)).toEqual([
    "broken: current member: unknown (read the turn: input/output error)",
    "lost: The metabuf names this buffer, but gonn does not have it.",
    "bad: buffer write failed: input/output error",
    "bad: oldest article: unknown (read article: input/output error)",
  ]);
});

describe("the staged rules beside the present ones", () => {
  const [a, b, c, d] = [rule("a"), rule("b"), rule("c"), rule("d")];
  it.each<[string, Rule[], Rule[] | null, string[]]>([
    ["nothing staged", [a, all], null, ["1 a 1", "2 default 2"]],
    ["only a buffer", [a, all], [a, all], ["1 a 1", "2 default 2"]],
    ["a new one", [a, all], [a, b, all], ["1 a 1", "- b 2 new", "2 default 3"]],
    ["one that goes", [a, b, all], [a, all], ["1 a 1", "2 b - removed", "3 default 2"]],
    ["the first goes", [a, b, all], [b, all], ["1 a - removed", "2 b 1", "3 default 2"]],
    ["two after each other go", [a, b, c, all], [a, all], ["1 a 1", "2 b - removed", "3 c - removed", "4 default 2"]],
    ["one moves up", [a, b, c, d, all], [d, a, b, c, all], ["4 d 1 moved", "1 a 2", "2 b 3", "3 c 4", "5 default 5"]],
    ["one takes something else", [a, all], [rule("a", "a.*,b.*"), all], ["1 a 1 changed", "2 default 2"]],
    ["one goes elsewhere", [a, all], [rule("a", "a.*", "trash"), all], ["1 a 1 changed", "2 default 2"]],
  ])("%s", (_, active, proposed, want) => expect(rows(active, proposed)).toEqual(want));

  it("only the last one takes the rest", () => {
    const found = ruleRows({ active: rules(rule("odd", "*"), all), proposed: null });
    expect(found.map(({ rest }) => rest)).toEqual([false, true]);
  });
});

it("knows what is staged for the space", () => {
  const staged = stagedSpace(site.rules!);
  expect([staged.newMetabufs, staged.oldMetabufs, staged.newBuffers.map(({ name, metabuf }) => `${name} in ${metabuf}`), staged.wrongBuffers]).toEqual([["local"], ["old"], ["bin2 in bin", "local in local"], []]);
  expect(stagedSpace({ ...site.rules!, proposed: null }).newBuffers).toEqual([]);
  expect(stagedSpace({ active: site.rules!.active, proposed: { ...site.rules!.active, buffers: site.rules!.active.buffers.slice(1) } }).wrongBuffers).toEqual(["main0"]);
});

it("rules, metabufs and buffers may have the names that gonn takes, and only a rule the one that is reserved", () => {
  const taken = (name: string) => new RegExp(`^(?:${namePattern})$`, "v").test(name);
  expect(names.good.filter((name) => !taken(name))).toEqual([]);
  expect(names.bad.filter(taken)).toEqual([]);
  // The field takes it for all three. For a metabuf or a buffer, gonn says no.
  expect(names.goodOnlyForRules.filter((name) => !taken(name))).toEqual([]);
  expect(names.goodOnlyForRules).toEqual([trash]);
});
