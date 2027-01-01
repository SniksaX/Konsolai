// R9/R11 config contract readers and local-update helpers (tolerant readers:
// every field is optional on the wire except key/value defaults).

import type {
  AboutResponse,
  ConfigKey,
  ConfigModelsResponse,
  ConfigResponse,
  ConfigRole,
  ConfigSection,
  ConfigValue,
  ProfileInfo,
  SecretsResponse,
  ConfigModel,
} from "./types.ts";
import { isRecord, readArray, readBool, readNumber, readText, readTrimmed } from "./read.ts";

function readValue(value: unknown): ConfigValue | undefined {
  if (value === null || value === undefined) {
    return undefined;
  }
  if (typeof value === "string" || typeof value === "number" || typeof value === "boolean") {
    return value;
  }
  if (Array.isArray(value)) {
    return value.filter((entry): entry is string => typeof entry === "string");
  }
  return undefined;
}

function readLimits(value: unknown): { readonly min?: number; readonly max?: number } | undefined {
  if (!isRecord(value)) {
    return undefined;
  }
  const min = typeof value["min"] === "number" ? (readNumber(value["min"]) ?? undefined) : undefined;
  const max = typeof value["max"] === "number" ? (readNumber(value["max"]) ?? undefined) : undefined;
  if (min === undefined && max === undefined) {
    return undefined;
  }
  return { ...(min !== undefined ? { min } : {}), ...(max !== undefined ? { max } : {}) };
}

/** readConfigKey normalizes one key row; `value` stays absent for secrets. */
export function readConfigKey(value: unknown): ConfigKey | null {
  const record = isRecord(value) ? value : null;
  if (record === null) {
    return null;
  }
  const key = readTrimmed(record["key"]);
  if (key.length === 0) {
    return null;
  }
  const type = readTrimmed(record["type"]);
  const options: string[] = [];
  for (const raw of readArray(record["options"])) {
    if (typeof raw === "string" && raw.length > 0) {
      options.push(raw);
    }
  }
  const limits = readLimits(record["limits"]);
  const normalized: ConfigKey = {
    key,
    type: type.length > 0 ? type : "text",
    description: readText(record["description"]),
    source: readTrimmed(record["source"]) || "default",
    editable: readBool(record["editable"]) !== false,
    restart_needed: readBool(record["restart_needed"]) === true,
    ...(record["value"] !== undefined ? { value: readValue(record["value"]) } : {}),
    ...(record["default"] !== undefined ? { default: readValue(record["default"]) } : {}),
    ...(options.length > 0 ? { options } : {}),
    ...(limits !== undefined ? { limits } : {}),
    ...(typeof record["note"] === "string" ? { note: record["note"] } : {}),
    ...(record["set"] !== undefined ? { set: readBool(record["set"]) === true } : {}),
  };
  return normalized;
}

/** Keys that change only the terminal. They stay valid, but this page does not offer them. */
const TERMINAL_KEYS: ReadonlySet<string> = new Set(["ui.answer_panel", "ui.json_max_lines"]);

/** readConfigResponse normalizes GET /api/config. */
export function readConfigResponse(value: unknown): ConfigResponse | null {
  const record = isRecord(value) ? value : null;
  const source = record !== null ? record["sections"] : value;
  if (!Array.isArray(source)) {
    return null;
  }
  const sections: ConfigSection[] = [];
  for (const raw of source) {
    const sectionRecord = isRecord(raw) ? raw : null;
    if (sectionRecord === null) {
      continue;
    }
    const name = readTrimmed(sectionRecord["name"]);
    if (name.length === 0) {
      continue;
    }
    const keys: ConfigKey[] = [];
    for (const rawKey of readArray(sectionRecord["keys"])) {
      const configKey = readConfigKey(rawKey);
      if (configKey !== null && !TERMINAL_KEYS.has(configKey.key)) {
        keys.push(configKey);
      }
    }
    sections.push({ name, keys });
  }
  return { sections };
}

/** configKeyValue finds one effective value (undefined for secrets/absent). */
export function configKeyValue(config: ConfigResponse | null, key: string): unknown {
  if (config === null) {
    return undefined;
  }
  for (const section of config.sections) {
    for (const configKey of section.keys) {
      if (configKey.key === key) {
        return configKey.value;
      }
    }
  }
  return undefined;
}

