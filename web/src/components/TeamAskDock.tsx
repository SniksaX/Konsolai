// The question of a team, in the conversation of the general lead that follows it.
import * as React from "react";

import type { TeamAsk } from "../generalLead";
import type { Decision } from "../types";
import { QuestionCard } from "./QuestionCards";

export interface TeamAskDockProps {
  readonly asks: readonly TeamAsk[];
  /** The id of the question whose answer is on its way, or "". */
  readonly answering: string;
  readonly onAnswer: (ask: TeamAsk, decision: Decision, text?: string) => void;
  readonly onOpen: (sessionId: string) => void;
}

export function TeamAskDock({ asks, answering, onAnswer, onOpen }: TeamAskDockProps): React.ReactElement | null {
  const ask = asks[0];
  return ask === undefined ? null : (
    <section className="ask-dock team-ask" aria-label={`${ask.team} asks you`}>
      <p className="team-ask__who">
        <span>
          <strong>{ask.team}</strong> asks you
          {asks.length > 1 ? `, and ${asks.length - 1} more after it` : ""}
        </span>
        <button type="button" className="button button--ghost button--small" onClick={() => onOpen(ask.sessionId)}>
          Open its conversation
        </button>
      </p>
      <QuestionCard
        key={ask.question.question_id}
        question={ask.question}
        plan={null}
        board={ask.board}
        answering={answering === ask.question.question_id}
        onAnswer={(decision, text) => onAnswer(ask, decision, text)}
        // From here no key stops a team. That is a click in its own conversation.
        onCancel={() => onOpen(ask.sessionId)}
      />
    </section>
  );
}
