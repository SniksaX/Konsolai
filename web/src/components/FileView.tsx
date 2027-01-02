// WEB-32 A3: the right-panel file viewer.
//
// The panel is read-only. It fetches one workspace-relative file through
// GET /api/sessions/{id}/file (or the injected fetchFile), renders it with line
// numbers and a small dependency-free syntax highlighter, defaults markdown to
// Rendered with a Raw toggle, previews raster images from the server-provided
// data: URI, shows a size-only note for other binaries and a "first 1 MB" note
// for truncated files, and highlights/scrolls to a linked line range.
//
// CSP: no inline styles, no remote URLs, no raw HTML; every node is React
// (text is escaped), images are data: URIs from the same-origin API only, and
// the panel classes live in styles.css (Lead wires the CSS; this file never
// writes a style attribute).
//
// SSR tests render FileViewBody directly for the ready/error/loading states;
// FileView owns the fetch and the client-only effects (Esc, focus, scroll).

import * as React from "react";
import { cx, reveal } from "../format";
import { IconClose, IconCopy, IconFile, IconRefresh } from "../icons";
import { apiFetch } from "../key";
import { workspaceFileURL } from "../mention";
import { MOST_ROWS, readTable, tableMark } from "../table";


/** FetchFile is the one injected fetch the Lead can wire to the web api client. */
export type FetchFile = (sessionId: string, path: string) => Promise<FilePayload>;

/** FilePayload is the GET /file contract (see internal/web/files.go). */
export interface FilePayload {
  readonly path: string;
  readonly size: number;
  readonly binary: boolean;
  readonly truncated: boolean;
  readonly language: string;
  /** Text contents, or a `data:image/...` URI for a raster image. */
  readonly text: string;
}

export type FileViewState =
  | { readonly status: "loading" }
  | { readonly status: "error"; readonly message: string }
  | { readonly status: "ready"; readonly file: FilePayload };

export interface FileViewProps {
  readonly sessionId: string;
  readonly path: string;
  readonly lineStart?: number;
  readonly lineEnd?: number;
  /** Bootstrap capabilities.files; false keeps the panel closed/shut. */
  readonly filesCapability?: boolean;
  readonly onClose: () => void;
  /** The tab over it has the cross. */
  readonly tabbed?: boolean;
  /** Injected fetch (Lead wires the api client); the default is same-origin fetch. */
  readonly fetchFile?: FetchFile;
}

export type MarkdownMode = "rendered" | "raw";

export interface FileViewBodyProps {
  readonly state: FileViewState;
  readonly path: string;
  readonly lineStart?: number;
  readonly lineEnd?: number;
  /** Markdown display mode; defaults to rendered. Raw is the plain lines view. */
  readonly markdownMode?: MarkdownMode;
  readonly onMarkdownModeChange?: (mode: MarkdownMode) => void;
  readonly onRetry?: () => void;
}

const MAX_PREVIEW_LINES = 20_000; // hard DOM bound for pathological files

