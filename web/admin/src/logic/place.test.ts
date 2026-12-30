import { expect, it } from "vitest";
import { addressOf, hashOf, match, placeOf } from "./place";

it("an address holds any name, and gives it back", () => {
  const peer = "a/b?c#d&e%f ü:x";
  const address = addressOf("/peers/:peer/feed", { peer }, { period: "a&b=c", empty: "" });
  const place = placeOf(address);
  expect(match("/peers/:peer/feed", place.path)).toEqual({ peer });
  expect(place.query).toEqual({ period: "a&b=c" });
  expect(hashOf(place)).toBe(address);
});

it("no address is the first page", () => {
  for (const hash of ["", "#", "#/"]) {
    expect(placeOf(hash)).toEqual({ path: "/", query: {} });
  }
  expect(match("/", "/")).toEqual({});
});

it("a path fits only its own pattern", () => {
  expect(match("/peers", "/peers")).toEqual({});
  for (const path of ["/peers", "/peers/", "/peers/a/b", "/groups/a", "/peers/%E0%A4%A"]) {
    expect(match("/peers/:peer", path), path).toBeUndefined();
  }
});
