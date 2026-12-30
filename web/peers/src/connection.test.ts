import { expect, it } from "vitest";
import names from "../../../internal/peers/testdata/names.json";
import { connect } from "./connection";

it("a peer may log in with the names that gonn takes", () => {
  const taken = (name: string) => {
    try {
      connect(name, "reader", "fixture");
      return true;
    } catch {
      return false;
    }
  };
  expect(names.good.filter((name) => !taken(name))).toEqual([]);
  expect(names.bad.filter(taken)).toEqual([]);
});
