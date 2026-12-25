// WEB-24 layout state helpers (F1 right panel single toggle, F7 sidebar
// collapse, F10 top-bar menu keyboard). Pure functions so the states can be
// unit tested without a browser.

/**
 * shellClass is the one shell state both close paths set. Q3 adds the
 * panel-open class Track B's app.css grid areas use to place the right panel.
 */
export function shellClass(sidebarOpen: boolean, panelOpen = false): string {
  const base = sidebarOpen ? "shell shell--sidebar-open" : "shell shell--sidebar-collapsed";
  return panelOpen ? `${base} shell--panel-open` : base;
}

/**
 * Both the top-bar "N running" control and the sidebar Running action drive
 * the SAME single right-hand Details panel: there is never a second panel.
 */
export type DetailsRequest = "toggle" | "open" | "close";

export function nextDetailsPanelOpen(current: boolean, request: DetailsRequest): boolean {
  if (request === "open") {
    return true;
  }
  if (request === "close") {
    return false;
  }
  return !current;
}

/** menuKeyAction maps the menu button's keydown to its state action. */
export function menuKeyAction(key: string): "close" | "toggle" | "none" {
  if (key === "Escape") {
    return "close";
  }
  if (key === "Enter" || key === " " || key === "Spacebar") {
    return "toggle";
  }
  return "none";
}

/** The discoverable settings label in the top-bar menu. */
export const SETTINGS_MENU_LABEL = "Settings";

// ---- WEB-27 P1: sidebar starts collapsed bug -----------------------------

/** The single responsive breakpoint above which the sidebar is in flow. */
export const SIDEBAR_BREAKPOINT = 900;

/** Page-local storage key for the last explicit sidebar toggle ("1"/"0"). */
export const SIDEBAR_STORAGE_KEY = "konsolai.web.sidebarOpen";

export interface SidebarStorageLike {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
}

/** readSidebarPreference reads the stored preference, never throwing. */
export function readSidebarPreference(storage: SidebarStorageLike | null | undefined): string | null {
  if (storage === null || storage === undefined) {
    return null;
  }
  try {
    const value = storage.getItem(SIDEBAR_STORAGE_KEY);
    return value === "0" || value === "1" ? value : null;
  } catch {
    return null;
  }
}

/** writeSidebarPreference persists the user's own open/closed choice. */
export function writeSidebarPreference(storage: SidebarStorageLike | null | undefined, open: boolean): void {
  if (storage === null || storage === undefined) {
    return;
  }
  try {
    storage.setItem(SIDEBAR_STORAGE_KEY, open ? "1" : "0");
  } catch {
    // Private mode/quota: the page still works, the choice is just unsaved.
  }
}

/**
 * initialSidebarOpen decides the first paint: above the breakpoint the in-flow
 * sidebar is open unless the user explicitly stored "0"; at or below it the
 * sidebar is the closed overlay even if "1" was stored on a wide window.
 */
export function initialSidebarOpen(windowWidth: number, stored: string | null): boolean {
  const width = Number.isFinite(windowWidth) ? windowWidth : 0;
  if (width > SIDEBAR_BREAKPOINT) {
    return stored !== "0";
  }
  return false;
}

/**
 * sidebarOpenForResize returns the new state only when a resize crosses the
 * breakpoint (narrow → closed overlay, wide → open unless explicitly stored
 * closed), null when the width stays on the same side.
 */
export function sidebarOpenForResize(windowWidth: number, previousWidth: number, stored: string | null): boolean | null {
  const width = Number.isFinite(windowWidth) ? windowWidth : 0;
  const previous = Number.isFinite(previousWidth) ? previousWidth : width;
  const wasWide = previous > SIDEBAR_BREAKPOINT;
  const isWide = width > SIDEBAR_BREAKPOINT;
  if (wasWide === isWide) {
    return null;
  }
  if (isWide) {
    return stored !== "0";
  }
  return false;
}

// ---- WEB-28 Q6: overlay-only auto-close and explicit-toggle persistence -----

/** isOverlayLayout is true at/below the sidebar breakpoint (off-canvas overlay). */
export function isOverlayLayout(windowWidth: number): boolean {
  return !(Number.isFinite(windowWidth) && windowWidth > SIDEBAR_BREAKPOINT);
}

/** sidebarNavigatesClose: navigation auto-closes the sidebar only in overlay. */
export function sidebarNavigatesClose(windowWidth: number): boolean {
  return isOverlayLayout(windowWidth);
}

/** sidebarTogglePersists: only explicit wide-layout toggles are stored. */
export function sidebarTogglePersists(windowWidth: number): boolean {
  return !isOverlayLayout(windowWidth);
}

// ---- WEB-28 Q9a: Escape key policy ---------------------------------------

export interface EscState {
  readonly menuOpen: boolean;
  readonly settingsOpen: boolean;
  readonly pickerOpen: boolean;
  readonly shortcutsOpen: boolean;
  readonly dialogOpen: boolean;
  /** Focus is in an input/textarea/select (or contenteditable). */
  readonly focusInField: boolean;
  /** That focused field is the composer textarea. */
  readonly focusIsComposer: boolean;
  readonly turnActive: boolean;
}

export type EscAction = "close-menu" | "close-shortcuts" | "stop-turn" | "none";

/**
 * WEB-28 Q9a: Esc never stops a running turn while a menu/dialog/panel is open
 * or another field is focused. The menu closes first, then shortcuts, then any
 * open modal/field swallows Esc, and only the composer/body can stop the turn.
 */
