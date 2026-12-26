// R11 themes/appearance: the page derives its CSS variables from the server's
// exported palettes (bootstrap.themes); there is no palette table in the client.
//
// WEB-27: the stylesheet uses ONE variable contract. Every variable is derived
// here from the exported page roles with color-mix() formulas, so a theme
// change repaints the whole page (nothing may stay amber) and every derived
// pair the page needs is contrast-checked by web/tests/theme_contrast.test.ts
// against the real bootstrap palettes. The pre-bootstrap default in app.css and
// index.html is the amber palette; a guard keeps the two in sync.

import type { AppearanceInfo, ThemeInfo, ThemePreference } from "./types.ts";
import { isRecord, readArray, readTrimmed } from "./read.ts";

/** The default theme name; the server exports amber first. */
export const DEFAULT_THEME_NAME = "amber";

/**
 * THEME_VARIABLE_CONTRACT is the variable list every track may use. The guard
 * tests require app.css (and every other styles/*.css) to stay inside it, and
 * themeVariables returns a value for every entry.
 */
export const THEME_VARIABLE_CONTRACT: readonly string[] = [
  "--bg",
  "--bg-raised",
  "--panel",
  "--panel-2",
  "--panel-3",
  "--border",
  "--border-soft",
  "--text",
  "--text-soft",
  "--muted",
  "--faint",
  "--accent",
  "--accent-dim",
  "--accent-contrast",
  "--accent-blue",
  "--heading",
  "--meta",
  "--ok",
  "--warn",
  "--bad",
  "--link",
  "--brand-fg",
  "--brand-end",
  "--sidebar-top",
  "--sidebar-bottom",
  "--input-bg",
  "--input-border",
  "--input-text",
  "--focus-ring",
  "--overlay",
  "--shadow",
  "--control-h",
  "--radius",
  "--radius-sm",
  "--mono",
];

/**
 * DERIVED_THEME_VARS is every CSS custom property this module derives: the
 * contract above plus the internal role variables and the shared helper
 * variables the stylesheet uses (soft tints, wells, shadows, fonts). The
 * undefined-variable guard requires every var(--x) in styles/*.css to be here.
 */
export const DERIVED_THEME_VARS: readonly string[] = [
  ...THEME_VARIABLE_CONTRACT,
  // Shared helpers used by the stylesheet (soft tints, lines, wells, shadows).
  "--border-strong",
  "--well",
  "--accent-hover",
  "--on-strong",
  "--overlay-ink",
  "--shadow-ink",
  "--shadow-soft",
  "--shadow-strong",
  "--ok-soft",
  "--ok-line",
  "--warn-soft",
  "--warn-line",
  "--bad-soft",
  "--bad-line",
  "--info-soft",
  "--info-line",
  "--sans",
];

/** Server palette role -> the CSS variable that historically named it. The
 * derivation below embeds the palette colours directly instead, so the map is
 * export-only documentation of the wire roles. */
export const PALETTE_ROLE_VARS: Readonly<Record<string, string>> = {
  background: "--role-background",
  panel: "--role-panel",
  border: "--role-border",
  foreground: "--role-foreground",
  muted: "--role-muted",
  subtle: "--role-subtle",
  accent: "--role-accent",
  accent_dim: "--role-accent-dim",
  heading: "--role-heading",
  meta: "--role-meta",
  banner_top: "--role-banner-top",
  banner_bottom: "--role-banner-bottom",
  success: "--role-success",
  warning: "--role-warning",
  danger: "--role-danger",
  link: "--role-link",
};

/**
 * THEME_ROLE_VARS is the historical role -> contract-variable name map kept for
 * callers that only need the direct roles; themeVariables now derives the full
 * contract (see deriveThemeVariables).
 */
export const THEME_ROLE_VARS: Readonly<Record<string, string>> = {
  background: "--bg",
  panel: "--panel",
  border: "--border",
  foreground: "--text",
  muted: "--muted",
  subtle: "--faint",
  accent: "--accent",
  accent_dim: "--accent-dim",
  heading: "--heading",
  meta: "--meta",
  success: "--ok",
  warning: "--warn",
  danger: "--bad",
  link: "--link",
};

