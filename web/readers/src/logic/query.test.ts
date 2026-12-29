import { describe, expect, it } from "vitest";
import { hasWords, noQuery, optionsOf, queryOf } from "./query";

describe("the options for gonn", () => {
  it("leave out what is empty", () => {
    expect(optionsOf({ ...noQuery, subject: ' "red helmet" ', groups: " " })).toEqual({ subject: '"red helmet"' });
    expect(optionsOf({ ...noQuery, author: "anna", groups: "comp.*, !comp.lang.c local.talk" })).toEqual({ author: "anna", groups: "comp.*,!comp.lang.c,local.talk" });
  });

  it("name the zone of the reader, for the last day the one at its end", () => {
    // As in Berlin, where the clocks change in the night to 25 October and to 28 March.
    const berlin = (time: Date) => {
      const day = time.getMonth() * 100 + time.getDate() + time.getHours() / 100;
      return day >= 228.03 && day < 925.03 ? 120 : 60;
    };
    expect(optionsOf({ ...noQuery, first: "2026-10-25", last: "2026-10-25" }, berlin)).toEqual({ first: "2026-10-25+02:00", last: "2026-10-25+01:00" });
    expect(optionsOf({ ...noQuery, first: "2027-03-28", last: "2027-03-28" }, berlin)).toEqual({ first: "2027-03-28+01:00", last: "2027-03-28+02:00" });
  });

  it("know zones west of UTC, and with parts of an hour", () => {
    const zone = (offset: number) => optionsOf({ ...noQuery, first: "2026-12-16" }, () => offset).first;
    expect([zone(0), zone(-210), zone(345), zone(-600)]).toEqual(["2026-12-16+00:00", "2026-12-16-03:30", "2026-12-16+05:45", "2026-12-16-10:00"]);
  });
});

it("quotes and blanks alone are no words", () => {
  expect(['""', " “ ” ", "", "a"].map((subject) => hasWords({ ...noQuery, subject }))).toEqual([false, false, false, true]);
  expect(hasWords({ ...noQuery, author: "a" })).toBe(true);
});

it("a day in the address that is none is left out", () => {
  expect(queryOf(new URLSearchParams("subject=a&first=2026-12-16%2B01:00&last=soon"))).toEqual({ ...noQuery, subject: "a" });
});
