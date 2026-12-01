import * as React from "react";
import type { CommandRun, ResultItem, ResultTable } from "../commands";
import { commandRunLabel } from "../commands";
import { cx } from "../format";
import { DiffBlock } from "./DiffBlock";
import { IconClose, IconCommand } from "../icons";

function styleClass(base: string, style: string): string {
  return style.length > 0 ? `${base}--${style}` : "";
}

function ResultTableCard({ item }: { readonly item: ResultTable }): React.ReactElement {
  const width = item.rows.reduce((max, row) => Math.max(max, row.length), item.columns.length);
  if (width === 0) {
    return <p className="muted">The table has no rows.</p>;
  }
  return (
    <div className="result-table-wrap">
      <table className="result-table">
        <thead>
          <tr>
            {Array.from({ length: width }, (_, index) => {
              const column = item.columns[index];
              return (
                <th
                  key={`col-${index}`}
                  scope="col"
                  className={cx(column !== undefined ? styleClass("result-cell", column.style) : "", column !== undefined && column.align.length > 0 ? `is-${column.align}` : "")}
                >
                  {column?.header ?? ""}
                </th>
              );
            })}
          </tr>
        </thead>
        <tbody>
          {item.rows.map((row, rowIndex) => (
            <tr key={`row-${rowIndex}`}>
              {Array.from({ length: width }, (_, cellIndex) => {
                const cell = row[cellIndex];
                return (
                  <td key={`cell-${cellIndex}`} className={cx("result-cell", cell !== undefined ? styleClass("result-cell", cell.style) : "")}>
                    {cell?.text ?? ""}
                  </td>
                );
              })}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

/**
 * ResultItemCard renders one internal/result item as a card. Every known type
 * has a dedicated readable representation; an unknown type renders a muted
 * line instead of breaking the result.
 */
export function ResultItemCard({ item }: { readonly item: ResultItem }): React.ReactElement | null {
  switch (item.type) {
    case "text":
      return (
        <div className="result-text">
          {item.text
            .split(/\n{2,}/)
            .filter((paragraph) => paragraph.trim().length > 0)
            .map((paragraph, index) => (
              <p key={`p-${index}`}>{paragraph}</p>
            ))}
        </div>
      );
    case "runs":
      return (
        <p className="result-runs">
          {item.runs.map((run, index) => (
            <span key={`run-${index}`} className={cx("result-run", styleClass("result-run", run.style))}>
              {run.text}
            </span>
          ))}
        </p>
      );
    case "heading":
      return <h3 className="result-heading">{item.text}</h3>;
    case "table":
      return <ResultTableCard item={item} />;
    case "key_values":
      return (
        <dl className="result-kv">
          {item.rows.map((row, index) => (
            <div key={`kv-${index}`} className="result-kv__row">
              <dt>{row.key}</dt>
              <dd className={styleClass("result-cell", row.style)}>{row.value}</dd>
            </div>
          ))}
        </dl>
      );
    case "list": {
      const items = item.items.map((entry, index) => <li key={`li-${index}`}>{entry}</li>);
      return item.ordered ? <ol className="result-list">{items}</ol> : <ul className="result-list">{items}</ul>;
    }
    case "diff":
      return (
        <div className="result-diffs">
          {item.files.map((file, index) => (
            <DiffBlock key={`${file.path}-${index}`} diff={file.diff} path={file.path} />
          ))}
        </div>
      );
    case "status":
      return (
        <ul className="result-checks">
          {item.checks.map((check, index) => (
            <li key={`check-${index}`} className={cx("result-check", `result-check--${check.level}`)}>
              <span className={cx("badge", check.level === "ok" ? "badge--ok" : check.level === "warn" ? "badge--warn" : check.level === "error" || check.level === "fail" || check.level === "failed" ? "badge--failed" : "badge--muted")}>
                {check.level}
              </span>
              <span className="result-check__label">{check.label}</span>
              {check.detail.length > 0 ? <code className="result-check__detail">{check.detail}</code> : null}
              {check.fix.length > 0 ? <span className="result-check__fix">fix: <code>{check.fix}</code></span> : null}
            </li>
          ))}
        </ul>
      );
    case "notice":
      return (
        <p className={cx("notice", `notice--${item.level === "warn" || item.level === "error" || item.level === "muted" ? item.level : "info"}`)}>
          {item.text}
        </p>
      );
    case "progress": {
      const total = item.total;
      const percent = total !== null && total > 0 ? Math.min(100, Math.round((item.current / total) * 100)) : null;
      return (
        <div
          className="result-progress"
          role="progressbar"
          aria-valuemin={0}
          aria-valuemax={total ?? 100}
          aria-valuenow={item.current}
          aria-label={item.label.length > 0 ? item.label : "progress"}
        >
          <span className="result-progress__label">
            {item.label} {item.current}
            {total !== null ? `/${total}` : ""}
          </span>
          <span className="result-progress__track">
            <span className="result-progress__bar" style={{ width: `${percent ?? (item.current > 0 ? 100 : 0)}%` }} />
          </span>
        </div>
      );
    }
    case "error":
      return (
        <p className="error-line result-error" role="alert">
          {item.text}
        </p>
      );
    case "unknown":
      return <p className="muted result-unknown">Unsupported result item: {item.name}</p>;
    default:
      return null;
  }
}

export interface CommandResultViewProps {
  readonly run: CommandRun;
  readonly onDismiss?: (id: string) => void;
}

/** CommandResultView renders one executed slash command and its result cards. */
export function CommandResultView({ run, onDismiss }: CommandResultViewProps): React.ReactElement {
  const label = commandRunLabel(run.name, run.args);
  const result = run.result;
  return (
    <section className="command-run" aria-label={`Command ${label}`}>
      <header className="command-run__header">
        <IconCommand />
        <code className="command-run__label">{label}</code>
        <span
          className={cx(
            "badge",
            run.state === "running" ? "badge--active" : run.state === "failed" ? "badge--failed" : "badge--ok",
          )}
        >
          {run.state === "running" ? "running" : run.state === "failed" ? "failed" : "done"}
        </span>
        {result !== null && result.exitCode !== null && result.exitCode !== 0 ? (
          <span className="badge badge--warn">exit {result.exitCode}</span>
        ) : null}
        {onDismiss !== undefined ? (
          <button
            type="button"
            className="icon-button command-run__dismiss"
            aria-label={`Dismiss result of ${label}`}
            onClick={() => {
              onDismiss(run.id);
            }}
          >
            <IconClose />
          </button>
        ) : null}
      </header>
      <div className="command-run__body">
        {run.state === "running" ? (
          <p className="muted" role="status">
            running…
          </p>
        ) : null}
        {run.error !== null ? (
          <p className="error-line" role="alert">
            {run.error}
          </p>
        ) : null}
        {result !== null ? (
          result.items.length === 0 && result.sideEffects.length === 0 ? (
            <p className="muted">The command returned no output.</p>
          ) : (
            <>
              {result.items.map((item, index) => (
                <ResultItemCard key={`item-${index}`} item={item} />
              ))}
              {result.sideEffects.length > 0 ? (
                <ul className="result-side-effects" aria-label="Side effects">
                  {result.sideEffects.map((effect, index) => (
                    <li key={`effect-${index}`} className="muted">
                      {effect.kind}
                      {effect.path.length > 0 ? `: ${effect.path}` : ""}
                      {effect.detail.length > 0 ? ` (${effect.detail})` : ""}
                    </li>
                  ))}
                </ul>
              ) : null}
            </>
          )
        ) : null}
      </div>
    </section>
  );
}

/** CommandResults renders the recent command runs above the composer. */
export function CommandResults({
  runs,
  onDismiss,
}: {
  readonly runs: readonly CommandRun[];
  readonly onDismiss?: (id: string) => void;
}): React.ReactElement | null {
  const visible = Array.isArray(runs) ? runs.filter((run) => run !== null && typeof run === "object") : [];
  if (visible.length === 0) {
    return null;
  }
  return (
    <section className="command-results" aria-label="Command results">
      {visible.map((run) => (
        <CommandResultView key={run.id} run={run} {...(onDismiss !== undefined ? { onDismiss } : {})} />
      ))}
    </section>
  );
}
