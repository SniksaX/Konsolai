// WEB-24 F11 / WEB-27 P5: attention signals — the sidebar logo marker, the browser tab
// favicon/title, and the short ding with an on/off preference stored only in
// the page's own settings storage. Pure helpers + an injectable player keep the
// tests free of real audio.

/** The real icon Track E serves at GET /favicon.ico (same-origin). */
import { brandMarkDataUri } from "./brandMark.ts";

export const BASE_FAVICON_HREF = "/favicon.ico";

/** Page-setting storage key for the ding preference (no config key). */
export const DING_STORAGE_KEY = "konsolai.web.ding";

export type AttentionTone = "question" | "error" | "working" | "idle";

export interface AttentionInput {
  /** A question is waiting for the user. */
  readonly questionWaiting: boolean;
  /** The turn failed/refused or the page lost the server. */
  readonly failed: boolean;
  /** The event stream is offline. */
  readonly connectionLost: boolean;
  /** A turn is working. */
  readonly working: boolean;
}

export interface AttentionVisual {
  readonly tone: AttentionTone;
  /** Badge color for the favicon; null when idle. */
  readonly color: string | null;
  /** Tab-title prefix; empty when idle. */
  readonly titlePrefix: string;
  /** Short human label for the sidebar logo aria/title. */
  readonly label: string;
}

/**
 * AttentionPalette is the subset of the exported theme palette the page needs
 * for the logo/tab-badge state colours. The App resolves it from the CSS
 * variables (--warn/--bad/--ok and the background for the badge ink); node tests
 * inject a fake palette, so no colour is ever hard-coded in this module.
 */
export interface AttentionPalette {
  readonly question: string;
  readonly error: string;
  readonly working: string;
  readonly ink: string;
  /** Idle plate start (--accent); absent on old fixtures. */
  readonly accent?: string;
  /** Idle plate end (--brand-end). */
  readonly brandEnd?: string;
  /** Idle K/ring ink (--brand-fg). */
  readonly brandFg?: string;
}

/** CssVariableReader reads one CSS custom property (e.g. getComputedStyle). */
export type CssVariableReader = (name: string) => string | null | undefined;

/**
 * ColorResolver resolves one CSS custom property name to a RESOLVED sRGB
 * colour string (e.g. "#ffd166"). getComputedStyle returns the raw custom
 * property text, i.e. the theme's color-mix()/var() formula, which is invalid
 * as an SVG fill; canvasColorResolver resolves it through the browser's own
 * colour pipeline. A resolver may return "" when the colour cannot be read.
 */
export type ColorResolver = (name: string) => string;

