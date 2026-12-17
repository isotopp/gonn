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
};
