import { expect, it } from "vitest";
import names from "../../../../internal/groups/testdata/names.json";
import { wrongName } from "./groups";

it("a group may have the names that gonn takes", () => {
  expect(names.good.filter((name) => wrongName(name) !== undefined)).toEqual([]);
  expect(names.bad.filter((name) => wrongName(name) === undefined)).toEqual([]);
});
