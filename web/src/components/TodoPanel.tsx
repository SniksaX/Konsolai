import * as React from "react";
import { formatDurationShort } from "../answerView";
import { WithCode } from "./CodeBlock";
import { cx } from "../format";
import { IconCheck, IconChevron, IconWarning } from "../icons";
import type { ActivityLineView, TodoItem, TodoView } from "../todo";
import { rowDomId } from "../transcript";

const STATUS_LABEL: Readonly<Record<TodoItem["status"], string>> = {
  pending: "pending",
  in_progress: "in progress",
  done: "done",
  failed: "failed",
  skipped: "skipped",
  not_reported: "not reported",
};

function jumpTo(callId: string | undefined): void {
  if (callId === undefined || typeof document === "undefined") {
    return;
  }
  const row = document.getElementById(rowDomId(callId));
  row?.scrollIntoView({ block: "center" });
  row?.focus();
}

function TodoIcon({ status }: { readonly status: TodoItem["status"] }): React.ReactElement {
  if (status === "in_progress") {
    return <span className="todo__spinner" aria-hidden="true" />;
  }
  if (status === "done") {
    return <IconCheck className="todo__icon todo__icon--done" />;
  }
  if (status === "failed") {
    return <IconWarning className="todo__icon todo__icon--failed" />;
  }
  return <span className={cx("todo__dot", `todo__dot--${status}`)} aria-hidden="true" />;
}

function TodoLine({ item }: { readonly item: TodoItem }): React.ReactElement {
  return (
    <li className={cx("todo__item", `todo__item--${item.status}`)}>
      <button
        type="button"
        className="todo__item-button"
        title={item.text}
        disabled={item.firstCallId === undefined}
        aria-label={`Step ${item.step}, ${STATUS_LABEL[item.status]}: ${item.text}`}
        onClick={() => {
          jumpTo(item.firstCallId);
        }}
      >
        <TodoIcon status={item.status} />
        <span className="todo__text">
          <WithCode text={item.text} />
        </span>
        {item.task !== undefined || item.agent !== undefined ? (
          <span className="todo__status" title="The agent and task that worked this step">
            {[item.agent, item.task].filter((part): part is string => part !== undefined && part.length > 0).join(" · ")}
          </span>
        ) : null}
        {item.status === "not_reported" || item.status === "skipped" ? <span className="todo__status">{STATUS_LABEL[item.status]}</span> : null}
        {item.durationMs !== null ? <span className="todo__time">{formatDurationShort(item.durationMs)}</span> : null}
      </button>
      {item.status === "failed" ? <p className="todo__note">{item.note ?? "This step failed."}</p> : null}
    </li>
  );
}

/**
 * TodoPanel is the approved plan as a to-do list docked above the composer:
 * a header with the counts that collapses to one line, done steps folded into
 * "K done", a spinner on the step in progress and a failed step open in red.
 * The activity line above it names the current action (the running call's
 * description or summary) and its elapsed time, and is hidden when it would
 * only repeat the step in progress.
 */
export function TodoPanel({
  view,
  now,
  activity = null,
}: {
  readonly view: TodoView;
  readonly now: number;
  /** v0.8.3: the running call; null hides the line (it would repeat the step). */
  readonly activity?: ActivityLineView | null;
}): React.ReactElement {
  const [open, setOpen] = React.useState(true);
  const [showDone, setShowDone] = React.useState(false);
  const doneItems = view.items.filter((item) => item.status === "done");
  const rest = view.items.filter((item) => item.status !== "done");
  const elapsed = activity !== null && activity.startedAtMs !== null ? formatDurationShort(Math.max(0, now - activity.startedAtMs)) : "";
  return (
    <section className="todo" aria-label="Plan steps">
      {activity !== null ? (
        <p className="todo__activity" aria-live="polite">
          <span className="todo__spinner" aria-hidden="true" />
          <span className="todo__activity-text">{activity.text}</span>
          {elapsed.length > 0 ? <span className="todo__time">{elapsed}</span> : null}
        </p>
      ) : null}
      <div className="todo__panel">
        <button
          type="button"
          className="todo__header"
          aria-expanded={open}
          onClick={() => {
            setOpen((value) => !value);
          }}
        >
          <IconChevron className={cx("chevron", open && "chevron--open")} />
          <span className="todo__title">{view.header}</span>
          {view.totalMs !== null ? <span className="todo__time">{formatDurationShort(view.totalMs)}</span> : null}
        </button>
        {open ? (
          <ol className="todo__list">
            {doneItems.length > 0 ? (
              <li className="todo__done">
                <button
                  type="button"
                  className="todo__done-toggle"
                  aria-expanded={showDone}
                  onClick={() => {
                    setShowDone((value) => !value);
                  }}
                >
                  <IconCheck className="todo__icon todo__icon--done" /> {doneItems.length} done
                </button>
                {showDone ? (
                  <ol className="todo__list todo__list--done">
                    {doneItems.map((item) => (
                      <TodoLine key={item.step} item={item} />
                    ))}
                  </ol>
                ) : null}
              </li>
            ) : null}
            {rest.map((item) => (
              <TodoLine key={item.step} item={item} />
            ))}
          </ol>
        ) : null}
      </div>
    </section>
  );
}
