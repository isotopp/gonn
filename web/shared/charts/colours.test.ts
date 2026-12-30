// The colours of the series, computed: each has contrast to all it is drawn on (WCAG 2.1,
// 3 to 1 for what is no text), and each two can be told apart, also by people with
// protanopia, deuteranopia and tritanopia. The dashes of the lines come on top of that.

import { describe, expect, it } from "vitest";
import theme from "../styles/theme.css?raw";
import css from "./chart.css?raw";
import darkSheet from "./colours-dark.css?raw";
import lightSheet from "./colours.css?raw";

type Colour = readonly [number, number, number];

const linear = (part: number) => (part <= 0.04045 ? part / 12.92 : ((part + 0.055) / 1.055) ** 2.4);
const parts = (hex: string) => [0, 2, 4].map((at) => parseInt(hex.slice(at, at + 2), 16) / 255) as unknown as Colour;
const each = (colour: Colour, change: (part: number, at: number) => number) => colour.map(change) as unknown as Colour;
const luminance = (colour: Colour) => {
  const [red, green, blue] = each(colour, linear);
  return 0.2126 * red + 0.7152 * green + 0.0722 * blue;
};
const contrast = (a: Colour, b: Colour) => {
  const [dark, bright] = [luminance(a), luminance(b)].sort((x, y) => x - y);
  return (bright! + 0.05) / (dark! + 0.05);
};

/** What people without one kind of cones see: Machado, Oliveira and Fernandes, 2009, for linear light. */
const views: Record<string, readonly Colour[]> = {
  "all colours": [[1, 0, 0], [0, 1, 0], [0, 0, 1]],
  protanopia: [[0.152286, 1.052583, -0.204868], [0.114503, 0.786281, 0.099216], [-0.003882, -0.048116, 1.051998]],
  deuteranopia: [[0.367322, 0.860646, -0.227968], [0.280085, 0.672501, 0.047413], [-0.01182, 0.04294, 0.968881]],
  tritanopia: [[1.255528, -0.076749, -0.178779], [-0.078411, 0.930809, 0.147602], [0.004733, 0.691367, 0.3039]],
};

/** A place in Oklab, where distances are about those that people see. */
function seen(colour: Colour, view: readonly Colour[]): Colour {
  const light = each(colour, linear);
  const [r, g, b] = view.map((row) => Math.min(1, Math.max(0, row[0] * light[0] + row[1] * light[1] + row[2] * light[2]))) as unknown as Colour;
  const [l, m, s] = [
    Math.cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b),
    Math.cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b),
    Math.cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b),
  ];
  return [
    0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s,
    1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s,
    0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s,
  ];
}
const distance = (a: Colour, b: Colour, view: readonly Colour[]) => {
  const [x, y] = [seen(a, view), seen(b, view)];
  return 100 * Math.hypot(x[0] - y[0], x[1] - y[1], x[2] - y[2]);
};

const valuesOf = (sheet: string, name: RegExp) => new Map([...sheet.matchAll(new RegExp(`(${name.source}):[^;]*?#([0-9a-f]{6})\\b`, "g"))].map(([, name, value]) => [name!, parts(value!)]));
const [themeLight, themeDark] = theme.split("@media (prefers-color-scheme: dark)");
const opacity = Number(/\.chart-area \{[^}]*fill-opacity: ([0-9.]+)/.exec(css)?.[1]);

describe.each([["light", lightSheet, themeLight!], ["dark", darkSheet, themeDark!]])("in %s", (_, sheet, page) => {
  const series = [...valuesOf(sheet, /--chart-[1-9]/)];
  const grounds = valuesOf(page, /--color-(?:panel|page|hover)/);
  const pairs = series.flatMap(([a, x], at) => series.slice(at + 1).map(([b, y]) => [`${a} and ${b}`, x, y] as const));

  it("there are five colours", () => expect(series.map(([name]) => name)).toEqual([1, 2, 3, 4, 5].map((at) => `--chart-${at}`)));

  it.each(series)("%s can be seen on the page and on each area", (_, colour) => {
    expect(grounds.size).toBe(3);
    const panel = grounds.get("--color-panel")!;
    const areas = series.map(([, area]) => each(panel, (part, at) => part * (1 - opacity) + area[at]! * opacity));
    for (const ground of [...grounds.values(), ...areas]) {
      expect(contrast(colour, ground)).toBeGreaterThanOrEqual(3);
    }
  });

  it.each(pairs)("%s can be told apart", (_, a, b) => {
    expect(distance(a, b, views["all colours"]!)).toBeGreaterThan(15);
    for (const view of ["protanopia", "deuteranopia", "tritanopia"]) {
      expect(distance(a, b, views[view]!), view).toBeGreaterThan(10);
    }
  });
});

it("the measures are right", () => {
  const [black, white] = [parts("000000"), parts("ffffff")];
  expect(contrast(black, white)).toBeCloseTo(21);
  expect(distance(black, white, views["all colours"]!)).toBeCloseTo(100, 0);
  // A red and a green of the same brightness, the well-known trap.
  const [red, green] = [parts("c04040"), parts("4f7f1f")];
  expect(distance(red, green, views["all colours"]!)).toBeGreaterThan(20);
  expect(distance(red, green, views.deuteranopia!)).toBeLessThan(8);
});

it("the rules have no colour of their own, and each series has another dash", () => {
  const rules = css.replace(/\/\*[\s\S]*?\*\//g, "");
  expect(rules.match(/#[0-9a-f]{3,8}\b|\b(?:rgba?|hsla?|oklch)\(/gi) ?? []).toEqual([]);
  const defined = [...lightSheet.matchAll(/(--chart-[a-z0-9]+):/g)].map(([, name]) => name);
  expect([...rules.matchAll(/var\((--[a-z0-9-]+)\)/g)].map(([, name]) => name).filter((name) => !defined.includes(name))).toEqual([]);
  const dashes = [1, 2, 3, 4, 5].map((at) => new RegExp(`\\.chart-line\\.is-${at} \\{[^}]*?(?:stroke-dasharray: ([^;]*);|\\})`).exec(rules)?.[1] ?? "none");
  expect(new Set(dashes).size).toBe(5);
});
