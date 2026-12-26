// The running app beside the chat, on a phone in place of it.
//
// The app runs in a closed frame at an address of its own: it cannot leave it,
// open a window or change the page around it. While the user picks, a sheet of
// glass lies over the frame, so the click is Konsolai's own and the app does not
// react to it. The app is only asked what is at that point. A question of
// Konsolai never appears in here, and the border always shows where the app ends.
import * as React from "react";

import { describeApiError } from "../api";
import type { AppInfo } from "../apps";
import { IconClose, IconRefresh } from "../icons";
import { frameOrigin, readFound, readPicked } from "../pick";
import type { Box, Found, Picked } from "../pick";
import "../styles/appview.css";

const ANSWER_MS = 1500;

export const NO_ANSWER = "The app did not answer. It may not allow the script of Konsolai.";
export const NOTHING_THERE = "There is nothing at this point.";
export const OLD_PAGE = "This page is older than the server. Load it again to see the app.";
export const LEFT = "The app wanted to go to another address. That is blocked here.";

export interface AppViewProps {
  readonly app: AppInfo;
  /** It stays loaded while a file or another page covers it. */
  readonly hidden: boolean;
  /** On a narrow window it is in place of the chat. */
  readonly alone: boolean;
  /** Gives the app its address in this page. */
  readonly show: (id: string) => Promise<unknown>;
  /** Finds the line of what the app said. */
  readonly find: (id: string, clues: Readonly<Record<string, unknown>>) => Promise<unknown>;
  /** The pick goes above the message box. Nothing is sent. */
  readonly onPicked: (picked: Picked) => void;
  readonly onClose: () => void;
}

