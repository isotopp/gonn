// The rules for the style sheets and views of both apps.

import { describe, expect, it } from "vitest";
import theme from "./theme.css?raw";

const load = import.meta.glob<string>(["./controls.css", "../../readers/src/styles/app.css", "../../admin/src/styles/*.css"], { query: "?raw", import: "default", eager: true });
const views = import.meta.glob<string>(["../views/*.tsx", "../../{readers,admin}/src/**/*.tsx", "!**/*.test.tsx"], { query: "?raw", import: "default", eager: true });
const without = (css: string) => css.replace(/\/\*[\s\S]*?\*\//g, "");
const names = (found: Iterable<RegExpMatchArray>) => [...new Set([...found].map((match) => match[1]!))].sort();
const defined = names(without(theme).matchAll(/(--[a-z0-9-]+):/g));

it("dark changes every colour", () => {
  const [light, dark] = without(theme).split("@media (prefers-color-scheme: dark)");
  const colours = (css: string) => names(css.matchAll(/(--color-[a-z0-9-]+):/g));
  expect(colours(dark!)).toEqual(colours(light!));
});

it("no view has a style of its own, which the content security policy would refuse, or shows a text as HTML", () => {
  expect(Object.keys(views).length).toBeGreaterThan(15);
  for (const [path, source] of Object.entries(views)) {
    expect(source, path).not.toMatch(/\bstyle=|<style|dangerouslySetInnerHTML|innerHTML/);
  }
});

describe.each(Object.entries(load))("%s", (_, sheet) => {
  const css = without(sheet);
  const selectors = [...css.matchAll(/([^{}]+)\{/g)].map((match) => match[1]!.trim())
    .filter((selector) => !selector.startsWith("@") && !["*, *::before, *::after", "html, body", "body", "[hidden]"].includes(selector))
    .flatMap((selector) => selector.split(/,\s*(?![^(]*\))/));

  it("takes its values from theme.css, which alone has colours and sizes", () => {
    expect(names(css.matchAll(/var\((--[a-z0-9-]+)\)/g)).filter((name) => !defined.includes(name))).toEqual([]);
    const rules = css.replace(/@media[^{]*/g, "");
    expect(rules.match(/#[0-9a-f]{3,8}\b|\b(?:rgba?|hsla?|oklch|color-mix)\(|[0-9](?:px|r?em|ch|pt)\b/gi) ?? []).toEqual([]);
  });

  it("selects by class, and not by id, element, order or depth", () => {
    expect(selectors.filter((selector) => !/^(?:\.|:where\(\.)[^#>+~]*$/.test(selector) || / [a-z]/.test(selector) || /:(?:nth|first|last|only)/.test(selector))).toEqual([]);
  });

  it("has rules that weigh two classes at most, and a state such as :hover is one", () => {
    const weight = (selector: string) => [...selector.replace(/:where\([^)]*\)/g, "").matchAll(/\.|(?<!:):(?!:)/g)].length;
    expect(selectors.filter((selector) => weight(selector) > 2)).toEqual([]);
  });
});
