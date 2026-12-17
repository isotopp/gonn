// The address shows the place behind its #, so the server sees one page only.

export type Place =
  | { readonly screen: "groups" }
  | { readonly screen: "all" }
  | { readonly screen: "group"; readonly group: string };

export function placeOf(hash: string): Place {
  const path = hash.replace(/^#/, "");
  if (path === "/all") {
    return { screen: "all" };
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
      return "#/all";
    case "group":
      return `#/group/${encodeURIComponent(place.group)}`;
  }
}

export function samePlace(a: Place, b: Place): boolean {
  return hashOf(a) === hashOf(b);
}