export function AppView({ app, hidden, alone, show, find, onPicked, onClose }: AppViewProps): React.ReactElement {
  const [origin, setOrigin] = React.useState<string | null>(null);
  const [note, setNote] = React.useState("");
  /** A new number is a new frame. */
  const [round, setRound] = React.useState(0);
  const [picking, setPicking] = React.useState(false);
  const [box, setBox] = React.useState<Box | null>(null);
  const [reload, setReload] = React.useState(false);
  const frame = React.useRef<HTMLIFrameElement>(null);
  const waiting = React.useRef<{ readonly id: number; readonly done: (found: Found | null | undefined) => void } | null>(null);
  const lastId = React.useRef(0);
  /** The app is asked what is under the pointer, and whether the user has clicked. */
  const asking = React.useRef(false);
  const clicked = React.useRef(false);

  React.useEffect(() => {
    let left = false;
    show(app.id).then(
      (answer) => {
        if (!left) {
          const at = frameOrigin(answer, window.location);
          setOrigin(at);
          setNote(at === null ? "The app cannot be shown here." : "");
        }
      },
      (error: unknown) => {
        if (!left) {
          setNote(`The app cannot be shown: ${describeApiError(error)}`);
        }
      },
    );
    return () => {
      left = true;
    };
  }, [app.id, round]);

  React.useEffect(() => {
    const answered = (event: MessageEvent): void => {
      const ask = waiting.current;
      const data: unknown = event.data;
      if (
        ask === null ||
        event.origin !== origin ||
        event.source === null ||
        event.source !== frame.current?.contentWindow ||
        (data as { readonly id?: unknown } | null)?.id !== ask.id
      ) {
        return;
      }
      waiting.current = null;
      ask.done(readFound(data));
    };
    const blocked = (event: SecurityPolicyViolationEvent): void => {
      if (event.effectiveDirective !== "frame-src") {
        return;
      }
      // The rules of a page are those of the moment it was loaded.
      const own = origin !== null && event.blockedURI.startsWith(origin);
      setReload(own);
      setNote(own ? OLD_PAGE : LEFT);
    };
    window.addEventListener("message", answered);
    document.addEventListener("securitypolicyviolation", blocked);
    return () => {
      window.removeEventListener("message", answered);
      document.removeEventListener("securitypolicyviolation", blocked);
    };
  }, [origin]);

  const stopPicking = (): void => {
    setPicking(false);
    setBox(null);
  };
  React.useEffect(() => {
    if (hidden) {
      stopPicking();
    }
  }, [hidden]);
  React.useEffect(() => {
    if (!picking) {
      return undefined;
    }
    const escape = (event: KeyboardEvent): void => {
      if (event.key === "Escape") {
        // Elsewhere it would stop the running turn.
        event.preventDefault();
        event.stopImmediatePropagation();
        stopPicking();
        setNote("");
      }
    };
    window.addEventListener("keydown", escape, true);
    return () => window.removeEventListener("keydown", escape, true);
  }, [picking]);

  // An app can take the cursor by itself, for example after it loaded again. What
  // the user types for Konsolai must not go there. The page does not hear of a
  // pointer that is over the app, so a clear sheet lies there and goes away when
  // the pointer reaches it.
  const [over, setOver] = React.useState(false);
  const isOver = React.useRef(false);
  React.useEffect(() => {
    let field: HTMLElement | null = null;
    let tabbed = 0;
    const focused = (event: FocusEvent): void => {
      const target = event.target;
      field = target instanceof HTMLTextAreaElement || target instanceof HTMLInputElement ? target : null;
    };
    const moved = (event: PointerEvent): void => {
      isOver.current = (event.target as Element | null)?.className === "app-view__sheet";
      setOver(isOver.current);
    };
    const pressed = (event: KeyboardEvent): void => {
      tabbed = event.key === "Tab" ? Date.now() : 0;
    };
    const left = (): void => {
      if (document.activeElement === frame.current && field !== null && !isOver.current && Date.now() - tabbed > 500 && window.matchMedia("(hover: hover)").matches) {
        // Only after the browser has given the cursor to the app can it be taken back.
        const back = field;
        window.setTimeout(() => {
          back.blur();
          window.focus();
          back.focus();
        }, 0);
      }
    };
    window.addEventListener("focusin", focused);
    window.addEventListener("pointermove", moved);
    window.addEventListener("keydown", pressed, true);
    // Chromium tells it of the window, Firefox of the field.
    window.addEventListener("blur", left, true);
    return () => {
      window.removeEventListener("focusin", focused);
      window.removeEventListener("pointermove", moved);
      window.removeEventListener("keydown", pressed, true);
      window.removeEventListener("blur", left, true);
    };
  }, []);

  /** null: there is nothing. undefined: no answer, or a newer question. */
  const ask = (x: number, y: number, everything: boolean): Promise<Found | null | undefined> =>
    new Promise((resolve) => {
      const view = frame.current;
      if (view === null || view.contentWindow === null || origin === null) {
        resolve(undefined);
        return;
      }
      const from = view.getBoundingClientRect();
      waiting.current?.done(undefined);
      lastId.current += 1;
      const mine = { id: lastId.current, done: resolve };
      waiting.current = mine;
      view.contentWindow.postMessage({ konsolai: "at", id: mine.id, whole: everything, x: x - from.left - view.clientLeft, y: y - from.top - view.clientTop }, origin);
      window.setTimeout(() => {
        if (waiting.current === mine) {
          waiting.current = null;
        }
        resolve(undefined);
      }, ANSWER_MS);
    });

  const pick = async (x: number, y: number): Promise<void> => {
    if (clicked.current) {
      return;
    }
    clicked.current = true;
    try {
      const found = await ask(x, y, true);
      stopPicking();
      if (found === undefined || found === null) {
        setNote(found === null ? NOTHING_THERE : NO_ANSWER);
        return;
      }
      const picked = readPicked(await find(app.id, found.clues));
      if (picked === null) {
        setNote("Konsolai could not read the answer of the app.");
        return;
      }
      setNote("");
      onPicked(picked);
    } catch (error) {
      setNote(`The element could not be read: ${describeApiError(error)}`);
    } finally {
      clicked.current = false;
    }
  };

  return (
    <aside className="right-panel app-view" aria-label="Your app" hidden={hidden}>
      <header className="app-view__head">
        <button
          type="button"
          className="button button--small app-view__pick"
          aria-pressed={picking}
          disabled={origin === null}
          onClick={() => {
            if (picking) {
              stopPicking();
              setNote("");
            } else {
              setPicking(true);
              setNote(alone ? "Click an element." : "Click an element of your app. Esc ends it.");
            }
          }}
        >
          Pick an element
        </button>
        <p className="app-view__note" role="status">
          {note}
          {reload ? (
            <button type="button" className="button button--ghost button--small" onClick={() => window.location.reload()}>
              Load this page again
            </button>
          ) : null}
        </p>
        <span className="app-view__end">
          <button
            type="button"
            className="icon-button"
            aria-label="Load the app again"
            title="Load the app again"
            onClick={() => {
              stopPicking();
              setNote("");
              setReload(false);
              setRound((number) => number + 1);
            }}
          >
            <IconRefresh />
          </button>
          {alone ? (
            <button type="button" className="button button--ghost button--small" onClick={onClose}>
              Back to the chat
            </button>
          ) : (
            <button type="button" className="icon-button" aria-label="Close the app view" title="Close" onClick={onClose}>
              <IconClose />
            </button>
          )}
        </span>
      </header>
      <div className="app-view__stage">
        {origin !== null ? (
          <iframe
            key={round}
            ref={frame}
            className="app-view__frame"
            title="Your app"
            src={`${origin}/`}
            sandbox="allow-scripts allow-same-origin allow-forms"
            referrerPolicy="no-referrer"
          />
        ) : null}
        {over || picking || origin === null ? null : <div className="app-view__sheet" aria-hidden="true" />}
        {picking ? (
          <div
            className="app-view__glass"
            onPointerMove={(event: React.PointerEvent<HTMLDivElement>) => {
              if (asking.current || clicked.current) {
                return;
              }
              asking.current = true;
              void ask(event.clientX, event.clientY, false).then((found) => {
                asking.current = false;
                setBox(found?.box ?? null);
              });
            }}
            onClick={(event: React.MouseEvent<HTMLDivElement>) => {
              // Only a click of the user, never one that a script made.
              if (event.isTrusted) {
                void pick(event.clientX, event.clientY);
              }
            }}
          >
            {box !== null ? <div className="app-view__box" style={{ left: box.left, top: box.top, width: box.width, height: box.height }} /> : null}
          </div>
        ) : null}
      </div>
    </aside>
  );
}
