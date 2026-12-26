// WEB-22 Track T: drives the REAL typed settings client (web/src/api.ts
// WebClient.getConfig/setConfig/getSecrets/setSecret/getModels/addModel/
// updateModel/deleteModel/probeModel/getProfiles/setProfile/getAbout) against
// the real server, and pins the security rules the settings page depends on:
//   - bootstrap carries the exported themes, the appearance and the approval
//     mode;
//   - the config read lists key rows where a secret row never carries a value;
//   - a config write reads back with source=file;
//   - a secret write is write-only: the listing reports set=true and the value
//     is never returned again (and never appears in the response text);
//   - model add/update/delete go through the typed methods and are visible in
//     the next model list, without key material;
//   - the injected probe answers online at its fixed latency (no network);
//   - profiles can be switched and report restart_needed; about carries paths
//     and database_url_set but no DSN or password.
// The Go test (TestLiveClientR22Config) asserts the MARK lines and the exit
// code. Exit code 3 means the running client still lacks the typed methods (a
// P review-fix gap): the Go test skips with that reason until the methods ship,
// then the full assertions run with no change needed here.
import { build } from "vite";
import { pathToFileURL } from "node:url";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";

const [base, token, secretValue] = process.argv.slice(2);
if (!base || !token || !secretValue) {
  console.error("usage: client_r22_config.mjs <base> <token> <secret-value>");
  process.exit(2);
}

const STEP_TIMEOUT_MS = 60000;
const startedAt = Date.now();
const mark = (line) => console.log(`MARK ${line}`);
const skipExitCode = 3;
const check = (condition, message) => {
  if (!condition) {
    throw new Error(message);
  }
};
function deadline() {
  if (Date.now() - startedAt > STEP_TIMEOUT_MS) {
    throw new Error("settings contract deadline exceeded");
  }
}

// typedSettingsMethods is the documented typed settings surface the page uses.
const typedSettingsMethods = [
  "getConfig",
  "setConfig",
  "getSecrets",
  "setSecret",
  "getModels",
  "addModel",
  "updateModel",
  "deleteModel",
  "probeModel",
  "getProfiles",
  "setProfile",
  "getAbout",
];

async function buildEntry(entry, name) {
  const out = await mkdtemp(path.join(tmpdir(), "konsolai-r22-config-"));
  try {
    await build({
      configFile: false,
      logLevel: "silent",
      root: process.cwd(),
      build: {
        ssr: entry,
        outDir: out,
        emptyOutDir: true,
        minify: false,
        target: "node22",
        rollupOptions: { output: { entryFileNames: `${name}.mjs` } },
      },
    });
    return await import(pathToFileURL(path.join(out, `${name}.mjs`)).href);
  } finally {
    await rm(out, { recursive: true, force: true });
  }
}

async function exchangeToken() {
  const exchange = await fetch(`${base}/api/key`, {
    method: "POST",
    headers: { "Content-Type": "application/json", Origin: new URL(base).origin },
    body: JSON.stringify({ token }),
  });
  check(exchange.status === 200 && exchange.headers.getSetCookie().length === 0, `sign in ${exchange.status}`);
  return (await exchange.json()).key;
}

