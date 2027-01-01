// The message box: the text, with commands (/) and files (@), and the menus
// for the folder, the flow, the effort and the model.
import * as React from "react";

import { lookupCommand, paletteEntries, parseSlashInput, readCommandInfo } from "../commands";
import type { PaletteEntry } from "../commands";
import {
  FLOW_NAMES,
  OTHER_FOLDER,
  contextPercent,
  flowChoices,
  folderChoices,
  boxModel,
  goneBlock,
  modelChoices,
  modelKey,
  modelPlace,
  modelState,
  noSandboxLine,
  pictureBlock,
  placeholderFor,
} from "../composer";
import type { FolderRef } from "../composer";
import { DEFAULT_EFFORT, EFFORT_PRESETS, effortLabel, effortNote } from "../effort";
import type { EffortPreset } from "../effort";
import { cx, modelDisplayName, modelFullName } from "../format";
import type { AgentFlow } from "../home";
import { IconClose, IconFile, IconFolder, IconPicture } from "../icons";
import { applyMention, mentionAt, mentionFiles, readMentions } from "../mention";
import type { MentionEntry, MentionList, MentionToken } from "../mention";
import { PICK_TEXT_NEEDED } from "../pick";
import type { Picked } from "../pick";
import { MAX_PICTURES, PICTURE_TYPES, TEXT_NEEDED, TOO_MANY, pastesFiles, readPicture } from "../pictures";
import type { Picture } from "../pictures";
import { MENTION_TEXT_NEEDED, mentionMessage } from "../quote";
import type { Mention } from "../quote";
import type { ApprovalPolicy, Bootstrap, CommandInfo, ModelInfo } from "../types";
import { isNewOwner, keepUnsent, keepUnsentPictures, readUnsent, readUnsentPictures } from "../unsent";
import { SUB_AGENTS_MODES, subAgentsNote } from "../subAgents";
import type { SubAgentsMode } from "../subAgents";
import { MenuButton, MenuOptions, MenuSwitch } from "./Menu";
import { MentionCard } from "./MentionCard";
import { PickCard } from "./PickCard";
import type { PickLevels } from "./PickCard";
import { PictureImage } from "./Pictures";
import { toast } from "./Toast";
import "../styles/composer.css";

/** ComposerDraft puts text back into the composer; a new nonce applies it. */
export interface ComposerDraft {
  readonly text: string;
  readonly pictures?: readonly Picture[];
  readonly nonce: number;
}

/**
 * applyComposerDraft applies a draft the page hands the composer (0.7.1 A11).
 * A non-empty draft restores the text of a failed send into an empty composer
 * and remembers it; an empty draft (Retry sent it) clears the composer only
 * while it still holds that restored text, so words typed since then stay.
 */
export function applyComposerDraft(
  current: string,
  draft: ComposerDraft,
  restored: string | null,
): { readonly text: string; readonly restored: string | null } {
  if (draft.text.length > 0) {
    return current.trim().length === 0 ? { text: draft.text, restored: draft.text } : { text: current, restored: null };
  }
  return { text: restored !== null && current === restored ? "" : current, restored: null };
}

/** ComposerFolder is where a new session works; only Home asks for it. */
export interface ComposerFolder {
  readonly current: FolderRef | null;
  readonly recent: readonly FolderRef[];
  /** The home folder, so that a path is short. */
  readonly home?: string;
  readonly onPick: (path: string) => void;
  readonly onBrowse: () => void;
}

/** ComposerTeam makes the box the one of a team: a lead has its model and limits from the card. */
export interface ComposerTeam {
  /** What the box is for, read out. */
  readonly label: string;
  /** The choice of the team, only on the start screen. */
  readonly menu?: React.ReactNode;
  /** What stands at the right side, such as "Up to $5". */
  readonly note?: string;
  /** The first message has a button with a word. */
  readonly start?: boolean;
}

/** ContextRing says how full the context of the session is. */
function ContextRing({ percent }: { readonly percent: number }): React.ReactElement {
  return (
    <span className="composer__context" role="img" aria-label={`${percent} percent of the context is used`}>
      <svg aria-hidden="true" width="14" height="14" viewBox="0 0 14 14" fill="none" stroke="currentColor" strokeWidth="2.4">
        <circle cx="7" cy="7" r="5.4" opacity="0.3" />
        <circle cx="7" cy="7" r="5.4" pathLength="100" strokeDasharray={`${percent} 100`} transform="rotate(-90 7 7)" />
      </svg>
      {percent}%
    </span>
  );
}

