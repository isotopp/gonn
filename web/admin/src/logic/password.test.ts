import { expect, it, vi } from "vitest";
import { letterOf, letters, makePassword, passwordProblem } from "./password";

it("a password has 20 letters from the browser's secure random numbers, and is another one each time", () => {
  const secure = vi.spyOn(crypto, "getRandomValues");
  const weak = vi.spyOn(Math, "random");
  const made = new Set(Array.from({ length: 200 }, () => makePassword()));
  expect(made.size).toBe(200);
  expect([...made].filter((password) => !/^([A-HJ-NP-Za-km-z2-9]{5}-){3}[A-HJ-NP-Za-km-z2-9]{5}$/.test(password))).toEqual([]);
  expect(secure.mock.calls.length).toBeGreaterThanOrEqual(200);
  expect(weak).not.toHaveBeenCalled();
  vi.restoreAllMocks();
});

it("each letter stands for equally many bytes, and the rest for none", () => {
  const counts = new Map<string | undefined, number>();
  for (let byte = 0; byte < 256; byte++) {
    counts.set(letterOf(byte), (counts.get(letterOf(byte)) ?? 0) + 1);
  }
  expect(counts.get(undefined)).toBe(256 % letters.length);
  expect([...letters].filter((letter) => counts.get(letter) !== 4)).toEqual([]);
  expect(counts.size).toBe(57 + 1);
});

it("a typed password keeps to the rules of gonn", () => {
  expect(passwordProblem("")).toContain("make one up");
  expect(passwordProblem("ü".repeat(513))).toContain("1,024 bytes");
  expect(passwordProblem("ü".repeat(512))).toBe("");
});
