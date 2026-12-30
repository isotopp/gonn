// What a page of the app is. ../pages.ts has the list of them.

import type { ComponentType } from "preact";
import type { Access } from "./api";
import type { App } from "./app";
import { match, type Params } from "./place";

export interface PageProps {
  readonly app: App;
  /** All pages of the app, for a link that is there only if its page is. */
  readonly pages: readonly Page[];
  /** The values in the path, such as `peer` for `/peers/:peer`. */
  readonly params: Params;
  /** The part of the address after the question mark. App.setQuery changes it. */
  readonly query: Params;
}

export interface Page {
  /** The address. A part with a colon stands for any value. */
  readonly path: string;
  /** The heading, and the text in the menu. A page for one thing makes it from the values in the path. */
  readonly title: string | ((params: Params) => string);
  /** The access that its calls need. gonn checks it as well. */
  readonly access: Access;
  /** The chapter of the operators' handbook about it: the name of its file without .md. */
  readonly chapter?: string;
  /** The page in the menu that it belongs to, if its address is not below that. */
  readonly entry?: string;
  readonly view: ComponentType<PageProps>;
}

export function mayOpen(page: Page, access: Access): boolean {
  return access === "full" || page.access === "read-only";
}

/** The pages for the menu: those that the account may open and that are not about one thing. */
export function menuOf(pages: readonly Page[], access: Access): (Page & { readonly title: string })[] {
  return pages.filter((page): page is Page & { title: string } => typeof page.title === "string" && mayOpen(page, access));
}

/** The entry of the menu that a page belongs to: its own, or the nearest one above it, as /spam/rules for /spam/rules/casino and not /spam. */
export function entryOf(menu: readonly Page[], path: string): Page | undefined {
  return menu.filter((page) => page.path === path || (page.path !== "/" && path.startsWith(`${page.path}/`)))
    .sort((a, b) => b.path.length - a.path.length)[0];
}

export function findPage(pages: readonly Page[], path: string): { readonly page: Page; readonly params: Params; readonly title: string } | undefined {
  for (const page of pages) {
    const params = match(page.path, path);
    if (params) {
      return { page, params, title: typeof page.title === "string" ? page.title : page.title(params) };
    }
  }
  return undefined;
}

export function handbookOf(chapter: string | undefined): string {
  return `/handbooks/operator/${chapter ? `handbook/${chapter}` : ""}`;
}
