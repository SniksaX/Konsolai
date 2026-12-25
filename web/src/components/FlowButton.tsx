// Try first or Plan first: one quiet button of the composer that switches.
import * as React from "react";

import type { AgentFlow } from "../home";
import "../styles/home.css";

const NAMES: Readonly<Record<AgentFlow, string>> = { try_first: "Try first", plan_first: "Plan first" };

export interface FlowButtonProps {
  /** null: the server did not say it, so there is nothing to switch. */
  readonly flow: AgentFlow | null;
  readonly saving?: boolean;
  readonly disabled?: boolean;
  /** There is no sandbox, so a turn asks for a plan although the setting is Try first. */
  readonly noSandbox?: boolean;
  readonly onChange: (next: AgentFlow) => void;
}

export function FlowButton({ flow, saving = false, disabled = false, noSandbox = false, onChange }: FlowButtonProps): React.ReactElement | null {
  if (flow === null) {
    return null;
  }
  if (flow === "try_first" && noSandbox) {
    return (
      <span className="flow-switch">
        <button type="button" className="flow-switch__button" aria-label="Flow: Plan first. Try first needs the sandbox" title="Try first needs the sandbox" disabled>
          {NAMES.plan_first}
        </button>
      </span>
    );
  }
  const next: AgentFlow = flow === "try_first" ? "plan_first" : "try_first";
  return (
    <span className="flow-switch">
      {/* aria-disabled, not disabled, while it saves: the button keeps the keyboard focus. */}
      <button
        type="button"
        className="flow-switch__button"
        aria-label={`Flow: ${NAMES[flow]}. Click to switch to ${NAMES[next]}`}
        title="Counts from the next turn"
        disabled={disabled}
        aria-disabled={saving}
        onClick={() => {
          if (!saving) {
            onChange(next);
          }
        }}
      >
        {NAMES[flow]}
      </button>
      {/* A new label on the focused button is not read out; a status is, also when a failed save turns it back. */}
      <span className="sr-only" role="status">
        Flow: {NAMES[flow]}
      </span>
    </span>
  );
}
