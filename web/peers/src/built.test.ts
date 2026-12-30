// The committed files of the app, as the binary has them.

import { expect, it } from "vitest";
import page from "../../dist/peers/v1/index.html?raw";
import source from "../index.html?raw";

const files = import.meta.glob<string>(["../../dist/peers/v1/assets/*"], { query: "?raw", import: "default", eager: true });

it("the build is that of this page, with the files that it names", () => {
  const body = (text: string) => /<body>.*<\/main>/s.exec(text)![0];
  expect(body(page)).toBe(body(source));
  const named = [...page.matchAll(/(?:src|href)="\/peers\/v1\/assets\/([^"]+)"/g)].map(([, name]) => name);
  expect(Object.keys(files).map((path) => path.split("/").at(-1)).sort()).toEqual(named.sort());
});

it("the build keeps to the content security policy, and is light only", () => {
  expect(page).not.toMatch(/<style|\bstyle=|\bon\w+=|<script(?![^>]* src="\/peers\/v1\/)[^>]*>/i);
  for (const [path, text] of Object.entries(files)) {
    expect(text.replaceAll("http://www.w3.org/2000/svg", ""), path).not.toMatch(/https?:\/\/|\bdata:[a-z]+\/|prefers-color-scheme|@import/);
  }
});
