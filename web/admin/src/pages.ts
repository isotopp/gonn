// All pages of the app, in the order of the menu. A new one is entered here, and nowhere
// else. The menu has it for the accounts that may open it.

import type { Page } from "./logic/pages";
import { ControlMessagePage } from "./pages/control-message";
import { ControlMessagesPage } from "./pages/control-messages";
import { Overview } from "./pages/overview";

export const pages: readonly Page[] = [
  { path: "/", title: "Overview", access: "read-only", chapter: "11-monitoring", view: Overview },
  { path: "/control-messages", title: "Control messages", access: "full", chapter: "07-groups", view: ControlMessagesPage },
  { path: "/control-messages/:id", title: () => "Control message", access: "full", chapter: "07-groups", view: ControlMessagePage },
];
