// P4 settings redesign: one full-page presentation-only surface over the
// existing R9/R11 contracts. No new routes or config keys: every read/write
// still goes through the props the page already receives from App.tsx, and the
// write-only secret values are never rendered. Buttons are the shared ones of
// app.css; every other class starts with "sx-" and has its rule in
// ../styles/settings.css. This file only sets palette colours from server data
// as inline CSSOM properties on the appearance swatches.

import { Bell, Boxes, Info, KeyRound, Palette, Plug, SlidersHorizontal } from "lucide-react";
import * as React from "react";
import "../styles/settings.css";
import type {
  AboutResponse,
  Bootstrap,
  ConfigKey,
  ConfigModelsResponse,
  ConfigResponse,
  ConfigSection,
  ProfileInfo,
  SecretsResponse,
  ThemeInfo,
} from "../types";
import { themeOptionLabel } from "../theme";
import { cx } from "../format";
import { describeApiError } from "../api";
import type { WebClient } from "../api";
import { isRecord } from "../read";
import { keep, maySecret, onKept, readKept } from "../kept";
import { ADD_MODEL_DRAFT, CONFIG_DRAFTS, LOOK_DRAFT, NOTICE_DRAFT, SERVER_DRAFTS, configDraftsToKeep, modelDraftName, readConfigDrafts, readModelDraft, unsavedKeys, unsavedSections } from "../settingsDrafts";
import { readServers } from "../teams";
import type { McpServer } from "../teams";
import { IconCheck, IconChevron, IconClose, IconCloud, IconCopy, IconSearch, IconTrash } from "../icons";
import {
  ABOUT_WARNING,
  aboutDatabaseLabel,
  aboutPathDisplay,
  aboutPaths,
  activeConfigSection,
  addListItem,
  addModelProblem,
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
  modelFieldDraft,
  modelFromDraft,
  modelRolesSummary,
  modelsFromResponse,
  normalizeDrafts,
  numberDraftProblem,
  dayLimitProblem,
  priceProblem,
  probeChip,
  readErrorMessage,
  contextNote,
  contextProblem,
  readModelProbe,
  readOnlyReason,
  removeListItem,
  restartBadge,
  roleSelection,
  searchConfigSections,
  EXA_KEY,
  keyNote,
  settingsEscAction,
  sourceBadge,
  themeSwatchStyle,
  type FieldDraft,
  type SettingsSection,
} from "../settings";

export type { SettingsSection } from "../settings";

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
  /** The context window that the server of a model reported to its last test, 0 when it does not say it. */
  readonly modelContext?: Readonly<Record<string, number>>;
  readonly secrets: SecretsResponse | null;
  readonly profiles: ProfileInfo | null;
  readonly about: AboutResponse | null;
  /** The hosts with "Always for this host"; null hides them. */
  readonly remoteHosts?: readonly string[] | null;
  readonly onTakeBackHost?: (host: string) => void;
  /** The MCP servers and who can write what they show; absent when the server cannot say it. */
  readonly serversClient?: ServersClient | undefined;
  readonly section: SettingsSection;
  readonly onSection: (section: SettingsSection) => void;
  readonly onClose: () => void;
  readonly onSaveConfig: (key: string, value: unknown) => void;
  /** Saves the theme and the appearance, those of them that changed. */
  readonly onSaveLook: (look: Partial<Look>) => void;
  /** Shows a look that is not saved; null goes back to the saved one. */
  readonly onTryLook?: (look: Look | null) => void;
  /** WEB-24 F11: question ding on/off (page storage, no config key). */
  readonly dingEnabled?: boolean;
  /** Notifications of the system. onNotices gives the reason when the browser refuses, or "". */
  readonly noticesOn?: boolean;
  readonly onNotices?: (on: boolean) => Promise<string>;
  readonly onToggleDing?: (enabled: boolean) => void;
  readonly onSaveSecret: (name: string, value: string) => void;
  readonly onDeleteSecret?: (name: string) => void;
  readonly onSwitchProfile: (name: string) => void;
  readonly onProbeModel: (name: string) => void;
  readonly onDeleteModel: (name: string, withKey: boolean) => void;
  readonly onSaveModel: (model: ConfigModelsResponse["models"][number]) => void;
  readonly onAddModel: (input: { readonly name: string; readonly model: string; readonly endpoint: string }, apiKey: string) => void;
  /** Opens the dialog that asks before it deletes; absent when the server cannot. */
  readonly onClearHistory?: () => void;

  // Optional presentation/testing seams (App.tsx does not need to pass them;
  // defaults keep the production behaviour). They let the SSR tests render
  // states that need interaction in a browser: a dirty draft map, a saved chip,
  // an inline row error, a revealed key field or an open delete confirmation.
  readonly initialSearch?: string;
  readonly initialConfigSection?: string;
  readonly drafts?: Readonly<Record<string, unknown>>;
  readonly savedKeys?: readonly string[];
  readonly rowErrors?: Readonly<Record<string, string>>;
  readonly initialDeleteModel?: string | null;
  readonly initialRevealSecret?: string | null;
}

/** Look is how the page looks. */
export interface Look {
  readonly theme: string;
  readonly appearance: string;
}

export type ServersClient = Pick<WebClient, "mcpServers" | "changeServer">;

const SECTIONS: readonly { readonly id: SettingsSection; readonly label: string; readonly Icon: typeof Info }[] = [
  { id: "config", label: "Configuration", Icon: SlidersHorizontal },
  { id: "models", label: "Models and keys", Icon: KeyRound },
  { id: "servers", label: "MCP servers", Icon: Plug },
  { id: "profiles", label: "Profiles", Icon: Boxes },
  { id: "appearance", label: "Appearance", Icon: Palette },
  { id: "notifications", label: "Notifications", Icon: Bell },
  { id: "about", label: "About", Icon: Info },
];

const VIEW_LABELS: Readonly<Record<SettingsSection, string>> = {
  config: "Configuration",
  models: "Models and keys",
  servers: "MCP servers",
  profiles: "Profiles",
  appearance: "Appearance",
  notifications: "Notifications",
  about: "About",
};

/** domId turns a config key into a stable, safe element id fragment. */
function domId(key: string): string {
  return key.replace(/[^a-zA-Z0-9_-]+/g, "-");
}

function classForDraft(dirty: boolean, readOnly: boolean, saved: boolean): string {
  return cx("sx-key-row", dirty && "sx-key-row--dirty", readOnly && "sx-key-row--readonly", saved && "sx-key-row--saved");
}

function StatusChip({ children, tone }: { readonly children: React.ReactNode; readonly tone: string }): React.ReactElement {
  return <span className={cx("sx-chip", `sx-chip--${tone}`)}>{children}</span>;
}

/** UnsavedMark says that a change waits here for Save. */
function UnsavedMark({ of }: { readonly of: string }): React.ReactElement {
  return <span className="sx-unsaved" role="img" aria-label={`${of}: changed, not saved`} title="Changed, not saved" />;
}

function SourceBadges({ configKey }: { readonly configKey: ConfigKey }): React.ReactElement {
  const badge = sourceBadge(configKey);
  const readOnly = isReadOnly(configKey);
  const reason = readOnly ? readOnlyReason(configKey) : "";
  return (
    <span className="sx-badges">
      <StatusChip tone={badge.tone}>
        {badge.label === "environment" ? "env" : badge.label === "flag" ? "flag" : badge.label}
      </StatusChip>
      {badge.label === "environment" || badge.label === "flag" ? (
        <span className="sx-note sx-note--muted">set by {badge.label === "environment" ? "the environment" : "a flag"}</span>
      ) : null}
      {restartBadge(configKey) ? <StatusChip tone="warn">restart needed</StatusChip> : null}
      {readOnly ? (
        <StatusChip tone="warn">
          read-only
          {reason.length > 0 ? <span className="sx-note sx-note--muted"> · {reason}</span> : null}
        </StatusChip>
      ) : null}
      {configKey.note !== undefined && configKey.note.length > 0 && !badge.readOnly ? (
        <span className="sx-note sx-note--muted">{configKey.note}</span>
      ) : null}
    </span>
  );
}

function DefaultLine({ configKey }: { readonly configKey: ConfigKey }): React.ReactElement {
  const display = defaultDisplay(configKey.default);
  return (
    <p className="sx-default" title={display}>
      <span className="sx-note sx-note--muted">Default:</span> <span className="sx-default__value">{display}</span>
    </p>
  );
}

