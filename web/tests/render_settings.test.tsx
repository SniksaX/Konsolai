// P4 settings render tests: SSR-only structural coverage of the redesigned
// settings surface (no Chromium, no jsdom, no interaction). The interactive
// states are rendered through the optional presentation props (drafts,
// savedKeys, rowErrors, initialDeleteModel, initialRevealSecret, initialSearch)
// or asserted through their pure helpers in tests/settings.test.ts.

import test from "node:test";
import assert from "node:assert/strict";
import * as React from "react";
import { renderToString } from "react-dom/server";

import { SettingsPage } from "../src/components/SettingsPage";
import type { SettingsPageProps, SettingsSection } from "../src/components/SettingsPage";
import { readThemes } from "../src/theme";
import type { Bootstrap, ConfigResponse } from "../src/types";

const BOOTSTRAP = {
  version: "v1",
  app: "0.7.0",
  cwd: "/tmp/demo",
  history: "not-saved",
  models: [{ name: "main", model: "qwen3-coder-30b", remote: false, status: "online" }],
  approval: "ask",
  capabilities: { web: true, trajectory: true, commands: true, files: true },
} as unknown as Bootstrap;

const THEMES = readThemes([
  {
    name: "amber",
    label: "Amber",
    colors: { background: "#0b0a07", panel: "#15120a", border: "#2e2718", foreground: "#f5efe3", accent: "#f2b544", muted: "#a3937a" },
  },
  {
    name: "jade",
    label: "Jade",
    colors: { background: "#06110b", panel: "#0b1a12", border: "#173526", foreground: "#e7f7ec", accent: "#43e08a", muted: "#86a895" },
  },
  {
    name: "mono",
    label: "Mono",
    colors: { background: "#0a0a0a", panel: "#141414", border: "#2a2a2a", foreground: "#efefef", accent: "#bfbfbf", muted: "#909090" },
  },
]);

const CONFIG: ConfigResponse = {
  sections: [
    {
      name: "ui",
      keys: [
        {
          key: "ui.theme",
          value: "jade",
          default: "amber",
          type: "select",
          description: "Page theme",
          source: "file",
          editable: true,
          restart_needed: false,
          options: ["amber", "glacier", "jade"],
        },
        {
          key: "ui.font_size",
          value: 14,
          default: 13,
          type: "number",
          description: "Font size",
          source: "file",
          editable: true,
          restart_needed: true,
          limits: { min: 10, max: 20 },
        },
        {
          key: "ui.show_thinking",
          value: true,
          default: false,
          type: "switch",
          description: "Show the model's thinking",
          source: "file",
          editable: true,
          restart_needed: false,
        },
        {
          key: "ui.title",
          value: "the window title of this Konsolai page",
          default: "a very long default value that must wrap or ellipsis with the full value in its title attribute",
          type: "text",
          description: "Window title",
          source: "file",
          editable: true,
          restart_needed: false,
        },
      ],
    },
    {
      name: "router",
      keys: [
        {
          key: "router.action_verbs",
          value: ["create", "write"],
          default: [],
          type: "list",
          description: "Verbs that suggest an action",
          source: "file",
          editable: true,
          restart_needed: false,
        },
      ],
    },
    {
      name: "database",
      keys: [
        {
          key: "database.url",
          type: "secret",
          description: "Postgres URL",
          source: "environment",
          editable: false,
          restart_needed: true,
          set: true,
          note: "set by KONSOLAI_DATABASE_URL",
        },
      ],
    },
    {
      name: "llm",
      keys: [
        {
          key: "llm.temperature.answer",
          value: 0.3,
          default: 0.3,
          type: "number",
          description: "Answer sampling temperature",
          source: "default",
          editable: true,
          restart_needed: false,
          limits: { min: 0, max: 2 },
        },
      ],
    },
  ],
};

