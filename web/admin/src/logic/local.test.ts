import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { dayOf, fromField, offsetAt, timeOf, toField, zone } from "./local";

beforeEach(() => void vi.stubEnv("TZ", "Europe/Berlin"));
afterEach(() => void vi.unstubAllEnvs());

const winter = new Date("2026-12-30T23:05:12Z");

it("a time is that of the browser's zone, which has a name", () => {
  expect([dayOf(winter), timeOf(winter), offsetAt(winter)]).toEqual(["Thursday 31 December 2026", "00:05:12", "UTC+01:00"]);
  expect(offsetAt(new Date("2026-07-01T12:00:00Z"))).toBe("UTC+02:00");
  expect(zone(winter)).toBe("Europe/Berlin, now UTC+01:00");
  vi.stubEnv("TZ", "America/St_Johns");
  expect(offsetAt(winter)).toBe("UTC-03:30");
});

it("a field for a time shows it here and gives it in UTC", () => {
  expect(toField("2026-12-30T23:05Z")).toBe("2026-12-31T00:05");
  expect(fromField("2026-12-31T00:05")).toBe("2026-12-30T23:05Z");
  expect([toField(""), toField("yesterday"), fromField("")]).toEqual(["", "", ""]);
  expect(["0002-12-31T00:05", "0202-12-31T00:05", "x"].map(fromField)).toEqual([undefined, undefined, undefined]);
});
