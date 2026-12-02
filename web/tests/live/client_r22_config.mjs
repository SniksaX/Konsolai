// WEB-22 Track T: drives the REAL web/src/api.ts against the real server for
// the v0.8 settings surface (S5: config, models, secrets, profiles, about) and
// pins the security rules the page depends on:
//   - bootstrap carries the exported themes, the appearance and the approval
//     mode;
//   - GET /api/config lists keys with values but a secret key never carries one
//     (it reports set=true|false);
//   - POST /api/config writes one key through the real route and the next GET
//     reads it back;
//   - POST /api/config/secrets writes a value that is never returned again (the
//     list reports set=true and no value), and the page response never contains
//     the value;
//   - /api/config/models lists names/roles without key material and the
//     injected probe answers online with its fixed latency (no network);
//   - /api/config/profiles and /api/about answer their documented shapes.
// The widget client does not expose typed config methods yet, so those routes
// are driven with the same cookie+Origin fetch the page would send; the
// bootstrap leg goes through the real ApiClient.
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
  const exchange = await fetch(`${base}/?token=${token}`, { redirect: "manual" });
  const cookies = exchange.headers.getSetCookie();
  check(exchange.status === 302 && cookies.length === 1, `token exchange ${exchange.status}`);
  return cookies[0].split(";")[0];
}

