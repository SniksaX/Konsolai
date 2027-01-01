// The notes of a project: a box for a new one, and the saved ones as lines. The
// page of the project holds the text and does the saving.
import * as React from "react";

import { entersText } from "../composer";
import { IconClose } from "../icons";
import { noteHint, noteLines, noteTitle } from "../shared";
import type { NoteDraft } from "../shared";

export interface ProjectNotesProps {
  readonly notes: readonly string[];
  readonly draft: NoteDraft;
  /** What is on its way to the server: the box, or the open note. */
  readonly saving: "text" | "open" | null;
  /** Why the text of the box, or of the open note, is not saved. */
  readonly why: readonly string[];
  readonly whyOpen: readonly string[];
  /** What stands between the box and the saved notes. */
  readonly children?: React.ReactNode;
  readonly onDraft: (draft: NoteDraft) => void;
  readonly onAdd: () => void;
  readonly onChange: () => void;
  readonly onRemove: (at: number, note: string) => void;
  /** Another note was chosen while the open one has text that is not saved. */
  readonly onUnsaved: () => void;
}

/** rowsFor makes room for the text where the browser does not do it. */
function rowsFor(text: string): number {
  return Math.min(8, text.split("\n").length);
}

function nothingFocused(): boolean {
  return document.activeElement === null || document.activeElement === document.body;
}

function Why({ lines }: { readonly lines: readonly string[] }): React.ReactElement | null {
  return lines.length === 0 ? null : (
    <div className="project-page__note" role="alert">
      {lines.map((line) => (
        <p key={line}>{line}</p>
      ))}
    </div>
  );
}

export function ProjectNotes(props: ProjectNotesProps): React.ReactElement {
  const { notes, draft, saving, onDraft } = props;
  const list = React.useRef<HTMLUListElement>(null);
  const box = React.useRef<HTMLTextAreaElement>(null);
  const field = React.useRef<HTMLTextAreaElement>(null);
  const openAt = draft.open?.at ?? -1;
  const row = (at: number, button: string): void => {
    // The line is there after the next drawing.
    window.requestAnimationFrame(() => (list.current?.querySelector<HTMLElement>(`[data-note="${at}"] ${button}`) ?? box.current)?.focus());
  };
  // The focus goes into a note that the user opened, not into one that was open when the page came.
  const before = React.useRef(openAt);
  const textBefore = React.useRef(draft.text);
  // Where the cross was that the user pressed. The focus goes to the next one.
  const removed = React.useRef(-1);
  const choose = (at: number, note: string): void => {
    if (draft.open !== null && draft.open.text !== draft.open.was) {
      props.onUnsaved();
      field.current?.focus();
      return;
    }
    onDraft({ ...draft, open: { at, was: note, text: note } });
  };
  React.useEffect(() => {
    if (openAt >= 0 && before.current !== openAt) {
      const area = field.current;
      area?.focus();
      area?.setSelectionRange(area.value.length, area.value.length);
    } else if (openAt < 0 && before.current >= 0 && nothingFocused()) {
      // The text of a note that is gone went into the box.
      if (draft.text === textBefore.current) {
        row(before.current, ".project-page__title-button");
      } else {
        box.current?.focus();
      }
    }
    before.current = openAt;
  }, [openAt]);
  React.useEffect(() => {
    textBefore.current = draft.text;
  }, [draft.text]);
  React.useEffect(() => {
    if (removed.current >= 0 && nothingFocused()) {
      row(removed.current, ".icon-button");
    }
    removed.current = -1;
  }, [notes]);
  return (
    <>
      <label className="project-page__new">
        <span className="sr-only">New note</span>
        <textarea
          ref={box}
          className="project-page__text"
          rows={rowsFor(draft.text)}
          aria-describedby="note-hint"
          aria-busy={saving === "text"}
          placeholder="Write a fact or a rule, then press Enter"
          value={draft.text}
          readOnly={saving === "text"}
          onChange={(event: React.ChangeEvent<HTMLTextAreaElement>) => onDraft({ ...draft, text: event.target.value })}
          onKeyDown={(event: React.KeyboardEvent<HTMLTextAreaElement>) => {
            if (entersText(event)) {
              event.preventDefault();
              props.onAdd();
            }
          }}
        />
      </label>
      <Why lines={props.why} />
      <p className="project-page__hint" id="note-hint">
        {noteHint(draft.text)}
      </p>
      {props.children}
      <ul className="project-page__notes" aria-label="Notes" ref={list}>
        {notes.map((note, at) => {
          const title = noteTitle(note);
          return at === openAt && draft.open !== null ? (
            <li key={`open-${at}`} className="project-page__opened" data-note={at}>
              <label>
                <span className="sr-only">Change the note</span>
                <textarea
                  ref={field}
                  className="project-page__text"
                  rows={rowsFor(draft.open.text)}
                  aria-describedby="note-open-hint"
                  aria-busy={saving === "open"}
                  value={draft.open.text}
                  readOnly={saving === "open"}
                  onChange={(event: React.ChangeEvent<HTMLTextAreaElement>) => {
                    if (draft.open !== null) {
                      onDraft({ ...draft, open: { ...draft.open, text: event.target.value } });
                    }
                  }}
                  onKeyDown={(event: React.KeyboardEvent<HTMLTextAreaElement>) => {
                    if (entersText(event)) {
                      event.preventDefault();
                      props.onChange();
                    } else if (event.key === "Escape" && !event.nativeEvent.isComposing) {
                      // The Esc of the page would close it, or stop a turn behind it.
                      event.preventDefault();
                      event.stopPropagation();
                      onDraft({ ...draft, open: null });
                    }
                  }}
                />
              </label>
              <Why lines={props.whyOpen} />
              <p className="project-page__hint" id="note-open-hint">
                Enter saves. Esc leaves it as it was.
              </p>
            </li>
          ) : (
            <li key={`${at}-${note}`} data-note={at}>
              <button type="button" className="project-page__title-button" title={title} aria-label={`Change ${title}`} onClick={() => choose(at, note)}>
                {title}
              </button>
              <span className="project-page__use">{noteLines(note)}</span>
              <button
                type="button"
                className="icon-button"
                aria-label={`Remove ${title}`}
                onClick={() => {
                  removed.current = at;
                  props.onRemove(at, note);
                }}
              >
                <IconClose size={14} />
              </button>
            </li>
          );
        })}
      </ul>
    </>
  );
}
