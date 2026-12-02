// R11 themes/appearance: the page derives its CSS variables from the server's
// exported terminal palettes (bootstrap.themes); there is no palette table in
// the client. The mapping below only names which page role each server color
// key paints.

import type { AppearanceInfo, ThemeInfo, ThemePreference } from "./types.ts";
import { isRecord, readArray, readTrimmed } from "./read.ts";

/** The default theme name; the server exports amber first. */
export const DEFAULT_THEME_NAME = "amber";

/** Server palette role -> page CSS custom property. */
export const THEME_ROLE_VARS: Readonly<Record<string, string>> = {
  background: "--bg",
  panel: "--panel",
  border: "--border",
  foreground: "--text",
  muted: "--muted",
  subtle: "--faint",
  accent: "--accent",
  accent_dim: "--accent-dim",
  heading: "--accent-blue",
  meta: "--accent-blue",
  success: "--ok",
  warning: "--warn",
  danger: "--bad",
  link: "--accent-blue",
};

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

/**
 * themeVariables maps a palette into the CSS custom properties the page uses.
 * Only roles the CSS actually defines are returned; unknown keys are ignored.
 */
export function themeVariables(theme: ThemeInfo | null, light: boolean): Readonly<Record<string, string>> {
  if (theme === null) {
    return {};
  }
  const source = light && theme.light !== undefined ? theme.light : theme.colors;
  const variables: Record<string, string> = {};
  for (const [role, cssVar] of Object.entries(THEME_ROLE_VARS)) {
    const color = source[role];
    if (typeof color === "string" && color.length > 0) {
      variables[cssVar] = color;
    }
  }
  if (Object.keys(variables).length === 0) {
    return {};
  }
  variables["color-scheme"] = light ? "light" : "dark";
  return variables;
}

/** readThemePreference reads a theme/appearance preference row's set state. */
export function themeOptionLabel(theme: ThemeInfo): string {
  return theme.label.length > 0 ? theme.label : theme.name;
}

/** themeListSignature is a stable key for React effect dependencies. */
export function themeListSignature(themes: readonly ThemeInfo[]): string {
  return themes.map((theme) => `${theme.name}:${theme.label}`).join("|");
}
