// The picked element, above the message box before it is sent and in the message
// after that. It shows its name and its line, and with Details everything else
// that goes with the message.
import * as React from "react";

import { cx } from "../format";
import { IconClose } from "../icons";
import { pickedWords } from "../pick";
import type { Picked } from "../pick";
import "../styles/appview.css";

/** The names of the picked element and of what is around it, the element first. */
export interface PickLevels {
  readonly names: readonly string[];
  /** Which of them is picked now. */
  readonly up: number;
  readonly onChoose: (up: number) => void;
}

export interface PickCardProps {
  readonly picked: Picked;
  /** While the app is shown: a click on a name picks that element. */
  readonly levels?: PickLevels | null;
  /** Only before the message is sent. */
  readonly onRemove?: () => void;
  /** Opens the file at the line. */
  readonly onOpen?: (file: string, line: number) => void;
}

export function PickCard({ picked, levels = null, onRemove, onOpen }: PickCardProps): React.ReactElement {
  const words = pickedWords(picked);
  const { file, line } = picked;
  const place = words.known ? words.place : "no file and line";
  return (
    <div className={cx("pick-card", onRemove !== undefined && "pick-card--box")} role="group" aria-label="Picked element">
      <p className="pick-card__line">
        <strong className="pick-card__name">{words.name}</strong>
        {words.element.length > 0 ? <code className="pick-card__element">{words.element}</code> : null}
        {file !== undefined && line !== undefined && onOpen !== undefined ? (
          <button type="button" className="pick-card__open" title={`Open ${words.place}`} onClick={() => onOpen(file, line)}>
            {place}
          </button>
        ) : (
          <span className="pick-card__place">{place}</span>
        )}
      </p>
      {levels !== null && levels.names.length > 1 ? (
        <p className="pick-card__levels" role="group" aria-label="Choose what is around it">
          {levels.names
            .map((name, up) => ({ name, up }))
            .reverse()
            .map(({ name, up }) => (
              <React.Fragment key={up}>
                <button type="button" aria-pressed={up === levels.up} title={up === levels.up ? "This one is picked" : `Pick ${name} instead`} onClick={() => levels.onChoose(up)}>
                  {name}
                </button>
                {up > 0 ? <span aria-hidden="true">›</span> : null}
              </React.Fragment>
            ))}
        </p>
      ) : null}
      {words.code.length > 0 || words.text.length > 0 || words.more.length > 0 || !words.known ? (
        <details className="pick-card__details">
          <summary>{onRemove !== undefined ? "All that goes with your message" : "All that went with the message"}</summary>
          {words.known ? null : <p>{words.place}</p>}
          {words.code.length > 0 ? <code className="pick-card__code">{words.code}</code> : null}
          {words.text.length > 0 ? <p className="pick-card__more">{`Text: ${words.text}`}</p> : null}
          {words.more.length > 0 ? <p className="pick-card__more">{words.more}</p> : null}
        </details>
      ) : null}
      {onRemove !== undefined ? (
        <button type="button" className="pick-card__remove" aria-label="Remove the picked element" title="Remove" onClick={onRemove}>
          <IconClose size={14} />
        </button>
      ) : null}
    </div>
  );
}
