import { describe, expect, it } from "vitest";
import page from "../../dist/readers/v1/index.html?raw";

const assets = import.meta.glob("../../dist/readers/v1/assets/*", { query: "?url" });
const about: Record<string, string> = import.meta.glob(
  ["../../start/index.html", "../../../docs/README.md", "../../../docs/handbook/{05,10,17}-*.md", "../../../docs/reference/{reader,management}-api.md"],
  { query: "?raw", import: "default", eager: true },
);

describe("the committed build", () => {
  it("has the files that its page names, and no others", () => {
    const named = [...page.matchAll(/(?:src|href)="\/readers\/v1\/assets\/([^"]+)"/g)].map(([, name]) => name);
    expect(named.length).toBeGreaterThan(1);
    expect(Object.keys(assets).map((path) => path.split("/").at(-1)).sort()).toEqual(named.sort());
  });

  it("has nothing left of the page that stood here before the newsreader", () => {
    expect(Object.keys(about)).toHaveLength(7);
    for (const text of [page, ...Object.values(about)]) {
      expect(text).not.toMatch(/newsreader is not ready|still to be written|no newsreader app yet|no web page for it/i);
    }
  });
});
