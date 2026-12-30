import { keepsText, type Keeps } from "../logic/storage";

/** How long a metabuf keeps articles, with what there is to say about that unless it is `short`. */
export function KeepsText({ keeps, short }: { keeps: Keeps; short?: boolean }) {
  const { text, notes } = keepsText(keeps);
  return (
    <>
      <span class="keeps">{text}</span>
      {!short && notes.map((note) => <span key={note} class="keeps-note quiet">{note}</span>)}
    </>
  );
}
