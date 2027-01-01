import { useState } from "preact/hooks";
import { classes } from "../../../shared/views/classes";
import { Dialog } from "../../../shared/views/dialog";
import type { App, State } from "../logic/app";
import { commandsOf, keyText, shortcutsOf } from "../logic/commands";
import { findGroups } from "../logic/groups";
import { mostLines, signatureOf } from "../logic/signature";
import { texts } from "../logic/texts";
import { PopupView } from "./popup";
import { RuleView } from "./rules";

export function DialogView({ app, state }: { app: App; state: State }) {
  switch (state.dialog) {
    case "help":
      return <HelpView app={app} />;
    case "settings":
      return <SettingsView app={app} state={state} />;
    case "goTo":
      return <GoToView app={app} state={state} />;
    case "logout":
      return <LogoutView app={app} />;
    case "cancel":
      return <CancelView app={app} />;
    case "popup":
      return <PopupView key={JSON.stringify(state.popup)} app={app} />;
    case "rule":
      return state.draft ? <RuleView app={app} draft={state.draft} /> : null;
    case undefined:
      return null;
  }
}

/** Where the handbook for readers is: on the same listener, for every site. */
export const handbook = "/handbooks/reader/";

/** The keys of the screen. Each is a button too, for those who cannot or will not use the key. */
function HelpView({ app }: { app: App }) {
  const close = () => app.closeDialog();
  return (
    <Dialog id="help" title={texts.moreOf[app.screen]} onClose={close}>
      {/* A new tab, so that neither the place nor a text is lost. */}
      <p class="help-handbook">
        <a class="help-link" href={handbook} target="_blank" rel="noopener">{texts.handbook}<span class="spoken">{texts.newTab}</span></a>
      </p>
      <ul class="commands">
        {app.screen === "menu" && app.singleKeys && !app.state.narrow && (
          <li class="command is-label">
            <span class="command-text">{texts.labelsHelp}</span>
            <span class="command-keys"><kbd class="key">a–z</kbd><kbd class="key">0–9</kbd></span>
          </li>
        )}
        {commandsOf(app.screen, app.singleKeys, app.state.narrow).filter(({ id }) => id !== "help").map(({ id, keys, label }) => (
          <li key={id}>
            <button class="command" aria-keyshortcuts={shortcutsOf(keys) || undefined} onClick={() => {
              close();
              app.run(id);
            }}>
              <span class="command-text">{label}</span>
              <span class="command-keys" aria-hidden="true">{keys.map((key) => <kbd key={key} class="key">{keyText(key)}</kbd>)}</span>
            </button>
          </li>
        ))}
      </ul>
    </Dialog>
  );
}

function LogoutView({ app }: { app: App }) {
  return (
    <Dialog id="logout" title={texts.logout} onClose={() => app.closeDialog()}>
      {app.unsent && <p class="dialog-text">{texts.logoutUnsent}</p>}
      {app.hasDraft && <p class="dialog-text">{texts.logoutDraft}</p>}
      <p class="dialog-actions">
        <button class="button is-main" onClick={() => app.closeDialog()}>{texts.stay}</button>
        <button class="button is-framed" onClick={() => void app.logout(true)}>{texts.logoutNow}</button>
      </p>
    </Dialog>
  );
}

function CancelView({ app }: { app: App }) {
  return (
    <Dialog id="cancel" title={texts.cancelTitle} onClose={() => app.closeDialog()}>
      <p class="dialog-text">{texts.cancelText}</p>
      <p class="dialog-actions">
        <button class="button is-main" onClick={() => app.closeDialog()}>{texts.cancelNot}</button>
        <button class="button is-framed" onClick={() => void app.cancelArticle()}>{texts.cancelNow}</button>
      </p>
    </Dialog>
  );
}

