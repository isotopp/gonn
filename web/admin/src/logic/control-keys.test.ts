import { expect, it } from "vitest";
import example from "../../../../internal/adminapi/examples/control-keys.json";
import { base64, effectOf, hasOldFingerprint, madeAt, weaknessOf, type ControlKey, type ListedKey } from "./control-keys";

const [expired, de, big8, revoked] = (example.keys as ListedKey[]).map(({ state }) => state) as [ControlKey, ControlKey, ControlKey, ControlKey];

it("says what a good signature does", () => {
  expect(effectOf(de, undefined)).toMatch(/^It takes effect at once, without asking you/);
  expect(effectOf(expired, "expired")).toBe(effectOf(de, undefined));
  expect(effectOf({ ...de, enabled: false }, undefined)).toMatch(/^It changes nothing by itself\. The message waits/);
  expect(effectOf(de, "revoked")).toMatch(/^It does not count/);
  expect(effectOf(revoked, "revoked")).toMatch(/^It does not count/);
});

it("says which keys are weak, and whose fingerprint is not enough", () => {
  expect(weaknessOf(de)).toMatch(/^RSA with 1024 bits has been too weak for new signatures/);
  expect(weaknessOf(revoked)).toMatch(/^DSA with 1024 bits/);
  expect([weaknessOf(big8), weaknessOf(expired)]).toEqual(["", ""]);
  expect([de, big8].map(hasOldFingerprint)).toEqual([true, false]);
});

it("counts the years of a key", () => {
  const now = Date.parse("2026-12-30T12:00:00Z");
  for (const [created, text] of [
    ["1996-05-18", "30 years ago"], ["2025-12-30", "a year ago"], ["2025-12-31", "less than a year ago"], ["2026-12-30", "less than a year ago"],
    ["2106-02-07", "which is in the future"],
  ] as const) {
    expect(madeAt({ ...de, created: `${created}T00:00:00Z` }, now)).toBe(`${created}, ${text}`);
  }
});

it("sends each byte of a file", () => {
  const bytes = Uint8Array.from({ length: 300_000 }, (_, at) => at % 256);
  expect(Uint8Array.from(atob(base64(bytes)), (char) => char.charCodeAt(0))).toEqual(bytes);
});
