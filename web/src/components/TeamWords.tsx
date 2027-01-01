// What a member of a team says, as formatted text.
import * as React from "react";

import { answerHtmlFromMarkdown } from "../markdown";
import { MarkdownBlock } from "./CodeBlock";

/** The files are in the copies of the team, so a name of one is no link. */
const noLink = (): null => null;

export function TeamWords({ text, label }: { readonly text: string; readonly label: string }): React.ReactElement {
  return (
    <section className="answer" aria-label={label}>
      <div className="answer__body">
        <MarkdownBlock html={answerHtmlFromMarkdown(text)} resolveFileLinks={noLink} />
      </div>
    </section>
  );
}
