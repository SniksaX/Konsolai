// The picked element, above the message box before it is sent and in the message
// after that. It shows everything that goes with the message.
import * as React from "react";

import { cx } from "../format";
import { IconClose } from "../icons";
import { pickedWords } from "../pick";
import type { Picked } from "../pick";
import "../styles/appview.css";

export interface PickCardProps {
  readonly picked: Picked;
  /** Only before the message is sent. */
  readonly onRemove?: () => void;
  /** Opens the file at the line. */
  readonly onOpen?: (file: string, line: number) => void;
}

export function PickCard({ picked, onRemove, onOpen }: PickCardProps): React.ReactElement {
  const words = pickedWords(picked);
  const { file, line } = picked;
  return (
    <div className={cx("pick-card", onRemove !== undefined && "pick-card--box")} role="group" aria-label="Picked element">
      <p className="pick-card__line">
        <code className="pick-card__element">{words.element}</code>
        {words.text.length > 0 ? (
          <span className="pick-card__text" title={words.text}>
            {words.text}
          </span>
        ) : null}
      </p>
      <p className="pick-card__place">
        {file !== undefined && line !== undefined && onOpen !== undefined ? (
          <button type="button" className="pick-card__open" title={`Open ${words.place}`} onClick={() => onOpen(file, line)}>
            {words.place}
          </button>
        ) : (
          words.place
        )}
      </p>
      {words.code.length > 0 ? <code className="pick-card__code">{words.code}</code> : null}
      {words.more.length > 0 ? <p className="pick-card__more">{words.more}</p> : null}
      {onRemove !== undefined ? (
        <button type="button" className="pick-card__remove" aria-label="Remove the picked element" title="Remove" onClick={onRemove}>
          <IconClose size={14} />
        </button>
      ) : null}
    </div>
  );
}
