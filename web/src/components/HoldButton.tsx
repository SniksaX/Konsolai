// A yes that one holds for a moment, so that no stray click or key gives it.
import * as React from "react";

import { cx } from "../format";

export const HOLD_MS = 1000;
const TWICE = "Press it again to say yes";

export function HoldButton({ label, disabled, className, onDone }: { readonly label: string; readonly disabled: boolean; readonly className?: string; readonly onDone: () => void }): React.ReactElement {
  const [holds, setHolds] = React.useState(false);
  const [note, setNote] = React.useState("");
  // A press with the mouse, a finger or a key ends in a click that says nothing more.
  const pressed = React.useRef(false);
  const timer = React.useRef<number | null>(null);
  const done = React.useRef(onDone);
  done.current = onDone;
  const stop = React.useCallback((): boolean => {
    const ran = timer.current !== null;
    if (timer.current !== null) {
      window.clearTimeout(timer.current);
      timer.current = null;
    }
    setHolds(false);
    return ran;
  }, []);
  React.useEffect(() => stop as () => void, [stop]);
  React.useEffect(() => {
    if (disabled) {
      stop();
    }
  }, [disabled, stop]);
  const start = (): void => {
    if (disabled || timer.current !== null) {
      return;
    }
    pressed.current = true;
    setNote("");
    setHolds(true);
    timer.current = window.setTimeout(() => {
      timer.current = null;
      setHolds(false);
      done.current();
    }, HOLD_MS);
  };
  const letGo = (): void => {
    if (stop()) {
      setNote("Hold it for a second");
    }
  };
  const isKey = (event: React.KeyboardEvent<HTMLElement>): boolean => event.key === "Enter" || event.key === " ";
  return (
    <span className="hold">
      {note.length > 0 ? <span className="hold__note" role="status">{note}</span> : null}
      <button
        type="button"
        className={cx("button", "button--primary", "hold__button", holds && "hold__button--on", className)}
        
        disabled={disabled}
        title="Hold it for a second"
        onPointerDown={(event: React.PointerEvent<HTMLButtonElement>) => {
          if (event.button === 0) {
            start();
          }
        }}
        onPointerUp={letGo}
        onPointerLeave={letGo}
        onPointerCancel={letGo}
        onBlur={letGo}
        onClick={() => {
          // Without a press it comes from a screen reader, which cannot hold: there it takes two.
          if (pressed.current) {
            pressed.current = false;
          } else if (note === TWICE) {
            done.current();
          } else {
            setNote(TWICE);
          }
        }}
        onContextMenu={(event: React.MouseEvent<HTMLButtonElement>) => event.preventDefault()}
        onKeyDown={(event: React.KeyboardEvent<HTMLButtonElement>) => {
          if (isKey(event)) {
            event.preventDefault();
            if (!event.nativeEvent.repeat) {
              start();
            }
          }
        }}
        onKeyUp={(event: React.KeyboardEvent<HTMLButtonElement>) => {
          if (isKey(event)) {
            event.preventDefault();
            letGo();
          }
        }}
      >
        <span className="hold__label">{label}</span>
      </button>
    </span>
  );
}
