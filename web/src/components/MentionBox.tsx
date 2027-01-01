// "Mention": the button next to a marked part of an answer, and the small box
// that asks about it.
import * as React from "react";
import { createPortal } from "react-dom";

import { entersText } from "../composer";
import { clipQuote, placeBy, quoteMessage, quoteText } from "../quote";
import type { Box } from "../quote";

export interface MentionBoxProps {
  /** The conversation. Only its answers have the button. */
  readonly log: { readonly current: HTMLElement | null };
  /** Why nothing can be sent now, or "". */
  readonly blocked: string;
  /** Sends one message, as the message box does. */
  readonly onSend: (text: string) => void;
}

/** The marked part of one answer. */
interface Mark {
  readonly range: Range;
  readonly text: string;
  readonly cut: boolean;
}

/** A little room to the edge of the window. */
const EDGE = 8;

const HIGHLIGHT = "mention";

/** markOf reads the marked text when all of it is inside the text of one answer. */
function markOf(log: HTMLElement | null): Mark | null {
  const selection = window.getSelection();
  if (log === null || selection === null || selection.isCollapsed || selection.rangeCount === 0) {
    return null;
  }
  const range = selection.getRangeAt(0).cloneRange();
  const element = (node: Node): Element | null => (node instanceof Element ? node : node.parentElement);
  const start = element(range.startContainer);
  const end = element(range.endContainer);
  const answer = start?.closest(".answer__body") ?? end?.closest(".answer__body") ?? null;
  if (answer === null || !log.contains(answer)) {
    return null;
  }
  // Three clicks mark up to the start of what comes next. Nothing of it is marked.
  const outside = document.createRange();
  outside.selectNodeContents(answer);
  if (!answer.contains(range.endContainer)) {
    outside.setStart(outside.endContainer, outside.endOffset);
    outside.setEnd(range.endContainer, range.endOffset);
    if (outside.toString().trim().length > 0) {
      return null;
    }
    range.setEnd(answer, answer.childNodes.length);
  }
  if (!answer.contains(range.startContainer)) {
    outside.setStart(range.startContainer, range.startOffset);
    outside.setEnd(answer, 0);
    if (outside.toString().trim().length > 0) {
      return null;
    }
    range.setStart(answer, 0);
  }
  const { text, cut } = clipQuote(quoteText(range.cloneContents(), element(range.commonAncestorContainer)?.closest("pre") != null));
  return text.trim().length === 0 ? null : { range, text, cut };
}

/** areaOf is the part of the window where the log shows its text. */
function areaOf(log: HTMLElement | null, whole: boolean): Box {
  const window_ = { left: EDGE, top: EDGE, right: document.documentElement.clientWidth - EDGE, bottom: document.documentElement.clientHeight - EDGE };
  if (whole || log === null) {
    return window_;
  }
  const rect = log.getBoundingClientRect();
  return { left: Math.max(rect.left, window_.left), top: Math.max(rect.top, window_.top), right: Math.min(rect.right, window_.right), bottom: Math.min(rect.bottom, window_.bottom) };
}

/** useHighlight keeps the mark visible while the field has the focus. */
function useHighlight(range: Range | null): void {
  React.useEffect(() => {
    if (range === null || typeof Highlight === "undefined" || CSS.highlights === undefined) {
      return undefined;
    }
    CSS.highlights.set(HIGHLIGHT, new Highlight(range));
    return () => {
      CSS.highlights.delete(HIGHLIGHT);
    };
  }, [range]);
}

