import type { ComponentChildren } from "preact";
import type { DropPlan } from "../logic/spam";

/**
 * What to know before a check or a rule drops articles, in the same words for both: who is
 * not told, and what becomes of the copies. `children` stand between the two. `posts` says
 * that it looks at what readers post too.
 */
export function DropNotes({ plan: { question, no_copies }, posts, children }: { plan: DropPlan; posts: boolean; children?: ComponentChildren }) {
  return (
    <>
      <p class="checks-line">
        <strong>The peers and the authors of dropped articles are not told.</strong> Nobody but you can notice a mistake, and what was dropped does not come back.
        {posts && " A reader of yours whose post is hit gets an error and keeps the text."}
      </p>
      {children}
      {question ? <BufferQuestion question={question} />
        : <p class="checks-line">{no_copies ? "This site carries a group called spam, so gonn keeps no copies of dropped articles." : "The group spam keeps a copy of each for a while, which only you see."}</p>}
    </>
  );
}

/** What gonn asks before it makes the buffer for the copies. */
export const BufferQuestion = ({ question }: { question: string }) => <p class="checks-line"><strong>{question}?</strong> If you cancel, nothing changes.</p>;