/** Role used when a palette omits a key. */
const ROLE_FALLBACKS: Readonly<Record<string, string>> = {
  background: "background",
  panel: "background",
  border: "background",
  foreground: "background",
  muted: "foreground",
  subtle: "muted",
  accent: "foreground",
  accent_dim: "accent",
  heading: "accent",
  meta: "muted",
  banner_top: "accent",
  banner_bottom: "accent",
  success: "accent",
  warning: "accent",
  danger: "accent",
  link: "accent",
};

/** Formula helpers: color-mix(in srgb, ...) keeps the exported roles as the
 * only source of colour; weight is the share of the second colour. */
function mix(first: string, second: string, weight: number): string {
  return `color-mix(in srgb, ${first} ${100 - weight}%, ${second})`;
}

function tint(color: string, weight: number): string {
  return `color-mix(in srgb, ${color} ${weight}%, transparent)`;
}

/** Text on every surface reaches this contrast (the check asks for 4.5). */
const READABLE = 4.55;

type Rgb = readonly [number, number, number];

function parseHex(color: string): Rgb | null {
  const match = /^#([0-9a-f]{2})([0-9a-f]{2})([0-9a-f]{2})$/i.exec(color);
  return match === null
    ? null
    : [Number.parseInt(match[1] as string, 16), Number.parseInt(match[2] as string, 16), Number.parseInt(match[3] as string, 16)];
}

function blend(first: Rgb, second: Rgb, weight: number): Rgb {
  const part = (index: 0 | 1 | 2): number => (first[index] * (100 - weight) + second[index] * weight) / 100;
  return [part(0), part(1), part(2)];
}