/** formatFileSize renders one compact human size ("512 B", "2.0 KB", "2.0 MB"). */
export function formatFileSize(size: number): string {
  const bytes = Number.isFinite(size) && size > 0 ? size : 0;
  if (bytes < 1024) {
    return `${Math.round(bytes)} B`;
  }
  if (bytes < 1024 * 1024) {
    return `${(bytes / 1024).toFixed(1)} KB`;
  }
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

// ---- dependency-free syntax highlighting ---------------------------------

interface Token {
  readonly text: string;
  readonly kind: "keyword" | "string" | "comment" | "number" | "tag" | "plain";
}

const KEYWORDS: Record<string, readonly string[]> = {
  go: ["package", "import", "func", "var", "const", "type", "struct", "interface", "return", "if", "else", "for", "range", "switch", "case", "default", "break", "continue", "defer", "go", "select", "map", "chan", "nil", "true", "false", "make", "new"],
  javascript: ["import", "export", "from", "default", "const", "let", "var", "function", "return", "if", "else", "for", "while", "class", "extends", "new", "await", "async", "try", "catch", "finally", "throw", "typeof", "instanceof", "null", "undefined", "true", "false", "this", "interface", "type"],
  typescript: ["import", "export", "from", "default", "const", "let", "var", "function", "return", "if", "else", "for", "while", "class", "extends", "implements", "new", "await", "async", "try", "catch", "finally", "throw", "typeof", "instanceof", "null", "undefined", "true", "false", "this", "interface", "type", "readonly", "as", "satisfies", "enum"],
  python: ["def", "class", "import", "from", "return", "if", "elif", "else", "for", "while", "try", "except", "finally", "with", "as", "lambda", "None", "True", "False", "and", "or", "not", "in", "is", "pass", "raise", "yield", "async", "await"],
  shell: ["if", "then", "else", "elif", "fi", "for", "in", "do", "done", "while", "case", "esac", "function", "return", "local", "export", "set", "unset", "cd", "echo", "exit"],
  sql: ["SELECT", "FROM", "WHERE", "JOIN", "LEFT", "RIGHT", "INNER", "OUTER", "ON", "GROUP", "BY", "ORDER", "LIMIT", "INSERT", "INTO", "VALUES", "UPDATE", "SET", "DELETE", "CREATE", "TABLE", "INDEX", "AS", "AND", "OR", "NOT", "NULL"],
  css: ["@media", "@import", "important", "var", "calc", "color-mix"],
  json: ["true", "false", "null"],
  yaml: ["true", "false", "null"],
  toml: ["true", "false"],
};
KEYWORDS["tsx"] = KEYWORDS["typescript"] ?? [];
KEYWORDS["jsx"] = KEYWORDS["javascript"] ?? [];
KEYWORDS["rust"] = ["fn", "let", "mut", "pub", "use", "struct", "enum", "impl", "trait", "match", "if", "else", "for", "while", "loop", "return", "self", "Self", "true", "false", "None", "Some", "Ok", "Err"];
KEYWORDS["ruby"] = ["def", "class", "module", "end", "if", "else", "elsif", "unless", "while", "do", "yield", "return", "nil", "true", "false", "require"];
KEYWORDS["java"] = ["class", "interface", "public", "private", "protected", "static", "final", "void", "int", "long", "boolean", "String", "new", "return", "if", "else", "for", "while", "try", "catch", "import", "package", "extends", "implements", "null", "true", "false"];
KEYWORDS["c"] = ["int", "char", "void", "long", "short", "unsigned", "signed", "float", "double", "struct", "union", "enum", "typedef", "const", "static", "return", "if", "else", "for", "while", "switch", "case", "break", "continue", "sizeof", "NULL"];
KEYWORDS["cpp"] = [...(KEYWORDS["c"] as readonly string[]), "class", "namespace", "template", "typename", "public", "private", "protected", "new", "delete", "using", "nullptr", "true", "false", "auto"];
KEYWORDS["csharp"] = ["class", "struct", "interface", "public", "private", "protected", "static", "readonly", "void", "int", "string", "bool", "var", "new", "return", "if", "else", "for", "foreach", "while", "try", "catch", "using", "namespace", "null", "true", "false"];
KEYWORDS["swift"] = ["func", "let", "var", "class", "struct", "enum", "protocol", "extension", "if", "else", "guard", "for", "while", "return", "true", "false", "nil", "import", "public", "private"];
KEYWORDS["kotlin"] = ["fun", "val", "var", "class", "object", "interface", "if", "else", "for", "while", "return", "true", "false", "null", "import", "package", "when", "is"];
KEYWORDS["php"] = ["function", "class", "public", "private", "protected", "static", "return", "if", "else", "foreach", "while", "new", "echo", "null", "true", "false"];

/** highlightLine tokenizes one line for the code view (React-safe nodes). */
export function highlightLine(line: string, language: string): React.ReactNode[] {
  const tokens = tokenizeLine(line, language);
  return tokens.map((token, index) =>
    token.kind === "plain" ? (
      <React.Fragment key={index}>{token.text}</React.Fragment>
    ) : (
      <span key={index} className={`file-view__tok file-view__tok--${token.kind}`}>
        {token.text}
      </span>
    ),
  );
}

function tokenizeLine(line: string, language: string): Token[] {
  const keywords = KEYWORDS[language] ?? [];
  const keywordSet = new Set(keywords);
  const commentPrefix = commentStarts(language);
  const tokens: Token[] = [];
  let index = 0;
  let plain = "";
  const flush = (): void => {
    if (plain.length > 0) {
      tokens.push({ text: plain, kind: "plain" });
      plain = "";
    }
  };
  while (index < line.length) {
    const rest = line.slice(index);
    const start = commentPrefix.find((prefix) => rest.startsWith(prefix));
    if (start !== undefined) {
      flush();
      tokens.push({ text: rest, kind: "comment" });
      return tokens;
    }
    const ch = line[index] as string;
    const quote = stringQuote(ch);
    if (quote !== null) {
      flush();
      let end = index + 1;
      while (end < line.length) {
        if (line[end] === "\\") {
          end += 2;
          continue;
        }
        if (line[end] === quote) {
          end += 1;
          break;
        }
        end += 1;
      }
      tokens.push({ text: line.slice(index, Math.min(end, line.length)), kind: "string" });
      index = Math.min(end, line.length);
      continue;
    }
    if (/[0-9]/.test(ch) && (index === 0 || !/[\w$]/.test(line[index - 1] as string))) {
      flush();
      let end = index;
      while (end < line.length && /[0-9a-fA-FxXoObBeE._+-]/.test(line[end] as string)) {
        end += 1;
      }
      tokens.push({ text: line.slice(index, end), kind: "number" });
      index = end;
      continue;
    }
    const identifier = /^[A-Za-z_$][A-Za-z0-9_$]*/.exec(rest);
    if (identifier !== null) {
      flush();
      const word = identifier[0];
      tokens.push({ text: word, kind: keywordSet.has(word) ? "keyword" : "plain" });
      index += word.length;
      continue;
    }
    if (language === "html" || language === "xml" || language === "svg") {
      if (ch === "<") {
        flush();
        const end = line.indexOf(">", index);
        const tag = end < 0 ? line.slice(index) : line.slice(index, end + 1);
        tokens.push({ text: tag, kind: "tag" });
        index += tag.length;
        continue;
      }
    }
    plain += ch;
    index += 1;
  }
  flush();
  return tokens;
}

function commentStarts(language: string): readonly string[] {
  switch (language) {
    case "go":
    case "typescript":
    case "tsx":
    case "javascript":
    case "jsx":
    case "rust":
    case "java":
    case "c":
    case "cpp":
    case "csharp":
    case "swift":
    case "kotlin":
    case "php":
      return ["//"];
    case "python":
    case "ruby":
    case "shell":
    case "yaml":
    case "toml":
      return ["#"];
    case "sql":
      return ["--"];
    default:
      return [];
  }
}

function stringQuote(ch: string): string | null {
  return ch === '"' || ch === "'" || ch === "`" ? ch : null;
}

// ---- small, safe markdown renderer ---------------------------------------

function inlineNodes(text: string): React.ReactNode[] {
  const nodes: React.ReactNode[] = [];
  let index = 0;
  let plain = "";
  const flush = (): void => {
    if (plain.length > 0) {
      nodes.push(plain);
      plain = "";
    }
  };
  while (index < text.length) {
    const rest = text.slice(index);
    const code = /^`([^`]+)`/.exec(rest);
    if (code !== null) {
      flush();
      nodes.push(
        <code key={`code-${index}`} className="file-view__md-code">
          {code[1]}
        </code>,
      );
      index += code[0].length;
      continue;
    }
    const strong = /^\*\*([^*]+)\*\*/.exec(rest) ?? /^__([^_]+)__/.exec(rest);
    if (strong !== null) {
      flush();
      nodes.push(<strong key={`strong-${index}`}>{inlineNodes(strong[1] as string)}</strong>);
      index += strong[0].length;
      continue;
    }
    const strike = /^~~([^~]+)~~/.exec(rest);
    if (strike !== null) {
      flush();
      nodes.push(<del key={`del-${index}`}>{inlineNodes(strike[1] as string)}</del>);
      index += strike[0].length;
      continue;
    }
    const italic = /^\*([^*]+)\*/.exec(rest) ?? /^_([^_]+)_/.exec(rest);
    if (italic !== null) {
      flush();
      nodes.push(<em key={`em-${index}`}>{inlineNodes(italic[1] as string)}</em>);
      index += italic[0].length;
      continue;
    }
    const link = /^\[([^\]]+)\]\((https?:\/\/[^\s)]+)\)/.exec(rest);
    if (link !== null) {
      flush();
      nodes.push(
        <a key={`link-${index}`} href={link[2]} target="_blank" rel="noopener noreferrer">
          {link[1]}
        </a>,
      );
      index += link[0].length;
      continue;
    }
    plain += text[index];
    index += 1;
  }
  flush();
  return nodes;
}

function isTableRow(line: string): boolean {
  return line.trim().startsWith("|") && line.trim().endsWith("|");
}

function isTableSeparator(line: string): boolean {
  return isTableRow(line) && /^\|?[\s:|-]+\|?$/.test(line.trim()) && line.includes("-");
}

function tableCells(line: string): string[] {
  return line
    .trim()
    .replace(/^\|/, "")
    .replace(/\|$/, "")
    .split("|")
    .map((cell) => cell.trim());
}

function renderTable(lines: string[], key: string): React.ReactElement {
  const head = tableCells(lines[0] as string);
  const rows = lines.slice(2).map((line) => tableCells(line));
  return (
    <div key={key} className="table-scroll">
      <table>
        <thead>
          <tr>
            {head.map((cell, index) => (
              <th key={index}>{inlineNodes(cell)}</th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((row, rowIndex) => (
            <tr key={rowIndex}>
              {row.map((cell, cellIndex) => (
                <td key={cellIndex}>{inlineNodes(cell)}</td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

/** renderMarkdownText renders a safe subset of markdown as React nodes. */
function renderMarkdownText(text: string): React.ReactElement[] {
  const lines = text.split("\n");
  const blocks: React.ReactElement[] = [];
  let index = 0;
  let key = 0;
  while (index < lines.length) {
    const line = lines[index] as string;
    if (line.trim().length === 0) {
      index += 1;
      continue;
    }
    const fence = /^```([\w+-]*)\s*$/.exec(line);
    if (fence !== null) {
      const code: string[] = [];
      index += 1;
      while (index < lines.length && !/^```/.test(lines[index] as string)) {
        code.push(lines[index] as string);
        index += 1;
      }
      index += 1;
      blocks.push(
        <pre key={`fence-${key++}`} className="file-view__md-fence">
          <code>{code.join("\n")}</code>
        </pre>,
      );
      continue;
    }
    if (isTableRow(line) && index + 1 < lines.length && isTableSeparator(lines[index + 1] as string)) {
      const tableLines = [line, lines[index + 1] as string];
      index += 2;
      while (index < lines.length && isTableRow(lines[index] as string)) {
        tableLines.push(lines[index] as string);
        index += 1;
      }
      blocks.push(renderTable(tableLines, `table-${key++}`));
      continue;
    }
    const heading = /^(#{1,4})\s+(.*)$/.exec(line);
    if (heading !== null) {
      index += 1;
      const level = Math.min(5, (heading[1] as string).length + 1);
      blocks.push(React.createElement(`h${level}`, { key: `h-${key++}` }, inlineNodes(heading[2] as string)));
      continue;
    }
    if (/^---+\s*$/.test(line) || /^\*\*\*+\s*$/.test(line)) {
      index += 1;
      blocks.push(<hr key={`hr-${key++}`} />);
      continue;
    }
    if (/^>\s?/.test(line)) {
      const quote: string[] = [];
      while (index < lines.length && /^>\s?/.test(lines[index] as string)) {
        quote.push((lines[index] as string).replace(/^>\s?/, ""));
        index += 1;
      }
      blocks.push(
        <blockquote key={`quote-${key++}`}>
          <p>{inlineNodes(quote.join(" "))}</p>
        </blockquote>,
      );
      continue;
    }
    const bullet = /^\s*[-*+]\s+/.exec(line);
    const ordered = /^\s*\d+[.)]\s+/.exec(line);
    if (bullet !== null || ordered !== null) {
      const pattern = bullet !== null ? /^\s*[-*+]\s+/ : /^\s*\d+[.)]\s+/;
      const items: React.ReactNode[] = [];
      while (index < lines.length && pattern.test(lines[index] as string)) {
        items.push(
          <li key={`li-${index}`}>{inlineNodes((lines[index] as string).replace(pattern, ""))}</li>,
        );
        index += 1;
      }
      blocks.push(
        ordered !== null ? (
          <ol key={`ol-${key++}`} className="file-view__md-list">
            {items}
          </ol>
        ) : (
          <ul key={`ul-${key++}`} className="file-view__md-list">
            {items}
          </ul>
        ),
      );
      continue;
    }
    const paragraph: string[] = [line];
    index += 1;
    while (
      index < lines.length &&
      (lines[index] as string).trim().length > 0 &&
      !/^```/.test(lines[index] as string) &&
      !/^(#{1,4})\s+/.test(lines[index] as string) &&
      !/^>\s?/.test(lines[index] as string) &&
      !/^\s*[-*+]\s+/.test(lines[index] as string) &&
      !/^\s*\d+[.)]\s+/.test(lines[index] as string)
    ) {
      paragraph.push(lines[index] as string);
      index += 1;
    }
    blocks.push(<p key={`p-${key++}`}>{inlineNodes(paragraph.join(" "))}</p>);
  }
  return blocks;
}

