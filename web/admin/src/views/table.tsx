import type { ComponentChildren } from "preact";
import { useId, useState } from "preact/hooks";
import { classes } from "../../../shared/views/classes";
import { matches } from "../logic/filter";

export interface Column<Row> {
  readonly title: string;
  /** The text of the cell. The filter looks in it. */
  readonly text: (row: Row) => string | number;
  /** What the cell shows instead of its text, such as a link. */
  readonly show?: (row: Row) => ComponentChildren;
  /** Numbers stand at the end of their column. */
  readonly number?: boolean;
  /** A phone has no room for it. What it says there has to be in the first cell. */
  readonly wide?: boolean;
  /** Names that can be long and without a blank. They break, so that the next columns stay in sight. */
  readonly long?: boolean;
}

export interface TableProps<Row> {
  /** What the table is about, for a screen reader. */
  readonly label: string;
  /** The first one names its row. */
  readonly columns: readonly Column<Row>[];
  readonly rows: readonly Row[];
  /** A name for the row that no other row has. */
  readonly rowId: (row: Row) => string | number;
  /** The text without any row. */
  readonly empty: string;
  /** The present filter and what changes it, as from useQuery. Without it, there is no field for it. */
  readonly filter?: readonly [string, (filter: string) => void];
}

/** More rows than this are shown on demand. */
export const shownRows = 200;

export function Table<Row>({ label, columns, rows, rowId, empty, filter }: TableProps<Row>) {
  const id = useId();
  const [shown, setShown] = useState(shownRows);
  const found = filter?.[0] ? rows.filter((row) => matches(filter[0], columns.map(({ text }) => String(text(row))))) : rows;
  return (
    <section class="table" aria-label={label}>
      {filter && (
        <div class="table-filter">
          <label class="table-filter-label" for={id}>Filter</label>
          <input id={id} class="field table-filter-field" type="search" autocomplete="off" autocapitalize="none" spellcheck={false}
            value={filter[0]} onInput={(event) => {
              setShown(shownRows);
              filter[1](event.currentTarget.value);
            }} />
          <span class="table-count quiet" role="status">{filter[0] ? `${found.length} of ${rows.length}` : `${rows.length} in all`}</span>
        </div>
      )}
      {found.length === 0 ? <p class="table-empty quiet">{rows.length === 0 ? empty : "Nothing matches the filter."}</p> : (
        // It scrolls sideways if there is no room, also by keyboard.
        <div class="table-scroll" tabIndex={0} role="group" aria-label={label}>
          <table class="table-rows">
            <thead>
              <tr>{columns.map(({ title, number, wide }) => <th key={title} scope="col" class={classes("table-head", number && "is-number", wide && "is-wide")}>{title}</th>)}</tr>
            </thead>
            <tbody>
              {found.slice(0, shown).map((row) => (
                <tr key={rowId(row)} class="table-row">
                  {columns.map(({ title, text, show, number, wide, long }, at) => {
                    const cell = show ? show(row) : <bdi>{text(row)}</bdi>;
                    const name = classes("table-cell", number && "is-number", wide && "is-wide", long && "is-long");
                    return at === 0 ? <th key={title} scope="row" class={name}>{cell}</th> : <td key={title} class={name}>{cell}</td>;
                  })}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {found.length > shown && (
        <p class="table-more">
          <span class="quiet">The first {shown} of {found.length}</span>
          <button class="button is-framed" onClick={() => setShown(shown + shownRows)}>Show more</button>
        </p>
      )}
    </section>
  );
}
