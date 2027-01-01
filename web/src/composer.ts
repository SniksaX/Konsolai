// The words of the message box: its placeholder, the line without a sandbox,
// the context, and the short line of each choice in its menus.
import { modelDisplayName, modelFullName } from "./format.ts";
import type { MenuChoice } from "./menu.ts";
import type { AgentFlow } from "./home.ts";
import type { ModelInfo } from "./types.ts";
import { homePath } from "./workspace.ts";

/**
 * noSandboxLine is the line above the box. badge is the text of the server for
 * a machine without the sandbox, empty while the sandbox works; why is its reason.
 */
export function noSandboxLine(badge: string, why = ""): string {
  if (badge.trim().length === 0) {
    return "";
  }
  const where = /container/i.test(badge)
    ? "No sandbox inside this container. Commands reach everything in it."
    : `No sandbox${why.length > 0 ? `: ${why}` : ""}. Commands run on your machine.`;
  // "may": on Linux without a working bubblewrap these ask too.
  return `${where} Unless you skip the questions, nothing changes without your yes, to the plan or to the command. Commands that only look may run without asking.`;
}

/** contextPercent is how full the context is, 0 to 100, or null when it is not known. */
export function contextPercent(context: { readonly used: number; readonly window: number } | null | undefined): number | null {
  if (context === null || context === undefined || !(context.window > 0) || !(context.used >= 0)) {
    return null;
  }
  return Math.min(100, Math.round((context.used / context.window) * 100));
}

/** placeholderFor says what the box takes now; a box that cannot send says so. */
export function placeholderFor(state: { readonly home: boolean; readonly chat?: boolean; readonly active: boolean; readonly disabled: boolean }): string {
  if (state.disabled) {
    return state.active ? "You can write again when this turn ends" : "You cannot write here now";
  }
  if (state.active) {
    return "Add something for the next step";
  }
  if (!state.home) {
    return "Ask a follow-up";
  }
  return state.chat === true ? "Ask anything. No folder needed." : "Describe it, or paste a screenshot";
}

/**
 * entersText says that a key saves or sends what stands in a field. Shift + Enter
 * makes a new line, and an Enter that ends the input of a Japanese, Chinese or
 * Korean word belongs to that word (Safari says it only with the code 229).
 */
export function entersText(event: { readonly key: string; readonly shiftKey: boolean; readonly nativeEvent: { readonly isComposing: boolean; readonly keyCode: number } }): boolean {
  return event.key === "Enter" && !event.shiftKey && !event.nativeEvent.isComposing && event.nativeEvent.keyCode !== 229;
}

export const FLOW_NAMES: Readonly<Record<AgentFlow, string>> = { auto: "Auto", try_first: "Try first", plan_first: "Plan first" };

/**
 * flowChoices are the entries of the flow menu. Auto and Try first need the
 * sandbox. The plan of Plan first is one of the ordinary questions, so nobody
 * sees it when those are skipped.
 */
export function flowChoices(noSandbox: boolean, skipsQuestions: boolean): readonly MenuChoice<AgentFlow>[] {
  const needs = "Needs the sandbox, and there is none.";
  return [
    {
      value: "auto",
      name: FLOW_NAMES.auto,
      note: noSandbox ? needs : "Starts at once. Shows a plan first when the job is big or unclear.",
      disabled: noSandbox,
    },
    {
      value: "try_first",
      name: FLOW_NAMES.try_first,
      note: noSandbox ? needs : "Never stops for a plan. Asks once, at the end.",
      disabled: noSandbox,
    },
    {
      value: "plan_first",
      name: FLOW_NAMES.plan_first,
      note: skipsQuestions
        ? "Makes a plan first. It does not wait for your yes."
        : "Always shows the plan before it changes a file.",
    },
  ];
}

/** modelIsUp: the last check reached the model. */
export function modelIsUp(model: ModelInfo): boolean {
  return model.status === "up" || model.status === "online";
}

/** modelState is the state of a model that is not up, in one or two words, else "". */
export function modelState(model: ModelInfo): string {
  if (modelIsUp(model)) {
    return "";
  }
  switch (model.status) {
    case "checking":
      return "checking";
    case "degraded":
      return "degraded";
    case "offline":
      return "offline";
    default:
      return "status not known";
  }
}

/** The prefix of a model that is named by its entry in the settings. */
export const ENTRY_PREFIX = "entry:";

/** modelKey names a model for the server. The entry of the settings, because a label can mean another model later. */
export function modelKey(model: ModelInfo): string {
  return typeof model.entry === "string" && model.entry.length > 0 ? `${ENTRY_PREFIX}${model.entry}` : typeof model.name === "string" ? model.name : "";
}