async function main() {
  const cookie = await exchangeToken();
  const api = await buildEntry("src/api.ts", "api");
  const pageOrigin = new URL(base).origin;
  const realFetch = globalThis.fetch;
  globalThis.fetch = (input, init = {}) => {
    const url = typeof input === "string" ? new URL(input, base).toString() : input;
    const method = (init.method ?? "GET").toUpperCase();
    const headers = new Headers(init.headers ?? {});
    headers.set("Cookie", cookie);
    if (method !== "GET" && method !== "HEAD") {
      headers.set("Origin", pageOrigin);
    }
    return realFetch(url, { ...init, headers });
  };
  globalThis.window = { location: { origin: base }, setTimeout: (fn, ms) => setTimeout(fn, ms) };

  async function pageJSON(method, target, body) {
    deadline();
    const init = { method, headers: { Accept: "application/json" } };
    if (body !== undefined) {
      init.headers["Content-Type"] = "application/json";
      init.body = JSON.stringify(body);
    }
    const response = await fetch(base + target, init);
    const text = await response.text();
    let json = null;
    try {
      json = text.length > 0 ? JSON.parse(text) : null;
    } catch {
      throw new Error(`${method} ${target} did not answer JSON: ${text}`);
    }
    return { status: response.status, json, text };
  }

  const assertNoSecret = (label, text) => {
    check(!text.includes(secretValue), `${label} leaked the secret value`);
  };

  // Bootstrap through the REAL client: themes, appearance and approval mode.
  const client = new api.ApiClient();
  const bootstrap = await client.bootstrap();
  check(Array.isArray(bootstrap.themes) && bootstrap.themes.length === 6, "bootstrap themes");
  check(bootstrap.themes[0].name === "amber", "themes do not start with amber");
  check(
    ["auto", "dark", "light"].includes(bootstrap.appearance?.current),
    `bootstrap appearance ${JSON.stringify(bootstrap.appearance)}`,
  );
  check(typeof bootstrap.approval_mode === "string" && bootstrap.approval_mode.length > 0, "bootstrap approval mode");

  // GET /api/config: every key row, with secret rows carrying no value.
  const config = await pageJSON("GET", "/api/config");
  check(config.status === 200, `GET /api/config ${config.status} ${config.text}`);
  assertNoSecret("GET /api/config", config.text);
  const sections = Array.isArray(config.json.sections) ? config.json.sections : [];
  check(sections.length > 0, "GET /api/config has no sections");
  const keys = sections.flatMap((section) => (Array.isArray(section.keys) ? section.keys : []));
  const themeKey = keys.find((key) => key.key === "ui.theme");
  check(themeKey !== undefined, "ui.theme is missing from GET /api/config");
  check(themeKey.type === "select" && Array.isArray(themeKey.options) && themeKey.options.includes("jade"), "ui.theme shape");
  check(typeof themeKey.value === "string" && typeof themeKey.source === "string", "ui.theme value/source");
  const secretKeys = keys.filter((key) => key.type === "secret");
  check(secretKeys.length > 0, "no secret key rows");
  for (const key of secretKeys) {
    check(!Object.prototype.hasOwnProperty.call(key, "value"), `secret key ${key.key} carries a value`);
    check(typeof key.set === "boolean", `secret key ${key.key} has no set flag`);
  }

  // POST /api/config writes one value; the next GET reads it back. ui.appearance
  // is not set by the profile, so the write reports the file source.
  const written = await pageJSON("POST", "/api/config", { key: "ui.appearance", value: "dark" });
  check(written.status === 200, `POST /api/config ${written.status} ${written.text}`);
  check(written.json && written.json.key === "ui.appearance" && written.json.value === "dark", `write echo ${written.text}`);
  check(written.json.source === "file", `write source ${written.json.source}`);
  const afterWrite = await pageJSON("GET", "/api/config");
  const afterTheme = (afterWrite.json.sections ?? [])
    .flatMap((section) => (Array.isArray(section.keys) ? section.keys : []))
    .find((key) => key.key === "ui.appearance");
  check(afterTheme !== undefined && afterTheme.value === "dark" && afterTheme.source === "file", "the write did not stick");

  // Secrets are write-only: 204, then the listing reports set without a value.
  const before = await pageJSON("GET", "/api/config/secrets");
  check(before.status === 200, `GET /api/config/secrets ${before.status} ${before.text}`);
  assertNoSecret("GET /api/config/secrets before write", before.text);
  const secretWritten = await pageJSON("POST", "/api/config/secrets", { name: "default", value: secretValue });
  check(secretWritten.status === 204 && secretWritten.text.length === 0, `POST secret ${secretWritten.status} ${secretWritten.text}`);
  assertNoSecret("POST secret", secretWritten.text);
  const secrets = await pageJSON("GET", "/api/config/secrets");
  assertNoSecret("GET /api/config/secrets after write", secrets.text);
  const defaultSecret = (secrets.json.secrets ?? []).find((entry) => entry.name === "default");
  check(defaultSecret !== undefined && defaultSecret.set === true, "the written secret does not report set");
  const configAgain = await pageJSON("GET", "/api/config");
  assertNoSecret("GET /api/config after secret write", configAgain.text);

  // Models: names and roles, no key material; the injected probe is online.
  const models = await pageJSON("GET", "/api/config/models");
  check(models.status === 200, `GET models ${models.status} ${models.text}`);
  assertNoSecret("GET /api/config/models", models.text);
  check(Array.isArray(models.json.models) && models.json.models.some((model) => model.name === "default"), "default model missing");
  check(models.json.roles && models.json.roles.main === "default", "main role missing");
  const probe = await pageJSON("POST", "/api/config/models/default/probe");
  check(probe.status === 200, `probe ${probe.status} ${probe.text}`);
  check(probe.json.status === "online" && probe.json.latency_ms === 7, `injected probe answer ${probe.text}`);

  // Profiles and about.
  const profiles = await pageJSON("GET", "/api/config/profiles");
  check(profiles.status === 200 && profiles.json.current === "alpha", `profiles ${profiles.status} ${profiles.text}`);
  check(
    Array.isArray(profiles.json.profiles) && profiles.json.profiles.includes("default") && profiles.json.profiles.includes("beta"),
    "profiles list",
  );
  const profileWrite = await pageJSON("POST", "/api/config/profiles", { name: "beta" });
  check(
    profileWrite.status === 200 && profileWrite.json.current === "beta" && profileWrite.json.restart_needed === true,
    `profile write ${profileWrite.status} ${profileWrite.text}`,
  );
  const about = await pageJSON("GET", "/api/about");
  check(about.status === 200, `about ${about.status} ${about.text}`);
  for (const field of ["version", "config_path", "state_path", "secrets_path", "database_url_set"]) {
    check(Object.prototype.hasOwnProperty.call(about.json, field), `about is missing ${field}`);
  }
  assertNoSecret("GET /api/about", about.text);
  check(!about.text.includes("postgres://"), "about leaked a database URL");
  check(!about.text.includes("password"), "about leaked a password");

  mark(`bootstrap themes=${bootstrap.themes.length} appearance=${bootstrap.appearance.current}`);
  mark(`config keys=${keys.length} secret-rows=${secretKeys.length} written=${afterTheme.value}`);
  mark(`secret write-only set=${defaultSecret.set} value-echoed=false`);
  mark(`probe status=${probe.json.status} latency=${probe.json.latency_ms}`);
  mark(`settings ok config=yes secrets=yes models=yes profiles=yes about=yes`);
  console.log("CONFIG-R22-OK");
}

main().catch((error) => {
  console.error(error instanceof Error ? error.stack ?? error.message : error);
  process.exit(1);
});
