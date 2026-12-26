import * as React from "react";
import { withoutColors } from "../answerView";
import { appAddress, appWords, readAppOutput } from "../apps";
import type { AppInfo } from "../apps";
import { cx, reveal } from "../format";
import "../styles/composer.css";
import { Dialog } from "./Dialog";

export interface AppBarProps {
  readonly app: AppInfo;
  readonly onOutput: () => void;
  /** Shows the app in this page or takes it away; undefined while that is not possible. */
  readonly onShow?: () => void;
  readonly shown?: boolean;
  /** Stops the app, or takes the bar of an ended one away. */
  readonly onStop: () => Promise<void>;
  /** Asks to start an app again that the memory limit stopped; undefined while that is not possible. */
  readonly onAgain?: () => void;
}

/** AppBar stands over the message box while an app of the project runs, and after it ended. */
export function AppBar({ app, onOutput, onShow, shown = false, onStop, onAgain }: AppBarProps): React.ReactElement {
  const [stopping, setStopping] = React.useState(false);
  const ended = app.state === "ended";
  const address = ended ? null : appAddress(app.url);
  return (
    <section className={cx("app-bar", `app-bar--${app.state}`)} aria-label="Your app" title={app.command}>
      <span className="app-bar__dot" aria-hidden="true" />
      <p className="app-bar__text" role="status">
        {appWords(app)}
        {address === null ? null : address.href !== null ? (
          <>
            {" "}
            <a className="app-bar__link" href={address.href} target="_blank" rel="noopener">
              {address.text}
            </a>
          </>
        ) : (
          <>
            {" "}
            <span className="app-bar__address">{address.text}</span>
          </>
        )}
      </p>
      <span className="app-bar__actions">
        {ended && app.reason.length > 0 && onAgain !== undefined ? (
          <button type="button" className="button button--ghost" onClick={onAgain}>
            Start again
          </button>
        ) : null}
        {onShow !== undefined && address !== null ? (
          <button type="button" className="button button--ghost" aria-pressed={shown} onClick={onShow}>
            {shown ? "Hide app" : "Show app"}
          </button>
        ) : null}
        <button type="button" className="button button--ghost" onClick={onOutput}>
          Show output
        </button>
        <button
          type="button"
          className="button button--ghost"
          aria-label={ended ? "Close the line of the app" : "Stop the app"}
          disabled={stopping}
          aria-busy={stopping}
          onClick={() => {
            setStopping(true);
            void onStop().finally(() => {
              setStopping(false);
            });
          }}
        >
          {ended ? "Close" : "Stop"}
        </button>
      </span>
    </section>
  );
}

const OUTPUT_POLL_MS = 2000;

export interface AppOutputDialogProps {
  readonly command: string;
  /** Its output can still grow. */
  readonly alive: boolean;
  readonly load: () => Promise<unknown>;
  readonly onClose: () => void;
}

/** AppOutputDialog shows the last output of the app, and follows it while it is open. */
export function AppOutputDialog({ command, alive, load, onClose }: AppOutputDialogProps): React.ReactElement {
  const [output, setOutput] = React.useState<ReturnType<typeof readAppOutput>>(null);
  const [failed, setFailed] = React.useState(false);
  const loadRef = React.useRef(load);
  loadRef.current = load;
  React.useEffect(() => {
    let closed = false;
    let busy = false;
    const read = (): void => {
      if (busy) {
        return;
      }
      busy = true;
      loadRef.current().then(
        (answer) => {
          busy = false;
          if (!closed) {
            setOutput(readAppOutput(answer));
            setFailed(false);
          }
        },
        () => {
          busy = false;
          if (!closed) {
            setFailed(true);
          }
        },
      );
    };
    read();
    const timer = alive ? window.setInterval(() => {
      if (document.visibilityState === "visible") {
        read();
      }
    }, OUTPUT_POLL_MS) : undefined;
    return () => {
      closed = true;
      if (timer !== undefined) {
        window.clearInterval(timer);
      }
    };
  }, [alive]);
  const text = output === null ? "" : reveal(withoutColors(output.text)).replace(/\n+$/, "");
  // The newest lines stay in view, unless the user scrolled up to read.
  const box = React.useRef<HTMLPreElement>(null);
  const length = React.useRef(0);
  React.useLayoutEffect(() => {
    const element = box.current;
    if (element !== null && (length.current === 0 || length.current - element.scrollTop - element.clientHeight < 40)) {
      element.scrollTop = element.scrollHeight;
    }
    length.current = element?.scrollHeight ?? 0;
  }, [text]);
  return (
    <Dialog title="Output of your app" onClose={onClose}>
      <p className="app-output__command">
        <code>{command}</code>
      </p>
      {failed ? <p role="alert">The output could not be read.</p> : null}
      {output?.truncated === true ? <p className="app-output__note">Only the last part is shown.</p> : null}
      {text.length > 0 ? (
        <pre className="app-output" tabIndex={0} aria-label="Output" ref={box}>
          {text}
        </pre>
      ) : output !== null ? (
        <p className="app-output__note">It has printed nothing yet.</p>
      ) : null}
    </Dialog>
  );
}