export function escAction(state: EscState): EscAction {
  if (state.menuOpen) {
    return "close-menu";
  }
  if (state.shortcutsOpen) {
    return "close-shortcuts";
  }
  if (state.settingsOpen || state.pickerOpen || state.dialogOpen) {
    return "none";
  }
  if (state.focusInField && !state.focusIsComposer) {
    return "none";
  }
  if (state.turnActive) {
    return "stop-turn";
  }
  return "none";
}

// ---- WEB-28 Q17: chat auto-scroll stickiness ------------------------------

/**
 * shouldStickToBottom is true when the view is within `threshold` px of the
 * real bottom (or cannot scroll at all). ChatView only auto-scrolls on new
 * deltas when this was true before the update; sending always re-sticks.
 */
export function shouldStickToBottom(
  scrollTop: number,
  clientHeight: number,
  scrollHeight: number,
  threshold = 80,
): boolean {
  if (![scrollTop, clientHeight, scrollHeight, threshold].every((value) => Number.isFinite(value))) {
    return false;
  }
  const max = Math.max(0, scrollHeight - clientHeight);
  return max - scrollTop <= threshold;
}

// ---- 0.7.1 A13: resizable sidebar and Details panel ------------------------

export type PanelSide = "sidebar" | "panel";

export interface PanelLimit {
  readonly min: number;
  readonly max: number;
  /** The width before any resize: the old fixed grid column. */
  readonly initial: number;
}

export const PANEL_LIMITS: Readonly<Record<PanelSide, PanelLimit>> = {
  sidebar: { min: 220, max: 440, initial: 264 },
  panel: { min: 260, max: 640, initial: 288 },
};

/** From this width on, the side column of the chat starts open. */
export const SIDE_COLUMN_MIN_WINDOW = 1100;

/** The conversation column never gets narrower than this while resizing. */
export const MAIN_MIN_WIDTH = 480;

export const PANEL_WIDTHS_KEY = "konsolai.web.panelWidths";

export interface PanelWidths {
  readonly sidebar: number;
  readonly panel: number;
}

const KEY_STEP = 16;
const KEY_STEP_LARGE = 64;

/**
 * clampPanelWidth keeps a width inside its side's min/max (whole pixels) and,
 * given the window and the other panel's width, leaves the conversation at
 * least MAIN_MIN_WIDTH wide (never below the side's min).
 */
export function clampPanelWidth(side: PanelSide, value: number, room?: { readonly windowWidth: number; readonly other: number }): number {
  const limit = PANEL_LIMITS[side];
  if (typeof value !== "number" || !Number.isFinite(value)) {
    return limit.initial;
  }
  let max = limit.max;
  if (room !== undefined && Number.isFinite(room.windowWidth) && room.windowWidth > 0) {
    max = Math.max(limit.min, Math.min(max, room.windowWidth - room.other - MAIN_MIN_WIDTH));
  }
  return Math.round(Math.min(max, Math.max(limit.min, value)));
}

/** panelWidthForDrag: the sidebar grows to the right, the panel to the left. */
export function panelWidthForDrag(side: PanelSide, startWidth: number, startX: number, x: number, room?: { readonly windowWidth: number; readonly other: number }): number {
  const delta = side === "sidebar" ? x - startX : startX - x;
  return clampPanelWidth(side, startWidth + delta, room);
}

/**
 * panelWidthForKey is the keyboard resize: arrows step 16px (Shift 64px) toward
 * the arrow, Home and End jump to the min and max; any other key is null.
 */
export function panelWidthForKey(side: PanelSide, width: number, key: string, shift: boolean, room?: { readonly windowWidth: number; readonly other: number }): number | null {
  const limit = PANEL_LIMITS[side];
  const step = shift ? KEY_STEP_LARGE : KEY_STEP;
  // The sidebar's edge moves right to widen it; the panel's edge moves left.
  const grow = side === "sidebar" ? "ArrowRight" : "ArrowLeft";
  const shrink = side === "sidebar" ? "ArrowLeft" : "ArrowRight";
  switch (key) {
    case grow:
      return clampPanelWidth(side, width + step, room);
    case shrink:
      return clampPanelWidth(side, width - step, room);
    case "Home":
      return clampPanelWidth(side, limit.min, room);
    case "End":
      return clampPanelWidth(side, limit.max, room);
    default:
      return null;
  }
}

/** readPanelWidths returns the remembered widths, clamped; the defaults when storage fails. */
export function readPanelWidths(storage: Pick<Storage, "getItem"> | null | undefined): PanelWidths {
  const fallback = { sidebar: PANEL_LIMITS.sidebar.initial, panel: PANEL_LIMITS.panel.initial };
  try {
    const raw = storage?.getItem(PANEL_WIDTHS_KEY) ?? null;
    if (raw === null) {
      return fallback;
    }
    const parsed: unknown = JSON.parse(raw);
    if (parsed === null || typeof parsed !== "object") {
      return fallback;
    }
    const record = parsed as Record<string, unknown>;
    return {
      sidebar: clampPanelWidth("sidebar", typeof record["sidebar"] === "number" ? record["sidebar"] : Number.NaN),
      panel: clampPanelWidth("panel", typeof record["panel"] === "number" ? record["panel"] : Number.NaN),
    };
  } catch {
    return fallback;
  }
}

/** writePanelWidths remembers the widths; a storage error is ignored. */
export function writePanelWidths(storage: Pick<Storage, "setItem"> | null | undefined, widths: PanelWidths): void {
  try {
    storage?.setItem(PANEL_WIDTHS_KEY, JSON.stringify({ sidebar: widths.sidebar, panel: widths.panel }));
  } catch {
    // A private window or a full quota: the width still applies this visit.
  }
}