function ListEditor({
  configKey,
  draft,
  disabled,
  onChange,
}: {
  readonly configKey: ConfigKey;
  readonly draft: readonly string[];
  readonly disabled: boolean;
  readonly onChange: (next: readonly string[]) => void;
}): React.ReactElement {
  const [entry, setEntry] = React.useState("");
  const listId = `sx-list-${domId(configKey.key)}`;
  const add = (): void => {
    const next = addListItem(draft, entry);
    if (next !== draft) {
      onChange(next);
      setEntry("");
    }
  };
  return (
    <div className="sx-list" aria-labelledby={`${listId}-label`}>
      <span id={`${listId}-label`} className="sr-only">
        {configKey.key} list
      </span>
      {draft.length === 0 ? (
        <p className="sx-note sx-note--muted">No entries.</p>
      ) : (
        <ul className="sx-list__chips" aria-label={`${configKey.key} entries`}>
          {draft.map((item, index) => (
            <li key={`${item}-${index}`} className="sx-chip sx-chip--item">
              <span className="sx-chip__text">{item}</span>
              <button
                type="button"
                className="sx-chip__remove"
                aria-label={`Remove ${item}`}
                disabled={disabled}
                onClick={() => {
                  onChange(removeListItem(draft, index));
                }}
              >
                <IconClose size={12} />
              </button>
            </li>
          ))}
        </ul>
      )}
      <div className="sx-list__add">
        <input
          type="text"
          id={listId}
          className="sx-input"
          value={entry}
          placeholder="Add an entry"
          aria-label={`Add an entry to ${configKey.key}`}
          disabled={disabled}
          onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
            setEntry(event.target.value);
          }}
          onKeyDown={(event: React.KeyboardEvent<HTMLInputElement>) => {
            if (event.key === "Enter") {
              event.preventDefault();
              add();
            }
          }}
        />
        <button type="button" className="button button--ghost" disabled={disabled || entry.trim().length === 0} onClick={add}>
          Add
        </button>
      </div>
    </div>
  );
}

function KeyControl({
  configKey,
  draft,
  readOnly,
  saving,
  onDraft,
  onSave,
}: {
  readonly configKey: ConfigKey;
  readonly draft: FieldDraft;
  readonly readOnly: boolean;
  readonly saving: boolean;
  readonly onDraft: (next: FieldDraft) => void;
  readonly onSave: (value: unknown) => void;
}): React.ReactElement {
  const id = `sx-key-${domId(configKey.key)}`;
  const disabled = readOnly || saving;
  switch (configKey.type) {
    case "switch":
      // Q7: the wrapper is a real <label for=...>: clicking the track or the
      // on/off text toggles the checkbox, and Space works while it is focused.
      return (
        <label className="sx-switch" htmlFor={id}>
          <input
            type="checkbox"
            id={id}
            role="switch"
            className="sx-switch__input"
            checked={draft === true}
            disabled={disabled}
            aria-label={`${configKey.key} toggle`}
            onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
              onDraft(event.target.checked);
            }}
          />
          <span className="sx-switch__track" aria-hidden="true" />
          <span className="sx-switch__label">{draft === true ? "on" : "off"}</span>
        </label>
      );
    case "select":
      return (
        <select
          id={id}
          className="sx-select"
          value={typeof draft === "string" ? draft : ""}
          disabled={disabled}
          aria-label={`${configKey.key} choice`}
          onChange={(event: React.ChangeEvent<HTMLSelectElement>) => {
            onDraft(event.target.value);
          }}
        >
          {(configKey.options ?? []).map((option) => (
            <option key={option} value={option}>
              {option}
            </option>
          ))}
          {typeof draft === "string" && draft.length > 0 && (configKey.options ?? []).includes(draft) === false ? (
            <option value={draft}>{draft}</option>
          ) : null}
        </select>
      );
    case "number":
      return (
        <input
          id={id}
          type="number"
          className="sx-input sx-input--number"
          value={typeof draft === "string" ? draft : ""}
          min={configKey.limits?.min}
          max={configKey.limits?.max}
          step="any"
          disabled={disabled}
          aria-label={`${configKey.key} value`}
          onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
            onDraft(event.target.value);
          }}
          onKeyDown={(event: React.KeyboardEvent<HTMLInputElement>) => {
            if (event.key === "Enter") {
              event.preventDefault();
              onSave(fieldPayload(configKey, draft));
            }
          }}
        />
      );
    case "list":
      return (
        <ListEditor
          configKey={configKey}
          draft={Array.isArray(draft) ? draft : []}
          disabled={disabled}
          onChange={(next) => {
            onDraft(next);
          }}
        />
      );
    case "secret":
      return (
        <p className="sx-note sx-note--muted">
          {configKey.set === true ? "set" : "not set"} · write this value under Models and keys
        </p>
      );
    default:
      return (
        <input
          id={id}
          type="text"
          className="sx-input"
          value={typeof draft === "string" ? draft : ""}
          disabled={disabled}
          aria-label={`${configKey.key} value`}
          onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
            onDraft(event.target.value);
          }}
          onKeyDown={(event: React.KeyboardEvent<HTMLInputElement>) => {
            if (event.key === "Enter") {
              event.preventDefault();
              onSave(fieldPayload(configKey, draft));
            }
          }}
        />
      );
  }
}

function ConfigRow({
  configKey,
  draft,
  saving,
  saved,
  error,
  onDraft,
  onSave,
  onReset,
}: {
  readonly configKey: ConfigKey;
  readonly draft: FieldDraft;
  readonly saving: boolean;
  readonly saved: boolean;
  readonly error: string | null;
  readonly onDraft: (next: FieldDraft) => void;
  readonly onSave: (value: unknown) => void;
  readonly onReset: () => void;
}): React.ReactElement {
  const readOnly = isReadOnly(configKey);
  const note = keyNote(configKey.key);
  const dirty = !readOnly && isFieldDirty(configKey, draft);
  const problem = configKey.type === "number" ? numberDraftProblem(configKey, draft) : null;
  const picks = configKey.type === "switch" || configKey.type === "select";
  const id = `sx-key-${domId(configKey.key)}`;
  return (
    <li className={classForDraft(dirty, readOnly, saved)} data-key={configKey.key}>
      <div className="sx-key-row__main">
        <code className="sx-key-name" title={configKey.key}>
          {configKey.key}
        </code>
        <p className="sx-key-desc">{configKey.description}</p>
        {note.length > 0 ? <p className="sx-key-desc">{note}</p> : null}
        <SourceBadges configKey={configKey} />
      </div>
      <div className="sx-key-row__control">
        <label className="sr-only" htmlFor={id}>
          {configKey.key}
        </label>
        <KeyControl configKey={configKey} draft={draft} readOnly={readOnly} saving={saving} onDraft={onDraft} onSave={onSave} />
        <DefaultLine configKey={configKey} />
        {problem !== null ? null : error !== null ? (
          <p className="sx-row-error" role="alert">
            {error}
          </p>
        ) : null}
        {saved && !dirty ? (
          <p className="sx-row-status sx-row-status--ok" role="status">
            <IconCheck size={12} /> Saved{restartBadge(configKey) ? " · restart needed" : ""}
          </p>
        ) : null}
        {saving ? (
          <p className="sx-row-status" role="status">
            Saving…
          </p>
        ) : null}
        {problem !== null ? <p className="sx-row-error">{problem}</p> : null}
        {dirty && !saving ? (
          <p className="sx-row-status sx-row-status--unsaved">
            <UnsavedMark of={configKey.key} /> Changed, not saved
          </p>
        ) : null}
        {dirty ? (
          <div className="sx-row-actions">
            <button
              type="button"
              className="button button--primary button--small"
              disabled={saving || problem !== null}
              onClick={() => {
                onSave(fieldPayload(configKey, draft));
              }}
            >
              Save
            </button>
            <button
              type="button"
              className="button button--ghost button--small"
              disabled={saving}
              onClick={() => {
                onDraft(fieldDraftFromKey({ ...configKey, value: configKey.value }));
              }}
            >
              Revert
            </button>
            <button type="button" className="button button--ghost button--small" disabled={saving} onClick={onReset}>
              Reset to default
            </button>
          </div>
        ) : null}
        {picks && !dirty && !readOnly && isFieldDirty(configKey, draftFromDefault(configKey)) === true && !saved ? (
          <button type="button" className="button button--ghost button--small" disabled={saving} onClick={onReset}>
            Reset to default
          </button>
        ) : null}
      </div>
    </li>
  );
}

