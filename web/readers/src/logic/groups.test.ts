import { describe, expect, it } from "vitest";
import all from "../../../../internal/readerapi/testdata/groups-all.json";
import { applyEdit, findGroups, moveBy, restoring } from "./groups";

const names = ["a", "b", "c"];

describe("edits", () => {
  it("add, remove and move", () => {
    expect(applyEdit(names, { kind: "add", name: "d" })).toEqual(["a", "b", "c", "d"]);
    expect(applyEdit(names, { kind: "add", name: "d", after: "a" })).toEqual(["a", "d", "b", "c"]);
    expect(applyEdit(names, { kind: "add", name: "d", after: null })).toEqual(["d", "a", "b", "c"]);
    expect(applyEdit(names, { kind: "remove", name: "b" })).toEqual(["a", "c"]);
    expect(applyEdit(names, { kind: "move", name: "c", before: "a" })).toEqual(["c", "a", "b"]);
    expect(applyEdit(names, { kind: "move", name: "a", before: null })).toEqual(["b", "c", "a"]);
  });

  it("make sense on a list that another device has changed", () => {
    expect(applyEdit(names, { kind: "add", name: "b" })).toEqual(names);
    expect(applyEdit(names, { kind: "add", name: "d", after: "gone" })).toEqual(["a", "b", "c", "d"]);
    expect(applyEdit(names, { kind: "remove", name: "gone" })).toEqual(names);
    expect(applyEdit(names, { kind: "move", name: "gone", before: "a" })).toEqual(names);
    expect(applyEdit(names, { kind: "move", name: "a", before: "gone" })).toEqual(names);
  });

  it("take back a removal at the same place", () => {
    for (const name of names) {
      expect(applyEdit(applyEdit(names, { kind: "remove", name }), restoring(names, name))).toEqual(names);
    }
  });

  it("move by one place, and not beyond the ends", () => {
    expect(applyEdit(names, moveBy(names, "b", -1)!)).toEqual(["b", "a", "c"]);
    expect(applyEdit(names, moveBy(names, "a", 1)!)).toEqual(["b", "a", "c"]);
    expect(applyEdit(names, moveBy(names, "b", 1)!)).toEqual(["a", "c", "b"]);
    expect(moveBy(names, "a", -1)).toBeUndefined();
    expect(moveBy(names, "c", 1)).toBeUndefined();
  });
});

it("a filter finds all words, in names and descriptions, without accents and case", () => {
  const found = (query: string) => findGroups(all.groups, query).map((group) => group.name);
  expect(found("")).toHaveLength(3);
  expect(found("TALK")).toEqual(["local.talk"]);
  expect(found("site news")).toEqual(["local.announce"]);
  expect(found("loc any")).toEqual(["local.talk"]);
  expect(found("nothing")).toEqual([]);
  expect(findGroups([{ name: "x", description: "Küche" }], "kuche")).toHaveLength(1);
});
