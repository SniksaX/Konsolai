import * as React from "react";
import { Glyph } from "../glyphs";
import { planNote } from "../shownPlan";
import type { PlanAnswer, ShownPlan } from "../shownPlan";
import type { ShowPlan } from "../types";
import "../styles/ask.css";
import { WithCode } from "./CodeBlock";

/** PlanOutline is the numbered steps of a plan, what and how, and the text under them. */
export function PlanOutline({ plan }: { readonly plan: ShowPlan }): React.ReactElement {
  const note = planNote(plan);
  return (
    <>
      <ol className="plan-steps" aria-label="Steps">
        {plan.steps.map((step, index) => (
          <li key={`${index}-${step.what}`}>
            <span>
              <WithCode text={step.what} />
              {step.how.length > 0 ? (
                <>
                  {" "}
                  <span className="plan-steps__how">
                    <WithCode text={step.how} />
                  </span>
                </>
              ) : null}
            </span>
          </li>
        ))}
      </ol>
      {note.length > 0 ? <p className="plan__note">{note}</p> : null}
    </>
  );
}

const ANSWERED: Readonly<Record<PlanAnswer, string>> = {
  approved: "Plan approved",
  changed: "You asked for another plan",
  stopped: "Plan not built",
  shown: "Plan shown",
};

/** ShownPlanLine is a plan that was answered: one quiet line, which opens the plan. */
export function ShownPlanLine({ shown }: { readonly shown: ShownPlan }): React.ReactElement {
  const [open, setOpen] = React.useState(false);
  const answer = shown.answer ?? "shown";
  const more = answer === "changed" ? shown.text : shown.plan.title;
  return (
    <section className="card--plan-approved" aria-label="Plan">
      <button
        type="button"
        className="plan-approved__summary"
        aria-expanded={open}
        onClick={() => {
          setOpen(!open);
        }}
      >
        <Glyph name={answer === "approved" ? "ok" : "dot"} />
        <span className="plan-approved__text">
          {ANSWERED[answer]}
          {more.length > 0 ? <span className="plan-approved__more"> {more}</span> : null}
        </span>
        <span className="plan-approved__toggle">{open ? "Hide" : "Show"}</span>
      </button>
      {open ? (
        <div className="plan">
          <PlanOutline plan={shown.plan} />
        </div>
      ) : null}
    </section>
  );
}

/** StoppedPlan stays open in the chat, because the next message can bring the plan back. */
export function StoppedPlan({ plan }: { readonly plan: ShowPlan }): React.ReactElement {
  return (
    <section className="plan plan--stopped" aria-label="Plan that was not built">
      <h2>{plan.title.length > 0 ? plan.title : "Plan"}</h2>
      <PlanOutline plan={plan} />
      <p className="card__quiet">Not built. Write &quot;continue&quot; to see this plan again.</p>
    </section>
  );
}
