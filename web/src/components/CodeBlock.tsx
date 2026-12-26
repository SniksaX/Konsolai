import * as React from "react";
import { copyText } from "../clipboard";
import { hardenMarkdownHtml, linkifyFileRefsInHtml, splitCodeBlocks } from "../markdown";
import type { FileLinkResolver } from "../markdown";
import { cx } from "../format";
import { IconCheck, IconCopy } from "../icons";

/**
 * CopyButton writes text to the clipboard and shows Copied/Copy failed for a
 * moment. The state change is client-only; SSR renders the idle button.
 */
/** useCopied copies and says for a moment how it went: a click without an answer looks lost. */
export function useCopied(copy: () => Promise<boolean> | void): readonly ["idle" | "copied" | "failed", () => void] {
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
    void Promise.resolve(copy()).then((ok) => {
      setState(ok !== false ? "copied" : "failed");
      if (timer.current !== null) {
        window.clearTimeout(timer.current);
      }
      timer.current = window.setTimeout(() => {
        setState("idle");
        timer.current = null;
      }, 1500);
    });
  };
  return [state, onCopy];
}

export function CopyButton({ text, label }: { readonly text: string; readonly label: string }): React.ReactElement {
  const [state, onCopy] = useCopied(() => copyText(text));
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

/** CodeBlock is a fenced code block with a language label, wrap toggle and Copy. */
export function CodeBlock({ language = "", html = "", text }: CodeBlockProps): React.ReactElement {
  const safeLanguage = typeof language === "string" ? language : "";
  const safeHtml = typeof html === "string" ? html : "";
  const safeText = typeof text === "string" ? text : "";
  const [wrap, setWrap] = React.useState(false);
  return (
    <div className={cx("code-block", wrap && "code-block--wrap")}>
      <div className="code-block__bar">
        <span className="code-block__lang">{safeLanguage.length > 0 ? safeLanguage : "code"}</span>
        <span className="code-block__tools">
          <button
            type="button"
            className="button button--ghost button--small code-wrap"
            aria-pressed={wrap}
            aria-label="Toggle code wrapping"
            onClick={() => {
              setWrap((value) => !value);
            }}
          >
            {wrap ? "No wrap" : "Wrap"}
          </button>
          <CopyButton text={safeText} label={safeLanguage.length > 0 ? `Copy ${safeLanguage} code` : "Copy code"} />
        </span>
      </div>
      <pre className={cx("code-block__pre", wrap && "code-block__pre--wrap", safeLanguage.length > 0 && `language-${safeLanguage}`)}>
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

export interface MarkdownBlockProps {
  /** Server-sanitized markdown HTML. */
  readonly html: string;
  readonly className?: string;
  /** Workspace root: file references inside it become clickable. */
  readonly workspaceRoot?: string;
  /** Click-through for a resolved file link (App wires this to the editor). */
  readonly onOpenFile?: (path: string, lineStart: number | null, lineEnd: number | null) => void;
  /** Optional server-backed resolver; defaults to the in-workspace rule. */
  readonly resolveFileLinks?: FileLinkResolver;
}

/**
 * MarkdownBlock renders the server-sanitized markdown HTML, hardens it again on
 * the client, lifts every <pre><code> fence into a CodeBlock with its own
 * language label, wrap toggle and Copy button, and turns readable in-workspace
 * file references into clickable file links.
 */
export function MarkdownBlock({ html, className, workspaceRoot = "", onOpenFile, resolveFileLinks }: MarkdownBlockProps): React.ReactElement {
  const safeHtml = typeof html === "string" ? html : "";
  const parts = splitCodeBlocks(hardenMarkdownHtml(safeHtml));
  const onFileLinkClick = (event: React.MouseEvent<HTMLDivElement>): void => {
    const target = event.target as HTMLElement | null;
    const anchor = target?.closest?.(".file-link") as HTMLElement | null;
    if (anchor === null || anchor === undefined) {
      return;
    }
    const path = anchor.getAttribute("data-file-path") ?? "";
    if (path.length === 0) {
      return;
    }
    event.preventDefault();
    const startText = anchor.getAttribute("data-line-start");
    const endText = anchor.getAttribute("data-line-end");
    onOpenFile?.(
      path,
      startText === null ? null : Number(startText),
      endText === null ? null : Number(endText),
    );
  };
  return (
    <div className={cx("markdown", className)} onClick={onFileLinkClick}>
      {parts.map((part, index) =>
        part.kind === "code" ? (
          <CodeBlock key={`code-${index}`} language={part.language} html={part.html} text={part.text} />
        ) : (
          <div
            key={`html-${index}`}
            className="markdown__segment"
            dangerouslySetInnerHTML={{ __html: linkifyFileRefsInHtml(part.html, workspaceRoot, resolveFileLinks) }}
          />
        ),
      )}
    </div>
  );
}

/** WithCode shows a line of plain text with its `code` parts as code. */
export function WithCode({ text }: { readonly text: string }): React.ReactElement {
  const parts = text.split(/`([^`]+)`/);
  return <>{parts.map((part, index) => (index % 2 === 1 ? <code key={index}>{part}</code> : part))}</>;
}