function SettingsView({ app, state }: { app: App; state: State }) {
  return (
    <Dialog id="settings" title={texts.settings} onClose={() => app.closeDialog()}>
      <p class="setting">
        <label class="setting-label">
          <input class="setting-box" type="checkbox" aria-describedby="passed-over-help" checked={state.settings["keep-passed-over"] !== true}
            onChange={(event) => app.changeSetting("keep-passed-over", !event.currentTarget.checked)} />
          {texts.settingPassedOver}
        </label>
        <span id="passed-over-help" class="setting-help quiet">{texts.settingPassedOverHelp}</span>
      </p>
      <p class="setting">
        <label class="setting-label">
          <input class="setting-box" type="checkbox" aria-describedby="fixed-width-help" checked={state.settings["fixed-width"] === true}
            onChange={(event) => app.changeSetting("fixed-width", event.currentTarget.checked)} />
          {texts.settingFixedWidth}
        </label>
        <span id="fixed-width-help" class="setting-help quiet">{texts.settingFixedWidthHelp}</span>
      </p>
      <p class="setting">
        <label class="setting-label">
          <input class="setting-box" type="checkbox" aria-describedby="icon-buttons-help" checked={state.settings["icon-buttons"] === true}
            onChange={(event) => app.changeSetting("icon-buttons", event.currentTarget.checked)} />
          {texts.settingIconButtons}
        </label>
        <span id="icon-buttons-help" class="setting-help quiet">{texts.settingIconButtonsHelp}</span>
      </p>
      <p class="setting">
        <label class="setting-label">
          <input class="setting-box" type="checkbox" aria-describedby="single-keys-help" checked={app.singleKeys}
            onChange={(event) => app.changeSetting("single-keys", event.currentTarget.checked)} />
          {texts.settingSingleKeys}
        </label>
        <span id="single-keys-help" class="setting-help quiet">{texts.settingSingleKeysHelp}</span>
      </p>
      <SignatureView app={app} state={state} />
    </Dialog>
  );
}

function SignatureView({ app, state }: { app: App; state: State }) {
  const [text, setText] = useState(signatureOf(state.settings));
  const [error, setError] = useState("");
  return (
    <form class="setting" onSubmit={(event) => {
      event.preventDefault();
      setError(app.changeSignature(text) ?? "");
    }}>
      <label class="setting-name" for="signature">{texts.settingSignature}</label>
      <textarea id="signature" class="field setting-text" rows={mostLines} dir="auto" aria-describedby="signature-help" value={text}
        onInput={(event) => setText(event.currentTarget.value)} />
      <span id="signature-help" class="setting-help quiet">{texts.settingSignatureHelp}</span>
      <p class="error setting-error" role="alert">{error}</p>
      <button class="button is-framed">{texts.signatureSave}</button>
    </form>
  );
}

/** A combo box: the focus stays in the field, and arrows move in the list below. */
function GoToView({ app, state }: { app: App; state: State }) {
  const [query, setQuery] = useState("");
  const [at, setAt] = useState(0);
  const found = findGroups(state.groups?.groups ?? [], query).slice(0, 10);
  const chosen = Math.min(at, found.length - 1);
  const go = (group: string | undefined) => {
    if (group !== undefined) {
      app.closeDialog();
      app.go({ screen: "group", group });
    }
  };
  return (
    <Dialog id="go-to" title={texts.goTo} onClose={() => app.closeDialog()}>
      <label class="filter-label" for="go-to-field">{texts.goToLabel}</label>
      <input
        id="go-to-field" class="field filter" type="text" role="combobox" autocomplete="off" autocapitalize="none" spellcheck={false} autofocus
        aria-expanded={found.length > 0} aria-controls="go-to-list" aria-autocomplete="list"
        aria-activedescendant={found.length > 0 ? `go-to-${chosen}` : undefined}
        value={query}
        onInput={(event) => {
          setQuery(event.currentTarget.value);
          setAt(0);
        }}
        onKeyDown={(event) => {
          const by = { ArrowDown: 1, ArrowUp: -1 }[event.key];
          if (by) {
            event.preventDefault();
            setAt(Math.max(0, Math.min(found.length - 1, chosen + by)));
          } else if (event.key === "Enter" && !event.isComposing) {
            event.preventDefault();
            go(found[chosen]?.name);
          }
        }}
      />
      <ul id="go-to-list" class="options" role="listbox" aria-label={texts.myGroups}>
        {found.map((group, place) => (
          <li key={group.name} id={`go-to-${place}`} class={classes("option", place === chosen && "is-current")} role="option"
            aria-selected={place === chosen} onClick={() => go(group.name)}>
            <bdi class="option-name">{group.name}</bdi>
            <span class="option-count quiet">{group.unread > 0 ? texts.unread(group.unread) : texts.nothingNew}</span>
          </li>
        ))}
      </ul>
      <p class="options-note quiet" role="status">{found.length === 0 ? texts.noMatch : ""}</p>
    </Dialog>
  );
}