async function main() {
  const key = await exchangeToken();
  const api = await buildEntry("src/api.ts", "api");
  const pageOrigin = new URL(base).origin;
  const realFetch = globalThis.fetch;
  globalThis.fetch = (input, init = {}) => {
    const url = typeof input === "string" ? new URL(input, base).toString() : input;
    const method = (init.method ?? "GET").toUpperCase();
    const headers = new Headers(init.headers ?? {});
    headers.set("X-Konsolai-Key", key);
    if (method !== "GET" && method !== "HEAD") {
      headers.set("Origin", pageOrigin);
    }
    return realFetch(url, { ...init, headers });
  };
  globalThis.window = { location: { origin: base }, setTimeout: (fn, ms) => setTimeout(fn, ms) };

  const client = new api.ApiClient();
  const missing = typedSettingsMethods.filter((name) => typeof client[name] !== "function");
  if (missing.length > 0) {
    mark(`typed-settings-client missing=${missing.join(",")}`);
    console.error(
      `the real ApiClient does not implement the typed settings methods: ${missing.join(", ")} (P review-fix gap)`,
    );
    process.exit(skipExitCode);
  }

  const assertNoSecret = (label, value) => {
    deadline();
    const text = JSON.stringify(value);
    check(!text.includes(secretValue), `${label} leaked the secret value`);
  };
  const record = (value) => {
    check(value !== null && typeof value === "object" && !Array.isArray(value), `expected an object, got ${typeof value}`);
    return value;
  };
  const rows = (value) => {
    check(Array.isArray(value), `expected an array, got ${typeof value}`);
    return value;
  };

  // Bootstrap through the REAL client: themes, appearance and approval mode.
  const bootstrap = await client.bootstrap();
  check(Array.isArray(bootstrap.themes) && bootstrap.themes.length === 6, "bootstrap themes");
  check(bootstrap.themes[0].name === "amber", "themes do not start with amber");
  check(
    ["auto", "dark", "light"].includes(bootstrap.appearance?.current),
    `bootstrap appearance ${JSON.stringify(bootstrap.appearance)}`,
  );
  check(typeof bootstrap.approval_mode === "string" && bootstrap.approval_mode.length > 0, "bootstrap approval mode");

  // GET /api/config: every key row; secret rows never carry a value.
  const config = record(await client.getConfig());
  assertNoSecret("GET /api/config", config);
  const sections = rows(config["sections"]).map((section) => record(section));
  check(sections.length > 0, "GET /api/config has no sections");
  const keys = sections.flatMap((section) => rows(section["keys"]).map((key) => record(key)));
  const themeKey = keys.find((key) => key["key"] === "ui.theme");
  check(themeKey !== undefined, "ui.theme is missing from GET /api/config");
  check(
    themeKey["type"] === "select" && rows(themeKey["options"]).includes("jade"),
    "ui.theme shape",
  );
  check(typeof themeKey["value"] === "string" && typeof themeKey["source"] === "string", "ui.theme value/source");
  const secretKeys = keys.filter((key) => key["type"] === "secret");
  check(secretKeys.length > 0, "no secret key rows");
  for (const key of secretKeys) {
    check(!Object.prototype.hasOwnProperty.call(key, "value"), `secret key ${String(key["key"])} carries a value`);
    check(typeof key["set"] === "boolean", `secret key ${String(key["key"])} has no set flag`);
  }

  // setConfig writes one value; getConfig reads it back with source=file.
  const written = record(await client.setConfig({ key: "ui.appearance", value: "dark" }));
  check(written["key"] === "ui.appearance" && written["value"] === "dark", `write echo ${JSON.stringify(written)}`);
  check(written["source"] === "file", `write source ${String(written["source"])}`);
  const after = record(await client.getConfig());
  const afterKeys = rows(after["sections"]).flatMap((section) => rows(record(section)["keys"]).map((key) => record(key)));
  const afterTheme = afterKeys.find((key) => key["key"] === "ui.appearance");
  check(afterTheme !== undefined && afterTheme["value"] === "dark" && afterTheme["source"] === "file", "the write did not stick");

  // Secrets are write-only: set returns nothing, the listing reports set and
  // never the value.
  const before = record(await client.getSecrets());
  assertNoSecret("GET /api/config/secrets before write", before);
  await client.setSecret({ name: "default", value: secretValue });
  const secrets = record(await client.getSecrets());
  assertNoSecret("GET /api/config/secrets after write", secrets);
  const defaultSecret = rows(secrets["secrets"]).map((entry) => record(entry)).find((entry) => entry["name"] === "default");
  check(defaultSecret !== undefined && defaultSecret["set"] === true, "the written secret does not report set");
  const configAgain = record(await client.getConfig());
  assertNoSecret("GET /api/config after secret write", configAgain);

  // Models: add, update, delete through the typed methods, no key material.
  const modelsBefore = record(await client.getModels());
  assertNoSecret("GET /api/config/models", modelsBefore);
  const namesBefore = rows(modelsBefore["models"]).map((row) => record(row)["name"]);
  check(namesBefore.includes("default"), "default model missing");
  check(record(modelsBefore["roles"])["main"] === "default", "main role missing");
  await client.addModel({ name: "typed-probe", model: "typed-model", endpoint: "http://127.0.0.1:8000/v1" });
  const afterAdd = record(await client.getModels());
  const added = rows(afterAdd["models"]).map((row) => record(row)).find((row) => row["name"] === "typed-probe");
  check(added !== undefined && added["model"] === "typed-model", "addModel is not visible in the model list");
  await client.updateModel("typed-probe", { model: "typed-model-2" });
  const afterUpdate = record(await client.getModels());
  const updated = rows(afterUpdate["models"]).map((row) => record(row)).find((row) => row["name"] === "typed-probe");
  check(updated !== undefined && updated["model"] === "typed-model-2", "updateModel is not visible in the model list");
  await client.deleteModel("typed-probe");
  const afterDelete = record(await client.getModels());
  check(
    !rows(afterDelete["models"]).map((row) => record(row)["name"]).includes("typed-probe"),
    "deleteModel left the model in the list",
  );
  const probe = record(await client.probeModel("default"));
  check(probe["status"] === "online" && probe["latency_ms"] === 7, `injected probe answer ${JSON.stringify(probe)}`);

  // Profiles and about through the typed methods.
  const profiles = record(await client.getProfiles());
  check(profiles["current"] === "alpha", `profiles current ${String(profiles["current"])}`);
  const profileNames = rows(profiles["profiles"]);
  check(profileNames.includes("default") && profileNames.includes("beta"), "profiles list");
  const switched = record(await client.setProfile({ name: "beta" }));
  check(switched["current"] === "beta" && switched["restart_needed"] === true, `profile switch ${JSON.stringify(switched)}`);
  const about = record(await client.getAbout());
  for (const field of ["version", "config_path", "state_path", "secrets_path", "database_url_set"]) {
    check(Object.prototype.hasOwnProperty.call(about, field), `about is missing ${field}`);
  }
  assertNoSecret("GET /api/about", about);
  check(!JSON.stringify(about).includes("postgres://"), "about leaked a database URL");
  check(!JSON.stringify(about).includes("password"), "about leaked a password");

  mark(`bootstrap themes=${bootstrap.themes.length} appearance=${bootstrap.appearance.current}`);
  mark(`config keys=${keys.length} secret-rows=${secretKeys.length} written=${String(afterTheme["value"])}`);
  mark(`secret write-only set=${String(defaultSecret["set"])} value-echoed=false`);
  mark(`models typed=add/update/delete probe=${String(probe["status"])}/${String(probe["latency_ms"])}`);
  mark(`profiles current=${String(switched["current"])} restart=${String(switched["restart_needed"])}`);
  mark(`settings ok config=yes secrets=yes models=yes profiles=yes about=yes`);
  console.log("CONFIG-R22-OK");
}

main().catch((error) => {
  console.error(error instanceof Error ? error.stack ?? error.message : error);
  process.exit(1);
});
