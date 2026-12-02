import * as React from "react";
import type { CommandRun, ResultItem, ResultTable } from "../commands";
import { progressBucket, commandRunLabel } from "../commands";
import { cx } from "../format";
import { DiffBlock } from "./DiffBlock";
import { IconClose, IconCommand } from "../icons";

function styleClass(base: string, style: unknown): string {
  return typeof style === "string" && style.length > 0 ? `${base}--${style}` : "";
}

function safeText(value: unknown): string {
  return typeof value === "string" ? value : "";
}

function safeArray<T>(value: unknown): readonly T[] {
  return Array.isArray(value) ? (value as readonly T[]) : [];
}

function ResultTableCard({ item }: { readonly item: ResultTable }): React.ReactElement {
  const columns = safeArray<{ readonly header?: unknown; readonly style?: unknown; readonly align?: unknown }>(item?.columns);
  const rows = safeArray<readonly { readonly text?: unknown; readonly style?: unknown }[]>(item?.rows);
  const width = rows.reduce((max, row) => Math.max(max, safeArray(row).length), columns.length);
  if (width === 0) {
    return <p className="muted">The table has no rows.</p>;
  }
  return (
    <div className="result-table-wrap">
      <table className="result-table">
        <thead>
          <tr>
            {Array.from({ length: width }, (_, index) => {
              const column = columns[index];
              const align = safeText(column?.align);
              return (
                <th
                  key={`col-${index}`}
                  scope="col"
                  className={cx(styleClass("result-cell", column?.style), align === "left" || align === "right" ? `is-${align}` : "")}
                >
                  {safeText(column?.header)}
                </th>
              );
            })}
          </tr>
        </thead>
        <tbody>
          {rows.map((row, rowIndex) => {
            const cells = safeArray<{ readonly text?: unknown; readonly style?: unknown }>(row);
            return (
              <tr key={`row-${rowIndex}`}>
                {Array.from({ length: width }, (_, cellIndex) => {
                  const cell = cells[cellIndex];
                  return (
                    <td key={`cell-${cellIndex}`} className={cx("result-cell", styleClass("result-cell", cell?.style))}>
                      {safeText(cell?.text)}
                    </td>
                  );
                })}
              </tr>
            );
          })}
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
  if (item === null || typeof item !== "object") {
    return null;
  }
  switch (item.type) {
    case "text":
      return (
        <div className="result-text">
          {safeText(item.text)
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
          {safeArray<{ readonly text?: unknown; readonly style?: unknown }>(item.runs).map((run, index) => (
            <span key={`run-${index}`} className={cx("result-run", styleClass("result-run", run.style))}>
              {safeText(run.text)}
            </span>
          ))}
        </p>
      );
    case "heading":
      return <h3 className="result-heading">{safeText(item.text)}</h3>;
    case "table":
      return <ResultTableCard item={item} />;
    case "key_values":
      return (
        <dl className="result-kv">
          {safeArray<{ readonly key?: unknown; readonly value?: unknown; readonly style?: unknown }>(item.rows).map((row, index) => (
            <div key={`kv-${index}`} className="result-kv__row">
              <dt>{safeText(row.key)}</dt>
              <dd className={styleClass("result-cell", row.style)}>{safeText(row.value)}</dd>
            </div>
          ))}
        </dl>
      );
    case "list": {
      const items = safeArray<string>(item.items).map((entry, index) => <li key={`li-${index}`}>{safeText(entry)}</li>);
      return item.ordered ? <ol className="result-list">{items}</ol> : <ul className="result-list">{items}</ul>;
    }
    case "diff":
      return (
        <div className="result-diffs">
          {safeArray<{ readonly path?: unknown; readonly diff?: unknown }>(item.files).map((file, index) => (
            <DiffBlock key={`${safeText(file.path)}-${index}`} diff={safeText(file.diff)} path={safeText(file.path)} />
          ))}
        </div>
      );
    case "status":
      return (
        <ul className="result-checks">
          {safeArray<{ readonly level?: unknown; readonly label?: unknown; readonly detail?: unknown; readonly fix?: unknown }>(item.checks).map((check, index) => (
            <li key={`check-${index}`} className={cx("result-check", `result-check--${check.level}`)}>
              <span className={cx("badge", check.level === "ok" ? "badge--ok" : check.level === "warn" ? "badge--warn" : check.level === "error" || check.level === "fail" || check.level === "failed" ? "badge--failed" : "badge--muted")}>
                {check.level}
              </span>
              <span className="result-check__label">{safeText(check.label)}</span>
              {safeText(check.detail).length > 0 ? <code className="result-check__detail">{safeText(check.detail)}</code> : null}
              {safeText(check.fix).length > 0 ? <span className="result-check__fix">fix: <code>{safeText(check.fix)}</code></span> : null}
            </li>
          ))}
        </ul>
      );
    case "notice":
      return (
        <p className={cx("notice", `notice--${item.level === "warn" || item.level === "error" || item.level === "muted" ? item.level : "info"}`)}>
          {safeText(item.text)}
        </p>
      );
    case "progress": {
      const current = typeof item.current === "number" && Number.isFinite(item.current) ? item.current : 0;
      const total = typeof item.total === "number" && Number.isFinite(item.total) && item.total > 0 ? item.total : null;
      const percent = total !== null ? Math.min(100, Math.round((current / total) * 100)) : null;
      return (
        <div
          className="result-progress"
          role="progressbar"
          aria-valuemin={0}
          aria-valuemax={total ?? 100}
          aria-valuenow={current}
          aria-label={safeText(item.label).length > 0 ? safeText(item.label) : "progress"}
        >
          <span className="result-progress__label">
            {safeText(item.label)} {current}
            {total !== null ? `/${total}` : ""}
          </span>
          <span className="result-progress__track">
            <span className={cx("result-progress__bar", `result-progress__bar--${progressBucket(percent, current)}`)} />
          </span>
        </div>
      );
    }
    case "error":
      return (
        <p className="error-line result-error" role="alert">
          {safeText(item.text)}
        </p>
      );
    case "unknown":
      return <p className="muted result-unknown">Unsupported result item: {safeText(item.name)}</p>;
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
