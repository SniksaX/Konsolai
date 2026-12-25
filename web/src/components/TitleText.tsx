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
    const cut = (): void => {
      const shown = cutTitle(text, (part) => {
        node.textContent = part;
        return node.scrollHeight <= node.clientHeight;
      });
      node.textContent = shown;
      node.title = shown === text ? "" : text;
    };
    let width = -1;
    const observer = new ResizeObserver(() => {
      // Not clientWidth: it is rounded, and a part of a pixel can be too little.
      const now = around.getBoundingClientRect().width;
      if (now !== width) {
        width = now;
        cut();
      }
    });
    observer.observe(around);
    // The words get wider when the font of the page arrives after the first look.
    document.fonts.addEventListener("loadingdone", cut);
    return () => {
      document.fonts.removeEventListener("loadingdone", cut);
      observer.disconnect();
    };
  }, [text, room]);
  return (
    <span className="title-text" ref={element}>
      {text}
    </span>
  );
}