const MODELS = {
  models: [
    { name: "openai_api", model: "gpt-5", endpoint: "https://api.openai.com/v1", remote: true, key_set: true, roles: ["main"] },
    { name: "local", model: "qwen3", endpoint: "http://127.0.0.1:8000/v1", remote: false, key_set: false, roles: ["fast"] },
  ],
  roles: { main: "openai_api", fast: "local" },
} as never;

const SECRETS = { secrets: [{ name: "openai_api", set: true }, { name: "anthropic", set: false }] } as never;
const PROFILES = { current: "default", profiles: ["default", "work"] } as never;
const ABOUT = {
  version: "0.7.0",
  config_path: "/tmp/konsolai-demo/config.yaml",
  state_path: "/tmp/konsolai-demo/state",
  secrets_path: "/tmp/konsolai-demo/secrets",
  database_url_set: true,
} as never;

function baseProps(overrides: Partial<SettingsPageProps> = {}): SettingsPageProps {
  return {
    bootstrap: BOOTSTRAP,
    themes: THEMES,
    appearanceOptions: ["auto", "dark", "light"],
    themeName: "jade",
    appearance: "auto",
    config: CONFIG,
    configLoading: false,
    configError: null,
    savingKey: null,
    models: MODELS,
    modelBusy: null,
    modelProbe: { openai_api: "online · 12 ms" },
    secrets: SECRETS,
    profiles: PROFILES,
    about: ABOUT,
    section: "config",
    onSection: () => undefined,
    onClose: () => undefined,
    onSaveConfig: () => undefined,
    onApplyTheme: () => undefined,
    onApplyAppearance: () => undefined,
    onSaveSecret: () => undefined,
    onSwitchProfile: () => undefined,
    onProbeModel: () => undefined,
    onDeleteModel: () => undefined,
    onSaveModel: () => undefined,
    onAddModel: () => undefined,
    dingEnabled: true,
    onToggleDing: () => undefined,
    ...overrides,
  };
}

function render(overrides: Partial<SettingsPageProps> = {}): string {
  return renderToString(React.createElement(SettingsPage, baseProps(overrides) as never));
}

test("P4 shell: a window with header, search, navigation and close", () => {
  const html = render();
  assert.match(html, /role="dialog"/);
  assert.match(html, /aria-modal="true"/);
  assert.match(html, /aria-label="Settings"/);
  assert.match(html, />Settings</);
  assert.match(html, /aria-label="Search settings"/);
  assert.match(html, /placeholder="Search keys and descriptions"/);
  // One button closes it, in the header, on every section.
  for (const section of ["config", "about"] as const) {
    assert.equal(render({ section }).split(">Close<").length, 2);
  }
  assert.match(html, />Esc</);
  assert.match(html, /aria-label="Settings sections"/);
  for (const label of ["Configuration", "Models and keys", "Profiles", "Appearance", "Notifications", "About"]) {
    assert.match(html, new RegExp(`>${label}<`));
  }
  assert.match(html, /aria-current="page"/);
});

test("P4 configuration shows one section at a time with its sub-navigation", () => {
  const html = render();
  assert.match(html, /aria-label="Configuration sections"/);
  // Sub-navigation labels with key counts.
  assert.match(html, />UI<[\s\S]*?>4</);
  assert.match(html, />Router<[\s\S]*?>1</);
  assert.match(html, />Database<[\s\S]*?>1</);
  assert.match(html, />LLM<[\s\S]*?>1</);
  // Only the active (first) section's keys are rendered.
  assert.match(html, /ui\.theme/);
  assert.match(html, /ui\.font_size/);
  assert.equal(html.includes("router.action_verbs"), false);
  assert.equal(html.includes("database.url"), false);
  // The heading states the section and its key count.
  assert.match(html, /UI<!-- --> <span[^>]*>4<!-- --> keys<\/span>/);
});