function ConfigRows({
  section,
  drafts,
  savedKeys,
  rowErrors,
  savingKey,
  lastAttemptKey,
  configError,
  onDraft,
  onSave,
  onReset,
}: {
  readonly section: ConfigSection;
  readonly drafts: Readonly<Record<string, FieldDraft>>;
  readonly savedKeys: readonly string[];
  readonly rowErrors: Readonly<Record<string, string>>;
  readonly savingKey: string | null;
  readonly lastAttemptKey: string | null;
  readonly configError: string | null;
  readonly onDraft: (key: string, value: FieldDraft) => void;
  readonly onSave: (key: string, value: unknown) => void;
  readonly onReset: (configKey: ConfigKey) => void;
}): React.ReactElement {
  return (
    <ul className="sx-key-rows" aria-label={`${configSectionLabel(section.name)} configuration keys`}>
      {section.keys.map((configKey) => {
        const draft = drafts[configKey.key] ?? fieldDraftFromKey(configKey);
        const rowError =
          rowErrors[configKey.key] ??
          (lastAttemptKey === configKey.key && configError !== null ? readErrorMessage(configError) : null);
        return (
          <ConfigRow
            key={configKey.key}
            configKey={configKey}
            draft={draft}
            saving={savingKey === configKey.key}
            saved={savedKeys.includes(configKey.key)}
            error={rowError}
            onDraft={(next) => {
              onDraft(configKey.key, next);
            }}
            onSave={(value) => {
              onSave(configKey.key, value);
            }}
            onReset={() => {
              onReset(configKey);
            }}
          />
        );
      })}
    </ul>
  );
}

const PRICES = [
  { field: "price_in", label: "Input price" },
  { field: "price_cached", label: "Cached input price" },
  { field: "price_out", label: "Output price" },
] as const;

const VISION = [
  { value: undefined, label: "Not set" },
  { value: true, label: "Yes" },
  { value: false, label: "No" },
] as const;

function ModelCard({
  model,
  busy,
  probe,
  reported,
  error,
  deleting,
  keySet,
  keyOpen,
  onKey,
  onSaveKey,
  onProbe,
  onDelete,
  onDeleteCancel,
  onSave,
  onDeleteConfirmed,
}: {
  readonly model: ConfigModelsResponse["models"][number];
  readonly busy: boolean;
  readonly probe: string | undefined;
  readonly reported: number | undefined;
  readonly error: string | null;
  readonly deleting: boolean;
  readonly keySet: boolean;
  /** The field for its key is open. */
  readonly keyOpen: boolean;
  readonly onKey: (open: boolean) => void;
  readonly onSaveKey: SettingsPageProps["onSaveSecret"];
  readonly onProbe: () => void;
  readonly onDelete: () => void;
  readonly onDeleteCancel: () => void;
  readonly onDeleteConfirmed: (withKey: boolean) => void;
  readonly onSave: (model: ConfigModelsResponse["models"][number]) => void;
}): React.ReactElement {
  const name = configuredModelName(model.name);
  const saved = roleSelection(model.roles);
  const [kept] = React.useState(() => readModelDraft(model, saved));
  const [draft, setDraft] = React.useState(kept.fields);
  const [withKey, setWithKey] = React.useState(false);
  const [role, setRole] = React.useState<typeof saved>(kept.role === "main" || kept.role === "fast" ? kept.role : saved);
  const chip = probeChip(probe);
  const next = { ...modelFromDraft(model, draft), ...(role === saved || role === "" ? {} : { roles: [role] }) };
  const problem = PRICES.map(({ field }) => priceProblem(draft[field])).find((text) => text !== null) ?? null;
  const badLimit = model.remote ? dayLimitProblem(draft) : null;
  const badContext = next.context === model.context && draft.context === String(model.context) ? null : contextProblem(draft.context);
  const windowNote = contextNote(model, reported ?? null);
  const changed =
    problem === null &&
    badLimit === null &&
    badContext === null &&
    (role !== saved || (["model", "endpoint", "price_in", "price_cached", "price_out", "day_limit", "vision", "context"] as const).some((field) => next[field] !== model[field]));
  const unsaved = changed || problem !== null || badLimit !== null || badContext !== null;
  React.useEffect(() => {
    keep(modelDraftName(model.name), unsaved && !maySecret("", draft) ? { fields: draft, role } : null);
  }, [model.name, unsaved, draft, role]);
  return (
    <li className="sx-model-card" data-model={name} data-unsaved={unsaved}>
      <div className="sx-model-card__head">
        <h3 className="sx-model-name" title={name}>
          {name}
        </h3>
        <span className="sx-note sx-note--muted">{model.model.length > 0 ? model.model : "no model id"}</span>
        {model.remote ? (
          <StatusChip tone="muted">
            <IconCloud size={12} /> remote
          </StatusChip>
        ) : null}
        {unsaved ? <UnsavedMark of={name} /> : null}
        {keySet || model.remote ? <StatusChip tone={keySet ? "ok" : "warn"}>{keySet ? "key set" : "no key"}</StatusChip> : null}
        <StatusChip tone="muted">{modelRolesSummary(model)}</StatusChip>
        {chip !== null ? (
          <StatusChip tone={chip.tone}>
            <span className="sx-probe">
              {chip.status}
              {chip.latency !== null ? <span className="sx-note sx-note--muted"> · {chip.latency}</span> : null}
            </span>
          </StatusChip>
        ) : null}
      </div>
      <div className="sx-model-card__role" role="group" aria-label={`Role of ${name}`}>
        <span className="sx-note sx-note--muted">Role</span>
        {(["main", "fast"] as const).map((choice) => (
          <button
            key={choice}
            type="button"
            className={cx("sx-segment", role === choice && "sx-segment--active")}
            aria-pressed={role === choice}
            disabled={busy}
            onClick={() => {
              setRole(choice);
            }}
          >
            {choice === "main" ? "Main" : "Fast"}
          </button>
        ))}
      </div>
      {error !== null ? (
        <p className="sx-row-error" role="alert">
          {error}
        </p>
      ) : null}
      <div className="sx-model-card__actions">
        <button type="button" className="button button--ghost" disabled={busy} onClick={onProbe}>
          Test connection
        </button>
        {keyOpen ? null : <KeyButton name={name} set={keySet} onClick={() => onKey(true)} />}
        {deleting ? (
          <>
            <span className="sx-note sx-note--muted" role="alert">
              Delete {name}?
            </span>
            {keySet ? (
              <label className="sx-note">
                <input type="checkbox" checked={withKey} onChange={(event: React.ChangeEvent<HTMLInputElement>) => setWithKey(event.target.checked)} />
                {" "}Delete its key too
              </label>
            ) : null}
            <button type="button" className="button button--danger" disabled={busy} onClick={() => onDeleteConfirmed(keySet && withKey)}>
              Confirm delete
            </button>
            <button type="button" className="button button--ghost" onClick={onDeleteCancel}>
              Cancel
            </button>
          </>
        ) : (
          <button type="button" className="button button--ghost" aria-label={`Delete model ${name}`} disabled={busy} onClick={() => {
              setWithKey(false);
              onDelete();
            }}>
            <IconTrash size={14} /> Delete
          </button>
        )}
      </div>
      {keyOpen ? <SecretForm name={name} onCancel={() => onKey(false)} onSave={onSaveKey} /> : null}
      <details>
        <summary className="sx-model-more__summary">Address, prices and limits</summary>
        <div className="sx-model-more__body">
          <div className="sx-model-card__grid">
            <label className="sx-field">
              <span>Model id</span>
              <input
                type="text"
                className="sx-input"
                value={draft.model}
                aria-label={`Model id of ${name}`}
                onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
                  const value = event.target.value;
                  setDraft((previous) => ({ ...previous, model: value }));
                }}
              />
            </label>
            <label className="sx-field">
              <span>Endpoint</span>
              <input
                type="text"
                className="sx-input"
                value={draft.endpoint}
                aria-label={`Endpoint of ${name}`}
                onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
                  const value = event.target.value;
                  setDraft((previous) => ({ ...previous, endpoint: value }));
                }}
              />
            </label>
            <label className="sx-field">
              <span>Context window</span>
              <input
                type="text"
                inputMode="numeric"
                className="sx-input"
                value={draft.context}
                placeholder="tokens, not set"
                aria-label={`Context window of ${name}`}
                aria-invalid={badContext !== null}
                aria-describedby={badContext !== null ? `sx-bad-${domId(name)}-context` : undefined}
                onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
                  const value = event.target.value;
                  setDraft((previous) => ({ ...previous, context: value }));
                }}
              />
            </label>
            {badContext !== null ? (
              <p className="sx-row-error" id={`sx-bad-${domId(name)}-context`}>{badContext}</p>
            ) : draft.context.trim().length === 0 ? (
              <p className={cx("sx-note", windowNote.guess ? "sx-note--warn" : "sx-note--muted")}>{windowNote.text}</p>
            ) : null}
          </div>
          {model.remote ? (
            <div className="sx-model-card__prices" role="group" aria-label={`Prices of ${name}`}>
              {PRICES.map(({ field, label }) => (
                <label key={field} className="sx-field">
                  <span>{label}</span>
                  <input
                    type="text"
                    inputMode="decimal"
                    className="sx-input"
                    value={draft[field]}
                    placeholder="not set"
                    aria-label={`${label} of ${name}`}
                    aria-invalid={priceProblem(draft[field]) !== null}
                    aria-describedby={priceProblem(draft[field]) !== null ? `sx-bad-${domId(name)}-${field}` : undefined}
                    onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
                      const value = event.target.value;
                      setDraft((previous) => ({ ...previous, [field]: value }));
                    }}
                  />
                  {priceProblem(draft[field]) !== null ? (
                    <span className="sx-row-error" id={`sx-bad-${domId(name)}-${field}`}>
                      {priceProblem(draft[field])}
                    </span>
                  ) : null}
                </label>
              ))}
              {problem !== null ? null : (
                <p className="sx-note sx-note--muted">USD per million tokens. While the cached price is empty, cached tokens cost the input price.</p>
              )}
              <label className="sx-field">
                <span>Daily limit</span>
                <input
                  type="text"
                  inputMode="decimal"
                  className="sx-input"
                  value={draft.day_limit}
                  placeholder="USD, no limit"
                  aria-label={`Daily limit of ${name}`}
                  aria-invalid={badLimit !== null}
                  aria-describedby={badLimit !== null ? `sx-bad-${domId(name)}-limit` : undefined}
                  onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
                    const value = event.target.value;
                    setDraft((previous) => ({ ...previous, day_limit: value }));
                  }}
                />
              </label>
              {badLimit !== null ? (
                <p className="sx-row-error" id={`sx-bad-${domId(name)}-limit`}>{badLimit}</p>
              ) : draft.day_limit.trim().length > 0 ? (
                <p className="sx-note sx-note--muted">
                  USD in a day. Konsolai stops before a call that could pass it, and keeps the work. It counts what the Consumption page shows for this model id at this address.
                </p>
              ) : null}
            </div>
          ) : null}
          <div className="sx-model-card__role" role="group" aria-label={`Reads pictures of ${name}`}>
            <span className="sx-note sx-note--muted">Reads pictures</span>
            {VISION.map(({ value, label }) => (
              <button
                key={label}
                type="button"
                className={cx("sx-segment", draft.vision === value && "sx-segment--active")}
                aria-pressed={draft.vision === value}
                onClick={() => {
                  setDraft((previous) => ({ ...previous, vision: value }));
                }}
              >
                {label}
              </button>
            ))}
            {draft.vision === undefined ? <span className="sx-note sx-note--muted">Not set: only deepseek-flash reads them.</span> : null}
          </div>
        </div>
      </details>
      {unsaved ? (
        <div className="sx-row-actions">
          <button
            type="button"
            className="button button--primary"
            disabled={busy || !changed}
            onClick={() => {
              onSave(next);
            }}
          >
            Save
          </button>
          <button
            type="button"
            className="button button--ghost"
            disabled={busy}
            onClick={() => {
              setDraft(modelFieldDraft(model));
              setRole(saved);
            }}
          >
            Discard
          </button>
        </div>
      ) : null}
    </li>
  );
}

