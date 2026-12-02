import * as React from "react";
import type {
  AboutResponse,
  Bootstrap,
  ConfigKey,
  ConfigModelsResponse,
  ConfigResponse,
  ProfileInfo,
  SecretsResponse,
  ThemeInfo,
} from "../types";
import { themeOptionLabel } from "../theme";
import { cx } from "../format";
import { IconCloud, IconRefresh, IconTrash } from "../icons";

export type SettingsSection = "config" | "models" | "secrets" | "profiles" | "about";

export interface SettingsPageProps {
  readonly bootstrap: Bootstrap;
  readonly themes: readonly ThemeInfo[];
  readonly appearanceOptions: readonly string[];
  readonly themeName: string;
  readonly appearance: string;
  readonly config: ConfigResponse | null;
  readonly configLoading: boolean;
  readonly configError: string | null;
  readonly savingKey: string | null;
  readonly models: ConfigModelsResponse | null;
  readonly modelBusy: string | null;
  readonly modelProbe: Readonly<Record<string, string>>;
  readonly secrets: SecretsResponse | null;
  readonly profiles: ProfileInfo | null;
  readonly about: AboutResponse | null;
  readonly section: SettingsSection;
  readonly onSection: (section: SettingsSection) => void;
  readonly onClose: () => void;
  readonly onSaveConfig: (key: string, value: unknown) => void;
  readonly onApplyTheme: (name: string) => void;
  /** WEB-24 F11: question ding on/off (page storage, no config key). */
  readonly dingEnabled?: boolean;
  readonly onToggleDing?: (enabled: boolean) => void;
  readonly onApplyAppearance: (mode: string) => void;
  readonly onSaveSecret: (name: string, value: string) => void;
  readonly onSwitchProfile: (name: string) => void;
  readonly onProbeModel: (name: string) => void;
  readonly onDeleteModel: (name: string) => void;
  readonly onSaveModel: (model: ConfigModelsResponse["models"][number]) => void;
  readonly onAddModel: (input: { readonly name: string; readonly model: string; readonly endpoint: string }) => void;
}

const SECTIONS: readonly { readonly id: SettingsSection; readonly label: string }[] = [
  { id: "config", label: "Configuration" },
  { id: "models", label: "Models" },
  { id: "secrets", label: "API keys" },
  { id: "profiles", label: "Profiles" },
  { id: "about", label: "About" },
];

function inputValue(key: ConfigKey): string {
  const value = key.value;
  if (typeof value === "string") {
    return value;
  }
  if (typeof value === "number" || typeof value === "boolean") {
    return String(value);
  }
  if (Array.isArray(value)) {
    return value.filter((entry) => typeof entry === "string").join(", ");
  }
  return "";
}

function sectionName(name: string): string {
  const trimmed = typeof name === "string" ? name.trim() : "";
  return trimmed.length === 0 ? "Other" : trimmed.charAt(0).toUpperCase() + trimmed.slice(1);
}

