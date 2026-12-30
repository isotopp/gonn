import { createContext, type ComponentChildren } from "preact";
import { useContext } from "preact/hooks";
import type { Page } from "../logic/pages";
import { addressOf, type Params } from "../logic/place";

/** All pages that there are. */
export const Pages = createContext<readonly Page[]>([]);

/** A link to a page, such as `/peers/:peer`, or only its text as long as there is no such page. */
export function PageLink({ to, params, query, children }: { to: string; params?: Params; query?: Params; children: ComponentChildren }) {
  const text = <bdi>{children}</bdi>;
  return useContext(Pages).some(({ path }) => path === to) ? <a class="link" href={addressOf(to, params, query)}>{text}</a> : text;
}
