import { openSubscription, SubscriptionError, type SubscriptionEditor } from "./subscription";

function element<T extends HTMLElement>(id: string): T {
  const found = document.getElementById(id);
  if (!found) {
    throw new Error(`Missing application element ${id}`);
  }
  return found as T;
}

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
const workspace = element("workspace");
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

let editor: SubscriptionEditor | undefined;
let busy = false;

loginForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  if (signIn.disabled) {
    return;
  }

  signIn.disabled = true;
  status(signInStatus, "Signing in…");
  const peer = peerInput.value.trim();
  const pending = openSubscription(peer, username.value, password.value);
  password.value = "";

  try {
    editor = await pending;
    currentPeer.textContent = peer;
    login.hidden = true;
    session.hidden = false;
    workspace.hidden = false;
    status(signInStatus, "");
    showSubscription();
    setBusy(false);
    requested.focus();
  } catch (error) {
    status(signInStatus, message(error), true);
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
  status(editorStatus, "Saving…");
  try {
    const result = await editor.save(requested.value);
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
  status(editorStatus, "Reloading…");
  try {
    await editor.reload();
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
  if (error instanceof SubscriptionError && error.status === 401) {
    showLogin("Your login is no longer active. Sign in again.");
    return;
  }
  status(editorStatus, message(error), true);
}

function message(error: unknown): string {
  if (error instanceof SubscriptionError) {
    return error.message;
  }
  return "Could not reach the subscription service. Check the connection and try again.";
}

function status(target: HTMLElement, text: string, error = false): void {
  target.textContent = text;
  target.dataset.tone = error ? "error" : "normal";
  target.hidden = text === "";
}
