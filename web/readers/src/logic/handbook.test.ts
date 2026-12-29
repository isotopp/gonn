import { describe, expect, it } from "vitest";
import page from "../../../../docs/reader/browser/11-keys.md?raw";
import { commands, commandsOf, keyText, type ScreenName } from "./commands";
import { texts } from "./texts";
import { labels } from "./visit";

/** The other pages on the newsreader, whose tables name keys too. */
const others = import.meta.glob<string>("../../../../docs/reader/browser/*.md", { query: "?raw", import: "default", eager: true });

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
  search: "Search",
  thread: "Whole thread",
};
const everywhere = "Everywhere";

/** A row of a table: the keys as the app shows them, and what the key does. */
const row = (keys: readonly string[], label: string) => `${keys.join(", ")} | ${label}`;

/** The labels of the menu as runs, such as "a–z" and "0–9". */
function runsOf(alphabet: string): string[] {
  const runs: string[] = [];
  let first = 0;
  for (let at = 1; at <= alphabet.length; at++) {
    if (at === alphabet.length || alphabet.charCodeAt(at) !== alphabet.charCodeAt(at - 1) + 1) {
      runs.push(at - first > 1 ? `${alphabet[first]}–${alphabet[at - 1]}` : alphabet[first]!);
      first = at;
    }
  }
  return runs;
}

/** The rows of the tables in the page, and what is wrong with their form. */
interface Tables {
  rows: Map<string, string[]>;
  faults: string[];
}

/** The rows of the tables below each heading of level 2. A row of keys has keys in backticks, and nothing else, in its first cell, and one cell more. */
function tablesOf(markdown: string): Tables {
  const rows = new Map<string, string[]>();
  const faults: string[] = [];
  const lines = markdown.split("\n");
  let heading = "";
  for (const [at, line] of lines.entries()) {
    if (line.startsWith("## ")) {
      heading = line.slice(3).trim();
      if (rows.has(heading)) {
        faults.push(`${where}:${at + 1}: the heading "## ${heading}" is there twice.`);
      }
      rows.set(heading, []);
      continue;
    }
    const isHead = lines[at + 1]?.startsWith("|---") === true;
    if (!heading || !line.startsWith("|") || line.startsWith("|---") || isHead) {
      continue;
    }
    const cells = line.split("|").slice(1, -1).map((cell) => cell.trim());
    const [keys = "", label = ""] = cells;
    if (cells.length !== 2 || !/^`[^`]+`(?:, `[^`]+`)*$/.test(keys)) {
      faults.push(`${where}:${at + 1}: a row of keys has the keys in backticks, separated by commas, and one cell more: ${line}`);
      continue;
    }
    rows.get(heading)!.push(row([...keys.matchAll(/`([^`]+)`/g)].map(([, key]) => key!), label));
  }
  return { rows, faults };
}

/** What the page should list for a screen, with the keys that work at a desk. */
function rowsOf(screen: ScreenName): string[] {
  const rows = commandsOf(screen, true).filter(({ keys }) => keys.length > 0).map(({ keys, label }) => row(keys.map(keyText), label));
  return screen === "menu" ? [row(runsOf(labels), texts.labelsHelp), ...rows] : rows;
}

/** The differences, as the sentences of an error. */
function differences({ rows: tables, faults }: Tables): string[] {
  const found: string[] = [...faults];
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

/** Each key that the app knows, as it shows it, and the labels of the menu. */
const known = new Set([...(Object.keys(commands) as ScreenName[]).flatMap((screen) => commands[screen].flatMap(({ keys }) => keys.map(keyText))), ...labels]);

/** Signs of the app that are written like keys, and Shift alone, as in "Shift and click". */
const notKeys = new Set(["Shift", "▸", "▾", "⋯", "⊘", "★", "↩"]);

/** The keys in the tables of the other pages that the app does not know. `Shift`+`K` is read as Shift+K. */
function unknownKeys(pages: Record<string, string>): string[] {
  const found: string[] = [];
  for (const [path, markdown] of Object.entries(pages)) {
    if (path.endsWith("/11-keys.md")) {
      continue;
    }
    const name = path.replace(/^(\.\.\/)+/, "");
    for (const [at, line] of markdown.split("\n").entries()) {
      if (!line.startsWith("|")) {
        continue;
      }
      for (const [written] of line.matchAll(/`[^`]+`(?:\+`[^`]+`)*/g)) {
        const key = written.replaceAll("`", "");
        if (!known.has(key) && !notKeys.has(key)) {
          found.push(`${name}:${at + 1}: \`${key}\` is not a key of the app. Correct it, or write it without backticks.`);
        }
      }
    }
  }
  return found;
}

describe("the handbook's page of keys", () => {
  it("lists each key of each screen, with what it does, as the app has them", () => {
    expect(differences(tablesOf(page))).toEqual([]);
  });

  it("finds a row in another form, and a heading twice", () => {
    const at = page.indexOf("\n", page.indexOf("| `", page.indexOf("## Reading"))) + 1;
    const broken = page.slice(0, at) + "| Shift+Q | Quit |\n| `q` | Quit | now |\n" + page.slice(at) + "\n## Reading\n";
    const line = (text: string) => broken.slice(0, broken.indexOf(text)).split("\n").length;
    expect(differences(tablesOf(broken)).slice(0, 3)).toEqual([
      `${where}:${line("| Shift+Q")}: a row of keys has the keys in backticks, separated by commas, and one cell more: | Shift+Q | Quit |`,
      `${where}:${line("| `q` | Quit | now")}: a row of keys has the keys in backticks, separated by commas, and one cell more: | \`q\` | Quit | now |`,
      `${where}:${broken.split("\n").length - 1}: the heading "## Reading" is there twice.`,
    ]);
  });

  it("finds a key in the tables of the other pages that the app does not know", () => {
    expect(Object.keys(others).length).toBeGreaterThan(10);
    expect(unknownKeys(others)).toEqual([]);
    expect(unknownKeys({ "../../docs/reader/browser/02-x.md": "text `Ctrl+Q`\n| Quit | `Ctrl`+`Q`, or `Shift`+`G` |" })).toEqual([
      "docs/reader/browser/02-x.md:2: `Ctrl+Q` is not a key of the app. Correct it, or write it without backticks.",
    ]);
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