export function MentionBox({ log, blocked, onSend }: MentionBoxProps): React.ReactElement | null {
  const [mark, setMark] = React.useState<Mark | null>(null);
  const [open, setOpen] = React.useState(false);
  const [question, setQuestion] = React.useState("");
  const [place, setPlace] = React.useState<{ readonly left: number; readonly top: number } | null>(null);
  const element = React.useRef<HTMLElement>(null);
  const field = React.useRef<HTMLInputElement>(null);
  const openRef = React.useRef(open);
  openRef.current = open;
  const markRef = React.useRef(mark);
  markRef.current = mark;
  const questionRef = React.useRef(question);
  questionRef.current = question;
  // After Esc the mark is there again, and the button with the focus.
  const back = React.useRef(false);
  useHighlight(open ? (mark?.range ?? null) : null);

  React.useEffect(() => {
    // While the mouse or a finger still marks, the button would be in the way.
    let held = false;
    const read = (): void => {
      if (!openRef.current && !held) {
        setMark(markOf(log.current));
      }
    };
    const down = (event: PointerEvent): void => {
      const inside = event.target instanceof Node && element.current?.contains(event.target) === true;
      held = !inside;
      // A click or a finger that scrolls takes no question away. Esc does.
      if (openRef.current && !inside && questionRef.current.trim().length === 0) {
        setOpen(false);
        setMark(null);
      }
    };
    const up = (): void => {
      held = false;
      // The browser drops a mark that was clicked only after this event.
      window.setTimeout(read, 0);
    };
    const key = (event: KeyboardEvent): void => {
      const here = document.activeElement;
      const button = element.current;
      if (openRef.current || markRef.current === null || button === null) {
        return;
      }
      const reads = here === null || here === document.body || log.current?.contains(here) === true || here.contains(log.current);
      if (event.key === "Tab" && !event.shiftKey && here !== button && reads) {
        event.preventDefault();
        button.focus();
      } else if (event.key === "Escape" && here === button) {
        event.preventDefault();
        event.stopPropagation();
        window.getSelection()?.removeAllRanges();
      }
    };
    document.addEventListener("selectionchange", read);
    document.addEventListener("pointerdown", down, true);
    document.addEventListener("pointerup", up, true);
    document.addEventListener("pointercancel", up, true);
    document.addEventListener("keydown", key, true);
    return () => {
      document.removeEventListener("selectionchange", read);
      document.removeEventListener("pointerdown", down, true);
      document.removeEventListener("pointerup", up, true);
      document.removeEventListener("pointercancel", up, true);
      document.removeEventListener("keydown", key, true);
    };
  }, [log]);

  React.useLayoutEffect(() => {
    if (mark === null) {
      setPlace(null);
      return undefined;
    }
    const put = (): void => {
      const own = element.current;
      if (own === null) {
        return;
      }
      const lines = [...mark.range.getClientRects()];
      const next = placeBy(lines, { width: own.offsetWidth, height: own.offsetHeight }, areaOf(log.current, open));
      // The box stays where it is when the text under it was drawn again.
      setPlace((previous) => (next === null && open ? (previous ?? { left: EDGE, top: EDGE }) : next));
    };
    put();
    window.addEventListener("resize", put);
    document.addEventListener("scroll", put, true);
    return () => {
      window.removeEventListener("resize", put);
      document.removeEventListener("scroll", put, true);
    };
  }, [mark, open, blocked]);
  React.useEffect(() => {
    if (open) {
      field.current?.focus({ preventScroll: true });
    } else if (back.current) {
      back.current = false;
      element.current?.focus({ preventScroll: true });
    }
  }, [open]);

  if (mark === null) {
    return null;
  }
  const style = { left: place?.left ?? 0, top: place?.top ?? 0, visibility: place === null ? "hidden" : "visible" };
  if (!open) {
    return createPortal(
      <button
        ref={element}
        type="button"
        className="mention-ask"
        style={style}
        // A click must not take the mark away.
        onMouseDown={(event: React.MouseEvent<HTMLButtonElement>) => event.preventDefault()}
        onClick={() => {
          setQuestion("");
          setOpen(true);
        }}
      >
        Mention
      </button>,
      document.body,
    );
  }
  const send = (): void => {
    if (question.trim().length === 0 || blocked.length > 0) {
      field.current?.focus();
      return;
    }
    setOpen(false);
    setMark(null);
    onSend(quoteMessage(mark.text, question));
  };
  return createPortal(
    <div
      ref={element}
      role="dialog"
      aria-label="Ask about this part"
      className="mention-box"
      style={style}
      onKeyDown={(event: React.KeyboardEvent<HTMLDivElement>) => {
        if (event.key === "Escape" && !event.nativeEvent.isComposing) {
          event.preventDefault();
          event.stopPropagation();
          back.current = true;
          const selection = window.getSelection();
          selection?.removeAllRanges();
          selection?.addRange(mark.range);
          setOpen(false);
        }
      }}
    >
      <div className="mention-box__quote" tabIndex={0} aria-label="The marked part">
        {mark.text}
      </div>
      {mark.cut ? <p className="mention-box__note">The part is long, so it was cut to 2,000 characters.</p> : null}
      <div className="mention-box__field">
        <label>
          <span className="sr-only">Your question</span>
          <input
            ref={field}
            type="text"
            autoComplete="off"
            placeholder="Ask about this part"
            value={question}
            aria-describedby={blocked.length > 0 ? "mention-blocked" : undefined}
            onChange={(event: React.ChangeEvent<HTMLInputElement>) => setQuestion(event.target.value)}
            onKeyDown={(event: React.KeyboardEvent<HTMLInputElement>) => {
              if (entersText(event)) {
                event.preventDefault();
                send();
              }
            }}
          />
        </label>
        <button type="button" className="composer__send" aria-label="Send" title="Send" disabled={blocked.length > 0} onClick={send}>
          <svg aria-hidden="true" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
            <path d="M8 13V3M3.5 7.5 8 3l4.5 4.5" />
          </svg>
        </button>
      </div>
      {blocked.length > 0 ? (
        <p className="mention-box__note" id="mention-blocked">
          {blocked}
        </p>
      ) : null}
    </div>,
    document.body,
  );
}
