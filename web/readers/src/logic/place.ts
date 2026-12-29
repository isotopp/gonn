// The address shows the place behind its #, so the server sees one page only.
// The words of a search are there too: a reload and the browser's back button
// find them, and neither gonn's log nor another site ever gets them. Only the
// history of the browser has them.

import type { GroupNumber } from "./api";
import { queryFields, queryOf, type Query } from "./query";

export type Place =
  | { readonly screen: "groups" }
  | { readonly screen: "all" }
  | { readonly screen: "later" }
  | { readonly screen: "rules" }
  | { readonly screen: "catchUp" }
  | { readonly screen: "group"; readonly group: string }
  /** A search, perhaps with the thread of a hit over it, and perhaps with an article of either open. */
  | { readonly screen: "search"; readonly query: Query; readonly thread?: GroupNumber; readonly open?: GroupNumber };

export function placeOf(hash: string): Place {
  const path = hash.replace(/^#/, "");
  if (path === "/all" || path === "/later" || path === "/rules") {
    return { screen: path.slice(1) as "all" | "later" | "rules" };
  }
  if (path === "/catch-up") {
    return { screen: "catchUp" };
  }
  if (path === "/search" || path.startsWith("/search?")) {
    const given = new URLSearchParams(path.slice("/search?".length));
    const [thread, open] = [articleOf(given.get("thread")), articleOf(given.get("article"))];
    return { screen: "search", query: queryOf(given), ...(thread ? { thread } : {}), ...(open ? { open } : {}) };
  }
  if (path.startsWith("/group/")) {
    try {
      const group = decodeURIComponent(path.slice("/group/".length));
      if (group !== "") {
        return { screen: "group", group };
      }
    } catch {
      // A broken escape names no group.
    }
  }
  return { screen: "groups" };
}

/** An article is written as its group and its number there, such as `local.talk/3`. */
function articleOf(text: string | null): GroupNumber | undefined {
  const [, group, digits] = /^(.+)\/([1-9]\d{0,14})$/.exec(text ?? "") ?? [];
  return group === undefined ? undefined : { group, number: Number(digits) };
}

export function hashOf(place: Place): string {
  switch (place.screen) {
    case "groups":
      return "#/";
    case "all":
    case "later":
    case "rules":
      return `#/${place.screen}`;
    case "catchUp":
      return "#/catch-up";
    case "group":
      return `#/group/${encodeURIComponent(place.group)}`;
    case "search": {
      const { query, thread, open } = place;
      const given: [string, string][] = queryFields.map((field) => [field, query[field]]);
      given.push(["thread", thread ? `${thread.group}/${thread.number}` : ""], ["article", open ? `${open.group}/${open.number}` : ""]);
      const options = `${new URLSearchParams(given.filter(([, value]) => value !== ""))}`;
      return `#/search${options && `?${options}`}`;
    }
  }
}

export function samePlace(a: Place, b: Place): boolean {
  return hashOf(a) === hashOf(b);
}
