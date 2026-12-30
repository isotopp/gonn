import { expect, it } from "vitest";
import guide from "../../THEMING.md?raw";
import controls from "../../../shared/styles/controls.css?raw";
import theme from "../../../shared/styles/theme.css?raw";
import own from "./app.css?raw";

const app = controls + own;
const sources = Object.values(import.meta.glob<string>(["../**/*.tsx", "../../../shared/views/*.tsx"], { query: "?raw", import: "default", eager: true })).join("\n");
const html = Object.values(import.meta.glob<string>("../../index.html", { query: "?raw", import: "default", eager: true })).join("\n");
const without = (css: string) => css.replace(/\/\*[\s\S]*?\*\//g, "");
const unique = (found: Iterable<RegExpMatchArray>) => [...new Set([...found].map((match) => match[1]!))].sort();

it("the guide lists every custom property, and no other", () => {
  const listed = guide.replace(/`--space-1` to `--space-6`/, "`--space-1`, `--space-2`, `--space-3`, `--space-4`, `--space-5`, `--space-6`");
  const defined = unique(without(theme).matchAll(/(--[a-z0-9-]+):/g));
  expect(unique(listed.matchAll(/`(--[a-z0-9-]+)`/g))).toEqual(defined);
});

it("every class and id of the guide is in the app", () => {
  const strings = unique((sources + html).matchAll(/["'`]([^"'`\n]*)["'`]/g)).flatMap((text) => text.split(/\s+/));
  const names = [...guide.matchAll(/`([.#][a-z][a-z0-9.#-]*)`/g)].flatMap((match) => match[1]!.split(/[.#]/).slice(1));
  expect(names.length).toBeGreaterThan(10);
  expect(names.filter((name) => !strings.includes(name))).toEqual([]);
});

it("the guide lists every class of the app", () => {
  const inViews = [...(sources + html).matchAll(/\bclass(?:=|es\(|: )(?:"([^"]*)"|\{classes\(([\s\S]*?)\)\})/g)].flatMap((match) => match[1] ?? [...match[2]!.replace(/=== "[a-z]+"|\["[a-z-]+"\]/g, "").matchAll(/"([a-z][a-z0-9 -]*)"/g)].map((name) => name[1]!));
  const inRules = [...without(app).matchAll(/\.([a-z][a-z0-9-]*)/g)].map((match) => match[1]!);
  const listed = guide.replace("`is-depth-0` to `is-depth-6`", [0, 1, 2, 3, 4, 5, 6].map((depth) => `\`.is-depth-${depth}\``).join()).replace("`.is-level-1` to `.is-level-3`", "`.is-level-1.is-level-2.is-level-3`");
  const names = new Set([...listed.matchAll(/`([.#][a-z][a-z0-9.#-]*)`/g)].flatMap((match) => [...match[1]!.matchAll(/\.([a-z0-9-]+)/g)].map((name) => name[1]!)));
  expect(inViews.length).toBeGreaterThan(100);
  expect([...new Set([...inViews.flatMap((text) => text.split(" ")), ...inRules])].filter((name) => name && !names.has(name)).sort()).toEqual([]);
});
