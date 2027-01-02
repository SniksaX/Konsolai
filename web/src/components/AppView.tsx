// The running app beside the chat, on a phone in place of it.
//
// The app runs in a closed frame at an address of its own: it cannot leave it,
// open a window or change the page around it. Nothing lies over it, so a click
// goes to the app. Only while the user picks does a sheet of glass lie there: the
// click is then Konsolai's own and the app does not react to it. The app is only
// asked what is at that point. A question of Konsolai never appears in here, and
// the border always shows where the app ends.
import * as React from "react";

import { describeApiError } from "../api";
import { guardFocus } from "../appFocus";
import type { AppInfo } from "../apps";
import { IconClose, IconRefresh } from "../icons";
import { frameOrigin, readBuilt, readDev, readFound, readPicked } from "../pick";
import type { Box, Found, Picked } from "../pick";
import "../styles/appview.css";

const ANSWER_MS = 1500;
/** An app needs a moment after it loaded before it says how it was built. */
const ABOUT_MS = [300, 1500];
/** How long the box stays around the element that was picked. */
const SHOWN_MS = 1200;

export const NO_ANSWER = "The app did not answer. It may not allow the script of Konsolai.";
export const NOTHING_THERE = "There is nothing at this point.";
export const GONE = "This element is not there any more. Pick it again.";
export const OLD_PAGE = "This page is older than the server. Load it again to see the app.";
export const LEFT = "The app wanted to go to another address. That is blocked here.";
export const BUILT = "This is the production build, so a pick has no file and line.";

/** An element that is around the picked one; a new number asks again. */
export interface Level {
  readonly up: number;
  readonly number: number;
}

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
  /** The pick goes above the message box. Nothing is sent. names are the element and what is around it. */
  readonly onPicked: (picked: Picked, names: readonly string[], up: number) => void;
  /** What the user wants instead of the picked element. */
  readonly level?: Level | null;
  /** Asks to start the dev version; absent while that cannot be asked. */
  readonly onStartDev?: () => void;
  /** The tab over it has the cross. */
  readonly tabbed?: boolean;
  readonly onClose: () => void;
}