// ---- rendering helpers ----------------------------------------------------

function languageLabel(language: string): string {
  switch (language) {
    case "":
      return "";
    case "go":
      return "Go";
    case "typescript":
      return "TypeScript";
    case "javascript":
      return "JavaScript";
    case "tsx":
      return "TSX";
    case "jsx":
      return "JSX";
    case "markdown":
      return "Markdown";
    case "shell":
      return "Shell";
    case "python":
      return "Python";
    case "json":
      return "JSON";
    case "yaml":
      return "YAML";
    case "css":
      return "CSS";
    case "html":
      return "HTML";
    case "xml":
      return "XML";
    case "svg":
      return "SVG";
    case "sql":
      return "SQL";
    case "image":
      return "Image";
    case "text":
      return "Text";
    default:
      return language.slice(0, 12);
  }
}

function highlightedLines(
  file: FilePayload,
  lineStart: number | undefined,
  lineEnd: number | undefined,
): React.ReactElement[] {
  const lines = file.text.split("\n");
  if (lines.length > 0 && lines[lines.length - 1] === "") {
    lines.pop();
  }
  const start = lineStart !== undefined && lineStart > 0 ? lineStart : 0;
  const end = lineEnd !== undefined && lineEnd > 0 ? Math.max(lineEnd, start) : start;
  const language = file.language;
  return lines.slice(0, MAX_PREVIEW_LINES).map((line, index) => {
    const number = index + 1;
    const highlighted = start > 0 && number >= start && number <= end;
    return (
      <div
        key={number}
        className={cx("file-view__line", highlighted && "file-view__line--highlight")}
        data-line={number}
      >
        <span className="file-view__gutter" aria-hidden="true">
          {number}
        </span>
        <span className="file-view__source">{highlightLine(line.length > 0 ? line : " ", language)}</span>
      </div>
    );
  });
}

