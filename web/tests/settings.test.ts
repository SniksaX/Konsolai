// P4 settings: pure helper tests (no browser, no React). They pin the
// presentation logic the redesigned SettingsPage relies on: dirty detection,
// list parsing, search across sections, source badges, exact model names,
// secret redaction and the About/Appearance mappings.

import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

import {
  ABOUT_WARNING,
  addListItem,
  addModelProblem,
  aboutDatabaseLabel,
  aboutPathDisplay,
  aboutPaths,
  activeConfigSection,
  configSectionLabel,
  configSectionOptions,
  configuredModelName,
  defaultDisplay,
  draftFromDefault,
  fieldDraftFromKey,
  fieldPayload,
  isFieldDirty,
  isReadOnly,
  matchCount,
  contextNote,
  contextProblem,
  dayLimitProblem,
  modelFieldDraft,
  modelFromDraft,
  modelRolesSummary,
  numberDraftProblem,
  parseListInput,
  priceProblem,
  probeChip,
  readErrorMessage,
  readModelProbe,
  readOnlyReason,
  settingsEscAction,
  secretFormsReducer,
  INITIAL_SECRET_FORMS,
  removeListItem,
  restartBadge,
  roleSelection,
  searchConfigSections,
  serializeListInput,
  sourceBadge,
  themeSwatchStyle,
  totalKeys,
  validProviderName,
} from "../src/settings.ts";
import { reportedContext } from "../src/config.ts";
import type { ConfigKey, ConfigResponse, ThemeInfo } from "../src/types.ts";



const SRC_DIR = join(dirname(fileURLToPath(import.meta.url)), "..", "src");

/** readSource reads one web/src source file for static structure guards. */
function readSource(name: string): string {
  return readFileSync(join(SRC_DIR, name), "utf8");
}


/** zIndexRules scans naively but correctly for the ladder guard: it tracks the
 * enclosing selector chain (media blocks are dropped) and returns every
 * z-index declaration with its innermost selector. */
