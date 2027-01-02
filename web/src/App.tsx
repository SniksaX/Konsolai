import { PanelRight, Plus } from "lucide-react";
import * as React from "react";
import { readFlow } from "./home";
import { SIDES, onSide, readSide, sideOf, waitingBySide, waitingWords, writeSide } from "./side";
import { nowRows } from "./sessionRows";
import { readSubAgents } from "./subAgents";
import type { SubAgentsMode } from "./subAgents";
import type { AgentFlow } from "./home";
import { storedFlow, turnEnd } from "./turnEnd";
import type { PageUndo } from "./turnEnd";
import { readFileChanges } from "./diff";
import { lastTurnSeq, ofLastTurn } from "./undo";
import { ApiClient, ApiError, describeApiError, isApprovalWriteUnsupported, isExpiredQuestionError, isUnsupportedEndpoint } from "./api";
import type { WebClient } from "./api";
import type { Side } from "./side";
import { MenuButton } from "./components/Menu";
import { PageBar } from "./components/PageBar";
import { TeamCardPage } from "./components/TeamCard";
import type { CardDraft, TeamsClient } from "./components/TeamCard";
import { DayLine, MissingLine, TeamNew } from "./components/TeamNew";
import { WaitingList } from "./components/TeamRun";
import { TeamPath } from "./components/TeamPath";
import { TeamWork } from "./components/TeamWork";
import { buildConversation } from "./conversation";
import { LEAD, pageNow, whoAsks, withLive, withModelNames } from "./teamBoard";
import type { Board, BoardMember, TeamRun } from "./teamBoard";
import { teamTurns } from "./teamTurns";
import { toMember } from "./teamMember";
import { hasPicture } from "./memberPage";
import { NO_PLACE, cardsSaved, conversationState, dayWarning, dollars, dropTeamWords, generalOver, keepCard, keepTeamEdit, keepTeamWords, newCard, newWorker, placeName, questionsOf, readKeptCard, readPlace, readTeams, readTeamWords, teamOf, teamsAt, waitingRows, writePlace } from "./teams";
import type { KeptCard, Team, TeamPlace } from "./teams";
import { useTeamRuns, useTeams } from "./useTeams";
import { apiFetch } from "./key";
import { changedFileCount } from "./changeCount";
import { ChatView } from "./components/ChatView";
import { ContextMenuHost } from "./components/ContextMenu";
import { ShelfButton, ShelfPanel } from "./components/ShelfButton";
import { SideTabs } from "./components/SideTabs";
import { ToastHost, toast } from "./components/Toast";
import type { ComposerDraft } from "./components/Composer";
import { AppBar, AppOutputDialog } from "./components/AppBar";
import { AppView } from "./components/AppView";
import { DesignView } from "./components/DesignView";
import type { Level } from "./components/AppView";
import { ChangesView } from "./components/ChangesView";
import { ErrorBoundary } from "./components/ErrorBoundary";
import { ClearHistoryDialog, DeleteSessionDialog } from "./components/HistoryDialogs";
import { RegenerateDialog } from "./components/RegenerateDialog";
import { RightPanel } from "./components/RightPanel";
import { readTabEffort, writeTabEffort } from "./effort";
import type { EffortPreset } from "./effort";
import { markAgentRenamed, markAgentStopping, mergeAgents, readAgentRuns } from "./agents";
import { workspaceFetchFile } from "./components/FileView";
import { SettingsPage } from "./components/SettingsPage";
import { SetupScreen } from "./components/SetupScreen";
import { askForNotices, readNotices, workOf, writeNotices } from "./news";
import { useNews } from "./useNews";
import { alsoAtWork, followed, sentFrom } from "./generalLead";
import type { TeamAsk } from "./generalLead";
import { useAsks } from "./useGeneral";
import { GeneralWork } from "./components/GeneralWork";
import { TeamAskDock } from "./components/TeamAskDock";
import type { Mention } from "./quote";
import type { Look, SettingsSection } from "./components/SettingsPage";
import { WorkspacePicker } from "./components/WorkspacePicker";
import { fileResolveInputs } from "./markdown";
import type { ResolvedFileLink } from "./markdown";
import { Sidebar } from "./components/Sidebar";
import { cx } from "./format";
import { UndoDialog, sentence } from "./components/UndoDialog";
import { TopBar } from "./components/TopBar";
import type { LeadWay, ViewTab } from "./components/TopBar";
import { DeleteTeamDialog } from "./components/TeamsSide";
import type { UsageAnswer } from "./usage";
import { UsagePage } from "./components/UsagePage";
import { ProjectPage } from "./components/ProjectPage";
import { QuestionCard } from "./components/QuestionCards";
import type { ProjectsClient } from "./components/ProjectPage";
import { readRemoteHosts } from "./settings";
import { hearTabs, readOpenProject, readSharedProjects, writeOpenProject } from "./shared";
import type { OpenProject, SharedProject } from "./shared";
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
import { agentModels, boxModel, entryKey, modelKey } from "./composer";
import type { CommandRun } from "./commands";
import type { OptimisticSession } from "./history";
import { shelfOf, withOpened } from "./shelf";
import type { ShelfThing } from "./shelf";
import { APP_TAB, PAGE_TAB, fileTab, tabAfter, tabsOf, withTab, withoutTab } from "./sideTabs";
import { NO_LOOK, keepBeside, keepLook, readAddress, readBeside, readLook, readSpot } from "./spots";
import type { Address, OpenedFile, Spot } from "./spots";
import { dropUnsent, isNewOwner } from "./unsent";
import type { Keeper } from "./useFollow";
import { NO_SPOTS, useSpots } from "./useSpots";
import type { Spots } from "./useSpots";
import { selectScopeData } from "./scope";
import type { Scope } from "./scope";
import { copyText } from "./clipboard";
import {
  escAction,
  initialSidebarOpen,
  clampPanelWidth,
  isOverlayLayout,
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
  runningSessionToOpen,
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
import { canLoadOlder, keepOlderPages, prependOlderPage, truncateAfterLastUserPrompt } from "./session";
import { DEFAULT_THEME_NAME, effectiveThemeName, readAppearance, readThemePreference, readThemes, resolveTheme, isLightAppearance, themeVariables } from "./theme";
import {
  basename,
  homePath,
  chatsGroup,
  withChats,
  workspacesToProjects,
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
  reportedContext,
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
  moveState,
  needsAnswer,
  runningCount,
  runningSessionIds,
  runningTurnViews,
  shownOnly,
  sessionKey,
  turnForSession,
  withState,
  workspaceHasRunningTurn,
} from "./turns";
import type { SessionLiveMap } from "./turns";
import { START_APP_TOOL, isAlive } from "./apps";
import { useApps } from "./useApps";
import { useLiveTurns } from "./useLiveTurns";
import type { StreamState } from "./useLiveTurns";
import { answerLabel, answerRequest } from "./answer";
import { planApprovedFromLive } from "./plan";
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
import { loadPictures, storedPictures } from "./pictures";
import type { Picture } from "./pictures";
import { fromProject, readPicked } from "./pick";
import type { Picked } from "./pick";
import { retryRoute } from "./retry";
import { saveUseModel } from "./useModel";
import { readSetupSkipped, writeSetupSkipped } from "./setup";
import {
  beginBringBack,
  beginStartApp,
  beginTurn,
  clearQuestion,
  createLiveState,
  markTurnId,
  readActiveTurn,
  readActiveTurns,
  readRegenerateInfo,
  recordAnswer,
  setOptimisticUser,
  abandonTurn,
  settleStoredTurn,
  visibleTrajectory,
  liveAgentTrajectory,
} from "./live";
import type { LiveState } from "./live";
import { isRecord } from "./live";
import type {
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
  SessionPatch,
  SessionKind,
  SessionSummary,
  StatusModel,
  AboutResponse,
  ProfileInfo,
  SecretsResponse,
  StatusResponse,
  TrajectoryResponse,
  TurnCreated,
  UseModel,
} from "./types";

type BootState =
  | { readonly phase: "loading" }
  | { readonly phase: "error"; readonly message: string }
  | { readonly phase: "ready"; readonly bootstrap: Bootstrap; readonly projects: readonly ProjectGroup[] };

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

/** settingsError leaves the reason of a refused delete as the server says it. */
function settingsError(error: unknown): string {
  return error instanceof ApiError && error.status === 409 && error.message.length > 0 ? error.message : describeError(error);
}

function describeError(error: unknown): string {
  if (error instanceof ApiError) {
    // 0.7.1 A11: method, path, status and reason; a network failure says the
    // server could not be reached instead of "Failed to fetch".
    return describeApiError(error);
  }
  return errorMessage(error);
}

/** The id of a session that was not sent yet. */
const DRAFT_ID = "draft";

function draftSession(): SessionDetail {
  const now = new Date().toISOString();
  return {
    id: DRAFT_ID,
    title: "New session",
    status: "active",
    created_at: now,
    updated_at: now,
    messages: [],
    actions: [],
    file_changes: [],
  };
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

/** openedAddress is the place of a link that the user opened. After a reload the history knows more than the address. */
function openedAddress(): Address | null {
  return typeof window === "undefined" || readSpot(window.history.state) !== null ? null : readAddress(window.location.pathname);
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

const NO_TEAMS: readonly Team[] = [];
const NO_RUNS: readonly TeamRun[] = [];
const NO_MESSAGES: readonly Message[] = [];

/** The card of a team, a new team, or a card that is not saved yet. */
type TeamPage = { readonly kind: "card"; readonly id: number } | { readonly kind: "new" } | { readonly kind: "draft"; readonly draft: CardDraft; readonly nonce: number };

export function App(): React.ReactElement {
  const [retryKey, setRetryKey] = React.useState(0);
  const [client, setClient] = React.useState<WebClient | null>(null);
  const [boot, setBoot] = React.useState<BootState>({ phase: "loading" });
  const [setupSkipped, setSetupSkipped] = React.useState<boolean>(() => readSetupSkipped(safeSessionStorage()));
  const [search, setSearch] = React.useState("");
  const [selectedId, setSelectedId] = React.useState<string | null>(null);
  // WEB-24 F6: the sidebar/top-bar row of a brand-new session before the server
  // has created it; replaced by the real id once POST /api/turns returns.
  const [optimisticSession, setOptimisticSession] = React.useState<OptimisticSession | null>(null);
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
  const [noticesOn, setNoticesOn] = React.useState<boolean>(() => readNotices(safeLocalStorage()));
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
  // WEB-32 A3: the file opened from an answer/narration/action link. It stands
  // beside the page until it is closed, and is cleared per session.
  // A file picked with @ is read from its own project: a new session has no id yet.
  const [openFile, setOpenFile] = React.useState<OpenedFile | null>(null);
  const openFileProject = openFile?.project ?? null;
  // One reader per project: a new function each render would make the file view
  // fetch again on every render.
  const openFileFetch = React.useMemo(
    () => (openFileProject === null ? undefined : workspaceFetchFile(openFileProject)),
    [openFileProject],
  );
  const openFileSessionRef = React.useRef<string | null>(null);
  // The files with a tab at the right, and whether that side is put away. of: the
  // conversation that they belong to. list: the list stands there while no tab is open.
  const [beside, setBeside] = React.useState<{ readonly of: string | null; readonly tabs: readonly OpenedFile[]; readonly hidden: boolean; readonly list: boolean }>({ of: null, tabs: [], hidden: false, list: false });
  React.useEffect(() => {
    if (beside.of !== null && !isNewOwner(beside.of)) {
      keepLook(safeLocalStorage(), beside.of, { tabs: beside.tabs, hidden: beside.hidden });
    }
  }, [beside]);
  // The places for Back and Forward. What they are is known at the end of the render.
  const spotsRef = React.useRef<Spots>(NO_SPOTS);
  spotsRef.current = NO_SPOTS;
  const quiet = useSpots(spotsRef);
  React.useEffect(() => {
    // The first message makes the conversation: it takes the place of Home.
    if (selectedId === OPTIMISTIC_SESSION_ID) {
      quiet();
    }
  }, [selectedId, quiet]);
  const readingKeeper = React.useMemo<Keeper>(
    () => ({
      read: (page) => readLook(safeLocalStorage(), page).reading,
      keep: (page, reading) => {
        if (!isNewOwner(page)) {
          keepLook(safeLocalStorage(), page, { reading });
        }
      },
    }),
    [],
  );
  React.useEffect(() => {
    const current = session?.id ?? null;
    const keeps = current !== null && !isNewOwner(current);
    if (openFileSessionRef.current !== current) {
      openFileSessionRef.current = current;
      // On a narrow window a file covers the chat, so nobody finds it open.
      const kept = keeps && !isOverlayLayout(window.innerWidth) ? readLook(safeLocalStorage(), current).file : null;
      if (kept !== null) {
        quiet();
      }
      setOpenFile(kept);
      const look = keeps ? readLook(safeLocalStorage(), current) : NO_LOOK;
      setBeside({ of: current, tabs: kept !== null ? withTab(look.tabs, kept) : look.tabs, hidden: look.hidden, list: false });
      return;
    }
    if (openFile !== null) {
      // What is opened is also seen.
      setBeside((previous) => ({ ...previous, tabs: withTab(previous.tabs, openFile), hidden: false, list: false }));
    }
    if (keeps) {
      const opened = readLook(safeLocalStorage(), current).opened;
      keepLook(safeLocalStorage(), current, { file: openFile, ...(openFile !== null ? { opened: withOpened(opened, openFile) } : {}) });
    }
  }, [session?.id, openFile]);

  const [statusModels, setStatusModels] = React.useState<readonly StatusModel[] | null>(null);
  // The poll follows a changed setting; until it answers the bootstrap counts.
  const [statusSandbox, setStatusSandbox] = React.useState<Pick<StatusResponse, "sandbox" | "sandbox_why" | "sandbox_fix"> | null>(null);
  // An undo asked for in this page: it belongs to the turn that was the last one then.
  const [undoOpen, setUndoOpen] = React.useState(false);
  const [pageUndos, setPageUndos] = React.useState<Readonly<Record<string, { readonly turns: number; readonly undo: PageUndo; readonly note: string }>>>({});
  // The app whose output is open.
  const [outputOf, setOutputOf] = React.useState<{ readonly id: string; readonly command: string } | null>(null);
  // The app that is shown beside the chat. Hidden, it stays loaded.
  // It is the app of a project: its dev version comes in the same place.
  const [appShown, setAppShown] = React.useState<{ readonly project: string; readonly hidden: boolean } | null>(() =>
    readBeside(safeLocalStorage(), "app", (kept) => (typeof kept["project"] === "string" ? { project: kept["project"], hidden: kept["hidden"] === true || isOverlayLayout(window.innerWidth) } : null)),
  );
  React.useEffect(() => keepBeside(safeLocalStorage(), "app", appShown), [appShown]);
  // The page of a designer beside the chat. It opens by itself with its first picture, and a
  // close counts for the whole conversation.
  const [design, setDesign] = React.useState<{ readonly session: string; readonly member: string; readonly size: string; readonly open: boolean; readonly chosen?: boolean } | null>(() =>
    readBeside(safeLocalStorage(), "design", ({ session: of, member, size, open }) =>
      typeof of === "string" && typeof member === "string" && typeof size === "string" ? { session: of, member, size, open: open === true && !isOverlayLayout(window.innerWidth) } : null,
    ),
  );
  React.useEffect(() => keepBeside(safeLocalStorage(), "design", design), [design]);
  // The element picked in it. It waits above the message box of its session.
  // Marked parts of answers that wait for the next message, by conversation.
  const [mentions, setMentions] = React.useState<Readonly<Record<string, readonly Mention[]>>>({});
  const [pick, setPick] = React.useState<{
    readonly session: string;
    readonly picked: Picked;
    /** The app that still has the element, with the names of what is around it. */
    readonly from?: { readonly app: string; readonly names: readonly string[]; readonly up: number };
  } | null>(null);
  const [pickLevel, setPickLevel] = React.useState<(Level & { readonly app: string }) | null>(null);
  // Why the work of a "Keep nothing" could not come back, or its app not start, for the turn that was the last one then.
  const [bringErrors, setBringErrors] = React.useState<Readonly<Record<string, { readonly turns: number; readonly text: string }>>>({});
  const [statusFailed, setStatusFailed] = React.useState(false);
  const [approvalMode, setApprovalMode] = React.useState<ApprovalPolicy>("ask");
  // v0.9.0: the composer's effort preset, sent with every turn. The tab keeps it.
  const [effort, setEffort] = React.useState<EffortPreset>(() => readTabEffort(safeSessionStorage()));
  React.useEffect(() => writeTabEffort(safeSessionStorage(), effort), [effort]);
  const [answering, setAnswering] = React.useState(false);
  const [banner, setBanner] = React.useState<Banner | null>(null);
  // 0.7.1 A11: a failed send puts its text back in the composer.
  // It belongs to the session it was sent in.
  const [composerDraft, setComposerDraft] = React.useState<(ComposerDraft & { readonly session: string }) | undefined>(undefined);
  // The model of the box, as modelKey names it: every way to send uses it.
  const boxModelRef = React.useRef<string>("");
  const sendTurnRef = React.useRef<(text: string, model: string, pictures?: readonly Picture[], pick?: Picked | null) => void>(() => undefined);
  const [showShortcuts, setShowShortcuts] = React.useState(false);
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
  // The folder a new (draft) session works in, chosen in the message box.
  // While it is null nothing can be sent.
  const [draftWorkspace, setDraftWorkspace] = React.useState<string | null>(null);
  const draftWorkspaceRef = React.useRef<string | null>(null);
  draftWorkspaceRef.current = draftWorkspace;
  // The side of the sidebar while no session is open: what Home starts. An open
  // session decides the side itself (see side below).
  const [homeSide, setHomeSide] = React.useState<Side>(() => openedAddress()?.side ?? readSide(safeSessionStorage(), safeLocalStorage()));
  // Only a change of the side moves, and only for the time of the motion.
  const [sideMoves, setSideMoves] = React.useState(false);
  // The session last open on each side; null after "New session" or "New chat".
  const startTeamRef = React.useRef<Team | null>(null);
  const lastOpenRef = React.useRef<Record<Side, string | null>>({ chat: null, code: null, team: null });
  const sideRef = React.useRef<Side>(homeSide);
  const teamsList = useTeams(client);
  const teams = teamsList.state?.teams ?? NO_TEAMS;
  const teamsRef = React.useRef(teams);
  teamsRef.current = teams;
  const refreshTeamsRef = React.useRef(teamsList.refresh);
  refreshTeamsRef.current = teamsList.refresh;
  // The project whose teams are shown; null until the user or a conversation chose one.
  const [teamPlace, setTeamPlace] = React.useState<TeamPlace | null>(null);
  // The team of the start screen; null is the first one.
  const [startTeam, setStartTeam] = React.useState<number | null>(null);
  // A page of a team in the place of a conversation.
  const [teamPage, setTeamPage] = React.useState<TeamPage | null>(null);
  const teamPageRef = React.useRef(teamPage);
  teamPageRef.current = teamPage;
  // The card that is not saved yet. It stays for this tab when its page closes.
  const [firstKept] = React.useState(() => readKeptCard(safeLocalStorage()));
  const keptCardRef = React.useRef<KeptCard | null>(firstKept);
  const [, setKeptChanges] = React.useState(0);
  // The worker whose conversation the Work page opens with.
  const [workGoes, setWorkGoes] = React.useState<{ readonly to: string | null; readonly number: number }>({ to: null, number: 0 });
  const openMember = React.useCallback((to: string | null): void => setWorkGoes((previous) => ({ to, number: previous.number + 1 })), []);
  // The worker whose conversation is open there, or null.
  const [talksWith, setTalksWith] = React.useState<string | null>(null);
  const keepTeamCard = (kept: KeptCard | null): void => {
    keptCardRef.current = kept;
    keepCard(safeLocalStorage(), kept);
  };
  // Messages to a lead at work that the history does not have yet.
  const [saidToLead, setSaidToLead] = React.useState<Readonly<Record<string, readonly string[]>>>({});
  // A message that a general lead wrote. It waits in the box of that team.
  const [written, setWritten] = React.useState<(ComposerDraft & { readonly session: string }) | null>(null);
  const writtenCount = React.useRef(0);
  // The conversation of a general lead whose words the user took to a team. It follows that team.
  const [deleteTeam, setDeleteTeam] = React.useState<Team | null>(null);
  const [deletingTeam, setDeletingTeam] = React.useState(false);
  const fromGeneralRef = React.useRef<{ readonly general: string; readonly team: number | null; readonly session: string | null; /** What the general lead calls the work. */ readonly title?: string } | null>(null);
  const takeGeneral = (team: number | null, session: string | null): { readonly from_general?: string; readonly title?: string } => {
    const from = fromGeneralRef.current;
    if (from === null || session === null ? from?.team !== team || team === null : from.session !== session) {
      return {};
    }
    fromGeneralRef.current = null;
    return from === null ? {} : { from_general: from.general, ...(session === null && from.title !== undefined ? { title: from.title } : {}) };
  };
  // The choice of the user for each session; without one the setting counts.
  // It is saved with the session; here it is until the page reads it again.
  const [subAgentChoices, setSubAgentChoices] = React.useState<Readonly<Record<string, SubAgentsMode>>>({});
  const [modelPicks, setModelPicks] = React.useState<Readonly<Record<string, string>>>({});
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
  const [focusPath, setFocusPath] = React.useState<{ readonly path: string; readonly nonce: number } | null>(null);
  const [settingsOpen, setSettingsOpen] = React.useState(false);
  const [usageOpen, setUsageOpen] = React.useState(false);
  // The projects of the database; null when this server has none.
  const [sharedProjects, setSharedProjects] = React.useState<readonly SharedProject[] | null>([]);
  // Every answer about them counts up, so an open project page reads again too.
  const [projectStamp, setProjectStamp] = React.useState(0);
  // The project page. Its visit names it, because a new project gets its number while it is open.
  const [projectPage, setProjectPage] = React.useState<(OpenProject & { readonly visit: number }) | null>(() => {
    const open = readOpenProject(safeSessionStorage());
    return open === null ? null : { ...open, visit: 0 };
  });
  React.useEffect(() => {
    writeOpenProject(safeSessionStorage(), projectPage === null ? null : { id: projectPage.id, folder: projectPage.folder });
  }, [projectPage]);
  // The project that the next chat starts in.
  const [draftProject, setDraftProject] = React.useState<number | null>(null);
  // A project that is deleted, here or in another tab, is not one to start in.
  const knownProjectsRef = React.useRef<ReadonlySet<number>>(new Set());
  React.useEffect(() => {
    const ids = new Set((sharedProjects ?? []).map((project) => project.id));
    setDraftProject((previous) => (previous !== null && knownProjectsRef.current.has(previous) && !ids.has(previous) ? null : previous));
    knownProjectsRef.current = ids;
  }, [sharedProjects]);
  // Who wants a folder from the folder picker; null: a new session does.
  const [folderFor, setFolderFor] = React.useState<{ readonly asks: "team" | "project"; readonly pick: (path: string) => void } | null>(null);
  const [settingsSection, setSettingsSection] = React.useState<SettingsSection>("config");
  const [configData, setConfigData] = React.useState<ConfigResponse | null>(null);
  const [configLoading, setConfigLoading] = React.useState(false);
  const [configError, setConfigError] = React.useState<string | null>(null);
  const [savingKey, setSavingKey] = React.useState<string | null>(null);
  const [modelsData, setModelsData] = React.useState<ConfigModelsResponse | null>(null);
  const [modelBusy, setModelBusy] = React.useState<string | null>(null);
  const [modelProbe, setModelProbe] = React.useState<Readonly<Record<string, string>>>({});
  const [modelContext, setModelContext] = React.useState<Readonly<Record<string, number>>>({});
  const [secretsData, setSecretsData] = React.useState<SecretsResponse | null>(null);
  const [profilesData, setProfilesData] = React.useState<ProfileInfo | null>(null);
  const [aboutData, setAboutData] = React.useState<AboutResponse | null>(null);
  const [remoteHosts, setRemoteHosts] = React.useState<readonly string[] | null>(null);
  const [themeName, setThemeName] = React.useState("");
  const [appearanceMode, setAppearanceMode] = React.useState("");
  // A look that the settings show before it is saved.
  const [triedLook, setTriedLook] = React.useState<Look | null>(null);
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
  // The running turns of every session: polling, streams, live state and Stop.
  const {
    liveBySession,
    setLiveBySession,
    liveBySessionRef,
    setLiveFor,
    activeTurns,
    setActiveTurns,
    activeTurnsRef,
    stoppingIds,
    streamStates,
    clock,
    totalRunning,
    probeTurns,
    attachTurn,
    stopTurnById,
  } = useLiveTurns(client, selectedId, {
    onTurnSettled: (key) => {
      refreshRef.current(key);
      refreshAppsRef.current();
    },
    onSessionsChanged: () => {
      refreshSessionsRef.current();
    },
    unlisted: (sessionId) => teamOf(teams, sessionId) !== null || (session !== null && session.id === sessionId && session.team !== undefined && session.team !== null),
    onTurnAttached: (nextClient, active, select) => {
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
    onTokenLost: () => {
      setBanner({ message: "Konsolai refused this page. Open the link from your terminal again.", actions: [] });
    },
    onStopFailed: (error) => {
      setBanner({ message: `Could not stop the turn: ${describeError(error)}`, actions: [] });
    },
  });
  const projectsRef = React.useRef<readonly ProjectGroup[]>([]);
  const refreshAppsRef = React.useRef<() => void>(() => undefined);
  const dialogOpenRef = React.useRef(false);
  const settingsOpenRef = React.useRef(false);
  const pickerOpenRef = React.useRef(false);
  const shortcutsOpenRef = React.useRef(false);
  const turnActiveRef = React.useRef(false);
  const askedBranchRef = React.useRef<string | null>(null);
  const commandIdRef = React.useRef(0);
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
  dialogOpenRef.current = deleteTarget !== null || clearOpen || regenFilesChanged !== null || undoOpen || outputOf !== null;
  settingsOpenRef.current = settingsOpen;
  pickerOpenRef.current = pickerOpen;
  shortcutsOpenRef.current = showShortcuts;

  React.useEffect(() => {
    setRegenerateUnavailable(false);
  }, [selectedId]);

  // The live view shown in the conversation column is the selected session's
  // own state; background sessions keep their state untouched.
  const selectedKey = sessionKey(selectedId);
  const live: LiveState = liveBySession[selectedKey] ?? EMPTY_LIVE;
  const turnActive = live.turn !== null || turnForSession(activeTurns, selectedId) !== null;
  turnActiveRef.current = turnActive;
  const openTeamId = teamOf(teams, selectedId)?.id ?? (session !== null && session.id === selectedId ? (session.team?.id ?? null) : null);
  // A team without a project has no folder, like a chat.
  const isTeam = selectedId === null ? homeSide === "team" && teamsList.state?.on === true : openTeamId !== null;
  const shownPlace: TeamPlace =
    (openTeamId !== null ? (teams.find((team) => team.id === openTeamId)?.projectId ?? session?.team?.project_id ?? NO_PLACE) : teamPlace) ?? readPlace(teams, sharedProjects ?? [], safeLocalStorage());
  const isChat = session !== null && (session.id === DRAFT_ID ? homeSide === "chat" || (isTeam && shownPlace === NO_PLACE) : session.kind === "chat");
  const pendingQuestion = live.question ?? turnForSession(activeTurns, selectedId)?.pending_question ?? null;
  const waitingForAnswer = needsAnswer(pendingQuestion);
  // The teams have their own list.
  const runningViews = runningTurnViews(activeTurns, shownOnly(liveBySession, selectedKey), clock, stoppingIds).filter((view) => teamOf(teams, view.sessionId) === null);
  const runningSessions = runningSessionIds(activeTurns);
  const selectedServerTurn = turnForSession(activeTurns, selectedId);
  const selectedTurnId = live.turn?.id ?? selectedServerTurn?.turn_id ?? null;
  const selectedStopping = selectedTurnId !== null && stoppingIds.has(selectedTurnId);
  // v0.8: the session's stored scouts plus the running turn's live scouts.
  const storedAgents = React.useMemo(() => readAgentRuns(session?.agent_runs), [session]);
  const agents = React.useMemo(() => mergeAgents(storedAgents, live.agents), [storedAgents, live.agents]);
  const agentNames = React.useMemo(() => Object.fromEntries(agents.map((agent) => [agent.id, agent.name])), [agents]);
  React.useEffect(() => {
    // Another session has other agents: its chat opens on the lead.
    setScope({ kind: "lead" });
  }, [selectedId]);
  const openAgent = React.useCallback((agentId: string, all = false) => {
    setScope({ kind: "agent", id: agentId, all });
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
  // The card of the last check needs no answer, so it calls nobody.
  const asking = live.question ?? selectedServerTurn?.pending_question ?? null;
  const questionId = asking === null || !needsAnswer(asking) ? null : asking.question_id;

  // ---- R5/R9/R11: workspaces, settings and themes -------------------------
  // R11: the palette comes from the server (bootstrap.themes); the client only
  // maps page roles to CSS variables, so there is no baked-in palette table.
  const themes = React.useMemo(() => readThemes(boot.phase === "ready" ? boot.bootstrap.themes : undefined), [boot]);
  const themeContract = readThemePreference(boot.phase === "ready" ? boot.bootstrap.theme : undefined);
  const appearanceContract = readAppearance(boot.phase === "ready" ? boot.bootstrap.appearance : undefined);
  const savedAppearance = appearanceMode.length > 0 ? appearanceMode : appearanceContract?.current ?? "auto";
  const effectiveAppearance = triedLook?.appearance ?? savedAppearance;
  // WEB-24 F13: configured theme > bootstrap.theme.current > amber (never the
  // old stylesheet default).
  const resolvedThemeName = effectiveThemeName(themeName, themeContract?.current);
  const savedTheme = React.useMemo(() => resolveTheme(themes, resolvedThemeName), [themes, resolvedThemeName]);
  const theme = React.useMemo(() => (triedLook === null ? savedTheme : resolveTheme(themes, triedLook.theme)), [themes, savedTheme, triedLook]);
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

  const saveNotices = React.useCallback(async (on: boolean): Promise<string> => {
    const why = on ? await askForNotices() : "";
    if (why.length === 0) {
      setNoticesOn(on);
      writeNotices(safeLocalStorage(), on);
      toast("Settings saved");
    }
    return why;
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
  // A session stays on the side where it was created, so the open one decides.
  const openTeam = teamOf(teams, selectedId);
  const teamOfSession = session !== null && session.id === selectedId ? (session.team ?? null) : null;
  const openSide: Side | null =
    selectedId === null ? null : openTeam !== null || teamOfSession !== null ? "team" : (sideOf(sidebarProjects, selectedId) ?? (session?.id === selectedId ? (session.kind ?? "code") : null));
  // Without teams on this server the side goes back to Code.
  const teamsOn = teamsList.state?.on === true || (!teamsList.asked && homeSide === "team");
  const wantedSide = openSide ?? homeSide;
  const side: Side = wantedSide === "team" && !teamsOn && openSide !== "team" ? "code" : wantedSide;
  sideRef.current = side;
  const projectSourcesRef = React.useRef(sidebarProjects);
  projectSourcesRef.current = sidebarProjects;
  React.useEffect(() => {
    setHomeSide(side);
    writeSide(side, safeSessionStorage(), safeLocalStorage());
  }, [side]);
  React.useEffect(() => {
    if (selectedId !== null && openSide !== null) {
      lastOpenRef.current[openSide] = selectedId;
    }
  }, [selectedId, openSide]);
  React.useEffect(() => {
    if (!sideMoves) {
      return undefined;
    }
    const timer = window.setTimeout(() => setSideMoves(false), 500);
    return () => {
      window.clearTimeout(timer);
    };
  }, [sideMoves, side]);
  const refreshProjects = React.useCallback((): void => {
    if (client === null) {
      return;
    }
    if (client.listProjects === undefined) {
      setSharedProjects(null);
      return;
    }
    client.listProjects().then(
      (raw) => {
        setSharedProjects(readSharedProjects(raw));
        setProjectStamp((stamp) => stamp + 1);
      },
      (error: unknown) => {
        if (isUnsupportedEndpoint(error)) {
          setSharedProjects(null);
        }
      },
    );
  }, [client]);
  const refreshWorkspaces = React.useCallback((): void => {
    refreshProjects();
    refreshTeamsRef.current();
    if (client === null || client.workspaces === undefined) {
      return;
    }
    void client
      .workspaces()
      .then((raw) => {
        const parsed = readWorkspaces(raw);
        if (parsed !== null) {
          setWorkspaceData(parsed);
          setOptimisticSession((previous) => (previous !== null && findSession(workspacesToProjects(parsed), previous.id) !== null ? null : previous));
        }
      })
      .catch(() => undefined);
  }, [client, refreshProjects]);
  const refreshWorkspacesRef = React.useRef(refreshWorkspaces);
  refreshWorkspacesRef.current = refreshWorkspaces;

  // Another tab, or a terminal, can have changed a project or moved a session.
  React.useEffect(() => {
    if (boot.phase !== "ready") {
      return undefined;
    }
    refreshProjects();
    const back = (): void => {
      if (document.visibilityState === "visible") {
        refreshWorkspacesRef.current();
      }
    };
    document.addEventListener("visibilitychange", back);
    window.addEventListener("focus", back);
    const deaf = hearTabs(() => refreshWorkspacesRef.current());
    return () => {
      deaf();
      document.removeEventListener("visibilitychange", back);
      window.removeEventListener("focus", back);
    };
  }, [boot.phase, refreshProjects]);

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
          chats: transform([chatsGroup(previous.chats ?? [])])[0]?.sessions ?? [],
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

  // Read by itself, so that the other settings also show without it.
  React.useEffect(() => {
    if (settingsOpen) {
      void client?.getRemoteHosts?.().then((raw) => setRemoteHosts(readRemoteHosts(raw)), () => setRemoteHosts(null));
    }
  }, [client, settingsOpen]);

  const takeBackHost = (host: string): void => {
    setConfigError(null);
    void client?.takeBackRemoteHost?.(host).then((raw) => setRemoteHosts(readRemoteHosts(raw)), (error: unknown) => setConfigError(describeError(error)));
  };

  const saveConfigKey = React.useCallback(
    (key: string, value: unknown, failed: (message: string) => void = setConfigError): Promise<void> => {
      if (client === null) {
        return Promise.resolve();
      }
      if (client.setConfig === undefined) {
        failed("This server does not expose configuration writes.");
        return Promise.resolve();
      }
      setSavingKey(key);
      setConfigError(null);
      return client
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
          if (key !== "agent.flow") {
            toast("Settings saved");
          }
        })
        .catch((error: unknown) => {
          failed(describeError(error));
        })
        .finally(() => {
          setSavingKey(null);
        });
    },
    [client],
  );

  const changeFlow = React.useCallback(
    (flow: AgentFlow): void => {
      void saveConfigKey("agent.flow", flow, (message) => {
        setBanner({ message: `Could not change the flow: ${message}`, actions: [] });
      });
    },
    [saveConfigKey],
  );

  const saveLook = React.useCallback(
    (look: Partial<Look>): void => {
      // One after the other: both go into the same file, and an error of the first stays to read.
      let failed = false;
      const fail = (message: string): void => {
        failed = true;
        setConfigError(message);
      };
      void (async () => {
        if (look.theme !== undefined) {
          await saveConfigKey("ui.theme", look.theme, fail);
        }
        if (look.appearance !== undefined && !failed) {
          await saveConfigKey("ui.appearance", look.appearance, fail);
        }
      })();
    },
    [saveConfigKey],
  );

  // Which key is without a model is known by the server alone.
  const reloadSecrets = React.useCallback((): Promise<void> => {
    return (client?.getSecrets?.() ?? Promise.resolve(null)).then(
      (raw) => {
        const secrets = readSecrets(raw);
        if (secrets !== null) {
          setSecretsData(secrets);
        }
      },
      () => undefined,
    );
  }, [client]);

  const deleteSecretHandler = React.useCallback(
    (name: string): void => {
      if (client === null || client.deleteSecret === undefined) {
        setConfigError("This server does not expose key deletes.");
        return;
      }
      setConfigError(null);
      void client
        .deleteSecret(name)
        .catch((error: unknown) => {
          setConfigError(settingsError(error));
        })
        .then(reloadSecrets);
    },
    [client, reloadSecrets],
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
              ...previous,
              secrets: found
                ? secrets.map((secret) => (secret.name === name ? { ...secret, set: true } : secret))
                : [...secrets, { name, set: true }],
            };
          });
          return reloadSecrets();
        })
        .catch((error: unknown) => {
          setConfigError(describeError(error));
        });
    },
    [client, reloadSecrets],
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
          const reported = reportedContext(raw);
          if (reported !== null) {
            setModelContext((previous) => ({ ...previous, [name]: reported }));
          }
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

  /** The message box and the cards take a change of the models at once, not with the next poll. */
  const refreshModels = React.useCallback(async (): Promise<void> => {
    try {
      const status = await client?.status?.();
      if (status !== undefined) {
        setStatusModels(status.models);
      }
    } catch {
      // The next poll says what is wrong.
    }
  }, [client]);

  const deleteModelHandler = React.useCallback(
    (name: string, withKey: boolean): void => {
      if (client === null || client.deleteModel === undefined) {
        setConfigError("This server does not expose model deletes.");
        return;
      }
      setModelBusy(name);
      setConfigError(null);
      void client
        .deleteModel(name, withKey)
        .then((kept) => {
          if (kept.length > 0) {
            setBanner({ message: kept, actions: [] });
          }
        })
        .catch((error: unknown) => {
          setConfigError(settingsError(error));
        })
        // The model can be gone also when its key could not be deleted.
        .then(() => Promise.all([reloadModels(client), reloadSecrets()]))
        .then(([fresh]) => {
          setModelsData(fresh);
          return refreshModels();
        })
        .catch((error: unknown) => {
          setConfigError((before) => before ?? describeError(error));
        })
        .finally(() => {
          setModelBusy(null);
        });
    },
    [client, reloadSecrets, refreshModels],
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
          return refreshModels();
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
    (input: { readonly name: string; readonly model: string; readonly endpoint: string }, apiKey: string): void => {
      if (client === null || client.addModel === undefined) {
        setConfigError("This server does not expose model adds.");
        return;
      }
      void client
        .addModel(input)
        .then(() => {
          if (apiKey.trim().length > 0) {
            saveSecretHandler(input.name, apiKey);
          }
          loadSettings();
          return refreshModels();
        })
        .catch((error: unknown) => {
          setConfigError(describeError(error));
        });
    },
    [client, loadSettings, refreshModels, saveSecretHandler],
  );

  // Bootstrap: the production client is ApiClient; the dev-only mock module is
  // behind import.meta.env.DEV and is not part of the production bundle.
  const loadBoot = React.useCallback(async (isCancelled: () => boolean): Promise<void> => {
    try {
      const nextClient: WebClient = import.meta.env.DEV
        ? await import("./mock").then((module) => module.createMockClient())
        : new ApiClient();
      const [bootstrap, sessions, teamsRaw] = await Promise.all([
        nextClient.bootstrap(),
        nextClient.sessions(),
        // The page opened with Teams needs to know them before it picks a conversation.
        sideRef.current === "team" ? (nextClient.teams?.().catch(() => null) ?? null) : null,
      ]);
      if (isCancelled()) {
        return;
      }
      const projectGroups: readonly ProjectGroup[] = Array.isArray(sessions.projects) ? sessions.projects : [];
      setClient(nextClient);
      if (teamsRaw !== null) {
        teamsList.show(teamsRaw);
      }
      const bootTeams = readTeams(teamsRaw);
      const inTeams = sideRef.current === "team" && bootTeams?.on === true;
      if (!inTeams && sideRef.current === "team") {
        sideRef.current = "code";
        setHomeSide("code");
      }
      setApprovalMode(bootstrap.approval);
      setBoot({ phase: "ready", bootstrap, projects: projectGroups });
      const linked = openedAddress()?.session;
      if (linked !== undefined && selectedIdRef.current === null) {
        const found = linked !== null && (inTeams ? teamOf(bootTeams.teams, linked) !== null : sideOf(withChats(projectGroups), linked) !== null);
        selectedIdRef.current = found ? linked : null;
        setSelectedId(selectedIdRef.current);
        if (!found) {
          setSession(draftSession());
        }
        if (linked !== null && !found) {
          setBanner({ message: "The conversation of this address is not here any more.", actions: [] });
        }
      }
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
        bootstrapTurns = await probeTurns(nextClient);
      }
      if (isCancelled()) {
        return;
      }
      if (bootstrapTurns.length > 0) {
        setActiveTurns(bootstrapTurns);
        for (const turn of bootstrapTurns) {
          attachTurn(nextClient, turn, false);
        }
      }
      if (linked !== undefined) {
        return;
      }
      if (bootstrapTurns.length > 0 && !inTeams) {
        // A turn of the other side goes on there; the switch says when it waits.
        const groups = withChats(projectGroups);
        const running = bootstrapTurns
          .map((turn) => turn.session_id)
          .filter((id) => id.length > 0 && (sideOf(groups, id) ?? sideRef.current) === sideRef.current);
        const active = runningSessionToOpen(onSide(groups, sideRef.current), running, readLastSession(safeSessionStorage()));
        if (active !== null) {
          setSelectedId(active);
          return;
        }
      }
      // The poll effect may have attached while the probe above was in flight;
      // never overwrite a session that is already being shown.
      if (selectedIdRef.current !== null) {
        return;
      }
      if (inTeams) {
        const last = readLastSession(safeSessionStorage());
        const known = teamOf(bootTeams.teams, last) !== null;
        setSession(draftSession());
        if (known) {
          setSelectedId(last);
        }
        return;
      }
      // 0.7.1: the session this tab showed before the reload, else the most
      // recent one of any project (the server sorts groups by name). Only the
      // side that was shown last counts.
      const first = initialSessionId(onSide(withChats(projectGroups), sideRef.current), readLastSession(safeSessionStorage()));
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
          setStatusSandbox(response);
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
    // Two windows side by side are both visible: the one the user comes back to reads again.
    window.addEventListener("focus", onVisibility);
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
      window.removeEventListener("focus", onVisibility);
      document.removeEventListener("visibilitychange", onVisibility);
    };
  }, [client, retryKey]);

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
        // The sidebar reads the folders when the server has them, so the new row
        // may go only when it is in that list.
        if (client.workspaces === undefined) {
          setOptimisticSession((previous) => (previous !== null && findSession(projects, previous.id) !== null ? null : previous));
        }
        refreshWorkspacesRef.current();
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
          if (client.workspaces === undefined) {
            setOptimisticSession((previous) => (previous !== null && findSession(projects, previous.id) !== null ? null : previous));
          }
          refreshWorkspacesRef.current();
          if (turnSessionKey.length === 0) {
            setLiveFor(turnSessionKey, (previous) => ({ ...previous, optimisticUser: null, busyLabel: null, stopping: false }));
            setAnswering(false);
            return;
          }
          if (selectedIdRef.current === turnSessionKey) {
            const detail = await client.session(turnSessionKey);
            // The user can have opened another session meanwhile.
            if (selectedIdRef.current !== turnSessionKey) {
              return;
            }
            setSession((previous) => keepOlderPages(previous, detail));
            setSessionError(null);
            setSessionLoading(false);
            // F10: the stored detail now owns the conversation; drop the live
            // activity/trajectory/outcome so tool lines and the finished notice
            // are not shown twice. The plan/answered state stays for R4.
            // Konsolai can have begun the next turn by itself, and no list of running turns has
            // one of a team: join it here, or its question waits without a button.
            const running = readActiveTurn(detail.active_turn);
            if (running !== null) {
              attachTurn(client, running, false);
            } else {
              setLiveFor(turnSessionKey, (previous) => settleStoredTurn(previous));
            }
            setAnswering(false);
            try {
              const trail = await client.trajectory(turnSessionKey);
              if (selectedIdRef.current !== turnSessionKey) {
                return;
              }
              setTrajectory(trail);
              setTrajectoryError(null);
            } catch (error) {
              if (selectedIdRef.current !== turnSessionKey) {
                return;
              }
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
    [client, setLiveFor, attachTurn],
  );
  refreshRef.current = (turnSessionKey: string): void => {
    refreshAfterTurn(turnSessionKey);
    // The history has them now.
    setSaidToLead(({ [turnSessionKey]: _said, ...others }) => others);
  };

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
        // A new session takes the choice along with its first message.
        setSession((previous) => (previous !== null && previous.id === DRAFT_ID ? { ...previous, approval_mode: mode } : previous));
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
    (text: string, model: string, pictures: readonly Picture[] = [], sentPick: Picked | null = null): void => {
      if (client === null || session === null) {
        return;
      }
      const currentKey = sessionKey(selectedIdRef.current);
      const putBack = (): void => {
        setComposerDraft((previous) => ({ text, pictures, session: currentKey, nonce: (previous?.nonce ?? 0) + 1 }));
        if (sentPick !== null) {
          setPick((previous) => previous ?? { session: currentKey, picked: sentPick });
        }
      };
      const currentLive = liveBySessionRef.current[currentKey];
      const serverTurns = activeTurnsRef.current;
      const teaming = sideRef.current === "team";
      if ((currentLive?.turn ?? null) !== null || turnForSession(serverTurns, selectedIdRef.current) !== null) {
        const id = selectedIdRef.current;
        if (teaming && id !== null && client.tellLead !== undefined) {
          setSaidToLead((previous) => ({ ...previous, [id]: [...(previous[id] ?? []), text] }));
          setWritten(null);
          // Only the words go to a lead at work. The picked element stays for the next turn.
          if (sentPick !== null) {
            setPick((previous) => previous ?? { session: currentKey, picked: sentPick });
          }
          client.tellLead(id, text, takeGeneral(null, id).from_general).then(() => {
            setComposerDraft((previous) => (previous?.session === currentKey ? undefined : previous));
          }, (error: unknown) => {
            setSaidToLead((previous) => ({ ...previous, [id]: (previous[id] ?? []).filter((_one, at, all) => at !== all.lastIndexOf(text)) }));
            putBack();
            setBanner({ message: error instanceof ApiError && error.code === "idle" ? `${sentence(error.message)}` : describeError(error), actions: [] });
          });
          return;
        }
        putBack();
        setBanner({
          message: "A turn is already running in this session; stop it before starting another one.",
          actions: [],
        });
        return;
      }
      const continueSession = selectedIdRef.current;
      const team = teaming && continueSession === null ? startTeamRef.current : null;
      if (teaming && continueSession === null && team === null) {
        putBack();
        setBanner({ message: "Choose a team before you send.", actions: [] });
        return;
      }
      const chatting = !teaming && (continueSession === null ? homeSide : session.kind) === "chat";
      // A new session goes only to the folder the user chose; a stored one
      // keeps its own folder, and a chat has none.
      const chosen = chatting || teaming ? "" : newSessionWorkspace(continueSession, draftWorkspaceRef.current, session.cwd);
      if (continueSession === null && chosen === null) {
        putBack();
        setBanner({ message: "Choose where this session works before sending.", actions: [] });
        return;
      }
      const workspace = chosen ?? currentWorkspaceRef.current;
      if (continueSession === null && !teaming) {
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
        // A conversation with a team stands in none of the lists of Chat and Code.
        if (!teaming) setOptimisticSession({ id: OPTIMISTIC_SESSION_ID, title: newTitle, workspace, chat: chatting, ...(chatting && draftProject !== null ? { project: draftProject } : {}) });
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
          () => setOptimisticUser(beginTurn(continueSession ?? "", Date.now()), text, pictures, sentPick),
          () => createLiveState(),
        ),
      );
      setWritten(null);
      const general = teaming ? takeGeneral(team?.id ?? null, continueSession) : {};
      const create = (): ReturnType<WebClient["createTurn"]> =>
        client.createTurn(teaming ? { text, ...general, ...(continueSession !== null ? { session_id: continueSession } : team !== null ? { team: team.id } : {}), ...(sentPick !== null ? { pick: sentPick } : {}) } : {
          text,
          model,
          approval: approvalForTurn(session?.approval_mode, approvalMode),
          effort,
          ...(!chatting && subAgentChoices[currentKey] !== undefined ? { sub_agents: subAgentChoices[currentKey] } : {}),
          ...(continueSession !== null ? { session_id: continueSession } : chatting ? { kind: "chat" as const } : workspace.length > 0 ? { workspace } : {}),
          ...(sentPick !== null ? { pick: sentPick } : {}),
          ...(continueSession === null && chatting && draftProject !== null ? { project: draftProject } : {}),
        }, pictures);
      // A card that was changed a moment ago counts for this turn.
      void (teaming ? cardsSaved().then(create) : create())
        .then((created) => {
          setComposerDraft((previous) => (previous?.session === currentKey ? undefined : previous));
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
          if (createdKey !== currentKey) {
            setSubAgentChoices(({ [currentKey]: chosen, ...others }) => (chosen === undefined ? others : { ...others, [createdKey]: chosen }));
            // The session keeps the model that it started with.
            setModelPicks(({ [currentKey]: _chosen, ...others }) => (model.length === 0 ? others : { ...others, [createdKey]: model }));
          }
          if (created.session_id.length > 0 && selectedIdRef.current === continueSession) {
            const known = selectedIdRef.current;
            if (known !== created.session_id) {
              skipSessionLoadRef.current = created.session_id;
              setSelectedId(created.session_id);
              setSession({
                ...draftSession(),
                ...(session.approval_mode !== undefined ? { approval_mode: session.approval_mode } : {}),
                kind: chatting || (team !== null && team.projectId === null) ? "chat" : "code",
                ...(team !== null ? { team: { id: team.id, name: team.name, general: team.general, project_id: team.projectId } } : {}),
                id: created.session_id,
                title: optimisticSessionTitle(text),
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
          putBack();
          setBanner({
            message: describeError(error),
            actions: [
              {
                label: "Retry",
                onClick: () => {
                  setBanner(null);
                  setComposerDraft((previous) => ({ text: "", session: currentKey, nonce: (previous?.nonce ?? 0) + 1 }));
                  setPick((previous) => (previous?.picked === sentPick ? null : previous));
                  sendTurnRef.current(text, boxModelRef.current, pictures, sentPick);
                },
              },
            ],
          });
        });
    },
    [client, session, approvalMode, effort, boot, homeSide, subAgentChoices, draftProject],
  );
  sendTurnRef.current = (text: string, model: string, pictures?: readonly Picture[], sentPick?: Picked | null): void => {
    sendTurn(text, model, pictures, sentPick);
  };
  // Retry of a message as a new turn: its pictures and its pick go along, from this page or
  // from the stored message.
  const sendAgain = (text: string): void => {
    const id = selectedIdRef.current;
    const sent = liveBySessionRef.current[sessionKey(id)]?.optimisticPictures ?? [];
    const last = session !== null && session.id === id ? session.messages.filter((message) => message.role === "user").at(-1) : undefined;
    const same = id !== null && last?.content.trim() === text.trim();
    const stored = sent.length === 0 && same ? storedPictures(id, last.attachments) : [];
    const before = same ? readPicked(last.picked) : null;
    const again = liveBySessionRef.current[sessionKey(id)]?.optimisticPick ?? (before === null ? null : fromProject(before, session?.folder ?? ""));
    if (stored.length === 0) {
      sendTurnRef.current(text, boxModelRef.current, sent, again);
      return;
    }
    void loadPictures(stored)
      .then((pictures) => {
        if (selectedIdRef.current === id) {
          sendTurnRef.current(text, boxModelRef.current, pictures, again);
        }
      })
      .catch((error: unknown) => setBanner({ message: describeError(error), actions: [] }));
  };

  // A failed turn whose user message is already stored is replayed through
  // regenerate: no second user message.
  const retryTurn = (text: string): void => {
    const stored = session !== null && session.id === selectedIdRef.current ? session.messages : null;
    if (client?.regenerate !== undefined && retryRoute(stored, text) === "regenerate") {
      regenerate();
      return;
    }
    sendAgain(text);
  };

  // goOnTurn goes on with a turn whose connection dropped. Without a step there is
  // nothing to go on from, and the message is sent again.
  const goOnTurn = (text: string, worked: boolean): void => {
    if (worked) {
      sendTurnRef.current("continue", boxModelRef.current);
      return;
    }
    retryTurn(text);
  };

  // useOfferedModel saves the id that the server offers and sends the message again.
  const savingModelRef = React.useRef(false);
  const useOfferedModel = (use: UseModel, text: string): void => {
    if (client === null || savingModelRef.current) {
      return;
    }
    const id = selectedIdRef.current;
    savingModelRef.current = true;
    void saveUseModel(client, use)
      .then((fresh) => {
        setModelsData(fresh);
        void client.status?.().then((status) => setStatusModels(status.models)).catch(() => undefined);
        // The user can have opened another session meanwhile.
        if (selectedIdRef.current === id) {
          retryTurn(text);
        }
      })
      .catch((error: unknown) => setBanner({ message: describeError(error), actions: [] }))
      .finally(() => {
        savingModelRef.current = false;
      });
  };

  // followOwnTurn starts a turn without a message. The turn it belongs to stays
  // above its question.
  const followOwnTurn = React.useCallback((call: (id: string) => Promise<TurnCreated>, begin: (id: string, before: LiveState) => LiveState, brings: boolean): void => {
    const id = selectedIdRef.current;
    if (id === null || turnActiveRef.current) {
      return;
    }
    const before = liveBySessionRef.current[id];
    const turns = Array.isArray(session?.turns) ? session.turns.length : 0;
    // The line that an undo or an error left is about the old end.
    setPageUndos(({ [id]: _old, ...rest }) => rest);
    setBringErrors(({ [id]: _old, ...rest }) => rest);
    setLiveBySession((previous) => withState(previous, id, (state) => begin(id, state), () => createLiveState()));
    void call(id)
      .then((created) => {
        setLiveBySession((previous) => withState(previous, id, (state) => markTurnId(state, created.turn_id, id), () => createLiveState()));
        setSession((previous) => (previous !== null && previous.id === id ? { ...previous, status: "active", bring_back: false } : previous));
        refreshSessionsRef.current();
      })
      .catch((error: unknown) => {
        setLiveBySession((previous) =>
          withState(previous, id, (state) => (state.turn?.pending === true ? (before ?? createLiveState()) : state), () => createLiveState()),
        );
        setBringErrors((previous) => ({ ...previous, [id]: { turns, text: sentence(error instanceof ApiError ? error.message : describeError(error)) } }));
        // The work is gone, or another turn has it. After any other error a second try can help.
        if (brings && error instanceof ApiError && (error.status === 404 || error.status === 409)) {
          setSession((previous) => (previous !== null && previous.id === id ? { ...previous, bring_back: false } : previous));
        }
      });
  }, [session]);

  // "Bring it back" opens the last question of the session again.
  const bringBack = React.useCallback((): void => {
    if (client?.bringBack !== undefined) {
      followOwnTurn((id) => client.bringBack!(id), (id) => beginBringBack(id), true);
    }
  }, [client, followOwnTurn]);

  // "Start it" asks to start the app that the last turn built.
  const startApp = React.useCallback((other?: { readonly again?: string; readonly dev?: string }): void => {
    if (client?.startApp !== undefined) {
      setTab("chat");
      followOwnTurn((id) => client.startApp!(id, other), (id, before) => beginStartApp(id, before), false);
    }
  }, [client, followOwnTurn]);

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
        setBanner({ message: `Could not stop the sub-agent: ${describeError(error)}`, actions: [] });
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
          setBanner({ message: `Could not rename the sub-agent: ${describeError(error)}`, actions: [] });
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
      const label = answerLabel(target, decision, text);
      const request = answerRequest(target, decision, text);
      setAnswering(true);
      void client
        .answer(current.turn.id, request)
        .then(() => {
          setAnswering(false);
          setLiveBySession((previous) =>
            withState(previous, key, (state) => recordAnswer(state, target, label, undefined, decision, text), () => createLiveState()),
          );
          if (target.kind === "start_app") {
            // The server starts it just after the answer.
            window.setTimeout(() => refreshAppsRef.current(), 1000);
          }
          // R3: answering approve_all optimistically switches this session's
          // selector to Don't ask (never-auto questions never offer it).
          if (decision === "approve_all" && target.choices.some((choice) => choice.decision === "approve_all")) {
            changeApproval("all_safe", answeredSessionId ?? undefined);
          }
        })
        .catch((error: unknown) => {
          setAnswering(false);
          if (isExpiredQuestionError(error) && target.kind === "check_running") {
            return; // the check ended at the same moment
          }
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

  const showPlace = React.useCallback((place: TeamPlace): void => {
    setTeamPlace(place);
    writePlace(place, safeLocalStorage());
  }, []);
  const selectSession = React.useCallback((id: string): void => {
    const team = teamOf(teamsRef.current, id);
    const kind = team !== null ? "team" : sideOf(projectSourcesRef.current, id);
    if (team !== null) {
      showPlace(team.projectId ?? NO_PLACE);
    }
    setTeamPage(null);
    if (kind !== null && kind !== sideRef.current) {
      setSideMoves(true);
    }
    setSelectedId(id);
    setUsageOpen(false);
    setProjectPage(null);
    closeSidebarForNavigation();
    setTab("chat");
  }, [closeSidebarForNavigation, showPlace]);

  // Home stays available while other sessions run (R8): it only clears the
  // selection and prepares a fresh draft live state.
  const openHome = React.useCallback((): void => {
    setSelectedId(null);
    setUsageOpen(false);
    setProjectPage(null);
    setTeamPage(null);
    setWritten(null);
    setStartTeam(null);
    setDraftProject(null);
    setDraftWorkspace(null);
    setSession(draftSession());
    setTrajectory(null);
    setTrajectoryError(null);
    setAnswering(false);
    setTab("chat");
    setSubAgentChoices(({ [DRAFT_SESSION_KEY]: _chosen, ...others }) => others);
    setModelPicks(({ [DRAFT_SESSION_KEY]: _chosen, ...others }) => others);
    setLiveBySession((previous) => withState(previous, DRAFT_SESSION_KEY, () => createLiveState(), () => createLiveState()));
  }, []);
  const newSession = React.useCallback((): void => {
    lastOpenRef.current[sideRef.current] = null;
    openHome();
    closeSidebarForNavigation();
  }, [openHome, closeSidebarForNavigation]);

  // The other side opens on the session that was last open there, or on Home.
  // Nothing here waits for the server. On a narrow window the sidebar stays
  // open, because its list is what changed.
  const changeSide = React.useCallback(
    (next: Side): void => {
      if (next === sideRef.current) {
        return;
      }
      const last = lastOpenRef.current[next];
      setSideMoves(true);
      setHomeSide(next);
      setUsageOpen(false);
      setProjectPage(null);
      setTeamPage(null);
      // A first turn can run before the list has its session.
      if (last !== null && (sideOf(projectSourcesRef.current, last) === next || (next === "team" && teamOf(teamsRef.current, last) !== null) || turnForSession(activeTurnsRef.current, last) !== null)) {
        setSelectedId(last);
        setTab("chat");
      } else if (selectedIdRef.current !== null) {
        openHome();
      }
    },
    [openHome],
  );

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

  // The folder menu of the message box: a known folder attributes the draft at once.
  const pickDraftProject = React.useCallback((path: string): void => {
    setChosenWorkspace(path);
    setDraftWorkspace(path);
    setBanner(null);
  }, []);

  const openSettings = React.useCallback((): void => {
    setSettingsOpen(true);
    closeSidebarForNavigation();
    loadSettings();
  }, [loadSettings, closeSidebarForNavigation]);

  const closeUsage = React.useCallback((): void => {
    setUsageOpen(false);
  }, []);
  const openSidebar = React.useCallback((): void => {
    toggleSidebar(true);
  }, [toggleSidebar]);
  const closeFile = React.useCallback((): void => {
    setOpenFile(null);
  }, []);
  const loadUsage = React.useCallback(
    (days: 7 | 30, tz: string): Promise<UsageAnswer> =>
      client?.getUsage === undefined ? Promise.reject(new Error("This server does not count consumption.")) : client.getUsage(days, tz),
    [client],
  );
  /** The start screen of the teams of one project. */
  const openPlace = React.useCallback(
    (place: TeamPlace): void => {
      showPlace(place);
      lastOpenRef.current.team = null;
      openHome();
    },
    [openHome, showPlace],
  );
  const openTeamPage = React.useCallback(
    (page: TeamPage): void => {
      setUsageOpen(false);
      setProjectPage(null);
      setTeamPage(page);
      closeSidebarForNavigation();
    },
    [closeSidebarForNavigation],
  );
  /** A new conversation with this team. Nothing is sent. */
  const startWithTeam = React.useCallback(
    (team: Team): void => {
      if (sideRef.current !== "team") {
        setSideMoves(true);
      }
      setHomeSide("team");
      openPlace(team.projectId ?? NO_PLACE);
      setStartTeam(team.id);
      closeSidebarForNavigation();
    },
    [openPlace, closeSidebarForNavigation],
  );
  /** Puts a message of the general lead into the box of a team. The user sends it. */
  const writeToTeam = React.useCallback(
    (teamId: number, message: string): void => {
      const team = teamsRef.current.find((one) => one.id === teamId);
      if (team === undefined) {
        setBanner({ message: "This team is not there any more.", actions: [] });
        return;
      }
      const last = team.sessions[0];
      const general = selectedIdRef.current;
      fromGeneralRef.current = general === null ? null : { general, team: team.id, session: last?.id ?? null };
      if (last === undefined) {
        startWithTeam(team);
      } else {
        selectSession(last.id);
      }
      writtenCount.current += 1;
      setWritten({ text: message, session: sessionKey(last?.id ?? null), nonce: writtenCount.current });
    },
    [selectSession, startWithTeam],
  );
  /** Sends it from the conversation of the general lead, where the user stays. */
  const sendToTeam = async (teamId: number, message: string, title: string): Promise<void> => {
    const team = teamsRef.current.find((one) => one.id === teamId);
    const general = selectedIdRef.current;
    if (client === null || team === undefined || general === null) {
      throw new Error("This team is not there any more.");
    }
    const last = team.sessions[0];
    if (last?.needs === "keep" || last?.needs === "yes") {
      throw new Error(`${team.name} waits for your answer first.`);
    }
    try {
      await cardsSaved();
      if (last?.line?.state === "works" && client.tellLead !== undefined) {
        await client.tellLead(last.id, message, general);
      } else {
        await client.createTurn({ text: message, from_general: general, ...(last !== undefined ? { session_id: last.id } : { team: team.id, title }) }, []);
      }
    } catch (error: unknown) {
      throw new Error(describeError(error));
    }
    refreshTeamsRef.current();
    setRunsAgain((number) => number + 1);
  };
  /** A team that a general lead misses: its words stand in New team, below those that are there. */
  const describeTeam = (words: string, title: string): void => {
    const storage = safeLocalStorage();
    const typed = readTeamWords(storage, shownPlace).trim();
    fromGeneralRef.current = selectedIdRef.current === null ? null : { general: selectedIdRef.current, team: null, session: null, title };
    keepTeamWords(storage, shownPlace, typed.includes(words.trim()) ? typed : [typed, words.trim()].filter((part) => part.length > 0).join("\n\n"));
    openTeamPage({ kind: "new" });
  };
  const teamDeleted = (team: Team): void => {
    const many = team.conversations;
    // What the user has open stays, unless it went with the team.
    const gone = (teamPage?.kind === "card" && teamPage.id === team.id) || team.sessions.some((session) => session.id === selectedIdRef.current) || startTeam === team.id;
    if (gone) {
      openPlace(team.projectId ?? NO_PLACE);
    }
    teamsList.refresh();
    refreshWorkspacesRef.current();
    toast(`Deleted the team \u201c${team.name}\u201d${many === 0 ? "" : many === 1 ? " and its conversation" : ` and its ${many} conversations`}.`);
  };
  const confirmDeleteTeam = (): void => {
    const team = deleteTeam;
    if (client?.deleteTeam === undefined || team === null || deletingTeam) {
      return;
    }
    setDeletingTeam(true);
    client
      .deleteTeam(team.id)
      .then(() => {
        keepTeamEdit(safeLocalStorage(), team.id, null);
        teamDeleted(team);
      })
      .catch((error: unknown) => setBanner({ message: describeError(error), actions: [] }))
      .finally(() => {
        setDeletingTeam(false);
        setDeleteTeam(null);
      });
  };
  const openUsage = React.useCallback((): void => {
    setProjectPage(null);
    setTeamPage(null);
    setUsageOpen(true);
    closeSidebarForNavigation();
  }, [closeSidebarForNavigation]);

  const openProject = React.useCallback(
    (open: OpenProject): void => {
      // The page that is open already stays, with what is typed in it.
      setProjectPage((previous) =>
        previous !== null && previous.id === open.id && (open.id !== null || previous.folder === open.folder) ? previous : { ...open, visit: (previous?.visit ?? 0) + 1 },
      );
      setUsageOpen(false);
      setTeamPage(null);
      closeSidebarForNavigation();
    },
    [closeSidebarForNavigation],
  );
  const closeProject = React.useCallback((): void => {
    setProjectPage(null);
  }, []);
  const moveRef = React.useRef<(sessionId: string, to: number | null, back: boolean) => void>(() => undefined);
  const moveToProject = React.useCallback(
    (sessionId: string, to: number | null, back = false): void => {
      if (client?.moveToProject === undefined) {
        return;
      }
      const moved = findSession(projectSourcesRef.current, sessionId);
      const from = moved === null ? to : (moved.project_id ?? null);
      client.moveToProject(sessionId, to).then(
        () => {
          refreshWorkspacesRef.current();
          if (!back) {
            toast("Moved", from === to ? null : () => moveRef.current(sessionId, from, true));
          }
        },
        (error: unknown) => {
          setBanner({ message: `Could not move the session: ${describeError(error)}`, actions: [] });
          refreshWorkspacesRef.current();
        },
      );
    },
    [client],
  );
  moveRef.current = moveToProject;
  /** The next session starts in this project: a chat belongs to it, a coding session works in its folder. */
  const startInProject = React.useCallback(
    (kind: SessionKind, project: SharedProject): void => {
      lastOpenRef.current[kind] = null;
      if (kind !== sideRef.current) {
        setSideMoves(true);
      }
      setHomeSide(kind);
      openHome();
      closeSidebarForNavigation();
      if (kind === "chat") {
        setDraftProject(project.id);
      } else {
        setChosenWorkspace(project.folder);
        setDraftWorkspace(project.folder);
      }
    },
    [openHome, closeSidebarForNavigation],
  );

  // WEB-24 F6: optimistic title fallback.
  const pendingTitle = session !== null && session.title.trim().length > 0 ? session.title : (optimisticSession?.title ?? "");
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
        void dropUnsent(safeLocalStorage(), (owner) => owner === deletedId);
        keepLook(safeLocalStorage(), deletedId, NO_LOOK);
        const known = sidebarProjectsFor({
          readyProjects: boot.phase === "ready" ? boot.projects : null,
          workspaceData,
          optimistic: null,
        });
        applyToProjectSources((projects) => removeSessionFromProjects(projects, deletedId));
        if (selectedIdRef.current === deletedId) {
          // The next one of the same side, or its Home.
          const next = sessionIdAfterDelete(onSide(known, sideRef.current), deletedId, selectedIdRef.current);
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
            void dropUnsent(safeLocalStorage(), (owner) => findSession(projects, owner) === null && teamOf(teamsRef.current, owner) === null);
            const known = selectedIdRef.current;
            if (known !== null && findSession(projects, known) === null) {
              const next = firstSessionId(onSide(withChats(projects), sideRef.current));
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
        // This Esc closes the list of an input method.
        if (event.isComposing) {
          return;
        }
        const target = event.target instanceof HTMLElement ? event.target : null;
        const tag = target !== null ? target.tagName.toLowerCase() : "";
        const focusInField =
          tag === "input" || tag === "textarea" || tag === "select" || (target !== null && target.isContentEditable);
        const focusIsComposer = target !== null && target.id === "composer-text";
        // On a narrow window the sidebar covers the page: Esc closes it before it stops a turn.
        if (sidebarOpen && !focusInField && !dialogOpenRef.current && window.matchMedia("(max-width: 900px)").matches) {
          event.preventDefault();
          setSidebarOpen(false);
          return;
        }
        if (event.defaultPrevented) {
          return; // it closed something already, so it does not stop the turn too
        }
        const action = escAction({
          settingsOpen: settingsOpenRef.current,
          pickerOpen: pickerOpenRef.current,
          shortcutsOpen: shortcutsOpenRef.current,
          dialogOpen: dialogOpenRef.current,
          focusInField,
          focusIsComposer,
          writes: target instanceof HTMLTextAreaElement && focusIsComposer && target.value.trim().length > 0,
          turnActive: turnActiveRef.current,
        });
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
        .call(client, sessionId, {
          undo_files: undoFiles,
          model: boxModelRef.current,
          ...(subAgentChoices[sessionKey(sessionId)] !== undefined ? { sub_agents: subAgentChoices[sessionKey(sessionId)] } : {}),
        })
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
    [client, restoreRegenSnapshot, subAgentChoices],
  );

  const closePicker = React.useCallback((): void => {
    setFolderFor(null);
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
  // The session of a team is in no list; its folder is that of its project.
  const teamFolder = openTeamId === null ? null : ((sharedProjects ?? []).find((project) => project.id === shownPlace)?.folder ?? null);
  const storedSessionFolder = session === null ? null : (session.cwd ?? teamFolder ?? sessionWorkspace(sidebarProjects, session.id));
  const { app, refresh: refreshApps, stop: stopApp } = useApps(
    client,
    session === null || session.id === DRAFT_ID || session.id !== selectedId || isChat ? null : { id: session.id, folder: storedSessionFolder ?? "", below: session.folder ?? "" },
  );
  refreshAppsRef.current = refreshApps;
  // Its question can be answered in another tab.
  const appSteps = live.activity.filter((item) => item.tool === START_APP_TOOL && item.status !== "running").length;
  React.useEffect(() => {
    if (appSteps > 0) {
      refreshApps();
    }
  }, [appSteps, refreshApps]);
  // A session that was started here is not read from the server until its turn
  // ends, so its branch is asked for once.
  const branchMissing = !isChat && client !== null && selectedId !== null && session !== null && session.id !== DRAFT_ID && session.branch === undefined;
  React.useEffect(() => {
    if (!branchMissing || client === null || selectedId === null || askedBranchRef.current === selectedId) {
      return;
    }
    askedBranchRef.current = selectedId;
    client.session(selectedId).then(
      (detail) => {
        const { branch } = detail;
        if (branch !== undefined) {
          setSession((previous) => (previous !== null && previous.id === selectedId ? { ...previous, branch } : previous));
        }
      },
      () => undefined,
    );
  }, [branchMissing, client, selectedId]);
  const linkWorkspaceRoot = isChat ? "" : (storedSessionFolder ?? (boot.phase === "ready" ? boot.bootstrap.cwd : ""));
  React.useEffect(() => {
    if (session === null || !filesEnabled || isChat) {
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
        const response = await apiFetch(`/api/sessions/${encodeURIComponent(session.id)}/files/resolve`, {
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
  }, [filesEnabled, session, linkWorkspaceRoot, isChat]);
  const [runsAgain, setRunsAgain] = React.useState(0);
  const teamRuns = useTeamRuns(client, isTeam ? selectedId : null, turnActive ? (selectedTurnId ?? "") : "", runsAgain);
  // Konsolai writes to a general lead by itself, also while this window is hidden. The list says so.
  const stamp = openTeam?.sessions.find((one) => one.id === selectedId)?.updatedAt ?? "";
  const seenStamp = React.useRef<{ readonly id: string | null; readonly stamp: string }>({ id: null, stamp: "" });
  React.useEffect(() => {
    const before = seenStamp.current;
    seenStamp.current = { id: selectedId, stamp };
    if (selectedId !== null && before.id === selectedId && before.stamp.length > 0 && before.stamp !== stamp && !turnActive) {
      refreshAfterTurn(selectedId);
      setRunsAgain((number) => number + 1);
    }
  }, [selectedId, stamp, turnActive, refreshAfterTurn]);
  // The questions of the teams that the open general lead follows.
  const asksFor = (openTeam?.general === true ? openTeam.sessions.find((one) => one.id === selectedId)?.asksFor : undefined) ?? [];
  const teamAsks = useAsks(client, asksFor.length > 0 ? selectedId : null, asksFor.join(" "), asksFor.length > 0);
  const [answeringTeam, setAnsweringTeam] = React.useState("");
  const answerTeam = (ask: TeamAsk, decision: Decision, text?: string): void => {
    if (client === null || answeringTeam.length > 0) {
      return;
    }
    setAnsweringTeam(ask.question.question_id);
    client
      .answer(ask.turnId, answerRequest(ask.question, decision, text))
      .catch((error: unknown) => setBanner({ message: isExpiredQuestionError(error) ? "That question is over." : describeError(error), actions: [] }))
      .finally(() => {
        setAnsweringTeam("");
        teamAsks.refresh();
        refreshTeamsRef.current();
      });
  };
  // The list says what waits for the user, so it follows each question at once.
  const askedNow = isTeam ? `${turnActive} ${live.question?.question_id ?? ""}` : "";
  React.useEffect(() => {
    if (askedNow.length > 0) {
      refreshTeamsRef.current();
    }
  }, [askedNow]);
  // What the lead says stands in the history, also while it works.
  const readsAlong = isTeam && turnActive ? selectedId : null;
  React.useEffect(() => {
    if (client === null || readsAlong === null) {
      return undefined;
    }
    const timer = window.setInterval(() => {
      client.session(readsAlong).then(
        (detail) => {
          if (selectedIdRef.current === readsAlong && turnActiveRef.current) {
            setSession((previous) => keepOlderPages(previous, detail));
          }
        },
        () => undefined,
      );
    }, 3000);
    return () => {
      window.clearInterval(timer);
    };
  }, [client, readsAlong]);
  // The conversation that is open decides the project, also after the teams changed.
  const openPlaceId = openTeamId === null ? null : shownPlace;
  React.useEffect(() => {
    if (openPlaceId !== null) {
      showPlace(openPlaceId);
    }
  }, [openPlaceId, showPlace]);
  const narrow = isOverlayLayout(windowWidth);
  const designRun = isTeam && selectedId !== null ? (withLive(teamRuns?.runs ?? NO_RUNS, live.teamBoard).at(-1) ?? null) : null;
  const painted = designRun?.board.members.find((member) => hasPicture(member.page)) ?? null;
  React.useEffect(() => {
    if (painted !== null && !narrow && design?.session !== selectedKey) {
      setDesign({ session: selectedKey, member: painted.name, size: "desktop", open: true });
    }
  }, [painted?.name, narrow, selectedKey, design?.session]);

  useNews(workOf(nowRows({ projects: sidebarProjects, views: runningViews, runningIds: runningSessions }), teams), boot.phase === "ready" && teamsList.asked, selectedKey, noticesOn, selectSession);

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

  if (bootstrap.setup_needed === true && !setupSkipped && client !== null) {
    return (
      <SetupScreen
        client={client}
        onSaved={() => {
          setStatusModels(null);
          setRetryKey((key) => key + 1);
        }}
        onSkip={() => {
          writeSetupSkipped(safeSessionStorage());
          setSetupSkipped(true);
        }}
      />
    );
  }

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
          .map(({ name, model, remote, status, vision, entry, served }) => ({
            name,
            model,
            remote,
            status,
            ...(entry !== undefined ? { entry } : {}),
            ...(served !== undefined ? { served } : {}),
            vision: vision ?? configuredModels.find((configured) => configured.name === name)?.vision === true,
          }))
      : configuredModels;
  const storedSession = session !== null && session.id === selectedId ? session : null;
  const chosenModel = modelPicks[selectedKey] ?? entryKey(storedSession?.model);
  const chosenSubAgents = subAgentChoices[selectedKey] ?? readSubAgents(storedSession?.sub_agents);
  const inBox = boxModel(displayModels, chosenModel).model;
  boxModelRef.current = inBox !== null ? modelKey(inBox) : (chosenModel ?? "");
  // A new session takes the choices along with its first message.
  const saveChoice = (patch: SessionPatch): void => {
    if (selectedId === null || bootstrap.history !== "saved") {
      return;
    }
    client?.patchSession?.(selectedId, patch).catch((error: unknown) => {
      setBanner({ message: `Your choice counts, but it could not be saved with the session: ${describeError(error)}`, actions: [] });
    });
  };
  const chooseModel = (model: string): void => {
    setModelPicks((previous) => ({ ...previous, [selectedKey]: model }));
    saveChoice({ model });
  };
  const noticeMemory: NoticeMemory = noticeMemoryRef.current.get(selectedKey) ?? new Map();
  noticeMemoryRef.current.set(selectedKey, noticeMemory);
  const visibleNotices = noticesOncePerSession(
    live.notices.filter((notice) => !isNoiseNotice(notice.text)),
    noticeMemory,
  );
  const normalizedSearch = search.trim().toLowerCase();
  const safeProjects = sidebarProjects.filter((project) => project !== null && typeof project === "object");
  // What waits on the hidden side, also while a search narrows the list.
  const waiting: Readonly<Record<Side, number>> = { ...waitingBySide(nowRows({ projects: safeProjects, views: runningViews })), team: questionsOf(teams) };
  const hiddenWaiting = SIDES.filter(({ kind }) => kind !== side && waiting[kind] > 0 && (kind !== "team" || teamsOn))
    .map(({ kind, name }) => `${name}: ${waitingWords(kind, waiting[kind])}`)
    .join(". ");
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

  const turnCount = Array.isArray(session?.turns) ? session.turns.length : 0;
  const pageUndo = selectedId !== null && !turnActive && pageUndos[selectedId]?.turns === turnCount ? pageUndos[selectedId] : undefined;
  const bringError = selectedId !== null && !turnActive && bringErrors[selectedId]?.turns === turnCount ? bringErrors[selectedId]?.text : undefined;
  const liveTitles: Record<string, string> = {};
  for (const [id, state] of Object.entries(liveBySession)) {
    if (id === DRAFT_SESSION_KEY) {
      continue;
    }
    if (state.turn !== null) {
      if (id === selectedId && pendingTitle.trim().length > 0) {
        liveTitles[id] = pendingTitle;
      } else if (state.optimisticUser !== null) {
        liveTitles[id] = optimisticSessionTitle(state.optimisticUser);
      }
    }
  }
  const noSandbox = statusSandbox ?? bootstrap;
  const flow = readFlow(configKeyValue(configData, "agent.flow"));
  const askUndo = client?.undoTurn !== undefined && selectedId !== null && !turnActive ? (): void => setUndoOpen(true) : undefined;

  const choices = projectChoices(applyProjectPrefs(mergeOptimisticSession(safeProjects, optimisticSession), projectPrefs));
  const draftChoice = draftWorkspace === null ? null : (choices.find((choice) => choice.path === draftWorkspace) ?? null);
  // "@" in the composer completes files of the folder this session works in:
  // the stored session's own folder, or the one chosen for a new session.
  const mentionWorkspace = isChat
    ? null
    : isTeam && selectedId === null
      ? ((sharedProjects ?? []).find((project) => project.id === shownPlace)?.folder || null)
    : newSessionWorkspace(
        selectedId,
        draftWorkspace,
        session !== null && session.id === selectedId ? storedSessionFolder : sessionWorkspace(sidebarProjects, selectedId),
      );
  const answeredQuestion = live.answered.length > 0 ? live.answered[live.answered.length - 1] ?? null : null;
  const storedEvents = trajectory !== null && Array.isArray(trajectory.events) ? trajectory.events : [];
  const trajectoryForView: TrajectoryResponse = {
    events: visibleTrajectory(storedEvents, [...live.trajectory, ...liveAgentTrajectory(live)], live.turn !== null),
  };
  const agentScope = scope.kind === "agent";
  const mentionsOf = `${selectedKey} ${scope.kind === "agent" ? scope.id : ""}`;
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
      },
    },
    agentTurnId: selectedTurnId,
    sendLead: (text: string, model?: string) => {
      sendTurnRef.current(text, model ?? boxModelRef.current);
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
    copy: copyText,
  });

  // A page stands in the place of the session.
  const cardOpen = side === "team" && teamsList.state !== null && !usageOpen && projectPage === null ? teamPage : null;
  const pageOpen = usageOpen || projectPage !== null || cardOpen !== null;
  // The old name of a folder in the sidebar counts until its project has a name.
  const labels = new Map((projectPrefs?.projects ?? []).filter((pref) => pref.label.length > 0).map((pref) => [pref.path, pref.label]));
  const projects = sharedProjects === null ? null : sharedProjects.map((project) => (project.named ? project : { ...project, name: labels.get(project.folder) ?? project.name }));
  const liveRows = nowRows({ projects: safeProjects, views: runningViews, runningIds: runningSessions, titles: liveTitles });
  const listed = selectedId === null ? null : findSession(mergeOptimisticSession(safeProjects, optimisticSession), selectedId);
  const chatProjectId = selectedId === null ? draftProject : listed !== null ? (listed.project_id ?? null) : (session?.project?.id ?? null);
  const chatProject = chatProjectId === null ? null : (projects?.find((project) => project.id === chatProjectId) ?? null);
  // Home has no title, so the project stands there only when one is chosen.
  const chatPlace =
    projects !== null && projects.length > 0 && isChat && !isTeam && (selectedId !== null || draftProject !== null)
      ? {
          current: chatProject,
          projects,
          onPick: (id: number | null) => {
            if (selectedId === null) {
              setDraftProject(id);
            } else {
              moveToProject(selectedId, id);
            }
          },
        }
      : undefined;
  const shownFile = !pageOpen && openFile !== null && (session !== null || openFile.project !== null) ? openFile : null;
  // On a narrow window there are no tabs: one thing covers the chat, as before.
  const away = !narrow && beside.hidden;
  const fileOpen = shownFile !== null && !away;
  // The app beside the page. A file covers it, and it stays loaded behind that.
  const canShowApp = client?.showApp !== undefined && client.pickElement !== undefined && app !== null && app.state === "running" && app.url.length > 0;
  const appOpen = canShowApp && appShown !== null && appShown.project === app.project;
  const appFront = appOpen && !appShown.hidden && !pageOpen && shownFile === null;
  const appVisible = appFront && !away;
  const designShown = design?.session === selectedKey && design.open ? design : null;
  // On Work it is the page of the worker whose conversation is open.
  const besideTalk = tab === "work" && talksWith !== null;
  // It follows who works, until the user opens the page of one worker.
  const pageOf = designShown === null ? "" : designShown.chosen === true || !turnActive || designRun === null ? designShown.member : pageNow(designRun.board, designShown.member);
  const designer = designShown === null ? null : (designRun?.board.members.find((member) => member.name === (besideTalk ? talksWith : pageOf)) ?? null);
  const designHere = designer !== null && (tab === "chat" || (besideTalk && (hasPicture(designer.page) || designer.name === pageOf))) && !pageOpen;
  const designFront = designHere && shownFile === null && !appFront;
  const designVisible = designFront && !away;
  const showDesign = (member: string, size: string): void => {
    setOpenFile(null);
    setAppShown((previous) => (previous === null ? null : { ...previous, hidden: true }));
    setBeside((previous) => ({ ...previous, hidden: false, list: false }));
    setDesign({ session: selectedKey, member, size, open: true, chosen: true });
  };
  const openDesign = (member: string, size: string): void => {
    showDesign(member, size);
    setTab("chat");
  };
  // ---- the tabs at the right
  const sideTabs = narrow || pageOpen ? [] : tabsOf(appOpen ? (app?.command ?? "") : null, designHere ? `Page of ${designer.title}` : null, beside.tabs);
  const frontTab = shownFile !== null ? fileTab(shownFile) : appFront ? APP_TAB : designFront ? PAGE_TAB : "";
  const pickTab = (next: { readonly id: string; readonly file: OpenedFile | null }): void => {
    setBeside((previous) => ({ ...previous, hidden: false, list: false }));
    setOpenFile(next.file);
    if (next.file === null) {
      setAppShown((previous) => (previous === null ? null : { ...previous, hidden: next.id !== APP_TAB }));
    }
  };
  const closeTabs = (ids: readonly string[]): void => {
    setBeside((previous) => ({ ...previous, tabs: ids.reduce(withoutTab, previous.tabs) }));
    if (ids.includes(frontTab)) {
      const next = ids.length === 1 ? tabAfter(sideTabs, frontTab) : (sideTabs.find((one) => !ids.includes(one.id)) ?? null);
      if (next !== null) {
        pickTab(next);
      } else {
        setOpenFile(null);
      }
    }
    if (ids.includes(APP_TAB)) {
      setAppShown(null);
    }
    if (ids.includes(PAGE_TAB) && designShown !== null) {
      setDesign({ ...designShown, open: false });
    }
  };
  const listShown = !narrow && !pageOpen && !away && frontTab === "" && beside.list;
  const sideOpen = fileOpen || appVisible || designVisible || listShown;
  const toggleSide = (): void => {
    const first = sideTabs.at(-1);
    if (sideOpen) {
      setBeside((previous) => ({ ...previous, hidden: true, list: false }));
    } else if (frontTab === "" && first !== undefined) {
      pickTab(first);
    } else {
      setBeside((previous) => ({ ...previous, hidden: false, list: frontTab === "" }));
    }
  };
  const openThing = (thing: ShelfThing): void => {
    if (thing.kind === "page") {
      openDesign(thing.member, narrow ? "phone" : "desktop");
    } else {
      setOpenFile(thing.file);
    }
  };
  const shelf =
    selectedId === null || selectedId === OPTIMISTIC_SESSION_ID || session === null || session.id !== selectedId || agentScope
      ? null
      : shelfOf(readFileChanges(session.file_changes), designRun?.board.members ?? [], readLook(safeLocalStorage(), selectedId).opened);
  // One width for all tabs, so the chat does not jump between two of them.
  const sideKind = narrow ? ("panel" as const) : ("app" as const);
  const sideRoom = { windowWidth, other: sidebarOpen ? panelWidths.sidebar : 0 };
  const sideWidth = narrow ? panelWidths.panel : clampPanelWidth("app", panelWidths.app, sideRoom);
  const folderPath = selectedId !== null ? linkWorkspaceRoot : "";
  const home = boot.phase === "ready" ? (boot.bootstrap.home ?? "") : "";
  const waitingReview = live.question?.kind === "keep_files" ? live.question.review : undefined;
  const changeCount = agentScope ? 0 : changedFileCount(session, waitingReview, turnActive ? live.liveFileChanges : []);
  const lead = agentScope ? null : session;
  const hasTurn = turnCount > 0 || live.turn !== null;
  const lastFlow = storedFlow(lead?.turns?.at(-1));
  const againStart = app !== null && app.reason.length > 0 ? app.command : null; // the bar has the button
  const canStart = client?.startApp !== undefined && !agentScope && !isAlive(app);
  const lastStart = live.outcome?.start ?? lastFlow?.start;
  const end =
    lead === null || turnActive
      ? null
      : turnEnd({
          flow: lastFlow,
          start: canStart && lastStart?.command !== againStart ? lastStart : undefined,
          folder: homePath(folderPath, home),
          kept: live.kept,
          decision: live.review?.decision ?? null,
          pageUndo: pageUndo?.undo ?? null,
          bringBack: lead.bring_back === true,
          changes: ofLastTurn(readFileChanges(lead.file_changes), lastTurnSeq(lead)).length,
          onMachine: (lead.actions ?? []).some((action) => action.place === "host" && action.seq > (lastTurnSeq(lead) ?? Number.POSITIVE_INFINITY)),
        });
  // ---- teams
  const teamProjects = projects ?? [];
  const here = teamsAt(teams, shownPlace);
  const chosenTeam = here.find((team) => team.id === startTeam) ?? here.find((team) => !team.general) ?? here[0] ?? null;
  startTeamRef.current = chosenTeam;
  const teamName = openTeam?.name ?? teamOfSession?.name ?? "";
  const generalLead = openTeam?.general ?? teamOfSession?.general ?? false;
  /** The way to the general lead of a project, from the pages of its teams. */
  const leadOver = (team: Pick<Team, "id" | "projectId"> | null): LeadWay | null => {
    const lead = generalOver(teams, team);
    return lead === null
      ? null
      : {
          name: lead.name,
          onOpen: () => {
            const last = lead.sessions[0];
            if (last === undefined) {
              startWithTeam(lead);
            } else {
              selectSession(last.id);
            }
          },
        };
  };
  // The board of the stream counts until the finished run is loaded.
  const runLoaded = teamRuns !== null && !turnActive && teamRuns.runs.at(-1)?.live === false;
  const runsNow = teamRuns === null ? withLive(NO_RUNS, live.teamBoard) : withLive(teamRuns.runs, runLoaded ? null : live.teamBoard);
  const workRuns = withModelNames(runsNow, displayModels);
  const generalState = conversationState(openTeam?.sessions.find((one) => one.id === selectedId) ?? { line: null, needs: null }, true);
  const teamWhy = teamsList.state?.why ?? "";
  const teamFix = teamsList.state?.fix ?? "";
  const startsNew = isTeam && selectedId === null && !hasTurn && chosenTeam === null;
  const emptyDraft = (general: boolean, goal: string): CardDraft => ({
    general,
    why: "",
    card: newCard(general, inBox?.entry ?? "", "medium", teamsList.state?.defaults ?? { money: 5, workers: 4, tries: 3 }, goal),
  });
  const openDraft = (draft: CardDraft): void => openTeamPage({ kind: "draft", draft, nonce: Date.now() });
  const newTeamPage = (
    <TeamNew
      key={shownPlace}
      client={client as WebClient}
      place={shownPlace}
      why={teamWhy}
      fix={teamFix}
      canLead={!here.some((team) => team.general)}
      storage={safeLocalStorage()}
      kept={keptCardRef.current !== null}
      onOpenKept={() => {
        const kept = keptCardRef.current;
        if (kept !== null) {
          showPlace(kept.place);
          openDraft({ card: kept.card, general: kept.general, why: "" });
        }
      }}
      onCard={(card, why, isHere, job) => {
        const full = card.workers.length > 0 ? card : { ...card, workers: [newWorker([], card.lead.model, card.lead.effort)] };
        // The user went away meanwhile: the card waits, and never takes the place of another one.
        if (isHere || (teamPageRef.current?.kind !== "draft" && keptCardRef.current === null)) {
          keepTeamCard({ place: shownPlace, general: false, card: full, job });
          setKeptChanges((count) => count + 1);
        }
        if (isHere) {
          openDraft({ card: full, general: false, why });
        }
      }}
      onEmpty={(goal) => openDraft(emptyDraft(false, goal))}
      onGeneral={() => openDraft(emptyDraft(true, ""))}
    />
  );
  const cardTeam = cardOpen?.kind === "card" ? (teams.find((team) => team.id === cardOpen.id) ?? null) : null;
  const waitsForUser = <WaitingList rows={waitingRows(teams, teamProjects)} onOpen={selectSession} />;
  const editTeam = (): void => {
    if (openTeamId !== null) {
      openTeamPage({ kind: "card", id: openTeamId });
    }
  };
  // At work the worker reads the message itself; else it begins a normal turn of the team.
  const workBoard = workRuns.at(-1)?.board;
  const asksOnWork = turnActive && live.question !== null && workBoard !== undefined ? whoAsks(workBoard, live.question.title) : "";
  const asksForWork = turnActive && live.question?.kind === "keep_files" && live.question.choices.some((choice) => choice.decision === "change");
  const tellWorker = async (id: string, member: BoardMember, text: string, sentPick?: Picked): Promise<void> => {
    if (!turnActive || client?.tellWorker === undefined) {
      sendTurnRef.current(toMember(member.title, text), "", [], sentPick ?? null);
      return;
    }
    if (asksForWork) {
      // Nobody reads messages now, but the question takes a change, and the lead passes it on.
      setTab("chat");
      answerQuestion("change", toMember(member.title, text));
      return;
    }
    try {
      const said = await client.tellWorker(id, member.name, text, sentPick);
      setSaidToLead((previous) => ({ ...previous, [id]: [...(previous[id] ?? []), said] }));
    } catch (error: unknown) {
      throw new Error(error instanceof ApiError && error.code === "idle" ? sentence(error.message) : describeError(error));
    }
  };
  const openLimits = (): void => {
    openSettings();
    setSettingsSection("models");
  };
  const goOnWithTeam = (): void => {
    setTab("chat");
    sendTurnRef.current("continue", "");
  };
  const teamChat =
    isTeam && !startsNew
      ? {
          name: selectedId === null ? (chosenTeam?.name ?? "") : teamName,
          general: selectedId === null ? (chosenTeam?.general ?? false) : generalLead,
          runs: runsNow,
          said: selectedId === null ? [] : (saidToLead[selectedId] ?? []),
          write: written !== null && written.session === selectedKey ? written : undefined,
          menu: (
            <MenuButton
              label="Team"
              text={chosenTeam?.name ?? ""}
              value={String(chosenTeam?.id ?? "")}
              choices={[...here].sort((a, b) => Number(a.general) - Number(b.general)).map((team) => ({ value: String(team.id), name: team.name, note: team.card.goal }))}
              onPick={(id: string) => setStartTeam(Number(id))}
            />
          ),
          money: chosenTeam === null ? "" : `Up to ${dollars(chosenTeam.card.limits.money)}`,
          below: waitsForUser,
          missing: chosenTeam?.general === true ? null : <MissingLine why={teamWhy} fix={teamFix} />,
          today: <DayLine text={dayWarning((selectedId === null ? chosenTeam : openTeam)?.card ?? null, teamsList.state?.days ?? {})} onLimits={openLimits} />,
          blocked: selectedId === null && chosenTeam?.general !== true && teamWhy.length > 0,
          onGoOn: goOnWithTeam,
          onEdit: editTeam,
          onLimits: openLimits,
          onWatch: () => {
            openMember(null);
            setTab("work");
          },
          onOpenMember: (name: string) => {
            openMember(name);
            setTab("work");
          },
          onOpenPage: painted !== null && designShown === null ? (name?: string) => openDesign(name ?? painted.name, narrow ? "phone" : "desktop") : undefined,
          onSendTo: sendToTeam,
          follow: (board: Board) => {
            const sent = sentFrom(board, runsNow);
            // Below the newest answer stand all teams that work, also those that the user began elsewhere.
            return followed(generalLead && board === runsNow.at(-1)?.board ? [...sent, ...alsoAtWork(teams, openTeam?.projectId ?? null, sent)] : sent, teams);
          },
          ask:
            teamAsks.asks.length === 0 ? null : (
              <TeamAskDock asks={teamAsks.asks} answering={answeringTeam} onAnswer={answerTeam} onOpen={selectSession} />
            ),
          onWrite: writeToTeam,
          onNewTeam: describeTeam,
          onOpenReport: selectSession,
        }
      : null;
  const shownTab: ViewTab = isTeam ? (((generalLead || isChat) && tab === "changes") || tab === "trajectory" ? "chat" : tab) : (isChat && tab === "changes") || tab === "work" ? "chat" : tab;
  // ---- Back and Forward of the browser
  const goTo = (there: Spot, first: boolean): void => {
    const id = there.session;
    if (id !== null && id !== selectedId && sideOf(projectSourcesRef.current, id) === null && teamOf(teamsRef.current, id) === null && turnForSession(activeTurns, id) === null) {
      openHome(); // it was deleted since
      return;
    }
    if (there.side !== side) {
      setSideMoves(true);
      setHomeSide(there.side);
    }
    const file = isOverlayLayout(windowWidth) && first ? null : there.file;
    if (id === selectedId) {
      setOpenFile(file);
    } else if (id === null) {
      openHome();
    } else {
      keepLook(safeLocalStorage(), id, { file });
      setSelectedId(id);
    }
    setTab(there.tab);
    openMember(there.tab === "work" ? there.member : null);
    setUsageOpen(there.page?.kind === "usage");
    const project = there.page?.kind === "project" ? there.page : null;
    setProjectPage((previous) => (project === null ? null : previous !== null && previous.id === project.id && previous.folder === project.folder ? previous : { id: project.id, folder: project.folder, visit: (previous?.visit ?? 0) + 1 }));
    const kept = keptCardRef.current;
    setTeamPage((previous) =>
      there.page?.kind === "team"
        ? { kind: "card", id: there.page.id }
        : there.page?.kind !== "new-team"
          ? null
          : previous !== null && previous.kind !== "card"
            ? previous
            : kept !== null
              ? { kind: "draft", draft: { card: kept.card, general: kept.general, why: "" }, nonce: Date.now() }
              : { kind: "new" },
    );
  };
  // What lies over the page goes first.
  const closeOver = (): boolean => {
    if (settingsOpen) {
      setSettingsOpen(false);
    } else if (pickerOpen) {
      setPickerOpen(false);
    } else if (sidebarOpen && isOverlayLayout(windowWidth)) {
      setSidebarOpen(false);
    } else {
      return false;
    }
    return true;
  };
  const arrived = boot.phase === "ready" && session !== null && selectedId !== OPTIMISTIC_SESSION_ID;
  const spot: Spot | null = !arrived
    ? null
    : {
        session: selectedId,
        side,
        tab: selectedId === null ? "chat" : shownTab,
        page: usageOpen
          ? { kind: "usage" }
          : projectPage !== null
            ? { kind: "project", id: projectPage.id, folder: projectPage.folder }
            : cardOpen === null
              ? null
              : cardOpen.kind === "card"
                ? { kind: "team", id: cardOpen.id }
                : { kind: "new-team" },
        member: shownTab === "work" ? talksWith : null,
        // Until the conversation is there the file is still that of the last one.
        file: openFileSessionRef.current === (selectedId ?? DRAFT_ID) ? openFile : null,
      };
  spotsRef.current = { spot, go: goTo, closeOver };
  const noSessions = safeProjects.every((project) => !Array.isArray(project.sessions) || project.sessions.length === 0);

  // 0.7.1 A13: the resize widths reach the grid as CSS variables (CSSOM, so
  // the strict CSP needs no inline style exception).
  return (
    <div className={shellClass(sidebarOpen, sideOpen, sideMoves)} style={{ "--layout-sidebar-w": `${panelWidths.sidebar}px`, "--layout-panel-w": `${sideWidth}px` }}>
      <ContextMenuHost />
      <ToastHost />
      <a className="skip-link" href="#main">
        Skip to content
      </a>
      {sidebarOpen && !isOverlayLayout(windowWidth) ? (
        <ResizeHandle
          side="sidebar"
          width={panelWidths.sidebar}
          room={{ windowWidth, other: sideOpen ? sideWidth : 0 }}
          onResize={(width) => resizePanel("sidebar", width)}
          onCommit={(width) => commitPanel("sidebar", width)}
        />
      ) : null}
      <Sidebar
        projects={visibleProjects}
        side={side}
        waiting={waiting}
        onSide={changeSide}
        selectedId={selectedId}
        page={settingsOpen ? "settings" : usageOpen ? "usage" : projectPage !== null ? "project" : cardOpen !== null ? "team" : selectedId === null && !hasTurn ? "home" : null}
        team={
          teamsOn
            ? {
                teams,
                projects: teamProjects,
                place: shownPlace,
                onPlace: openPlace,
                onEditProject: (id: number) => openProject({ id, folder: "" }),
                openCard: cardOpen === null ? null : cardOpen.kind === "card" ? cardOpen.id : 0,
                onOpenCard: (id: number) => openTeamPage({ kind: "card", id }),
                onNewTeam: () => openTeamPage({ kind: "new" }),
                onStart: startWithTeam,
                onDelete: setDeleteTeam,
              }
            : null
        }
        search={search}
        onSearch={setSearch}
        onSelect={selectSession}
        onNewSession={newSession}
        onOpenHome={newSession}
        onOpenUsage={openUsage}
        onOpenSettings={openSettings}
        onClose={() => {
          toggleSidebar(false);
        }}
        onRenameSession={beginRename}
        onDeleteSession={requestDeleteSession}
        renameId={renameId}
        renameValue={renameValue}
        onRenameValueChange={setRenameValue}
        onRenameCommit={commitRename}
        onRenameCancel={cancelRename}
        actionsBusy={renameBusy || deleteBusy || clearBusy}
        runningSessions={runningSessions}
        runningViews={runningViews}
        onStopTurn={stopTurnById}
        onRenameProject={renameProject}
        onMoveProject={moveProject}
        shared={projects}
        openProject={projectPage}
        onOpenProject={openProject}
        onMoveSession={(moved, to) => moveToProject(moved.id, to)}
        collapsedProjects={collapsedProjects}
        onToggleProject={(path: string) => {
          setCollapsedProjects((previous) => toggleCollapsed(previous, path));
        }}
        searchOpen={sidebarSearchOpen}
        onSearchOpenChange={setSidebarSearchOpen}
        liveTitles={liveTitles}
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
        {cardOpen !== null || (startsNew && !pageOpen) ? (
          <PageBar
            title={cardTeam?.name ?? (cardOpen?.kind === "draft" ? (cardOpen.draft.general ? "General lead" : "New team") : cardOpen === null ? placeName(shownPlace, teamProjects) : "New team")}
            sidebarOpen={sidebarOpen}
            onOpenSidebar={openSidebar}
            lead={leadOver(cardTeam ?? { id: 0, projectId: shownPlace === NO_PLACE ? null : shownPlace })}
          />
        ) : pageOpen ? null : (
          <TopBar
            session={session}
            titleOverride={optimisticSession?.title ?? ""}
            folderPath={folderPath}
            home={home}
            branch={selectedId === null ? undefined : session?.branch}
            tab={shownTab}
            chat={isChat}
            project={chatPlace}
            team={
              isTeam && selectedId !== null && openTeamId !== null
                ? { name: teamName, general: generalLead, noFolder: isChat, onOpen: () => openTeamPage({ kind: "card", id: openTeamId }) }
                : undefined
            }
            lead={isTeam ? leadOver(selectedId === null ? chosenTeam : openTeam) : null}
            waiting={hiddenWaiting}
            shelf={
              narrow ? (
                shelf !== null ? <ShelfButton shelf={shelf} Icon={PanelRight} onOpen={openThing} /> : undefined
              ) : shelf !== null || sideTabs.length > 0 ? (
                <button type="button" className={cx("icon-button", sideOpen && "icon-button--on")} aria-pressed={sideOpen} aria-label={sideOpen ? "Hide the right side" : "Show the right side"} title={sideOpen ? "Hide the right side. Its tabs stay open." : "Show the right side"} onClick={toggleSide}>
                  <PanelRight size={17} strokeWidth={1.7} aria-hidden="true" />
                </button>
              ) : undefined
            }
            onTab={(next) => {
              if (isOverlayLayout(windowWidth)) {
                // On a narrow window the file or the app covers the page of the tab.
                closeFile();
                setAppShown((previous) => (previous === null ? null : { ...previous, hidden: true }));
              }
              setFocusPath(null);
              if (next === "work" && tab === "work") {
                openMember(null); // from the conversation with a worker back to the whole team
              }
              setTab(next);
            }}
            changeCount={changeCount}
            sidebarOpen={sidebarOpen}
            onOpenSidebar={openSidebar}
            connection={selectedStreamState === "reconnecting" ? "reconnecting" : selectedStreamState === "offline" ? "offline" : null}
            agentName={scopeData.title}
            onBackToLead={() => {
              setScope({ kind: "lead" });
              setTab("chat");
            }}
          />
        )}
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
        {isTeam && !generalLead && !pageOpen && !agentScope && workBoard !== undefined && (shownTab === "chat" || shownTab === "work") ? (
          <TeamPath
            board={workBoard}
            open={shownTab === "chat" ? LEAD : (talksWith ?? "")}
            onOpen={(name) => {
              if (name !== LEAD) {
                openMember(name);
              }
              setTab(name === LEAD ? "chat" : "work");
            }}
          />
        ) : null}
        <div className={cx("main__body", sideOpen && "main__body--side")}>
          <div className="main__page">
          <ErrorBoundary
            key={usageOpen ? "usage" : projectPage !== null ? "project" : cardOpen !== null ? "team" : shownTab}
            label={usageOpen ? "Consumption" : projectPage !== null ? "The project page" : cardOpen !== null ? "The page of the team" : shownTab === "work" ? "The work view" : shownTab === "chat" ? "The conversation view" : shownTab === "trajectory" ? "The trajectory view" : "The changes view"}
          >
            {usageOpen ? (
              <UsagePage
                load={loadUsage}
                sidebarOpen={sidebarOpen}
                onOpenSidebar={openSidebar}
                onOpenSession={selectSession}
                onClose={closeUsage}
              />
            ) : projectPage !== null ? (
              <ProjectPage
                key={projectPage.visit}
                client={client as ProjectsClient}
                open={projectPage}
                home={home}
                projects={projects ?? []}
                live={new Map(liveRows.map((row) => [row.sessionId, row]))}
                stamp={projectStamp}
                sidebarOpen={sidebarOpen}
                onOpenSidebar={openSidebar}
                onCreated={(id) => {
                  if (sideRef.current === "team") {
                    showPlace(id);
                  }
                  setProjectPage((previous) => (previous === null ? null : { ...previous, id }));
                }}
                onOpenProject={openProject}
                onChanged={() => refreshWorkspacesRef.current()}
                onDeleted={(project) => {
                  setProjectPage(null);
                  if (shownPlace === project.id) {
                    showPlace(NO_PLACE);
                  }
                  setDraftProject((previous) => (previous === project.id ? null : previous));
                  refreshWorkspacesRef.current();
                  setBanner({ message: `Deleted the project \u201c${project.name}\u201d. Its sessions${project.folder.length > 0 ? " and its folder" : ""} are still there.`, actions: [] });
                }}
                onOpenSession={selectSession}
                onStart={startInProject}
                {...(side === "team"
                  ? {
                      onNewTeam: (project: SharedProject) => {
                        showPlace(project.id);
                        openTeamPage({ kind: "new" });
                      },
                    }
                  : {})}
                onPickFolder={(pick) => {
                  setFolderFor({ asks: "project", pick });
                  setPickerOpen(true);
                }}
                onMove={(moved, to) => moveToProject(moved.id, to)}
                onClose={closeProject}
                storage={safeLocalStorage()}
              />
            ) : cardOpen !== null && cardOpen.kind === "new" ? (
              newTeamPage
            ) : cardOpen !== null && (cardOpen.kind === "draft" || cardTeam !== null) && teamsList.state !== null ? (
              <TeamCardPage
                key={cardOpen.kind === "card" ? `card-${cardOpen.id}` : `draft-${cardOpen.nonce}`}
                client={client as TeamsClient}
                state={teamsList.state}
                projects={teamProjects}
                models={displayModels}
                home={home}
                place={cardTeam !== null ? (cardTeam.projectId ?? NO_PLACE) : shownPlace}
                team={cardTeam}
                draft={cardOpen.kind === "draft" ? cardOpen.draft : null}
                sidebarOpen={sidebarOpen}
                onSaved={(team, note) => {
                  const job = keptCardRef.current?.job ?? "";
                  dropTeamWords(safeLocalStorage(), [NO_PLACE, ...teamProjects.map((project) => project.id)], job.length > 0 ? job : team.card.words);
                  keepTeamCard(null);
                  teamsList.refresh();
                  if (fromGeneralRef.current?.team === null) {
                    fromGeneralRef.current = { ...fromGeneralRef.current, team: team.id };
                  }
                  startWithTeam(team);
                  if (job.length > 0) {
                    writtenCount.current += 1;
                    setWritten({ text: job, session: sessionKey(null), nonce: writtenCount.current });
                  }
                  if (note.length > 0) {
                    setBanner({ message: note, actions: [] });
                  }
                }}
                onDraft={(card) => keepTeamCard({ place: shownPlace, general: cardOpen.kind === "draft" && cardOpen.draft.general, card, job: keptCardRef.current?.job ?? "" })}
                onChanged={teamsList.refresh}
                onLost={(team, why) => setBanner({ message: `The changes in the card of ${team.name} are not saved. ${why.length > 0 ? why : "They are still there when you open the card."}`, actions: [] })}
                onDeleted={teamDeleted}
                onCopied={(team) => {
                  teamsList.refresh();
                  showPlace(team.projectId ?? NO_PLACE);
                  openPlace(team.projectId ?? NO_PLACE);
                  openTeamPage({ kind: "card", id: team.id });
                }}
                onProjects={() => refreshWorkspacesRef.current()}
                storage={safeLocalStorage()}
                onPlace={(place) => {
                  if (cardOpen.kind === "draft" && keptCardRef.current !== null) {
                    keepTeamCard({ ...keptCardRef.current, place });
                  }
                  showPlace(place);
                  refreshWorkspacesRef.current();
                }}
                onPickFolder={(pick) => {
                  setFolderFor({ asks: "team", pick });
                  setPickerOpen(true);
                }}
                onStart={startWithTeam}
                onOpenServers={() => {
                  openSettings();
                  setSettingsSection("servers");
                }}
                onClose={() => setTeamPage(null)}
              />
            ) : cardOpen !== null ? (
              <p className="team-page__gone">{teamsList.state === null ? "Loading the team" : "This team is not there any more."}</p>
            ) : startsNew ? (
              newTeamPage
            ) : shownTab === "work" && selectedId !== null && generalLead ? (
              <GeneralWork
                client={client as WebClient}
                name={teamName}
                state={generalState}
                teams={teams.filter((team) => team.projectId === (openTeam?.projectId ?? null))}
                now={clock}
                onOpen={(id, member) => {
                  selectSession(id);
                  openMember(member);
                  setTab("work");
                }}
                onStart={startWithTeam}
              />
            ) : shownTab === "work" && selectedId !== null ? (
              <TeamWork
                key={selectedId}
                client={client as WebClient}
                sessionId={selectedId}
                job={session?.title ?? ""}
                goes={workGoes}
                onOpenPage={openDesign}
                onMember={setTalksWith}
                pageOf={designVisible && besideTalk ? designer.name : ""}
                onShowPage={(name) => showDesign(name, narrow ? "phone" : "desktop")}
                run={workRuns.at(-1) ?? null}
                now={clock}
                membersNow={live.membersNow}
                live={turnActive}
                stopping={selectedStopping || live.stopping}
                noSandbox={false}
                hears={teamRuns?.hears === true}
                onEdit={editTeam}
                onStop={stopTurn}
                onGoOn={goOnWithTeam}
                onLimits={openLimits}
                onStopWorker={(name) => {
                  client?.stopWorker?.(selectedId, name).catch((error: unknown) => setBanner({ message: describeError(error), actions: [] }));
                }}
                onTell={(text) => {
                  setTab("chat");
                  sendTurnRef.current(text, "");
                }}
                runs={workRuns}
                turns={session === null ? [] : teamTurns(buildConversation({ session, live, turnActive, now: clock }), workRuns, [], session.messages)}
                messages={session?.messages ?? NO_MESSAGES}
                said={[...(saidToLead[selectedId] ?? []), ...(live.optimisticUser === null ? [] : [live.optimisticUser])]}
                asks={asksOnWork}
                question={
                  asksOnWork.length > 0 && live.question !== null ? (
                    <QuestionCard key={live.question.question_id} question={live.question} plan={live.plan} answering={answering} onAnswer={answerQuestion} onCancel={stopTurn} board={workBoard ?? null} />
                  ) : null
                }
                asksForWork={asksForWork}
                onTellWorker={(member, text, sentPick) => tellWorker(selectedId, member, text, sentPick)}
                onChat={() => setTab("chat")}
              />
            ) : shownTab === "chat" ? (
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
              ) : (
                <ChatView
                  agents={agentScope ? [] : agents}
                  onOpenAgent={openAgent}
                  turnViews={scopeData.chat.turnViews ?? undefined}
                  {...(agentScope ? { composerDisabled: scopeData.chat.composerDisabled } : {})}
                  {...(stopAgent !== undefined ? { onStopAgent: stopAgent } : {})}
                  {...(renameAgent !== undefined ? { onRenameAgent: renameAgent } : {})}
                  {...(selectedId === null && !isTeam
                    ? {
                        folder: {
                          current: draftWorkspace === null ? null : { name: draftChoice?.name ?? basename(draftWorkspace), path: draftWorkspace },
                          recent: choices,
                          home,
                          onPick: pickDraftProject,
                          onBrowse: () => {
                            setPickerOpen(true);
                          },
                        },
                      }
                    : {})}
                  chat={isChat}
                  team={teamChat}
                  {...(projects !== null ? { onOpenProject: (id: number) => openProject({ id, folder: "" }) } : {})}
                  starters={noSessions}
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
                  models={agentScope && scopeData.agent !== null && scopeData.agent.model.length > 0 ? agentModels(displayModels, scopeData.agent.model) : displayModels}
                  session={session}
                  loading={sessionLoading}
                  activity={agentScope ? [] : live.activity}
                  plan={agentScope ? null : live.plan}
                  question={agentScope ? null : live.question}
                  streamText={agentScope ? "" : live.streamText}
                  busyLabel={agentScope ? null : live.busyLabel}
                  stats={agentScope ? scopeData.chat.live.stats : live.stats}
                  notices={agentScope ? [] : visibleNotices}
                  turnActive={agentScope ? scopeData.agent?.status === "running" : turnActive}
                  history={bootstrap.history}
                  sandbox={noSandbox.sandbox ?? ""}
                  sandboxWhy={noSandbox.sandbox_why ?? ""}
                  sandboxFix={noSandbox.sandbox_fix ?? ""}
                  flow={flow}
                  flowSaving={savingKey === "agent.flow"}
                  onFlowChange={changeFlow}
                  subAgents={chosenSubAgents ?? readSubAgents(configKeyValue(configData, "agents.mode"))}
                  onSubAgentsChange={(mode) => {
                    setSubAgentChoices((previous) => ({ ...previous, [selectedKey]: mode }));
                    saveChoice({ sub_agents: mode });
                  }}
                  pageUndo={agentScope ? null : (pageUndo?.undo ?? null)}
                  {...(pageUndo !== undefined && !agentScope ? { undoNote: pageUndo.note } : {})}
                  {...(askUndo !== undefined && !agentScope ? { onUndo: askUndo } : {})}
                  {...(canStart ? { onStart: () => startApp() } : {})}
                  {...(app !== null && !agentScope
                    ? {
                        appBar: (
                          <AppBar
                            key={app.id}
                            app={app}
                            onOutput={() => setOutputOf({ id: app.id, command: app.command })}
                            shown={appVisible}
                            {...(canShowApp
                              ? {
                                  onShow: () => {
                                    if (appVisible && !narrow) {
                                      toggleSide();
                                    } else if (appVisible) {
                                      setAppShown(null);
                                    } else {
                                      pickTab({ id: APP_TAB, file: null });
                                      setAppShown({ project: app.project, hidden: false });
                                    }
                                  },
                                }
                              : {})}
                            {...(canStart && !turnActive ? { onAgain: () => startApp({ again: app.id }) } : {})}
                            onStop={() => stopApp(app.id).catch((error: unknown) => setBanner({ message: `Could not stop the app: ${describeError(error)}`, actions: [] }))}
                          />
                        ),
                      }
                    : {})}
                  picked={pick !== null && pick.session === selectedKey && !agentScope ? pick.picked : null}
                  {...(pick?.from !== undefined && appVisible && pick.from.app === app.id
                    ? {
                        pickLevels: {
                          names: pick.from.names,
                          up: pick.from.up,
                          onChoose: (up: number) => setPickLevel((previous) => ({ app: app.id, up, number: (previous?.number ?? 0) + 1 })),
                        },
                      }
                    : {})}
                  onRemovePick={() => setPick(null)}
                  app={agentScope ? null : app}
                  {...(client?.bringBack !== undefined && !agentScope ? { onBringBack: bringBack } : {})}
                  {...(bringError !== undefined && !agentScope ? { bringError } : {})}
                  answering={agentScope ? false : answering}
                  stopping={agentScope ? false : selectedStopping || live.stopping}
                  regenerateUnavailable={agentScope ? true : regenerateUnavailable}
                  outcome={agentScope ? scopeData.chat.live.outcome : live.outcome}
                  answeredQuestion={agentScope ? null : answeredQuestion}
                  approvalMode={sessionApproval}
                  effort={effort}
                  onEffortChange={setEffort}
                  onApprovalChange={changeApproval}
                  chosenModel={agentScope ? null : chosenModel}
                  onChooseModel={chooseModel}
                  onSend={(text, model, pictures) => {
                    if (agentScope) {
                      scopeData.composer.send(text);
                      return;
                    }
                    const sent = pick !== null && pick.session === selectedKey ? pick.picked : null;
                    if (sent !== null) {
                      setPick(null);
                    }
                    sendTurnRef.current(text, model, pictures, sent);
                  }}
                  mentions={mentions[mentionsOf] ?? []}
                  onMentions={(next) => setMentions((previous) => ({ ...previous, [mentionsOf]: next }))}
                  now={clock}
                  {...(composerDraft !== undefined && composerDraft.session === selectedKey ? { draft: composerDraft } : {})}
                  {...(agentScope
                    ? {}
                    : {
                        onRetry: retryTurn,
                        onGoOn: goOnTurn,
                        ...(client?.updateModel !== undefined ? { onUseModel: useOfferedModel } : {}),
                      })}
                  onStop={stopTurn}
                  onAnswer={agentScope ? () => undefined : answerQuestion}
                  storage={safeLocalStorage()}
                  keeper={readingKeeper}
                  onRegenerate={agentScope ? () => undefined : regenerate}
                  regenerating={agentScope ? false : regenBusy}
                  workspaceRoot={linkWorkspaceRoot}
                  home={home}
                  resolveFileLinks={(reference) => {
                    const key = `${reference.path}|${reference.lineStart ?? ""}|${reference.lineEnd ?? ""}`;
                    return resolvedLinks.get(key) ?? null;
                  }}
                  onOpenFile={(path, lineStart, lineEnd) => {
                    if (session === null) {
                      return;
                    }
                    setOpenFile({ path, lineStart, lineEnd, project: null });
                  }}
                  onOpenChange={(path: string) => {
                    setFocusPath((previous) => ({ path, nonce: (previous?.nonce ?? 0) + 1 }));
                    setTab("changes");
                  }}
                  commands={isTeam ? [] : commands}
                  commandRuns={commandRuns}
                  onRunCommand={runCommand}
                  onDismissCommandRun={dismissCommandRun}
                  onTerminalCommand={handleTerminalCommand}
                  onUnknownCommand={handleUnknownCommand}
                  live={agentScope ? scopeData.chat.live : live}
                  planApproved={agentScope ? false : planApprovedFromLive(live) === true}
                  hasOlder={agentScope ? false : canLoadOlder(session)}
                  loadingOlder={agentScope ? false : olderLoading}
                  {...(agentScope ? {} : { onLoadOlder: loadOlderMessages })}
                />
              )
            ) : shownTab === "trajectory" ? (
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
                end={end}
                focusPath={focusPath}
                {...(agentScope
                  ? {}
                  : {
                      question: live.question,
                      answering,
                      onAnswer: answerQuestion,
                      reviewed: live.review,
                      kept: live.kept,
                      turnActive,
                      onSend: (text: string) => {
                        sendTurnRef.current(text, boxModelRef.current);
                      },
                      ...(askUndo !== undefined ? { onUndo: askUndo } : {}),
                      ...(pageUndo !== undefined ? { undoNote: pageUndo.note } : {}),
                      ...(canStart ? { onStart: () => startApp() } : {}),
                      ...(client?.bringBack !== undefined ? { onBringBack: bringBack } : {}),
                      ...(bringError !== undefined ? { bringError } : {}),
                      ...(isTeam
                        ? {}
                        : {
                            onCommit: () => {
                              setTab("chat");
                              sendTurnRef.current("commit these changes", boxModelRef.current);
                            },
                          }),
                    })}
              />
            )}
          </ErrorBoundary>
          </div>
          {sideOpen && !narrow ? (
            <ResizeHandle
              key={sideKind}
              side={sideKind}
              width={sideWidth}
              room={sideRoom}
              onResize={(width) => resizePanel(sideKind, width)}
              onCommit={(width) => commitPanel(sideKind, width)}
            />
          ) : null}
          {sideOpen && !narrow ? <SideTabs tabs={sideTabs} front={frontTab} onPick={pickTab} onClose={closeTabs} more={shelf !== null ? <ShelfButton shelf={shelf} Icon={Plus} label="Open something else" onOpen={openThing} /> : null} /> : null}
          {listShown && shelf !== null ? <ShelfPanel shelf={shelf} onOpen={openThing} /> : null}
          {appOpen && client?.showApp !== undefined && client.pickElement !== undefined ? (
            <AppView
              key={app.id}
              app={app}
              hidden={!appVisible}
              alone={narrow}
              tabbed={!narrow}
              show={client.showApp.bind(client)}
              find={client.pickElement.bind(client)}
              level={pickLevel !== null && pickLevel.app === app.id ? pickLevel : null}
              {...(client.startApp !== undefined && !agentScope && !turnActive
                ? {
                    onStartDev: () => {
                      if (narrow) {
                        setAppShown({ project: app.project, hidden: true });
                      }
                      startApp({ dev: app.id });
                    },
                  }
                : {})}
              onPicked={(picked, names, up) => {
                setPick({ session: selectedKey, picked, from: { app: app.id, names, up } });
                setScope({ kind: "lead" });
                setTab("chat");
                if (narrow) {
                  setAppShown({ project: app.project, hidden: true });
                }
              }}
              onClose={() => setAppShown(narrow ? { project: app.project, hidden: true } : null)}
            />
          ) : null}
          {designer !== null && designRun !== null && designShown !== null && client !== null && selectedId !== null ? (
            <DesignView
              key={`${selectedId} ${designer.name}`}
              client={client}
              sessionId={selectedId}
              run={designRun}
              member={designer}
              now={clock}
              doesNow={live.membersNow[designer.name] ?? null}
              live={turnActive}
              hears={turnActive && teamRuns?.hears === true && asksOnWork === "" && designer.state !== "gone"}
              noSandbox={false}
              size={designShown.size}
              hidden={!designVisible}
              alone={narrow}
              tabbed={!narrow}
              besideTalk={besideTalk}
              onTell={(text, picked) => tellWorker(selectedId, designer, text, picked ?? undefined)}
              onClose={() => setDesign({ ...designShown, open: false })}
            />
          ) : null}
          {shownFile !== null && fileOpen ? (
            <RightPanel
              key={fileTab(shownFile)}
              tabbed={!narrow}
              sessionId={session?.id ?? ""}
              path={shownFile.path}
              lineStart={shownFile.lineStart ?? undefined}
              lineEnd={shownFile.lineEnd ?? undefined}
              filesCapability={bootstrap.capabilities.files}
              {...(openFileFetch !== undefined ? { fetchFile: openFileFetch } : {})}
              onClose={narrow ? closeFile : toggleSide}
            />
          ) : null}
        </div>
      </main>
      {settingsOpen ? (
        <SettingsPage
          bootstrap={bootstrap}
          themes={themes}
          appearanceOptions={appearanceContract?.options ?? ["auto", "dark", "light"]}
          themeName={savedTheme?.name ?? resolvedThemeName ?? DEFAULT_THEME_NAME}
          appearance={savedAppearance}
          dingEnabled={dingEnabled}
          onToggleDing={toggleDing}
          noticesOn={noticesOn}
          onNotices={saveNotices}
          config={configData}
          configLoading={configLoading}
          configError={configError}
          savingKey={savingKey}
          models={modelsData}
          modelBusy={modelBusy}
          modelProbe={modelProbe}
          modelContext={modelContext}
          secrets={secretsData}
          profiles={profilesData}
          about={aboutData}
          remoteHosts={remoteHosts}
          onTakeBackHost={takeBackHost}
          serversClient={client ?? undefined}
          section={settingsSection}
          onSection={setSettingsSection}
          onClose={closeSettings}
          onSaveConfig={saveConfigKey}
          onSaveLook={saveLook}
          onTryLook={setTriedLook}
          onSaveSecret={saveSecretHandler}
          onDeleteSecret={deleteSecretHandler}
          onSwitchProfile={switchProfileHandler}
          onProbeModel={probeModelHandler}
          onDeleteModel={deleteModelHandler}
          onSaveModel={saveModelHandler}
          onAddModel={addModelHandler}
          onClearHistory={openClearDialog}
        />
      ) : null}
      {pickerOpen ? (
        <WorkspacePicker
          asks={folderFor?.asks ?? "session"}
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
          onOpen={(path: string) => {
            if (folderFor === null) {
              chooseWorkspace(path);
              return;
            }
            closePicker();
            folderFor.pick(path);
          }}
        />
      ) : null}
      {outputOf !== null ? (
        <AppOutputDialog
          command={outputOf.command}
          alive={app?.id === outputOf.id && isAlive(app)}
          load={() => client?.appOutput?.(outputOf.id) ?? Promise.resolve(null)}
          onClose={() => setOutputOf(null)}
        />
      ) : null}
      {undoOpen && selectedId !== null ? (
        <UndoDialog
          projectName={folderPath.length > 0 ? basename(folderPath) : ""}
          onUndo={(restoreChanged) => {
            const undo = client?.undoTurn;
            return undo === undefined
              ? Promise.reject(new Error("This server cannot undo from the page."))
              : undo
                  .call(client, selectedId, restoreChanged !== undefined ? { restore_changed: restoreChanged } : {})
                  // Also after an error: a part of the files can be back.
                  .finally(refreshSession);
          }}
          onClose={() => {
            setUndoOpen(false);
          }}
          onDone={(answer) => {
            if (answer.undone) {
              setPageUndos((previous) => ({
                ...previous,
                [selectedId]: { turns: turnCount, undo: { skipped: answer.skipped.length }, note: sentence(answer.notCovered) },
              }));
            }
          }}
        />
      ) : null}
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
      {deleteTeam !== null ? <DeleteTeamDialog team={deleteTeam} busy={deletingTeam} onConfirm={confirmDeleteTeam} onCancel={() => setDeleteTeam(null)} /> : null}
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

