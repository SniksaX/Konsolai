import * as React from "react";
import type { PlanData, SessionDetail } from "../types";
import type { LiveState } from "../live";
import type { RunningTurnView } from "../turns";
import { planProgress } from "../plan";
import { cx, formatTokens } from "../format";
import { Glyph } from "../glyphs";
import { turnStages } from "../stages";
import type { Stage } from "../stages";
import { percent, statusView } from "../status";
import "../styles/side.css";
import { FileView } from "./FileView";
import type { FetchFile } from "./FileView";
import { RunningList } from "./RunningIndicator";
import { IconClose } from "../icons";
import type { AgentRowView } from "../agents";
import { AgentMirror } from "./AgentsSection";

/**
 * RightPanelFile is the file view the page opens in place of the Details
 * content. The Lead keeps the selected file in App.tsx and passes it here; a
 * null file keeps the historical Details content untouched.
 */
export interface RightPanelFile {
  readonly sessionId: string;
  readonly path: string;
  readonly lineStart?: number;
  readonly lineEnd?: number;
  readonly filesCapability?: boolean;
  /** Back arrow: return to the Details content. */
  readonly onBack: () => void;
  /** Present only when this session changed the file (opens the diff view). */
  readonly onOpenChanges?: (path: string) => void;
  /** Injected fetch (Lead wires the api client); nil uses same-origin fetch. */
  readonly fetchFile?: FetchFile;
}

export interface RightPanelProps {
  readonly open: boolean;
  readonly plan: PlanData | null;
  readonly live: LiveState | undefined;
  readonly views: readonly RunningTurnView[];
  readonly onFocus: (sessionId: string) => void;
  readonly onStop: (turnId: string) => void;
  readonly onClose: () => void;
  /** WEB-32 A3: when set, the panel shows the file view instead of Details. */
  readonly file?: RightPanelFile | null;
  /** v0.8: the read-only scouts of the selected session, with Stop. */
  readonly agents?: readonly AgentRowView[];
  readonly onStopAgent?: (agentId: string) => void;
  readonly onRenameAgent?: (agentId: string, name: string) => void;
  /** v0.9.0: open one agent's own view. */
  readonly onOpenAgent?: (agentId: string) => void;
  /** The session with its stored turns, for the stages and the context. */
  readonly session?: SessionDetail | null;
  readonly turnActive?: boolean;
}

function Stages({ stages }: { readonly stages: readonly Stage[] }): React.ReactElement {
  return (
    <section className="right-panel__section" aria-labelledby="right-panel-turn">
      <h3 id="right-panel-turn">This turn</h3>
      <ol className="stages">
        {stages.map((stage) => (
          <li key={stage.label} className={cx("stage", `stage--${stage.state}`)} {...(stage.state === "now" || stage.state === "you" ? { "aria-current": "step" as const } : {})}>
            <span className="stage__mark" aria-hidden="true" />
            <span className="stage__label">
              {stage.label}
              <span className="sr-only">, {STAGE_WORDS[stage.state]}</span>
            </span>
            <span className="stage__note">{stage.note}</span>
          </li>
        ))}
      </ol>
    </section>
  );
}

const STAGE_WORDS: Readonly<Record<Stage["state"], string>> = {
  done: "done",
  now: "running",
  you: "waits for you",
  bad: "failed",
  warn: "look at it",
  next: "not yet",
};

function Places({ places }: { readonly places: LiveState["places"] }): React.ReactElement | null {
  const rows = [
    { label: "In the sealed copy", count: places.sealed, tone: "" },
    { label: "With network, you allowed it", count: places.network, tone: "warn" },
    { label: "Outside the sandbox", count: places.host, tone: "bad" },
  ];
  if (rows.every((row) => row.count === 0)) {
    return null;
  }
  return (
    <section className="right-panel__section" aria-labelledby="right-panel-places">
      <h3 id="right-panel-places">Where commands ran</h3>
      <dl className="places">
        {rows.map((row) => (
          <div key={row.label}>
            <dt>{row.label}</dt>
            <dd className={row.count === 0 ? "places__none" : row.tone.length > 0 ? `places__${row.tone}` : undefined}>{row.count}</dd>
          </div>
        ))}
      </dl>
    </section>
  );
}

const CELLS = 24;

function Context({ fill, used, window }: { readonly fill: number; readonly used: number; readonly window: number }): React.ReactElement {
  const on = fill > 0 ? Math.max(1, Math.round(fill * CELLS)) : 0;
  return (
    <section className="right-panel__section" aria-labelledby="right-panel-context">
      <h3 id="right-panel-context">
        Context{" "}
        <span className="right-panel__side" title={`${formatTokens(used)} of ${formatTokens(window)} tokens`}>
          {percent(fill)}
        </span>
      </h3>
      <div
        className={cx("cells", fill >= 0.9 ? "cells--full" : fill >= 0.7 ? "cells--high" : null)}
        role="img"
        aria-label={`${percent(fill)} of the context window used`}
      >
        {Array.from({ length: CELLS }, (_, index) => (
          <span key={index} className={cx("cells__cell", index < on && "cells__cell--on")} />
        ))}
      </div>
    </section>
  );
}

