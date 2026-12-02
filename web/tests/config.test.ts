// Tests for the R9/R11 config contract readers.

import test from "node:test";
import assert from "node:assert/strict";

import {
  configKeyValue,
  patchModelLocally,
  probeStatusText,
  readAbout,
  readConfigKey,
  readConfigModels,
  readConfigResponse,
  readProfiles,
  readSecrets,
  updateConfigValue,
} from "../src/config.ts";

test("readConfigResponse normalizes sections and type metadata", () => {
  const config = readConfigResponse({
    sections: [
      {
        name: "ui",
        keys: [
          {
            key: "ui.theme",
            value: "amber",
            default: "amber",
            type: "select",
            description: "Page theme",
            source: "file",
            editable: true,
            restart_needed: false,
            options: ["amber", "glacier"],
          },
          { key: "ui.font_size", value: 14, default: 13, type: "number", limits: { min: 10, max: 20 } },
          { key: "db.dsn", type: "secret", set: true, editable: false, source: "environment", note: "set by KONSOLAI_DSN" },
          { key: "" },
          null,
        ],
      },
    ],
  });
  assert.equal(config?.sections.length, 1);
  assert.equal(config?.sections[0]?.keys.length, 3);
  const theme = config?.sections[0]?.keys[0];
  assert.equal(theme?.value, "amber");
  assert.deepEqual(theme?.options, ["amber", "glacier"]);
  assert.equal(config?.sections[0]?.keys[1]?.limits?.max, 20);
  const secret = config?.sections[0]?.keys[2];
  assert.equal(secret?.value, undefined, "secret values are never present");
  assert.equal(secret?.set, true);
  assert.equal(secret?.editable, false);
  assert.equal(readConfigResponse(null), null);
  assert.equal(readConfigKey({ key: "" }), null);
});

test("configKeyValue and updateConfigValue maintain the local view", () => {
  const config = readConfigResponse({ sections: [{ name: "ui", keys: [{ key: "ui.theme", value: "amber", type: "select" }] }] });
  assert.equal(configKeyValue(config, "ui.theme"), "amber");
  assert.equal(configKeyValue(config, "nope"), undefined);
  const updated = updateConfigValue(config, "ui.theme", "glacier");
  assert.equal(configKeyValue(updated, "ui.theme"), "glacier");
  assert.equal(config?.sections[0]?.keys[0]?.value, "amber", "the old view is immutable");
  assert.equal(updateConfigValue(null, "ui.theme", "x"), null);
});

test("readSecrets and readProfiles normalize their contracts", () => {
  assert.deepEqual(readSecrets({ secrets: [{ name: "openai", set: true }, { name: "bad" }, null] }), {
    secrets: [
      { name: "openai", set: true },
      { name: "bad", set: false },
    ],
  });
  assert.equal(readSecrets(null), null);
  assert.deepEqual(readProfiles({ current: "default", profiles: ["default", "work"] }), {
    current: "default",
    profiles: ["default", "work"],
  });
  assert.equal(readProfiles(null), null);
});

test("readConfigModels parses models and roles without endpoint keys", () => {
  const models = readConfigModels({
    models: [
      { name: "main", model: "qwen", endpoint: "https://api", remote: true, key_set: true, roles: ["main"], context: 8192 },
      { name: "fast", model: "mini", endpoint: "", remote: false, key_set: false, roles: ["fast"] },
    ],
    roles: { main: "main", fast: null },
  });
  assert.equal(models?.models.length, 2);
  assert.equal(models?.models[0]?.remote, true);
  assert.equal(models?.models[0]?.key_set, true);
  assert.deepEqual(models?.roles, { main: "main", fast: null });
  assert.equal(models?.models[1]?.endpoint, "");
  assert.equal(readConfigModels(null), null);
});

test("readAbout and probeStatusText normalize their contracts", () => {
  assert.deepEqual(
    readAbout({ version: "0.8.0", config_path: "/c", state_path: "/s", secrets_path: "/k", database_url_set: false, password: "nope" }),
    { version: "0.8.0", config_path: "/c", state_path: "/s", secrets_path: "/k", database_url_set: false },
  );
  assert.equal(readAbout({ config_path: "/c" }), null);
  assert.equal(probeStatusText({ status: "online", latency_ms: 12 }), "online · 12 ms");
  assert.equal(probeStatusText({ status: "offline", latency_ms: null }), "offline");
  assert.equal(probeStatusText({}), "unknown");
});

test("patchModelLocally updates one model's roles", () => {
  const models = readConfigModels({ models: [{ name: "main", model: "qwen", roles: ["main"] }], roles: { main: "main", fast: null } });
  const patched = patchModelLocally(models, "main", { roles: ["main", "fast"] });
  assert.deepEqual(patched?.models[0]?.roles, ["main", "fast"]);
  assert.deepEqual(models?.models[0]?.roles, ["main"]);
  assert.equal(patchModelLocally(null, "x", {}), null);
});
