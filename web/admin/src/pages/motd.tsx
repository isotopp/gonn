import { shownToReaders, type SiteText } from "../logic/text";
import type { PageProps } from "../logic/pages";
import { useEdit } from "../views/edit";
import { TextForm, TextPart, type TextWords } from "../views/text";

const words: TextWords = {
  label: "Message", hint: "Plain text, as you want readers to see it. Newsreaders may not wrap a long line, so keep each below 80 characters.",
  none: "There is no message at present.",
  save: "Save the message", saved: "Saved. Readers get it from now on.",
  remove: "Remove the message", question: "Remove the message of the day?", cost: "Readers then see no message. The text is lost.", removed: "Removed. Readers see no message.",
};

/** The message of the day, with what readers see of it. */
export function MotdPage({ app }: PageProps) {
  const edit = useEdit<SiteText>(app, "/motd");
  const { data } = edit.state;
  const text = data && shownToReaders(edit.value("text", data.text));
  return (
    <>
      <p>Readers see this message when they come here, for example before gonn is down for an upgrade.</p>
      <TextForm edit={edit} path="/motd" rows={8} words={words} />
      {text !== undefined && (
        <TextPart title={edit.isTyped && text !== shownToReaders(data!.text) ? "As readers will see it" : "As readers see it"}>
          {text === "" ? <p>Readers see no message.</p> : (
            // As MotdView in web/readers/src/views/app.tsx.
            <div class="notice">
              <div class="notice-text">
                <h3 class="notice-title">Message of the day</h3>
                <bdi>{text}</bdi>
              </div>
            </div>
          )}
          <p class="quiet">The web newsreader shows it above the list of groups until the reader closes it, and again after a change. Other newsreaders show the plain text, if they ask for it at all.</p>
        </TextPart>
      )}
    </>
  );
}
