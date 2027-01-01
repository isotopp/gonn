import { useLayoutEffect, useRef } from "preact/hooks";
import type { ArticleState } from "../logic/api";
import type { App } from "../logic/app";
import { texts } from "../logic/texts";
import { age, ageInWords, fullDate } from "../logic/time";
import { rowsOfTree, type Tree, type TreeRow } from "../logic/tree";
import { classes } from "../../../shared/views/classes";

/** The thread of the article on the screen, with that article in its place. */
export function TreeView({ app, tree }: { app: App; tree: Tree }) {
  const list = useRef<HTMLUListElement>(null);
  // A long thread scrolls in its box, to where the reader is. It stays if he sees that.
  useLayoutEffect(() => {
    const box = list.current!;
    const here = box.querySelector(".is-current");
    if (here) {
      const [row, all] = [here.getBoundingClientRect(), box.getBoundingClientRect()];
      if (row.top < all.top || row.bottom > all.bottom) {
        box.scrollTop += row.top - all.top - box.clientHeight / 2;
      }
    }
  }, [tree.group, tree.at]);
  const now = Date.now();
  return (
    <nav id="older" class="older" aria-label={texts.threadTree}>
      <ul ref={list} class="older-list">
        {rowsOfTree(tree).map((row) => <TreeRowView key={row.article.number} app={app} row={row} current={row.article.number === tree.at} now={now} />)}
      </ul>
    </nav>
  );
}

function TreeRowView({ app, row: { article, below, folded }, current, now }: { app: App; row: TreeRow; current: boolean; now: number }) {
  const { number, from, date, depth, state } = article;
  const [mark, text] = marks[state];
  // All of the line right of the square is one button.
  const line = (
    <>
      <span class="older-mark" title={text}><span aria-hidden="true">{mark}</span><span class="spoken">{text}</span></span>
      <span class="older-steps" aria-hidden="true">{Array.from({ length: Math.min(depth, mostSteps) }, (_, at) => <span key={at} class="older-step" />)}</span>
      <bdi class="older-author">{from}</bdi>
      {folded && <span class="older-count quiet" aria-hidden="true">{`+${below}`}</span>}
      <span class="older-age quiet" title={fullDate(date)}>
        <span aria-hidden="true">{age(date, now)}</span>
        <span class="spoken">{ageInWords(date, now)}</span>
      </span>
    </>
  );
  return (
    <li class={classes("older-row", current && "is-current", state === "read" && "is-read")} aria-level={depth + 1}>
      {below === undefined ? <span class="older-fold" /> : (
        <button class="older-fold" aria-expanded={!folded} aria-label={texts.answersBelow(below, from)} title={folded ? texts.unfoldAnswers(below) : texts.foldAnswers(below)} onClick={() => app.toggleFold(number)}>
          <span class="older-box">{folded ? "+" : "−"}</span>
        </button>
      )}
      {current
        ? <span class="older-open" aria-current="true">{line}</span>
        : <button class="older-open" onClick={() => app.readInTree(number)}>{line}</button>}
    </li>
  );
}

/** Deeper answers are not indented further. There is no room for more, and a stranger can make a thread as deep as he likes. */
const mostSteps = 30;

const marks: Readonly<Record<ArticleState, readonly [sign: string, text: string]>> = {
  read: ["", texts.wasRead], later: ["◷", texts.keptForLater], unread: ["●", texts.isUnread], selected: ["●", texts.isUnread],
};
