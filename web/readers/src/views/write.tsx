import { Fragment } from "preact";
import { useLayoutEffect, useRef } from "preact/hooks";
import type { App } from "../logic/app";
import { endOfText } from "../logic/signature";
import { texts } from "../logic/texts";
import { namesOf, type Writing } from "../logic/write";
import { classes } from "../../../shared/views/classes";

/**
 * The form for an answer or a new thread. No single key does anything here.
 * The button to post is in the footer, so Enter in a field does not post.
 * The cursor begins below the text, which is the quotation in an answer, and
 * above the signature.
 */
export function WriteView({ app, writing }: { app: App; writing: Writing }) {
  const form = useRef<HTMLFormElement>(null);
  const text = useRef<HTMLTextAreaElement>(null);
  const { asked, notHere = [], busy, identity } = writing;
  useLayoutEffect(() => {
    const { value } = text.current!;
    const end = endOfText(value);
    text.current!.setSelectionRange(end, end);
    text.current!.scrollTop = text.current!.scrollHeight;
    const first = writing.identity ? "#write-name" : writing.subject === "" ? "#write-subject" : "#write-text";
    form.current!.querySelector<HTMLElement>(first)!.focus();
  }, [writing.key]);
  // "Change" is gone once it was pressed, and so are the fields once gonn has the name.
  useLayoutEffect(() => {
    if (document.activeElement === document.body) {
      form.current!.querySelector<HTMLElement>(identity ? "#write-name" : "#write-text")!.focus();
    }
  }, [!identity]);
  const goesThere = Array.isArray(asked) && namesOf(writing.groups).sort().join() === [...asked].sort().join();
  const own = app.state.session?.postIdentity;
  const moderated = app.moderatedOf(writing.groups);
  return (
    <form ref={form} id="write" class="page write" aria-labelledby="title" aria-busy={busy}
      onKeyDown={(event) => {
        if (event.key === "Enter" && (event.ctrlKey || event.metaKey) && !event.isComposing && !event.repeat) {
          event.preventDefault();
          void app.post();
        }
      }}>
      {identity ? (
        <>
          <label class="write-label" for="write-name">{texts.postName}</label>
          <input id="write-name" class="field write-field" type="text" maxLength={128} autocomplete="name" readOnly={busy} value={identity.name}
            onInput={(event) => app.changeWriting({ identity: { ...identity, name: event.currentTarget.value } })} />
          <label class="write-label" for="write-address">{texts.postAddress}</label>
          <input id="write-address" class="field write-field" type="text" inputMode="email" maxLength={254} autocomplete="email" autocapitalize="none" spellcheck={false} readOnly={busy}
            aria-describedby="write-seen" value={identity.address}
            onInput={(event) => app.changeWriting({ identity: { ...identity, address: event.currentTarget.value } })} />
          <p id="write-seen" class="write-note quiet">{texts.whoSees}</p>
        </>
      ) : own && <p class="write-note quiet"><bdi>{texts.postedAs(own.name, own.address)}</bdi> <button class="button is-framed" type="button" disabled={busy} onClick={() => app.changeWriting({ identity: own })}>{texts.change}</button></p>}
      <label class="write-label" for="write-groups">{texts.writeGroups}</label>
      <input id="write-groups" class="field write-field" type="text" autocomplete="off" autocapitalize="none" spellcheck={false} readOnly={busy} aria-describedby="write-groups-notes"
        value={writing.groups} onInput={(event) => app.changeWriting({ groups: event.currentTarget.value })} />
      <div id="write-groups-notes" class="write-notes" role="status">
        {asked && <p class="write-note is-warning">{asked === "poster" ? texts.askedMail : <><WithNames text={texts.askedElsewhere} names={asked} />{goesThere && ` ${texts.answerGoesThere}`}</>}</p>}
        {notHere.length > 0 && <p class="write-note quiet"><WithNames text={texts.notHere} names={notHere} /></p>}
        {moderated.length > 0 && <p class="write-note quiet"><WithNames text={texts.moderatedGroup} names={moderated} /></p>}
      </div>
      <label class="write-label" for="write-subject">{texts.writeSubject}</label>
      <input id="write-subject" class="field write-field" type="text" maxLength={500} autocomplete="off" readOnly={busy}
        value={writing.subject} onInput={(event) => app.changeWriting({ subject: event.currentTarget.value })} />
      <label class="write-label" for="write-text">{texts.writeText}</label>
      <textarea ref={text} id="write-text" class={classes("field write-field write-text", app.state.settings["fixed-width"] === true && "is-fixed-width")} dir="auto" readOnly={busy}
        value={writing.text} onInput={(event) => app.changeWriting({ text: event.currentTarget.value })} />
      {app.draftLost && <p class="write-note is-warning">{texts.draftNotKept}</p>}
      <p class="error write-error" role="alert">{writing.error}</p>
    </form>
  );
}

/** Strangers made up these names, so each stands for itself, whatever way it is written. */
function WithNames({ text, names }: { text: (names: string) => string; names: readonly string[] }) {
  const [before, after] = text("\0").split("\0");
  return <>{before}{names.map((name, at) => <Fragment key={name}>{at > 0 && ", "}<bdi>{name}</bdi></Fragment>)}{after}</>;
}

/** Leads back to the text that waits. */
export function DraftView({ app }: { app: App }) {
  return (
    <div id="draft" class="draft">
      <p class="draft-text">
        {texts.draftWaits}
        <button class="button is-framed" onClick={() => app.goOnWriting()}>{texts.goOnWriting}</button>
      </p>
    </div>
  );
}