function MarkdownModeToggle({
  mode,
  onChange,
}: {
  readonly mode: MarkdownMode;
  readonly onChange?: (mode: MarkdownMode) => void;
}): React.ReactElement {
  return (
    <div className="tabs tabs--small" role="group" aria-label="View of the file">
      <button
        type="button"
        className={cx("tab", mode === "rendered" && "tab--active")}
        aria-label="Rendered"
        aria-pressed={mode === "rendered"}
        onClick={() => onChange?.("rendered")}
      >
        Rendered
      </button>
      <button
        type="button"
        className={cx("tab", mode === "raw" && "tab--active")}
        aria-label="Raw"
        aria-pressed={mode === "raw"}
        onClick={() => onChange?.("raw")}
      >
        Raw
      </button>
    </div>
  );
}

function TableText({ rows }: { readonly rows: readonly (readonly string[])[] }): React.ReactElement {
  const [head, ...body] = rows;
  return (
    <div className="file-view__table-scroll" tabIndex={0} role="region" aria-label="Table">
      <table>
        <thead>
          <tr>
            {(head ?? []).map((cell, index) => (
              <th key={index} scope="col">
                {reveal(cell)}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {body.map((row, index) => (
            <tr key={index}>
              {row.map((cell, at) => (
                <td key={at}>{reveal(cell)}</td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
      {rows.length >= MOST_ROWS ? <p className="file-view__note">The first {MOST_ROWS} rows. Raw shows the whole text.</p> : null}
    </div>
  );
}

/** FileViewBody is the pure body: one state in, one stable markup out (SSR). */
export function FileViewBody(props: FileViewBodyProps): React.ReactElement {
  const { state, path, lineStart, lineEnd, onRetry } = props;
  if (state.status === "loading") {
    return (
      <div className="file-view__body file-view__body--loading" data-state="loading">
        <p className="file-view__loading" role="status">
          Loading file…
        </p>
      </div>
    );
  }
  if (state.status === "error") {
    return (
      <div className="file-view__body file-view__body--error" data-state="error">
        <div className="file-view__error" role="alert">
          <p>{state.message}</p>
          {onRetry !== undefined ? (
            <button type="button" className="button button--ghost" onClick={onRetry}>
              Retry
            </button>
          ) : null}
        </div>
      </div>
    );
  }
  const file = state.file;
  const language = languageLabel(file.language);
  const isImage = file.language === "image" && /^data:image\//.test(file.text);
  const isMarkdown = file.language === "markdown";
  const mark = file.binary ? null : tableMark(path);
  // A drawing in <img> runs no script and loads nothing.
  const isDrawing = file.language === "svg" && !file.binary && !file.truncated;
  const mode: MarkdownMode = isMarkdown || isDrawing || mark !== null ? (props.markdownMode ?? "rendered") : "raw";
  const note = file.truncated ? (
    <p className="file-view__note">
      {isImage ? "Preview truncated to the first 1 MB" : `Showing the first 1 MB of ${formatFileSize(file.size)}`}
    </p>
  ) : null;
  return (
    <div className="file-view__body" data-state="ready">
      {isMarkdown || isDrawing || mark !== null ? <MarkdownModeToggle mode={mode} onChange={props.onMarkdownModeChange} /> : null}
      {note}
      {isImage ? (
        <img className="file-view__image" src={file.text} alt={path} />
      ) : file.binary ? (
        <p className="file-view__binary">Binary file · {formatFileSize(file.size)}</p>
      ) : isMarkdown && mode === "rendered" ? (
        <div className="file-view__markdown" data-markdown-mode="rendered">
          {renderMarkdownText(file.text)}
        </div>
      ) : isDrawing && mode === "rendered" ? (
        <img className="file-view__image" src={`data:image/svg+xml;charset=utf-8,${encodeURIComponent(file.text)}`} alt={path} />
      ) : mark !== null && mode === "rendered" ? (
        <TableText rows={readTable(file.text, mark)} />
      ) : (
        <div className="file-view__code" data-markdown-mode={isMarkdown ? mode : undefined}>
          {language.length > 0 ? <p className="file-view__language">{language}</p> : null}
          <div className="file-view__lines">{highlightedLines(file, lineStart, lineEnd)}</div>
        </div>
      )}
    </div>
  );
}

// ---- default fetch --------------------------------------------------------

/** defaultFetchFile reads one file through the same-origin session API. */
async function defaultFetchFile(sessionId: string, path: string): Promise<FilePayload> {
  const response = await apiFetch(
    `/api/sessions/${encodeURIComponent(sessionId)}/file?path=${encodeURIComponent(path)}`,
    { headers: { Accept: "application/json" } },
  );
  if (!response.ok) {
    throw new Error(fileErrorMessage(response.status));
  }
  return (await response.json()) as FilePayload;
}

/**
 * workspaceFetchFile reads a file picked with @ through the project route, so
 * a new session (no id yet) opens it too. The folder is the server's project id,
 * never a path. Same payload and errors as the session route; the session id
 * argument is ignored.
 */
export function workspaceFetchFile(project: string): FetchFile {
  return async (_sessionId: string, path: string): Promise<FilePayload> => {
    const response = await apiFetch(workspaceFileURL(project, path), {
      headers: { Accept: "application/json" },
    });
    if (!response.ok) {
      throw new Error(fileErrorMessage(response.status));
    }
    return (await response.json()) as FilePayload;
  };
}

function fileErrorMessage(status: number): string {
  switch (status) {
    case 400:
      return "Invalid file path";
    case 403:
      return "This file is not available";
    case 404:
      return "File not found";
    case 401:
      return "Open the page again to read files";
    default:
      return "Could not read the file";
  }
}

function isOverlayBreakpoint(): boolean {
  return typeof window !== "undefined" && typeof window.matchMedia === "function"
    ? window.matchMedia("(max-width: 900px)").matches
    : false;
}

/** How far down each file was read, while the page is open: a tab comes back at its place. */
const places = new Map<string, number>();

/**
 * FileView is the wired view: it owns the fetch, the refresh, the markdown mode,
 * Esc-to-close, the linked-range scroll and the mobile-overlay focus trap. The
 * Lead passes filesCapability from the bootstrap.
 */
export function FileView(props: FileViewProps): React.ReactElement {
  const { sessionId, path, lineStart, lineEnd, onClose, fetchFile } = props;
  const filesCapability = props.filesCapability ?? true;
  const [state, setState] = React.useState<FileViewState>(
    filesCapability ? { status: "loading" } : { status: "error", message: "File view is not available on this server" },
  );
  const [refreshToken, setRefreshToken] = React.useState(0);
  const [markdownMode, setMarkdownMode] = React.useState<MarkdownMode>("rendered");
  const [copied, setCopied] = React.useState(false);
  const panelRef = React.useRef<HTMLElement | null>(null);
  const highlightRef = React.useRef<HTMLDivElement | null>(null);

  React.useEffect(() => {
    if (!filesCapability) {
      return undefined;
    }
    let cancelled = false;
    const reader = fetchFile ?? defaultFetchFile;
    setState({ status: "loading" });
    reader(sessionId, path)
      .then((file) => {
        if (!cancelled) {
          setState({ status: "ready", file });
        }
      })
      .catch((error: unknown) => {
        if (!cancelled) {
          const message = error instanceof Error && error.message.length > 0 ? error.message : "Could not read the file";
          setState({ status: "error", message });
        }
      });
    return () => {
      cancelled = true;
    };
  }, [sessionId, path, refreshToken, filesCapability, fetchFile]);

  React.useEffect(() => {
    setMarkdownMode("rendered");
    setCopied(false);
  }, [path]);

  React.useEffect(() => {
    const onKey = (event: KeyboardEvent): void => {
      if (event.key === "Escape") {
        event.preventDefault();
        onClose();
      }
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [onClose]);

  React.useEffect(() => {
    if (highlightRef.current !== null && typeof highlightRef.current.scrollIntoView === "function") {
      highlightRef.current.scrollIntoView({ block: "center" });
    }
  }, [lineStart, lineEnd, state]);

  React.useEffect(() => {
    if (!isOverlayBreakpoint()) {
      return undefined;
    }
    const panel = panelRef.current;
    if (panel === null) {
      return undefined;
    }
    panel.focus();
    const trap = (event: KeyboardEvent): void => {
      if (event.key !== "Tab") {
        return;
      }
      const focusable = panel.querySelectorAll<HTMLElement>(
        'button:not(:disabled), [href], input, select, textarea, [tabindex]:not([tabindex="-1"])',
      );
      if (focusable.length === 0) {
        return;
      }
      const first = focusable[0] as HTMLElement;
      const last = focusable[focusable.length - 1] as HTMLElement;
      const active = document.activeElement;
      if (event.shiftKey && active === first) {
        event.preventDefault();
        last.focus();
      } else if (!event.shiftKey && active === last) {
        event.preventDefault();
        first.focus();
      }
    };
    panel.addEventListener("keydown", trap);
    return () => panel.removeEventListener("keydown", trap);
  }, [state.status]);

  const place = `${sessionId} ${path}`;
  const lined = lineStart !== undefined;
  React.useEffect(() => {
    const view = panelRef.current;
    if (state.status !== "ready" || view === null) {
      return undefined;
    }
    const before = places.get(place);
    if (!lined && before !== undefined) {
      // Text scrolls as a whole, code and a table in their own block.
      view.querySelectorAll<HTMLElement>(".file-view__scroll, .file-view__code, .file-view__table-scroll").forEach((part) => {
        part.scrollTop = before;
      });
    }
    const keep = (event: Event): void => {
      if (event.target instanceof HTMLElement) {
        places.set(place, event.target.scrollTop);
      }
    };
    view.addEventListener("scroll", keep, { capture: true, passive: true });
    return () => view.removeEventListener("scroll", keep, { capture: true });
  }, [state.status, place, lined]);

  const copyPath = (): void => {
    if (typeof navigator !== "undefined" && navigator.clipboard !== undefined) {
      void navigator.clipboard.writeText(path).then(
        () => setCopied(true),
        () => setCopied(false),
      );
    }
  };

  const bodyProps: FileViewBodyProps = {
    state,
    path,
    lineStart,
    lineEnd,
    markdownMode,
    onMarkdownModeChange: setMarkdownMode,
    onRetry: () => setRefreshToken((token) => token + 1),
  };
  // Track the highlighted line so the scroll effect can find it once rendered.
  const highlightLineRef =
    lineStart !== undefined && lineStart > 0
      ? (node: HTMLDivElement | null) => {
          if (node !== null) {
            highlightRef.current = node.querySelector<HTMLDivElement>(".file-view__line--highlight");
          }
        }
      : undefined;

  return (
    <section className={cx("file-view", props.tabbed === true && "file-view--tabbed")} ref={panelRef} tabIndex={-1} aria-label="File">
      <header className="file-view__header">
        <span className="file-view__title">
          <span className="file-view__icon" aria-hidden="true">
            <IconFile />
          </span>
          <span className="file-view__path">{path}</span>
        </span>
        <span className="file-view__actions">
          <button
            type="button"
            className="icon-button"
            aria-label="Refresh file"
            onClick={() => setRefreshToken((token) => token + 1)}
          >
            <IconRefresh />
          </button>
          <button type="button" className="icon-button" aria-label="Copy path" onClick={copyPath}>
            <IconCopy />
          </button>
          {copied ? <span className="file-view__copied">Copied</span> : null}
          {props.tabbed === true ? null : (
            <button type="button" className="icon-button" aria-label="Close the file" onClick={onClose}>
              <IconClose />
            </button>
          )}
        </span>
      </header>
      <div className="file-view__scroll" ref={highlightLineRef}>
        <FileViewBody {...bodyProps} />
      </div>
    </section>
  );
}
