import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { spanText, stepText, timeAxis, valueAxis, valueText, type Unit } from "./scale";

const lines = (highest: number, unit: Unit) => {
  const { lines, title } = valueAxis(highest, unit);
  return `${title ? `${title}: ` : ""}${lines.map(({ text }) => text).join(", ")}`;
};

describe("the axis for values", () => {
  it.each<[Unit, number, string]>([
    ["count", 0, "0, 1"],
    ["count", 1, "0, 1"],
    ["count", 3, "0, 1, 2, 3"],
    ["count", 4200, "0, 2,000, 4,000, 6,000"],
    ["count", 43_000, "0, 20K, 40K, 60K"],
    ["count", 5_300_000, "0, 2M, 4M, 6M"],
    ["count", 12_000, "0, 5K, 10K, 15K"],
    ["bytes", 0, "0, 1 B"],
    ["bytes", 700 * 1024 ** 3, "0, 200 GiB, 400 GiB, 600 GiB, 800 GiB"],
    ["bytes", 1.3 * 1024 ** 4, "0, 0.5 TiB, 1.0 TiB, 1.5 TiB"],
    ["bytes-per-second", 3 * 1024 ** 2, "0, 1 MiB/s, 2 MiB/s, 3 MiB/s"],
    ["seconds", 0.0004, "0, 100 µs, 200 µs, 300 µs, 400 µs"],
    ["seconds", 0.3, "0, 100 ms, 200 ms, 300 ms"],
    ["seconds", 100, "0, 1 min, 2 min"],
    ["seconds", 3000, "0, 15 min, 30 min, 45 min, 60 min"],
    ["seconds", 5 * 3600, "0, 2 h, 4 h, 6 h"],
    ["seconds", 10 * 86_400, "0, 5 days, 10 days"],
    ["per-second", 12, "per second: 0, 5, 10, 15"],
    ["per-second", 0.05, "per minute: 0, 1, 2, 3"],
    ["per-second", 0.001, "per hour: 0, 1, 2, 3, 4"],
    ["share", 0.07, "0, 2 %, 4 %, 6 %, 8 %"],
    ["share", 1, "0, 50 %, 100 %"],
  ])("%s up to %d", (unit, highest, want) => {
    expect(lines(highest, unit)).toBe(want);
    const { top, lines: all } = valueAxis(highest, unit);
    expect(top).toBeGreaterThanOrEqual(highest * (1 - 1e-9));
    expect(all.length).toBeLessThanOrEqual(6);
  });
});

it.each<[number, Unit, number | undefined, string]>([
  [20_431, "count", undefined, "20,431"],
  [0, "bytes", undefined, "0 B"],
  [812 * 1024 ** 2, "bytes", undefined, "812 MiB"],
  [1.4 * 1024 ** 3, "bytes", undefined, "1.4 GiB"],
  [0.0123, "seconds", undefined, "12.3 ms"],
  [50, "seconds", undefined, "50 s"],
  [0.0123, "per-second", 40, "0.0123/s"],
  [0.0123, "per-second", 0.02, "0.738/min"],
  [0.0001, "per-second", undefined, "0.36/h"],
  [0.123, "share", undefined, "12.3 %"],
])("%d %s is written %s", (value, unit, highest, want) => expect(valueText(value, unit, highest)).toBe(want));

// The zone has a summer time, which ended on 25 October 2026 at 01:00 UTC.
describe("times, in Berlin", () => {
  beforeEach(() => void vi.stubEnv("TZ", "Europe/Berlin"));
  afterEach(() => void vi.unstubAllEnvs());
  const at = (time: string) => Date.parse(time) / 1000;
  const axis = (from: string, to: string, most: number) => timeAxis(at(from), at(to), most).map(({ text }) => text);

  it("an hour has full ten minutes", () => {
    expect(axis("2026-12-30T10:03:00Z", "2026-12-30T11:03:00Z", 7)).toEqual(["11:10", "11:20", "11:30", "11:40", "11:50", "12:00"]);
  });

  it("a day has hours of the zone, and its midnight has a date", () => {
    expect(axis("2026-12-29T11:03:00Z", "2026-12-30T11:03:00Z", 9)).toEqual(["15:00", "18:00", "21:00", "Wed 30", "03:00", "06:00", "09:00", "12:00"]);
  });

  it("a week has midnights, also where a day has 25 hours", () => {
    const lines = timeAxis(at("2026-10-20T12:00:00Z"), at("2026-10-27T12:00:00Z"), 8);
    expect(lines.map(({ text }) => text)).toEqual(["Wed 21", "Thu 22", "Fri 23", "Sat 24", "Sun 25", "Mon 26", "Tue 27"]);
    expect(lines[5]!.at - lines[4]!.at).toBe(25 * 3600);
  });

  it("90 days have Mondays", () => {
    const lines = timeAxis(at("2026-10-01T12:00:00Z"), at("2026-12-30T12:00:00Z"), 8);
    expect(lines.map(({ text }) => text)).toEqual(["12 Oct", "26 Oct", "9 Nov", "23 Nov", "7 Dec", "21 Dec"]);
  });

  it("a day in which the clock goes back has each time once", () => {
    const lines = timeAxis(at("2026-10-24T22:00:00Z"), at("2026-10-25T23:00:00Z"), 30);
    expect(new Set(lines.map(({ at }) => at)).size).toBe(lines.length);
    expect(lines.length).toBeLessThanOrEqual(26);
  });

  it.each([
    ["2026-12-29T13:05:00Z", 60, "Tue 29 Dec, 14:05"],
    ["2026-12-29T13:05:00Z", 300, "Tue 29 Dec, 14:05 – 14:10"],
    ["2026-12-29T17:00:00Z", 21_600, "Tue 29 Dec, 18:00 – 00:00"],
    ["2026-12-29T18:00:00Z", 21_600, "Tue 29 Dec, 19:00 – Wed 30 Dec, 01:00"],
  ])("a value from %s on for %d seconds", (from, step, want) => expect(spanText(at(from), step)).toBe(want));
});

it("a step has words", () => {
  expect([60, 300, 3600, 7200, 86_400].map(stepText)).toEqual(["minute", "5 minutes", "hour", "2 hours", "day"]);
});
