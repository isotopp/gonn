import type { ComponentChildren } from "preact";
import type { App } from "../logic/app";
import { commandsOf, keyText, shortcutsOf, type CommandId } from "../logic/commands";

interface Props {
  app: App;
  id: CommandId;
  class: string;
  children: ComponentChildren;
  elementId?: string;
  expanded?: boolean;
  popup?: "dialog";
  /** The full name, if the text is short for want of room. */
  label?: string;
}

/** A button that does what a key does, and shows the key if it works. A screen reader hears the key apart from the name. */
export function CommandButton({ app, id, class: name, children, elementId, expanded, popup, label }: Props) {
  const { shortcuts, shown } = keysOf(app, id);
  return (
    <button id={elementId} class={name} aria-label={label} aria-keyshortcuts={shortcuts} aria-expanded={expanded} aria-haspopup={popup} onClick={() => app.run(id)}>
      {children}
      {shown}
    </button>
  );
}

export function keysOf(app: App, id: CommandId) {
  const keys = commandsOf(app.screen, app.singleKeys, app.state.narrow).find((command) => command.id === id)?.keys ?? [];
  return {
    shortcuts: shortcutsOf(keys) || undefined,
    shown: keys[0] !== undefined && <kbd class="key" aria-hidden="true">{keyText(keys[0])}</kbd>,
  };
}
