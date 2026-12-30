import * as React from "react";
import { cx } from "./format";

// The small pixel marks of the look: 12 by 12 squares, filled with the text
// color. They sit next to a name; the label is for screen readers.

const PATHS = {
  ok: ["M0 5h3v3H0zM3 8h3v3H3zM6 5h3v3H6zM9 2h3v3H9z"],
  bad: ["M0 0h3.4v3.4H0zM8.6 0H12v3.4H8.6zM4.3 4.3h3.4v3.4H4.3zM0 8.6h3.4V12H0zM8.6 8.6H12V12H8.6z"],
  // The two halves of the running mark take turns.
  run: [
    "M0 0h3.4v3.4H0zM8.6 0H12v3.4H8.6zM4.3 4.3h3.4v3.4H4.3zM0 8.6h3.4V12H0zM8.6 8.6H12V12H8.6z",
    "M4.3 0h3.4v3.4H4.3zM0 4.3h3.4v3.4H0zM8.6 4.3H12v3.4H8.6zM4.3 8.6h3.4V12H4.3z",
  ],
  warn: ["M4 0h4v8H4zM4 9h4v3H4z"],
  dot: ["M4.3 4.3h3.4v3.4H4.3z"],
  // A team: somebody works, or sleeps until another one is done.
  work: ["M0 0h3.4v3.4H0zM4.3 0h3.4v3.4H4.3zM8.6 0H12v3.4H8.6zM8.6 4.3H12v3.4H8.6z"],
  sleep: ["M0 0h6v3H4v2H3v1h3v3H0V6h1V5h1V3H0zM8 5h4v2h-1v1h-1v1h2v2H8V9h1V8h1V7H8z"],
  sealed: ["M0 0h12v2H2v8h8V2h2v10H0zM4 4h4v4H4z"],
} as const;

export type GlyphName = keyof typeof PATHS;

export function Glyph({
  name,
  label,
  size = 13,
  className,
}: {
  readonly name: GlyphName;
  /** Read out loud; without it the mark is decoration. */
  readonly label?: string;
  readonly size?: number;
  readonly className?: string;
}): React.ReactElement {
  return (
    <svg
      className={cx("glyph", `glyph--${name}`, className)}
      width={size}
      height={size}
      viewBox="0 0 12 12"
      {...(label !== undefined ? { role: "img", "aria-label": label } : { "aria-hidden": "true" })}
    >
      {PATHS[name].map((path) => (
        <path key={path} fill="currentColor" d={path} />
      ))}
    </svg>
  );
}
