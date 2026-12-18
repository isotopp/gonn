import { describe, expect, it } from "vitest";
import page from "../../../../docs/reader/browser/11-keys.md?raw";
import { commands, commandsOf, keyText, type ScreenName } from "./commands";
import { texts } from "./texts";

const where = "docs/reader/browser/11-keys.md";

/** The heading of each screen with keys in the handbook. The form for writing has none. */
const headings: Record<Exclude<ScreenName, "write">, string> = {
  groups: "My groups",
  all: "Find groups",
  menu: "The menu",
  article: "Reading",
  later: "Kept for later",
  rules: "Rules",
  catchUp: "Catch up",
};
const everywhere = "Everywhere";

/** A row of a table: the keys as the app shows them, and what the key does. */
const row = (keys: readonly string[], label: string) => `${keys.join(", ")} | ${label}`;

/** The rows of the tables below each heading of level 2. */
function tablesOf(markdown: string): Map<string, string[]> {
  const tables = new Map<string, string[]>();
  for (const section of markdown.split(/^## /m).slice(1)) {
    const [heading = "", ...lines] = section.split("\n");
    const rows = lines.filter((line) => line.startsWith("| `")).map((line) => {
      const [, keys = "", label = ""] = line.split("|").map((cell) => cell.trim());
      return row([...keys.matchAll(/`([^`]+)`/g)].map(([, key]) => key!), label);
    });
    tables.set(heading.trim(), rows);
  }
  return tables;
}

/** What the page should list for a screen, with the keys that work at a desk. */
function rowsOf(screen: ScreenName): string[] {
  const rows = commandsOf(screen, true).filter(({ keys }) => keys.length > 0).map(({ keys, label }) => row(keys.map(keyText), label));
  return screen === "menu" ? [row(["a–z", "0–9"], texts.labelsHelp), ...rows] : rows;
}

/** The differences, as the sentences of an error. */
function differences(tables: Map<string, string[]>): string[] {
  const found: string[] = [];
  const common = tables.get(everywhere) ?? [];
  for (const screen of Object.keys(commands) as ScreenName[]) {
    const want = rowsOf(screen);
    if (screen === "write") {
      if (want.length > 0) {
        found.push(`The form for writing has keys now. Give it a table in ${where}, and a heading in this test.`);
      }
      continue;
    }
    const heading = headings[screen];
    const has = tables.get(heading);
    if (!has) {
      found.push(`${where} has no table "## ${heading}" for the screen ${screen}.`);
      continue;
    }
    for (const line of common.filter((line) => !want.includes(line))) {
      found.push(`${where}, "## ${everywhere}": "${line}" does not work in the screen ${screen}. Move it to the screens where it works.`);
    }
    const listed = [...has, ...common];
    for (const line of want.filter((line) => !listed.includes(line))) {
      found.push(`${where}, "## ${heading}": add "${line}", or correct the row that differs.`);
    }
    for (const line of has.filter((line) => !want.includes(line))) {
      found.push(`${where}, "## ${heading}": "${line}" is not a key of the app. Remove or correct it.`);
    }
  }
  return [...new Set(found)];
}

describe("the handbook's page of keys", () => {
  it("lists each key of each screen, with what it does, as the app has them", () => {
    expect(differences(tablesOf(page))).toEqual([]);
  });

  it("finds a key that was added, removed or changed on one side only", () => {
    // The last row of the table for reading, whatever it is.
    const section = page.slice(page.indexOf("## Reading")).split(/\n(?=## )/)[0]!;
    const line = section.split("\n").filter((text) => text.startsWith("| `")).at(-1)!;
    const [, keys = "", label = ""] = line.split("|").map((cell) => cell.trim());
    const was = row([...keys.matchAll(/`([^`]+)`/g)].map(([, key]) => key!), label);
    const at = page.indexOf(line, page.indexOf("## Reading"));
    const edit = (by: string) => page.slice(0, at) + by + page.slice(at + line.length);
    const changed = edit(`| \`Ctrl+Q\` | ${label} |`);
    const removed = edit("").replace(/\n\n(?=\n)/, "\n");
    const added = edit(`${line}\n| \`Ctrl+Q\` | Do a thing the app cannot do |`);
    const lost = page.replace(/^## Catch up[\s\S]*?(?=^## )/m, "");
    const missing = `${where}, "## Reading": add "${was}", or correct the row that differs.`;
    expect(differences(tablesOf(changed))).toEqual([missing, `${where}, "## Reading": "${row(["Ctrl+Q"], label)}" is not a key of the app. Remove or correct it.`]);
    expect(differences(tablesOf(removed))).toEqual([missing]);
    expect(differences(tablesOf(added))).toEqual([`${where}, "## Reading": "${row(["Ctrl+Q"], "Do a thing the app cannot do")}" is not a key of the app. Remove or correct it.`]);
    expect(differences(tablesOf(lost))).toEqual([`${where} has no table "## Catch up" for the screen catchUp.`]);
  });
});
