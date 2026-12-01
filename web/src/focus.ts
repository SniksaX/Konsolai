// Pure keyboard/focus helpers used by the slash palette and the dialog focus
// trap. Index maths lives here so node:test can pin the wrap-around rules.

/** FOCUSABLE_SELECTOR is the set of elements a dialog traps the Tab key on. */
export const FOCUSABLE_SELECTOR =
  'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])';

/** wrapIndex maps any integer into 0..count-1 (count<=0 gives -1). */
export function wrapIndex(index: number, count: number): number {
  if (!Number.isFinite(index) || count <= 0) {
    return -1;
  }
  const whole = Math.trunc(index);
  return ((whole % count) + count) % count;
}

/** nextIndex moves an index by delta and wraps around the list. */
export function nextIndex(current: number, count: number, delta: number): number {
  if (count <= 0) {
    return -1;
  }
  return wrapIndex((Number.isFinite(current) ? Math.trunc(current) : 0) + Math.trunc(delta), count);
}

/** tabIndex is the focus-trap target: Tab wraps forward, Shift+Tab backward. */
export function tabIndex(active: number, count: number, shift: boolean): number {
  return nextIndex(active, count, shift ? -1 : 1);
}

/** clampIndex keeps an index in range for lists that do not wrap. */
export function clampIndex(index: number, count: number): number {
  if (count <= 0) {
    return -1;
  }
  if (!Number.isFinite(index)) {
    return 0;
  }
  return Math.min(count - 1, Math.max(0, Math.trunc(index)));
}

/** DialogKeyAction is what a dialog owns: Escape closes, Tab is trapped. */
export type DialogKeyAction = "close" | "tab" | "none";

export function dialogKeyAction(key: string): DialogKeyAction {
  if (key === "Escape") {
    return "close";
  }
  if (key === "Tab") {
    return "tab";
  }
  return "none";
}
