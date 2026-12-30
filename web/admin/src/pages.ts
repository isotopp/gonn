// All pages of the app, in the order of the menu. A new one is entered here, and nowhere
// else. The menu has it for the accounts that may open it.

import type { Page } from "./logic/pages";
import { JobsPage } from "./pages/jobs";
import { Journal } from "./pages/journal";
import { Overview } from "./pages/overview";

export const pages: readonly Page[] = [
  { path: "/", title: "Overview", access: "read-only", chapter: "11-monitoring", view: Overview },
  { path: "/jobs", title: "Jobs", access: "full", chapter: "12-maintenance", view: JobsPage },
  { path: "/journal", title: "Journal", access: "full", chapter: "15-security", view: Journal },
];