/** Unresolved CSS text that must never reach an SVG fill attribute. */
const UNRESOLVED_COLOR = /color-mix\(|var\(/i;

/** rgbToHex maps one sRGB pixel to "#rrggbb" (clamped, rounded). */
export function rgbToHex(r: number, g: number, b: number): string {
  const channel = (value: number): string => {
    const clamped = Math.max(0, Math.min(255, Math.round(value)));
    return clamped.toString(16).padStart(2, "0");
  };
  return `#${channel(r)}${channel(g)}${channel(b)}`;
}

/**
 * canvasColorResolver builds a ColorResolver from a 1x1 canvas: the variable is
 * painted as the probe element's colour, getComputedStyle returns the browser's
 * resolved colour, and the canvas paints it so the exact sRGB pixel can be read
 * back as "#rrggbb". A transparent pixel (unset/invalid variable) resolves to
 * "" so the caller's currentColor fallback applies. The probe is a hidden
 * element, so the palette never has to be re-parsed by hand.
 */
export function canvasColorResolver(doc: Document): ColorResolver {
  const view = doc.defaultView;
  const canvas = doc.createElement("canvas");
  canvas.width = 1;
  canvas.height = 1;
  const context = typeof canvas.getContext === "function" ? canvas.getContext("2d") : null;
  const probe = doc.createElement("div");
  if (doc.body !== null) {
    doc.body.appendChild(probe);
  }
  return (name: string): string => {
    if (
      context === null ||
      view === null ||
      typeof name !== "string" ||
      !name.startsWith("--")
    ) {
      return "";
    }
    try {
      probe.style.setProperty("color", `var(${name})`);
      const computed = view.getComputedStyle(probe).color;
      if (typeof computed !== "string" || computed.trim().length === 0) {
        return "";
      }
      context.clearRect(0, 0, 1, 1);
      context.fillStyle = computed;
      context.fillRect(0, 0, 1, 1);
      const pixel = context.getImageData(0, 0, 1, 1).data;
      if (pixel[3] === 0) {
        return "";
      }
      return rgbToHex(pixel[0] ?? 0, pixel[1] ?? 0, pixel[2] ?? 0);
    } catch {
      return "";
    }
  };
}

/**
 * resolveAttentionPalette maps the theme contract variables to the attention
 * palette. Empty, missing or UNRESOLVED (color-mix()/var() text) values fall
 * back to currentColor so the badge remains visible, no literal colour enters
 * the client code, and the SVG data URI never carries invalid CSS text. Pass
 * `canvasColorResolver(document)` for real sRGB hex values.
 */
export function resolveAttentionPalette(read: CssVariableReader): AttentionPalette {
  const pick = (name: string, fallback: string): string => {
    const value = read(name);
    if (typeof value !== "string") {
      return fallback;
    }
    const trimmed = value.trim();
    if (trimmed.length === 0 || UNRESOLVED_COLOR.test(trimmed)) {
      return fallback;
    }
    return trimmed;
  };
  return {
    question: pick("--warn", "currentColor"),
    error: pick("--bad", "currentColor"),
    working: pick("--ok", "currentColor"),
    ink: pick("--bg", "currentColor"),
  };
}

/** attentionVisual is the one state→(icon color, title prefix) decision. */
export function attentionVisual(input: AttentionInput, palette: AttentionPalette): AttentionVisual {
  if (input.failed || input.connectionLost) {
    return { tone: "error", color: palette.error, titlePrefix: "● ", label: "attention needed" };
  }
  if (input.questionWaiting) {
    return { tone: "question", color: palette.question, titlePrefix: "● ", label: "waiting for your answer" };
  }
  if (input.working) {
    return { tone: "working", color: palette.working, titlePrefix: "● ", label: "working" };
  }
  return { tone: "idle", color: null, titlePrefix: "", label: "idle" };
}

/** titleWithPrefix composes the tab title without doubling the prefix. */
export function titleWithPrefix(prefix: string, title: string): string {
  const text = typeof title === "string" && title.trim().length > 0 ? title.trim() : "Konsolai";
  const mark = typeof prefix === "string" ? prefix : "";
  return `${mark}${text}`;
}

/**
 * faviconHref returns the real served icon when idle, or a small generated
 * badge (data: URI SVG, allowed by the CSP img-src 'self' data:) with the
 * state color while something needs attention.
 */
function resolvedColor(value: string | undefined): value is string {
  if (typeof value !== "string") {
    return false;
  }
  const trimmed = value.trim();
  return trimmed.length > 0 && trimmed !== "currentColor" && !UNRESOLVED_COLOR.test(trimmed);
}

export function faviconHref(visual: AttentionVisual, palette: AttentionPalette): string {
  // WEB-29 T4: idle follows the theme palette too: the generated icon is the
  // same crisp K plate (accent → brand-end gradient, brand-fg ink). Fall back
  // to the served file only when the colours cannot be resolved.
  if (visual.tone === "idle" || visual.color === null) {
    const plate = palette.accent;
    const end = palette.brandEnd;
    const ink = palette.brandFg;
    if (resolvedColor(plate) && resolvedColor(end) && resolvedColor(ink)) {
      return brandMarkDataUri(plate, ink, end);
    }
    return BASE_FAVICON_HREF;
  }
  // WEB-27 P5: the generated badge carries the SAME Konsolai K mark as the
  // sidebar/boot logo and the Go favicon (one shared identifier); both colours
  // come from the theme palette.
  return brandMarkDataUri(visual.color, palette.ink);
}

/** shouldDing plays at most once per question id. */
export function shouldDing(
  questionId: string | null,
  lastDingedQuestionId: string | null,
  enabled: boolean,
): boolean {
  if (!enabled || questionId === null || questionId.length === 0) {
    return false;
  }
  return questionId !== lastDingedQuestionId;
}

/** A tiny storage interface so the preference is testable without a browser. */
export interface KeyValueStore {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
}

export function readDingEnabled(storage: KeyValueStore | null | undefined): boolean {
  if (storage === null || storage === undefined) {
    return true;
  }
  try {
    return storage.getItem(DING_STORAGE_KEY) !== "off";
  } catch {
    return true;
  }
}

export function writeDingEnabled(storage: KeyValueStore | null | undefined, enabled: boolean): void {
  if (storage === null || storage === undefined) {
    return;
  }
  try {
    storage.setItem(DING_STORAGE_KEY, enabled ? "on" : "off");
  } catch {
    // Private mode or a blocked storage quota: the page still works, the
    // preference just cannot be remembered.
  }
}

// ---- the ding player (Web Audio generated tone, no audio file/network) ----

export interface ToneOscillatorLike {
  type: string;
  frequency: { setValueAtTime(value: number, at: number): void };
  connect(node: unknown): void;
  start(at: number): void;
  stop(at: number): void;
}

export interface ToneGainLike {
  gain: {
    setValueAtTime(value: number, at: number): void;
    exponentialRampToValueAtTime(value: number, at: number): void;
  };
  connect(node: unknown): void;
}

/** The small AudioContext surface the ding needs (injectable for tests). */
export interface AudioContextLike {
  readonly state: string;
  readonly currentTime: number;
  readonly destination: unknown;
  resume(): Promise<void>;
  createOscillator(): ToneOscillatorLike;
  createGain(): ToneGainLike;
}

export type Tone = "question" | "error";

export interface DingPlayer {
  /** Must be called from a user gesture to create/resume the context. */
  unlock(): Promise<boolean>;
  /** Returns true when a tone was emitted now; otherwise it is queued. */
  play(tone: Tone): boolean;
}

/**
 * createDingPlayer keeps autoplay rules: no AudioContext before the first user
 * gesture. A tone requested before the gesture is queued and played once the
 * context resumes; failures are swallowed (never thrown at the page).
 */
export function createDingPlayer(createContext: () => AudioContextLike | null): DingPlayer {
  let context: AudioContextLike | null = null;
  let pending: Tone | null = null;

  const ensure = (): AudioContextLike | null => {
    if (context === null) {
      try {
        context = createContext();
      } catch {
        context = null;
      }
    }
    return context;
  };

  const emit = (tone: Tone): boolean => {
    const audio = ensure();
    if (audio === null || audio.state !== "running") {
      pending = tone;
      return false;
    }
    try {
      const at = audio.currentTime;
      const oscillator = audio.createOscillator();
      const gain = audio.createGain();
      oscillator.type = "sine";
      oscillator.frequency.setValueAtTime(tone === "error" ? 320 : 660, at);
      gain.gain.setValueAtTime(0.0001, at);
      gain.gain.exponentialRampToValueAtTime(0.16, at + 0.012);
      gain.gain.exponentialRampToValueAtTime(0.0001, at + 0.16);
      oscillator.connect(gain);
      gain.connect(audio.destination);
      oscillator.start(at);
      oscillator.stop(at + 0.17);
      return true;
    } catch {
      return false;
    }
  };

  return {
    async unlock(): Promise<boolean> {
      const audio = ensure();
      if (audio === null) {
        return false;
      }
      try {
        if (audio.state !== "running") {
          await audio.resume();
        }
      } catch {
        return false;
      }
      if (audio.state === "running" && pending !== null) {
        const queued = pending;
        pending = null;
        emit(queued);
      }
      return audio.state === "running";
    },
    play(tone: Tone): boolean {
      return emit(tone);
    },
  };
}
