// The switch between Chat and Code, below the logo.
import * as React from "react";

import { cx } from "../format";
import { SIDES, waitingWords } from "../side";
import type { SessionKind } from "../types";

// Squares on a grid of 11 by 9. Each shape has the parts that move on their own.
const BUBBLE =
  "M1 0h9v1h-9zM0 1h1v5h-1zM10 1h1v5h-1zM1 6h2v1h-2zM4 6h6v1h-6zM2 7h1v1h-1zM4 7h1v1h-1zM2 8h2v1h-2z";
const DOTS = ["M3 3h1v1h-1z", "M5 3h1v1h-1z", "M7 3h1v1h-1z"];
const LEFT = "M3 1h1v1h-1zM2 2h2v1h-2zM1 3h2v1h-2zM0 4h2v1h-2zM1 5h2v1h-2zM2 6h2v1h-2zM3 7h1v1h-1z";
const RIGHT = "M7 1h1v1h-1zM7 2h2v1h-2zM8 3h2v1h-2zM9 4h2v1h-2zM8 5h2v1h-2zM7 6h2v1h-2zM7 7h1v1h-1z";

/** SideIcon is the icon of one side; a label makes it more than decoration. */
export function SideIcon({ side, scale = 1, label }: { readonly side: SessionKind; readonly scale?: number; readonly label?: string }): React.ReactElement {
  return (
    <svg
      className="side-icon"
      viewBox="0 0 11 9"
      width={11 * scale}
      height={9 * scale}
      shapeRendering="crispEdges"
      fill="currentColor"
      {...(label !== undefined ? { role: "img", "aria-label": label } : { "aria-hidden": "true" })}
    >
      {side === "chat" ? (
        <>
          <path d={BUBBLE} />
          {DOTS.map((dot) => (
            <path key={dot} className="side-icon__dot" d={dot} />
          ))}
        </>
      ) : (
        <>
          <path className="side-icon__left" d={LEFT} />
          <path className="side-icon__right" d={RIGHT} />
        </>
      )}
    </svg>
  );
}

export interface SideSwitchProps {
  readonly side: SessionKind;
  /** How many sessions of each side wait for the user. */
  readonly waiting: Readonly<Record<SessionKind, number>>;
  readonly onSide: (side: SessionKind) => void;
}

export function SideSwitch({ side, waiting, onSide }: SideSwitchProps): React.ReactElement {
  const buttons = React.useRef<Partial<Record<SessionKind, HTMLButtonElement | null>>>({});
  const onKeyDown = (event: React.KeyboardEvent<HTMLDivElement>): void => {
    if (event.ctrlKey || event.metaKey || event.altKey || !["ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown"].includes(event.key)) {
      return;
    }
    event.preventDefault();
    // There are two, so every arrow goes to the other one.
    const next = side === "chat" ? "code" : "chat";
    onSide(next);
    buttons.current[next]?.focus();
  };
  return (
    <div className="side-switch" role="radiogroup" aria-label="Kind of sessions" data-side={side} onKeyDown={onKeyDown}>
      <span className="side-switch__ground" aria-hidden="true" />
      {SIDES.map(({ kind, name }, index) => {
        const chosen = kind === side;
        const waits = !chosen && waiting[kind] > 0;
        const label = waits ? `${name}, ${waitingWords(kind, waiting[kind])}` : name;
        return (
          <React.Fragment key={kind}>
            {index > 0 ? (
              <span className="side-switch__slash" aria-hidden="true">
                /
              </span>
            ) : null}
            <button
              ref={(element: HTMLButtonElement | null) => {
                buttons.current[kind] = element;
              }}
              type="button"
              role="radio"
              className={cx("side-switch__side", chosen && "side-switch__side--on")}
              aria-checked={chosen}
              aria-label={label}
              title={chosen ? undefined : label}
              tabIndex={chosen ? 0 : -1}
              onClick={() => {
                if (!chosen) {
                  onSide(kind);
                }
              }}
            >
              <SideIcon side={kind} scale={2} />
              <span className="side-switch__name" aria-hidden="true">
                <span>{name}</span>
              </span>
              {waits ? <span className="side-switch__wait" /> : null}
            </button>
          </React.Fragment>
        );
      })}
    </div>
  );
}
