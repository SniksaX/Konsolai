import * as React from "react";
import { ApiClient, ApiError, describeApiError, isApprovalWriteUnsupported, isExpiredQuestionError, isUnsupportedEndpoint } from "./api";
import type { StreamCloseReason, WebClient } from "./api";
import { ChatView } from "./components/ChatView";
import type { DisplayMessage } from "./components/ChatView";
import { ChangesView } from "./components/ChangesView";
import { ErrorBoundary } from "./components/ErrorBoundary";
import { ClearHistoryDialog, DeleteSessionDialog } from "./components/HistoryDialogs";
import { RegenerateDialog } from "./components/RegenerateDialog";
import { RightPanel } from "./components/RightPanel";
import { DEFAULT_EFFORT } from "./effort";
import type { EffortPreset } from "./effort";
import { agentRowView, markAgentRenamed, markAgentStopping, mergeAgents, readAgentRuns } from "./agents";
import { agentTaskRows, readAgentTasks } from "./tasks";
import type { AgentRowView } from "./agents";
import type { LiveAgent } from "./agents";
import { workspaceFetchFile } from "./components/FileView";
import { SettingsPage } from "./components/SettingsPage";
import type { SettingsSection } from "./components/SettingsPage";
import { WorkspacePicker } from "./components/WorkspacePicker";
import { ProjectChooser } from "./components/ProjectChooser";
import { fileResolveInputs } from "./markdown";
import type { ResolvedFileLink } from "./markdown";
import { Sidebar } from "./components/Sidebar";
import { TopBar } from "./components/TopBar";
import type { ViewTab } from "./components/TopBar";
import { TrajectoryView } from "./components/TrajectoryView";
import { ShortcutsOverlay } from "./components/ShortcutsOverlay";
import { BootError, LoadingApp } from "./components/StateViews";
import {
  beginCommandRun,
  failCommandRun,
  finishCommandRun,
  readCommandList,
  readCommandResult,
} from "./commands";
import type { CommandRun } from "./commands";
import type { OptimisticSession } from "./history";
import { selectScopeData } from "./scope";
import type { Scope } from "./scope";
import { copyText } from "./clipboard";
import {
  escAction,
  initialSidebarOpen,
  isOverlayLayout,
  nextDetailsPanelOpen,
  readPanelWidths,
  readSidebarPreference,
  shellClass,
  sidebarOpenForResize,
  SIDEBAR_BREAKPOINT,
  writePanelWidths,
  writeSidebarPreference,
} from "./layout";
import type { PanelWidths, SidebarStorageLike } from "./layout";
import { ResizeHandle } from "./components/ResizeHandle";
import {
  attentionVisual,
  canvasColorResolver,
  resolveAttentionPalette,
  createDingPlayer,
  faviconHref,
  readDingEnabled,
  shouldDing,
  titleWithPrefix,
  writeDingEnabled,
} from "./attention";
import type { AudioContextLike, DingPlayer } from "./attention";
import { nextSelectedSession } from "./selection";
import {
  clearSummaryText,
  findSession,
  mergeOptimisticSession,
  OPTIMISTIC_SESSION_ID,
  optimisticSessionTitle,
  replaceOptimisticSessionId,
  firstSessionId,
  initialSessionId,
  readClearCounts,
  readLastSession,
  readClearMetadata,
  removeSessionFromProjects,
  readRenamedTitle,
  renameSessionInProjects,
  sidebarProjectsFor,
  sessionIdAfterDelete,
  sessionTitleOf,
  validateTitle,
  writeLastSession,
} from "./history";
import { canLoadOlder, prependOlderPage, truncateAfterLastUserPrompt } from "./session";
import { DEFAULT_THEME_NAME, effectiveThemeName, readAppearance, readThemePreference, readThemes, resolveTheme, isLightAppearance, themeVariables } from "./theme";
import {
  basename,
  mergeOpenedFolders,
  newSessionWorkspace,
  projectIdFor,
  readOpenedWorkspace,
  sessionWorkspace,
  projectChoices,
  readOpenedFolders,
  readWorkspaces,
  rememberOpenedFolder,
} from "./workspace";
import {
  configKeyValue,
  probeStatusText,
  readAbout,
  readConfigModels,
  readConfigResponse,
  readProfiles,
  readSecrets,
  reloadModels,
  saveModelAndReload,
  updateConfigValue,
} from "./config";
import {
  approvalForTurn,
  DRAFT_SESSION_KEY,
  isTerminalTurn,
  moveState,
  rememberTerminalTurn,
  removeActiveTurn,
  runningCount,
  runningSessionIds,
  runningTurnViews,
  sameTurnIds,
  sessionKey,
  turnById,
  turnForSession,
  upsertActiveTurn,
  withState,
  workspaceHasRunningTurn,
} from "./turns";
import type { SessionLiveMap } from "./turns";
import { decisionLabel } from "./format";
import { clarifyAnswerLabel } from "./clarify";
import { planApprovedFromLive } from "./plan";
import { buildTurnSummary } from "./turnSummary";
import {
  applyProjectPrefs,
  canNestProject,
  readCollapsedProjects,
  toggleCollapsed,
  writeCollapsedProjects,
  prefPatchForParent,
  prefPatchForRename,
  readProjectPrefs,
  reorderedPaths,
  topLevelOrder,
  upsertProjectPref,
  withProjectOrder,
} from "./projectPrefs";
import type { ProjectPrefsResponse } from "./types";
import { isNoiseNotice } from "./stream";
import { noticesOncePerSession } from "./notices";
import type { NoticeMemory } from "./notices";
import { retryRoute } from "./retry";
import {
  attachActiveTurn,
  beginTurn,
  clearActiveTurn,
  clearQuestion,
  createLiveState,
  markTurnId,
  healPendingQuestion,
  liveTurnCounts,
  readActiveTurn,
  readActiveTurns,
  readRegenerateInfo,
  toolNameByCallID,
  recordAnswer,
  reduceLive,
  setOptimisticUser,
  abandonTurn,
  setReconnecting,
  settleStoredTurn,
  tickLive,
  visibleTrajectory,
  liveAgentTrajectory,
} from "./live";
import type { LiveState } from "./live";
import { isRecord } from "./live";
import type {
  ActiveTurn,
  ApprovalPolicy,
  Bootstrap,
  ClearMetadata,
  ClearScope,
  CommandInfo,
  ConfigModelsResponse,
  ConfigResponse,
  Decision,
  Message,
  ModelInfo,
  ProjectGroup,
  SessionDetail,
  SessionSummary,
  StatusModel,
  AboutResponse,
  ProfileInfo,
  SecretsResponse,
  StatusResponse,
  StreamFrame,
  TrajectoryResponse,
} from "./types";

type BootState =
  | { readonly phase: "loading" }
  | { readonly phase: "error"; readonly message: string }
  | { readonly phase: "ready"; readonly bootstrap: Bootstrap; readonly projects: readonly ProjectGroup[] };

type StreamState = "connecting" | "live" | "idle" | "reconnecting" | "offline";

type WorkspacesLike = ReturnType<typeof readWorkspaces>;

interface BannerAction {
  readonly label: string;
  readonly onClick: () => void;
}

interface Banner {
  readonly message: string;
  readonly actions: readonly BannerAction[];
}

function errorMessage(error: unknown): string {
  if (error instanceof Error && error.message.length > 0) {
    return error.message;
  }
  return "unexpected error";
}

function isTypingTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) {
    return false;
  }
  const tag = target.tagName.toLowerCase();
  return tag === "input" || tag === "textarea" || tag === "select" || target.isContentEditable;
}

function describeError(error: unknown): string {
  if (error instanceof ApiError) {
    // 0.7.1 A11: method, path, status and reason; a network failure says the
    // server could not be reached instead of "Failed to fetch".
    return describeApiError(error);
  }
  return errorMessage(error);
}

function draftSession(): SessionDetail {
  const now = new Date().toISOString();
  return {
    id: "draft",
    title: "New session",
    status: "active",
    created_at: now,
    updated_at: now,
    messages: [],
    actions: [],
    file_changes: [],
  };
}

export function displayMessagesFor(session: SessionDetail | null, optimisticUser: string | null): readonly DisplayMessage[] {
  const messages: DisplayMessage[] = [];
  const stored = session !== null && Array.isArray(session.messages) ? session.messages : [];
  const toolNames = toolNameByCallID(stored);
  for (const message of stored) {
    if (message.role === "tool" && message.tool_call_id !== null && toolNames.get(message.tool_call_id) === "finish") {
      // WEB-24 F12 / Track F: the finish tool reply is now the pairing copy of
      // the real answer (or the interrupted-turn note); the final assistant
      // message carries the summary in full, so rendering the tool reply would
      // show the answer twice. It is never a chat row.
      continue;
    }
    messages.push({
      seq: typeof message.seq === "number" ? message.seq : messages.length + 1,
      role: message.role,
      content: typeof message.content === "string" ? message.content : "",
      html: typeof message.html === "string" && message.html.length > 0 ? message.html : null,
      toolCalls: Array.isArray(message.tool_calls) ? message.tool_calls : null,
      serverTruncated: message.content_truncated === true,
      live: false,
    });
  }
  if (optimisticUser !== null) {
    messages.push({
      seq: Number.MAX_SAFE_INTEGER,
      role: "user",
      content: optimisticUser,
      html: null,
      toolCalls: null,
      live: true,
    });
  }
  return messages;
}

const EMPTY_LIVE: LiveState = createLiveState(0);

/** readConfigValueSafely narrows a POST /api/config response value. */
function readConfigValueSafely(value: unknown): string | number | boolean | readonly string[] | undefined {
  if (typeof value === "string" || typeof value === "number" || typeof value === "boolean") {
    return value;
  }
  if (Array.isArray(value)) {
    return value.filter((entry): entry is string => typeof entry === "string");
  }
  return undefined;
}

/** sidebarStorage is the page-local storage used only for UI preferences. */
function sidebarStorage(): SidebarStorageLike | null {
  if (typeof window === "undefined") {
    return null;
  }
  try {
    return window.localStorage;
  } catch {
    return null;
  }
}

/** safeSessionStorage is window.sessionStorage, or null where reading it throws. */
function safeSessionStorage(): Storage | null {
  if (typeof window === "undefined") {
    return null;
  }
  try {
    return window.sessionStorage;
  } catch {
    return null;
  }
}

/** safeLocalStorage is window.localStorage, or null where reading it throws. */
function safeLocalStorage(): Storage | null {
  if (typeof window === "undefined") {
    return null;
  }
  try {
    return window.localStorage;
  } catch {
    return null;
  }
}