test("P4 configuration controls are type-aware and accessible", () => {
  const html = render();
  // Switch: a real checkbox exposed as role="switch" with a label.
  assert.match(html, /role="switch"/);
  assert.match(html, /aria-label="ui\.show_thinking toggle"/);
  // Number: min/max from the contract limits, number input.
  assert.match(html, /type="number"/);
  assert.match(html, /aria-label="ui\.font_size value"/);
  assert.match(html, /min="10"/);
  assert.match(html, /max="20"/);
  // Select: every server option, labelled.
  assert.match(html, /aria-label="ui\.theme choice"/);
  assert.match(html, />glacier</);
  assert.match(html, />jade</);
  // Text: a labelled input.
  assert.match(html, /aria-label="ui\.title value"/);
  // Every control is labelled (no unlabelled input/select in the page).
  for (const tag of html.match(/<(input|select)[^>]*>/g) ?? []) {
    assert.match(tag, /aria-label=|type="search"/);
  }
});

test("P4 configuration rows show the default, reset and restart badges", () => {
  const html = render();
  assert.match(html, /Default:/);
  // The long default is ellipsised via CSS but its full value stays in title.
  assert.match(html, /title="a very long default value that must wrap or ellipsis with the full value in its title attribute"/);
  assert.match(html, />Reset to default</);
  assert.match(html, /restart needed/);
});

test("P4 list editor renders removable chips and an add field", () => {
  // The router section carries the list key in this fixture: render it by
  // initialising the sub-navigation on it.
  const html = render({ initialConfigSection: "router" });
  assert.match(html, /router\.action_verbs/);
  assert.match(html, /aria-label="router\.action_verbs entries"/);
  assert.match(html, /aria-label="Remove create"/);
  assert.match(html, /aria-label="Remove write"/);
  assert.match(html, /aria-label="Add an entry to router\.action_verbs"/);
  assert.match(html, />Add</);
  // A long list stays a list of chips (structural bound for the render).
  const many = Array.from({ length: 40 }, (_, index) => `verb_${index}`);
  const longHtml = render({
    initialConfigSection: "router",
    config: {
      sections: [
        {
          name: "router",
          keys: [
            {
              key: "router.action_verbs",
              value: many,
              default: [],
              type: "list",
              description: "Verbs",
              source: "file",
              editable: true,
              restart_needed: false,
            },
          ],
        },
      ],
    },
  });
  assert.equal((longHtml.match(/sx-chip--item/g) ?? []).length, 40);
});

