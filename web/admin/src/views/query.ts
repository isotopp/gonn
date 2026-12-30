import type { App } from "../logic/app";

/** A field of the query in the address, and what changes it: for filters, so that a bookmark has them. */
export function useQuery(app: App, name: string): readonly [string, (value: string) => void] {
  return [app.state.place.query[name] ?? "", (value) => app.setQuery({ [name]: value })];
}
