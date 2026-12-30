// The committed files of the app, as the binary has them.

import { describe, expect, it } from "vitest";
import page from "../../dist/admin/v1/index.html?raw";

const files = import.meta.glob<string>(["../../dist/admin/v1/assets/*"], { query: "?raw", import: "default", eager: true });
const about: Record<string, string> = import.meta.glob(["../../embed.go", "../../../docs/reference/{management-api,site-yaml}.md"], { query: "?raw", import: "default", eager: true });

/** Names in the code of Preact, which nobody loads. */
const names = ["http://www.w3.org/2000/svg", "http://www.w3.org/1999/xhtml", "http://www.w3.org/1998/Math/MathML"];

describe("the committed build", () => {
  it("has the files that its page names, and no others", () => {
    const named = [...page.matchAll(/(?:src|href)="\/admin\/v1\/assets\/([^"]+)"/g)].map(([, name]) => name);
    expect(named.length).toBeGreaterThan(1);
    expect(Object.keys(files).map((path) => path.split("/").at(-1)).sort()).toEqual(named.sort());
  });

  it("keeps to the content security policy default-src 'self'", () => {
    expect(page).not.toMatch(/<style|\bstyle=|\bon\w+=|<script(?![^>]* src="\/admin\/v1\/)[^>]*>|javascript:|<iframe|<base/i);
    for (const [path, text] of Object.entries({ page, ...files })) {
      const rest = names.reduce((text, name) => text.replaceAll(name, ""), text);
      // An address of another host, with or without its scheme, and one that is no address.
      expect(rest.match(/(?:https?|wss?):\/\/[^\s"'`)]*|["'`(=]\/\/[a-z0-9][^\s"'`)]*|\bdata:[a-z]+\/|\bblob:/gi), path).toBeNull();
      expect(rest, path).not.toMatch(/\beval\(|new Function\(|@import/);
    }
  });

  it("has nothing left of the page that stood here before the app", () => {
    expect(Object.keys(about)).toHaveLength(3);
    for (const text of [page, ...Object.values(about)]) {
      expect(text).not.toMatch(/admin app[^.]*not there yet|still to come|placeholder\.js/);
    }
  });
});