/** updateConfigValue applies a saved write to the local config view. */
export function updateConfigValue(
  config: ConfigResponse | null,
  key: string,
  value: ConfigValue | undefined,
): ConfigResponse | null {
  if (config === null) {
    return null;
  }
  return {
    sections: config.sections.map((section) => ({
      name: section.name,
      keys: section.keys.map((configKey) =>
        configKey.key === key
          ? { ...configKey, value: value ?? configKey.value, source: "file" }
          : configKey,
      ),
    })),
  };
}

export function readSecretStatus(value: unknown): { readonly name: string; readonly set: boolean } | null {
  const record = isRecord(value) ? value : null;
  if (record === null) {
    return null;
  }
  const name = readTrimmed(record["name"]);
  if (name.length === 0) {
    return null;
  }
  return { name, set: readBool(record["set"]) === true };
}

/** readSecrets normalizes GET /api/config/secrets. */
export function readSecrets(value: unknown): SecretsResponse | null {
  const record = isRecord(value) ? value : null;
  const source = record !== null ? record["secrets"] : value;
  if (!Array.isArray(source)) {
    return null;
  }
  const secrets: { readonly name: string; readonly set: boolean }[] = [];
  for (const raw of source) {
    const secret = readSecretStatus(raw);
    if (secret !== null) {
      secrets.push(secret);
    }
  }
  const unused = record?.["unused"];
  return Array.isArray(unused) ? { secrets, unused: unused.filter((name): name is string => typeof name === "string" && name.length > 0) } : { secrets };
}

/** readProfiles normalizes GET /api/config/profiles. */
export function readProfiles(value: unknown): ProfileInfo | null {
  const record = isRecord(value) ? value : null;
  if (record === null) {
    return null;
  }
  const profiles: string[] = [];
  for (const raw of readArray(record["profiles"])) {
    if (typeof raw === "string" && raw.length > 0) {
      profiles.push(raw);
    }
  }
  const current = readTrimmed(record["current"]);
  if (current.length === 0 && profiles.length === 0) {
    return null;
  }
  return { current: current.length > 0 ? current : (profiles[0] ?? "default"), profiles };
}

function readRoleList(value: unknown): readonly ConfigRole[] {
  const roles: ConfigRole[] = [];
  for (const raw of readArray(value)) {
    if (raw === "main" || raw === "fast") {
      roles.push(raw);
    }
  }
  return roles;
}

/** readConfigModel normalizes one model row (never exposes endpoints keys). */
export function readConfigModel(value: unknown): ConfigModel | null {
  const record = isRecord(value) ? value : null;
  if (record === null) {
    return null;
  }
  const name = readTrimmed(record["name"]);
  if (name.length === 0) {
    return null;
  }
  return {
    name,
    model: readTrimmed(record["model"]),
    endpoint: readTrimmed(record["endpoint"]),
    remote: readBool(record["remote"]) === true,
    key_set: readBool(record["key_set"]) === true,
    roles: readRoleList(record["roles"]),
    price_in: typeof record["price_in"] === "number" ? (readNumber(record["price_in"]) ?? undefined) : undefined,
    price_out: typeof record["price_out"] === "number" ? (readNumber(record["price_out"]) ?? undefined) : undefined,
    price_cached: typeof record["price_cached"] === "number" ? (readNumber(record["price_cached"]) ?? undefined) : undefined,
    day_limit: typeof record["day_limit"] === "number" ? (readNumber(record["day_limit"]) ?? undefined) : undefined,
    vision: readBool(record["vision"]) ?? undefined,
    context: typeof record["context"] === "number" ? (readNumber(record["context"]) ?? undefined) : undefined,
    provider_context: typeof record["provider_context"] === "number" ? (readNumber(record["provider_context"]) ?? undefined) : undefined,
  };
}

