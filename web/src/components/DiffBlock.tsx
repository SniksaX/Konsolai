import * as React from "react";
import { FIRST_LINES, diffLinePrefix, diffRows, firstRows, parseUnifiedDiff } from "../diff";
import type { DiffLine, DiffLineKind } from "../diff";
import { cx } from "../format";
import { CopyButton } from "./CodeBlock";
import "../styles/changes.css";

export interface DiffBlockProps {
  readonly diff: string;
  readonly path: string;
  /** The server already capped the diff; the marker is part of the text. */
  readonly truncated?: boolean;
  /** Original byte size when the server reported one. */
  readonly bytes?: number | null;
  /** The parent shows the name, what happened to the file and the Copy button. */
  readonly bare?: boolean;
  /** Makes each numbered line a target; index is its place in the parsed diff. */
  readonly onLine?: (line: DiffLine, index: number) => void;
  /** Shown right under one line. */
  readonly note?: { readonly index: number; readonly content: React.ReactNode } | null;
}

const LINE_CLASS: Record<DiffLineKind, string> = {
  add: "diff-line--add",
  del: "diff-line--del",
  context: "diff-line--context",
  hunk: "diff-line--hunk",
  meta: "diff-line--meta",
};

function Line({
  index,
  line,
  text,
  target,
  current,
}: {
  readonly index: number;
  readonly line: DiffLine;
  readonly text: string;
  readonly target: boolean;
  /** The one line that Tab reaches; the arrow keys move from there. */
  readonly current: boolean;
}): React.ReactElement {
  const numbers = (
    <>
      <span>{line.old}</span>
      <span>{line.new}</span>
    </>
  );
  return (
    <div className={cx("df-line", LINE_CLASS[line.kind], target && "df-line--target")} data-line={index}>
      {target ? (
        <button
          type="button"
          className="df-num df-num--target"
          tabIndex={current ? 0 : -1}
          aria-label={line.new !== null ? `Note on line ${line.new}` : `Note on removed line ${line.old}`}
        >
          {numbers}
        </button>
      ) : (
        <span className="df-num">{numbers}</span>
      )}
      <span className="df-sign">{diffLinePrefix(line.kind)}</span>
      <span className="df-text">{text}</span>
    </div>
  );
}

const PAGE = 20;

/** DiffBlock renders one unified diff with the old and the new line numbers. */
export function DiffBlock({ diff, path, truncated = false, bytes = null, bare = false, onLine, note = null }: DiffBlockProps): React.ReactElement {
  const safeDiff = typeof diff === "string" ? diff : "";
  const safePath = typeof path === "string" ? path : "file";
  const rows = React.useMemo(() => diffRows(parseUnifiedDiff(safeDiff), safePath, bare), [safeDiff, safePath, bare]);
  const [all, setAll] = React.useState(false);
  const [current, setCurrent] = React.useState<number | null>(null);
  const body = React.useRef<HTMLDivElement>(null);
  // A note under a later line must not disappear in the part that is cut.
  const cut = firstRows(rows, all || (note !== null && rows.findIndex((row) => row.index === note.index) >= FIRST_LINES));
  const targets = onLine === undefined ? [] : cut.rows.filter((row) => row.line.old !== null || row.line.new !== null);
  const reached = targets.some((row) => row.index === current) ? current : targets[0]?.index;

  const onClick = (event: React.MouseEvent<HTMLDivElement>): void => {
    const place = (event.target as HTMLElement).closest<HTMLElement>("[data-line]");
    const row = targets.find((item) => String(item.index) === place?.dataset["line"]);
    // The end of a text selection is no click on a line.
    if (row === undefined || onLine === undefined || window.getSelection()?.isCollapsed === false) {
      return;
    }
    setCurrent(row.index);
    onLine(row.line, row.index);
  };
  const onKeyDown = (event: React.KeyboardEvent<HTMLDivElement>): void => {
    if (!(event.target as HTMLElement).classList.contains("df-num--target") || event.altKey || event.ctrlKey || event.metaKey) {
      return;
    }
    const at = targets.findIndex((row) => row.index === reached);
    const steps: Readonly<Record<string, number>> = {
      ArrowDown: at + 1,
      ArrowUp: at - 1,
      PageDown: at + PAGE,
      PageUp: at - PAGE,
      Home: 0,
      End: targets.length - 1,
    };
    const step = steps[event.key];
    if (step === undefined) {
      return;
    }
    event.preventDefault();
    const next = targets[Math.min(targets.length - 1, Math.max(0, step))];
    if (next !== undefined) {
      setCurrent(next.index);
      body.current?.querySelector<HTMLElement>(`[data-line="${next.index}"] button`)?.focus();
    }
  };

  const marks = onLine !== undefined;
  // The same elements again are cheap for React while a note is typed under one of them.
  const lines = React.useMemo(
    () =>
      cut.rows.map((row) => (
        <Line
          key={row.index}
          index={row.index}
          line={row.line}
          text={row.text}
          target={marks && (row.line.old !== null || row.line.new !== null)}
          current={row.index === reached}
        />
      )),
    [rows, cut.hidden, marks, reached],
  );
  const under = note === null ? -1 : cut.rows.findIndex((row) => row.index === note.index);

  return (
    <div className={cx("df", bare && "df--bare")}>
      {bare ? null : (
        <div className="df__bar">
          <span className="diff__path">{safePath}</span>
          {truncated ? <span className="badge badge--warn">truncated by server</span> : null}
          <CopyButton text={safeDiff} label={`Copy diff for ${safePath}`} />
        </div>
      )}
      {rows.length === 0 ? (
        <p className="df__note">No diff was recorded for this file.</p>
      ) : (
        <div
          ref={body}
          className="df__body"
          role="group"
          aria-label={`Diff for ${safePath}`}
          // With targets the line buttons make it reachable; without them it must take the focus to scroll.
          tabIndex={targets.length > 0 ? -1 : 0}
          onClick={onClick}
          onKeyDown={onKeyDown}
        >
          <div className="df__lines">
            {under < 0 ? lines : lines.slice(0, under + 1)}
            {note !== null && under >= 0 ? <div className="df__under">{note.content}</div> : null}
            {under < 0 ? null : lines.slice(under + 1)}
          </div>
        </div>
      )}
      {cut.hidden > 0 ? (
        <button
          type="button"
          className="button button--small df__more"
          onClick={() => {
            setAll(true);
            // The button goes away, and the focus must not go with it.
            body.current?.focus({ preventScroll: true });
          }}
        >
          Show all {rows.length} lines
        </button>
      ) : null}
      {truncated ? (
        <p className="df__note">
          The server capped this diff{bytes !== null ? ` (${bytes} bytes total)` : ""}; the marker inside the text is the end of
          the stored diff.
        </p>
      ) : null}
    </div>
  );
}