test("P4 read-only and secret rows never expose a value", () => {
  const html = render({ initialConfigSection: "database" });
  assert.match(html, /database\.url/);
  assert.match(html, /read-only/);
  assert.match(html, /set by KONSOLAI_DATABASE_URL/);
  assert.match(html, /write this value under Models and keys/);
  // The secret's value key must never be rendered as an input value.
  assert.equal(/value="postgres/.test(html), false);
});

test("P4 dirty rows render save, revert and reset", () => {
  const dirty = {
    "ui.font_size": "17",
    "ui.title": "changed title",
  };
  const html = render({ drafts: dirty });
  assert.match(html, /sx-key-row--dirty/);
  assert.match(html, /data-key="ui\.font_size"/);
  assert.match(html, />Save</);
  assert.match(html, />Revert</);
  assert.match(html, />Reset to default</);
});

test("P4 saved and error row states are inline", () => {
  const saved = render({ savedKeys: ["ui.font_size"] });
  assert.match(saved, /sx-row-status--ok/);
  assert.match(saved, /Saved/);
  assert.match(saved, /Saved[\s\S]{0,40}restart needed/);
  const failed = render({ rowErrors: { "ui.theme": "invalid value" } });
  assert.match(failed, /role="alert"/);
  assert.match(failed, /invalid value/);
});

test("P4 loading and error states", () => {
  const loading = render({ config: null, configLoading: true });
  assert.match(loading, /Loading configuration…/);
  assert.match(loading, /aria-label="Loading configuration"/);
  const error = render({ config: null, configLoading: false, configError: "could not load the configuration" });
  assert.match(error, /role="alert"/);
  assert.match(error, /could not load the configuration/);
  const empty = render({ config: { sections: [] }, configLoading: false });
  assert.match(empty, /No configuration keys were returned by this server\./);
});

test("P4 search filters every key across sections and shows section names", () => {
  const html = render({ initialSearch: "theme" });
  assert.match(html, /keys? match(?:es)? “theme”/);
  // A match from the ui section is listed with its section heading.
  assert.match(html, /ui\.theme/);
  assert.match(html, /aria-label="UI matches"/);
  // The match groups name their section; searching hides the sub-navigation.
  assert.match(html, /aria-label="UI matches"/);
  assert.equal(html.includes("ui.font_size"), false);
  const across = render({ initialSearch: "sampling" });
  assert.match(across, /aria-label="LLM matches"/);
  assert.match(across, /llm\.temperature\.answer/);
  const none = render({ initialSearch: "nothing-matches" });
  assert.match(none, /No keys match “nothing-matches”/);
});

test("P4 models: exact configured names, cards, probe chip and add card", () => {
  const html = render({ section: "models" as SettingsSection });
  // The configured name is shown verbatim (the old title-case bug is gone).
  assert.match(html, /openai_api/);
  assert.equal(html.includes("Openai_api"), false);
  assert.match(html, /gpt-5/);
  assert.match(html, /remote/);
  assert.match(html, /key set/);
  assert.match(html, /main/);
  assert.match(html, /fast/);
  assert.match(html, />Test connection</);
  assert.match(html, /aria-label="Delete model openai_api"/);
  assert.match(html, /online[\s\S]{0,80}12 ms/);
  assert.match(html, /Add a model/);
  assert.match(html, /aria-label="New model endpoint"/);
});

test("P4 models: delete confirmation is an explicit second step", () => {
  const html = render({ section: "models" as SettingsSection, initialDeleteModel: "openai_api" });
  assert.match(html, /Delete[\s\S]{0,40}openai_api/);
  assert.match(html, />Confirm delete</);
  assert.match(html, />Cancel</);
});

test("models: only a model with a key asks about its key, and the box is empty", () => {
  const html = render({ section: "models" as SettingsSection, initialDeleteModel: "openai_api" });
  assert.match(html, /<input type="checkbox"\/> (?:<!-- -->)?Delete its key too/);
  assert.equal(render({ section: "models" as SettingsSection, initialDeleteModel: "local" }).includes("Delete its key too"), false);
});

test("models: a key without a model stands in its own list, an older server shows none", () => {
  const secrets = [{ name: "openai_api", set: true }, { name: "old", set: true }];
  const html = render({ section: "models" as SettingsSection, secrets: { secrets, unused: ["old"] } });
  assert.match(html, /Keys without a model[\s\S]*aria-label="Delete key old"/);
  assert.equal(html.includes('aria-label="Replace key old"'), false);
  assert.equal(html.includes('aria-label="Delete key openai_api"'), false);
  for (const older of [{ secrets }, { secrets, unused: [] }]) {
    assert.equal(render({ section: "models" as SettingsSection, secrets: older }).includes("Keys without a model"), false);
  }
});

test("models: an error stays in sight when its model is gone", () => {
  assert.match(render({ section: "models" as SettingsSection, configError: "The key is used by another model." }), /The key is used by another model\./);
});

test("models: each has its key beside it, and a new one takes its key at once", () => {
  const html = render({ section: "models" as SettingsSection });
  assert.match(html, />key set</);
  assert.match(html, /aria-label="Replace key openai_api"/);
  assert.match(html, /aria-label="New model API key"/);
  assert.match(html, /type="password"/);
  assert.equal(html.includes("sk-"), false);
  const open = render({ section: "models" as SettingsSection, initialRevealSecret: "openai_api" });
  assert.match(open, /aria-label="New API key for openai_api"/);
  assert.match(open, />Save key</);
  assert.match(open, /never shown again/);
});

test("models: a model on this computer without a key gets no warning about it", () => {
  const model = (remote: boolean): string => render({ section: "models" as SettingsSection, secrets: null, models: { models: [{ name: "one", model: "m", endpoint: "http://localhost:8000/v1", remote, key_set: false, roles: [] }], roles: { main: "", fast: null } } as never });
  assert.equal(model(false).includes(">no key<"), false);
  assert.match(model(true), />no key</);
});

test("web search: the setting and the key say that the key is optional", () => {
  const keys = [{ key: "tools.web.search", value: "exa", default: "exa", type: "select", description: "who searches the web", source: "default", editable: true, restart_needed: false, options: ["exa", "searxng", "off"] }];
  const row = render({ section: "config" as SettingsSection, config: { sections: [{ name: "tools", keys }] } as never });
  assert.match(row, /Exa needs no key\.[^<]*exa_search/);
  const html = render({ section: "models" as SettingsSection, secrets: { secrets: [{ name: "openai_api", set: true }, { name: "exa_search", set: false }] } as never });
  assert.equal(html.split("Optional, for web searches with Exa.").length, 2);
});

test("P4 profiles: current profile and the restart note", () => {
  const html = render({ section: "profiles" as SettingsSection });
  assert.match(html, /Current profile:/);
  assert.match(html, /needs a restart/);
  assert.match(html, /current/);
  assert.match(html, /aria-label="Use profile work"/);
});

test("P4 appearance: server palette swatches and the segmented control", () => {
  const html = render({ section: "appearance" as SettingsSection });
  assert.equal((html.match(/class="sx-swatch(?=[ "])/g) ?? []).length, 3);
  assert.match(html, /role="radiogroup"/);
  assert.match(html, /aria-label="Theme"/);
  assert.match(html, /aria-checked="true"/);
  assert.match(html, /aria-label="Appearance"/);
  // Swatch preview colours come from the server-exported palette (CSSOM style).
  assert.match(html, /--sx-swatch-accent:#43e08a/);
  assert.match(html, /--sx-swatch-bg:#06110b/);
  // Never a client palette table: labels come from the bootstrap themes.
  for (const label of ["Amber", "Jade", "Mono"]) {
    assert.match(html, new RegExp(`>${label}<`));
  }
  for (const option of ["Auto", "Dark", "Light"]) {
    assert.match(html, new RegExp(`>${option}<`));
  }
});

test("P4 notifications: the browser-only ding toggle", () => {
  const on = render({ section: "notifications" as SettingsSection, dingEnabled: true });
  assert.match(on, /Play a short sound when a question needs you/);
  assert.match(on, /role="switch"/);
  assert.match(on, /checked=""/);
  assert.match(on, /stored in this browser only/);
  assert.match(on, /no config key/);
  const off = render({ section: "notifications" as SettingsSection, dingEnabled: false });
  assert.equal(/role="switch"[^>]*checked/.test(off), false);
});

test("P4 about: paths with copy buttons, database state and the capability warning", () => {
  const html = render({ section: "about" as SettingsSection });
  assert.match(html, /0\.7\.0/);
  assert.match(html, /aria-label="Copy Config path"/);
  assert.match(html, /aria-label="Copy State path"/);
  assert.match(html, /aria-label="Copy Secrets path"/);
  assert.match(html, /\/tmp\/konsolai-demo\/config\.yaml/);
  assert.match(html, /configured/);
  assert.match(html, /as powerful as editing config\.yaml/);
  assert.match(html, /Only the holder of this local token can use it/);
});

test("clear history has one place, in About, and only when the server can", () => {
  const on = { onClearHistory: () => undefined };
  assert.match(render({ section: "about", ...on }), /<button type="button" class="button">(?:(?!<\/button>).)*Clear history<\/button>/);
  assert.equal(render({ section: "about" }).includes("Clear history"), false);
  for (const section of ["config", "models", "profiles", "appearance", "notifications"] as const) {
    assert.equal(render({ section, ...on }).includes("Clear history"), false, section);
  }
});

test("the hosts that need no question, with a button that takes one back", () => {
  const html = render({ section: "models", remoteHosts: ["models.example"] });
  assert.match(html, /Hosts that every chat may use/);
  assert.match(html, /aria-label="Take back that every chat may use models\.example"/);
  assert.match(html, /the next message in every chat asks again/);
  assert.match(html, /Shared files of a project and results of a private MCP server always have a question of their own/);
  const none = render({ section: "models", remoteHosts: [] });
  assert.match(none, /None\. Konsolai asks in each chat/);
  assert.doesNotMatch(none, /Take back/);
  assert.doesNotMatch(render({ section: "models" }), /every chat may use/);
});

test("model prices: three fields for a remote model, and an empty cached price is not 0", () => {
  const model = { name: "api", model: "m", endpoint: "https://example.test/v1", remote: true, key_set: true, roles: ["main"], price_in: 0.15, price_out: 0.6 };
  const field = (label: string, part: Record<string, unknown>): string => {
    const html = render({ section: "models", models: { models: [{ ...model, ...part }], roles: { main: "api", fast: null } } });
    return new RegExp(`<input[^>]*aria-label="${label} of api"[^>]*>`).exec(html)?.[0] ?? "";
  };
  assert.match(field("Input price", {}), /value="0\.15"/);
  assert.match(field("Output price", {}), /value="0\.6"/);
  assert.match(field("Cached input price", {}), /placeholder="not set"/);
  assert.match(field("Cached input price", {}), /value=""/);
  assert.match(field("Cached input price", { price_cached: 0 }), /value="0"/);
  // A model on this machine costs nothing, so it has no prices to set.
  assert.equal(field("Input price", { remote: false }), "");
});

test("the model form says if a model reads pictures, also for one on this machine", () => {
  const chosen = (vision: unknown, remote = true): string => {
    const model = { name: "api", model: "m", endpoint: "http://127.0.0.1:9/v1", remote, key_set: true, roles: [], vision };
    const html = render({ section: "models", models: { models: [model], roles: { main: "api", fast: null } } as never }).replaceAll("<!-- -->", "");
    const group = /aria-label="Reads pictures of api">[\s\S]*?<\/div>/.exec(html)?.[0] ?? "";
    return /aria-pressed="true"[^>]*>([^<]*)</.exec(group)?.[1] ?? "";
  };
  assert.deepEqual([chosen(undefined), chosen(true), chosen(false, false)], ["Not set", "Yes", "No"]);
});

test("the model form has the context window, and says when nobody knows it", () => {
  const card = (part: Record<string, unknown>, said?: number): string => {
    const model = { name: "api", model: "m", endpoint: "http://127.0.0.1:9/v1", remote: false, key_set: true, roles: [], ...part };
    return render({ section: "models", models: { models: [model], roles: { main: "api", fast: null } }, modelContext: said === undefined ? {} : { api: said } } as never);
  };
  assert.match(card({ context: 128000 }), /value="128000"[^>]*aria-label="Context window of api"|aria-label="Context window of api"[^>]*value="128000"/);
  assert.equal(card({ context: 128000 }).includes("Not set. If the server"), false);
  assert.match(card({ context: 0 }), /sx-note--warn">Not set\. If the server does not say it, Konsolai works with 32,768 tokens/);
  assert.match(card({ context: 0, provider_context: 128000 }), /sx-note--muted">Not set: 128,000 tokens/);
  assert.match(card({ context: 0 }, 9000), /Not set: the server says 9,000 tokens/);
});

test("P4 only the selected section renders", () => {
  const html = render({ section: "about" as SettingsSection });
  assert.equal(html.includes("ui.theme"), false);
  assert.equal(html.includes("Test connection"), false);
  assert.match(html, />About</);
  const models = render({ section: "models" as SettingsSection });
  assert.equal(models.includes("aria-label=\"Configuration sections\""), false);
});

test("P4 narrow windows: navigation markup is CSS-only tabs", () => {
  // No JS width logic: the same semantic navigation/sub-navigation markup is
  // reflowed by settings.css media queries. The structural contract is that the
  // tab-able nav items and aria-current stay present at any width.
  const html = render();
  assert.match(html, /class="sx-nav"/);
  assert.match(html, /class="sx-subnav"/);
  assert.match(html, /sx-nav__item--active/);
  assert.match(html, /sx-subnav__item--active/);
  assert.match(html, /aria-current="true"/);
  assert.equal(html.includes("Open settings navigation"), false);
});

test("Q7 every boolean configuration row exposes its real checkbox inside a label", () => {
  const config = {
    sections: [
      {
        name: "ui",
        keys: [
          {
            key: "ui.banner",
            value: true,
            default: true,
            type: "switch",
            description: "Draw the wordmark",
            source: "file",
            editable: true,
            restart_needed: false,
          },
          {
            key: "ui.stats",
            value: false,
            default: true,
            type: "switch",
            description: "Print the stats line",
            source: "file",
            editable: true,
            restart_needed: false,
          },
        ],
      },
    ],
  } as unknown as ConfigResponse;
  const html = render({ config });
  // The wrapper is a real <label for=...>, not a span with an invisible probe.
  assert.equal(html.includes('<span class="sx-switch"'), false);
  for (const [keyName, id] of [
    ["ui.banner", "sx-key-ui-banner"],
    ["ui.stats", "sx-key-ui-stats"],
  ]) {
    const label = new RegExp(`<label class="sx-switch"[^>]*for="${id}"[^>]*>`);
    assert.match(html, label, `${keyName} has no label for its switch`);
    // The label wraps the visible track and the input it points at.
    const wrapped = new RegExp(`<label class="sx-switch"[^>]*for="${id}"[^>]*>[^]*?<input[^>]*id="${id}"[^>]*role="switch"[^>]*>[^]*?sx-switch__track[^]*?</label>`);
    assert.match(html, wrapped, `${keyName} switch is not wrapped by its label`);
  }
  // Every boolean row is labelled: one label-for per switch input with an aria-label.
  const switches = html.match(/<input[^>]*role="switch"[^>]*>/g) ?? [];
  assert.equal(switches.length, 2);
  for (const input of switches) {
    assert.match(input, /aria-label="ui\.(banner|stats) toggle"/);
  }
});

test("Q12 the header has no navigation menu toggle", () => {
  // Narrow windows show the nav as a top tab row; the inverted menu button that
  // could hide it is removed entirely.
  const html = render();
  assert.equal(html.includes("Open settings navigation"), false);
  assert.equal(html.includes("sx-menu-glyph"), false);
  assert.equal(/aria-expanded=/.test(html), false);
  assert.match(html, /aria-label="Settings sections"/);
  assert.match(html, /class="sx-nav"/);
});

test("Q11 a non-empty search shows cross-section results whatever nav item is active", () => {
  // The active nav item is Models, but a search must search every key.
  const html = render({ section: "models" as SettingsSection, initialSearch: "theme" });
  assert.match(html, /1<!-- --> key matches “theme”|1 key matches “theme”/);
  assert.match(html, /ui\.theme/);
  assert.match(html, /aria-label="UI matches"/);
  // The Models view is replaced by the results while searching.
  assert.equal(html.includes("Add a model"), false);
  // No nav item is current while searching.
  assert.equal(html.includes('aria-current="page"'), false);
  assert.equal(html.includes("sx-nav__item--active"), false);
  // The header names the search view.
  assert.match(html, /Search results/);
});

test("Q11 clearing the search restores the active section", () => {
  // Whitespace is an empty search: the section (and its active nav item) is back.
  const html = render({ section: "models" as SettingsSection, initialSearch: "   " });
  assert.match(html, /Add a model/);
  assert.match(html, /aria-current="page"/);
  assert.match(html, /sx-nav__item--active/);
});

test("Q11 no-match search keeps the page on the results view", () => {
  const html = render({ section: "about" as SettingsSection, initialSearch: "nothing-matches" });
  assert.match(html, /No keys match “nothing-matches”/);
  assert.equal(html.includes("as powerful as editing config.yaml"), false);
  assert.equal(html.includes('aria-current="page"'), false);
});