function ModelsView({
  props,
  lastModelAttempt,
}: {
  readonly props: SettingsPageProps;
  readonly lastModelAttempt: string | null;
}): React.ReactElement {
  const models = modelsFromResponse(props.models);
  const roles = props.models?.roles ?? { main: "", fast: null };
  const probe = readModelProbe(props.modelProbe);
  const [deleting, setDeleting] = React.useState<string | null>(props.initialDeleteModel ?? null);
  const [kept] = React.useState(() => {
    const value = readKept(ADD_MODEL_DRAFT);
    return isRecord(value) ? normalizeDrafts(value) : {};
  });
  const [name, setName] = React.useState(typeof kept["name"] === "string" ? kept["name"] : "");
  const [model, setModel] = React.useState(typeof kept["model"] === "string" ? kept["model"] : "");
  const [endpoint, setEndpoint] = React.useState(typeof kept["endpoint"] === "string" ? kept["endpoint"] : "");
  React.useEffect(() => {
    // The key of the model is never kept.
    keep(ADD_MODEL_DRAFT, (name.length > 0 || model.length > 0 || endpoint.length > 0) && !maySecret("", endpoint) ? { name, model, endpoint } : null);
  }, [name, model, endpoint]);
  const [apiKey, setApiKey] = React.useState("");
  const [keyOpen, setKeyOpen] = React.useState<string | null>(props.initialRevealSecret ?? null);
  const addProblem = addModelProblem({ name, model, endpoint });
  const secrets = props.secrets?.secrets ?? [];
  const unused = props.secrets?.unused ?? [];
  // What was typed stays until the model is there, so a refused one can be corrected.
  const added = React.useRef<string | null>(null);
  const there = added.current !== null && models.some((entry) => entry.name === added.current);
  React.useEffect(() => {
    if (there) {
      added.current = null;
      setName("");
      setModel("");
      setEndpoint("");
      setApiKey("");
    }
  }, [there]);
  return (
    <div className="sx-view sx-view--models">
      <p className="sx-note sx-note--muted">
        Main role: <code>{roles.main.length > 0 ? roles.main : "not set"}</code> · Fast role: <code>{roles.fast ?? "not set"}</code>
      </p>
      {/* The row can be gone, and its error still counts. */}
      {props.configError !== null && !models.some((entry) => entry.name === lastModelAttempt) ? (
        <p className="sx-view-error" role="alert">
          {readErrorMessage(props.configError)}
        </p>
      ) : null}
      {models.length === 0 ? <p className="sx-empty">No models configured.</p> : null}
      <ul className="sx-model-cards">
        {models.map((entry) => (
          <ModelCard
            key={entry.name}
            model={entry}
            busy={props.modelBusy === entry.name}
            probe={probe[entry.name]}
            reported={props.modelContext?.[entry.name]}
            error={lastModelAttempt === entry.name ? readErrorMessage(props.configError) : null}
            deleting={deleting === entry.name}
            keySet={secrets.find((secret) => secret.name === entry.name)?.set ?? entry.key_set}
            keyOpen={keyOpen === entry.name}
            onKey={(open) => {
              setKeyOpen(open ? entry.name : null);
            }}
            onSaveKey={props.onSaveSecret}
            onProbe={() => {
              props.onProbeModel(entry.name);
            }}
            onDelete={() => {
              setDeleting(entry.name);
            }}
            onDeleteCancel={() => {
              setDeleting(null);
            }}
            onDeleteConfirmed={(withKey) => {
              setDeleting(null);
              props.onDeleteModel(entry.name, withKey);
            }}
            onSave={(next) => {
              props.onSaveModel(next);
            }}
          />
        ))}
      </ul>
      <details className="sx-add-card" open={Object.keys(kept).length > 0 ? true : undefined} aria-label="Add a model" data-unsaved={name.length > 0 || model.length > 0 || endpoint.length > 0 || apiKey.length > 0}>
        <summary className="sx-add-card__summary">
          <IconPlusish /> Add a model
        </summary>
        <div className="sx-add-card__body">
          <label className="sx-field">
            <span>Name</span>
            <input
              type="text"
              className="sx-input"
              value={name}
              aria-label="New model name"
              onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
                setName(event.target.value);
              }}
            />
          </label>
          <label className="sx-field">
            <span>Model id</span>
            <input
              type="text"
              className="sx-input"
              value={model}
              aria-label="New model id"
              onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
                setModel(event.target.value);
              }}
            />
          </label>
          <label className="sx-field">
            <span>Endpoint</span>
            <input
              type="text"
              className="sx-input"
              value={endpoint}
              aria-label="New model endpoint"
              onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
                setEndpoint(event.target.value);
              }}
            />
          </label>
          <label className="sx-field">
            <span>API key</span>
            <input
              type="password"
              className="sx-input"
              value={apiKey}
              placeholder="empty when it needs none"
              autoComplete="new-password"
              aria-label="New model API key"
              onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
                setApiKey(event.target.value);
              }}
            />
          </label>
          {addProblem !== null && (name.length > 0 || model.length > 0 || endpoint.length > 0) ? (
            <p className="sx-row-error">{addProblem}</p>
          ) : null}
          <button
            type="button"
            className="button button--primary"
            disabled={addProblem !== null}
            onClick={() => {
              added.current = models.some((entry) => entry.name === name.trim()) ? null : name.trim();
              props.onAddModel({ name: name.trim(), model: model.trim(), endpoint: endpoint.trim() }, apiKey);
            }}
          >
            Add model
          </button>
        </div>
      </details>
      <OtherKeys
        secrets={secrets.filter((secret) => !unused.includes(secret.name) && !models.some((entry) => entry.name === secret.name))}
        revealed={keyOpen}
        onReveal={setKeyOpen}
        onSave={props.onSaveSecret}
      />
      {unused.length > 0 ? <UnusedKeys names={unused} onDelete={props.onDeleteSecret} /> : null}
      {props.remoteHosts !== null && props.remoteHosts !== undefined ? <AlwaysHosts hosts={props.remoteHosts} onTakeBack={props.onTakeBackHost} /> : null}
    </div>
  );
}

