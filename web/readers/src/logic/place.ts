// The address shows the place behind its #, so the server sees one page only.

export type Place =
  | { readonly screen: "groups" }
  | { readonly screen: "all" }
  | { readonly screen: "later" }
  | { readonly screen: "rules" }
  | { readonly screen: "catchUp" }
  | { readonly screen: "group"; readonly group: string };

export function placeOf(hash: string): Place {
  const path = hash.replace(/^#/, "");
  if (path === "/all" || path === "/later" || path === "/rules") {
    return { screen: path.slice(1) as "all" | "later" | "rules" };
  }
  if (path === "/catch-up") {
    return { screen: "catchUp" };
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
  }
}

export function samePlace(a: Place, b: Place): boolean {
  return hashOf(a) === hashOf(b);
}
