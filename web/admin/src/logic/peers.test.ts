import { expect, it } from "vitest";
import names from "../../../../internal/peers/testdata/names.json";
import { peerNameProblem } from "./peers";

it("a new peer may have the names that gonn takes", () => {
  expect(names.good.filter((name) => peerNameProblem(name) !== "")).toEqual([]);
  expect(names.bad.filter((name) => peerNameProblem(name) === "")).toEqual([]);
});