/** readConfigModels normalizes GET /api/config/models. */
export function readConfigModels(value: unknown): ConfigModelsResponse | null {
  const record = isRecord(value) ? value : null;
  if (record === null) {
    return null;
  }
  const models: ConfigModel[] = [];
  for (const raw of readArray(record["models"])) {
    const model = readConfigModel(raw);
    if (model !== null) {
      models.push(model);
    }
  }
  const rolesRecord = isRecord(record["roles"]) ? (record["roles"] as Record<string, unknown>) : {};
  const main = readTrimmed(rolesRecord["main"]);
  const fast = rolesRecord["fast"];
  return {
    models,
    roles: {
      main: main.length > 0 ? main : "",
      fast: typeof fast === "string" && fast.length > 0 ? fast : null,
    },
  };
}

/** readAbout normalizes GET /api/about. */
export function readAbout(value: unknown): AboutResponse | null {
  const record = isRecord(value) ? value : null;
  if (record === null) {
    return null;
  }
  const version = readTrimmed(record["version"]);
  if (version.length === 0) {
    return null;
  }
  return {
    version,
    config_path: readText(record["config_path"]),
    state_path: readText(record["state_path"]),
    secrets_path: readText(record["secrets_path"]),
    database_url_set: readBool(record["database_url_set"]) === true,
  };
}

/** probeStatusText normalizes POST /api/config/models/{name}/probe. */
export function probeStatusText(value: unknown): string {
  const record = isRecord(value) ? value : null;
  if (record === null) {
    return "unknown";
  }
  const status = readTrimmed(record["status"]);
  const latency = typeof record["latency_ms"] === "number" ? readNumber(record["latency_ms"]) : null;
  const label = status.length > 0 ? status : "unknown";
  return latency !== null && latency >= 0 ? `${label} · ${latency} ms` : label;
}

/**
 * reportedContext reads from a probe what the server says about the context
 * window: its size, 0 when it does not say it, null when it was not asked.
 */
export function reportedContext(value: unknown): number | null {
  const size = isRecord(value) && typeof value["context"] === "number" ? readNumber(value["context"]) : null;
  return size !== null && size >= 0 ? size : null;
}

/** patchModelLocally applies roles/key changes to the local model list. */
export function patchModelLocally(
  models: ConfigModelsResponse | null,
  name: string,
  patch: Readonly<Partial<ConfigModel>>,
): ConfigModelsResponse | null {
  if (models === null) {
    return null;
  }
  return {
    roles: models.roles,
    models: models.models.map((model) => (model.name === name ? { ...model, ...patch } : model)),
  };
}

// ---- WEB-28 Q18: model writes reload the fresh list/roles -----------------

/** The subset of the web client the model admin helpers need. */
export interface ModelAdminClient {
  readonly updateModel?: (name: string, patch: Readonly<Record<string, unknown>>) => Promise<unknown>;
  readonly getModels?: () => Promise<unknown>;
}

/** reloadModels reads the authoritative model list/roles from the server. */
export async function reloadModels(client: ModelAdminClient): Promise<ConfigModelsResponse> {
  const loader = client.getModels;
  if (loader === undefined) {
    throw new Error("This server does not expose the model list.");
  }
  const models = readConfigModels(await loader.call(client));
  if (models === null) {
    throw new Error("The model list could not be read.");
  }
  return models;
}

/**
 * saveModelAndReload writes one model and then returns the FRESH model list, so
 * the Main role and the previously-main model's roles update together instead
 * of only patching the edited local row.
 */
export async function saveModelAndReload(
  client: ModelAdminClient,
  model: ConfigModel,
): Promise<ConfigModelsResponse> {
  const updater = client.updateModel;
  if (updater === undefined) {
    throw new Error("This server does not expose model edits.");
  }
  await updater.call(client, model.name, {
    roles: model.roles,
    model: model.model,
    endpoint: model.endpoint,
    ...(model.price_in !== undefined ? { price_in: model.price_in } : {}),
    ...(model.price_out !== undefined ? { price_out: model.price_out } : {}),
    // null takes the price away; 0 is a price.
    price_cached: model.price_cached ?? null,
    ...(model.day_limit !== undefined ? { day_limit: model.day_limit } : {}),
    // null: the server decides by the model again.
    vision: model.vision ?? null,
    ...(model.context !== undefined ? { context: model.context } : {}),
  });
  return reloadModels(client);
}