/** MentionMenu lists the workspace files and folders an "@" token can name. */
export function MentionMenu({
  entries,
  active,
  capped,
  onPick,
}: {
  readonly entries: readonly MentionEntry[];
  readonly active: number;
  readonly capped: boolean;
  readonly onPick: (entry: MentionEntry) => void;
}): React.ReactElement {
  return (
    <ul className="slash-palette mention-menu" role="listbox" aria-label="Files">
      {entries.map((entry, index) => {
        const activeEntry = index === active;
        return (
          <li key={entry.path}>
            <button
              type="button"
              role="option"
              aria-selected={activeEntry}
              className={cx("slash-palette__item", activeEntry && "slash-palette__item--active")}
              title={entry.path}
              onMouseDown={(event: React.MouseEvent<HTMLButtonElement>) => {
                event.preventDefault();
                onPick(entry);
              }}
            >
              <span className="mention-menu__icon" aria-hidden="true">
                {entry.dir ? <IconFolder size={13} /> : <IconFile size={13} />}
              </span>
              <code>{entry.path}</code>
              {entry.dir ? <span className="slash-palette__description">folder</span> : null}
              {entry.sensitive ? <span className="tag tag--warn">sensitive</span> : null}
            </button>
          </li>
        );
      })}
      {capped ? <li className="mention-menu__more">More files here: keep typing to narrow the list.</li> : null}
    </ul>
  );
}

/** mentionKey names one completion request, so a late answer is never shown for a newer token. */
function mentionKey(workspace: string, query: string): string {
  return `${workspace}\n${query}`;
}