/** AlwaysHosts lists the hosts that a chat may use without a question. */
function AlwaysHosts({ hosts, onTakeBack }: { readonly hosts: readonly string[]; readonly onTakeBack: SettingsPageProps["onTakeBackHost"] }): React.ReactElement {
  return (
    <section className="sx-hosts" aria-labelledby="sx-hosts-title">
      <h2 className="sx-add-card__title" id="sx-hosts-title">
        Hosts that every chat may use
      </h2>
      <p className="sx-note sx-note--muted">
        {hosts.length === 0
          ? "None. Konsolai asks in each chat before it sends something to a remote model. \u201cAlways for this host\u201d at that question puts the host here."
          : "Every chat of this page sends its messages, project context, file contents and pictures there without a question. After you take a host back, the next message in every chat asks again."}
      </p>
      {hosts.length > 0 ? (
        <ul className="sx-secret-rows">
          {hosts.map((host) => (
            <li key={host} className="sx-secret-row">
              <div className="sx-secret-row__head">
                <code className="sx-secret-name">{host}</code>
                <button type="button" className="button button--small" aria-label={`Take back that every chat may use ${host}`} onClick={() => onTakeBack?.(host)}>
                  Take back
                </button>
              </div>
            </li>
          ))}
        </ul>
      ) : null}
      {hosts.length > 0 ? <p className="sx-note sx-note--muted">Shared files of a project and results of a private MCP server always have a question of their own.</p> : null}
    </section>
  );
}

/** IconPlusish keeps the add affordance without importing an unused icon name. */
function IconPlusish(): React.ReactElement {
  return (
    <span className="sx-add-card__plus" aria-hidden="true">
      +
    </span>
  );
}

/** OtherKeys are the keys that are not the one of a model: today the one for web searches. */
function OtherKeys({ secrets, revealed, onReveal, onSave }: { readonly secrets: readonly SecretsResponse["secrets"][number][]; readonly revealed: string | null; readonly onReveal: (name: string | null) => void; readonly onSave: SettingsPageProps["onSaveSecret"] }): React.ReactElement | null {
  return secrets.length === 0 ? null : (
    <section className="sx-hosts" aria-labelledby="sx-other-title">
      <h2 className="sx-add-card__title" id="sx-other-title">
        Other keys
      </h2>
      <ul className="sx-secret-rows">
        {secrets.map((secret) => (
          <li key={secret.name} className="sx-secret-row" data-secret={secret.name}>
            <div className="sx-secret-row__head">
              <code className="sx-secret-name">{secret.name}</code>
              <StatusChip tone={secret.set ? "ok" : secret.name === EXA_KEY ? "muted" : "warn"}>{secret.set ? "set" : "not set"}</StatusChip>
              {revealed !== secret.name ? <KeyButton name={secret.name} set={secret.set} onClick={() => onReveal(secret.name)} /> : null}
            </div>
            {secret.name === EXA_KEY ? <p className="sx-key-desc">Optional, for web searches with Exa. They work without a key up to a free limit.</p> : null}
            {revealed === secret.name ? <SecretForm name={secret.name} onCancel={() => onReveal(null)} onSave={onSave} /> : null}
          </li>
        ))}
      </ul>
    </section>
  );
}

function KeyButton({ name, set, onClick }: { readonly name: string; readonly set: boolean; readonly onClick: () => void }): React.ReactElement {
  return (
    <button type="button" className="button button--small" aria-label={`${set ? "Replace" : "Set"} key ${name}`} onClick={onClick}>
      {set ? "Replace key" : "Set key"}
    </button>
  );
}

/** UnusedKeys lists the stored keys that no model uses. Delete asks once. */
function UnusedKeys({ names, onDelete }: { readonly names: readonly string[]; readonly onDelete: SettingsPageProps["onDeleteSecret"] }): React.ReactElement {
  const [asks, setAsks] = React.useState<string | null>(null);
  return (
    <section className="sx-hosts" aria-labelledby="sx-unused-title">
      <h2 className="sx-add-card__title" id="sx-unused-title">
        Keys without a model
      </h2>
      <ul className="sx-secret-rows">
        {names.map((name) => (
          <li key={name} className="sx-secret-row">
            <div className="sx-secret-row__head">
              <code className="sx-secret-name">{name}</code>
              {asks === name ? (
                <>
                  <span className="sx-note" role="alert">
                    Delete this key?
                  </span>
                  <button
                    type="button"
                    className="button button--small button--danger"
                    onClick={() => {
                      setAsks(null);
                      onDelete?.(name);
                    }}
                  >
                    Confirm delete
                  </button>
                  <button type="button" className="button button--small" onClick={() => setAsks(null)}>
                    Cancel
                  </button>
                </>
              ) : (
                <button type="button" className="button button--small" aria-label={`Delete key ${name}`} onClick={() => setAsks(name)}>
                  Delete
                </button>
              )}
            </div>
          </li>
        ))}
      </ul>
    </section>
  );
}

/** SecretForm takes one key. The server never gives it back. */
function SecretForm({ name, onCancel, onSave }: { readonly name: string; readonly onCancel: () => void; readonly onSave: SettingsPageProps["onSaveSecret"] }): React.ReactElement {
  const [value, setValue] = React.useState("");
  const label = `New API key for ${name}`;
  return (
    <form
      className="sx-secret-form"
      aria-label={`Key of ${name}`}
      data-unsaved={value.length > 0}
      onSubmit={(event: React.FormEvent<HTMLFormElement>) => {
        event.preventDefault();
        if (value.trim().length > 0) {
          onSave(name, value);
          onCancel();
        }
      }}
    >
      <label className="sx-field">
        <span>{label}</span>
        <input
          type="password"
          className="sx-input"
          value={value}
          autoComplete="new-password"
          aria-label={label}
          onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
            setValue(event.target.value);
          }}
        />
      </label>
      <button type="submit" className="button button--primary" disabled={value.trim().length === 0}>
        Save key
      </button>
      <button type="button" className="button button--ghost" onClick={onCancel}>
        Cancel
      </button>
      <p className="sx-note sx-note--muted">It is stored on this computer and never shown again.</p>
    </form>
  );
}

/** SaveRow ends a setting: nothing counts before a click on Save. */
function SaveRow({ busy, onSave, onDiscard }: { readonly busy: boolean; readonly onSave: () => void; readonly onDiscard: () => void }): React.ReactElement {
  return (
    <div className="sx-row-actions sx-row-actions--block" data-unsaved="true">
      <button type="button" className="button button--primary" disabled={busy} onClick={onSave}>
        {busy ? "Saving…" : "Save"}
      </button>
      <button type="button" className="button button--ghost" disabled={busy} onClick={onDiscard}>
        Discard
      </button>
    </div>
  );
}

