import { expect, it } from "vitest";
import { age, ageInWords } from "./time";

const now = Date.parse("2026-12-17T12:00:00Z");

it.each([
  ["2026-12-17T11:59:30Z", "now", "now"],
  ["2026-12-17T12:30:00Z", "now", "now"],
  ["2026-12-17T11:59:00Z", "1m", "1 minute ago"],
  ["2026-12-17T07:10:00Z", "4h", "4 hours ago"],
  ["2026-12-14T12:00:00Z", "3d", "3 days ago"],
  ["1999-12-14T12:00:00Z", "1999", "1999"],
  ["nonsense", "", ""],
])("%s is %s, in words %s", (date, short, words) => {
  expect(age(date, now)).toBe(short);
  expect(ageInWords(date, now)).toBe(words);
});
