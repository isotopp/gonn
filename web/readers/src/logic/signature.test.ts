import { expect, it } from "vitest";
import { endOfText, signatureLack, signatureOf, signed, tidySignature } from "./signature";

it("a signature is kept without a separator, and without blanks and empty lines around it", () => {
  expect(["\n\nAda  \r\n\n  /\\_/\\ \n\n", "-- \nAda", "--\nAda", "--", "Ada\n-- \nLondon", "--Ada"].map(tidySignature))
    .toEqual(["Ada\n\n  /\\_/\\", "Ada", "Ada", "", "Ada\n--\nLondon", "--Ada"]);
});

it("has at most 4 lines of 80 characters, however many units a character has", () => {
  const line = "🫖".repeat(80);
  expect(signatureLack([line, line, line, line].join("\n"))).toBeUndefined();
  expect(signatureLack("1\n2\n3\n4\n5")).toBe("The signature has 5 lines. It can have 4.");
  expect(signatureLack(`Ada\n${line}x`)).toBe("Line 2 has 81 characters. It can have 80.");
});

it("is none if another app has kept something else there", () => {
  expect([{}, { signature: 3 }, { signature: null }, { signature: "Ada" }].map(signatureOf)).toEqual(["", "", "", "Ada"]);
});

it("begins where the last separator is", () => {
  expect([signed("", "Ada"), signed("Hi", ""), "-- \nAda", "a\n-- \nb\n-- \nc", "> -- \n> Bob"].map(endOfText)).toEqual([0, 2, 0, 7, 11]);
});
