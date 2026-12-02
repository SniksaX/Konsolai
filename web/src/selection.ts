// WEB-24 F5: only a user action may change the selected session. Running
// frames from another session update their own live state and the sidebar
// markers, but they never move the selection.

export type SelectionSource = "user" | "boot" | "frame" | "poll" | "turn-end" | "background";

/**
 * nextSelectedSession returns the session that should be selected after an
 * event. Only an explicit user selection may replace a current selection; the
 * initial boot may select a default when nothing is selected yet. Every
 * frame/poll/turn-end path keeps the current selection untouched.
 */
export function nextSelectedSession(
  current: string | null,
  candidate: string | null,
  source: SelectionSource,
): string | null {
  if (source === "user") {
    return candidate;
  }
  if (current !== null) {
    return current;
  }
  if (source === "boot" && candidate !== null && candidate.length > 0) {
    return candidate;
  }
  return current;
}

/** isUserSelectionSource is true for the only sources allowed to switch. */
export function isUserSelectionSource(source: SelectionSource): boolean {
  return source === "user";
}