function ConfigRow({
  configKey,
  saving,
  onSave,
}: {
  readonly configKey: ConfigKey;
  readonly saving: boolean;
  readonly onSave: (key: string, value: unknown) => void;
}): React.ReactElement {
  const key = typeof configKey.key === "string" ? configKey.key : "";
  const type = typeof configKey.type === "string" ? configKey.type : "text";
  const editable = configKey.editable !== false;
  const [draft, setDraft] = React.useState<string>(() => inputValue(configKey));
  React.useEffect(() => {
    setDraft(inputValue(configKey));
  }, [configKey.value, configKey.key]);
  const commit = (): void => {
    if (type === "switch") {
      onSave(key, draft === "true");
      return;
    }
    if (type === "number") {
      const parsed = Number(draft);
      if (Number.isFinite(parsed)) {
        onSave(key, parsed);
      }
      return;
    }
    if (type === "list") {
      onSave(
        key,
        draft
          .split(/[,\n]/)
          .map((entry) => entry.trim())
          .filter((entry) => entry.length > 0),
      );
      return;
    }
    onSave(key, draft);
  };
  const source = typeof configKey.source === "string" ? configKey.source : "";
  const readOnly = !editable || saving;
  return (
    <li className="settings-key">
      <div className="settings-key__head">
        <code className="settings-key__name">{key}</code>
        <span className="badge badge--muted">{type}</span>
        {source === "environment" || source === "flag" ? <span className="badge badge--warn">set by {source}</span> : null}
        {source === "default" ? <span className="muted settings-key__source">default</span> : null}
        {configKey.restart_needed === true ? <span className="tag tag--warn">restart needed</span> : null}
        {configKey.source === undefined && configKey.note !== undefined ? <span className="muted">{configKey.note}</span> : null}
      </div>
      <p className="muted settings-key__desc">{typeof configKey.description === "string" ? configKey.description : ""}</p>
      {type === "switch" ? (
        <label className="settings-check">
          <input
            type="checkbox"
            checked={draft === "true"}
            disabled={readOnly}
            onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
              setDraft(event.target.checked ? "true" : "false");
              onSave(key, event.target.checked);
            }}
          />
          <span>{draft === "true" ? "on" : "off"}</span>
        </label>
      ) : type === "secret" ? (
        <span className="muted">
          {configKey.set === true ? "set" : "not set"} · write through the API keys page
        </span>
      ) : type === "select" ? (
        <select value={draft} disabled={readOnly} onChange={(event: React.ChangeEvent<HTMLSelectElement>) => setDraft(event.target.value)}>
          {(configKey.options ?? []).map((option) => (
            <option key={option} value={option}>
              {option}
            </option>
          ))}
          {draft.length > 0 && (configKey.options ?? []).includes(draft) === false ? <option value={draft}>{draft}</option> : null}
        </select>
      ) : type === "number" ? (
        <input
          type="number"
          value={draft}
          min={configKey.limits?.min}
          max={configKey.limits?.max}
          disabled={readOnly}
          onChange={(event: React.ChangeEvent<HTMLInputElement>) => setDraft(event.target.value)}
        />
      ) : (
        <input type="text" value={draft} disabled={readOnly} onChange={(event: React.ChangeEvent<HTMLInputElement>) => setDraft(event.target.value)} />
      )}
      <div className="settings-key__actions">
        <span className="muted settings-key__default">default: {String(configKey.default ?? "—")}</span>
        {readOnly ? <span className="muted">{editable ? "saving…" : "read-only"}</span> : null}
        <button type="button" className="button button--ghost button--small" onClick={commit} disabled={readOnly}>
          {saving ? "Saving…" : "Save"}
        </button>
      </div>
    </li>
  );
}

function ModelsSection({ props }: { readonly props: SettingsPageProps }): React.ReactElement {
  const models = props.models?.models ?? [];
  const roles = props.models?.roles ?? { main: "", fast: null };
  const [newName, setNewName] = React.useState("");
  const [newModel, setNewModel] = React.useState("");
  const [newEndpoint, setNewEndpoint] = React.useState("");
  const [drafts, setDrafts] = React.useState<Readonly<Record<string, { readonly model: string; readonly endpoint: string }>>>({});
  return (
    <div className="settings-models">
      <p className="muted">
        Roles: main <code>{roles.main.length > 0 ? roles.main : "not set"}</code> · fast <code>{roles.fast ?? "not set"}</code>
      </p>
      {models.length === 0 ? <p className="muted">No models configured.</p> : null}
      <ul className="model-list-editor">
        {models.map((model) => {
          const name = typeof model.name === "string" ? model.name : "";
          return (
            <li key={name} className="model-row">
              <div className="model-row__head">
                <strong>{name}</strong>
                <span className="muted">{model.model}</span>
                {model.remote === true ? (
                  <span className="tag tag--remote">
                    <IconCloud size={12} /> remote
                  </span>
                ) : null}
                <span className={cx("badge", model.key_set ? "badge--ok" : "badge--warn")}>{model.key_set ? "key set" : "no key"}</span>
                <span className="badge badge--muted">roles: {(model.roles ?? []).join(", ") || "none"}</span>
                {props.modelProbe[name] !== undefined ? <span className="badge badge--muted">{props.modelProbe[name]}</span> : null}
              </div>
              <div className="model-row__fields">
                <label className="field">
                  <span>Model id</span>
                  <input
                    type="text"
                    value={drafts[name]?.model ?? model.model}
                    onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
                      const value = event.target.value;
                      setDrafts((previous) => ({
                        ...previous,
                        [name]: { model: value, endpoint: previous[name]?.endpoint ?? model.endpoint },
                      }));
                    }}
                  />
                </label>
                <label className="field">
                  <span>Endpoint</span>
                  <input
                    type="text"
                    value={drafts[name]?.endpoint ?? model.endpoint}
                    onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
                      const value = event.target.value;
                      setDrafts((previous) => ({
                        ...previous,
                        [name]: { model: previous[name]?.model ?? model.model, endpoint: value },
                      }));
                    }}
                  />
                </label>
              </div>
              <div className="model-row__actions">
                <button
                  type="button"
                  className="button button--ghost button--small"
                  disabled={props.modelBusy === name}
                  onClick={() => {
                    props.onProbeModel(name);
                  }}
                >
                  Test connection
                </button>
                <button
                  type="button"
                  className="button button--ghost button--small"
                  disabled={props.modelBusy === name}
                  onClick={() => {
                    props.onSaveModel({
                      ...model,
                      model: drafts[name]?.model ?? model.model,
                      endpoint: drafts[name]?.endpoint ?? model.endpoint,
                    });
                  }}
                >
                  Save
                </button>
                <button
                  type="button"
                  className="button button--ghost button--small"
                  disabled={props.modelBusy === name}
                  onClick={() => {
                    props.onDeleteModel(name);
                  }}
                  aria-label={`Delete model ${name}`}
                >
                  <IconTrash /> Delete
                </button>
              </div>
            </li>
          );
        })}
      </ul>
      <form
        className="settings-add-model"
        onSubmit={(event: React.FormEvent<HTMLFormElement>) => {
          event.preventDefault();
          props.onAddModel({ name: newName.trim(), model: newModel.trim(), endpoint: newEndpoint.trim() });
        }}
      >
        <h4>Add a model</h4>
        <label className="field">
          <span>Name</span>
          <input type="text" value={newName} onChange={(event: React.ChangeEvent<HTMLInputElement>) => setNewName(event.target.value)} />
        </label>
        <label className="field">
          <span>Model id</span>
          <input type="text" value={newModel} onChange={(event: React.ChangeEvent<HTMLInputElement>) => setNewModel(event.target.value)} />
        </label>
        <label className="field">
          <span>Endpoint</span>
          <input type="text" value={newEndpoint} onChange={(event: React.ChangeEvent<HTMLInputElement>) => setNewEndpoint(event.target.value)} />
        </label>
        <button type="submit" className="button button--primary button--small" disabled={newName.length === 0 || newModel.length === 0}>
          Add model
        </button>
      </form>
    </div>
  );
}

