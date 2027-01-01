// The settings that were changed and not saved. They stay in this browser until Save
// or Discard, and the list of the settings marks where they are.

import { keptNames, maySecret, readKept } from "./kept.ts";
import type { KeptStorage } from "./kept.ts";
import { isRecord } from "./read.ts";
import { isFieldDirty, isReadOnly, modelFieldDraft, normalizeDrafts } from "./settings.ts";
import type { FieldDraft, ModelFieldDraft } from "./settings.ts";
import type { ConfigModel, ConfigResponse } from "./types.ts";

export const CONFIG_DRAFTS = "settings config";
export const ADD_MODEL_DRAFT = "settings models add";
export const SERVER_DRAFTS = "settings servers";
export const LOOK_DRAFT = "settings appearance";
export const NOTICE_DRAFT = "settings notifications";
export const modelDraftName = (name: string): string => `settings models ${JSON.stringify(name)}`;

/** unsavedSections are the parts of the settings that hold a change. */
export function unsavedSections(storage?: KeptStorage): ReadonlySet<string> {
  return new Set(keptNames(storage).filter((name) => name.startsWith("settings ")).map((name) => name.split(" ")[1] ?? ""));
}

/** unsavedKeys are the drafts that differ from the saved value. */
export function unsavedKeys(config: ConfigResponse | null, drafts: Readonly<Record<string, FieldDraft>>): readonly string[] {
  return (config?.sections ?? []).flatMap((section) => section.keys.filter((key) => drafts[key.key] !== undefined && !isReadOnly(key) && isFieldDirty(key, drafts[key.key])).map((key) => key.key));
}

/** configDraftsToKeep leaves out what can hold a key or a password. null: nothing to keep. */
export function configDraftsToKeep(config: ConfigResponse, drafts: Readonly<Record<string, FieldDraft>>): Readonly<Record<string, FieldDraft>> | null {
  const kept = unsavedKeys(config, drafts).filter((key) => !maySecret(key, drafts[key]));
  return kept.length === 0 ? null : Object.fromEntries(kept.map((key) => [key, drafts[key] as FieldDraft]));
}

export function readConfigDrafts(): Readonly<Record<string, FieldDraft>> {
  return normalizeDrafts(readKept(CONFIG_DRAFTS));
}

export interface ModelDraft {
  readonly fields: ModelFieldDraft;
  readonly role: string;
}

/** readModelDraft puts what was changed over the saved model. */
export function readModelDraft(model: ConfigModel, role: string): ModelDraft {
  const saved = modelFieldDraft(model);
  const kept = readKept(modelDraftName(model.name));
  if (!isRecord(kept) || !isRecord(kept["fields"])) {
    return { fields: saved, role };
  }
  const fields = kept["fields"];
  const text = (name: Exclude<keyof ModelFieldDraft, "vision">): string => (typeof fields[name] === "string" ? fields[name] : saved[name]);
  return {
    fields: {
      model: text("model"),
      endpoint: text("endpoint"),
      price_in: text("price_in"),
      price_cached: text("price_cached"),
      price_out: text("price_out"),
      day_limit: text("day_limit"),
      context: text("context"),
      vision: typeof fields["vision"] === "boolean" ? fields["vision"] : saved.vision,
    },
    role: typeof kept["role"] === "string" ? kept["role"] : role,
  };
}

