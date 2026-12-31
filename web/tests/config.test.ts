// Tests for the R9/R11 config contract readers.

import test from "node:test";
import assert from "node:assert/strict";

import {
  configKeyValue,
  patchModelLocally,
  reloadModels,
  saveModelAndReload,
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

test("readConfigResponse leaves out the keys that only the terminal reads", () => {
  const key = (name: string) => ({ key: name, value: 1, type: "number" });
  const config = readConfigResponse({
    sections: [
      { name: "ui", keys: ["ui.theme", "ui.answer_panel", "ui.font_size", "ui.json_max_lines", "ui.answer_panel_x"].map(key) },
      { name: "agent", keys: [key("agent.flow"), key("agent.answer_panel")] },
    ],
  });
  assert.deepEqual(config?.sections.map((section) => [section.name, section.keys.map((entry) => entry.key)]), [
    ["ui", ["ui.theme", "ui.font_size", "ui.answer_panel_x"]],
    ["agent", ["agent.flow", "agent.answer_panel"]],
  ]);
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
  assert.deepEqual(readSecrets({ secrets: [], unused: ["old", "", 3] }), { secrets: [], unused: ["old"] });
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

test("readConfigModels tells a cached price of 0 from one that is not set", () => {
  const read = (part: Record<string, unknown>): unknown => readConfigModels({ models: [{ name: "a", ...part }] })?.models[0]?.price_cached;
  assert.equal(read({ price_cached: 0 }), 0);
  assert.equal(read({ price_cached: 0.003 }), 0.003);
  assert.equal(read({ price_cached: null }), undefined);
  assert.equal(read({}), undefined);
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

function fakeModelClient() {
  const state = {
    models: [
      { name: "A", model: "a-model", endpoint: "", remote: false, key_set: true, roles: ["main"] },
      { name: "B", model: "b-model", endpoint: "", remote: false, key_set: true, roles: [] },
    ],
    roles: { main: "A" as string, fast: null as string | null },
    updates: [] as { name: string; patch: Readonly<Record<string, unknown>> }[],
  };
  return {
    state,
    async updateModel(name: string, patch: Readonly<Record<string, unknown>>): Promise<unknown> {
      state.updates.push({ name, patch });
      const roles = Array.isArray(patch["roles"]) ? (patch["roles"] as readonly string[]) : [];
      state.models = state.models.map((model) => (model.name === name ? { ...model, roles: [...roles] } : { ...model, roles: [] }));
      const main = state.models.find((model) => model.roles.includes("main"))?.name ?? "";
      state.roles = { main, fast: null };
      return { models: state.models, roles: state.roles };
    },
    async getModels(): Promise<unknown> {
      return { models: state.models, roles: state.roles };
    },
  };
}

test("Q18 saving a model reloads the fresh model list and roles", async () => {
  const client = fakeModelClient();
  const before = readConfigModels(await client.getModels());
  assert.equal(before?.roles.main, "A");
  const fresh = await saveModelAndReload(client, {
    name: "B",
    model: "b-model",
    endpoint: "",
    remote: false,
    key_set: true,
    roles: ["main"],
  });
  assert.equal(fresh.roles.main, "B");
  assert.equal(fresh.models.find((model) => model.name === "B")?.roles.includes("main"), true);
  assert.equal(fresh.models.find((model) => model.name === "A")?.roles.includes("main"), false);
  assert.equal(client.state.updates.length, 1);
  assert.deepEqual(client.state.updates[0]?.patch["roles"], ["main"]);
});

test("saving a model sends its prices, and null for a cached price that is not set", async () => {
  const client = fakeModelClient();
  const model = { name: "B", model: "b-model", endpoint: "", remote: true, key_set: true, roles: [] };
  await saveModelAndReload(client, { ...model, price_in: 0.15, price_out: 0.6, price_cached: 0, day_limit: 2 });
  await saveModelAndReload(client, { ...model, price_in: 0.15, price_out: 0.6 });
  await saveModelAndReload(client, model);
  assert.deepEqual(client.state.updates.map(({ patch }) => [patch["price_in"], patch["price_cached"], patch["price_out"]]), [
    [0.15, 0, 0.6],
    [0.15, null, 0.6],
    [undefined, null, undefined],
  ]);
  assert.deepEqual(client.state.updates.map(({ patch }) => patch["day_limit"]), [2, undefined, undefined]);
});

test("vision of a model: yes, no, or not set", async () => {
  const read = (part: Record<string, unknown>): unknown => readConfigModels({ models: [{ name: "a", ...part }] })?.models[0]?.vision;
  assert.deepEqual([read({ vision: true }), read({ vision: false }), read({ vision: null }), read({})], [true, false, undefined, undefined]);
  const client = fakeModelClient();
  const model = { name: "B", model: "b-model", endpoint: "", remote: true, key_set: true, roles: [] };
  for (const vision of [true, false, undefined]) {
    await saveModelAndReload(client, { ...model, vision });
  }
  assert.deepEqual(client.state.updates.map(({ patch }) => patch["vision"]), [true, false, null]);
});

test("the context window is read and saved, and one that is not known is left alone", async () => {
  const row = readConfigModels({ models: [{ name: "a", context: 0, provider_context: 128000 }] })?.models[0];
  assert.deepEqual([row?.context, row?.provider_context], [0, 128000]);
  const client = fakeModelClient();
  const model = { name: "B", model: "b-model", endpoint: "", remote: true, key_set: true, roles: [] };
  for (const part of [{}, { context: 0 }, { context: 128000 }]) {
    await saveModelAndReload(client, { ...model, ...part });
  }
  assert.deepEqual(client.state.updates.map(({ patch }) => patch["context"]), [undefined, 0, 128000]);
});

test("Q18 deleting a model reloads instead of patching the stale local row", async () => {
  const client = fakeModelClient();
  const fresh = await reloadModels(client);
  assert.equal(fresh.models.length, 2);
  assert.equal(fresh.roles.main, "A");
  await assert.rejects(async () => {
    await saveModelAndReload({ getModels: undefined } as never, {
      name: "A",
      model: "a",
      endpoint: "",
      remote: false,
      key_set: false,
      roles: [],
    });
  });
});