export function App(): React.ReactElement {
  const [retryKey, setRetryKey] = React.useState(0);
  const [client, setClient] = React.useState<WebClient | null>(null);
  const [boot, setBoot] = React.useState<BootState>({ phase: "loading" });
  const [search, setSearch] = React.useState("");
  const [selectedId, setSelectedId] = React.useState<string | null>(null);
  // WEB-24 F6: the sidebar/top-bar row of a brand-new session before the server
  // has created it; replaced by the real id once POST /api/turns returns.
  const [optimisticSession, setOptimisticSession] = React.useState<OptimisticSession | null>(null);
  // WEB-24 F10: the top-bar menu (Settings entry) and WEB-24 F1: the one
  // right-hand Details panel shared by the top bar and the sidebar Running.
  const [menuOpen, setMenuOpen] = React.useState(false);
  // WEB-24 F4: project display preferences (tolerant when the route is absent).
  const [projectPrefs, setProjectPrefs] = React.useState<ProjectPrefsResponse | null>(null);
  // WEB-27 P6: collapsed project set (page-local; default expanded). The
  // legacy stored hidden flag is ignored, every project stays listed.
  const [collapsedProjects, setCollapsedProjects] = React.useState<ReadonlySet<string>>(() =>
    readCollapsedProjects(sidebarStorage()),
  );
  // WEB-24 F11: the ding preference lives only in page settings storage.
  const [dingEnabled, setDingEnabled] = React.useState<boolean>(() =>
    typeof window !== "undefined" ? readDingEnabled(window.localStorage) : true,
  );
  const dingPlayerRef = React.useRef<DingPlayer | null>(null);
  const lastDingedQuestionRef = React.useRef<string | null>(null);
  const [session, setSession] = React.useState<SessionDetail | null>(null);
  const [sidebarSearchOpen, setSidebarSearchOpen] = React.useState(false);
  const [sessionLoading, setSessionLoading] = React.useState(false);
  const [sessionError, setSessionError] = React.useState<string | null>(null);
  const [trajectory, setTrajectory] = React.useState<TrajectoryResponse | null>(null);
  const [trajectoryLoading, setTrajectoryLoading] = React.useState(false);
  const [trajectoryError, setTrajectoryError] = React.useState<string | null>(null);
  const [tab, setTab] = React.useState<ViewTab>("chat");
  // v0.9.0: the agent whose own view replaces the lead's chat; null is the lead.
  const [scope, setScope] = React.useState<Scope>({ kind: "lead" });
  // WEB-27 P1: above the breakpoint the in-flow sidebar starts open unless the
  // user explicitly closed it; at/below it starts closed as the overlay.
  const [sidebarOpen, setSidebarOpen] = React.useState(() =>
    initialSidebarOpen(
      typeof window !== "undefined" ? window.innerWidth : SIDEBAR_BREAKPOINT + 1,
      readSidebarPreference(sidebarStorage()),
    ),
  );
  // R8: one live state per session; each running turn has its own stream and
  // only ever reduces into its own session's state.
  const [liveBySession, setLiveBySession] = React.useState<SessionLiveMap>({});
  const [activeTurns, setActiveTurns] = React.useState<readonly ActiveTurn[]>([]);
  const [stoppingIds, setStoppingIds] = React.useState<ReadonlySet<string>>(() => new Set());
  const [streamStates, setStreamStates] = React.useState<Readonly<Record<string, StreamState>>>({});
  const [panelOpen, setPanelOpen] = React.useState(false);
  // WEB-32 A3: the file opened from an answer/narration/action link. It keeps
  // the right panel in file mode until Back/Close, and is cleared per session.
  const [openFile, setOpenFile] = React.useState<{
    readonly path: string;
    readonly lineStart: number | null;
    readonly lineEnd: number | null;
    /** A file picked with @ is read from this project, by the server's id (a new session has no id yet). */
    readonly project: string | null;
  } | null>(null);
  const openFileProject = openFile?.project ?? null;
  // One reader per project: a new function each render would make the file view
  // fetch again on every render.
  const openFileFetch = React.useMemo(
    () => (openFileProject === null ? undefined : workspaceFetchFile(openFileProject)),
    [openFileProject],
  );
  const openFileSessionRef = React.useRef<string | null>(null);
  React.useEffect(() => {
    const current = session?.id ?? null;
    if (openFileSessionRef.current !== current) {
      openFileSessionRef.current = current;
      setOpenFile(null);
    }
  }, [session?.id]);

  const [streamEpoch, setStreamEpoch] = React.useState(0);
  const [statusModels, setStatusModels] = React.useState<readonly StatusModel[] | null>(null);
  const [statusFailed, setStatusFailed] = React.useState(false);
  const [approvalMode, setApprovalMode] = React.useState<ApprovalPolicy>("ask");
  // v0.9.0: the composer's effort preset, sent with every turn (in memory).
  const [effort, setEffort] = React.useState<EffortPreset>(DEFAULT_EFFORT);
  const [answering, setAnswering] = React.useState(false);
  const [banner, setBanner] = React.useState<Banner | null>(null);
  // 0.7.1 A11: a failed send puts its text back in the composer.
  const [composerDraft, setComposerDraft] = React.useState<{ readonly text: string; readonly nonce: number } | undefined>(undefined);
  const lastModelRef = React.useRef<string>("main");
  const sendTurnRef = React.useRef<(text: string, model: string) => void>(() => undefined);
  const [showShortcuts, setShowShortcuts] = React.useState(false);
  const [clock, setClock] = React.useState(() => Date.now());
  // WEB-18 P1: slash commands and their rendered result cards.
  const [commands, setCommands] = React.useState<readonly CommandInfo[]>([]);
  const [commandRuns, setCommandRuns] = React.useState<readonly CommandRun[]>([]);
  // WEB-18 P4: history management state.
  const [renameId, setRenameId] = React.useState<string | null>(null);
  const [renameValue, setRenameValue] = React.useState("");
  const [renameBusy, setRenameBusy] = React.useState(false);
  const [deleteTarget, setDeleteTarget] = React.useState<SessionSummary | null>(null);
  const [deleteBusy, setDeleteBusy] = React.useState(false);
  const [clearOpen, setClearOpen] = React.useState(false);
  const [clearMetadata, setClearMetadata] = React.useState<ClearMetadata | null>(null);
  const [clearLoading, setClearLoading] = React.useState(false);
  const [clearError, setClearError] = React.useState<string | null>(null);
  const [clearScope, setClearScope] = React.useState<ClearScope>("project");
  const [clearTyped, setClearTyped] = React.useState("");
  const [clearIncludeFacts, setClearIncludeFacts] = React.useState(false);
  const [clearBusy, setClearBusy] = React.useState(false);
  // R2 paging: an older message page is loading or was requested.
  const [olderLoading, setOlderLoading] = React.useState(false);
  // R2 regenerate: the files-changed choice and the in-flight request.
  const [regenFilesChanged, setRegenFilesChanged] = React.useState<number | null>(null);
  const [regenBusy, setRegenBusy] = React.useState(false);
  const regenSnapshotRef = React.useRef<{ readonly sessionId: string; readonly messages: readonly Message[] } | null>(null);
  // R5/R9/R11: workspace picker, settings page, themes.
  const [workspaceData, setWorkspaceData] = React.useState<WorkspacesLike | null>(null);
  // 0.7.1 A12: folders this viewer opened show as projects at once (persisted
  // in localStorage), and the chosen one is where new sessions start.
  const [openedFolders, setOpenedFolders] = React.useState<readonly string[]>(() =>
    typeof window !== "undefined" ? readOpenedFolders(safeLocalStorage()) : [],
  );
  const [chosenWorkspace, setChosenWorkspace] = React.useState<string | null>(null);
  // The folder a new (draft) session works in. A new session asks for it
  // first: null shows the project chooser and nothing can be sent.
  const [draftWorkspace, setDraftWorkspace] = React.useState<string | null>(null);
  const draftWorkspaceRef = React.useRef<string | null>(null);
  draftWorkspaceRef.current = draftWorkspace;
  // 0.7.1 A13: the sidebar and Details panel widths (resize handles), shared
  // by both handles and remembered in localStorage.
  const [panelWidths, setPanelWidths] = React.useState<PanelWidths>(() => readPanelWidths(sidebarStorage()));
  const [windowWidth, setWindowWidth] = React.useState<number>(() =>
    typeof window !== "undefined" ? window.innerWidth : SIDEBAR_BREAKPOINT + 1,
  );
  const resizePanel = React.useCallback((side: keyof PanelWidths, width: number): void => {
    setPanelWidths((previous) => (previous[side] === width ? previous : { ...previous, [side]: width }));
  }, []);
  const commitPanel = React.useCallback((side: keyof PanelWidths, width: number): void => {
    setPanelWidths((previous) => {
      const next = { ...previous, [side]: width };
      writePanelWidths(sidebarStorage() as Pick<Storage, "setItem"> | null, next);
      return next;
    });
  }, []);
  const [pickerOpen, setPickerOpen] = React.useState(false);
  const [settingsOpen, setSettingsOpen] = React.useState(false);
  const [settingsSection, setSettingsSection] = React.useState<SettingsSection>("config");
  const [configData, setConfigData] = React.useState<ConfigResponse | null>(null);
  const [configLoading, setConfigLoading] = React.useState(false);
  const [configError, setConfigError] = React.useState<string | null>(null);
  const [savingKey, setSavingKey] = React.useState<string | null>(null);
  const [modelsData, setModelsData] = React.useState<ConfigModelsResponse | null>(null);
  const [modelBusy, setModelBusy] = React.useState<string | null>(null);
  const [modelProbe, setModelProbe] = React.useState<Readonly<Record<string, string>>>({});
  const [secretsData, setSecretsData] = React.useState<SecretsResponse | null>(null);
  const [profilesData, setProfilesData] = React.useState<ProfileInfo | null>(null);
  const [aboutData, setAboutData] = React.useState<AboutResponse | null>(null);
  const [themeName, setThemeName] = React.useState("");
  const [appearanceMode, setAppearanceMode] = React.useState("");
  const [paletteEpoch, setPaletteEpoch] = React.useState(0);
  // F3: remember that this server has no regenerate routes (404/405/501).
  const [regenerateUnavailable, setRegenerateUnavailable] = React.useState(false);

  const selectedIdRef = React.useRef<string | null>(null);
  // v0.8.3: per session, the frame that first showed each repeated notice.
  const noticeMemoryRef = React.useRef<Map<string, NoticeMemory>>(new Map());
  const pendingSessionRef = React.useRef<string | null>(null);
  const skipSessionLoadRef = React.useRef<string | null>(null);
  const refreshRef = React.useRef<(sessionId: string) => void>(() => undefined);
  const refreshSessionsRef = React.useRef<() => void>(() => undefined);
  const reattachRef = React.useRef<(nextClient: WebClient, active: unknown, select: boolean) => void>(() => undefined);
  const liveBySessionRef = React.useRef<SessionLiveMap>(liveBySession);
  const activeTurnsRef = React.useRef<readonly ActiveTurn[]>(activeTurns);
  const streamsRef = React.useRef<
    Map<string, { readonly close: () => void; cursor: string; terminalSeen: boolean; sessionKey: string }>
  >(new Map());
  const activeApiMissingRef = React.useRef(false);
  const projectsRef = React.useRef<readonly ProjectGroup[]>([]);
  const dialogOpenRef = React.useRef(false);
  const menuOpenRef = React.useRef(false);
  const settingsOpenRef = React.useRef(false);
  const pickerOpenRef = React.useRef(false);
  const shortcutsOpenRef = React.useRef(false);
  const turnActiveRef = React.useRef(false);
  const commandIdRef = React.useRef(0);
  const lastFrameAtRef = React.useRef(Date.now());
  const healBusyRef = React.useRef(false);
  const stoppingRef = React.useRef<ReadonlySet<string>>(stoppingIds);
  const probeTurnsRef = React.useRef<(nextClient: WebClient) => Promise<readonly ActiveTurn[]>>(async () => []);
  const attachTurnRef = React.useRef<(nextClient: WebClient, incoming: unknown, select: boolean) => void>(() => undefined);
  // F11: locally terminal turn ids survive a poll snapshot captured before the
  // terminal frame, so a finished turn is never re-attached.
  const terminalTurnIdsRef = React.useRef<Set<string>>(new Set());
  if (dingPlayerRef.current === null) {
    dingPlayerRef.current = createDingPlayer((): AudioContextLike | null => {
      if (typeof window === "undefined") {
        return null;
      }
      const audioWindow = window as unknown as {
        AudioContext?: new () => AudioContext;
        webkitAudioContext?: new () => AudioContext;
      };
      const Ctor = audioWindow.AudioContext ?? audioWindow.webkitAudioContext;
      if (Ctor === undefined) {
        return null;
      }
      try {
        return new Ctor() as unknown as AudioContextLike;
      } catch {
        return null;
      }
    });
  }
  // WEB-28 Q6: only explicit user toggles (wide layout) are persisted; mount,
  // resize and navigation never write the preference.
  const toggleSidebar = React.useCallback((next: boolean | null): void => {
    setSidebarOpen((previous) => {
      const value = next === null ? !previous : next;
      if (typeof window !== "undefined" && !isOverlayLayout(window.innerWidth)) {
        writeSidebarPreference(sidebarStorage(), value);
      }
      return value;
    });
  }, []);
  const closeSidebarForNavigation = React.useCallback((): void => {
    if (typeof window !== "undefined" && isOverlayLayout(window.innerWidth)) {
      setSidebarOpen(false);
    }
  }, []);
  // WEB-27 P1: follow breakpoint crossings (never persists).
  React.useEffect(() => {
    writeCollapsedProjects(sidebarStorage(), collapsedProjects);
  }, [collapsedProjects]);
  React.useEffect(() => {
    if (typeof window === "undefined") {
      return;
    }
    let previousWidth = window.innerWidth;
    const onResize = (): void => {
      const width = window.innerWidth;
      setWindowWidth(width);
      const next = sidebarOpenForResize(width, previousWidth, readSidebarPreference(sidebarStorage()));
      previousWidth = width;
      if (next !== null) {
        setSidebarOpen(next);
      }
    };
    window.addEventListener("resize", onResize);
    return () => {
      window.removeEventListener("resize", onResize);
    };
  }, []);
  selectedIdRef.current = selectedId;
  // 0.7.1: a reload of this tab reopens the session it shows (a draft or the
  // optimistic placeholder is not remembered).
  React.useEffect(() => {
    if (selectedId !== null && selectedId !== OPTIMISTIC_SESSION_ID) {
      writeLastSession(safeSessionStorage(), selectedId);
    }
  }, [selectedId]);
  projectsRef.current = boot.phase === "ready" ? boot.projects : projectsRef.current;
  dialogOpenRef.current = deleteTarget !== null || clearOpen || regenFilesChanged !== null;
  menuOpenRef.current = menuOpen;
  settingsOpenRef.current = settingsOpen;
  pickerOpenRef.current = pickerOpen;
  shortcutsOpenRef.current = showShortcuts;
  liveBySessionRef.current = liveBySession;
  activeTurnsRef.current = activeTurns;
  stoppingRef.current = stoppingIds;

  React.useEffect(() => {
    setRegenerateUnavailable(false);
  }, [selectedId]);

  // The live view shown in the conversation column is the selected session's
  // own state; background sessions keep their state untouched.
  const selectedKey = sessionKey(selectedId);
  const live: LiveState = liveBySession[selectedKey] ?? EMPTY_LIVE;
  const turnActive = live.turn !== null || turnForSession(activeTurns, selectedId) !== null;
  turnActiveRef.current = turnActive;
  const waitingForAnswer = live.question !== null || (turnForSession(activeTurns, selectedId)?.pending_question ?? null) !== null;
  const totalRunning = runningCount(activeTurns, liveBySession);
  const runningViews = runningTurnViews(activeTurns, liveBySession, clock, stoppingIds);
  const runningSessions = runningSessionIds(activeTurns);
  const selectedServerTurn = turnForSession(activeTurns, selectedId);
  const selectedTurnId = live.turn?.id ?? selectedServerTurn?.turn_id ?? null;
  const selectedStopping = selectedTurnId !== null && stoppingIds.has(selectedTurnId);
  // v0.8: the session's stored scouts plus the running turn's live scouts.
  const storedAgents = React.useMemo(() => readAgentRuns(session?.agent_runs), [session]);
  const agents = React.useMemo(() => mergeAgents(storedAgents, live.agents), [storedAgents, live.agents]);
  const agentNames = React.useMemo(() => Object.fromEntries(agents.map((agent) => [agent.id, agent.name])), [agents]);
  // v0.10.0 group 4: the session-detail task board rows (empty on old servers).
  const agentTaskBoard = React.useMemo(() => agentTaskRows(readAgentTasks(session?.agent_tasks), agents), [session, agents]);
  // v0.9.0 3b part A: the top-bar chip popover groups the rows newest-first;
  // the running turn's agents are the latest group, stored runs are "Earlier".
  const agentGroups = React.useMemo(() => {
    const newestFirst = (list: readonly LiveAgent[]): readonly AgentRowView[] =>
      [...list].reverse().map((agent) => agentRowView(agent, clock, turnActive));
    const liveRows = newestFirst(live.agents);
    const storedRows = newestFirst(storedAgents);
    if (liveRows.length > 0) {
      return [
        { key: "live", label: "This turn", rows: liveRows },
        ...(storedRows.length > 0 ? [{ key: "earlier", label: "Earlier", rows: storedRows }] : []),
      ];
    }
    return storedRows.length > 0 ? [{ key: "stored", label: "This session", rows: storedRows }] : [];
  }, [live.agents, storedAgents, clock, turnActive]);
  const viewedAgentId = scope.kind === "agent" ? scope.id : null;
  React.useEffect(() => {
    // Another session has other agents: its chat opens on the lead.
    setScope({ kind: "lead" });
  }, [selectedId]);
  const openAgent = React.useCallback((agentId: string) => {
    setScope({ kind: "agent", id: agentId });
    setTab("chat");
  }, []);
  const selectedStreamState: StreamState = streamStates[selectedTurnId ?? ""] ?? "idle";

  // WEB-24 F11 / WEB-27 P5: the attention palette comes from the theme's CSS
  // variables (palette-driven, no hard-coded colours in the client code).
  const attentionPalette = React.useMemo(() => {
    // WEB-28 Q14: resolve the theme variables through B's canvas colour
    // resolver (hex), with a safe server-side fallback.
    if (typeof document === "undefined") {
      return resolveAttentionPalette(() => null);
    }
    return resolveAttentionPalette(canvasColorResolver(document));
  }, [paletteEpoch]);
  // ---- WEB-24 F11: one attention state drives logo, tab, title and ding ----
  const attention = attentionVisual({
    questionWaiting: waitingForAnswer,
    failed:
      live.outcome !== null &&
      (live.outcome.status === "failed" || live.outcome.status === "refused" || live.outcome.status === "aborted"),
    connectionLost: selectedStreamState === "offline",
    working: turnActive || totalRunning > 0,
  }, attentionPalette);
  const questionId = live.question?.question_id ?? selectedServerTurn?.pending_question?.question_id ?? null;

  // ---- R5/R9/R11: workspaces, settings and themes -------------------------
  // R11: the palette comes from the server (bootstrap.themes); the client only
  // maps page roles to CSS variables, so there is no baked-in palette table.
  const themes = React.useMemo(() => readThemes(boot.phase === "ready" ? boot.bootstrap.themes : undefined), [boot]);
  const themeContract = readThemePreference(boot.phase === "ready" ? boot.bootstrap.theme : undefined);
  const appearanceContract = readAppearance(boot.phase === "ready" ? boot.bootstrap.appearance : undefined);
  const effectiveAppearance = appearanceMode.length > 0 ? appearanceMode : appearanceContract?.current ?? "auto";
  // WEB-24 F13: configured theme > bootstrap.theme.current > amber (never the
  // old stylesheet default).
  const resolvedThemeName = effectiveThemeName(themeName, themeContract?.current);
  const theme = React.useMemo(() => resolveTheme(themes, resolvedThemeName), [themes, resolvedThemeName]);
  React.useEffect(() => {
    const root = typeof document !== "undefined" ? document.documentElement : null;
    if (root === null) {
      return;
    }
    const media =
      typeof window !== "undefined" && typeof window.matchMedia === "function"
        ? window.matchMedia("(prefers-color-scheme: light)")
        : null;
    const apply = (): void => {
      const variables = themeVariables(theme, isLightAppearance(effectiveAppearance, media?.matches === true));
      for (const [name, value] of Object.entries(variables)) {
        root.style.setProperty(name, value);
      }
      root.dataset["appearance"] = effectiveAppearance;
      if (theme !== null) {
        root.dataset["theme"] = theme.name;
      }
    };
    apply();
    setPaletteEpoch((value) => value + 1);
    if (effectiveAppearance === "auto" && media !== null) {
      media.addEventListener("change", apply);
      return () => {
        media.removeEventListener("change", apply);
      };
    }
    return undefined;
  }, [theme, effectiveAppearance]);

  React.useEffect(() => {
    if (typeof document === "undefined") {
      return;
    }
    const sessionTitle = session !== null && session.title.trim().length > 0 ? session.title : "Konsolai";
    document.title = titleWithPrefix(attention.titlePrefix, sessionTitle);
    let link = document.querySelector('link[rel="icon"]') as HTMLLinkElement | null;
    if (link === null) {
      link = document.createElement("link");
      link.rel = "icon";
      document.head.appendChild(link);
    }
    link.href = faviconHref(attention, attentionPalette);
  }, [attention, attentionPalette, session]);

  React.useEffect(() => {
    if (!shouldDing(questionId, lastDingedQuestionRef.current, dingEnabled)) {
      return;
    }
    lastDingedQuestionRef.current = questionId;
    dingPlayerRef.current?.play("question");
  }, [questionId, dingEnabled]);

  React.useEffect(() => {
    if (typeof window === "undefined") {
      return;
    }
    const unlock = (): void => {
      void dingPlayerRef.current?.unlock();
    };
    window.addEventListener("pointerdown", unlock, { passive: true });
    window.addEventListener("keydown", unlock);
    return () => {
      window.removeEventListener("pointerdown", unlock);
      window.removeEventListener("keydown", unlock);
    };
  }, []);

  const toggleDing = React.useCallback((enabled: boolean): void => {
    setDingEnabled(enabled);
    if (typeof window !== "undefined") {
      writeDingEnabled(window.localStorage, enabled);
    }
  }, []);

  // R5: workspaces group sessions by their cwd; "current" starts new sessions.
  const mergedWorkspaces =
    workspaceData === null && openedFolders.length === 0 && chosenWorkspace === null
      ? null
      : mergeOpenedFolders(workspaceData, openedFolders, chosenWorkspace);
  const currentWorkspace = mergedWorkspaces?.current || (boot.phase === "ready" ? boot.bootstrap.cwd : "");
  const currentWorkspaceRef = React.useRef(currentWorkspace);
  currentWorkspaceRef.current = currentWorkspace;
  const sidebarProjects: readonly ProjectGroup[] = sidebarProjectsFor({
    readyProjects: boot.phase === "ready" ? boot.projects : null,
    workspaceData: mergedWorkspaces,
    optimistic: null,
  });
  const refreshWorkspaces = React.useCallback((): void => {
    if (client === null || client.workspaces === undefined) {
      return;
    }
    void client
      .workspaces()
      .then((raw) => {
        const parsed = readWorkspaces(raw);
        if (parsed !== null) {
          setWorkspaceData(parsed);
        }
      })
      .catch(() => undefined);
  }, [client]);
  const refreshWorkspacesRef = React.useRef(refreshWorkspaces);
  refreshWorkspacesRef.current = refreshWorkspaces;

  /**
   * WEB-28 Q1: the ONE path that applies a session-level update to both project
   * sources the sidebar can read (boot.projects AND workspaceData), then
   * reconciles both from the server. Used by rename, delete, clear and approval.
   */
  const applyToProjectSources = React.useCallback(
    (update?: (projects: readonly ProjectGroup[]) => readonly ProjectGroup[]): void => {
      const transform = update ?? ((projects: readonly ProjectGroup[]) => projects);
      setBoot((previous) =>
        previous.phase === "ready"
          ? { phase: "ready", bootstrap: previous.bootstrap, projects: transform(previous.projects) }
          : previous,
      );
      setWorkspaceData((previous) => {
        if (previous === null) {
          return previous;
        }
        return {
          ...previous,
          workspaces: previous.workspaces.map((workspace) => {
            const project: ProjectGroup = {
              id: workspace.path,
              name: workspace.name,
              workspace: workspace.path,
              sessions: workspace.sessions,
            };
            const next = transform([project])[0];
            return { ...workspace, sessions: next !== undefined ? next.sessions : [] };
          }),
        };
      });
      refreshSessionsRef.current();
      refreshWorkspacesRef.current();
    },
    [],
  );

  React.useEffect(() => {
    if (client === null || boot.phase !== "ready") {
      return;
    }
    let cancelled = false;
    void (async (): Promise<void> => {
      try {
        if (client.workspaces !== undefined) {
          const parsed = readWorkspaces(await client.workspaces());
          if (!cancelled && parsed !== null) {
            setWorkspaceData(parsed);
          }
        }
      } catch {
        // Older/dev servers: fall back to the bootstrap session projects.
      }
      try {
        if (client.getProjectPrefs !== undefined) {
          const parsed = readProjectPrefs(await client.getProjectPrefs());
          if (!cancelled && parsed !== null) {
            setProjectPrefs(parsed);
          }
        }
      } catch {
        // Older/dev servers: no project prefs, the session-derived groups stay.
      }
      try {
        if (client.getConfig !== undefined) {
          const config = readConfigResponse(await client.getConfig());
          if (!cancelled && config !== null) {
            setConfigData(config);
            const currentTheme = configKeyValue(config, "ui.theme");
            if (typeof currentTheme === "string") {
              setThemeName(currentTheme);
            }
            const currentAppearance = configKeyValue(config, "ui.appearance");
            if (typeof currentAppearance === "string") {
              setAppearanceMode(currentAppearance);
            }
          }
        }
      } catch {
        // Settings load lazily when the gear opens.
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [client, boot.phase]);

  const loadSettings = React.useCallback((): void => {
    if (client === null) {
      return;
    }
    setConfigLoading(true);
    setConfigError(null);
    void (async (): Promise<void> => {
      try {
        const [configRaw, modelsRaw, secretsRaw, profilesRaw, aboutRaw] = await Promise.all([
          client.getConfig?.(),
          client.getModels?.(),
          client.getSecrets?.(),
          client.getProfiles?.(),
          client.getAbout?.(),
        ]);
        const config = readConfigResponse(configRaw);
        if (config !== null) {
          setConfigData(config);
          const currentTheme = configKeyValue(config, "ui.theme");
          if (typeof currentTheme === "string") {
            setThemeName(currentTheme);
          }
          const currentAppearance = configKeyValue(config, "ui.appearance");
          if (typeof currentAppearance === "string") {
            setAppearanceMode(currentAppearance);
          }
        }
        const models = readConfigModels(modelsRaw);
        if (models !== null) {
          setModelsData(models);
        }
        const secrets = readSecrets(secretsRaw);
        if (secrets !== null) {
          setSecretsData(secrets);
        }
        const profiles = readProfiles(profilesRaw);
        if (profiles !== null) {
          setProfilesData(profiles);
        }
        const about = readAbout(aboutRaw);
        if (about !== null) {
          setAboutData(about);
        }
        if (config === null && models === null && secrets === null && profiles === null && about === null) {
          setConfigError("This server does not expose the settings routes.");
        }
      } catch (error) {
        setConfigError(describeError(error));
      } finally {
        setConfigLoading(false);
      }
    })();
  }, [client]);

  const saveConfigKey = React.useCallback(
    (key: string, value: unknown): void => {
      if (client === null) {
        return;
      }
      if (client.setConfig === undefined) {
        setConfigError("This server does not expose configuration writes.");
        return;
      }
      setSavingKey(key);
      setConfigError(null);
      void client
        .setConfig({ key, value })
        .then((saved) => {
          const savedValue =
            saved !== null && typeof saved === "object" ? (saved as Record<string, unknown>)["value"] : undefined;
          setConfigData((previous) => updateConfigValue(previous, key, readConfigValueSafely(savedValue)));
          if (key === "ui.theme" && typeof value === "string") {
            setThemeName(value);
          }
          if (key === "ui.appearance" && typeof value === "string") {
            setAppearanceMode(value);
          }
        })
        .catch((error: unknown) => {
          setConfigError(describeError(error));
        })
        .finally(() => {
          setSavingKey(null);
        });
    },
    [client],
  );

  const applyTheme = React.useCallback(
    (name: string): void => {
      setThemeName(name);
      saveConfigKey("ui.theme", name);
    },
    [saveConfigKey],
  );
  const applyAppearance = React.useCallback(
    (mode: string): void => {
      setAppearanceMode(mode);
      saveConfigKey("ui.appearance", mode);
    },
    [saveConfigKey],
  );

  const saveSecretHandler = React.useCallback(
    (name: string, value: string): void => {
      if (client === null) {
        return;
      }
      if (client.setSecret === undefined) {
        setConfigError("This server does not expose secret writes.");
        return;
      }
      void client
        .setSecret({ name, value })
        .then(() => {
          setSecretsData((previous) => {
            const secrets = previous?.secrets ?? [];
            const found = secrets.some((secret) => secret.name === name);
            return {
              secrets: found
                ? secrets.map((secret) => (secret.name === name ? { ...secret, set: true } : secret))
                : [...secrets, { name, set: true }],
            };
          });
        })
        .catch((error: unknown) => {
          setConfigError(describeError(error));
        });
    },
    [client],
  );

  const switchProfileHandler = React.useCallback(
    (name: string): void => {
      if (client === null || client.setProfile === undefined) {
        setConfigError("This server does not expose profile switching.");
        return;
      }
      void client
        .setProfile({ name })
        .then(() => {
          setProfilesData((previous) => (previous !== null ? { ...previous, current: name } : previous));
          setConfigError(null);
        })
        .catch((error: unknown) => {
          setConfigError(describeError(error));
        });
    },
    [client],
  );

  const probeModelHandler = React.useCallback(
    (name: string): void => {
      if (client === null || client.probeModel === undefined) {
        setConfigError("This server does not expose model probes.");
        return;
      }
      setModelBusy(name);
      void client
        .probeModel(name)
        .then((raw) => {
          setModelProbe((previous) => ({ ...previous, [name]: probeStatusText(raw) }));
        })
        .catch((error: unknown) => {
          setConfigError(describeError(error));
        })
        .finally(() => {
          setModelBusy(null);
        });
    },
    [client],
  );

  const deleteModelHandler = React.useCallback(
    (name: string): void => {
      if (client === null || client.deleteModel === undefined) {
        setConfigError("This server does not expose model deletes.");
        return;
      }
      setModelBusy(name);
      void client
        .deleteModel(name)
        .then(() => reloadModels(client))
        .then((fresh) => {
          setModelsData(fresh);
        })
        .catch((error: unknown) => {
          setConfigError(describeError(error));
        })
        .finally(() => {
          setModelBusy(null);
        });
    },
    [client],
  );

  const saveModelHandler = React.useCallback(
    (model: ConfigModelsResponse["models"][number]): void => {
      if (client === null || client.updateModel === undefined) {
        setConfigError("This server does not expose model edits.");
        return;
      }
      setModelBusy(model.name);
      void saveModelAndReload(client, model)
        .then((fresh) => {
          setModelsData(fresh);
        })
        .catch((error: unknown) => {
          setConfigError(describeError(error));
        })
        .finally(() => {
          setModelBusy(null);
        });
    },
    [client],
  );

  const addModelHandler = React.useCallback(
    (input: { readonly name: string; readonly model: string; readonly endpoint: string }): void => {
      if (client === null || client.addModel === undefined) {
        setConfigError("This server does not expose model adds.");
        return;
      }
      void client
        .addModel(input)
        .then(() => {
          loadSettings();
        })
        .catch((error: unknown) => {
          setConfigError(describeError(error));
        });
    },
    [client, loadSettings],
  );

  const setLiveFor = React.useCallback((key: string, update: (previous: LiveState) => LiveState): void => {
    setLiveBySession((previous) => withState(previous, key, update, () => createLiveState()));
  }, []);
  /** sessionKeyForTurn maps a stream turn id back to the session that owns it. */
  const sessionKeyForTurn = React.useCallback((turnId: string): string => {
    for (const [key, state] of Object.entries(liveBySessionRef.current)) {
      if (state.turn !== null && state.turn.id === turnId) {
        return key;
      }
    }
    return turnById(activeTurnsRef.current, turnId)?.session_id ?? DRAFT_SESSION_KEY;
  }, []);

  // Bootstrap: the production client is ApiClient; the dev-only mock module is
  // behind import.meta.env.DEV and is not part of the production bundle.
  const loadBoot = React.useCallback(async (isCancelled: () => boolean): Promise<void> => {
    try {
      const nextClient: WebClient = import.meta.env.DEV
        ? await import("./mock").then((module) => module.createMockClient())
        : new ApiClient();
      const [bootstrap, sessions] = await Promise.all([nextClient.bootstrap(), nextClient.sessions()]);
      if (isCancelled()) {
        return;
      }
      const projectGroups: readonly ProjectGroup[] = Array.isArray(sessions.projects) ? sessions.projects : [];
      setClient(nextClient);
      setApprovalMode(bootstrap.approval);
      setBoot({ phase: "ready", bootstrap, projects: projectGroups });
      // P1: the commands registry is optional; a 501/404 keeps the static
      // display-only palette instead of blocking the page.
      if (nextClient.commands !== undefined) {
        void nextClient
          .commands()
          .then((raw) => {
            if (!isCancelled()) {
              setCommands(readCommandList(raw));
            }
          })
          .catch(() => {
            if (!isCancelled()) {
              setCommands([]);
            }
          });
      }
      // R8: reattach every running turn from bootstrap (v0.8 active_turns) or
      // from GET /api/turns/active (a list now; the old single-turn shape is
      // read too so the page works while the server tracks land).
      let bootstrapTurns = readActiveTurns(bootstrap.active_turns);
      if (bootstrapTurns.length === 0 && bootstrap.active_turn !== undefined) {
        bootstrapTurns = readActiveTurns(bootstrap.active_turn);
      }
      if (bootstrapTurns.length === 0) {
        bootstrapTurns = await probeTurnsRef.current(nextClient);
      }
      if (isCancelled()) {
        return;
      }
      if (bootstrapTurns.length > 0) {
        setActiveTurns(bootstrapTurns);
        for (const turn of bootstrapTurns) {
          attachTurnRef.current(nextClient, turn, false);
        }
        const firstActive = bootstrapTurns.find((turn) => turn.session_id.length > 0);
        if (firstActive !== undefined) {
          setSelectedId(firstActive.session_id);
          return;
        }
      }
      // The poll effect may have attached while the probe above was in flight;
      // never overwrite a session that is already being shown.
      if (selectedIdRef.current !== null) {
        return;
      }
      // 0.7.1: the session this tab showed before the reload, else the most
      // recent one of any project (the server sorts groups by name).
      const first = initialSessionId(projectGroups, readLastSession(safeSessionStorage()));
      if (first !== null) {
        setSelectedId(first);
      } else {
        setSession(draftSession());
      }
    } catch (error) {
      if (!isCancelled()) {
        setBoot({ phase: "error", message: describeError(error) });
      }
    }
  }, []);

  React.useEffect(() => {
    let cancelled = false;
    setBoot({ phase: "loading" });
    void loadBoot(() => cancelled);
    return () => {
      cancelled = true;
    };
  }, [loadBoot, retryKey]);

  // GET /api/status is polled while the page is visible (30 s) and on return
  // to the tab. A missing or failing endpoint marks the bootstrap "checking"
  // models unknown instead of leaving them checking forever, and keeps polling
  // so a later adapter is picked up.
  React.useEffect(() => {
    if (client === null) {
      return;
    }
    let cancelled = false;
    let timer: number | undefined;
    const poll = async (): Promise<void> => {
      if (document.visibilityState !== "visible") {
        return;
      }
      const status = client.status;
      if (status === undefined) {
        if (!cancelled) {
          setStatusFailed(true);
        }
        return;
      }
      try {
        const response: StatusResponse = await status.call(client);
        if (!cancelled) {
          setStatusModels(response.models);
          setStatusFailed(false);
        }
      } catch {
        // Optional endpoint: show unknown instead of a permanent "checking".
        if (!cancelled) {
          setStatusFailed(true);
        }
      }
    };
    void poll();
    const onVisibility = (): void => {
      if (document.visibilityState === "visible") {
        void poll();
      }
    };
    document.addEventListener("visibilitychange", onVisibility);
    timer = window.setInterval(() => {
      if (document.visibilityState === "visible") {
        void poll();
      }
    }, 30000);
    return () => {
      cancelled = true;
      if (timer !== undefined) {
        window.clearInterval(timer);
      }
      document.removeEventListener("visibilitychange", onVisibility);
    };
  }, [client, retryKey]);

  // ---- R8: running turns, reattach and per-turn streams -------------------
  const probeTurns = React.useCallback(async (nextClient: WebClient): Promise<readonly ActiveTurn[]> => {
    const listApi = nextClient.activeTurns;
    if (listApi !== undefined) {
      try {
        return readActiveTurns(await listApi.call(nextClient));
      } catch {
        return [];
      }
    }
    const singleApi = nextClient.activeTurn;
    if (singleApi !== undefined) {
      try {
        return readActiveTurns(await singleApi.call(nextClient));
      } catch {
        return [];
      }
    }
    return [];
  }, []);

  /** attachTurn puts one discovered running turn into its own session state. */
  const attachTurn = React.useCallback(
    (nextClient: WebClient, incoming: unknown, select: boolean): void => {
      const active = readActiveTurn(incoming);
      if (active === null || isTerminalTurn(terminalTurnIdsRef.current, active.turn_id)) {
        return;
      }
      setActiveTurns((previous) => upsertActiveTurn(previous, active));
      const key = sessionKey(active.session_id);
      setLiveBySession((previous) => {
        const existing = previous[key]?.turn;
        if (existing !== null && existing !== undefined && existing.id === active.turn_id && !existing.pending) {
          return previous;
        }
        return withState(
          previous,
          key,
          () => attachActiveTurn(active),
          () => createLiveState(),
        );
      });
      if (select && active.session_id.length > 0) {
        const chosen = nextSelectedSession(selectedIdRef.current, active.session_id, "boot");
        if (chosen !== active.session_id) {
          setSelectedId(chosen);
          setTab("chat");
        }
      }
      void nextClient
        .session(active.session_id)
        .then((detail) => {
          if (selectedIdRef.current === active.session_id) {
            skipSessionLoadRef.current = active.session_id;
            setSession(detail);
            setSessionLoading(false);
            setSessionError(null);
          }
        })
        .catch(() => undefined);
    },
    [],
  );
  reattachRef.current = attachTurn;
  probeTurnsRef.current = probeTurns;
  attachTurnRef.current = attachTurn;

  // GET /api/turns/active is polled while the page is visible: it discovers
  // every running turn (any session), feeds the sidebar/top-bar markers, and
  // keeps the running details fresh. Removed turns are settled per session.
  React.useEffect(() => {
    if (client === null) {
      return;
    }
    let cancelled = false;
    let inFlight = false;
    let timer: number | undefined;
    const poll = async (): Promise<void> => {
      if (cancelled || inFlight || document.visibilityState !== "visible") {
        return;
      }
      inFlight = true;
      const before = activeTurnsRef.current;
      let next: readonly ActiveTurn[] = [];
      try {
        next = await probeTurns(client);
        activeApiMissingRef.current = next.length === 0 && before.length === 0 && client.activeTurns === undefined;
      } catch {
        inFlight = false;
        return;
      }
      inFlight = false;
      if (cancelled) {
        return;
      }
      const nextIds = new Set(next.map((turn) => turn.turn_id));
      for (const turn of next) {
        if (isTerminalTurn(terminalTurnIdsRef.current, turn.turn_id)) {
          continue;
        }
        const key = sessionKey(turn.session_id);
        const state = liveBySessionRef.current[key];
        if (state === undefined || state.turn === null || state.turn.id !== turn.turn_id) {
          attachTurn(client, turn, false);
        }
      }
      for (const turn of before) {
        if (nextIds.has(turn.turn_id)) {
          continue;
        }
        const entry = streamsRef.current.get(turn.turn_id);
        if (entry !== undefined) {
          entry.close();
          streamsRef.current.delete(turn.turn_id);
        }
        setStreamStates((previous) => ({ ...previous, [turn.turn_id]: "idle" }));
        setStoppingIds((previous) => {
          if (!previous.has(turn.turn_id)) {
            return previous;
          }
          const nextSet = new Set(previous);
          nextSet.delete(turn.turn_id);
          return nextSet;
        });
        const key = sessionKey(turn.session_id);
        if (!entry?.terminalSeen) {
          setLiveFor(key, (previous) =>
            previous.turn !== null && previous.turn.id === turn.turn_id
              ? clearActiveTurn(previous, "the turn ended; reloaded the stored session")
              : previous,
          );
          setLiveBySession((previous) => {
            const state = previous[key];
            if (state === undefined || state.turn === null || state.turn.id !== turn.turn_id) {
              return previous;
            }
            return withState(previous, key, (current) => clearActiveTurn(current, "the turn ended; reloaded the stored session"), () => createLiveState());
          });
          refreshRef.current(key);
        }
      }
      if (!sameTurnIds(before, next)) {
        setActiveTurns(next);
      } else {
        // Same ids: keep the fresh elapsed/output snapshot but avoid a second
        // state update when nothing changed at all.
        setActiveTurns((previous) => (JSON.stringify(previous) === JSON.stringify(next) ? previous : next));
      }
      // WEB-24 F5: another session's running frames only update the markers
      // and the Running panel; they never change the selected session.
    };
    const onVisibility = (): void => {
      if (document.visibilityState === "visible") {
        void poll();
      }
    };
    void poll();
    document.addEventListener("visibilitychange", onVisibility);
    window.addEventListener("focus", onVisibility);
    timer = window.setInterval(() => {
      void poll();
    }, 2000);
    return () => {
      cancelled = true;
      if (timer !== undefined) {
        window.clearInterval(timer);
      }
      document.removeEventListener("visibilitychange", onVisibility);
      window.removeEventListener("focus", onVisibility);
    };
  }, [client, probeTurns, attachTurn, setLiveFor]);

  // Load the selected session and its trajectory. The live state of a running
  // session is never cleared by selecting it (R8: background streams keep it).
  React.useEffect(() => {
    if (client === null) {
      return;
    }
    if (selectedId === null) {
      setSession(draftSession());
      setSessionLoading(false);
      setSessionError(null);
      setTrajectory(null);
      setTrajectoryError(null);
      setAnswering(false);
      const draftKey = DRAFT_SESSION_KEY;
      setLiveBySession((previous) => (previous[draftKey] !== undefined ? previous : { ...previous, [draftKey]: createLiveState() }));
      return;
    }
    if (skipSessionLoadRef.current === selectedId) {
      // reattach/send already put this session on screen; keep the live view.
      skipSessionLoadRef.current = null;
      return;
    }
    const key = sessionKey(selectedId);
    let cancelled = false;
    setSessionLoading(true);
    setSessionError(null);
    setTrajectory(null);
    setTrajectoryError(null);
    setAnswering(false);
    setLiveBySession((previous) => (previous[key] !== undefined ? previous : { ...previous, [key]: createLiveState() }));
    void (async (): Promise<void> => {
      try {
        const detail = await client.session(selectedId);
        if (cancelled) {
          return;
        }
        setSession(detail);
        setSessionLoading(false);
        const activeSnapshot = readActiveTurn(detail.active_turn);
        if (activeSnapshot !== null) {
          attachTurn(client, activeSnapshot, false);
        }
      } catch (error) {
        if (!cancelled) {
          setSessionError(describeError(error));
          setSessionLoading(false);
        }
        return;
      }
      try {
        const trail = await client.trajectory(selectedId);
        if (!cancelled) {
          setTrajectory(trail);
        }
      } catch (error) {
        if (cancelled) {
          return;
        }
        if (error instanceof ApiError && (error.status === 404 || error.status === 501)) {
          setTrajectory({ events: [] });
        } else {
          setTrajectoryError(describeError(error));
        }
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [client, selectedId, attachTurn]);

  // The sidebar list is refreshed on its own (e.g. at turn_started).
  const refreshSessions = React.useCallback((): void => {
    if (client === null) {
      return;
    }
    void client
      .sessions()
      .then((sessions) => {
        const projects: readonly ProjectGroup[] = Array.isArray(sessions.projects) ? sessions.projects : [];
        setBoot((previous) => (previous.phase === "ready" ? { phase: "ready", bootstrap: previous.bootstrap, projects } : previous));
        // WEB-24 F6: the real row replaces the optimistic row (no duplicate).
        setOptimisticSession((previous) => (previous !== null && findSession(projects, previous.id) !== null ? null : previous));
      })
      .catch(() => undefined);
  }, [client]);
  refreshSessionsRef.current = refreshSessions;

  // After a turn: refresh the list and the finished turn's own session view.
  // Other sessions stay exactly as they are (R8: no cross-session bleed).
  const refreshAfterTurn = React.useCallback(
    (turnSessionKey: string): void => {
      if (client === null) {
        return;
      }
      void (async (): Promise<void> => {
        try {
          const sessions = await client.sessions();
          const projects: readonly ProjectGroup[] = Array.isArray(sessions.projects) ? sessions.projects : [];
          setBoot((previous) => (previous.phase === "ready" ? { phase: "ready", bootstrap: previous.bootstrap, projects } : previous));
          setOptimisticSession((previous) => (previous !== null && findSession(projects, previous.id) !== null ? null : previous));
          refreshWorkspacesRef.current();
          if (turnSessionKey.length === 0) {
            setLiveFor(turnSessionKey, (previous) => ({ ...previous, optimisticUser: null, busyLabel: null, stopping: false }));
            setAnswering(false);
            return;
          }
          if (selectedIdRef.current === turnSessionKey) {
            const detail = await client.session(turnSessionKey);
            setSession(detail);
            setSessionError(null);
            setSessionLoading(false);
            // F10: the stored detail now owns the conversation; drop the live
            // activity/trajectory/outcome so tool lines and the finished notice
            // are not shown twice. The plan/answered state stays for R4.
            setLiveFor(turnSessionKey, (previous) => settleStoredTurn(previous));
            setAnswering(false);
            try {
              const trail = await client.trajectory(turnSessionKey);
              setTrajectory(trail);
              setTrajectoryError(null);
            } catch (error) {
              if (error instanceof ApiError && (error.status === 404 || error.status === 501)) {
                setTrajectory({ events: [] });
                setTrajectoryError(null);
              } else {
                setTrajectoryError(describeError(error));
              }
            }
          }
        } catch (error) {
          setBanner({ message: describeError(error), actions: [] });
        }
      })();
    },
    [client, setLiveFor],
  );
  refreshRef.current = refreshAfterTurn;

  // settleTurn ends one local live turn when the server no longer reports it.
  const settleTurn = React.useCallback(
    (turnId: string, key: string): void => {
      rememberTerminalTurn(terminalTurnIdsRef.current, turnId);
      const entry = streamsRef.current.get(turnId);
      if (entry !== undefined) {
        entry.close();
        streamsRef.current.delete(turnId);
      }
      setLiveBySession((previous) => {
        const state = previous[key];
        if (state === undefined || state.turn === null || state.turn.id !== turnId) {
          return previous;
        }
        return withState(
          previous,
          key,
          (current) => clearActiveTurn(current, "the server reported no active turn; reloaded the stored session"),
          () => createLiveState(),
        );
      });
      setActiveTurns((previous) => removeActiveTurn(previous, turnId));
      setStoppingIds((previous) => {
        if (!previous.has(turnId)) {
          return previous;
        }
        const next = new Set(previous);
        next.delete(turnId);
        return next;
      });
      refreshRef.current(key);
    },
    [],
  );

  // handleTurnFrame reduces one stream's frame into exactly one session state.
  const handleTurnFrame = React.useCallback(
    (streamTurnId: string, frame: StreamFrame): void => {
      lastFrameAtRef.current = Date.now();
      const key = sessionKeyForTurn(streamTurnId);
      if (key.length === 0) {
        return;
      }
      const entry = streamsRef.current.get(streamTurnId);
      if (entry !== undefined && frame.id !== null) {
        entry.cursor = frame.id;
      }
      setLiveBySession((previous) => withState(previous, key, (state) => reduceLive(state, frame), () => createLiveState()));
      switch (frame.type) {
        case "turn_started":
          refreshSessionsRef.current();
          break;
        case "turn_ended": {
          rememberTerminalTurn(terminalTurnIdsRef.current, streamTurnId);
          if (entry !== undefined) {
            entry.terminalSeen = true;
          }
          setActiveTurns((previous) => removeActiveTurn(previous, streamTurnId));
          setStoppingIds((previous) => {
            if (!previous.has(streamTurnId)) {
              return previous;
            }
            const next = new Set(previous);
            next.delete(streamTurnId);
            return next;
          });
          setStreamStates((previous) => ({ ...previous, [streamTurnId]: "idle" }));
          refreshRef.current(key);
          break;
        }
        case "stream_closed":
          rememberTerminalTurn(terminalTurnIdsRef.current, streamTurnId);
          if (entry !== undefined) {
            entry.terminalSeen = true;
          }
          break;
        case "context_reset":
          refreshSessionsRef.current();
          break;
        default:
          break;
      }
    },
    [setLiveBySession, sessionKeyForTurn],
  );

  // One stream per active turn (R8): turns are discovered from the poll or from
  // the local POST and the effect opens/closes exactly the streams that exist.
  const streamTargets = React.useMemo(() => {
    const targets: { readonly turnId: string; readonly key: string }[] = [];
    for (const [key, state] of Object.entries(liveBySession)) {
      if (state.turn !== null && !state.turn.pending) {
        targets.push({ turnId: state.turn.id, key });
      }
    }
    return targets;
  }, [liveBySession]);
  const streamTargetSignature = streamTargets.map((target) => `${target.turnId}:${target.key}`).join("|");
  const turnCursorsRef = React.useRef<Map<string, string>>(new Map());
  React.useEffect(() => {
    if (client === null) {
      return;
    }
    const wanted = new Map(streamTargets.map((target) => [target.turnId, target.key]));
    for (const [turnId, entry] of streamsRef.current) {
      if (!wanted.has(turnId)) {
        entry.close();
        streamsRef.current.delete(turnId);
        turnCursorsRef.current.delete(turnId);
      }
    }
    for (const [turnId, key] of wanted) {
      if (streamsRef.current.has(turnId)) {
        continue;
      }
      const cursor = turnCursorsRef.current.get(turnId) ?? "";
      setStreamStates((previous) => ({ ...previous, [turnId]: "connecting" }));
      const close = client.openEvents(
        { turn: turnId, ...(cursor.length > 0 ? { lastEventId: cursor } : {}) },
        {
          onEvent: (frame) => {
            if (frame.id !== null) {
              turnCursorsRef.current.set(turnId, frame.id);
            }
            handleTurnFrame(turnId, frame);
          },
          onOpen: () => {
            setStreamStates((previous) => ({ ...previous, [turnId]: "live" }));
            setLiveBySession((previous) =>
              withState(
                previous,
                key,
                (state) =>
                  state.reconnecting
                    ? {
                        ...state,
                        reconnecting: false,
                        notices: state.notices.filter((notice) => !notice.text.includes("event stream dropped")),
                      }
                    : state,
                () => createLiveState(),
              ),
            );
          },
          onIdle: () => {
            setStreamStates((previous) => ({ ...previous, [turnId]: "idle" }));
            settleTurn(turnId, key);
          },
          onReconnect: () => {
            setStreamStates((previous) => ({ ...previous, [turnId]: "reconnecting" }));
            setLiveBySession((previous) => withState(previous, key, (state) => setReconnecting(state, true), () => createLiveState()));
          },
          onClosed: (reason: StreamCloseReason) => {
            setStreamStates((previous) => ({ ...previous, [turnId]: reason === "gave-up" ? "offline" : "idle" }));
            streamsRef.current.delete(turnId);
            if (reason === "terminal") {
              return;
            }
            if (reason === "idle") {
              settleTurn(turnId, key);
              return;
            }
            // gave-up: keep the local turn, the poll will retry via the epoch.
            setStreamEpoch((epoch) => epoch + 1);
          },
          onError: (error: Error) => {
            setStreamStates((previous) => ({
              ...previous,
              [turnId]: error instanceof ApiError && (error.status === 401 || error.status === 403) ? "offline" : "reconnecting",
            }));
            if (error instanceof ApiError && (error.status === 401 || error.status === 403)) {
              setBanner({ message: "The page lost its session token; reload to reconnect.", actions: [] });
            }
          },
          probeActive: async (): Promise<"active" | "idle" | "unknown"> => {
            const turns = await probeTurns(client);
            const active = turns.some((turn) => turn.turn_id === turnId);
            return active ? "active" : "idle";
          },
        },
      );
      streamsRef.current.set(turnId, { close, cursor, terminalSeen: false, sessionKey: key });
    }
  }, [client, streamTargetSignature, streamEpoch, handleTurnFrame, settleTurn, probeTurns]);

  // R13: the elapsing labels tick while anything runs.
  React.useEffect(() => {
    if (totalRunning === 0) {
      return;
    }
    const timer = window.setInterval(() => {
      setClock(Date.now());
      setLiveBySession((previous) => {
        let changed = false;
        const next: Record<string, LiveState> = { ...previous };
        for (const [key, state] of Object.entries(previous)) {
          if (state.turn !== null) {
            next[key] = tickLive(state, Date.now());
            changed = true;
          }
        }
        return changed ? next : previous;
      });
    }, 1000);
    return () => {
      window.clearInterval(timer);
    };
  }, [totalRunning]);

  // R13 self-heal: a running turn whose question frame was lost renders the
  // server snapshot's pending question once (existing WEB-21 behaviour).
  React.useEffect(() => {
    if (client === null || activeTurns.length === 0) {
      return;
    }
    const id = window.setInterval(() => {
      if (healBusyRef.current || Date.now() - lastFrameAtRef.current < 5000) {
        return;
      }
      healBusyRef.current = true;
      void (async (): Promise<void> => {
        try {
          const turns = await probeTurns(client);
          for (const turn of turns) {
            if (turn.pending_question === null) {
              continue;
            }
            const key = sessionKey(turn.session_id);
            setLiveBySession((previous) =>
              withState(previous, key, (state) => healPendingQuestion(state, turn), () => createLiveState()),
            );
          }
          lastFrameAtRef.current = Date.now();
        } catch {
          lastFrameAtRef.current = Date.now();
        } finally {
          healBusyRef.current = false;
        }
      })();
    }, 1000);
    return () => {
      window.clearInterval(id);
    };
  }, [client, activeTurns, probeTurns]);

  // The Changes view refreshes the selected session detail.
  const refreshSession = React.useCallback((): void => {
    if (client === null || selectedIdRef.current === null) {
      return;
    }
    const id = selectedIdRef.current;
    void client
      .session(id)
      .then((detail) => {
        if (selectedIdRef.current === id) {
          setSession(detail);
          setSessionError(null);
        }
      })
      .catch((error: unknown) => {
        setBanner({ message: describeError(error), actions: [] });
      });
  }, [client]);

  // R2: fetch one older message page and prepend it without duplicates.
  const loadOlderMessages = React.useCallback((): void => {
    if (client === null || session === null || selectedIdRef.current === null || olderLoading) {
      return;
    }
    const cursor = session.next_cursor ?? null;
    if (!canLoadOlder(session) || cursor === null || cursor.length === 0) {
      return;
    }
    setOlderLoading(true);
    void client
      .session(selectedIdRef.current, { before: cursor })
      .then((page) => {
        setSession((previous) => (previous === null ? previous : prependOlderPage(previous, page)));
      })
      .catch((error: unknown) => {
        setBanner({ message: `Could not load older messages: ${describeError(error)}`, actions: [] });
      })
      .finally(() => {
        setOlderLoading(false);
      });
  }, [client, session, olderLoading]);

  // R3: the composer selector edits the SELECTED session's approval_mode
  // (PATCH /api/sessions/{id}); other sessions keep their own mode.
  const sessionApproval: ApprovalPolicy = session?.approval_mode ?? approvalMode;
  const changeApproval = React.useCallback(
    (mode: ApprovalPolicy, targetSessionId?: string): void => {
      // F8: when this is called from an answer that may arrive after the user
      // switched sessions, the target id is captured at answer time.
      const sessionId = targetSessionId !== undefined && targetSessionId.length > 0 ? targetSessionId : selectedIdRef.current;
      if (sessionId === null) {
        return;
      }
      setSession((previous) => (previous !== null && previous.id === sessionId ? { ...previous, approval_mode: mode } : previous));
      applyToProjectSources((projects) =>
        projects.map((project) => ({
          ...project,
          sessions: project.sessions.map((summary) =>
            summary.id === sessionId ? { ...summary, approval_mode: mode } : summary,
          ),
        })),
      );
      const patch = client?.patchSession;
      if (client === null || patch === undefined) {
        return;
      }
      // F2: S3 may not be merged yet. A rejected approval_mode write (400/404/
      // 405/409/501) just means the server does not advertise it; the optimistic
      // selector stays and no error banner is shown.
      void patch.call(client, sessionId, { approval_mode: mode }).catch((error: unknown) => {
        if (!isApprovalWriteUnsupported(error)) {
          // Any other failure also keeps the local choice rather than flipping
          // the selector back under the user.
          return;
        }
      });
    },
    [client],
  );

  // Send one turn in the selected session. Other sessions may keep running:
  // one turn per session is the server rule, not a page-wide lock.
  const sendTurn = React.useCallback(
    (text: string, model: string): void => {
      if (client === null || session === null) {
        return;
      }
      const currentKey = sessionKey(selectedIdRef.current);
      const currentLive = liveBySessionRef.current[currentKey];
      const serverTurns = activeTurnsRef.current;
      if ((currentLive?.turn ?? null) !== null || turnForSession(serverTurns, selectedIdRef.current) !== null) {
        setBanner({
          message: "A turn is already running in this session; stop it before starting another one.",
          actions: [],
        });
        return;
      }
      const continueSession = selectedIdRef.current;
      // A new session goes only to the folder the user chose; a stored one
      // keeps its own folder.
      const chosen = newSessionWorkspace(continueSession, draftWorkspaceRef.current, session.cwd);
      if (continueSession === null && chosen === null) {
        setBanner({ message: "Choose where this session works before sending.", actions: [] });
        return;
      }
      const workspace = chosen ?? currentWorkspaceRef.current;
      if (continueSession === null) {
        const other = workspaceHasRunningTurn(serverTurns, workspace);
        if (other !== null) {
          setBanner({ message: "Another turn is running in this folder.", actions: [] });
        }
      }
      pendingSessionRef.current = null;
      // WEB-24 F6: a brand-new session shows its row and title immediately,
      // before POST /api/turns returns the real session id.
      const newTitle = optimisticSessionTitle(text);
      if (continueSession === null) {
        setOptimisticSession({ id: OPTIMISTIC_SESSION_ID, title: newTitle, workspace });
        setSession((previous) => ({
          ...(previous ?? draftSession()),
          title: newTitle,
          status: "active",
        }));
      }
      setLiveBySession((previous) =>
        withState(
          previous,
          currentKey,
          () => setOptimisticUser(beginTurn(continueSession ?? "", Date.now()), text),
          () => createLiveState(),
        ),
      );
      void client
        .createTurn({
          text,
          model,
          approval: approvalForTurn(session?.approval_mode, approvalMode),
          effort,
          ...(continueSession !== null ? { session_id: continueSession } : workspace.length > 0 ? { workspace } : {}),
        })
        .then((created) => {
          const createdKey = sessionKey(created.session_id.length > 0 ? created.session_id : continueSession);
          if (created.session_id.length > 0) {
            pendingSessionRef.current = created.session_id;
            // Replace the synthetic row id with the created session id; the
            // next sessions refresh removes the optimistic state entirely.
            setOptimisticSession((previous) =>
              replaceOptimisticSessionId(previous, created.session_id, optimisticSessionTitle(text)),
            );
          }
          setLiveBySession((previous) => {
            let next: SessionLiveMap = previous;
            if (createdKey !== currentKey && previous[currentKey] !== undefined) {
              next = moveState(next, currentKey, createdKey);
            }
            return withState(
              next,
              createdKey,
              (state) => markTurnId(state, created.turn_id, created.session_id.length > 0 ? created.session_id : continueSession ?? ""),
              () => createLiveState(),
            );
          });
          if (created.session_id.length > 0 && selectedIdRef.current === continueSession) {
            const known = selectedIdRef.current;
            if (known !== created.session_id) {
              skipSessionLoadRef.current = created.session_id;
              setSelectedId(created.session_id);
              setSession({
                ...draftSession(),
                id: created.session_id,
                title: Array.from(text).slice(0, 80).join(""),
                status: "active",
              });
              setTab("chat");
            } else {
              setSession((previous) => (previous !== null ? { ...previous, status: "active" } : previous));
            }
            refreshSessionsRef.current();
          } else {
            refreshSessionsRef.current();
          }
        })
        .catch((error: unknown) => {
          setOptimisticSession(null);
          setLiveBySession((previous) =>
            withState(previous, currentKey, (state) => abandonTurn(state), () => createLiveState()),
          );
          // 0.7.1 A11: the request is named, the draft comes back and Retry
          // sends the same text again.
          setComposerDraft((previous) => ({ text, nonce: (previous?.nonce ?? 0) + 1 }));
          setBanner({
            message: describeError(error),
            actions: [
              {
                label: "Retry",
                onClick: () => {
                  setBanner(null);
                  setComposerDraft((previous) => ({ text: "", nonce: (previous?.nonce ?? 0) + 1 }));
                  sendTurnRef.current(text, model);
                },
              },
            ],
          });
        });
    },
    [client, session, approvalMode, effort, boot],
  );
  sendTurnRef.current = (text: string, model: string): void => {
    lastModelRef.current = model;
    sendTurn(text, model);
  };

  // Stop one turn by id (used by the top bar, sidebar rows and the chat).
  const stopTurnById = React.useCallback(
    (turnId: string): void => {
      if (client === null || stoppingRef.current.has(turnId)) {
        return;
      }
      setStoppingIds((previous) => new Set(previous).add(turnId));
      void client
        .cancelTurn(turnId)
        .catch((error: unknown) => {
          setStoppingIds((previous) => {
            if (!previous.has(turnId)) {
              return previous;
            }
            const next = new Set(previous);
            next.delete(turnId);
            return next;
          });
          if (error instanceof ApiError && (error.status === 404 || error.code === "not_found")) {
            const key = sessionKeyForTurn(turnId);
            settleTurn(turnId, key);
            return;
          }
          setBanner({ message: `Could not stop the turn: ${describeError(error)}`, actions: [] });
        });
    },
    [client, settleTurn, sessionKeyForTurn],
  );

  // v0.8: stop one read-only scout of the selected session's running turn;
  // the main agent and the other scouts go on.
  const stopAgent = React.useCallback(
    (agentId: string): void => {
      const key = sessionKey(selectedIdRef.current);
      const current = liveBySessionRef.current[key];
      const known = current?.turn !== null && current?.turn !== undefined && current.turn.id !== "pending" ? current.turn.id : null;
      const turnId = known ?? turnForSession(activeTurnsRef.current, selectedIdRef.current)?.turn_id ?? null;
      if (client === null || client.cancelAgent === undefined || turnId === null) {
        return;
      }
      setLiveFor(key, (state) => ({ ...state, agents: markAgentStopping(state.agents, agentId, true) }));
      void client.cancelAgent(turnId, agentId).catch((error: unknown) => {
        setLiveFor(key, (state) => ({ ...state, agents: markAgentStopping(state.agents, agentId, false) }));
        if (error instanceof ApiError && (error.status === 404 || error.code === "not_found")) {
          return;
        }
        setBanner({ message: `Could not stop the scout: ${describeError(error)}`, actions: [] });
      });
    },
    [client, setLiveFor],
  );

  // v0.9.0: rename one scout of the selected session's running turn; the id
  // stays the key, the page shows the name the server stored.
  const renameAgent = React.useCallback(
    (agentId: string, name: string): void => {
      const key = sessionKey(selectedIdRef.current);
      const current = liveBySessionRef.current[key];
      const known = current?.turn !== null && current?.turn !== undefined && current.turn.id !== "pending" ? current.turn.id : null;
      const turnId = known ?? turnForSession(activeTurnsRef.current, selectedIdRef.current)?.turn_id ?? null;
      if (client === null || client.renameAgent === undefined || turnId === null) {
        return;
      }
      void client
        .renameAgent(turnId, agentId, name)
        .then((stored) => {
          setLiveFor(key, (state) => ({ ...state, agents: markAgentRenamed(state.agents, agentId, stored) }));
        })
        .catch((error: unknown) => {
          setBanner({ message: `Could not rename the scout: ${describeError(error)}`, actions: [] });
        });
    },
    [client, setLiveFor],
  );

  const stopTurn = React.useCallback((): void => {
    const current = liveBySessionRef.current[sessionKey(selectedIdRef.current)];
    const known = current?.turn !== null && current?.turn !== undefined && current.turn.id !== "pending" ? current.turn.id : null;
    const server = turnForSession(activeTurnsRef.current, selectedIdRef.current);
    const target = known ?? server?.turn_id ?? null;
    if (target === null) {
      setBanner({ message: "The turn is still starting; press Stop again in a moment.", actions: [] });
      return;
    }
    stopTurnById(target);
  }, [stopTurnById]);

  const answerQuestion = React.useCallback(
    (decision: Decision, text?: string): void => {
      const key = sessionKey(selectedIdRef.current);
      const answeredSessionId = selectedIdRef.current;
      const current = liveBySessionRef.current[key];
      if (client === null || current === undefined || current.turn === null || current.question === null || answering) {
        return;
      }
      if (current.turn.id === "pending") {
        setBanner({ message: "The turn is still starting; answer the question again in a moment.", actions: [] });
        return;
      }
      const target = current.question;
      const choiceIndex = target.choices.findIndex((choice) => choice.decision === decision);
      // v0.8.2: a clarifying answer shows the option text, the typed answer or
      // "Skipped"; the typed text is sent only with option_4.
      const label =
        target.kind === "clarify"
          ? clarifyAnswerLabel(target, decision, text)
          : choiceIndex >= 0
            ? target.choices[choiceIndex]?.label ?? decisionLabel(decision)
            : decisionLabel(decision);
      const request =
        target.kind === "clarify" && decision === "option_4" && text !== undefined
          ? { question_id: target.question_id, decision, text }
          : { question_id: target.question_id, decision };
      setAnswering(true);
      void client
        .answer(current.turn.id, request)
        .then(() => {
          setAnswering(false);
          setLiveBySession((previous) =>
            withState(previous, key, (state) => recordAnswer(state, target, label), () => createLiveState()),
          );
          // R3: answering approve_all optimistically switches this session's
          // selector to Don't ask (never-auto questions never offer it).
          if (decision === "approve_all" && target.choices.some((choice) => choice.decision === "approve_all")) {
            changeApproval("all_safe", answeredSessionId ?? undefined);
          }
        })
        .catch((error: unknown) => {
          setAnswering(false);
          if (isExpiredQuestionError(error)) {
            setLiveBySession((previous) =>
              withState(previous, key, (state) => clearQuestion(state, target.question_id), () => createLiveState()),
            );
            setBanner({ message: "That question already expired; the turn may already be running.", actions: [] });
            return;
          }
          setBanner({ message: describeError(error), actions: [] });
        });
    },
    [client, answering, changeApproval],
  );

  const focusSession = React.useCallback((sessionId: string): void => {
    if (sessionId.length === 0) {
      return;
    }
    selectedIdRef.current = sessionId;
    setSelectedId(sessionId);
    setTab("chat");
    closeSidebarForNavigation();
    setPanelOpen(true);
  }, [closeSidebarForNavigation]);

  const selectSession = React.useCallback((id: string): void => {
    setSelectedId(id);
    closeSidebarForNavigation();
    setTab("chat");
  }, [closeSidebarForNavigation]);

  // New session stays available while other sessions run (R8): it only clears
  // the selection and prepares a fresh draft live state.
  const newSession = React.useCallback((): void => {
    setSelectedId(null);
    setDraftWorkspace(null);
    setSession(draftSession());
    setTrajectory(null);
    setTrajectoryError(null);
    setAnswering(false);
    setTab("chat");
    closeSidebarForNavigation();
    setLiveBySession((previous) => withState(previous, DRAFT_SESSION_KEY, () => createLiveState(), () => createLiveState()));
  }, [closeSidebarForNavigation]);

  // R5: "Open folder…" and the picker switch the current workspace; the next
  // "New session" starts there (POST /api/turns carries its workspace).
  const chooseWorkspace = React.useCallback(
    (path: string): void => {
      setPickerOpen(false);
      if (path.length === 0) {
        return;
      }
      // 0.7.1 A12: the folder is a sidebar project now, and after a reload.
      setOpenedFolders(rememberOpenedFolder(safeLocalStorage(), path));
      setChosenWorkspace(path);
      newSession();
      setDraftWorkspace(path);
    },
    [newSession],
  );

  // The project chooser: an existing project attributes the draft at once.
  const pickDraftProject = React.useCallback((path: string): void => {
    setChosenWorkspace(path);
    setDraftWorkspace(path);
    setBanner(null);
  }, []);

  const openSettings = React.useCallback((): void => {
    setSettingsOpen(true);
    closeSidebarForNavigation();
    setMenuOpen(false);
    loadSettings();
  }, [loadSettings, closeSidebarForNavigation]);

  // WEB-24 F1: both running controls drive the one right-hand Details panel.
  const requestDetailsPanel = React.useCallback((request: "toggle" | "open" | "close"): void => {
    setPanelOpen((current) => nextDetailsPanelOpen(current, request));
  }, []);

  // WEB-24 F6/F10: optimistic title fallback and the top-bar menu state.
  const pendingTitle = session !== null && session.title.trim().length > 0 ? session.title : (optimisticSession?.title ?? "");
  const toggleMenu = React.useCallback((): void => {
    setMenuOpen((open) => !open);
  }, []);
  const closeMenu = React.useCallback((): void => {
    setMenuOpen(false);
  }, []);

  // WEB-24 F4: optimistic project-pref saves (display only; server is
  // authoritative and the UI reverts on a real API error).
  const saveProjectPrefs = React.useCallback(
    (next: ProjectPrefsResponse, request: (() => Promise<unknown>) | null): void => {
      const previous = projectPrefs;
      setProjectPrefs(next);
      if (request === null || client === null) {
        return;
      }
      void request().catch((error: unknown) => {
        setProjectPrefs(previous);
        setBanner({ message: `Could not save the project layout: ${describeError(error)}`, actions: [] });
      });
    },
    [client, projectPrefs],
  );
  const renameProject = React.useCallback(
    (path: string, label: string): void => {
      const patch = prefPatchForRename(path, label);
      saveProjectPrefs(
        upsertProjectPref(projectPrefs, patch),
        client?.putProjectPref !== undefined ? () => client.putProjectPref?.(patch) ?? Promise.resolve(null) : null,
      );
    },
    [client, projectPrefs, saveProjectPrefs],
  );
  const moveProject = React.useCallback(
    (fromPath: string, toPath: string, nest: boolean): void => {
      if (nest) {
        if (!canNestProject(fromPath, toPath)) {
          setBanner({ message: "A project can only nest one level and not inside itself.", actions: [] });
          return;
        }
        const patch = prefPatchForParent(fromPath, toPath);
        saveProjectPrefs(
          upsertProjectPref(projectPrefs, patch),
          client?.putProjectPref !== undefined ? () => client.putProjectPref?.(patch) ?? Promise.resolve(null) : null,
        );
        return;
      }
      const order = reorderedPaths(topLevelOrder(sidebarProjects, projectPrefs), fromPath, toPath);
      saveProjectPrefs(
        withProjectOrder(projectPrefs, order),
        client?.setProjectOrder !== undefined ? () => client.setProjectOrder?.(order) ?? Promise.resolve(null) : null,
      );
    },
    [client, projectPrefs, saveProjectPrefs, sidebarProjects],
  );

  const refreshTrajectory = React.useCallback((): void => {
    if (client === null || selectedId === null) {
      return;
    }
    setTrajectoryLoading(true);
    setTrajectoryError(null);
    void client
      .trajectory(selectedId)
      .then((trail) => {
        setTrajectory(trail);
      })
      .catch((error: unknown) => {
        if (error instanceof ApiError && (error.status === 404 || error.status === 501)) {
          setTrajectory({ events: [] });
        } else {
          setTrajectoryError(describeError(error));
        }
      })
      .finally(() => {
        setTrajectoryLoading(false);
      });
  }, [client, selectedId]);

  // The Changes view refreshes the selected session detail (file changes and,
  // with R2, the newest message page).  // P1: run one Data-class command through POST /api/commands/run and render
  // the internal/result items as cards in the conversation column.
  const runCommand = React.useCallback(
    (name: string, args: readonly string[]): void => {
      if (client === null) {
        return;
      }
      if (runningCount(activeTurnsRef.current, liveBySessionRef.current) > 0) {
        setBanner({ message: "A turn is already running; stop it before running a command.", actions: [] });
        return;
      }
      const runner = client.runCommand;
      if (runner === undefined) {
        setBanner({ message: "This server does not expose the commands API.", actions: [] });
        return;
      }
      commandIdRef.current += 1;
      const run = beginCommandRun(`cmd-${commandIdRef.current}`, name, args);
      setCommandRuns((previous) => [run, ...previous].slice(0, 12));
      void runner
        .call(client, { name, args })
        .then((raw) => {
          const result = readCommandResult(raw);
          setCommandRuns((previous) =>
            previous.map((item) => (item.id === run.id ? finishCommandRun(item, result) : item)),
          );
        })
        .catch((error: unknown) => {
          setCommandRuns((previous) =>
            previous.map((item) => (item.id === run.id ? failCommandRun(item, describeError(error)) : item)),
          );
        });
    },
    [client],
  );

  const dismissCommandRun = React.useCallback((id: string): void => {
    setCommandRuns((previous) => previous.filter((run) => run.id !== id));
  }, []);

  const handleTerminalCommand = React.useCallback((command: CommandInfo): void => {
    setBanner({
      message: `/${command.name} is a terminal-only command; run it in the konsolai terminal.`,
      actions: [],
    });
  }, []);

  const handleUnknownCommand = React.useCallback((name: string): void => {
    setBanner({ message: `Unknown command /${name}.`, actions: [] });
  }, []);

  const beginRename = React.useCallback((target: SessionSummary): void => {
    setRenameId(target.id);
    setRenameValue(sessionTitleOf(target));
    setBanner(null);
  }, []);

  const cancelRename = React.useCallback((): void => {
    setRenameId(null);
    setRenameValue("");
  }, []);

  const commitRename = React.useCallback(
    (sessionId: string): void => {
      if (client === null) {
        return;
      }
      const checked = validateTitle(renameValue);
      if (!checked.ok) {
        setBanner({ message: checked.error ?? "Enter a title.", actions: [] });
        return;
      }
      const renamer = client.renameSession;
      if (renamer === undefined) {
        setBanner({ message: "This server does not expose session rename.", actions: [] });
        return;
      }
      setRenameBusy(true);
      void renamer
        .call(client, sessionId, checked.value)
        .then((raw) => {
          const stored = readRenamedTitle(raw, checked.value);
          applyToProjectSources((projects) => renameSessionInProjects(projects, sessionId, stored));
          setSession((previous) => (previous !== null && previous.id === sessionId ? { ...previous, title: stored } : previous));
          setRenameId(null);
          setRenameValue("");
          setRenameBusy(false);
        })
        .catch((error: unknown) => {
          setRenameBusy(false);
          setBanner({ message: `Could not rename the session: ${describeError(error)}`, actions: [] });
        });
    },
    [client, renameValue, applyToProjectSources],
  );

  const requestDeleteSession = React.useCallback((target: SessionSummary): void => {
    const followed = liveBySessionRef.current[sessionKey(target.id)]?.turn ?? null;
    const discovered = turnForSession(activeTurnsRef.current, target.id);
    if ((followed !== null && followed.sessionId === target.id) || discovered !== null) {
      setBanner({ message: "This session owns the running turn; stop it before deleting the session.", actions: [] });
      return;
    }
    setDeleteTarget(target);
    setDeleteBusy(false);
  }, []);

  const cancelDeleteSession = React.useCallback((): void => {
    if (!deleteBusy) {
      setDeleteTarget(null);
    }
  }, [deleteBusy]);

  const confirmDeleteSession = React.useCallback((): void => {
    if (client === null || deleteTarget === null) {
      return;
    }
    const remover = client.deleteSession;
    if (remover === undefined) {
      setDeleteTarget(null);
      setBanner({ message: "This server does not expose session delete.", actions: [] });
      return;
    }
    const deletedId = deleteTarget.id;
    const deletedTitle = sessionTitleOf(deleteTarget);
    setDeleteBusy(true);
    void remover
      .call(client, deletedId)
      .then(() => {
        setDeleteTarget(null);
        setDeleteBusy(false);
        const known = sidebarProjectsFor({
          readyProjects: boot.phase === "ready" ? boot.projects : null,
          workspaceData,
          optimistic: null,
        });
        applyToProjectSources((projects) => removeSessionFromProjects(projects, deletedId));
        if (selectedIdRef.current === deletedId) {
          const next = sessionIdAfterDelete(known, deletedId, selectedIdRef.current);
          if (next !== null) {
            setSelectedId(next);
          } else {
            setSelectedId(null);
            setSession(draftSession());
            setTrajectory(null);
            setTrajectoryError(null);
            setTab("chat");
          }
        }
        setBanner({ message: `Deleted “${deletedTitle}”. Remembered facts were kept.`, actions: [] });
      })
      .catch((error: unknown) => {
        setDeleteTarget(null);
        setDeleteBusy(false);
        setBanner({ message: `Could not delete the session: ${describeError(error)}`, actions: [] });
      });
  }, [client, deleteTarget, boot, workspaceData, applyToProjectSources]);

  // P4: the clear dialog asks GET /api/sessions/clear for the exact scopes and
  // confirmation phrases, then POSTs the phrase the user typed.
  const openClearDialog = React.useCallback((): void => {
    if (client === null) {
      return;
    }
    setClearOpen(true);
    setClearMetadata(null);
    setClearError(null);
    setClearTyped("");
    setClearIncludeFacts(false);
    setClearScope("project");
    const fetchMeta = client.clearHistoryMetadata;
    if (fetchMeta === undefined) {
      setClearLoading(false);
      setClearError("This server does not expose the clear-history API.");
      return;
    }
    setClearLoading(true);
    void fetchMeta
      .call(client)
      .then((raw) => {
        const metadata = readClearMetadata(raw);
        if (metadata === null) {
          setClearError("The clear-history metadata could not be read.");
          return;
        }
        setClearMetadata(metadata);
        setClearIncludeFacts(metadata.includeFactsDefault);
        if (metadata.scopes.length > 0) {
          const first = metadata.scopes[0];
          if (first !== undefined) {
            setClearScope(first.scope);
          }
        }
      })
      .catch((error: unknown) => {
        setClearError(describeError(error));
      })
      .finally(() => {
        setClearLoading(false);
      });
  }, [client]);

  const cancelClearDialog = React.useCallback((): void => {
    if (!clearBusy) {
      setClearOpen(false);
    }
  }, [clearBusy]);

  const confirmClear = React.useCallback((): void => {
    if (client === null || clearMetadata === null) {
      return;
    }
    const scopeInfo = clearMetadata.scopes.find((info) => info.scope === clearScope);
    if (scopeInfo === undefined) {
      setClearError("Choose a scope to clear.");
      return;
    }
    const typed = clearTyped.trim();
    if (typed !== scopeInfo.confirm) {
      setClearError(`Type “${scopeInfo.confirm}” exactly to confirm.`);
      return;
    }
    const clearer = client.clearSessions;
    if (clearer === undefined) {
      setClearError("This server does not expose the clear-history API.");
      return;
    }
    setClearError(null);
    setClearBusy(true);
    void clearer
      .call(client, { scope: clearScope, include_facts: clearIncludeFacts, confirm: typed })
      .then((raw) => {
        const counts = readClearCounts(raw);
        setClearBusy(false);
        setClearOpen(false);
        setBanner({ message: clearSummaryText(clearScope, counts), actions: [] });
        // The cleared rows may include the selection: reconcile BOTH project
        // sources, then fall back only when the selection is gone.
        applyToProjectSources();
        void client
          .sessions()
          .then((sessions) => {
            const projects: readonly ProjectGroup[] = Array.isArray(sessions.projects) ? sessions.projects : [];
            const known = selectedIdRef.current;
            if (known !== null && findSession(projects, known) === null) {
              const next = firstSessionId(projects);
              if (next !== null) {
                setSelectedId(next);
              } else {
                setSelectedId(null);
                setSession(draftSession());
                setTrajectory(null);
                setTrajectoryError(null);
                setTab("chat");
              }
            }
          })
          .catch(() => undefined);
      })
      .catch((error: unknown) => {
        setClearBusy(false);
        setClearError(describeError(error));
      });
  }, [client, clearMetadata, clearScope, clearTyped, clearIncludeFacts, applyToProjectSources]);

  // Opening the trajectory tab loads it when the selection pass could not.
  React.useEffect(() => {
    if (tab !== "trajectory" || client === null || selectedId === null || trajectory !== null || trajectoryLoading) {
      return;
    }
    refreshTrajectory();
  }, [tab, client, selectedId, trajectory, trajectoryLoading, refreshTrajectory]);

  // Keyboard: ⌘/Ctrl+K search, ⌘/Ctrl+N new session, ? shortcuts,
  // Esc closes the overlay/sidebar or stops a turn.
  React.useEffect(() => {
    const onKeyDown = (event: KeyboardEvent): void => {
      if (dialogOpenRef.current) {
        // Dialogs own their key handling (Esc closes, Tab is trapped).
        return;
      }
      const command = event.metaKey || event.ctrlKey;
      if (event.key === "?" && !isTypingTarget(event.target) && !command) {
        event.preventDefault();
        setShowShortcuts(true);
        return;
      }
      if (command && event.key.toLowerCase() === "k") {
        event.preventDefault();
        // The search field lives behind the Workspaces search button: open
        // it (it focuses itself when it appears) or focus it if already open.
        setSidebarSearchOpen(true);
        document.getElementById("session-search")?.focus();
        return;
      }
      if (command && event.key.toLowerCase() === "n") {
        event.preventDefault();
        newSession();
        return;
      }
      if (event.key === "Escape") {
        const target = event.target instanceof HTMLElement ? event.target : null;
        const tag = target !== null ? target.tagName.toLowerCase() : "";
        const focusInField =
          tag === "input" || tag === "textarea" || tag === "select" || (target !== null && target.isContentEditable);
        const focusIsComposer = target !== null && target.id === "composer-text";
        const action = escAction({
          menuOpen: menuOpenRef.current,
          settingsOpen: settingsOpenRef.current,
          pickerOpen: pickerOpenRef.current,
          shortcutsOpen: shortcutsOpenRef.current,
          dialogOpen: dialogOpenRef.current,
          focusInField,
          focusIsComposer,
          turnActive: turnActiveRef.current,
        });
        if (action === "close-menu") {
          event.preventDefault();
          setMenuOpen(false);
          return;
        }
        if (action === "close-shortcuts") {
          event.preventDefault();
          setShowShortcuts(false);
          return;
        }
        if (action === "stop-turn") {
          stopTurn();
        }
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => {
      window.removeEventListener("keydown", onKeyDown);
    };
  }, [stopTurn, newSession, sidebarOpen]);

  const restoreRegenSnapshot = React.useCallback((): void => {
    const snapshot = regenSnapshotRef.current;
    if (snapshot !== null) {
      setSession((previous) =>
        previous !== null && previous.id === snapshot.sessionId ? { ...previous, messages: snapshot.messages } : previous,
      );
      regenSnapshotRef.current = null;
    }
  }, []);

  // R2: POST /api/sessions/{id}/regenerate. The page removes the old answer
  // immediately, the GET decides whether the files-changed choice is needed,
  // and the new turn streams in the same session with the old user bubble.
  const startRegenerate = React.useCallback(
    (sessionId: string, undoFiles: boolean): void => {
      const regenApi = client?.regenerate;
      if (client === null || regenApi === undefined) {
        setRegenFilesChanged(null);
        setBanner({ message: "This server does not expose regenerate.", actions: [] });
        return;
      }
      setRegenFilesChanged(null);
      setRegenBusy(true);
      void regenApi
        .call(client, sessionId, { undo_files: undoFiles, model: lastModelRef.current })
        .then((created) => {
          setRegenBusy(false);
          regenSnapshotRef.current = null;
          const key = sessionKey(created.session_id.length > 0 ? created.session_id : sessionId);
          setLiveBySession((previous) =>
            withState(
              previous,
              key,
              (state) => markTurnId(state, created.turn_id, created.session_id.length > 0 ? created.session_id : sessionId),
              () => createLiveState(),
            ),
          );
          pendingSessionRef.current = created.session_id.length > 0 ? created.session_id : sessionId;
          refreshSessionsRef.current();
        })
        .catch((error: unknown) => {
          setRegenBusy(false);
          restoreRegenSnapshot();
          if (isUnsupportedEndpoint(error)) {
            setRegenerateUnavailable(true);
            return;
          }
          setBanner({ message: `Could not regenerate: ${describeError(error)}`, actions: [] });
        });
    },
    [client, restoreRegenSnapshot],
  );

  const closePicker = React.useCallback((): void => {
    setPickerOpen(false);
  }, []);
  const closeSettings = React.useCallback((): void => {
    setSettingsOpen(false);
  }, []);
  const closeShortcuts = React.useCallback((): void => {
    setShowShortcuts(false);
  }, []);
  // The @ routes take the server's project id, never a folder path. A folder
  // with a session (or the launch folder) is listed with its id; a folder only
  // opened here is registered with the server (idempotent) to get one.
  const sidebarProjectsRef = React.useRef(sidebarProjects);
  sidebarProjectsRef.current = sidebarProjects;
  const openedProjectIds = React.useRef<Map<string, string>>(new Map());
  const registerProject = React.useCallback(
    async (path: string): Promise<string | null> => {
      if (client?.openWorkspace === undefined) {
        return null;
      }
      try {
        const opened = readOpenedWorkspace(await client.openWorkspace(path));
        if (opened === null) {
          openedProjectIds.current.delete(path);
          return null;
        }
        openedProjectIds.current.set(path, opened.id);
        return opened.id;
      } catch {
        openedProjectIds.current.delete(path);
        return null;
      }
    },
    [client],
  );
  const listMentions = React.useCallback(
    async (workspace: string, query: string): Promise<unknown> => {
      if (client?.fileMentions === undefined) {
        return null;
      }
      const listed = projectIdFor(sidebarProjectsRef.current, workspace);
      if (listed !== null) {
        return client.fileMentions(listed, query);
      }
      const cached = openedProjectIds.current.get(workspace) ?? (await registerProject(workspace));
      if (cached === null) {
        return null;
      }
      try {
        return await client.fileMentions(cached, query);
      } catch (error) {
        // The server may have restarted and forgotten the folder: register it
        // once more and ask again.
        const fresh = await registerProject(workspace);
        if (fresh === null) {
          throw error;
        }
        return client.fileMentions(fresh, query);
      }
    },
    [client, registerProject],
  );
  const openMentionedFile = React.useCallback(
    (workspace: string, path: string): void => {
      const listed = projectIdFor(sidebarProjectsRef.current, workspace);
      void (listed !== null ? Promise.resolve(listed) : registerProject(workspace)).then((project) => {
        if (project === null) {
          return;
        }
        setOpenFile({ path, lineStart: null, lineEnd: null, project });
        setPanelOpen(true);
      });
    },
    [registerProject],
  );
  const cancelRegenerateDialog = React.useCallback((): void => {
    setRegenFilesChanged(null);
    restoreRegenSnapshot();
  }, [restoreRegenSnapshot]);
  const regenerate = React.useCallback((): void => {
    if (client === null) {
      return;
    }
    const sessionId = selectedIdRef.current;
    if (sessionId === null) {
      setBanner({ message: "Pick a session before regenerating.", actions: [] });
      return;
    }
    const current = liveBySessionRef.current[sessionKey(sessionId)];
    if ((current?.turn ?? null) !== null || turnForSession(activeTurnsRef.current, sessionId) !== null) {
      setBanner({ message: "A turn is running in this session; stop it before regenerating.", actions: [] });
      return;
    }
    const infoApi = client.regenerateInfo;
    if (infoApi === undefined || client.regenerate === undefined) {
      setRegenerateUnavailable(true);
      return;
    }
    setRegenBusy(true);
    void infoApi
      .call(client, sessionId)
      .then((raw) => {
        const info = readRegenerateInfo(raw);
        if (info === null) {
          setRegenBusy(false);
          setBanner({ message: "The regenerate check could not be read.", actions: [] });
          return;
        }
        if (info.running) {
          setRegenBusy(false);
          setBanner({ message: "A turn is running in this session; stop it first.", actions: [] });
          return;
        }
        if (!info.can_regenerate) {
          setRegenBusy(false);
          setBanner({ message: "The last answer cannot be regenerated.", actions: [] });
          return;
        }
        const messages = session !== null && Array.isArray(session.messages) ? session.messages : [];
        regenSnapshotRef.current = { sessionId, messages };
        setSession((previous) =>
          previous !== null && previous.id === sessionId
            ? { ...previous, messages: truncateAfterLastUserPrompt(previous.messages) }
            : previous,
        );
        setRegenBusy(false);
        if (info.files_changed > 0) {
          setRegenFilesChanged(info.files_changed);
          return;
        }
        startRegenerate(sessionId, false);
      })
      .catch((error: unknown) => {
        setRegenBusy(false);
        if (isUnsupportedEndpoint(error)) {
          setRegenerateUnavailable(true);
          return;
        }
        setBanner({ message: `Could not check regenerate: ${describeError(error)}`, actions: [] });
      });
  }, [client, session, startRegenerate]);

  // A3 file-link batch resolution must stay above every early return: React
  // requires the same hook order on the loading, error and ready phases.
  const filesEnabled = boot.phase === "ready" && boot.bootstrap.capabilities.files;
  // A3: resolve every file reference in the stored answer/narration in one
  // server-side batch, so unresolved paths stay plain text (never clickable).
  const [resolvedLinks, setResolvedLinks] = React.useState<ReadonlyMap<string, ResolvedFileLink>>(
    () => new Map<string, ResolvedFileLink>(),
  );
  // The session detail carries no cwd: a stored session's folder comes from
  // the workspaces list that groups it.
  const storedSessionFolder = session === null ? null : (session.cwd ?? sessionWorkspace(sidebarProjects, session.id));
  const linkWorkspaceRoot = storedSessionFolder ?? (boot.phase === "ready" ? boot.bootstrap.cwd : "");
  React.useEffect(() => {
    if (session === null || !filesEnabled) {
      setResolvedLinks(new Map<string, ResolvedFileLink>());
      return;
    }
    // One batch of at most FILE_RESOLVE_LIMIT paths, answer text first: the
    // server refuses a larger batch as a whole.
    const inputs = fileResolveInputs(session.messages, linkWorkspaceRoot);
    if (inputs.length === 0) {
      setResolvedLinks(new Map<string, ResolvedFileLink>());
      return;
    }
    let cancelled = false;
    const load = async (): Promise<void> => {
      try {
        const response = await fetch(`/api/sessions/${encodeURIComponent(session.id)}/files/resolve`, {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ paths: inputs }),
        });
        if (!response.ok) {
          return;
        }
        const payload: unknown = await response.json();
        const resolved = isRecord(payload) && Array.isArray(payload["resolved"]) ? payload["resolved"] : [];
        const next = new Map<string, ResolvedFileLink>();
        for (const raw of resolved) {
          if (!isRecord(raw)) {
            continue;
          }
          const path = typeof raw["path"] === "string" ? raw["path"] : "";
          const lineStart = typeof raw["line_start"] === "number" ? raw["line_start"] : 0;
          const lineEnd = typeof raw["line_end"] === "number" ? raw["line_end"] : 0;
          if (path.length === 0) {
            continue;
          }
          const start = lineStart > 0 ? lineStart : null;
          const end = lineEnd > 0 ? lineEnd : start;
          const display =
            start === null ? path : end !== null && end !== start ? `${path}:${start}-${end}` : `${path}:${start}`;
          next.set(`${path}|${start ?? ""}|${end ?? ""}`, { path, lineStart: start, lineEnd: end, display });
        }
        if (!cancelled) {
          setResolvedLinks(next);
        }
      } catch {
        // The page keeps plain text; a failed resolve must never break the answer.
      }
    };
    void load();
    return () => {
      cancelled = true;
    };
  }, [filesEnabled, session, linkWorkspaceRoot]);
  if (boot.phase === "loading") {
    // WEB-28 Q15: the boot brand lives inside StateViews now.
    return <LoadingApp />;
  }
  if (boot.phase === "error") {
    return (
      <BootError
        message={boot.message}
        onRetry={() => {
          setRetryKey((key) => key + 1);
        }}
      />
    );
  }

  const bootstrap = boot.bootstrap;


  // Without a working /api/status, a bootstrap model still "checking" is shown
  // as unknown (muted) instead of checking forever.
  const configuredModels: readonly ModelInfo[] = Array.isArray(bootstrap.models)
    ? bootstrap.models.filter((model): model is ModelInfo => model !== null && typeof model === "object")
    : [];
  const displayModels: readonly ModelInfo[] = statusFailed
    ? configuredModels.map((model) => (model.status === "checking" ? { ...model, status: "unknown" } : model))
    : statusModels !== null
      ? statusModels
          .filter(
            (model): model is StatusModel =>
              model !== null && typeof model === "object" && typeof model.name === "string" && typeof model.model === "string",
          )
          .map(({ name, model, remote, status }) => ({ name, model, remote, status }))
      : configuredModels;
  const noticeMemory: NoticeMemory = noticeMemoryRef.current.get(selectedKey) ?? new Map();
  noticeMemoryRef.current.set(selectedKey, noticeMemory);
  const visibleNotices = noticesOncePerSession(
    live.notices.filter((notice) => !isNoiseNotice(notice.text)),
    noticeMemory,
  );
  const normalizedSearch = search.trim().toLowerCase();
  const safeProjects = sidebarProjects.filter((project) => project !== null && typeof project === "object");
  // 0.7.1 A13: the resize widths reach the grid as CSS variables (CSSOM, so
  // the strict CSP needs no inline style exception).
  const shellStyle: Readonly<Record<string, string>> = {
    "--layout-sidebar-w": `${panelWidths.sidebar}px`,
    "--layout-panel-w": `${panelWidths.panel}px`,
  };
  const visibleProjects = applyProjectPrefs(mergeOptimisticSession(safeProjects, optimisticSession), projectPrefs)
    .map((project) => ({
      ...project,
      sessions: (Array.isArray(project.sessions) ? (project.sessions as readonly SessionSummary[]) : []).filter(
        (item) =>
          item !== null &&
          typeof item === "object" &&
          (normalizedSearch.length === 0 || (typeof item.title === "string" && item.title.toLowerCase().includes(normalizedSearch))),
      ),
    }))
    .filter((project) => project.sessions.length > 0 || normalizedSearch.length === 0);

  const displayMessages = displayMessagesFor(session, live.optimisticUser);
  const choices = projectChoices(applyProjectPrefs(mergeOptimisticSession(safeProjects, optimisticSession), projectPrefs));
  const draftChoice = draftWorkspace === null ? null : (choices.find((choice) => choice.path === draftWorkspace) ?? null);
  // A new session with no folder yet (and nothing sent) asks where it works.
  const choosingProject = selectedId === null && draftWorkspace === null && live.turn === null && live.optimisticUser === null;
  // "@" in the composer completes files of the folder this session works in:
  // the stored session's own folder, or the one chosen for a new session.
  const mentionWorkspace = newSessionWorkspace(
    selectedId,
    draftWorkspace,
    session !== null && session.id === selectedId ? storedSessionFolder : sessionWorkspace(sidebarProjects, selectedId),
  );
  const answeredQuestion = live.answered.length > 0 ? live.answered[live.answered.length - 1] ?? null : null;
  const storedEvents = trajectory !== null && Array.isArray(trajectory.events) ? trajectory.events : [];
  const trajectoryForView: TrajectoryResponse = {
    events: visibleTrajectory(storedEvents, [...live.trajectory, ...liveAgentTrajectory(live)], live.turn !== null),
  };
  // WEB-24 F12: the stored turn summary card data (no invented values).
  const turnSummary = buildTurnSummary({
    fileChanges: session !== null && Array.isArray(session.file_changes) ? session.file_changes : [],
    actions: session !== null && Array.isArray(session.actions) ? session.actions : [],
    events: storedEvents,
    stats: live.stats,
  });

  const agentScope = scope.kind === "agent";
  // WEB-33 group 3e: one chat page, scoped to the lead or one agent. The pure
  // selector returns the exact data for the ChatView, Trajectory, Changes,
  // composer and status bar below; no agent page is rendered anywhere.
  const scopeData = selectScopeData(scope, {
    agents,
    agentLive: live.agentLive,
    live,
    session,
    now: clock,
    turnActive,
    ...(linkWorkspaceRoot.length > 0 ? { workspaceRoot: linkWorkspaceRoot } : {}),
    approvalMode: sessionApproval,
    linkProps: {
      ...(linkWorkspaceRoot.length > 0 ? { workspaceRoot: linkWorkspaceRoot } : {}),
      resolveFileLinks: (reference) => {
        const key = `${reference.path}|${reference.lineStart ?? ""}|${reference.lineEnd ?? ""}`;
        return resolvedLinks.get(key) ?? null;
      },
      onOpenFile: (path: string, lineStart: number | null, lineEnd: number | null) => {
        if (session === null) {
          return;
        }
        setOpenFile({ path, lineStart, lineEnd, project: null });
        setPanelOpen(true);
      },
    },
    agentTurnId: selectedTurnId,
    sendLead: (text: string, model?: string) => {
      sendTurnRef.current(text, model ?? lastModelRef.current);
    },
    ...(client?.sendAgentMessage !== undefined
      ? { sendAgentMessage: (turnId: string, agentId: string, text: string) => client.sendAgentMessage!(turnId, agentId, text) }
      : {}),
    ...(client?.resumeAgentMessage !== undefined
      ? { resumeAgentMessage: (sessionId: string, agentId: string, text: string) => client.resumeAgentMessage!(sessionId, agentId, text) }
      : {}),
    onSendError: (error: unknown) => {
      const message =
        error instanceof ApiError && error.code === "conflict"
          ? "Another turn is running in this session."
          : describeApiError(error);
      setBanner({ message, actions: [] });
    },
    trajectory: trajectoryForView,
    agentNames,
    copy: (value: string) => {
      void copyText(value);
    },
    openTrajectory: () => {
      setTab("trajectory");
    },
    openChanges: () => {
      setTab("changes");
    },
  });


  return (
    <div className={shellClass(sidebarOpen, panelOpen)} style={shellStyle}>
      <a className="skip-link" href="#main">
        Skip to content
      </a>
      {sidebarOpen && !isOverlayLayout(windowWidth) ? (
        <ResizeHandle
          side="sidebar"
          width={panelWidths.sidebar}
          room={{ windowWidth, other: panelOpen ? panelWidths.panel : 0 }}
          onResize={(width) => resizePanel("sidebar", width)}
          onCommit={(width) => commitPanel("sidebar", width)}
        />
      ) : null}
      {panelOpen && !isOverlayLayout(windowWidth) ? (
        <ResizeHandle
          side="panel"
          width={panelWidths.panel}
          room={{ windowWidth, other: sidebarOpen ? panelWidths.sidebar : 0 }}
          onResize={(width) => resizePanel("panel", width)}
          onCommit={(width) => commitPanel("panel", width)}
        />
      ) : null}
      <Sidebar
        bootstrap={bootstrap}
        projects={visibleProjects}
        selectedId={selectedId}
        search={search}
        onSearch={setSearch}
        onSelect={selectSession}
        onNewSession={newSession}
        onClose={() => {
          toggleSidebar(false);
        }}
        onRenameSession={beginRename}
        onDeleteSession={requestDeleteSession}
        onClearHistory={openClearDialog}
        renameId={renameId}
        renameValue={renameValue}
        onRenameValueChange={setRenameValue}
        onRenameCommit={commitRename}
        onRenameCancel={cancelRename}
        actionsBusy={renameBusy || deleteBusy || clearBusy}
        runningSessions={runningSessions}
        runningViews={runningViews}
        onStopTurn={stopTurnById}
        onOpenFolder={() => {
          setPickerOpen(true);
        }}
        onOpenSettings={openSettings}
        runningPanelOpen={panelOpen}
        onToggleRunningPanel={() => {
          requestDetailsPanel("toggle");
        }}
        attentionTone={attention.tone}
        onRenameProject={renameProject}
        onMoveProject={moveProject}
        collapsedProjects={collapsedProjects}
        onToggleProject={(path: string) => {
          setCollapsedProjects((previous) => toggleCollapsed(previous, path));
        }}
        searchOpen={sidebarSearchOpen}
        onSearchOpenChange={setSidebarSearchOpen}
      />
      <button
        type="button"
        className="shell__backdrop"
        aria-label="Close sessions"
        onClick={() => {
          setSidebarOpen(false);
        }}
      />
      <main className="main" id="main">
        <TopBar
          bootstrap={bootstrap}
          session={session}
          tab={tab}
          turnActive={turnActive}
          waitingForAnswer={waitingForAnswer}
          stopping={selectedStopping || live.stopping}
          connection={selectedStreamState === "reconnecting" ? "reconnecting" : selectedStreamState === "offline" ? "offline" : null}
          runningViews={runningViews}
          panelOpen={panelOpen}
          titleOverride={pendingTitle}
          menuOpen={menuOpen}
          onToggleMenu={toggleMenu}
          onCloseMenu={closeMenu}
          onOpenSettings={openSettings}
          onTab={setTab}
          onToggleSidebar={() => {
            toggleSidebar(null);
          }}
          onNewSession={newSession}
          onStop={stopTurn}
          onTogglePanel={() => {
            requestDetailsPanel("toggle");
          }}
          agentGroups={agentGroups}
          agentTasks={agentTaskBoard}
          viewedAgentId={viewedAgentId}
          {...(openAgent !== undefined ? { onOpenAgent: openAgent } : {})}
          onOpenLead={() => {
            setScope({ kind: "lead" });
            setTab("chat");
          }}
          {...(stopAgent !== undefined ? { onStopAgent: stopAgent } : {})}
          {...(renameAgent !== undefined ? { onRenameAgent: renameAgent } : {})}
        />
        {boot.phase === "ready" && typeof boot.bootstrap.store_warning === "string" && boot.bootstrap.store_warning.trim().length > 0 ? (
          <div className="banner banner--error" role="status" aria-label="Memory store disabled">
            <span className="banner__text">{boot.bootstrap.store_warning.trim()}</span>
          </div>
        ) : null}
        {banner !== null ? (
          <div className="banner banner--error" role="alert">
            <span className="banner__text">{banner.message}</span>
            <span className="banner__actions">
              {banner.actions.map((action) => (
                <button
                  key={action.label}
                  type="button"
                  className="button button--ghost button--small"
                  onClick={() => {
                    action.onClick();
                  }}
                >
                  {action.label}
                </button>
              ))}
              <button
                type="button"
                className="button button--ghost button--small"
                onClick={() => {
                  setBanner(null);
                }}
              >
                Dismiss
              </button>
            </span>
          </div>
        ) : null}
        <div className="main__body">
          <ErrorBoundary
            key={tab}
            label={tab === "chat" ? "The conversation view" : tab === "trajectory" ? "The trajectory view" : "The changes view"}
          >
            {tab === "chat" ? (
              sessionError !== null ? (
                <div className="error-state" role="alert">
                  <h2>Could not load the session</h2>
                  <p>{sessionError}</p>
                  <button
                    type="button"
                    className="button button--primary"
                    onClick={() => {
                      setRetryKey((key) => key + 1);
                    }}
                  >
                    Retry
                  </button>
                </div>
              ) : choosingProject ? (
                <ProjectChooser
                  choices={choices}
                  onPick={pickDraftProject}
                  onBrowse={() => {
                    setPickerOpen(true);
                  }}
                />
              ) : (
                <ChatView
                  agents={agentScope ? [] : agents}
                  onOpenAgent={openAgent}
                  turnViews={scopeData.chat.turnViews ?? undefined}
                  {...(agentScope ? { composerDisabled: scopeData.chat.composerDisabled } : {})}
                  {...(selectedId === null && draftWorkspace !== null
                    ? {
                        draftWorkspace: { name: draftChoice?.name ?? basename(draftWorkspace), path: draftWorkspace },
                        onChangeDraftWorkspace: () => {
                          setDraftWorkspace(null);
                        },
                      }
                    : {})}
                  mentionWorkspace={mentionWorkspace}
                  listMentions={listMentions}
                  {...(mentionWorkspace !== null
                    ? {
                        onOpenMention: (path: string) => {
                          openMentionedFile(mentionWorkspace, path);
                        },
                      }
                    : {})}
                  bootstrap={bootstrap}
                  models={displayModels}
                  session={session}
                  loading={sessionLoading}
                  messages={displayMessages}
                  activity={agentScope ? [] : live.activity}
                  plan={agentScope ? null : live.plan}
                  question={agentScope ? null : live.question}
                  streamText={agentScope ? "" : live.streamText}
                  busyLabel={agentScope ? null : live.busyLabel}
                  stats={agentScope ? scopeData.chat.live.stats : live.stats}
                  liveCounts={agentScope ? null : liveTurnCounts(live)}
                  notices={agentScope ? [] : visibleNotices}
                  turnActive={agentScope ? scopeData.agent?.status === "running" : turnActive}
                  history={bootstrap.history}
                  answering={agentScope ? false : answering}
                  stopping={agentScope ? false : selectedStopping || live.stopping}
                  regenerateUnavailable={agentScope ? true : regenerateUnavailable}
                  outcome={agentScope ? scopeData.chat.live.outcome : live.outcome}
                  answeredQuestion={agentScope ? null : answeredQuestion}
                  approvalMode={sessionApproval}
                  effort={effort}
                  onEffortChange={setEffort}
                  onApprovalChange={changeApproval}
                  onSend={(text, model) => {
                    if (agentScope) {
                      scopeData.composer.send(text);
                      return;
                    }
                    sendTurnRef.current(text, model);
                  }}
                  now={clock}
                  {...(composerDraft !== undefined ? { draft: composerDraft } : {})}
                  {...(agentScope
                    ? {}
                    : {
                        onRetry: (text: string) => {
                          // A failed turn whose user message is already stored is
                          // replayed through regenerate: no second user message.
                          const stored = session !== null && session.id === selectedIdRef.current ? session.messages : null;
                          if (client?.regenerate !== undefined && retryRoute(stored, text) === "regenerate") {
                            regenerate();
                            return;
                          }
                          sendTurnRef.current(text, lastModelRef.current);
                        },
                      })}
                  onStop={stopTurn}
                  onAnswer={agentScope ? () => undefined : answerQuestion}
                  onRegenerate={agentScope ? () => undefined : regenerate}
                  regenerating={agentScope ? false : regenBusy}
                  workspaceRoot={linkWorkspaceRoot}
                  resolveFileLinks={(reference) => {
                    const key = `${reference.path}|${reference.lineStart ?? ""}|${reference.lineEnd ?? ""}`;
                    return resolvedLinks.get(key) ?? null;
                  }}
                  onOpenFile={(path, lineStart, lineEnd) => {
                    if (session === null) {
                      return;
                    }
                    setOpenFile({ path, lineStart, lineEnd, project: null });
                    setPanelOpen(true);
                  }}
                  onOpenTrajectory={() => {
                    setTab("trajectory");
                  }}
                  commands={commands}
                  commandRuns={commandRuns}
                  onRunCommand={runCommand}
                  onDismissCommandRun={dismissCommandRun}
                  onTerminalCommand={handleTerminalCommand}
                  onUnknownCommand={handleUnknownCommand}
                  live={agentScope ? scopeData.chat.live : live}
                  turnSummary={agentScope ? null : turnSummary}
                  planApproved={agentScope ? false : planApprovedFromLive(live) === true}
                  onOpenChanges={() => {
                    setTab("changes");
                  }}
                  onFocusRunning={() => {
                    setPanelOpen(true);
                  }}
                  hasOlder={agentScope ? false : canLoadOlder(session)}
                  loadingOlder={agentScope ? false : olderLoading}
                  {...(agentScope ? {} : { onLoadOlder: loadOlderMessages })}
                />
              )
            ) : tab === "trajectory" ? (
              <TrajectoryView
                trajectory={scopeData.trajectory.trajectory}
                session={session}
                loading={trajectoryLoading}
                error={trajectoryError}
                live={scopeData.trajectory.live}
                now={scopeData.trajectory.live ? clock : null}
                agentLanes={scopeData.trajectory.agentLanes}
                agentNames={scopeData.trajectory.agentNames}
                onOpenAgent={openAgent}
                onRefresh={refreshTrajectory}
                onBackToChat={() => {
                  setTab("chat");
                }}
              />
            ) : (
              <ChangesView
                session={scopeData.changes.session}
                liveChanges={scopeData.changes.liveChanges}
                streaming={scopeData.changes.streaming}
                loading={sessionLoading}
                error={sessionError}
                onRefresh={refreshSession}
                onBackToChat={() => {
                  setTab("chat");
                }}
              />
            )}
          </ErrorBoundary>
        </div>
      </main>
      {settingsOpen ? (
        <SettingsPage
          bootstrap={bootstrap}
          themes={themes}
          appearanceOptions={appearanceContract?.options ?? ["auto", "dark", "light"]}
          themeName={theme?.name ?? resolvedThemeName ?? DEFAULT_THEME_NAME}
          appearance={effectiveAppearance}
          dingEnabled={dingEnabled}
          onToggleDing={toggleDing}
          config={configData}
          configLoading={configLoading}
          configError={configError}
          savingKey={savingKey}
          models={modelsData}
          modelBusy={modelBusy}
          modelProbe={modelProbe}
          secrets={secretsData}
          profiles={profilesData}
          about={aboutData}
          section={settingsSection}
          onSection={setSettingsSection}
          onClose={closeSettings}
          onSaveConfig={saveConfigKey}
          onApplyTheme={applyTheme}
          onApplyAppearance={applyAppearance}
          onSaveSecret={saveSecretHandler}
          onSwitchProfile={switchProfileHandler}
          onProbeModel={probeModelHandler}
          onDeleteModel={deleteModelHandler}
          onSaveModel={saveModelHandler}
          onAddModel={addModelHandler}
        />
      ) : null}
      {pickerOpen ? (
        <WorkspacePicker
          initialPath={currentWorkspace}
          fsList={(query) => {
            const list = client?.fsList;
            if (list === undefined) {
              return Promise.reject(new Error("This server does not expose the file browser."));
            }
            return list.call(client, query);
          }}
          fsMkdir={(request) => {
            const mkdir = client?.fsMkdir;
            if (mkdir === undefined) {
              return Promise.reject(new Error("This server does not expose the file browser."));
            }
            return mkdir.call(client, request);
          }}
          {...(client?.fsWorkspace !== undefined
            ? {
                fsWorkspace: (path: string) => client.fsWorkspace?.(path) ?? Promise.resolve(null),
              }
            : {})}
          onCancel={closePicker}
          onOpen={chooseWorkspace}
        />
      ) : null}
      <RightPanel
        open={panelOpen}
        file={
          openFile !== null && (session !== null || openFile.project !== null)
            ? {
                sessionId: session?.id ?? "",
                ...(openFileFetch !== undefined ? { fetchFile: openFileFetch } : {}),
                path: openFile.path,
                lineStart: openFile.lineStart ?? undefined,
                lineEnd: openFile.lineEnd ?? undefined,
                filesCapability: bootstrap.capabilities.files,
                onBack: () => {
                  setOpenFile(null);
                },
                onOpenChanges:
                  session !== null &&
                  session.file_changes.some(
                    (change) => change.path === openFile.path || change.path.endsWith("/" + openFile.path),
                  )
                    ? () => {
                        setOpenFile(null);
                        setTab("changes");
                      }
                    : undefined,
              }
            : null
        }
        plan={live.plan}
        live={live}
        views={runningViews}
        onFocus={focusSession}
        onStop={stopTurnById}
        agents={agents.map((agent) => agentRowView(agent, clock, turnActive))}
        onStopAgent={stopAgent}
        onRenameAgent={renameAgent}
        onOpenAgent={openAgent}
        onClose={() => {
          setOpenFile(null);
          setPanelOpen(false);
        }}
      />
      {regenFilesChanged !== null ? (
        <RegenerateDialog
          filesChanged={regenFilesChanged}
          busy={regenBusy}
          onUndoAndRegenerate={() => {
            const snapshot = regenSnapshotRef.current;
            if (snapshot !== null) {
              startRegenerate(snapshot.sessionId, true);
            }
          }}
          onKeepFilesAndRegenerate={() => {
            const snapshot = regenSnapshotRef.current;
            if (snapshot !== null) {
              startRegenerate(snapshot.sessionId, false);
            }
          }}
          onCancel={cancelRegenerateDialog}
        />
      ) : null}
      {deleteTarget !== null ? (
        <DeleteSessionDialog
          sessionTitle={sessionTitleOf(deleteTarget)}
          busy={deleteBusy}
          onConfirm={confirmDeleteSession}
          onCancel={cancelDeleteSession}
        />
      ) : null}
      {clearOpen ? (
        <ClearHistoryDialog
          metadata={clearMetadata}
          loading={clearLoading}
          error={clearError}
          scope={clearScope}
          typed={clearTyped}
          includeFacts={clearIncludeFacts}
          busy={clearBusy}
          onScopeChange={setClearScope}
          onTypedChange={setClearTyped}
          onIncludeFactsChange={setClearIncludeFacts}
          onConfirm={confirmClear}
          onCancel={cancelClearDialog}
        />
      ) : null}
      {showShortcuts ? (
        <ShortcutsOverlay onClose={closeShortcuts} />
      ) : null}
    </div>
  );
}