/** ServersView asks of each MCP server the one thing that decides who in a team can have it. */
function ServersView({ client }: { readonly client: ServersClient }): React.ReactElement {
  const [servers, setServers] = React.useState<readonly McpServer[] | null>(null);
  const [note, setNote] = React.useState("");
  const [busy, setBusy] = React.useState("");
  const [drafts, setDrafts] = React.useState<Readonly<Record<string, boolean>>>(() => Object.fromEntries(Object.entries(normalizeDrafts(readKept(SERVER_DRAFTS))).flatMap(([name, value]) => (typeof value === "boolean" ? [[name, value]] : []))));
  React.useEffect(() => {
    if (servers !== null) {
      const changed = servers.flatMap((server) => (drafts[server.name] !== undefined && drafts[server.name] !== server.strangers ? [[server.name, drafts[server.name]] as const] : []));
      keep(SERVER_DRAFTS, changed.length === 0 ? null : Object.fromEntries(changed));
    }
  }, [servers, drafts]);
  const read = (raw: unknown): void => setServers(readServers(isRecord(raw) ? raw["servers"] : null));
  React.useEffect(() => {
    client.mcpServers?.().then(read, (error: unknown) => setNote(readErrorMessage(describeApiError(error))));
  }, [client]);
  const pick = (server: McpServer, strangers: boolean): void => setDrafts((previous) => ({ ...previous, [server.name]: strangers }));
  const save = (server: McpServer, strangers: boolean): void => {
    setBusy(server.name);
    setNote("");
    client
      .changeServer?.(server.name, strangers)
      .then(() => client.mcpServers?.())
      .then(read)
      .catch((error: unknown) => setNote(readErrorMessage(describeApiError(error))))
      .finally(() => setBusy(""));
  };
  return (
    <div className="sx-view">
      <p className="sx-note sx-note--muted">
        A worker of a team that sees your project can only have a server that shows nothing from people you don't know. Mail and public issues are &quot;Yes&quot;, your own test database is &quot;No&quot;.
      </p>
      {note.length > 0 ? (
        <p className="sx-view-error" role="alert">
          {note}
        </p>
      ) : null}
      {servers !== null && servers.length === 0 ? <p className="sx-empty">No MCP servers configured.</p> : null}
      {(servers ?? []).map((server) => {
        const strangers = drafts[server.name] ?? server.strangers;
        return (
          <section key={server.name} className="sx-block" aria-label={server.name}>
            <h3 className="sx-block__title">
              {server.name} {server.on ? null : <StatusChip tone="muted">off</StatusChip>}
            </h3>
            <p id={`strangers-${domId(server.name)}`} className="sx-note">
              Can people you don't know write what this shows you?
            </p>
            <div className="sx-segmented" role="radiogroup" aria-labelledby={`strangers-${domId(server.name)}`}>
              {[
                { value: true, text: "Yes" },
                { value: false, text: "No, only me or my team" },
              ].map((option) => (
                <button
                  key={option.text}
                  type="button"
                  role="radio"
                  aria-checked={strangers === option.value}
                  className={cx("sx-segment", strangers === option.value && "sx-segment--active")}
                  disabled={busy.length > 0}
                  onClick={() => pick(server, option.value)}
                >
                  {option.text}
                </button>
              ))}
            </div>
            {strangers !== server.strangers ? <SaveRow busy={busy.length > 0} onSave={() => save(server, strangers)} onDiscard={() => pick(server, server.strangers)} /> : null}
          </section>
        );
      })}
    </div>
  );
}

function ProfilesView({ props }: { readonly props: SettingsPageProps }): React.ReactElement {
  const profiles = props.profiles?.profiles ?? [];
  const current = props.profiles?.current ?? "default";
  return (
    <div className="sx-view sx-view--profiles">
      <p className="sx-note sx-note--muted">
        Current profile: <code>{current}</code>. Switching writes the default profile and needs a restart.
      </p>
      {props.configError !== null ? (
        <p className="sx-view-error" role="alert">
          {readErrorMessage(props.configError)}
        </p>
      ) : null}
      {profiles.length === 0 ? <p className="sx-empty">No profiles configured.</p> : null}
      <ul className="sx-profile-cards">
        {profiles.map((profile) => (
          <li key={profile} className={cx("sx-profile-card", profile === current && "sx-profile-card--current")}>
            <span className="sx-profile-name">{profile}</span>
            {profile === current ? (
              <StatusChip tone="ok">current</StatusChip>
            ) : (
              <button
                type="button"
                className="button button--small"
                aria-label={`Use profile ${profile}`}
                onClick={() => {
                  props.onSwitchProfile(profile);
                }}
              >
                Use profile
              </button>
            )}
          </li>
        ))}
      </ul>
    </div>
  );
}

function AppearanceView({ props }: { readonly props: SettingsPageProps }): React.ReactElement {
  const themes = props.themes;
  const options = props.appearanceOptions.length > 0 ? props.appearanceOptions : ["auto", "dark", "light"];
  const [picked, setPicked] = React.useState<Partial<Look>>(() => {
    const kept = normalizeDrafts(readKept(LOOK_DRAFT));
    return {
      ...(themes.some((one) => one.name === kept["theme"]) ? { theme: String(kept["theme"]) } : {}),
      ...(options.some((one) => one === kept["appearance"]) ? { appearance: String(kept["appearance"]) } : {}),
    };
  });
  const theme = picked.theme ?? props.themeName;
  const appearance = picked.appearance ?? props.appearance;
  const changed: Partial<Look> = { ...(theme !== props.themeName ? { theme } : {}), ...(appearance !== props.appearance ? { appearance } : {}) };
  const unsaved = Object.keys(changed).length > 0;
  const tryRef = React.useRef(props.onTryLook);
  tryRef.current = props.onTryLook;
  React.useEffect(() => {
    tryRef.current?.(unsaved ? { theme, appearance } : null);
    keep(LOOK_DRAFT, unsaved ? { theme, appearance } : null);
  }, [theme, appearance, unsaved]);
  React.useEffect(() => () => tryRef.current?.(null), []);
  return (
    <div className="sx-view sx-view--appearance">
      <section className="sx-block" aria-label="Theme">
        <h3 className="sx-block__title">Theme</h3>
        {themes.length === 0 ? <p className="sx-empty">No themes exported by this server.</p> : null}
        <div className="sx-swatches" role="radiogroup" aria-label="Theme">
          {themes.map((one) => {
            const selected = one.name === theme;
            return (
              <button
                key={one.name}
                type="button"
                role="radio"
                aria-checked={selected}
                aria-label={themeOptionLabel(one)}
                className={cx("sx-swatch", selected && "sx-swatch--active")}
                style={themeSwatchStyle(one)}
                onClick={() => {
                  setPicked((previous) => ({ ...previous, theme: one.name }));
                }}
              >
                <span className="sx-swatch__preview" aria-hidden="true">
                  <span className="sx-swatch__bar sx-swatch__bar--bg" />
                  <span className="sx-swatch__bar sx-swatch__bar--panel" />
                  <span className="sx-swatch__bar sx-swatch__bar--accent" />
                  <span className="sx-swatch__bar sx-swatch__bar--text" />
                </span>
                <span className="sx-swatch__label">{themeOptionLabel(one)}</span>
                {one.name === props.themeName ? <StatusChip tone="ok">current</StatusChip> : null}
              </button>
            );
          })}
        </div>
      </section>
      <section className="sx-block" aria-label="Appearance">
        <h3 className="sx-block__title">Appearance</h3>
        <div className="sx-segmented" role="radiogroup" aria-label="Appearance">
          {options.map((option) => (
            <button
              key={option}
              type="button"
              role="radio"
              aria-checked={appearance === option}
              className={cx("sx-segment", appearance === option && "sx-segment--active")}
              onClick={() => {
                setPicked((previous) => ({ ...previous, appearance: option }));
              }}
            >
              {option.charAt(0).toUpperCase() + option.slice(1)}
            </button>
          ))}
        </div>
        <p className="sx-note sx-note--muted">You see a choice at once, and it stays when you save it.</p>
      </section>
      {props.configError !== null ? (
        <p className="sx-view-error" role="alert">
          {readErrorMessage(props.configError)}
        </p>
      ) : null}
      {unsaved ? <SaveRow busy={props.savingKey !== null} onSave={() => props.onSaveLook(changed)} onDiscard={() => setPicked({})} /> : null}
    </div>
  );
}

function NotificationsView({ props }: { readonly props: SettingsPageProps }): React.ReactElement {
  const saved = props.dingEnabled !== false;
  const [kept] = React.useState(() => normalizeDrafts(readKept(NOTICE_DRAFT)));
  const [enabled, setEnabled] = React.useState(typeof kept["sound"] === "boolean" ? kept["sound"] : saved);
  const savedNotices = props.noticesOn === true;
  const [notices, setNotices] = React.useState(typeof kept["notices"] === "boolean" ? kept["notices"] : savedNotices);
  React.useEffect(() => {
    keep(NOTICE_DRAFT, enabled !== saved || notices !== savedNotices ? { sound: enabled, notices } : null);
  }, [enabled, notices, saved, savedNotices]);
  const [why, setWhy] = React.useState("");
  const [asking, setAsking] = React.useState(false);
  const save = async (): Promise<void> => {
    if (enabled !== saved) {
      props.onToggleDing?.(enabled);
    }
    if (notices !== savedNotices && props.onNotices !== undefined) {
      setAsking(true);
      setWhy(await props.onNotices(notices));
      setAsking(false);
    }
  };
  return (
    <div className="sx-view sx-view--notifications">
      <section className="sx-block" aria-label="Notifications">
        <h3 className="sx-block__title">Question sound</h3>
        <label className="sx-switch sx-switch--labelled">
          <input
            type="checkbox"
            role="switch"
            className="sx-switch__input"
            checked={enabled}
            aria-label="Play a short sound when a question needs you"
            onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
              setEnabled(event.target.checked);
            }}
          />
          <span className="sx-switch__track" aria-hidden="true" />
          <span className="sx-switch__label">Play a short sound when a question needs you</span>
        </label>
        <h3 className="sx-block__title">When you look at something else</h3>
        <label className="sx-switch sx-switch--labelled">
          <input
            type="checkbox"
            role="switch"
            className="sx-switch__input"
            checked={notices}
            aria-label="Show a notification when a conversation needs you or its work is over"
            aria-describedby={why.length > 0 ? "sx-notices-why" : undefined}
            onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
              setWhy("");
              setNotices(event.target.checked);
            }}
          />
          <span className="sx-switch__track" aria-hidden="true" />
          <span className="sx-switch__label">Show a notification when a conversation needs you or its work is over</span>
        </label>
        {why.length > 0 ? (
          <p className="sx-row-error" role="alert" id="sx-notices-why">
            {why}
          </p>
        ) : null}
        <p className="sx-note sx-note--muted">It shows the name of the conversation, and comes while this page is open, also behind another window.</p>
        <p className="sx-note sx-note--muted">It counts for this browser only.</p>
        {enabled !== saved || notices !== savedNotices ? (
          <SaveRow
            busy={asking}
            onSave={() => void save()}
            onDiscard={() => {
              setEnabled(saved);
              setNotices(savedNotices);
              setWhy("");
            }}
          />
        ) : null}
      </section>
    </div>
  );
}

