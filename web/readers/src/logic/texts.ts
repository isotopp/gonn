// All texts of the app, so that another language needs one more file.

export function count(n: number, one: string, many = `${one}s`): string {
  return `${n.toLocaleString("en")} ${n === 1 ? one : many}`;
}

export const texts = {
  appName: "Newsreader",
  starting: "Loading…",

  login: "Log in",
  loginBusy: "Logging in…",
  loginIntro: "Use the name and password of your reader account.",
  loginAgain: "Your session has ended. Log in again to go on where you were.",
  username: "Username",
  password: "Password",
  loginFailed: "The username or password is wrong, or the account is disabled.",
  lockedOut: (seconds: number) =>
    seconds > 0
      ? `Too many failed logins. Try again in ${seconds < 90 ? count(Math.ceil(seconds), "second") : count(Math.ceil(seconds / 60), "minute")}.`
      : "Too many failed logins. Try again later.",
  busy: "The server is busy. Try again in a moment.",
  offline: "No connection to the server. Check your network and try again.",
  logout: "Log out",
  logoutFailed: "You are still logged in, since the server did not answer.",

  motd: "Message of the day",
  close: "Close",
  tryAgain: "Try again",

  groups: "Groups",
  myGroups: "My groups",
  groupsWithNews: (n: number) => (n === 0 ? "Nothing new" : `${count(n, "group")} with news`),
  unread: (n: number) => count(n, "unread article"),
  nothingNew: "nothing new",
  startWith: (group: string) => `Start with ${group}`,
  lookForNews: "Look for news",
  done: "You are done.",
  doneText: "There is nothing new in your groups.",
  moveUp: (group: string) => `Move ${group} up`,
  moveDown: (group: string) => `Move ${group} down`,
  movedTo: (group: string, place: number, of: number) => `${group}, now ${place} of ${of}`,
  unsubscribe: "Unsubscribe",
  unsubscribeFrom: (group: string) => `Unsubscribe from ${group}`,
  unsubscribed: (group: string) => `Unsubscribed from ${group}`,
  subscriptionFailed: (why: string) => `Your groups were not changed. ${why}`,
  groupGone: "One of the groups is not here any more.",

  findGroups: "Find groups",
  filterGroups: "Filter by name or description",
  allGroups: "All groups",
  noGroups: "This account may not see any groups. Ask the operator of the server.",
  noMatch: "No group matches.",
  firstVisit: "Choose the groups you want to read. You can change this at any time.",
  subscribe: "Subscribe",
  subscribed: "Subscribed",
  found: (n: number, shown: number) => (n > shown ? `${count(n, "group")}, the first ${shown} are shown` : count(n, "group")),
  moderated: "moderated",
};
