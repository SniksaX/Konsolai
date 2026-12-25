import * as React from "react";
import { WithCode } from "./CodeBlock";
import { Glyph } from "../glyphs";
import type { GlyphName } from "../glyphs";
import type { TodoItem, TodoView } from "../todo";
import { cx } from "../format";
import { IconChevron } from "../icons";

const MARKS: Readonly<Record<TodoItem["status"], { readonly name: GlyphName; readonly label: string }>> = {
  pending: { name: "dot", label: "pending" },
  in_progress: { name: "run", label: "in progress" },
  done: { name: "ok", label: "done" },
  failed: { name: "bad", label: "failed" },
  skipped: { name: "dot", label: "skipped" },
  not_reported: { name: "dot", label: "not reported" },
};

/**
 * TodoPanel is the approved plan as one line over the running steps: where the
 * turn is in it. A click lists the plan with the state of each point.
 */
export function TodoPanel({ view, defaultOpen = false }: { readonly view: TodoView; readonly defaultOpen?: boolean }): React.ReactElement {
  const [open, setOpen] = React.useState(defaultOpen);
  return (
    <section className="todo" aria-label="Plan">
      <button
        type="button"
        className="work__header"
        aria-expanded={open}
        onClick={() => {
          setOpen((value) => !value);
        }}
      >
        <IconChevron className={cx("chevron", open && "chevron--open")} />
        <span className="work__title">
          <WithCode text={view.header} />
        </span>
      </button>
      {open ? (
        <ol className="todo__list">
          {view.items.map((item) => {
            const mark = MARKS[item.status];
            return (
              <li key={item.step} className={cx("todo__item", `todo__item--${item.status}`)}>
                <Glyph name={mark.name} label={mark.label} />
                <span className="todo__text">
                  <WithCode text={item.text} />
                  {item.status === "failed" && item.note !== undefined ? <span className="todo__note"> {item.note}</span> : null}
                </span>
                {item.task !== undefined || item.agent !== undefined ? <span className="todo__status">{[item.agent, item.task].filter(Boolean).join(" · ")}</span> : null}
                {item.status === "not_reported" || item.status === "skipped" ? <span className="todo__status">{mark.label}</span> : null}
              </li>
            );
          })}
        </ol>
      ) : null}
    </section>
  );
}