function AboutView({ props }: { readonly props: SettingsPageProps }): React.ReactElement {
  const about = props.about;
  const version = about?.version ?? (typeof props.bootstrap?.app === "string" ? props.bootstrap.app : "");
  const [copied, setCopied] = React.useState<string | null>(null);
  const copy = (label: string, value: string): void => {
    if (value.length === 0) {
      return;
    }
    try {
      const clipboard = typeof navigator !== "undefined" ? navigator.clipboard : undefined;
      void clipboard?.writeText(value);
      setCopied(label);
    } catch {
      setCopied(null);
    }
  };
  return (
    <div className="sx-view">
      <p className="sx-about-version">
        Konsolai <strong>{version.length > 0 ? version : "dev"}</strong>
      </p>
      <dl className="sx-about-list">
        {aboutPaths(about).map(({ label, value }) => (
          <div key={label} className="sx-about-row">
            <dt>{label}</dt>
            <dd>
              <code className="sx-about-path">{aboutPathDisplay(value)}</code>
              <button
                type="button"
                className="button button--small"
                aria-label={`Copy ${label} path`}
                disabled={value.length === 0}
                onClick={() => {
                  copy(label, value);
                }}
              >
                {copied === label ? <IconCheck size={14} /> : <IconCopy size={14} />}
                {copied === label ? "Copied" : "Copy"}
              </button>
            </dd>
          </div>
        ))}
        <div className="sx-about-row">
          <dt>Database</dt>
          <dd>{aboutDatabaseLabel(about)}</dd>
        </div>
      </dl>
      <p className="sx-warning" role="note">
        {ABOUT_WARNING}
      </p>
      {props.onClearHistory !== undefined ? (
        <section className="sx-block" aria-label="History">
          <h3 className="sx-block__title">History</h3>
          <button type="button" className="button" onClick={props.onClearHistory}>
            <IconTrash size={14} /> Clear history
          </button>
          <p className="sx-note sx-note--muted">Deletes stored sessions, of this project or all of them. It asks first.</p>
        </section>
      ) : null}
    </div>
  );
}

function LoadingView(): React.ReactElement {
  return (
    <div className="sx-view sx-view--loading" role="status" aria-label="Loading configuration">
      <span className="sx-skeleton sx-skeleton--title" />
      <span className="sx-skeleton" />
      <span className="sx-skeleton" />
      <span className="sx-skeleton sx-skeleton--short" />
      <p className="sx-note sx-note--muted">Loading configuration…</p>
    </div>
  );
}

function ErrorBanner({ message }: { readonly message: string }): React.ReactElement {
  return (
    <p className="sx-view-error" role="alert">
      {readErrorMessage(message)}
    </p>
  );
}

function SearchResults({
  config,
  query,
  drafts,
  savedKeys,
  rowErrors,
  savingKey,
  lastAttemptKey,
  configError,
  onDraft,
  onSave,
  onReset,
}: {
  readonly config: ConfigResponse | null;
  readonly query: string;
  readonly drafts: Readonly<Record<string, FieldDraft>>;
  readonly savedKeys: readonly string[];
  readonly rowErrors: Readonly<Record<string, string>>;
  readonly savingKey: string | null;
  readonly lastAttemptKey: string | null;
  readonly configError: string | null;
  readonly onDraft: (key: string, value: FieldDraft) => void;
  readonly onSave: (key: string, value: unknown) => void;
  readonly onReset: (configKey: ConfigKey) => void;
}): React.ReactElement {
  const matches = searchConfigSections(config, query);
  const count = matchCount(matches);
  return (
    <div className="sx-view sx-view--search">
      <p className="sx-search-count" role="status">
        {count === 0 ? `No keys match “${query}”` : `${count} ${count === 1 ? "key matches" : "keys match"} “${query}”`}
      </p>
      {matches.map((match) => (
        <section key={match.section} className="sx-block" aria-label={`${match.label} matches`}>
          <h3 className="sx-block__title">
            {match.label} <span className="sx-note sx-note--muted">{match.keys.length}</span>
          </h3>
          <ConfigRows
            section={{ name: match.section, keys: match.keys }}
            drafts={drafts}
            savedKeys={savedKeys}
            rowErrors={rowErrors}
            savingKey={savingKey}
            lastAttemptKey={lastAttemptKey}
            configError={configError}
            onDraft={onDraft}
            onSave={onSave}
            onReset={onReset}
          />
        </section>
      ))}
    </div>
  );
}

function ConfigurationView({
  props,
  drafts,
  savedKeys,
  rowErrors,
  savingKey,
  lastAttemptKey,
  configSection,
  onConfigSection,
  onDraft,
  onSave,
  onReset,
}: {
  readonly props: SettingsPageProps;
  readonly drafts: Readonly<Record<string, FieldDraft>>;
  readonly savedKeys: readonly string[];
  readonly rowErrors: Readonly<Record<string, string>>;
  readonly savingKey: string | null;
  readonly lastAttemptKey: string | null;
  readonly configSection: string | null;
  readonly onConfigSection: (name: string) => void;
  readonly onDraft: (key: string, value: FieldDraft) => void;
  readonly onSave: (key: string, value: unknown) => void;
  readonly onReset: (configKey: ConfigKey) => void;
}): React.ReactElement {
  const options = configSectionOptions(props.config);
  const active = activeConfigSection(props.config, configSection);
  const changed = unsavedKeys(props.config, drafts);
  if (props.configLoading && props.config === null) {
    return <LoadingView />;
  }
  return (
    <div className="sx-config">
      {options.length > 0 ? (
        <nav className="sx-subnav" aria-label="Configuration sections">
          {options.map((option) => (
            <button
              key={option.name}
              type="button"
              className={cx("sx-subnav__item", active?.name === option.name && "sx-subnav__item--active")}
              aria-current={active?.name === option.name ? "true" : undefined}
              onClick={() => {
                onConfigSection(option.name);
              }}
            >
              <span>{option.label}</span>
              {props.config?.sections.find((section) => section.name === option.name)?.keys.some((key) => changed.includes(key.key)) === true ? <UnsavedMark of={option.label} /> : null}
              <span className="sx-subnav__count">{option.count}</span>
            </button>
          ))}
        </nav>
      ) : null}
      <div className="sx-config__body">
        {props.configError !== null ? <ErrorBanner message={props.configError} /> : null}
        {active !== null ? (
          <section className="sx-block" aria-label={configSectionLabel(active.name)}>
            <h3 className="sx-block__title">
              {configSectionLabel(active.name)} <span className="sx-note sx-note--muted">{active.keys.length}{active.keys.length === 1 ? " key" : " keys"}</span>
            </h3>
            <ConfigRows
              section={active}
              drafts={drafts}
              savedKeys={savedKeys}
              rowErrors={rowErrors}
              savingKey={savingKey}
              lastAttemptKey={lastAttemptKey}
              configError={props.configError}
              onDraft={onDraft}
              onSave={onSave}
              onReset={onReset}
            />
          </section>
        ) : props.configLoading ? (
          <LoadingView />
        ) : (
          <p className="sx-empty">No configuration keys were returned by this server.</p>
        )}
      </div>
    </div>
  );
}

/**
 * SettingsPage is the P4 settings surface: one window over the page with a header, a
 * search across every key, a top-level navigation, a Configuration sub-nav and
 * one section shown at a time. Props stay backward compatible with App.tsx;
 * the extra optional props are presentation/testing seams only.
 */
