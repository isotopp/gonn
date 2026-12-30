// Addresses of views: what is behind the # in the address of the page, such as
// #/peers/news.example?period=day. gonn serves only the page, and never sees them.

export type Params = Readonly<Record<string, string>>;

export interface Place {
  readonly path: string;
  readonly query: Params;
}

export function placeOf(hash: string): Place {
  const [path = "", query = ""] = hash.replace(/^#/, "").split(/\?(.*)/s);
  return { path: path || "/", query: Object.fromEntries(new URLSearchParams(query)) };
}

/** The address of a page, for a link. `pattern` is that of the page, such as `/peers/:peer`. Empty values of the query are left out. */
export function addressOf(pattern: string, params: Params = {}, query: Params = {}): string {
  const path = pattern.replace(/:(\w+)/g, (_, name: string) => encodeURIComponent(params[name] ?? ""));
  return hashOf({ path, query });
}

export function hashOf({ path, query }: Place): string {
  const fields = new URLSearchParams(Object.entries(query).filter(([, value]) => value !== ""));
  return `#${path}${fields.size > 0 ? `?${fields}` : ""}`;
}

/** The values for the names in the pattern, or undefined if the path is not of this pattern. */
export function match(pattern: string, path: string): Params | undefined {
  const [wanted, given] = [pattern.split("/"), path.split("/")];
  if (wanted.length !== given.length) {
    return undefined;
  }
  const params: Record<string, string> = {};
  for (const [at, part] of wanted.entries()) {
    if (part.startsWith(":")) {
      try {
        params[part.slice(1)] = decodeURIComponent(given[at]!);
      } catch {
        return undefined; // Somebody changed the address by hand.
      }
      if (given[at] === "") {
        return undefined;
      }
    } else if (part !== given[at]) {
      return undefined;
    }
  }
  return params;
}