/** entryKey is modelKey for the saved model of a session; null without one. */
export function entryKey(entry: string | null | undefined): string | null {
  return typeof entry === "string" && entry.length > 0 ? `${ENTRY_PREFIX}${entry}` : null;
}

/** modelPlace says next to the name where a model runs. */
export function modelPlace(model: ModelInfo): string {
  return model.remote === true ? "remote" : "this machine";
}

/**
 * boxModel is the model of the message box. Without a choice it is the main
 * one. A chosen model that is not in the settings any more is gone, and no
 * other one takes its place.
 */
export function boxModel(models: readonly ModelInfo[], chosen: string | null): { readonly model: ModelInfo | null; readonly gone: string } {
  if (chosen === null) {
    return { model: models[0] ?? null, gone: "" };
  }
  const model = models.find((option) => modelKey(option) === chosen) ?? models.find((option) => option.name === chosen) ?? null;
  return { model, gone: model === null && models.length > 0 ? chosen.replace(ENTRY_PREFIX, "") : "" };
}

/** goneBlock is the line for a chosen model that is gone, with the main model to take instead. */
export function goneBlock(models: readonly ModelInfo[], gone: string): ReturnType<typeof pictureBlock> {
  const main = modelChoices(models)[0];
  return gone.length === 0 ? null : { text: `${gone} is not in the settings any more`, use: main === undefined ? null : { value: main.value, name: main.name } };
}

/** agentModels is the one model that gets a message to an agent: the one it runs on. */
export function agentModels(models: readonly ModelInfo[], agent: string): readonly ModelInfo[] {
  return models.filter((option) => option.entry === agent || option.name === agent || option.model === agent).slice(0, 1);
}

/** modelChoices are the entries of the model menu: where a model runs, and its state when it is not up. */
export function modelChoices(models: readonly ModelInfo[]): readonly MenuChoice<string>[] {
  return models.map((model) => {
    const name = modelDisplayName(model);
    const key = modelKey(model);
    const state = modelState(model);
    const place = `${model.remote === true ? "Remote." : "On this machine."}${model.vision === true ? " Reads pictures." : ""}`;
    return {
      value: key,
      // Two entries of the config can use one model; then the name tells them apart.
      name: models.some((other) => other !== model && modelDisplayName(other) === name) ? `${name} (${key.replace(ENTRY_PREFIX, "")})` : name,
      ...(modelFullName(model).length > 0 && modelFullName(model) !== modelDisplayName(model) ? { full: modelFullName(model) } : {}),
      note: state.length > 0 ? `${place} ${state[0]?.toUpperCase()}${state.slice(1)}.` : place,
    };
  });
}

/**
 * pictureBlock says why the pictures in the box cannot go to the chosen model,
 * with a model that can read them; null when they can.
 */
export function pictureBlock(
  models: readonly ModelInfo[],
  selected: ModelInfo | null,
): { readonly text: string; readonly use: { readonly value: string; readonly name: string } | null } | null {
  if (selected === null || selected.vision === true) {
    return null;
  }
  const able = models.filter((model) => model.vision === true);
  const other = able.find(modelIsUp) ?? able[0];
  const use = other === undefined ? undefined : modelChoices(models)[models.indexOf(other)];
  const text = `${modelDisplayName(selected)} cannot read pictures`;
  return use === undefined ? { text: `${text}. Set vision for a model in Settings.`, use: null } : { text, use: { value: use.value, name: use.name } };
}

export interface FolderRef {
  readonly name: string;
  readonly path: string;
}

/** The entry that opens the folder picker; no path is empty. */
export const OTHER_FOLDER = "";

/** So many folders at most; every other one is behind "Open another folder". */
const FOLDERS_SHOWN = 8;

/** folderChoices are the entries of the folder menu: the chosen one, the recent ones, then another one. */
export function folderChoices(current: FolderRef | null, recent: readonly FolderRef[], home = ""): readonly MenuChoice<string>[] {
  const known = recent.slice(0, FOLDERS_SHOWN);
  const folders = current !== null && !known.some((folder) => folder.path === current.path) ? [current, ...known.slice(0, FOLDERS_SHOWN - 1)] : known;
  return [
    ...folders.map((folder) => ({ value: folder.path, name: folder.name, note: homePath(folder.path, home) })),
    { value: OTHER_FOLDER, name: "Open another folder", note: "Any folder on this machine." },
  ];
}
