// The switch between Chat, Code and Teams, below the logo.
import * as React from "react";

import { cx } from "../format";
import { SIDES, nextSide, waitingWords } from "../side";
import type { Side } from "../side";

// Squares on a grid of 11 by 9. Each shape has the parts that move on their own.
const BUBBLE =
  "M1 0h9v1h-9zM0 1h1v5h-1zM10 1h1v5h-1zM1 6h2v1h-2zM4 6h6v1h-6zM2 7h1v1h-1zM4 7h1v1h-1zM2 8h2v1h-2z";
const DOTS = ["M3 3h1v1h-1z", "M5 3h1v1h-1z", "M7 3h1v1h-1z"];
const LEFT = "M3 1h1v1h-1zM2 2h2v1h-2zM1 3h2v1h-2zM0 4h2v1h-2zM1 5h2v1h-2zM2 6h2v1h-2zM3 7h1v1h-1z";
const RIGHT = "M7 1h1v1h-1zM7 2h2v1h-2zM8 3h2v1h-2zM9 4h2v1h-2zM8 5h2v1h-2zM7 6h2v1h-2zM7 7h1v1h-1z";

const TEAM = "M4 0h3v1h-3zM4 1h1v1h-1zM6 1h1v1h-1zM4 2h3v1h-3zM5 3h1v1h-1zM1 4h9v1h-9zM1 5h1v1h-1zM9 5h1v1h-1z";
const WORKERS = ["M0 6h3v1h-3zM0 7h1v1h-1zM2 7h1v1h-1zM0 8h3v1h-3z", "M8 6h3v1h-3zM8 7h1v1h-1zM10 7h1v1h-1zM8 8h3v1h-3z"];

/** SideIcon is the icon of one side; a label makes it more than decoration. */
export function SideIcon({ side, scale = 1, label }: { readonly side: Side; readonly scale?: number; readonly label?: string }): React.ReactElement {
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
      ) : side === "team" ? (
        <>
          <path d={TEAM} />
          {WORKERS.map((worker) => (
            <path key={worker} className="side-icon__dot" d={worker} />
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
  readonly side: Side;
  /** How many sessions of each side wait for the user. */
  readonly waiting: Readonly<Record<Side, number>>;
  /** Teams are on. */
  readonly teams?: boolean;
  readonly onSide: (side: Side) => void;
}

export function SideSwitch({ side, waiting, teams = false, onSide }: SideSwitchProps): React.ReactElement {
  const buttons = React.useRef<Partial<Record<Side, HTMLButtonElement | null>>>({});
  const sides = SIDES.filter(({ kind }) => teams || kind !== "team");
  const onKeyDown = (event: React.KeyboardEvent<HTMLDivElement>): void => {
    if (event.ctrlKey || event.metaKey || event.altKey || !["ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown"].includes(event.key)) {
      return;
    }
    event.preventDefault();
    const next = nextSide(side, sides.map(({ kind }) => kind), event.key === "ArrowLeft" || event.key === "ArrowUp");
    onSide(next);
    buttons.current[next]?.focus();
  };
  return (
    <div className={cx("side-switch", teams && "side-switch--teams")} role="radiogroup" aria-label="Kind of sessions" data-side={side} onKeyDown={onKeyDown}>
      <span className="side-switch__ground" aria-hidden="true" />
      {sides.map(({ kind, name, beta = false }, index) => {
        const chosen = kind === side;
        const waits = !chosen && waiting[kind] > 0;
        const full = beta ? `${name} (beta)` : name;
        const label = waits ? `${full}, ${waitingWords(kind, waiting[kind])}` : full;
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
                <span>
                  {name}
                  {beta ? <span className="beta-mark">beta</span> : null}
                </span>
              </span>
              {waits ? <span className="side-switch__wait" /> : null}
            </button>
          </React.Fragment>
        );
      })}
    </div>
  );
}