/**
 * SettingsPage is the R9 settings surface (gear in the sidebar): every config
 * key grouped by section with type-aware controls, models, write-only secrets,
 * profiles, About, and the R11 theme/appearance controls. Secrets are never
 * rendered: only set/not-set.
 */
export function SettingsPage(props: SettingsPageProps): React.ReactElement {
  const [secretName, setSecretName] = React.useState("");
  const [secretValue, setSecretValue] = React.useState("");
  const bootstrap = props.bootstrap;
  const version = props.about?.version ?? (typeof bootstrap?.app === "string" ? bootstrap.app : "");
  return (
    <div className="settings" aria-label="Settings">
      <aside className="settings__nav" aria-label="Settings sections">
        <button type="button" className="icon-button settings__close" onClick={props.onClose} aria-label="Close settings">
          ×
        </button>
        {SECTIONS.map((item) => (
          <button
            key={item.id}
            type="button"
            className={cx("settings__nav-item", props.section === item.id && "settings__nav-item--active")}
            aria-current={props.section === item.id ? "page" : undefined}
            onClick={() => {
              props.onSection(item.id);
            }}
          >
            {item.label}
          </button>
        ))}
      </aside>
      <section className="settings__body">
        <header className="settings__header">
          <h2>{SECTIONS.find((item) => item.id === props.section)?.label ?? "Settings"}</h2>
          <span className="muted">Konsolai {version.length > 0 ? version : "dev"}</span>
        </header>

        {props.section === "config" ? (
          <>
            <section className="settings-block" aria-label="Appearance">
              <h3>Appearance</h3>
              <label className="field">
                <span>Theme</span>
                <select
                  value={props.themeName}
                  onChange={(event: React.ChangeEvent<HTMLSelectElement>) => {
                    props.onApplyTheme(event.target.value);
                  }}
                >
                  {props.themes.map((theme) => (
                    <option key={theme.name} value={theme.name}>
                      {themeOptionLabel(theme)}
                    </option>
                  ))}
                </select>
              </label>
              <label className="field">
                <span>Appearance</span>
                <select
                  value={props.appearance}
                  onChange={(event: React.ChangeEvent<HTMLSelectElement>) => {
                    props.onApplyAppearance(event.target.value);
                  }}
                >
                  {props.appearanceOptions.map((option) => (
                    <option key={option} value={option}>
                      {option}
                    </option>
                  ))}
                </select>
              </label>
            </section>
            <section className="settings-block" aria-label="Notifications">
              <h3>Notifications</h3>
              <label className="settings-check">
                <input
                  type="checkbox"
                  checked={props.dingEnabled !== false}
                  onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
                    props.onToggleDing?.(event.target.checked);
                  }}
                />
                <span>Play a short sound when a question needs you</span>
              </label>
              <p className="muted">This preference is stored in this browser only; there is no config key.</p>
            </section>
            {props.configLoading ? <p className="muted">Loading configuration…</p> : null}
            {props.configError !== null ? (
              <p className="error-line" role="alert">
                {props.configError}
              </p>
            ) : null}
            {props.config?.sections.map((section) => (
              <section key={section.name} className="settings-block" aria-label={sectionName(section.name)}>
                <h3>{sectionName(section.name)}</h3>
                <ul className="settings-keys">
                  {section.keys.map((configKey) => (
                    <ConfigRow
                      key={configKey.key}
                      configKey={configKey}
                      saving={props.savingKey === configKey.key}
                      onSave={props.onSaveConfig}
                    />
                  ))}
                </ul>
              </section>
            ))}
          </>
        ) : null}

        {props.section === "models" ? <ModelsSection props={props} /> : null}

        {props.section === "secrets" ? (
          <section className="settings-block" aria-label="API keys">
            <h3>API keys</h3>
            <p className="muted">Values are write-only: the server never returns them.</p>
            {(props.secrets?.secrets ?? []).map((secret) => (
              <div key={secret.name} className="settings-secret">
                <strong>{secret.name}</strong>
                <span className={cx("badge", secret.set ? "badge--ok" : "badge--warn")}>{secret.set ? "set" : "not set"}</span>
              </div>
            ))}
            <form
              className="settings-secret-form"
              onSubmit={(event: React.FormEvent<HTMLFormElement>) => {
                event.preventDefault();
                if (secretName.trim().length > 0) {
                  props.onSaveSecret(secretName.trim(), secretValue);
                  setSecretValue("");
                }
              }}
            >
              <label className="field">
                <span>Provider</span>
                <input type="text" value={secretName} onChange={(event: React.ChangeEvent<HTMLInputElement>) => setSecretName(event.target.value)} />
              </label>
              <label className="field">
                <span>API key</span>
                <input
                  type="password"
                  value={secretValue}
                  autoComplete="new-password"
                  onChange={(event: React.ChangeEvent<HTMLInputElement>) => setSecretValue(event.target.value)}
                />
              </label>
              <button type="submit" className="button button--primary button--small">
                Save key
              </button>
            </form>
          </section>
        ) : null}

        {props.section === "profiles" ? (
          <section className="settings-block" aria-label="Profiles">
            <h3>Profiles</h3>
            <p className="muted">
              current profile: <code>{props.profiles?.current ?? "default"}</code>; switching needs a restart.
            </p>
            <ul className="settings-profiles">
              {(props.profiles?.profiles ?? []).map((profile) => (
                <li key={profile}>
                  <button
                    type="button"
                    className={cx("button button--ghost button--small", props.profiles?.current === profile && "button--primary")}
                    onClick={() => {
                      props.onSwitchProfile(profile);
                    }}
                  >
                    {profile}
                  </button>
                </li>
              ))}
            </ul>
          </section>
        ) : null}

        {props.section === "about" ? (
          <section className="settings-block" aria-label="About">
            <h3>About</h3>
            <dl className="settings-about">
              <div>
                <dt>Version</dt>
                <dd>{version.length > 0 ? version : "dev"}</dd>
              </div>
              <div>
                <dt>Config</dt>
                <dd>
                  <code>{props.about?.config_path ?? "not available"}</code>
                </dd>
              </div>
              <div>
                <dt>State</dt>
                <dd>
                  <code>{props.about?.state_path ?? "not available"}</code>
                </dd>
              </div>
              <div>
                <dt>Secrets</dt>
                <dd>
                  <code>{props.about?.secrets_path ?? "not available"}</code>
                </dd>
              </div>
              <div>
                <dt>Database</dt>
                <dd>{props.about?.database_url_set === true ? "configured" : "not configured"}</dd>
              </div>
            </dl>
            <button type="button" className="button button--ghost button--small" onClick={props.onClose}>
              <IconRefresh /> Back to the session
            </button>
          </section>
        ) : null}
      </section>
    </div>
  );
}
