import * as React from "react";
import type { PlanData } from "../types";
import type { LiveState } from "../live";
import type { RunningTurnView } from "../turns";
import { planProgress } from "../plan";
import { FileView } from "./FileView";
import type { FetchFile } from "./FileView";
import { RunningList } from "./RunningIndicator";
import { IconCheck, IconClose } from "../icons";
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
  return (
    <aside className="right-panel" id="details-panel" aria-label="Details">
      <header className="right-panel__header">
        <h2>Details</h2>
        <button type="button" className="icon-button" onClick={onClose} aria-label="Close details">
          <IconClose />
        </button>
      </header>
      {plan !== null ? (
        <section className="right-panel__section" aria-labelledby="right-panel-plan">
          <h3 id="right-panel-plan">
            Plan <span className="muted">{progress.done}/{progress.total}</span>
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
                    <span className="plan-progress__mark" aria-hidden="true">
                      {item.done ? <IconCheck /> : "○"}
                    </span>
                    <span className="plan-progress__label">{item.label}</span>
                    <span className="tag tag--plan">{item.kind}</span>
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
        <h3 id="right-panel-running">Running</h3>
        {views.length === 0 ? (
          <p className="muted">Nothing is running.</p>
        ) : (
          <RunningList views={views} onFocus={onFocus} onStop={onStop} />
        )}
      </section>
    </aside>
  );
}
