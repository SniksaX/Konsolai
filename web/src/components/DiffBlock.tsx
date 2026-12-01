import * as React from "react";
import { diffLinePrefix, parseUnifiedDiff } from "../diff";
import type { DiffLineKind } from "../diff";
import { CopyButton } from "./CodeBlock";

export interface DiffBlockProps {
  readonly diff: string;
  readonly path: string;
  /** R2 already capped the diff; the marker is part of the text. */
  readonly truncated?: boolean;
  /** Original byte size when the server reported one. */
  readonly bytes?: number | null;
}

const LINE_CLASS: Record<DiffLineKind, string> = {
  add: "diff-line diff-line--add",
  del: "diff-line diff-line--del",
  context: "diff-line diff-line--context",
  hunk: "diff-line diff-line--hunk",
  meta: "diff-line diff-line--meta",
};

/** DiffBlock renders one unified diff with highlighted lines and a Copy button. */
export function DiffBlock({ diff, path, truncated = false, bytes = null }: DiffBlockProps): React.ReactElement {
  const safeDiff = typeof diff === "string" ? diff : "";
  const safePath = typeof path === "string" ? path : "file";
  const parsed = parseUnifiedDiff(safeDiff);
  return (
    <div className="diff">
      <div className="diff__bar">
        <span className="diff__path">{safePath}</span>
        {truncated ? <span className="badge badge--warn">truncated by server</span> : null}
        <CopyButton text={safeDiff} label={`Copy diff for ${safePath}`} />
      </div>
      {parsed.lines.length === 0 ? (
        <p className="muted diff__empty">No diff was recorded for this file.</p>
      ) : (
        <pre className="diff__body" aria-label={`Diff for ${safePath}`}>
          <code>
            {parsed.lines.map((line, index) => (
              <span key={`${index}-${line.kind}`} className={LINE_CLASS[line.kind]}>
                {diffLinePrefix(line.kind)}
                {line.text}
                {"\n"}
              </span>
            ))}
          </code>
        </pre>
      )}
      {truncated ? (
        <p className="muted diff__note">
          The server capped this diff{bytes !== null ? ` (${bytes} bytes total)` : ""}; the marker inside the text is the end of
          the stored diff.
        </p>
      ) : null}
    </div>
  );
}