function luminance(color: Rgb): number {
  const [r, g, b] = color.map((value) => {
    const share = value / 255;
    return share <= 0.04045 ? share / 12.92 : ((share + 0.055) / 1.055) ** 2.4;
  }) as [number, number, number];
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

function contrastRatio(first: Rgb, second: Rgb): number {
  const [a, b] = [luminance(first), luminance(second)];
  return (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);
}

/**
 * readable keeps a palette colour as it is when it can be read on every
 * surface, and otherwise mixes in as little of the text colour as it needs. A
 * palette that is not plain hex gets a fixed share.
 */
function readable(color: string, fg: string, surfaces: readonly (Rgb | null)[]): string {
  const [own, text] = [parseHex(color), parseHex(fg)];
  if (own === null || text === null || surfaces.includes(null)) {
    return mix(color, fg, 16);
  }
  for (let weight = 0; weight < 100; weight++) {
    const mixed = blend(own, text, weight);
    if (surfaces.every((surface) => contrastRatio(mixed, surface as Rgb) >= READABLE)) {
      return weight === 0 ? color : mix(color, fg, weight);
    }
  }
  return fg;
}

function readColorMap(value: unknown): Readonly<Record<string, string>> | null {
  if (!isRecord(value)) {
    return null;
  }
  const colors: Record<string, string> = {};
  for (const [key, color] of Object.entries(value)) {
    if (typeof color === "string" && color.trim().length > 0 && /^[#a-zA-Z0-9(),.%\s-]+$/.test(color)) {
      colors[key] = color.trim();
    }
  }
  return Object.keys(colors).length > 0 ? colors : null;
}

/** readTheme normalizes one exported palette (colors + optional light map). */
export function readTheme(value: unknown): ThemeInfo | null {
  const record = isRecord(value) ? value : null;
  if (record === null) {
    return null;
  }
  const name = readTrimmed(record["name"]);
  const colors = readColorMap(record["colors"]);
  if (name.length === 0 || colors === null) {
    return null;
  }
  const light = readColorMap(record["light"]);
  return {
    name,
    label: readTrimmed(record["label"]) || name,
    colors,
    ...(light !== null ? { light } : {}),
  };
}

/** readThemes normalizes bootstrap.themes; duplicate names are dropped. */
export function readThemes(value: unknown): readonly ThemeInfo[] {
  const themes: ThemeInfo[] = [];
  const seen = new Set<string>();
  for (const raw of readArray(value)) {
    const theme = readTheme(raw);
    if (theme !== null && !seen.has(theme.name)) {
      seen.add(theme.name);
      themes.push(theme);
    }
  }
  return themes;
}

/** readAppearance normalizes bootstrap.appearance. */
export function readAppearance(value: unknown): AppearanceInfo | null {
  const record = isRecord(value) ? value : null;
  if (record === null) {
    return null;
  }
  const current = readTrimmed(record["current"]);
  const options: string[] = [];
  for (const option of readArray(record["options"])) {
    if (typeof option === "string" && option.length > 0) {
      options.push(option);
    }
  }
  if (current.length === 0 && options.length === 0) {
    return null;
  }
  return {
    current: current.length > 0 ? current : (options[0] ?? "auto"),
    options: options.length > 0 ? options : ["auto", "dark", "light"],
  };
}

/** readThemePreference normalizes bootstrap.theme (WEB-24 F13). */
export function readThemePreference(value: unknown): ThemePreference | null {
  const record = isRecord(value) ? value : null;
  if (record === null) {
    return null;
  }
  const current = readTrimmed(record["current"]);
  const options: string[] = [];
  for (const option of readArray(record["options"])) {
    if (typeof option === "string" && option.length > 0) {
      options.push(option);
    }
  }
  if (current.length === 0 && options.length === 0) {
    return null;
  }
  return { current: current.length > 0 ? current : DEFAULT_THEME_NAME, options };
}

/**
 * effectiveThemeName picks the configured theme, then bootstrap's effective
 * theme, then the hard default amber (WEB-24 F13) so an unset config never
 * leaves the old green stylesheet in charge.
 */
export function effectiveThemeName(
  configured: string | null | undefined,
  bootstrapCurrent: string | null | undefined,
): string {
  const wanted = readTrimmed(configured);
  if (wanted.length > 0) {
    return wanted;
  }
  const fromBootstrap = readTrimmed(bootstrapCurrent);
  return fromBootstrap.length > 0 ? fromBootstrap : DEFAULT_THEME_NAME;
}

/** resolveTheme picks the requested theme, else amber, else the first. */
export function resolveTheme(themes: readonly ThemeInfo[], name: string | null | undefined): ThemeInfo | null {
  const wanted = readTrimmed(name);
  if (wanted.length > 0) {
    const found = themes.find((theme) => theme.name === wanted);
    if (found !== undefined) {
      return found;
    }
  }
  return themes.find((theme) => theme.name === DEFAULT_THEME_NAME) ?? themes[0] ?? null;
}

/**
 * isLightAppearance decides which color map applies: an explicit light/dark
 * wins, auto follows the OS preference the caller passes in.
 */
export function isLightAppearance(appearance: string | null | undefined, prefersLight: boolean): boolean {
  const current = readTrimmed(appearance);
  if (current === "light") {
    return true;
  }
  if (current === "dark") {
    return false;
  }
  return prefersLight;
}

/** paletteRoleColors normalizes one exported palette into roles with fallbacks. */
function paletteRoleColors(theme: ThemeInfo, light: boolean): Record<string, string> {
  const source = light && theme.light !== undefined ? theme.light : theme.colors;
  const resolved: Record<string, string> = {};
  const role = (name: string, seen: ReadonlySet<string> = new Set()): string => {
    const color = source[name];
    if (typeof color === "string" && color.length > 0) {
      return color;
    }
    if (seen.has(name)) {
      return source["accent"] ?? source["background"] ?? "currentColor";
    }
    const fallback = ROLE_FALLBACKS[name] ?? "background";
    return role(fallback, new Set([...seen, name]));
  };
  for (const name of Object.keys(PALETTE_ROLE_VARS)) {
    resolved[name] = role(name);
  }
  return resolved;
}

/**
 * deriveThemeVariables maps one palette and appearance into the full CSS
 * variable contract. Every value is a color-mix() formula over the internal
 * role variables (raw palette colours) or a fixed layout token, so no colour is
 * repeated in the client and switching a theme repaints every part of the page.
 * The formulas below are the single source of truth; app.css's :root default
 * and index.html's pre-bootstrap style carry the same variables for amber.
 */
export function deriveThemeVariables(theme: ThemeInfo | null, light: boolean): Readonly<Record<string, string>> {
  if (theme === null) {
    return {};
  }
  const colors = paletteRoleColors(theme, light);
  const role = (name: string): string => colors[name] as string;
  const variables: Record<string, string> = {};
  // The page behind everything is the darker of the two exported surfaces in a
  // light palette, so that the panel stands out from it like in a dark one.
  const swapped = light && theme.light !== undefined;
  const bg = role(swapped ? "panel" : "background");
  const base = role(swapped ? "background" : "panel");
  const fg = role("foreground");
  const border = role("border");
  const accentRole = role("accent");
  // The ink for shadows/scrims is the dark end of each palette: the background
  // in a dark palette, the foreground in a light palette.
  const ink = light ? fg : bg;
  // The three surfaces: the panel, a row or chip on it, and a card.
  const tone = light ? accentRole : role("muted");
  const [rowShare, cardShare] = light ? [7, 14] : [9, 20];
  const surfaces = ((): (Rgb | null)[] => {
    const [back, front, shade] = [parseHex(bg), parseHex(base), parseHex(tone)];
    return back === null || front === null || shade === null
      ? [null]
      : [back, blend(front, back, 38), blend(front, shade, rowShare), blend(front, shade, cardShare)];
  })();
  const text = (name: string): string => readable(role(name), fg, surfaces);

  variables["--bg"] = bg;
  variables["--bg-raised"] = mix(bg, base, 30);
  variables["--panel"] = mix(base, bg, 38);
  variables["--panel-2"] = mix(base, tone, rowShare);
  variables["--panel-3"] = mix(base, tone, cardShare);
  variables["--border"] = tint(fg, 15);
  variables["--border-soft"] = tint(fg, 9);
  variables["--border-strong"] = tint(fg, 26);
  variables["--text"] = fg;
  variables["--text-soft"] = mix(fg, bg, 18);
  variables["--muted"] = text("muted");
  variables["--faint"] = variables["--muted"] as string;
  variables["--accent"] = text("accent");
  variables["--accent-dim"] = tint(variables["--accent"] as string, 14);
  variables["--accent-hover"] = mix(variables["--accent"] as string, fg, 12);
  variables["--accent-contrast"] = bg;
  variables["--accent-blue"] = text("link");
  variables["--heading"] = role("heading");
  variables["--meta"] = role("meta");
  variables["--ok"] = text("success");
  variables["--warn"] = text("warning");
  variables["--bad"] = text("danger");
  variables["--link"] = text("link");
  variables["--brand-fg"] = variables["--accent-contrast"] as string;
  variables["--brand-end"] = role("banner_bottom");
  variables["--sidebar-top"] = bg;
  variables["--sidebar-bottom"] = bg;
  variables["--input-bg"] = bg;
  variables["--input-border"] = mix(border, role("muted"), 30);
  variables["--input-text"] = fg;
  variables["--focus-ring"] = tint(variables["--accent"] as string, 45);
  variables["--overlay"] = tint(ink, 68);
  variables["--overlay-ink"] = ink;
  variables["--shadow"] = tint(ink, 45);
  variables["--shadow-ink"] = ink;
  variables["--shadow-soft"] = tint(ink, 28);
  variables["--shadow-strong"] = tint(ink, 60);
  variables["--well"] = bg;
  variables["--ok-soft"] = tint(variables["--ok"] as string, 13);
  variables["--ok-line"] = tint(variables["--ok"] as string, 32);
  variables["--warn-soft"] = tint(variables["--warn"] as string, 13);
  variables["--warn-line"] = tint(variables["--warn"] as string, 32);
  variables["--bad-soft"] = tint(variables["--bad"] as string, 13);
  variables["--bad-line"] = tint(variables["--bad"] as string, 30);
  variables["--info-soft"] = tint(variables["--link"] as string, 10);
  variables["--info-line"] = tint(variables["--link"] as string, 30);
  variables["--on-strong"] = bg;
  variables["--control-h"] = "36px";
  variables["--radius"] = "14px";
  variables["--radius-sm"] = "8px";
  variables["--mono"] = '"Geist Mono", ui-monospace, monospace';
  variables["--sans"] = "Geist, Inter, system-ui, sans-serif";
  variables["color-scheme"] = light ? "light" : "dark";
  return variables;
}

/**
 * themeVariables is the App-facing entry: every CSS custom property the
 * stylesheet needs for this palette and appearance. Kept as the old name so
 * the entry point only applies the returned map.
 */
export function themeVariables(theme: ThemeInfo | null, light: boolean): Readonly<Record<string, string>> {
  return deriveThemeVariables(theme, light);
}

/** readThemePreference reads a theme/appearance preference row's set state. */
export function themeOptionLabel(theme: ThemeInfo): string {
  return theme.label.length > 0 ? theme.label : theme.name;
}

/** themeListSignature is a stable key for React effect dependencies. */
export function themeListSignature(themes: readonly ThemeInfo[]): string {
  return themes.map((theme) => `${theme.name}:${theme.label}`).join("|");
}
