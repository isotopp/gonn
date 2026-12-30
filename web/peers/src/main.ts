import { connect, errorMessage, RequestError, type Send } from "./connection";
import { element, status, working } from "./dom";
import { readStatistics } from "./statistics";
import { statisticsView } from "./statistics-view";
import { openSubscription, type SubscriptionEditor } from "./subscription";

const login = element("login");
const loginForm = element<HTMLFormElement>("login-form");
const peerInput = element<HTMLInputElement>("peer");
const username = element<HTMLInputElement>("username");
const password = element<HTMLInputElement>("password");
const signIn = element<HTMLButtonElement>("sign-in");
const signInStatus = element("sign-in-status");
const session = element("session");
const currentPeer = element("current-peer");
const signOut = element<HTMLButtonElement>("sign-out");
const title = element("title");
const views = element("views");
const workspace = element("workspace");
const statistics = element("statistics");
const showWorkspace = element<HTMLButtonElement>("show-subscription");
const showStatistics = element<HTMLButtonElement>("show-statistics");
const editorForm = element<HTMLFormElement>("subscription-form");
const requested = element<HTMLTextAreaElement>("requested");
const allowed = element("allowed");
const activeRequest = element("active-request");
const effectiveGroups = element("effective-groups");
const noEffectiveGroups = element("no-effective-groups");
const save = element<HTMLButtonElement>("save-subscription");
const reload = element<HTMLButtonElement>("reload-subscription");
const conflict = element("conflict");
const editorStatus = element("editor-status");

let send: Send | undefined;
let editor: SubscriptionEditor | undefined;
let busy = false;

const numbers = statisticsView((period, signal) => readStatistics(send!, period, signal), loginEnded);

loginForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  if (signIn.disabled) {
    return;
  }

  signIn.disabled = true;
  const peer = peerInput.value.trim();
  const secret = password.value;
  password.value = "";

  try {
    const connection = connect(peer, username.value, secret);
    editor = await working(signInStatus, "Signing in…", openSubscription(connection));
    send = connection;
    currentPeer.textContent = peer;
    login.hidden = true;
    session.hidden = false;
    show(workspace);
    status(signInStatus, "");
    showSubscription();
    setBusy(false);
    requested.focus();
  } catch (error) {
    status(signInStatus, errorMessage(error), true);
  } finally {
    signIn.disabled = false;
  }
});

editorForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  if (!editor || editor.conflict || busy) {
    return;
  }

  setBusy(true);
  try {
    const result = await working(editorStatus, "Saving…", editor.save(requested.value));
    if (result === "conflict") {
      conflict.hidden = false;
      status(editorStatus, "");
      reload.disabled = false;
      reload.focus();
    } else {
      showSubscription();
      status(editorStatus, "Subscription saved.");
    }
  } catch (error) {
    editorError(error);
  } finally {
    setBusy(false);
  }
});

reload.addEventListener("click", async () => {
  if (!editor || busy) {
    return;
  }
  setBusy(true);
  try {
    await working(editorStatus, "Reloading…", editor.reload());
    showSubscription();
    status(editorStatus, "Current subscription loaded.");
    requested.focus();
  } catch (error) {
    editorError(error);
  } finally {
    setBusy(false);
  }
});

signOut.addEventListener("click", () => showLogin());

showWorkspace.addEventListener("click", () => show(workspace));
showStatistics.addEventListener("click", () => {
  show(statistics);
  void numbers.open();
});

/** Shows one of the two views. What was typed in the other one stays. */
function show(view: HTMLElement): void {
  views.hidden = false;
  for (const [button, target, name] of [[showWorkspace, workspace, "Peer subscriptions"], [showStatistics, statistics, "Feed statistics"]] as const) {
    const chosen = target === view;
    target.hidden = !chosen;
    button.setAttribute("aria-pressed", String(chosen));
    if (chosen) {
      title.textContent = name;
      document.title = `${name} · gonn`;
    }
  }
}

function showSubscription(): void {
  if (!editor) {
    return;
  }
  const view = editor.view;
  requested.value = view.requested;
  allowed.textContent = displayPatterns(view.effective.allowed);
  activeRequest.hidden = view.requested === view.effective.requested;
  activeRequest.textContent = activeRequest.hidden ? "" : `Active request uses ${displayPatterns(view.effective.requested)}.`;
  const items = document.createDocumentFragment();
  for (const name of view.effectiveGroups) {
    const item = document.createElement("li");
    item.textContent = name;
    items.append(item);
  }
  effectiveGroups.replaceChildren(items);
  effectiveGroups.hidden = view.effectiveGroups.length === 0;
  noEffectiveGroups.hidden = !effectiveGroups.hidden;
  conflict.hidden = !editor.conflict;
}

function displayPatterns(patterns: string): string {
  return patterns.trim() || "No groups selected";
}

function showLogin(note = ""): void {
  numbers.close();
  show(workspace);
  send = undefined;
  editor = undefined;
  currentPeer.textContent = "";
  requested.value = "";
  allowed.textContent = "";
  activeRequest.textContent = "";
  effectiveGroups.replaceChildren();
  peerInput.value = "";
  username.value = "";
  password.value = "";
  workspace.hidden = true;
  views.hidden = true;
  session.hidden = true;
  conflict.hidden = true;
  login.hidden = false;
  status(editorStatus, "");
  status(signInStatus, note, Boolean(note));
  peerInput.focus();
}

function setBusy(value: boolean): void {
  busy = value;
  requested.readOnly = value;
  save.disabled = value || Boolean(editor?.conflict);
  reload.disabled = value;
  signOut.disabled = value;
}

function editorError(error: unknown): void {
  if (!loginEnded(error)) {
    status(editorStatus, errorMessage(error), true);
  }
}

/** Leads back to the login if the server no longer takes it. */
function loginEnded(error: unknown): boolean {
  const ended = error instanceof RequestError && error.status === 401;
  if (ended) {
    showLogin("Your login is no longer active. Sign in again.");
  }
  return ended;
}
