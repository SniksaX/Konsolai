import * as React from "react";
import { copyText } from "../clipboard";
import { splitCodeBlocks } from "../markdown";
import { cx } from "../format";
import { IconCheck, IconCopy } from "../icons";

/**
 * CopyButton writes text to the clipboard and shows Copied/Copy failed for a
 * moment. The state change is client-only; SSR renders the idle button.
 */
export function CopyButton({ text, label }: { readonly text: string; readonly label: string }): React.ReactElement {
  const [state, setState] = React.useState<"idle" | "copied" | "failed">("idle");
  const timer = React.useRef<number | null>(null);
  React.useEffect(() => {
    return () => {
      if (timer.current !== null) {
        window.clearTimeout(timer.current);
      }
    };
  }, []);
  const onCopy = (): void => {
    void copyText(text).then((ok) => {
      setState(ok ? "copied" : "failed");
      if (timer.current !== null) {
        window.clearTimeout(timer.current);
      }
      timer.current = window.setTimeout(() => {
        setState("idle");
        timer.current = null;
      }, 1500);
    });
  };
  const status = state === "copied" ? "Copied" : state === "failed" ? "Copy failed" : "Copy";
  return (
    <button
      type="button"
      className="button button--ghost button--small code-copy"
      onClick={onCopy}
      aria-label={state === "idle" ? label : `${label}: ${status}`}
    >
      {state === "copied" ? <IconCheck /> : <IconCopy />} {status}
    </button>
  );
}

export interface CodeBlockProps {
  /** Language name for the label and the language-* class. */
  readonly language?: string;
  /** Server-sanitized code HTML (chroma spans allowed); empty for live text. */
  readonly html?: string;
  /** Plain code text used for rendering when html is empty and always for copy. */
  readonly text: string;
}

/** CodeBlock is a fenced code block with a language label and a Copy button. */
export function CodeBlock({ language = "", html = "", text }: CodeBlockProps): React.ReactElement {
  const safeLanguage = typeof language === "string" ? language : "";
  const safeHtml = typeof html === "string" ? html : "";
  const safeText = typeof text === "string" ? text : "";
  return (
    <div className="code-block">
      <div className="code-block__bar">
        <span className="code-block__lang">{safeLanguage.length > 0 ? safeLanguage : "code"}</span>
        <CopyButton text={safeText} label={safeLanguage.length > 0 ? `Copy ${safeLanguage} code` : "Copy code"} />
      </div>
      <pre className={cx("code-block__pre", safeLanguage.length > 0 && `language-${safeLanguage}`)}>
        {safeHtml.length > 0 ? (
          // Server-sanitized code markup: chroma/goldmark classes only.
          <code dangerouslySetInnerHTML={{ __html: safeHtml }} />
        ) : (
          <code>{safeText}</code>
        )}
      </pre>
    </div>
  );
}

/**
 * MarkdownBlock renders the server-sanitized markdown HTML, lifting every
 * <pre><code> fence into a CodeBlock with its own Copy button.
 */
export function MarkdownBlock({ html, className }: { readonly html: string; readonly className?: string }): React.ReactElement {
  const parts = splitCodeBlocks(html);
  return (
    <div className={cx("markdown", className)}>
      {parts.map((part, index) =>
        part.kind === "code" ? (
          <CodeBlock key={`code-${index}`} language={part.language} html={part.html} text={part.text} />
        ) : (
          <div key={`html-${index}`} className="markdown__segment" dangerouslySetInnerHTML={{ __html: part.html }} />
        ),
      )}
    </div>
  );
}
