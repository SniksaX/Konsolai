import * as React from "react";
import { cutTitle } from "../sessionRows";

export interface TitleTextProps {
  readonly text: string;
  /** The element around it whose width decides how much fits. */
  readonly room: string;
}

/**
 * TitleText is a title that has only so many lines (its parent says how many).
 * What does not fit ends after a whole word, and the pointer shows all of it.
 */
export function TitleText({ text, room }: TitleTextProps): React.ReactElement {
  const element = React.useRef<HTMLSpanElement | null>(null);
  React.useEffect(() => {
    const node = element.current;
    const around = node?.closest(room) ?? null;
    if (node === null || around === null) {
      return;
    }
    let width = -1;
    const observer = new ResizeObserver(() => {
      if (around.clientWidth === width) {
        return;
      }
      width = around.clientWidth;
      const shown = cutTitle(text, (part) => {
        node.textContent = part;
        return node.scrollHeight <= node.clientHeight;
      });
      node.textContent = shown;
      node.title = shown === text ? "" : text;
    });
    observer.observe(around);
    return () => {
      observer.disconnect();
    };
  }, [text, room]);
  return (
    <span className="title-text" ref={element}>
      {text}
    </span>
  );
}
