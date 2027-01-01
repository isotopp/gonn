import { useLayoutEffect, useRef } from "preact/hooks";
import type { ArticleState } from "../logic/api";
import type { App } from "../logic/app";
import { texts } from "../logic/texts";
import { age, ageInWords, fullDate } from "../logic/time";
import { rowsOfTree, type Tree, type TreeRow } from "../logic/tree";
import { classes } from "../../../shared/views/classes";

/** The thread of the article on the screen, with that article in its place. */
export function TreeView({ app, tree, group }: { app: App; tree: Tree; group: string }) {
  const list = useRef<HTMLUListElement>(null);
  // A long thread scrolls in its box. It begins where the reader is.
  useLayoutEffect(() => {
    const box = list.current!;
    const here = box.querySelector(".is-current");
    if (here) {
      box.scrollTop += here.getBoundingClientRect().top - box.getBoundingClientRect().top - box.clientHeight / 2;
    }
  }, [tree.articles]);
  const now = Date.now();
  return (
    <nav id="older" class="older" aria-label={texts.threadTree}>
      <ul ref={list} class="older-list">
        {rowsOfTree(tree).map((row) => <TreeRowView key={row.article.number} app={app} row={row} group={group} current={row.article.number === tree.at} now={now} />)}
      </ul>
    </nav>
  );
}

function TreeRowView({ app, row: { article, below, folded }, group, current, now }: { app: App; row: TreeRow; group: string; current: boolean; now: number }) {
  const { number, from, date, depth, state } = article;
  const [mark, text] = marks[state];
  const title = (
    <>
      <bdi class="older-author">{from}</bdi>
      <span class="older-age quiet" title={fullDate(date)}>
        <span aria-hidden="true">{age(date, now)}</span>
        <span class="spoken">{ageInWords(date, now)}</span>
      </span>
    </>
  );
  return (
    <li class={classes("older-row", current && "is-current", state === "read" && "is-read")} aria-level={depth + 1}>
      <span class="older-mark" title={text}><span aria-hidden="true">{mark}</span><span class="spoken">{text}</span></span>
      <span class="older-steps" aria-hidden="true">{Array.from({ length: Math.min(depth, mostSteps) }, (_, at) => <span key={at} class="older-step" />)}</span>
      {below === undefined ? <span class="older-fold" /> : (
        <button class="older-fold" aria-expanded={!folded} aria-label={texts.answersBelow(below, from)} title={folded ? texts.unfoldAnswers(below) : texts.foldAnswers(below)} onClick={() => app.toggleFold(number)}>
          {folded ? "[+]" : "[-]"}
        </button>
      )}
      {current
        ? <span class="older-open" aria-current="true">{title}</span>
        : <button class="older-open" onClick={() => app.peek({ group, number })}>{title}</button>}
      {folded && <span class="older-count quiet" aria-hidden="true">{`+${below}`}</span>}
    </li>
  );
}

/** Deeper answers are not indented further. There is no room for more, and a stranger can make a thread as deep as he likes. */
const mostSteps = 30;

const marks: Readonly<Record<ArticleState, readonly [sign: string, text: string]>> = {
  read: ["", texts.wasRead], later: ["◷", texts.keptForLater], unread: ["●", texts.isUnread], selected: ["●", texts.isUnread],
};
