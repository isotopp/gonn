// All pages of the app, in the order of the menu. A new one is entered here, and nowhere
// else. The menu has it for the accounts that may open it.

import type { Page } from "./logic/pages";
import { ControlKeys } from "./pages/control-keys";
import { CheckgroupsPage } from "./pages/checkgroups";
import { ControlMessagePage } from "./pages/control-message";
import { ControlMessagesPage } from "./pages/control-messages";
import { Group } from "./pages/group";
import { Groups } from "./pages/groups";
import { JobsPage } from "./pages/jobs";
import { Journal } from "./pages/journal";
import { ModeratorsPage } from "./pages/moderators";
import { MotdPage } from "./pages/motd";
import { Overview } from "./pages/overview";
import { MaintenancePage } from "./pages/maintenance";
import { FeedPage, ReadersPage, SearchesPage } from "./pages/metrics";
import { NewPeerPage, PeerSettingsPage } from "./pages/peer-settings";
import { PeerPage, PeersPage } from "./pages/peers";
import { NewReaderPage, ReaderAccountPage, ReaderAccountsPage } from "./pages/readers";
import { SpamPage } from "./pages/spam";
import { SpamChecksPage } from "./pages/spam-checks";
import { SpamArticlePage } from "./pages/spam-article";
import { SpamHitsPage } from "./pages/spam-hits";
import { NewSpamRulePage, SpamRulePage, SpamRulesPage } from "./pages/spam-rules";
import { StoragePage } from "./pages/storage";
import { SettingsPage } from "./pages/settings";
import { JunkListPage } from "./pages/junk";
import { UnknownGroups } from "./pages/unknown";

export const pages: readonly Page[] = [
  { path: "/", title: "Overview", access: "read-only", chapter: "11-monitoring", view: Overview },

  // The metrics. The page of a peer is not in the menu.
  { path: "/feed", title: "Feed", access: "read-only", chapter: "11-monitoring", view: FeedPage },
  { path: "/peers", title: "Peers", access: "read-only", chapter: "08-peers", view: PeersPage },
  { path: "/peers/:peer", title: ({ peer }) => peer!, access: "read-only", chapter: "08-peers", view: PeerPage },
  { path: "/peers/:peer/settings", title: ({ peer }) => `Settings of ${peer}`, access: "full", chapter: "08-peers", view: PeerSettingsPage },
  { path: "/new-peer", title: () => "Add a peer", access: "full", chapter: "08-peers", view: NewPeerPage },
  { path: "/storage", title: "Storage", access: "read-only", chapter: "06-storage", view: StoragePage },
  { path: "/readers", title: "Readers", access: "read-only", chapter: "10-readers", view: ReadersPage },
  { path: "/searches", title: "Searches", access: "read-only", chapter: "12-maintenance", view: SearchesPage },

  { path: "/groups", title: "Groups", access: "full", chapter: "07-groups", view: Groups },
  { path: "/groups/:group", title: ({ group }) => group!, access: "full", chapter: "07-groups", view: Group },
  { path: "/control-messages", title: "Control messages", access: "full", chapter: "07-groups", view: ControlMessagesPage },
  { path: "/control-messages/:id", title: () => "Control message", access: "full", chapter: "07-groups", view: ControlMessagePage },
  { path: "/control-messages/:id/checkgroups", title: () => "Checkgroups", access: "full", chapter: "07-groups", view: CheckgroupsPage },
  { path: "/unknown", title: "Unknown groups", access: "full", chapter: "07-groups", view: UnknownGroups },
  { path: "/unknown/junk-list", title: () => "The junk list", access: "full", chapter: "07-groups", view: JunkListPage }, // Not in the menu.
  { path: "/control-keys", title: "Control keys", access: "full", chapter: "07-groups", view: ControlKeys },
  { path: "/moderators", title: "Moderators", access: "full", chapter: "10-readers", view: ModeratorsPage },
  { path: "/message", title: "Message of the day", access: "full", chapter: "10-readers", view: MotdPage },

  // Read-only accounts see its numbers. What changes something is on pages of its own.
  { path: "/spam", title: "Spam filter", access: "read-only", chapter: "19-spam-filter", view: SpamPage },
  { path: "/spam/hits", title: "Spam hits", access: "full", chapter: "19-spam-filter", view: SpamHitsPage },
  { path: "/spam/hits/:message", title: () => "Article", access: "full", chapter: "19-spam-filter", view: SpamArticlePage },
  { path: "/spam/rules", title: "Spam rules", access: "full", chapter: "19-spam-filter", view: SpamRulesPage },
  { path: "/spam/rules/:rule", title: ({ rule }) => `Rule ${rule}`, access: "full", chapter: "19-spam-filter", view: SpamRulePage },
  { path: "/spam/new-rule", title: () => "Add a spam rule", access: "full", chapter: "19-spam-filter", entry: "/spam/rules", view: NewSpamRulePage },
  { path: "/spam/checks", title: "Checks and limits", access: "full", chapter: "19-spam-filter", view: SpamChecksPage },

  // The accounts of readers. Read-only accounts have only their metrics, on /readers.
  { path: "/reader-accounts", title: "Reader accounts", access: "full", chapter: "10-readers", view: ReaderAccountsPage },
  { path: "/reader-accounts/:reader", title: ({ reader }) => reader!, access: "full", chapter: "10-readers", view: ReaderAccountPage },
  { path: "/new-reader", title: () => "Add a reader", access: "full", chapter: "10-readers", view: NewReaderPage },

  { path: "/settings", title: "Settings", access: "full", chapter: "05-configuration", view: SettingsPage },
  { path: "/maintenance", title: "Maintenance", access: "full", chapter: "12-maintenance", view: MaintenancePage },
  { path: "/jobs", title: "Jobs", access: "full", chapter: "12-maintenance", view: JobsPage },
  { path: "/journal", title: "Journal", access: "full", chapter: "20-admin-interface", view: Journal },
];