export function AppView({ app, hidden, alone, show, find, onPicked, level = null, onStartDev, tabbed = false, onClose }: AppViewProps): React.ReactElement {
  const [origin, setOrigin] = React.useState<string | null>(null);
  const [note, setNote] = React.useState("");
  /** A new number is a new frame. */
  const [round, setRound] = React.useState(0);
  const [picking, setPicking] = React.useState(false);
  const [found, setFound] = React.useState<Found | null>(null);
  /** The box around what was picked, for a moment. */
  const [shown, setShown] = React.useState<Box | null>(null);
  const [reload, setReload] = React.useState(false);
  const [built, setBuilt] = React.useState(false);
  /** The command of the dev version, when the project has one. */
  const [dev, setDev] = React.useState<string | null>(null);
  const frame = React.useRef<HTMLIFrameElement>(null);
  const waiting = React.useRef<{ readonly id: number; readonly done: (answer: unknown) => void } | null>(null);
  const lastId = React.useRef(0);
  /** The app is asked what is under the pointer, and whether the user has clicked. */
  const asking = React.useRef(false);
  /** Where the pointer went meanwhile. */
  const next = React.useRef<readonly [number, number] | null>(null);
  const clicked = React.useRef(false);

  React.useEffect(() => {
    let left = false;
    show(app.id).then(
      (answer) => {
        if (!left) {
          const at = frameOrigin(answer, window.location);
          setOrigin(at);
          setDev(readDev(answer));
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
      const says = readBuilt(data);
      if (says !== null) {
        setBuilt(says);
      }
      ask.done(data);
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
    next.current = null;
    setPicking(false);
    setFound(null);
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
      }
    };
    window.addEventListener("keydown", escape, true);
    return () => window.removeEventListener("keydown", escape, true);
  }, [picking]);
  React.useEffect(() => guardFocus(() => frame.current), []);
  React.useEffect(() => {
    if (shown === null) {
      return undefined;
    }
    const timer = window.setTimeout(() => setShown(null), SHOWN_MS);
    return () => window.clearTimeout(timer);
  }, [shown]);

  /** undefined: no answer, or a newer question. */
  const ask = (question: Readonly<Record<string, unknown>>): Promise<unknown> =>
    new Promise((resolve) => {
      const app = frame.current?.contentWindow ?? null;
      if (app === null || origin === null) {
        resolve(undefined);
        return;
      }
      waiting.current?.done(undefined);
      lastId.current += 1;
      const mine = { id: lastId.current, done: resolve };
      waiting.current = mine;
      app.postMessage({ ...question, id: mine.id }, origin);
      window.setTimeout(() => {
        if (waiting.current === mine) {
          waiting.current = null;
        }
        resolve(undefined);
      }, ANSWER_MS);
    });
  const at = (x: number, y: number, everything: boolean): Readonly<Record<string, unknown>> => {
    const view = frame.current;
    const from = view?.getBoundingClientRect();
    return { konsolai: "at", whole: everything, x: x - (from?.left ?? 0) - (view?.clientLeft ?? 0), y: y - (from?.top ?? 0) - (view?.clientTop ?? 0) };
  };

  /** Marks what is under the pointer. While the app answers only the last place is kept. */
  const look = (x: number, y: number): void => {
    if (clicked.current) {
      return;
    }
    if (asking.current) {
      next.current = [x, y];
      return;
    }
    asking.current = true;
    void ask(at(x, y, false)).then((answer) => {
      asking.current = false;
      setFound(readFound(answer));
      const last = next.current;
      next.current = null;
      if (last !== null) {
        look(...last);
      }
    });
  };

  const loads = React.useRef<number[]>([]);
  React.useEffect(() => () => loads.current.forEach((timer) => window.clearTimeout(timer)), []);
  const loaded = (): void => {
    loads.current.forEach((timer) => window.clearTimeout(timer));
    loads.current = ABOUT_MS.map((ms) =>
      window.setTimeout(() => {
        // What the user asks comes first, and its answer says the same.
        if (waiting.current === null) {
          void ask({ konsolai: "about" });
        }
      }, ms),
    );
  };

  /** Asks the app for one element and takes it. up is how far around the picked one it is. */
  const take = async (question: Readonly<Record<string, unknown>>, up: number, nothing: string): Promise<void> => {
    if (clicked.current) {
      return;
    }
    clicked.current = true;
    setNote("Reading the element\u2026");
    try {
      const answer = await ask(question);
      const element = readFound(answer);
      if (element === null) {
        setNote(answer === undefined ? NO_ANSWER : nothing);
        return;
      }
      setShown(element.box);
      const picked = readPicked(await find(app.id, element.clues));
      if (picked === null) {
        setNote("Konsolai could not read the answer of the app.");
        return;
      }
      setNote("");
      onPicked(picked, element.names, up);
    } catch (error) {
      setNote(`The element could not be read: ${describeApiError(error)}`);
    } finally {
      clicked.current = false;
    }
  };
  React.useEffect(() => {
    if (level !== null) {
      stopPicking();
      void take({ konsolai: "up", whole: true, up: level.up }, level.up, GONE);
    }
  }, [level]);

  const box = found?.box ?? null;
  return (
    <aside className="right-panel app-view" aria-label="Your app" hidden={hidden}>
      <header className="app-view__head">
        <button
          type="button"
          className="button button--small app-view__pick"
          aria-pressed={picking}
          disabled={origin === null}
          onClick={() => {
            setNote("");
            setShown(null);
            stopPicking();
            setPicking(!picking);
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
          ) : tabbed ? null : (
            <button type="button" className="icon-button" aria-label="Close the app view" title="Close" onClick={onClose}>
              <IconClose />
            </button>
          )}
        </span>
      </header>
      {built && dev !== null ? (
        <p className="app-view__built">
          <span>{BUILT}</span>
          <button type="button" className="button button--primary button--small" title={onStartDev === undefined ? "Something else runs in this session." : dev} disabled={onStartDev === undefined} onClick={onStartDev}>
            Start the dev version
          </button>
        </p>
      ) : null}
      <div className={picking ? "app-view__stage app-view__stage--picking" : "app-view__stage"}>
        {origin !== null ? (
          <iframe
            key={round}
            ref={frame}
            className="app-view__frame"
            title="Your app"
            src={`${origin}/`}
            sandbox="allow-scripts allow-same-origin allow-forms"
            referrerPolicy="no-referrer"
            onLoad={loaded}
          />
        ) : null}
        {shown !== null && !picking ? (
          <div className="app-view__shown" aria-hidden="true">
            <div className="app-view__box" style={shown} />
          </div>
        ) : null}
        {picking ? (
          <>
            <div
              className="app-view__glass"
              onPointerDown={(event: React.PointerEvent<HTMLDivElement>) => {
                // The release counts, also when the hand moved a little.
                event.preventDefault();
                event.currentTarget.setPointerCapture(event.pointerId);
              }}
              onPointerMove={(event: React.PointerEvent<HTMLDivElement>) => look(event.clientX, event.clientY)}
              onPointerUp={(event: React.PointerEvent<HTMLDivElement>) => {
                // Only a click of the user, never one that a script made.
                if (event.isTrusted && event.button === 0) {
                  // One click picks one element: the app has its clicks again at once.
                  stopPicking();
                  void take(at(event.clientX, event.clientY, true), 0, NOTHING_THERE);
                }
              }}
            >
              {box !== null ? (
                <>
                  <div className="app-view__box" style={box} />
                  <p className="app-view__name" style={{ left: Math.max(box.left, 0), ...(box.top > 30 ? { top: box.top - 26 } : { top: Math.max(box.top, 0) + Math.min(box.height, 400) + 4 }) }}>
                    <strong>{found?.name}</strong>
                    {found?.tag !== found?.name ? <code>{`<${found?.tag ?? ""}>`}</code> : null}
                  </p>
                </>
              ) : null}
            </div>
            <p className="app-view__mode" role="status">
              <span>{alone ? "Pick mode is on. Touch one element." : "Pick mode is on. Click one element. Esc ends it."}</span>
              <button type="button" className="button button--small" onClick={stopPicking}>
                Cancel
              </button>
            </p>
          </>
        ) : null}
      </div>
    </aside>
  );
}