export function Composer({
  bootstrap,
  models,
  disabled,
  active,
  stopping,
  approvalMode,
  commands,
  onApprovalChange,
  effort,
  onEffortChange,
  onSend,
  onStop,
  onRunCommand,
  onTerminalCommand,
  onUnknownCommand,
  initialText = "",
  draft,
  mentionWorkspace = null,
  listMentions,
  onOpenMention,
  placeholder,
  chosen = null,
  onChoose,
  starter,
  flow = null,
  flowSaving = false,
  onFlowChange,
  subAgents = null,
  onSubAgentsChange,
  folder,
  chat = false,
  context = null,
  noSandbox = "",
  sandboxWhy = "",
  sandboxFix = "",
  autoFocus = false,
  owner = "",
  takesPictures = true,
  initialPictures = [],
  picked = null,
  pickLevels = null,
  onRemovePick,
  mentions = [],
  onMentions,
  team = null,
  storage = null,
}: {
  readonly bootstrap: Bootstrap;
  readonly models?: readonly ModelInfo[];
  readonly disabled: boolean;
  readonly active: boolean;
  readonly stopping: boolean;
  readonly approvalMode: ApprovalPolicy;
  readonly commands?: readonly CommandInfo[];
  readonly onApprovalChange: (mode: ApprovalPolicy) => void;
  readonly effort?: EffortPreset;
  readonly onEffortChange?: (effort: EffortPreset) => void;
  readonly onSend: (text: string, model: string, pictures?: readonly Picture[]) => void;
  readonly onStop: () => void;
  readonly onRunCommand?: (name: string, args: readonly string[]) => void;
  readonly onTerminalCommand?: (command: CommandInfo) => void;
  readonly onUnknownCommand?: (name: string) => void;
  /** Testable initial draft; the page always starts empty. */
  readonly initialText?: string;
  /** 0.7.1 A11: a failed send puts its text back (applied once per nonce). */
  readonly draft?: ComposerDraft;
  /** "@" completion: the session's folder (null before one is chosen). */
  readonly mentionWorkspace?: string | null;
  readonly listMentions?: (workspace: string, query: string) => Promise<unknown>;
  /** Opens a file picked with @ in the right panel. */
  readonly onOpenMention?: (path: string) => void;
  /** Without it the box says what it takes now. */
  readonly placeholder?: string;
  /** The chosen model; the page holds it, because the box moves between two places. */
  readonly chosen?: string | null;
  readonly onChoose?: (model: string) => void;
  /** A starter of the home page: it goes into the box and nothing is sent. */
  readonly starter?: ComposerDraft;
  /** How a turn works; null when the server does not say it. */
  readonly flow?: AgentFlow | null;
  readonly flowSaving?: boolean;
  readonly onFlowChange?: (flow: AgentFlow) => void;
  /** When the turns of this session may use sub-agents; null when the server does not say it. */
  readonly subAgents?: SubAgentsMode | null;
  readonly onSubAgentsChange?: (mode: SubAgentsMode) => void;
  /** Only on Home. Without a current folder Send asks for one and keeps the text. */
  readonly folder?: ComposerFolder;
  /** A chat without a folder: no flow, no ordinary questions, no files. */
  readonly chat?: boolean;
  /** What the last call used of the model's context; null when it is not known. */
  readonly context?: { readonly used: number; readonly window: number } | null;
  /** The badge text of the server for a machine without the sandbox, else "". */
  readonly noSandbox?: string;
  /** Why, and what the user can do about it. */
  readonly sandboxWhy?: string;
  readonly sandboxFix?: string;
  /** The cursor is in the box when it appears. */
  readonly autoFocus?: boolean;
  /** The session of the box: its pictures never go into another one. */
  readonly owner?: string;
  /** A message to an agent has no pictures. */
  readonly takesPictures?: boolean;
  /** Testable initial pictures; the page always starts without any. */
  readonly initialPictures?: readonly Picture[];
  /** The element of the running app that goes with the next message. The page holds it. */
  readonly picked?: Picked | null;
  /** What is around it, while the app is shown. */
  readonly pickLevels?: PickLevels | null;
  readonly onRemovePick?: () => void;
  /** Marked parts of answers that go with the next message. */
  readonly mentions?: readonly Mention[];
  readonly onMentions?: (next: readonly Mention[]) => void;
  readonly team?: ComposerTeam | null;
  /** Keeps what is not sent, apart for each owner. */
  readonly storage?: Pick<Storage, "getItem" | "setItem" | "removeItem"> | null;
}): React.ReactElement {
  const listed = models ?? bootstrap.models;
  const displayModels = (Array.isArray(listed) ? listed : []).filter(
    (option): option is ModelInfo => option !== null && typeof option === "object",
  );
  const [text, setText] = React.useState(() => (initialText.length > 0 ? initialText : readUnsent(storage, owner)));
  // The first message makes the conversation: what is typed right after it goes along.
  const sentHere = React.useRef(false);
  // The first message can replace this box at once, before an effect runs.
  const emptyBox = (): void => {
    sentHere.current = true;
    setText("");
    keepUnsent(storage, owner, "");
  };
  const [pictures, setPictures] = React.useState<readonly Picture[]>(initialPictures);
  /** So many files are being read. */
  const [reading, setReading] = React.useState(0);
  const [pictureNote, setPictureNote] = React.useState("");
  const [dropping, setDropping] = React.useState(false);
  const fileInput = React.useRef<HTMLInputElement | null>(null);
  const ownerRef = React.useRef(owner);
  const picturesRef = React.useRef(pictures);
  picturesRef.current = pictures;
  const readBack = (): void => {
    if (storage === null) {
      return;
    }
    void readUnsentPictures(owner).then((kept) => {
      if (kept.length > 0 && ownerRef.current === owner && picturesRef.current.length === 0) {
        setPictures(kept);
      }
    });
  };
  React.useEffect(() => {
    if (ownerRef.current === owner) {
      keepUnsent(storage, owner, text);
      return;
    }
    const begun = sentHere.current && isNewOwner(ownerRef.current);
    if (begun) {
      keepUnsent(storage, ownerRef.current, "");
      keepUnsent(storage, owner, text);
      sentHere.current = isNewOwner(owner);
    } else {
      sentHere.current = false;
      setText(readUnsent(storage, owner));
    }
    ownerRef.current = owner;
    setPictures([]);
    setPictureNote("");
    readBack();
  }, [storage, owner, text]);
  React.useEffect(readBack, []);
  const changePictures = (next: readonly Picture[]): void => {
    setPictures(next);
    if (storage !== null) {
      void keepUnsentPictures(owner, next);
    }
  };
  const restoredPictures = React.useRef<readonly Picture[] | null>(null);
  const draftNonce = draft?.nonce ?? 0;
  const draftText = draft?.text ?? "";
  const textRef = React.useRef(text);
  textRef.current = text;
  const restoredRef = React.useRef<string | null>(null);
  React.useEffect(() => {
    if (draftNonce === 0) {
      return;
    }
    const next = applyComposerDraft(textRef.current, { text: draftText, nonce: draftNonce }, restoredRef.current);
    restoredRef.current = next.restored;
    if (next.text !== textRef.current) {
      setText(next.text);
    }
    // The pictures of a failed send come back in the same way as its text.
    const back = draftText.length > 0 ? (draft?.pictures ?? []) : [];
    const before = restoredPictures.current;
    restoredPictures.current = back;
    setPictures((current) => (current.length === 0 || current === before ? back : current));
  }, [draftNonce, draftText]);
  const starterRef = React.useRef<string | null>(null);
  React.useEffect(() => {
    if (starter === undefined || starter.nonce === 0) {
      return;
    }
    const current = textRef.current;
    // Words of the user stay; an untouched starter is replaced by the next one.
    // A box that is drawn again has the starter already.
    const next = current.trim().length === 0 || current === starterRef.current ? starter.text : current.includes(starter.text) ? current : `${current}\n${starter.text}`;
    starterRef.current = next;
    setText(next);
    textareaRef.current?.focus();
  }, [starter?.nonce]);
  const [ownModel, setOwnModel] = React.useState<string | null>(null);
  const { model: selectedModel, gone } = boxModel(displayModels, chosen ?? ownModel);
  const model = selectedModel !== null ? modelKey(selectedModel) : (chosen ?? ownModel ?? "");
  const setModel = (name: string): void => {
    setOwnModel(name);
    onChoose?.(name);
  };
  const shownPictures = takesPictures ? pictures : [];
  const blocked = team !== null ? null : goneBlock(displayModels, gone) ?? (shownPictures.length > 0 ? pictureBlock(displayModels, selectedModel) : null);
  const addFiles = (files: readonly File[]): void => {
    const taken = files.slice(0, Math.max(0, MAX_PICTURES - pictures.length - reading));
    setPictureNote(files.length > taken.length ? TOO_MANY : "");
    if (taken.length === 0) {
      return;
    }
    setReading((count) => count + taken.length);
    void Promise.allSettled(taken.map(readPicture)).then((results) => {
      setReading((count) => count - taken.length);
      if (ownerRef.current !== owner) {
        return;
      }
      const read = results.flatMap((result) => (result.status === "fulfilled" ? [result.value] : []));
      if (read.length > 0) {
        changePictures([...picturesRef.current, ...read].slice(0, MAX_PICTURES));
      }
      const failed = results.find((result) => result.status === "rejected");
      if (failed !== undefined) {
        setPictureNote(failed.reason instanceof Error ? failed.reason.message : String(failed.reason));
      }
    });
  };
  const notUp = selectedModel === null ? "" : modelState(selectedModel);
  const [paletteIndex, setPaletteIndex] = React.useState(0);
  const [paletteHidden, setPaletteHidden] = React.useState(false);
  const textareaRef = React.useRef<HTMLTextAreaElement | null>(null);
  // The box moves when the first message leaves Home, or a folder is picked: the keyboard goes with it.
  React.useEffect(() => {
    // The arrows of the switch between Chat and Code go on from there.
    if (document.activeElement?.closest(".side-switch") != null) {
      return;
    }
    if (autoFocus || (document.activeElement === document.body && navigator.userActivation?.hasBeenActive === true)) {
      textareaRef.current?.focus();
    }
  }, []);
  const serverCommands: readonly CommandInfo[] = [];
  for (const raw of Array.isArray(commands) ? commands : []) {
    const command = readCommandInfo(raw);
    if (command !== null) {
      (serverCommands as CommandInfo[]).push(command);
    }
  }
  const suggestions = paletteEntries(serverCommands, text, paletteHidden);
  const selected = suggestions.length > 0 ? suggestions[Math.min(paletteIndex, suggestions.length - 1)] : undefined;
  React.useEffect(() => {
    setPaletteIndex(0);
  }, [text]);
  // "@" completion. The slash palette keeps priority; the menu follows the
  // cursor, so it opens on an @ token anywhere in the text.
  const [cursor, setCursor] = React.useState((initialText ?? "").length);
  const [mentionHidden, setMentionHidden] = React.useState(false);
  const [mentionIndex, setMentionIndex] = React.useState(0);
  const [mentionList, setMentionList] = React.useState<{ readonly key: string; readonly list: MentionList } | null>(null);
  const pendingCursorRef = React.useRef<number | null>(null);
  const workspace = typeof mentionWorkspace === "string" && mentionWorkspace.length > 0 ? mentionWorkspace : null;
  const token: MentionToken | null =
    suggestions.length === 0 && workspace !== null && listMentions !== undefined && !disabled ? mentionAt(text, cursor) : null;
  const tokenQuery = token?.query ?? null;
  React.useEffect(() => {
    if (tokenQuery === null || workspace === null || listMentions === undefined) {
      return;
    }
    let current = true;
    const key = mentionKey(workspace, tokenQuery);
    listMentions(workspace, tokenQuery)
      .then((body) => {
        if (current) {
          setMentionList({ key, list: readMentions(body) ?? { entries: [], capped: false } });
        }
      })
      .catch(() => {
        if (current) {
          setMentionList({ key, list: { entries: [], capped: false } });
        }
      });
    return () => {
      current = false;
    };
  }, [tokenQuery, workspace, listMentions]);
  React.useEffect(() => {
    setMentionIndex(0);
  }, [tokenQuery]);
  React.useEffect(() => {
    const next = pendingCursorRef.current;
    const area = textareaRef.current;
    if (next !== null && area !== null) {
      pendingCursorRef.current = null;
      area.setSelectionRange(next, next);
    }
  }, [text]);
  // While the answer for a longer prefix loads, the last list narrowed to the
  // new prefix keeps the menu steady (the server matches the same prefix).
  const mentionEntries: readonly MentionEntry[] =
    token === null || mentionHidden || mentionList === null
      ? []
      : mentionList.key === mentionKey(workspace ?? "", token.query)
        ? mentionList.list.entries
        : mentionList.list.entries.filter((entry) => entry.path.startsWith(token.query));
  const mentionCapped = mentionEntries.length > 0 && mentionList !== null && mentionList.list.capped;
  const activeMention = mentionEntries.length > 0 ? Math.min(mentionIndex, mentionEntries.length - 1) : 0;
  // The pick is there to write about, so the cursor goes to the text. Only Send
  // sends it.
  React.useEffect(() => {
    if (picked !== null) {
      setPictureNote("");
      textareaRef.current?.focus();
    }
  }, [picked]);
  const mentioned = React.useRef(mentions.length);
  React.useEffect(() => {
    if (mentions.length > mentioned.current) {
      setPictureNote("");
      textareaRef.current?.focus();
    }
    mentioned.current = mentions.length;
  }, [mentions.length]);
  const pickMention = (entry: MentionEntry): void => {
    if (token === null) {
      return;
    }
    const next = applyMention(text, token, entry);
    pendingCursorRef.current = next.cursor;
    setText(next.text);
    setCursor(next.cursor);
    setMentionHidden(false);
    textareaRef.current?.focus();
  };
  const pickedFiles = mentionFiles(text);
  const trackCursor = (area: HTMLTextAreaElement): void => {
    setCursor(area.selectionStart ?? area.value.length);
  };
  const complete = (entry: PaletteEntry): void => {
    setText(`${entry.name} `);
    setPaletteHidden(true);
    textareaRef.current?.focus();
  };
  const [folderOpen, setFolderOpen] = React.useState(false);
  // Send opened the folder menu: after the choice the cursor goes back to the text.
  const sendWaits = React.useRef(false);
  const submit = (): void => {
    const trimmed = text.trim();
    if (disabled || blocked !== null || reading > 0) {
      return;
    }
    const whole = mentionMessage(mentions, trimmed);
    if (whole.length === 0) {
      setPictureNote(shownPictures.length > 0 ? TEXT_NEEDED : picked !== null ? PICK_TEXT_NEEDED : mentions.length > 0 ? MENTION_TEXT_NEEDED : "");
      textareaRef.current?.focus();
      return;
    }
    if (!chat && folder !== undefined && folder.current === null) {
      sendWaits.current = true;
      setFolderOpen(true);
      return;
    }
    // With the commands API present, a slash input is a command invocation,
    // never a model prompt; without it the old send behaviour is kept.
    if (serverCommands.length > 0 && trimmed.startsWith("/")) {
      const parsed = parseSlashInput(trimmed);
      if (parsed === null) {
        setPaletteHidden(false);
        return;
      }
      const command = lookupCommand(serverCommands, parsed.name);
      emptyBox();
      setPaletteHidden(false);
      if (command === null) {
        onUnknownCommand?.(parsed.name);
        return;
      }
      if (!command.runnable || command.class === "interactive" || command.class === "terminal_only") {
        onTerminalCommand?.(command);
        return;
      }
      onRunCommand?.(command.name, parsed.args);
      textareaRef.current?.focus();
      return;
    }
    if (shownPictures.length > 0) {
      onSend(whole, model, shownPictures);
      changePictures([]);
    } else {
      onSend(whole, model);
    }
    if (mentions.length > 0) {
      onMentions?.([]);
    }
    setPictureNote("");
    emptyBox();
    setPaletteHidden(false);
  };
  // The setting is the old one until the server has answered; the button shows the choice.
  const [askedFlow, setAskedFlow] = React.useState<AgentFlow | null>(null);
  const flowNow = flowSaving && askedFlow !== null ? askedFlow : flow;
  const sandboxLine = noSandboxLine(noSandbox, sandboxWhy);
  // Without the sandbox a turn asks for a plan, also when the setting is Try first.
  const shownFlow = flowNow !== null && onFlowChange !== undefined ? (sandboxLine.length > 0 ? "plan_first" : flowNow) : null;
  const skips = approvalMode === "all_safe";
  const skipSwitch = (
    <MenuSwitch
      name="Skip the ordinary questions"
      note="Files that run code still ask. With the sandbox, the network and your machine do too."
      on={skips}
      disabled={disabled}
      onChange={(on) => onApprovalChange(on ? "all_safe" : "ask")}
    />
  );
  const agentsRow =
    subAgents !== null && onSubAgentsChange !== undefined ? (
      <MenuOptions
        name="Sub-agents"
        note={subAgentsNote(subAgents, effort === "low")}
        value={subAgents}
        choices={SUB_AGENTS_MODES.map(({ mode, name }) => ({ value: mode, name }))}
        disabled={disabled}
        onPick={onSubAgentsChange}
      />
    ) : null;
  const usedContext = contextPercent(context);
  return (
    <>
      {sandboxLine.length > 0 ? (
        <p className="composer-line" role="status">
          <span className="composer-line__mark" aria-hidden="true">
            !
          </span>
          <span className="composer-line__text">
            {sandboxLine}
            {sandboxFix.length > 0 ? <span className="composer-line__fix">To fix it: {sandboxFix}</span> : null}
          </span>
        </p>
      ) : null}
      {blocked !== null ? (
        <p className="composer-line composer-line--action" role="status">
          <span className="composer-line__mark" aria-hidden="true">
            !
          </span>
          {blocked.text}
          {blocked.use !== null ? (
            <button
              type="button"
              className="button button--small"
              onClick={() => {
                setModel(blocked.use?.value ?? model);
                textareaRef.current?.focus();
              }}
            >
              Use {blocked.use.name}
            </button>
          ) : null}
        </p>
      ) : null}
      {pictureNote.length > 0 ? (
        <p className="composer-line" role="alert">
          <span className="composer-line__mark" aria-hidden="true">
            !
          </span>
          {pictureNote}
        </p>
      ) : null}
      <div
        className={cx("composer", dropping && "composer--drop")}
        onDragOver={(event: React.DragEvent<HTMLDivElement>) => {
          if (takesPictures && event.dataTransfer.types.includes("Files")) {
            // Without this the browser would open the file in place of the page.
            event.preventDefault();
            event.dataTransfer.dropEffect = disabled ? "none" : "copy";
            setDropping(!disabled);
          }
        }}
        onDragLeave={(event: React.DragEvent<HTMLDivElement>) => {
          if (!event.currentTarget.contains(event.relatedTarget as Node | null)) {
            setDropping(false);
          }
        }}
        onDrop={(event: React.DragEvent<HTMLDivElement>) => {
          setDropping(false);
          if (takesPictures && event.dataTransfer.types.includes("Files")) {
            event.preventDefault();
            if (!disabled) {
              addFiles([...event.dataTransfer.files]);
              textareaRef.current?.focus();
            }
          }
        }}
      >
        {dropping ? (
          <p className="composer__drop" aria-hidden="true">
            Let go to add it to your message
          </p>
        ) : null}
        <label className="sr-only" htmlFor="composer-text">
          {team?.label ?? "Ask Konsolai"}
        </label>
        {suggestions.length > 0 ? (
          <ul className="slash-palette" role="listbox" aria-label="Slash commands">
            {suggestions.map((entry, index) => {
              const activeEntry = index === paletteIndex;
              return (
                <li key={entry.name}>
                  <button
                    type="button"
                    role="option"
                    aria-selected={activeEntry}
                    aria-disabled={entry.terminalOnly ? true : undefined}
                    disabled={entry.terminalOnly}
                    className={cx(
                      "slash-palette__item",
                      activeEntry && "slash-palette__item--active",
                      entry.terminalOnly && "slash-palette__item--disabled",
                    )}
                    title={entry.usage.length > 0 ? `${entry.name} ${entry.usage}` : entry.name}
                    onMouseDown={(event: React.MouseEvent<HTMLButtonElement>) => {
                      event.preventDefault();
                      if (!entry.terminalOnly) {
                        complete(entry);
                      }
                    }}
                  >
                    <code>{entry.name}</code>
                    {entry.usage.length > 0 ? <span className="slash-palette__usage">{entry.usage}</span> : null}
                    <span className="slash-palette__description">{entry.description}</span>
                    {entry.terminalOnly ? <span className="tag tag--warn">terminal only</span> : null}
                  </button>
                </li>
              );
            })}
          </ul>
        ) : null}
        {mentionEntries.length > 0 ? (
          <MentionMenu entries={mentionEntries} active={activeMention} capped={mentionCapped} onPick={pickMention} />
        ) : null}
        {picked !== null ? (
          <PickCard
            picked={picked}
            levels={pickLevels}
            onRemove={() => {
              setPictureNote("");
              onRemovePick?.();
              textareaRef.current?.focus();
            }}
          />
        ) : null}
        {mentions.map((mention, at) => (
          <MentionCard
            key={`${at} ${mention.quote}`}
            mention={mention}
            onRemove={() => {
              setPictureNote("");
              onMentions?.(mentions.filter((_, index) => index !== at));
              textareaRef.current?.focus();
            }}
          />
        ))}
        {shownPictures.length > 0 ? (
          <ul className="composer__pictures" aria-label="Pictures">
            {shownPictures.map((picture, index) => (
              <li key={`${index}-${picture.name}`}>
                <PictureImage picture={picture} className="picture-thumb" />
                <button
                  type="button"
                  className="composer__remove"
                  aria-label={`Remove ${picture.name}`}
                  title="Remove"
                  onClick={() => {
                    const from = owner;
                    changePictures(pictures.filter((other) => other !== picture));
                    setPictureNote("");
                    toast(`${picture.name} removed`, () => {
                      const now = picturesRef.current;
                      if (ownerRef.current === from && now.length < MAX_PICTURES && !now.includes(picture)) {
                        changePictures([...now.slice(0, index), picture, ...now.slice(index)]);
                      }
                    });
                    textareaRef.current?.focus();
                  }}
                >
                  <IconClose size={12} />
                </button>
              </li>
            ))}
          </ul>
        ) : null}
        {onOpenMention !== undefined && pickedFiles.length > 0 ? (
          <div className="composer__mentions" aria-label="Attached files" role="group">
            {pickedFiles.map((path) => (
              <button
                key={path}
                type="button"
                className="mention-chip"
                title={`Open ${path}`}
                onClick={() => {
                  onOpenMention(path);
                }}
              >
                <IconFile size={13} />
                <span className="mention-chip__path">{path}</span>
              </button>
            ))}
          </div>
        ) : null}
        <textarea
          id="composer-text"
          ref={textareaRef}
          className="composer__text"
          rows={1}
          value={text}
          placeholder={placeholder ?? placeholderFor({ home: folder !== undefined, chat, active, disabled })}
          title={`/ for commands, ${chat ? "" : "@ for files, "}Enter sends, Shift+Enter makes a new line`}
          onChange={(event: React.ChangeEvent<HTMLTextAreaElement>) => {
            setText(event.target.value);
            setPaletteHidden(false);
            setMentionHidden(false);
            trackCursor(event.target);
          }}
          onSelect={(event: React.FormEvent<HTMLTextAreaElement>) => {
            trackCursor(event.currentTarget);
          }}
          onPaste={(event: React.ClipboardEvent<HTMLTextAreaElement>) => {
            if (takesPictures && pastesFiles(event.clipboardData.types)) {
              event.preventDefault();
              addFiles([...event.clipboardData.files]);
            }
          }}
          aria-autocomplete="list"
          onKeyDown={(event: React.KeyboardEvent<HTMLTextAreaElement>) => {
            // This Enter or Esc belongs to a word that is still being put together.
            if (event.nativeEvent.isComposing || event.nativeEvent.keyCode === 229) {
              return;
            }
            if (mentionEntries.length > 0) {
              if (event.key === "ArrowDown") {
                event.preventDefault();
                setMentionIndex((activeMention + 1) % mentionEntries.length);
                return;
              }
              if (event.key === "ArrowUp") {
                event.preventDefault();
                setMentionIndex((activeMention - 1 + mentionEntries.length) % mentionEntries.length);
                return;
              }
              if (event.key === "Tab" || (event.key === "Enter" && !event.shiftKey)) {
                event.preventDefault();
                const entry = mentionEntries[activeMention];
                if (entry !== undefined) {
                  pickMention(entry);
                }
                return;
              }
              if (event.key === "Escape") {
                event.preventDefault();
                event.stopPropagation();
                setMentionHidden(true);
                return;
              }
            }
            if (suggestions.length > 0) {
              if (event.key === "ArrowDown") {
                event.preventDefault();
                setPaletteIndex((index) => (index + 1) % suggestions.length);
                return;
              }
              if (event.key === "ArrowUp") {
                event.preventDefault();
                setPaletteIndex((index) => (index - 1 + suggestions.length) % suggestions.length);
                return;
              }
              if (event.key === "Tab" || (event.key === "Enter" && !event.shiftKey)) {
                event.preventDefault();
                if (selected === undefined) {
                  return;
                }
                if (selected.terminalOnly) {
                  if (event.key === "Enter" && selected.command !== null) {
                    onTerminalCommand?.(selected.command);
                  }
                  return;
                }
                complete(selected);
                return;
              }
              if (event.key === "Escape") {
                event.preventDefault();
                event.stopPropagation();
                setPaletteHidden(true);
                return;
              }
            }
            if (event.key === "Enter" && !event.shiftKey) {
              event.preventDefault();
              submit();
            }
          }}
          disabled={disabled}
        />
        <div className="composer__tools">
          {takesPictures ? (
            <>
              <input
                ref={fileInput}
                type="file"
                accept={PICTURE_TYPES}
                multiple
                className="composer__file"
                onChange={(event: React.ChangeEvent<HTMLInputElement>) => {
                  addFiles([...(event.target.files ?? [])]);
                  // The same file can be chosen again.
                  event.target.value = "";
                  textareaRef.current?.focus();
                }}
              />
              <button
                type="button"
                className="composer__picture"
                aria-label="Add a picture"
                title="Add a picture"
                disabled={disabled}
                onClick={() => fileInput.current?.click()}
              >
                <IconPicture />
              </button>
            </>
          ) : null}
          {team?.menu}
          {team !== null || (chat && folder === undefined) ? null : (
            <div className={cx("composer__fold", chat && "composer__fold--closed")}>
              <div className="composer__fold-in">
                {folder !== undefined ? (
                  <MenuButton
                    label="Folder"
                    text={folder.current?.name ?? "Choose a folder"}
                    icon={<IconFolder size={16} />}
                    value={folder.current?.path ?? null}
                    choices={folderChoices(folder.current, folder.recent, folder.home)}
                    accent={folder.current === null}
                    open={folderOpen}
                    onOpenChange={(open) => {
                      sendWaits.current = sendWaits.current && !open;
                      setFolderOpen(open);
                    }}
                    onPick={(path) => {
                      if (path === OTHER_FOLDER) {
                        folder.onBrowse();
                        return;
                      }
                      folder.onPick(path);
                      if (sendWaits.current) {
                        textareaRef.current?.focus();
                      }
                    }}
                  />
                ) : null}
                {shownFlow !== null ? (
                  <MenuButton
                    label="How it works"
                    text={FLOW_NAMES[shownFlow]}
                    detail={skips ? "ordinary questions are skipped" : ""}
                    value={shownFlow}
                    choices={flowChoices(sandboxLine.length > 0, skips)}
                    onPick={(next) => {
                      if (!flowSaving) {
                        setAskedFlow(next);
                        onFlowChange?.(next);
                      }
                    }}
                  >
                    {agentsRow}
                    {skipSwitch}
                  </MenuButton>
                ) : (
                  <MenuButton label="Ordinary questions" text={skips ? "Don't ask" : "Ask"} value={null} choices={[]} onPick={() => undefined}>
                    {agentsRow}
                    {skipSwitch}
                  </MenuButton>
                )}
              </div>
            </div>
          )}
          {onEffortChange !== undefined && team === null ? (
            <MenuButton
              label="Effort"
              text={`${effortLabel(effort ?? DEFAULT_EFFORT)} effort`}
              value={effort ?? DEFAULT_EFFORT}
              choices={EFFORT_PRESETS.map((preset) => ({ value: preset, name: effortLabel(preset), note: effortNote(preset) }))}
              onPick={onEffortChange}
              disabled={disabled}
            />
          ) : null}
          <span className="composer__end">
            {usedContext !== null ? <ContextRing percent={usedContext} /> : null}
            {team !== null ? (
              (team.note ?? "").length > 0 ? <span className="composer__note">{team.note}</span> : null
            ) : (
            <MenuButton
              label="Model"
              text={selectedModel !== null ? modelDisplayName(selectedModel) : gone.length > 0 ? gone : "No model"}
              {...(selectedModel !== null && modelFullName(selectedModel).length > 0 ? { full: modelFullName(selectedModel) } : {})}
              tail={selectedModel !== null ? modelPlace(selectedModel) : gone.length > 0 ? "not in the settings" : ""}
              warn={gone.length > 0}
              detail={notUp}
              icon={notUp.length > 0 && selectedModel !== null ? <span className={`status-dot status-dot--${selectedModel.status}`} /> : null}
              value={selectedModel === null ? null : modelKey(selectedModel)}
              choices={modelChoices(displayModels)}
              onPick={setModel}
              disabled={disabled || displayModels.length === 0}
              align="right"
            />
            )}
            {/* While a team works a message goes to its lead, so with words in the box it is Send. */}
            {active && (team === null || text.trim().length === 0) ? (
              <button
                type="button"
                className="composer__send composer__send--stop"
                aria-label={stopping ? "Stopping…" : "Stop"}
                title={stopping ? "Stopping…" : "Stop"}
                onClick={onStop}
                disabled={stopping}
                aria-busy={stopping}
              >
                <svg aria-hidden="true" width="12" height="12" viewBox="0 0 12 12">
                  <rect width="12" height="12" rx="2" fill="currentColor" />
                </svg>
              </button>
            ) : (
              <button type="button" className={cx("composer__send", team?.start === true && "composer__send--start")} aria-label={team?.start === true ? "Start" : "Send"} title={team?.start === true ? "Start" : "Send"} disabled={disabled || blocked !== null || reading > 0} onClick={submit}>
                {team?.start === true ? <span>Start</span> : null}
                <svg aria-hidden="true" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
                  <path d="M8 13V3M3.5 7.5 8 3l4.5 4.5" />
                </svg>
              </button>
            )}
          </span>
        </div>
      </div>
    </>
  );
}
