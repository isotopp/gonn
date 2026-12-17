import { expect, it } from "vitest";
import { hashOf, placeOf, type Place } from "./place";

it("each place has an address that leads back to it", () => {
  const places: Place[] = [{ screen: "groups" }, { screen: "all" }, { screen: "later" }, { screen: "rules" }, { screen: "catchUp" }, { screen: "group", group: "comp.lang.c++" }, { screen: "group", group: "a/b#?%" }];
  for (const place of places) {
    expect(placeOf(hashOf(place))).toEqual(place);
  }
  expect(hashOf(places[5]!)).toBe("#/group/comp.lang.c%2B%2B");
});

it("an address that means nothing leads to the groups", () => {
  for (const hash of ["", "#", "#/", "#/nowhere", "#/group/", "#/group/%E0%A4%A"]) {
    expect(placeOf(hash)).toEqual({ screen: "groups" });
  }
});
