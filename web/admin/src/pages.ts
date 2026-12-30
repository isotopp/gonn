// All pages of the app, in the order of the menu. A new one is entered here, and nowhere
// else. The menu has it for the accounts that may open it.

import type { Page } from "./logic/pages";
import { Group } from "./pages/group";
import { Groups } from "./pages/groups";
import { Overview } from "./pages/overview";

export const pages: readonly Page[] = [
  { path: "/", title: "Overview", access: "read-only", chapter: "11-monitoring", view: Overview },
  { path: "/groups", title: "Groups", access: "full", chapter: "07-groups", view: Groups },
  { path: "/groups/:group", title: ({ group }) => group!, access: "full", chapter: "07-groups", view: Group },
];