function zIndexRules(css: string): readonly { readonly selector: string; readonly value: number }[] {
  const rules: { selector: string; value: number }[] = [];
  const stack: string[] = [];
  // Comments carry prose with braces-like text; strip them before the scan.
  css = css.replace(/\/\*[\s\S]*?\*\//g, "");
  let buffer = "";
  for (const ch of css) {
    if (ch === "{") {
      stack.push(buffer.trim());
      buffer = "";
    } else if (ch === "}") {
      buffer = "";
      stack.pop();
    } else if (ch === ";") {
      const match = /^z-index:\s*(-?\d+)/.exec(buffer.trim());
      if (match !== null) {
        const chain = stack
          .filter((part) => part.length > 0 && !part.startsWith("@"))
          .map((part) => part.trim())
          .filter((part) => part.length > 0);
        rules.push({ selector: chain.join(" "), value: Number.parseInt(match[1] ?? "0", 10) });
      }
      buffer = "";
    } else {
      buffer += ch;
    }
  }
  return rules;
}

/** zIndexOf returns the last z-index declared for a selector in any stylesheet. */
function zIndexOf(rules: readonly { readonly selector: string; readonly value: number }[], selector: string): number | null {
  let found: number | null = null;
  for (const rule of rules) {
    const parts = rule.selector.split(",").map((part) => part.trim());
    if (parts.includes(selector) || rule.selector.trim() === selector) {
      found = rule.value;
    }
  }
  return found;
}

const STYLES_DIR = join(dirname(fileURLToPath(import.meta.url)), "..", "src", "styles");

/** readStyle reads one web/src/styles/*.css file. */
function readStyle(name: string): string {
  return readFileSync(join(STYLES_DIR, name), "utf8");
}

/**
 * declarationsFor returns the concatenated declaration bodies of every rule
 * whose selector list contains the given selector. It is a small scan, not a
 * CSS parser: the stylesheets are hand-written, one selector per rule.
 */
function declarationsFor(css: string, selector: string): string {
  const bodies: string[] = [];
  let index = 0;
  while (index < css.length) {
    const at = css.indexOf(selector, index);
    if (at < 0) {
      break;
    }
    const before = css[at - 1] ?? "";
    const after = css[at + selector.length] ?? "";
    const boundary = /[\s,{}>+~]/.test(before) && /[\s,{>+~]/.test(after);
    if (!boundary) {
      index = at + selector.length;
      continue;
    }
    const open = css.indexOf("{", at + selector.length);
    const close = open < 0 ? -1 : css.indexOf("}", open);
    if (open < 0 || close < 0) {
      break;
    }
    const head = css.slice(css.lastIndexOf("}", at) + 1, open);
    if (head.includes(selector)) {
      bodies.push(css.slice(open + 1, close));
    }
    index = close + 1;
  }
  return bodies.join("\n");
}

function key(overrides: Partial<ConfigKey>): ConfigKey {
  return {
    key: "ui.theme",
    type: "text",
    description: "",
    source: "default",
    editable: true,
    restart_needed: false,
    ...overrides,
  };
}

const CONFIG: ConfigResponse = {
  sections: [
    {
      name: "ui",
      keys: [
        key({ key: "ui.theme", type: "select", value: "amber", default: "amber", options: ["amber", "jade"], description: "Page theme" }),
        key({ key: "ui.font_size", type: "number", value: 14, default: 13, limits: { min: 10, max: 20 }, description: "Font size" }),
      ],
    },
    {
      name: "router",
      keys: [
        key({ key: "router.action_verbs", type: "list", value: ["create", "write"], default: [], description: "Verbs that suggest an action" }),
        key({ key: "router.targets", type: "list", value: [], default: [], description: "Nouns that name a target" }),
      ],
    },
    {
      name: "database",
      keys: [
        key({ key: "database.url", type: "secret", source: "environment", editable: false, note: "set by KONSOLAI_DATABASE_URL", set: true, description: "Postgres URL" }),
      ],
    },
  ],
};

test("settings search matches key names and descriptions across sections", () => {
  const byKey = searchConfigSections(CONFIG, "font_size");
  assert.deepEqual(
    byKey.map((match) => [match.section, match.keys.map((item) => item.key)]),
    [["ui", ["ui.font_size"]]],
  );
  const byDescription = searchConfigSections(CONFIG, "PAGE THEME");
  assert.deepEqual(
    byDescription.map((match) => match.section),
    ["ui"],
  );
  const across = searchConfigSections(CONFIG, "suggest");
  assert.deepEqual(
    across.map((match) => match.label),
    ["Router"],
  );
  assert.equal(matchCount(across), 1);
  assert.equal(searchConfigSections(CONFIG, "   ").length, 0);
  assert.equal(searchConfigSections(null, "theme").length, 0);
  assert.equal(searchConfigSections(CONFIG, "nothing-matches").length, 0);
  // Every match keeps its section name so the rendered row can show it.
  for (const match of searchConfigSections(CONFIG, "router")) {
    assert.equal(match.section, "router");
    assert.ok(match.keys.length > 0);
  }
});

test("settings section labels and counts are stable", () => {
  assert.equal(configSectionLabel("llm"), "LLM");
  assert.equal(configSectionLabel("ui"), "UI");
  assert.equal(configSectionLabel("mcp"), "MCP");
  assert.equal(configSectionLabel("custom"), "Custom");
  assert.equal(configSectionLabel("  "), "Other");
  assert.deepEqual(
    configSectionOptions(CONFIG).map((option) => [option.name, option.label, option.count]),
    [
      ["ui", "UI", 2],
      ["router", "Router", 2],
      ["database", "Database", 1],
    ],
  );
  assert.equal(configSectionOptions(null).length, 0);
  assert.equal(totalKeys(CONFIG), 5);
  assert.equal(activeConfigSection(CONFIG, "router")?.name, "router");
  assert.equal(activeConfigSection(CONFIG, "missing")?.name, "ui");
  assert.equal(activeConfigSection(CONFIG, null)?.name, "ui");
  assert.equal(activeConfigSection(null, "ui"), null);
});

test("settings dirty detection follows the control type", () => {
  const numberKey = key({ key: "ui.font_size", type: "number", value: 14, default: 13 });
  assert.equal(isFieldDirty(numberKey, "14"), false);
  assert.equal(isFieldDirty(numberKey, "14.0"), false);
  assert.equal(isFieldDirty(numberKey, "15"), true);
  assert.equal(isFieldDirty(numberKey, ""), true);
  assert.equal(isFieldDirty(numberKey, "abc"), true);

  const switchKey = key({ key: "ui.banner", type: "switch", value: true, default: true });
  assert.equal(isFieldDirty(switchKey, true), false);
  assert.equal(isFieldDirty(switchKey, false), true);
  assert.equal(isFieldDirty(switchKey, "false"), true);

  const listKey = key({ key: "router.targets", type: "list", value: ["a", "b"], default: [] });
  assert.equal(isFieldDirty(listKey, ["a", "b"]), false);
  assert.equal(isFieldDirty(listKey, ["b", "a"]), true);
  assert.equal(isFieldDirty(listKey, ["a"]), true);
  assert.equal(isFieldDirty(listKey, []), true);

  const textKey = key({ key: "ui.title", type: "text", value: "hello", default: "" });
  assert.equal(isFieldDirty(textKey, "hello"), false);
  assert.equal(isFieldDirty(textKey, "hello!"), true);
  assert.equal(isFieldDirty(textKey, ""), true);
  // A key without a value (omitted on the wire) is dirty for any draft.
  const noValue = key({ key: "ui.note", type: "text" });
  assert.equal(isFieldDirty(noValue, ""), false);
  assert.equal(isFieldDirty(noValue, "x"), true);
});

test("settings field drafts and payloads keep the wire types", () => {
  assert.equal(fieldDraftFromKey(key({ type: "switch", value: true })), true);
  assert.equal(fieldDraftFromKey(key({ type: "number", value: 7 })), "7");
  assert.deepEqual(fieldDraftFromKey(key({ type: "list", value: ["x"] })), ["x"]);
  assert.equal(fieldDraftFromKey(key({ type: "select", value: "amber" })), "amber");
  assert.equal(fieldDraftFromKey(key({ type: "number", value: undefined })), "");
  assert.deepEqual(fieldPayload(key({ type: "list" }), ["a", "b"]), ["a", "b"]);
  assert.equal(fieldPayload(key({ type: "number" }), "12.5"), 12.5);
  assert.equal(fieldPayload(key({ type: "number" }), "nope"), undefined);
  assert.equal(fieldPayload(key({ type: "switch" }), true), true);
  assert.equal(fieldPayload(key({ type: "switch" }), "true"), true);
  assert.equal(fieldPayload(key({ type: "text" }), "hi"), "hi");
  const numberKey = key({ type: "number", limits: { min: 10, max: 20 } });
  assert.equal(numberDraftProblem(numberKey, "5"), "Must be at least 10");
  assert.equal(numberDraftProblem(numberKey, "25"), "Must be at most 20");
  assert.equal(numberDraftProblem(numberKey, "15"), null);
  assert.equal(numberDraftProblem(numberKey, "abc"), "Enter a number");
  assert.equal(draftFromDefault(key({ type: "number", default: 13 })), "13");
});

test("settings list editing trims, dedupes and removes", () => {
  assert.deepEqual(parseListInput("a, b\nc\n\n b "), ["a", "b", "c"]);
  assert.deepEqual(parseListInput(""), []);
  assert.equal(serializeListInput(["a", "b"]), "a\nb");
  assert.deepEqual(addListItem(["a"], " b "), ["a", "b"]);
  assert.deepEqual(addListItem(["a"], "a"), ["a"]);
  assert.deepEqual(addListItem(["a"], "   "), ["a"]);
  assert.deepEqual(removeListItem(["a", "b", "c"], 1), ["a", "c"]);
  assert.deepEqual(removeListItem(["a"], 4), ["a"]);
  assert.deepEqual(removeListItem(["a"], -1), ["a"]);
});

test("settings defaults render on one line", () => {
  // 0.7.1: no "—" in user-facing text.
  assert.equal(defaultDisplay(undefined), "not set");
  assert.equal(defaultDisplay(null), "not set");
  assert.equal(defaultDisplay(true), "on");
  assert.equal(defaultDisplay(false), "off");
  assert.equal(defaultDisplay(14), "14");
  assert.equal(defaultDisplay("amber"), "amber");
  assert.equal(defaultDisplay(""), '""');
  assert.equal(defaultDisplay(["a", "b"]), '["a","b"]');
  assert.equal(defaultDisplay([]), "[]");
});

test("settings source badges and read-only reasons", () => {
  const env = key({ key: "database.url", type: "secret", source: "environment", editable: false, note: "set by KONSOLAI_DATABASE_URL" });
  assert.equal(sourceBadge(env).label, "env");
  assert.equal(sourceBadge(env).readOnly, true);
  assert.equal(isReadOnly(env), true);
  assert.equal(readOnlyReason(env), "set by KONSOLAI_DATABASE_URL");
  const flag = key({ source: "flag", editable: false });
  assert.equal(sourceBadge(flag).label, "flag");
  assert.equal(isReadOnly(flag), true);
  assert.equal(sourceBadge(key({ source: "file" })).label, "file");
  assert.equal(sourceBadge(key({ source: "profile" })).label, "profile");
  assert.equal(sourceBadge(key({ source: "default" })).label, "default");
  const forced = key({ editable: false, source: "file" });
  assert.equal(isReadOnly(forced), true);
  assert.equal(readOnlyReason(forced), "read-only");
  assert.equal(restartBadge(key({ restart_needed: true })), true);
  assert.equal(restartBadge(key({})), false);
});

test("settings model names stay exactly as configured", () => {
  assert.equal(configuredModelName("openai_api"), "openai_api");
  assert.equal(configuredModelName("  Mixed_Case  "), "Mixed_Case");
  assert.equal(configuredModelName(""), "");
  assert.equal(modelRolesSummary({ roles: ["main", "fast"] }), "main · fast");
  assert.equal(modelRolesSummary({ roles: [] }), "no role");
  assert.equal(modelRolesSummary(null), "no role");
  assert.equal(roleSelection(["main", "fast"]), "main");
  assert.equal(roleSelection(["fast"]), "fast");
  assert.equal(roleSelection([]), "");
  const exact = `<`; // guard the name is not passed through a title-case helper
  assert.equal(configuredModelName(exact), exact);
});

test("settings probe chips and model drafts are tolerant", () => {
  assert.deepEqual(probeChip("online · 12 ms"), { status: "online", latency: "12 ms", tone: "ok" });
  assert.deepEqual(probeChip("offline"), { status: "offline", latency: null, tone: "bad" });
  assert.deepEqual(probeChip("degraded"), { status: "degraded", latency: null, tone: "warn" });
  assert.deepEqual(probeChip("checking"), { status: "checking", latency: null, tone: "warn" });
  assert.deepEqual(probeChip("weird"), { status: "weird", latency: null, tone: "muted" });
  assert.equal(probeChip(""), null);
  assert.equal(probeChip(undefined), null);
  assert.deepEqual(modelFieldDraft({ model: " qwen ", endpoint: " http://x ", price_in: 0.15, price_out: 0 }), {
    model: "qwen",
    endpoint: "http://x",
    price_in: "0.15",
    price_cached: "",
    price_out: "0",
    day_limit: "",
    vision: undefined,
    context: "",
  });
  assert.deepEqual(modelFieldDraft(null), { model: "", endpoint: "", price_in: "", price_cached: "", price_out: "", day_limit: "", vision: undefined, context: "" });
  assert.equal(readModelProbe(null)["x"], undefined);
  assert.deepEqual(readModelProbe({ a: "online", b: "" }), { a: "online" });
});

test("the context window of a model: a number of tokens, or not set", () => {
  const model = { name: "a", model: "m", endpoint: "http://x", remote: true, key_set: true, roles: ["main"], context: 0 };
  const draft = modelFieldDraft(model);
  assert.equal(draft.context, "");
  assert.equal(modelFieldDraft({ ...model, context: 128000 }).context, "128000");
  assert.equal(modelFromDraft(model, { ...draft, context: "128,000" }).context, 128000);
  assert.equal(modelFromDraft({ ...model, context: 128000 }, draft).context, 0);
  for (const bad of ["12k", "-1", "100", "1.5"]) {
    assert.match(contextProblem(bad) ?? "", /a number of tokens from 4,096/);
    assert.equal(modelFromDraft(model, { ...draft, context: bad }).context, 0);
  }
  assert.equal(contextProblem(""), null);
});

test("the settings say which window counts while none is set", () => {
  assert.deepEqual(contextNote({}, null), { text: "Not set. If the server does not say it, Konsolai works with 32,768 tokens, and long work can stop there.", guess: true });
  assert.match(contextNote({}, 0).text, /^Not set, and the server does not say it: Konsolai works with 32,768 tokens/);
  assert.deepEqual(contextNote({}, 9000), { text: "Not set: the server says 9,000 tokens.", guess: false });
  assert.match(contextNote({ provider_context: 128000 }, 0).text, /^Not set: 128,000 tokens, as this provider has/);
  assert.deepEqual([reportedContext({ context: 0 }), reportedContext({ context: 9 }), reportedContext({}), reportedContext(null)], [0, 9, null, null]);
});

test("the daily limit of a model: USD, or none, and it needs a price", () => {
  const model = { name: "a", model: "m", endpoint: "http://x", remote: true, key_set: true, roles: ["main"], price_in: 1, price_out: 0, day_limit: 0 };
  const draft = modelFieldDraft(model);
  assert.equal(draft.day_limit, "");
  assert.equal(modelFieldDraft({ ...model, day_limit: 2.5 }).day_limit, "2.5");
  assert.equal(modelFromDraft(model, { ...draft, day_limit: "2.5" }).day_limit, 2.5);
  assert.equal(modelFromDraft({ ...model, day_limit: 2 }, draft).day_limit, 0);
  for (const bad of ["-1", "much"]) {
    assert.match(dayLimitProblem({ ...draft, day_limit: bad }) ?? "", /number of USD/);
    assert.equal(modelFromDraft({ ...model, day_limit: 2 }, { ...draft, day_limit: bad }).day_limit, 2);
  }
  assert.match(dayLimitProblem({ ...draft, price_in: "", day_limit: "2" }) ?? "", /needs the prices/);
  assert.equal(dayLimitProblem({ ...draft, price_in: "" }), null);
});

test("settings model prices: an empty cached price is not set, and 0 is a price", () => {
  const model = { name: "a", model: "m", endpoint: "http://x", remote: true, key_set: true, roles: ["main"], price_in: 0.15, price_out: 0.6 };
  const draft = modelFieldDraft(model);
  assert.deepEqual(modelFromDraft(model, draft), { ...model, price_cached: undefined, day_limit: undefined, vision: undefined, context: undefined });
  assert.equal(modelFromDraft(model, { ...draft, price_cached: "0" }).price_cached, 0);
  assert.equal(modelFromDraft(model, { ...draft, price_cached: " 0.003 " }).price_cached, 0.003);
  assert.equal(modelFromDraft({ ...model, price_cached: 0 }, { ...draft, price_cached: "" }).price_cached, undefined);
  assert.equal(modelFieldDraft({ ...model, price_cached: 0 }).price_cached, "0");
  assert.equal(modelFromDraft(model, { ...draft, price_in: "" }).price_in, 0);
  // Text that is no price never replaces the saved one.
  assert.equal(modelFromDraft(model, { ...draft, price_in: "0,2" }).price_in, 0.15);
  assert.deepEqual(["", " ", "0", "0.2"].map(priceProblem), [null, null, null, null]);
  for (const text of ["0,2", "-1", "abc", "Infinity"]) {
    assert.match(priceProblem(text) ?? "", /0 or more/, text);
  }
});

test("settings model add validation and provider names", () => {
  assert.equal(addModelProblem({ name: "", model: "m", endpoint: "http://x" }), "Name is required");
  assert.equal(addModelProblem({ name: "a", model: "", endpoint: "http://x" }), "Model id is required");
  assert.equal(addModelProblem({ name: "a", model: "m", endpoint: "" }), "Endpoint is required");
  assert.equal(addModelProblem({ name: "a", model: "m", endpoint: "http://x" }), null);
  assert.equal(validProviderName("openai"), true);
  assert.equal(validProviderName("  "), false);
  assert.equal(validProviderName("bad=name"), false);
  assert.equal(validProviderName("x".repeat(121)), false);
});

test("settings theme swatches use the server palette, not a client table", () => {
  const theme: ThemeInfo = {
    name: "jade",
    label: "Jade",
    colors: {
      background: "#010203",
      panel: "#040506",
      border: "#070809",
      foreground: "#0a0b0c",
      accent: "#0d0e0f",
      muted: "#101112",
    },
  };
  const style = themeSwatchStyle(theme);
  assert.equal(style["--sx-swatch-bg"], "#010203");
  assert.equal(style["--sx-swatch-panel"], "#040506");
  assert.equal(style["--sx-swatch-border"], "#070809");
  assert.equal(style["--sx-swatch-text"], "#0a0b0c");
  assert.equal(style["--sx-swatch-accent"], "#0d0e0f");
  assert.equal(style["--sx-swatch-muted"], "#101112");
  const empty = themeSwatchStyle({ name: "x", label: "X", colors: {} });
  for (const value of Object.values(empty)) {
    assert.equal(value, "");
  }
});

test("settings About rows, warning and error bounds", () => {
  const paths = aboutPaths({ version: "0.7.0", config_path: "/c", state_path: "/s", secrets_path: "/k", database_url_set: true });
  assert.deepEqual(
    paths.map((row) => row.label),
    ["Config", "State", "Secrets"],
  );
  assert.equal(paths[0]?.value, "/c");
  assert.equal(aboutPathDisplay(""), "not available");
  assert.equal(aboutPathDisplay("/c"), "/c");
  assert.equal(aboutDatabaseLabel({ version: "0", config_path: "", state_path: "", secrets_path: "", database_url_set: true }), "configured");
  assert.equal(aboutDatabaseLabel(null), "not configured");
  assert.match(ABOUT_WARNING, /as powerful as editing config\.yaml/);
  assert.match(ABOUT_WARNING, /local token/);
  assert.equal(readErrorMessage("  boom  "), "boom");
  assert.ok(readErrorMessage("x".repeat(500)).length <= 400);
});

test("Q7 the switch input covers the positioned track instead of a 1px probe", () => {
  const css = readStyle("settings.css");
  const wrapper = declarationsFor(css, ".sx-switch");
  assert.match(wrapper, /position:\s*relative/, "the switch wrapper must position the track");
  const input = declarationsFor(css, ".sx-switch__input");
  assert.match(input, /position:\s*absolute/);
  assert.match(input, /inset:\s*0/);
  assert.match(input, /opacity:\s*0/);
  assert.match(input, /cursor:\s*pointer/);
  assert.match(input, /width:\s*100%/);
  assert.match(input, /height:\s*100%/);
  assert.match(input, /margin:\s*0/);
  // The old invisible 1px checkbox is what made clicks and keyboard focus miss.
  assert.doesNotMatch(input, /width:\s*1px/);
  assert.doesNotMatch(input, /height:\s*1px/);
});

test("Q12 narrow navigation is always the top tab row and is never hidden", () => {
  // Every stylesheet is scanned, not just settings.css: no rule may hide the
  // settings navigation on narrow windows (the old inverted menu did).
  for (const name of ["app.css", "settings.css", "sidebar.css", "picker.css"]) {
    let css = "";
    try {
      css = readStyle(name);
    } catch {
      continue; // a track may not ship every stylesheet yet
    }
    const nav = declarationsFor(css, ".sx-nav");
    assert.doesNotMatch(nav, /display:\s*none/, `${name} hides .sx-nav`);
  }
  const css = readStyle("settings.css");
  // The menu-toggle component rule is gone for good.
  assert.equal(declarationsFor(css, ".sx-header__menu").trim(), "");
  assert.doesNotMatch(css, /\.sx-settings--menu/);
});

test("Q9b Escape runs one pure action so the search field no longer closes Settings", () => {
  const cases: readonly [{ readonly targetIsField: boolean; readonly searchValue: string; readonly fieldDirty?: boolean; readonly isSearchField?: boolean }, string][] = [
    // In a non-empty search field: clear the search, never close the page.
    [{ targetIsField: true, isSearchField: true, searchValue: "theme", fieldDirty: false }, "clear-search"],
    // An empty search field closes.
    [{ targetIsField: true, isSearchField: true, searchValue: "", fieldDirty: false }, "close"],
    // Another (non-search) field blurs; the page and the draft stay.
    [{ targetIsField: true, isSearchField: false, searchValue: "", fieldDirty: false }, "blur-field"],
    // A dirty field also only blurs: Esc never reverts an edit silently.
    [{ targetIsField: true, isSearchField: false, searchValue: "", fieldDirty: true }, "blur-field"],
    // Another field only blurs even while a search is active (the search stays).
    [{ targetIsField: true, isSearchField: false, searchValue: "theme", fieldDirty: true }, "blur-field"],
    // Focus outside any field closes the page.
    [{ targetIsField: false, searchValue: "", fieldDirty: false }, "close"],
    [{ targetIsField: false, searchValue: "theme", fieldDirty: false }, "close"],
    // Whitespace is an empty search.
    [{ targetIsField: true, isSearchField: true, searchValue: "   ", fieldDirty: false }, "close"],
  ];
  for (const [input, want] of cases) {
    assert.equal(settingsEscAction(input), want, JSON.stringify(input));
  }
});

test("Q9b the document key listener is registered once and reads onClose through a ref", () => {
  const source = readSource("components/SettingsPage.tsx");
  // One document listener, not one per App render.
  assert.equal((source.match(/document\.addEventListener\("keydown"/g) ?? []).length, 1);
  // The listener effect reads its state through refs and is never re-armed.
  assert.match(source, /onCloseRef\.current = props\.onClose/);
  assert.match(source, /searchRef\.current = search/);
  const listenerAt = source.indexOf('document.addEventListener("keydown"');
  assert.ok(listenerAt > 0);
  assert.match(source.slice(listenerAt, listenerAt + 600), /\}, \[\]\);/);
});

test("Q10 the replace and add secret forms keep separate state", () => {
  let state = INITIAL_SECRET_FORMS;
  assert.deepEqual(state, { revealed: null, replaceValue: "", addName: "", addValue: "" });

  // Opening Replace resets only its own value.
  state = secretFormsReducer(state, { type: "reveal", name: "openai" });
  assert.equal(state.revealed, "openai");
  assert.equal(state.replaceValue, "");
  state = secretFormsReducer(state, { type: "replace-value", value: "sk-replace" });
  assert.equal(state.replaceValue, "sk-replace");

  // Typing a provider name/value in Add never touches the open Replace field.
  state = secretFormsReducer(state, { type: "add-name", value: "anthropic" });
  state = secretFormsReducer(state, { type: "add-value", value: "sk-add" });
  assert.equal(state.replaceValue, "sk-replace");
  assert.equal(state.revealed, "openai");
  assert.equal(state.addName, "anthropic");
  assert.equal(state.addValue, "sk-add");

  // The typed replace value never fills the add form (and cannot enable Add key
  // on its own): this is the original leak.
  const typedReplace = secretFormsReducer(INITIAL_SECRET_FORMS, { type: "replace-value", value: "sk-leak" });
  assert.equal(typedReplace.addValue, "");
  assert.equal(validProviderName(typedReplace.addName), false);
  assert.equal(validProviderName(typedReplace.addName) && typedReplace.addValue.length > 0, false);

  // Submitting Add keeps the open Replace intact.
  const afterAdd = secretFormsReducer(state, { type: "submit-add" });
  assert.equal(afterAdd.revealed, "openai");
  assert.equal(afterAdd.replaceValue, "sk-replace");
  assert.equal(afterAdd.addName, "");
  assert.equal(afterAdd.addValue, "");

  // Submitting Replace clears only the replace form.
  const afterReplace = secretFormsReducer(afterAdd, { type: "submit-replace" });
  assert.equal(afterReplace.revealed, null);
  assert.equal(afterReplace.replaceValue, "");
  assert.equal(afterReplace.addName, "");
  assert.equal(afterReplace.addValue, "");

  // Cancelling Replace resets only its own value.
  let cancelState = secretFormsReducer(INITIAL_SECRET_FORMS, { type: "reveal", name: "openai" });
  cancelState = secretFormsReducer(cancelState, { type: "replace-value", value: "sk-cancel" });
  cancelState = secretFormsReducer(cancelState, { type: "add-value", value: "sk-add" });
  cancelState = secretFormsReducer(cancelState, { type: "hide" });
  assert.equal(cancelState.revealed, null);
  assert.equal(cancelState.replaceValue, "");
  assert.equal(cancelState.addValue, "sk-add");
});

test("Z the settings z-index ladder sits above the right panel and below menus/dialogs", () => {
  // One guard reads every stylesheet: B owns the app.css values for the sidebar,
  // right panel and menus/dialogs; C owns .sx-settings in settings.css.
  const rules: { selector: string; value: number }[] = [];
  for (const name of ["app.css", "sidebar.css", "side.css", "picker.css", "menu.css", "settings.css"]) {
    try {
      rules.push(...zIndexRules(readStyle(name)));
    } catch {
      continue;
    }
  }
  const sidebar = zIndexOf(rules, ".sidebar");
  const rightPanel = zIndexOf(rules, ".right-panel--file");
  const settings = zIndexOf(rules, ".sx-settings");
  const dialogOverlay = zIndexOf(rules, ".overlay");
  const menuPanel = zIndexOf(rules, ".menu");
  assert.equal(sidebar, 30, "sidebar overlay must sit at 30");
  assert.equal(rightPanel, 15, "an open file must sit at 15");
  assert.equal(settings, 55, "settings must sit at 55");
  assert.equal(dialogOverlay, 60, "dialogs must sit at 60");
  assert.equal(menuPanel, 61, "menus must sit at 61");
  // The whole ladder must be ordered, not just the individual values.
  assert.ok((rightPanel ?? 0) < (sidebar ?? 0));
  assert.ok((sidebar ?? 0) < (settings ?? 0));
  assert.ok((settings ?? 0) < (dialogOverlay ?? 0));
});
