// WCAG 2.1 AA: 4.5 to 1 for text, 3 to 1 for what marks a control or its state.

import { describe, expect, it } from "vitest";
import theme from "./theme.css?raw";

const sets = theme.split("@media (prefers-color-scheme: dark)");
const coloursOf = (css: string) => new Map([...css.matchAll(/--color-([a-z0-9-]+):\s*#([0-9a-f]{6})\b/g)].map(([, name, value]) => [name!, value!]));

function light(colour: string): number {
  const [red, green, blue] = [0, 2, 4].map((at) => {
    const part = parseInt(colour.slice(at, at + 2), 16) / 255;
    return part <= 0.04045 ? part / 12.92 : ((part + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * red! + 0.7152 * green! + 0.0722 * blue!;
}

const contrast = (a: string, b: string) => {
  const [dark, bright] = [light(a), light(b)].sort((x, y) => x - y);
  return (bright! + 0.05) / (dark! + 0.05);
};

const grounds = ["page", "panel", "hover", "selected"];
const text: [string, string][] = [
  ...["text", "text-quiet", "accent", "error", "warning"].flatMap((name) => grounds.map((ground): [string, string] => [name, ground])),
  ["on-accent", "accent"], ["on-message", "message"],
];
const signs: [string, string][] = [
  ...["field-line", "quote-1", "quote-2", "quote-3"].flatMap((name) => ["page", "panel"].map((ground): [string, string] => [name, ground])),
];

describe.each([["light", sets[0]!], ["dark", sets[1]!]])("the colours in %s", (_, css) => {
  const colours = coloursOf(css);
  it.each([...text.map((pair) => [...pair, 4.5] as const), ...signs.map((pair) => [...pair, 3] as const)])("%s on %s has at least %d to 1", (name, ground, least) => {
    expect(contrast(colours.get(name)!, colours.get(ground)!)).toBeGreaterThanOrEqual(least);
  });
});

it("the measure is that of WCAG", () => {
  expect(contrast("ffffff", "000000")).toBeCloseTo(21);
  expect(contrast("777777", "ffffff")).toBeCloseTo(4.48, 2);
});