export function SettingsPage(props: SettingsPageProps): React.ReactElement {
  const [search, setSearch] = React.useState<string>(props.initialSearch ?? "");
  const [configSection, setConfigSection] = React.useState<string | null>(props.initialConfigSection ?? null);
  const [drafts, setDrafts] = React.useState<Readonly<Record<string, FieldDraft>>>(() => (props.drafts !== undefined ? normalizeDrafts(props.drafts) : readConfigDrafts()));
  const config = props.config;
  React.useEffect(() => {
    if (config !== null) {
      keep(CONFIG_DRAFTS, configDraftsToKeep(config, drafts));
    }
  }, [config, drafts]);
  // The list marks where a change waits.
  const [waiting, setWaiting] = React.useState<ReadonlySet<string>>(() => unsavedSections());
  React.useEffect(() => {
    const look = (): void => setWaiting(unsavedSections());
    look();
    return onKept(look);
  }, []);
  const unsavedConfig = unsavedKeys(config, drafts).length > 0;
  const [localSaved, setLocalSaved] = React.useState<readonly string[]>([]);
  const [attemptKey, setAttemptKey] = React.useState<string | null>(null);
  const savedKeys = props.savedKeys ?? localSaved;
  const lastAttemptKey = attemptKey;
  const searching = search.trim().length > 0;
  const title = searching ? "Search results" : (VIEW_LABELS[props.section] ?? "Settings");

  // Q9b: Esc is one pure decision (settingsEscAction): a non-empty search
  // field clears first, another field only blurs, and otherwise the page
  // closes. The capture-phase listener is registered exactly once and reads the
  // current state/onClose through refs, so App re-renders cannot re-register it
  // (and the capture phase keeps App's bubble Esc from stopping the turn).
  const searchInputRef = React.useRef<HTMLInputElement | null>(null);
  const searchRef = React.useRef(search);
  const onCloseRef = React.useRef(props.onClose);
  React.useEffect(() => {
    searchRef.current = search;
  }, [search]);
  React.useEffect(() => {
    onCloseRef.current = props.onClose;
  }, [props.onClose]);
  React.useEffect(() => {
    const onKeyDown = (event: KeyboardEvent): void => {
      if (event.key !== "Escape" || event.defaultPrevented) {
        return;
      }
      const target = event.target instanceof HTMLElement ? event.target : null;
      const targetIsField =
        target !== null &&
        (target instanceof HTMLInputElement ||
          target instanceof HTMLTextAreaElement ||
          target instanceof HTMLSelectElement ||
          target.isContentEditable);
      const action = settingsEscAction({
        targetIsField,
        searchValue: searchRef.current,
        fieldDirty: target?.getAttribute("data-dirty") === "true",
        isSearchField: target !== null && target === searchInputRef.current,
      });
      event.preventDefault();
      event.stopPropagation();
      if (action === "clear-search") {
        setSearch("");
      } else if (action === "blur-field") {
        target?.blur();
      } else {
        onCloseRef.current();
      }
    };
    document.addEventListener("keydown", onKeyDown, true);
    return () => {
      document.removeEventListener("keydown", onKeyDown, true);
    };
  }, []);

  const updateDraft = (key: string, value: FieldDraft): void => {
    setDrafts((previous) => ({ ...previous, [key]: value }));
    setLocalSaved((previous) => previous.filter((saved) => saved !== key));
  };
  const saveKey = (key: string, value: unknown): void => {
    setAttemptKey(key);
    props.onSaveConfig(key, value);
  };
  const resetKey = (configKey: ConfigKey): void => {
    updateDraft(configKey.key, draftFromDefault(configKey));
  };

  // A saved chip appears when the in-flight write of the last attempt finished
  // without an error. It is presentational; the effective value comes from the
  // config response (or the draft while it is dirty).
  const savingKeyRef = React.useRef<string | null>(props.savingKey);
  React.useEffect(() => {
    const previous = savingKeyRef.current;
    savingKeyRef.current = props.savingKey;
    if (previous !== null && props.savingKey === null && attemptKey === previous && props.configError === null) {
      setLocalSaved((current) => (current.includes(previous) ? current : [...current, previous]));
    }
  }, [props.savingKey, attemptKey, props.configError]);

  // A click beside the window closes it, but never throws away what is typed.
  const windowRef = React.useRef<HTMLDivElement | null>(null);
  const clickedBeside = (event: React.MouseEvent<HTMLDivElement>): void => {
    const typed = Object.keys(drafts).some((key) => !savedKeys.includes(key)) || (windowRef.current?.querySelector('[data-unsaved="true"]') ?? null) !== null;
    if (event.target === event.currentTarget && !typed) {
      props.onClose();
    }
  };
  React.useEffect(() => {
    const opener = document.activeElement;
    windowRef.current?.focus();
    return () => {
      if (opener instanceof HTMLElement) {
        opener.focus();
      }
    };
  }, []);

  const onConfigSection = (name: string): void => {
    setConfigSection(name);
  };

  return (
    <div className="sx-settings" onMouseDown={clickedBeside}>
      <div ref={windowRef} className="sx-window" role="dialog" aria-modal="true" aria-label="Settings" tabIndex={-1}>
        <header className="sx-header">
          <div className="sx-header__title">
            <h1 className="sx-title">Settings</h1>
            <span className="sx-header__view sx-note sx-note--muted">{title}</span>
          </div>
          <label className="sx-search">
            <IconSearch size={15} className="sx-search__icon" />
            <input
              ref={searchInputRef}
              type="search"
              className="sx-input sx-search__input"
              value={search}
              placeholder="Search keys and descriptions"
              aria-label="Search settings"
              onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
                setSearch(event.target.value);
              }}
            />
          </label>
          <div className="sx-header__actions">
            <kbd className="kbd" aria-hidden="true">
              Esc
            </kbd>
            <button type="button" className="button" onClick={props.onClose}>
              Close
            </button>
          </div>
        </header>

        <div className="sx-body">
          <nav className="sx-nav" aria-label="Settings sections">
            <ul className="sx-nav__list">
              {SECTIONS.filter((item) => item.id !== "servers" || props.serversClient?.mcpServers !== undefined).map((item) => (
                <li key={item.id}>
                  <button
                    type="button"
                    className={cx("sx-nav__item", !searching && props.section === item.id && "sx-nav__item--active")}
                    aria-current={!searching && props.section === item.id ? "page" : undefined}
                    onClick={() => {
                      props.onSection(item.id);
                    }}
                  >
                    {item.id === "config" ? <IconChevron size={12} className="sx-nav__chevron" /> : null}
                    <item.Icon size={16} strokeWidth={1.7} className="sx-nav__icon" aria-hidden="true" />
                    {item.label}
                    {(item.id === "config" && unsavedConfig) || waiting.has(item.id) ? <UnsavedMark of={item.label} /> : null}
                  </button>
                </li>
              ))}
            </ul>
          </nav>

          <main className="sx-main">
            {props.configLoading && !searching && props.section !== "config" ? <LoadingView /> : null}
            {searching ? (
              <>
                {props.configError !== null ? <ErrorBanner message={props.configError} /> : null}
                <SearchResults
                  config={props.config}
                  query={search}
                  drafts={drafts}
                  savedKeys={savedKeys}
                  rowErrors={props.rowErrors ?? {}}
                  savingKey={props.savingKey}
                  lastAttemptKey={lastAttemptKey}
                  configError={props.configError}
                  onDraft={updateDraft}
                  onSave={saveKey}
                  onReset={resetKey}
                />
              </>
            ) : null}
            {!searching && props.section === "config" ? (
              <ConfigurationView
                props={props}
                drafts={drafts}
                savedKeys={savedKeys}
                rowErrors={props.rowErrors ?? {}}
                savingKey={props.savingKey}
                lastAttemptKey={lastAttemptKey}
                configSection={configSection}
                onConfigSection={onConfigSection}
                onDraft={updateDraft}
                onSave={saveKey}
                onReset={resetKey}
              />
            ) : null}
            {!searching && props.section === "models" ? <ModelsView props={props} lastModelAttempt={lastAttemptKey} /> : null}
            {!searching && props.section === "servers" && props.serversClient !== undefined ? <ServersView client={props.serversClient} /> : null}
            {!searching && props.section === "profiles" ? <ProfilesView props={props} /> : null}
            {!searching && props.section === "appearance" ? <AppearanceView props={props} /> : null}
            {!searching && props.section === "notifications" ? <NotificationsView props={props} /> : null}
            {!searching && props.section === "about" ? <AboutView props={props} /> : null}
          </main>
        </div>
      </div>
    </div>
  );
}


export type { FieldDraft } from "../settings";
