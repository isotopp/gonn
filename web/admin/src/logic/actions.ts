// The words for the actions in the journal and in jobs, by what they are about. The names are those
// of internal/control/actions.go, and a test finds one that has no words here. The words
// say what was to be done, since an action can fail.

export interface Area {
  readonly title: string;
  readonly actions: Readonly<Record<string, string>>;
}

export const areas: readonly Area[] = [
  { title: "Site", actions: {
    "config.set": "Change a setting",
    "reload": "Read the files again",
    "motd.set": "Set the message of the day",
    "motd.clear": "Clear the message of the day",
    "search.rebuild": "Begin a new header file for searches",
    "mail.check": "Check the mail server",
  } },
  { title: "Admins", actions: {
    "admin.add": "Add an admin",
    "admin.access": "Change an admin's access",
    "admin.rotate": "Change an admin's password",
    "admin.enable": "Enable an admin",
    "admin.disable": "Disable an admin",
    "admin.remove": "Remove an admin",
  } },
  { title: "Readers", actions: {
    "user.add": "Add a reader",
    "user.groups": "Change a reader's groups",
    "user.moderates": "Change what a reader moderates",
    "user.limit": "Change a reader's limits for posts",
    "user.rotate": "Change a reader's password",
    "user.enable": "Enable a reader",
    "user.disable": "Disable a reader",
    "user.remove": "Remove a reader",
  } },
  { title: "Peers", actions: {
    "peer.pause": "Pause a peer",
    "peer.resume": "Resume a peer",
    "peer.spam": "Change what the spam filter does with a peer",
    "peer.purge": "Discard a peer's queue",
    "peer.remove": "Remove a peer",
    "peer.inbound.set": "Set up feed from a peer",
    "peer.inbound.remove": "End feed from a peer",
    "peer.outbound.set": "Set up feed to a peer",
    "peer.outbound.remove": "End feed to a peer",
    "peer.legacy.inbound.set": "Set up feed from a peer without a login",
    "peer.legacy.inbound.remove": "End feed from a peer without a login",
    "peer.legacy.outbound.set": "Set up feed to a peer without a login",
    "peer.legacy.outbound.remove": "End feed to a peer without a login",
    "peer.subscription.limit": "Change the groups allowed to a peer",
    "peer.subscription.request": "Change the groups a peer wants",
    "peer.user.add": "Add a peer's web login",
    "peer.user.rotate": "Change a peer's web password",
    "peer.user.remove": "Remove a peer's web login",
  } },
  { title: "Groups", actions: {
    "group.add": "Add a group",
    "group.describe": "Describe a group",
    "group.moderate": "Change a group's moderation",
    "group.remove": "Remove a group",
    "group.apply": "Change many groups",
    "group.unknown.create": "Create unknown groups",
    "group.unknown.create-like": "Create unknown groups of a hierarchy",
    "group.unknown.junk": "Put unknown groups on the junk list",
    "group.junk.add": "Add patterns to the junk list",
    "group.junk.remove": "Remove patterns from the junk list",
    "group.junk.enable": "Turn the group junk on",
    "group.junk.disable": "Turn the group junk off",
    "moderators.set": "Set the list of moderators",
    "moderators.clear": "Clear the list of moderators",
  } },
  { title: "Control messages", actions: {
    "controlmsg.approve": "Approve a control message",
    "controlmsg.apply-checkgroups": "Apply a checkgroups",
    "controlmsg.applied": "Mark a control message as applied",
    "controlmsg.ignore": "Dismiss a control message",
    "controlmsg.forget": "Forget the applied checkgroups",
    "controlkey.import": "Import a key",
    "controlkey.pattern": "Change the groups of a key",
    "controlkey.enable": "Enable a key",
    "controlkey.disable": "Disable a key",
    "controlkey.remove": "Remove a key",
    "controlkey.defaults": "Install the default keys",
    "controlkey.refresh": "Fetch the published keys again",
  } },
  { title: "Spam filter", actions: {
    "spam.drop": "Set the spam filter to drop",
    "spam.rule.add": "Add a spam rule",
    "spam.rule.set": "Change a spam rule",
    "spam.rule.remove": "Remove spam rules",
  } },
  { title: "Storage", actions: {
    "storage.sync": "Activate the planned storage",
    "storage.discard": "Drop the planned storage",
    "storage.buffer.add": "Plan a new buffer",
    "storage.buffer.retire": "Retire a buffer",
    "storage.buffer.drain": "Drain a buffer",
    "storage.buffer.remove": "Delete a buffer",
    "storage.buffer.autoremove": "Delete a buffer as soon as it is ready",
    "storage.buffer.cleanup": "Delete all buffers that are ready",
    "storage.metabuf.add": "Plan a new metabuf",
    "storage.metabuf.remove": "Plan to remove a metabuf",
    "storage.rule.set": "Plan a storage rule",
    "storage.rule.remove": "Plan to remove a storage rule",
    "operator.expire": "Run expiry",
    "storage.check": "Check the stores",
  } },
];

/** Actions that change nothing, and so are not in the journal, but take long enough to be jobs. */
export const checks: Readonly<Record<string, string>> = {
  "spam.rule.try": "Try a spam rule",
};

/** What entries about logins say. These are no actions of gonn. */
export const logins: Readonly<Record<string, string>> = {
  "login": "Log in",
  "logout": "Log out",
  "login.limit": "More logins today, not listed",
  "login.failed": "Failed logins",
  "session.end": "End the sessions",
};

/** What a job counts, as one and as many: how far it is, and its results. Without an entry, these are plain numbers. */
export const counted: Readonly<Record<string, { readonly done: readonly [string, string]; readonly results: readonly [string, string] }>> = {
  "spam.rule.try": { done: ["article", "articles"], results: ["hit", "hits"] },
};

const words = new Map([...areas.flatMap(({ actions }) => Object.entries(actions)), ...Object.entries(checks), ...Object.entries(logins)]);

/** What an action does, or undefined for one that has no words here. */
export function wordsFor(action: string): string | undefined {
  return words.get(action);
}

/** What a job does, such as "Drain a buffer: b1". It has names from gonn, so it must be shown as text. */
export function jobTitle({ kind, about }: { readonly kind: string; readonly about: readonly string[] }): string {
  const name = wordsFor(kind) ?? kind;
  return about.length > 0 ? `${name}: ${about.join(", ")}` : name;
}