/**
 * RightPanel is the collapsible side panel (R4): the approved plan with live
 * progress and the Running section (R13). On narrow windows CSS turns it into
 * a full overlay with the close button.
 */
export function RightPanel({
  open,
  plan,
  live,
  views,
  onFocus,
  onStop,
  onClose,
  file,
  agents = [],
  onStopAgent = () => undefined,
  onRenameAgent,
  onOpenAgent,
  session = null,
  turnActive = false,
}: RightPanelProps): React.ReactElement | null {
  if (!open) {
    return null;
  }
  if (file !== undefined && file !== null) {
    return (
      <aside className="right-panel right-panel--file" id="details-panel" aria-label="File">
        <FileView
          sessionId={file.sessionId}
          path={file.path}
          lineStart={file.lineStart}
          lineEnd={file.lineEnd}
          filesCapability={file.filesCapability}
          onClose={onClose}
          onBack={file.onBack}
          onOpenChanges={file.onOpenChanges}
          fetchFile={file.fetchFile}
        />
      </aside>
    );
  }
  const progress = planProgress(plan, live);
  const stages = turnStages(session, live, turnActive);
  const status = statusView(
    Array.isArray(session?.turns) ? session.turns : [],
    live !== undefined ? { trajectory: Array.isArray(live.trajectory) ? live.trajectory : [], contextWindow: live.contextWindow ?? null, lastPromptTokens: live.lastPromptTokens ?? null } : null,
    turnActive,
  );
  const others = views.filter((view) => view.sessionId !== session?.id);
  return (
    <aside className="right-panel" id="details-panel" aria-label="Details">
      <header className="right-panel__header">
        <h2 className="sr-only">Details</h2>
        <button type="button" className="icon-button" onClick={onClose} aria-label="Close details">
          <IconClose />
        </button>
      </header>
      {stages !== null ? <Stages stages={stages} /> : null}
      {live !== undefined && live.places !== undefined ? <Places places={live.places} /> : null}
      {status.contextFill !== null ? <Context fill={status.contextFill} used={status.lastPromptTokens ?? 0} window={status.contextWindow ?? 0} /> : null}
      {plan !== null ? (
        <section className="right-panel__section" aria-labelledby="right-panel-plan">
          <h3 id="right-panel-plan">
            Plan <span className="right-panel__side">{progress.done}/{progress.total}</span>
          </h3>
          {progress.files.length > 0 || progress.commands.length > 0 ? (
            <ul className="plan-progress">
              {(() => {
                const currentLabel = progress.current?.label ?? null;
                const items = [
                  ...progress.files.map((item) => ({ ...item, kind: "file" })),
                  ...progress.commands.map((item) => ({ ...item, kind: "command" })),
                ];
                return items.map((item) => (
                  <li
                    key={`${item.kind}-${item.label}`}
                    className={
                      item.done
                        ? "plan-progress__item plan-progress__item--done"
                        : item.label === currentLabel
                          ? "plan-progress__item plan-progress__item--current"
                          : "plan-progress__item"
                    }
                  >
                    <span aria-hidden="true">
                      {item.done ? <Glyph name="ok" size={12} /> : <span className="plan-progress__open" />}
                    </span>
                    <span className="plan-progress__label">{item.label}</span>
                    <span className="plan-progress__kind">{item.kind}</span>
                  </li>
                ));
              })()}
            </ul>
          ) : (
            <p className="muted">No files or commands in this plan.</p>
          )}
        </section>
      ) : null}
      {agents.length > 0 ? (
        <section className="right-panel__section" aria-labelledby="right-panel-agents">
          <h3 id="right-panel-agents">Agents</h3>
          <AgentMirror rows={agents} onStop={onStopAgent} {...(onRenameAgent !== undefined ? { onRename: onRenameAgent } : {})} {...(onOpenAgent !== undefined ? { onOpen: onOpenAgent } : {})} />
        </section>
      ) : null}
      <section className="right-panel__section" aria-labelledby="right-panel-running">
        <h3 id="right-panel-running">{others.length > 0 && others.length < views.length ? "Running, all sessions" : "Running"}</h3>
        {views.length === 0 ? (
          <p className="muted">Nothing is running.</p>
        ) : (
          <RunningList views={views} onFocus={onFocus} onStop={onStop} />
        )}
      </section>
    </aside>
  );
}
